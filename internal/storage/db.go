// Package storage combines a key-to-offset index with an optional append-only file.
package storage

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/na5583361-netizen/TerraDB/internal/bptree"
	"github.com/na5583361-netizen/TerraDB/internal/kv"
	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

// DB can be shared by independent SQL sessions. Its zero value is an
// in-memory database. It must not be copied after first use.
type DB struct {
	mu     sync.RWMutex
	writer *Tx
	scans  int // pin the KV tree and file while invoking Range visitors without a lock

	memory   kv.Store // only used in memory mode
	catalog  schema.Catalog
	rows     rowSet
	rowBytes []byte // last verified snapshot for detecting external changes
	path     string
	lock     *os.File // stable across replacement of the data file
	file     logFile

	offsets bptree.Tree[int64]
	size    int64 // next append offset
	total   int64
	before  int64
	after   int64

	// After a failed write or sync, the tail may be incomplete. Never append past it.
	writeErr error
}

type logFile interface {
	io.WriteCloser
	io.ReaderAt
	Stat() (os.FileInfo, error)
	Sync() error
}

// Open holds a separate path lock even when Windows requires closing the data
// file for replacement. Never unlink the lock file while another opener may use it.
func Open(path string) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// Rename the target, not a symlink used to reach it.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	lock, err := os.OpenFile(path+"-terradb.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	db := &DB{path: path, lock: lock}
	if err := lockFile(lock); err != nil {
		return nil, errors.Join(fmt.Errorf("exclusive lock: %w", err), lock.Close())
	}
	// Check the catalog under the path lock, before recovering or creating a log.
	db.catalog, err = loadCatalog(path + schemaSuffix)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open schema for %q: %w", path, err), db.Close())
	}
	pending, err := db.loadRows()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open rows for %q: %w", path, err), db.Close())
	}
	wal, err := readSnapshot(path+walSuffix, maxWALSize)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if wal != nil && (pending || db.catalog.Len() == 0) {
		return nil, errors.Join(errors.New("WAL without stable schema"), db.Close())
	}
	if err := db.recoverAndOpen(); err != nil {
		return nil, errors.Join(fmt.Errorf("open %q: %w", path, err), db.Close())
	}
	if wal != nil {
		if err := db.replayWAL(wal, os.Rename); err != nil {
			return nil, errors.Join(fmt.Errorf("recover WAL: %w", err), db.Close())
		}
	}
	// Only retire a pending marker after validating both the catalog and log.
	if pending {
		if err := db.saveRows(db.rows, ""); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	return db, nil
}

// openData also locks the file itself for compatibility with Phase 2.
func (db *DB) openData(create bool) error {
	const flags = os.O_RDWR | os.O_APPEND
	f, err := os.OpenFile(db.path, flags, 0)
	created := false
	if create && errors.Is(err, os.ErrNotExist) {
		f, err = os.OpenFile(db.path, flags|os.O_CREATE|os.O_EXCL, 0600)
		created = err == nil
	}
	if err != nil {
		return err
	}
	db.file = f
	if err := lockFile(f); err != nil {
		return fmt.Errorf("lock data file: %w", err)
	}
	if created {
		if err := db.appendAndSync([]byte(fileHeader)); err != nil {
			return err
		}
	}
	return db.rebuild()
}

// scan validates the complete v1 history without retaining the decoded values.
// ReadAt keeps replay, random reads and appends independent of the file cursor.
func scan(f logFile, size int64, visit func(int64, record) error) error {
	r := bufio.NewReader(io.NewSectionReader(f, 0, size))
	if err := readHeader(r); err != nil {
		return fmt.Errorf("file header: %w", err)
	}
	for offset := int64(len(fileHeader)); offset < size; {
		rec, err := readRecord(r, size-offset)
		if err != nil {
			return fmt.Errorf("record at byte %d: %w", offset, err)
		}
		if err := visit(offset, rec); err != nil {
			return err
		}
		offset += int64(recordOverhead + len(rec.key) + len(rec.value))
	}
	return nil
}

func (db *DB) rebuild() error {
	info, err := db.file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular database file")
	}
	db.offsets = bptree.Tree[int64]{}
	db.size = info.Size()
	db.total = 0
	return scan(db.file, db.size, func(offset int64, rec record) error {
		db.apply(offset, rec)
		return nil
	})
}

// Replay and successful appends must interpret each record identically.
func (db *DB) apply(offset int64, rec record) {
	if rec.op == opSet {
		db.offsets.Set(rec.key, offset)
	} else {
		db.offsets.Delete(rec.key)
	}
	db.total++
}

func writeAll(w io.Writer, buf []byte) error {
	n, err := w.Write(buf)
	if err == nil && n != len(buf) {
		return io.ErrShortWrite
	}
	return err
}

func (db *DB) appendAndSync(buf []byte) error {
	if err := writeAll(db.file, buf); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	if err := db.file.Sync(); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	return nil
}

func (db *DB) persist(rec record) error {
	buf, err := encodeRecord(rec)
	if err != nil {
		return err
	}
	if err := db.appendAndSync(buf); err != nil {
		db.writeErr = err
		return err
	}
	if rec.op == opSet {
		// The CLI key can be a substring of a line containing a large value.
		rec.key = strings.Clone(rec.key)
	}
	db.apply(db.size, rec)
	db.size += int64(len(buf))
	return nil
}

