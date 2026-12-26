// Package storage combines a session's in-memory index with an optional append-only file.
package storage

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/na5583361-netizen/TerraDB/internal/kv"
)

// DB is for sequential use. Its zero value is an in-memory database.
type DB struct {
	index kv.Store
	file  logFile
	// After a failed write or sync, the tail may be incomplete. Never append past it.
	writeErr error
}

type logFile interface {
	io.WriteCloser
	Sync() error
}

// Open initializes only newly created files. A failed replay never exposes a partial DB.
func Open(path string) (*DB, error) {
	const flags = os.O_RDWR | os.O_APPEND
	f, err := os.OpenFile(path, flags|os.O_CREATE|os.O_EXCL, 0600)
	created := err == nil
	if errors.Is(err, os.ErrExist) {
		f, err = os.OpenFile(path, flags, 0)
	}
	if err != nil {
		return nil, err
	}

	db := &DB{file: f}
	if err := db.load(f, created); err != nil {
		return nil, errors.Join(fmt.Errorf("open %q: %w", path, err), f.Close())
	}
	return db, nil
}

func (db *DB) load(f *os.File, created bool) error {
	if err := lockFile(f); err != nil {
		return fmt.Errorf("exclusive lock: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular database file")
	}
	if created {
		return db.appendAndSync([]byte(fileHeader))
	}

	r := bufio.NewReader(f)
	if err := readHeader(r); err != nil {
		return fmt.Errorf("file header: %w", err)
	}
	for offset := int64(len(fileHeader)); offset < info.Size(); {
		rec, err := readRecord(r, info.Size()-offset)
		if err != nil {
			return fmt.Errorf("record at byte %d: %w", offset, err)
		}
		if rec.op == opSet {
			db.index.Set(rec.key, rec.value)
		} else {
			db.index.Delete(rec.key)
		}
		offset += int64(recordOverhead + len(rec.key) + len(rec.value))
	}
	return nil
}

func (db *DB) appendAndSync(buf []byte) error {
	n, err := db.file.Write(buf)
	if err == nil && n != len(buf) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return fmt.Errorf("append: %w", err)
	}
	if err := db.file.Sync(); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	return nil
}

func (db *DB) persist(rec record) error {
	if db.writeErr != nil {
		return db.writeErr
	}
	if db.file == nil {
		return nil
	}
	buf, err := encodeRecord(rec)
	if err != nil {
		return err
	}
	db.writeErr = db.appendAndSync(buf)
	return db.writeErr
}

// Set updates the index only after a durable write in file mode.
func (db *DB) Set(key, value string) error {
	if err := db.persist(record{op: opSet, key: key, value: value}); err != nil {
		return err
	}
	db.index.Set(key, value)
	return nil
}

// Delete writes a tombstone only when the key exists.
func (db *DB) Delete(key string) (bool, error) {
	if db.writeErr != nil {
		return false, db.writeErr
	}
	if !db.index.Exists(key) {
		return false, nil
	}
	if err := db.persist(record{op: opDelete, key: key}); err != nil {
		return false, err
	}
	return db.index.Delete(key), nil
}

func (db *DB) Get(key string) (string, bool) { return db.index.Get(key) }
func (db *DB) Exists(key string) bool        { return db.index.Exists(key) }
func (db *DB) Keys() []string                { return db.index.Keys() }
func (db *DB) Count() int                    { return db.index.Count() }

// Close releases the lock and the file. All writes have already been synced individually.
func (db *DB) Close() error {
	db.writeErr = os.ErrClosed
	if db.file == nil {
		return nil
	}
	err := db.file.Close()
	db.file = nil
	return err
}