var errScanning = fmt.Errorf("%w: key range scan in progress", ErrTransaction)

func (db *DB) canWriteKeys() error {
	if db.scans > 0 {
		return errScanning
	}
	return db.canWrite()
}

func (db *DB) Set(key, value string) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.canWriteKeys(); err != nil {
		return err
	}
	return db.set(key, value)
}

// SetIf checks presence and writes under one lock. A false result without
// an error means the key no longer meets the caller's precondition.
func (db *DB) SetIf(key, value string, mustExist bool) (bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.canWriteKeys(); err != nil {
		return false, err
	}
	if db.exists(key) != mustExist {
		return false, nil
	}
	err := db.set(key, value)
	return err == nil, err
}

func (db *DB) set(key, value string) error {
	if db.file == nil {
		// The tree keeps the original key even when its value is replaced.
		db.memory.Set(strings.Clone(key), value)
		return nil
	}
	return db.persist(record{op: opSet, key: key, value: value})
}

func (db *DB) Delete(key string) (bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.canWriteKeys(); err != nil {
		return false, err
	}
	if db.file == nil {
		return db.memory.Delete(key), nil
	}
	if !db.offsets.Exists(key) {
		return false, nil
	}
	err := db.persist(record{op: opDelete, key: key})
	return err == nil, err
}

// Get distinguishes a missing key from an unreadable or corrupt record.
func (db *DB) Get(key string) (string, bool, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.file == nil {
		if db.writeErr != nil {
			return "", false, db.writeErr
		}
		v, ok := db.memory.Get(key)
		return v, ok, nil
	}
	offset, ok := db.offsets.Get(key)
	if !ok {
		return "", false, nil
	}
	value, err := db.readValue(key, offset)
	return value, err == nil, err
}

func (db *DB) readValue(key string, offset int64) (string, error) {
	remaining := db.size - offset
	rec, err := readRecord(io.NewSectionReader(db.file, offset, remaining), remaining)
	if err != nil {
		return "", fmt.Errorf("record at byte %d: %w", offset, err)
	}
	if rec.op != opSet || rec.key != key {
		return "", fmt.Errorf("index mismatch at byte %d", offset)
	}
	return rec.value, nil
}

// Range visits live pairs in ascending Go string order, including both bounds.
// A read or visitor error stops the scan. The visitor must not modify the DB.
func (db *DB) Range(start, end string, visit func(key, value string) error) error {
	db.mu.Lock()
	if db.file == nil && db.writeErr != nil {
		err := db.writeErr
		db.mu.Unlock()
		return err
	}
	db.scans++
	db.mu.Unlock()
	defer func() {
		db.mu.Lock()
		db.scans--
		db.mu.Unlock()
	}()
	if db.file == nil {
		for key, value := range db.memory.Range(start, end) {
			if err := visit(key, value); err != nil {
				return err
			}
		}
		return nil
	}
	for key, offset := range db.offsets.Range(start, end) {
		value, err := db.readValue(key, offset)
		if err != nil {
			return err
		}
		if err := visit(key, value); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) Exists(key string) bool {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.exists(key)
}

func (db *DB) exists(key string) bool {
	if db.file == nil {
		return db.memory.Exists(key)
	}
	return db.offsets.Exists(key)
}

func (db *DB) Keys() []string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.file == nil {
		return db.memory.Keys()
	}
	return db.offsets.Keys()
}

// KeyPage returns a page and the matching count under one read lock.
// Bounds are inclusive, with an empty string for either open end. No values
// are read. Negative arguments give nil, valid empty pages give []string{}.
func (db *DB) KeyPage(start, end, search string, offset, limit int) ([]string, int) {
	if offset < 0 || limit < 0 {
		return nil, 0
	}
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.file == nil {
		return keyPage(&db.memory, start, end, search, offset, limit)
	}
	return keyPage(&db.offsets, start, end, search, offset, limit)
}

func keyPage[V any](tree *bptree.Tree[V], start, end, search string, offset, limit int) ([]string, int) {
	if start == "" && end == "" && search == "" {
		return tree.KeyPage(offset, limit), tree.Count()
	}

	// A full page does not tell us how many matches follow it.
	keys := make([]string, 0, min(limit, tree.Count()))
	total := 0
	for key := range tree.From(start) {
		if end != "" && key > end {
			break
		}
		if search != "" && !strings.Contains(key, search) {
			continue
		}
		if total >= offset && len(keys) < limit {
			keys = append(keys, key)
		}
		total++
	}
	return keys, total
}

func (db *DB) Count() int {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.count()
}

func (db *DB) count() int {
	if db.file == nil {
		return db.memory.Count()
	}
	return db.offsets.Count()
}

// Close releases the data file before the path lock, including on error.
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.scans > 0 {
		return errScanning
	}
	if db.writer != nil {
		db.writer.finish()
	}
	db.writeErr = os.ErrClosed
	var err error
	if db.file != nil {
		err = db.file.Close()
		db.file = nil
	}
	if db.lock != nil {
		err = errors.Join(err, db.lock.Close())
		db.lock = nil
	}
	return err
}
