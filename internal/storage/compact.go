package storage

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var ErrInMemory = errors.New("compaction requires a database file")

const backupSuffix = "-compact.bak"

// Compact rewrites the v1 log without obsolete SETs or tombstones.
func (db *DB) Compact() error {
	return db.compact(os.Rename)
}

// CompactSizes returns the sizes for this operation, even if another client
// starts a compaction immediately afterwards.
func (db *DB) CompactSizes() (before, after int64, err error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.compactLocked(os.Rename); err != nil {
		return 0, 0, err
	}
	return db.before, db.after, nil
}

func (db *DB) compact(replace func(string, string) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.compactLocked(replace)
}

func (db *DB) compactLocked(replace func(string, string) error) (err error) {
	if err := db.canWriteKeys(); err != nil {
		return err
	}
	if db.file == nil {
		return ErrInMemory
	}
	before, err := db.file.Stat()
	if err != nil {
		return err
	}
	if before.Size() != db.size {
		return errors.New("database size changed since indexing")
	}
	tmp, err := os.CreateTemp(filepath.Dir(db.path), filepath.Base(db.path)+"-compact-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		// The temporary file is never a recovery source, even if fully written.
		if name != "" {
			err = errors.Join(err, os.Remove(name))
		}
	}()

	if err := errors.Join(db.writeCompact(tmp), tmp.Close()); err != nil {
		return fmt.Errorf("prepare compaction: %w", err)
	}
	current, err := os.Lstat(db.path)
	if err != nil {
		return err
	}
	if !os.SameFile(before, current) || current.Size() != db.size {
		return errors.New("database path changed during compaction")
	}

	// A hard link preserves the original bytes without copying the whole log.
	// Link never overwrites an existing backup. The path lock survives both closes.
	backup := db.path + backupSuffix
	if err := os.Link(db.path, backup); err != nil {
		return fmt.Errorf("preserve original: %w", err)
	}
	// From this point a failure needs restart. Never append to the retired file.
	db.writeErr = errors.New("compaction interrupted: close and reopen the database")
	if err := syncParent(db.path); err != nil {
		return err
	}
	// Windows cannot replace files opened without delete sharing. Close both
	// handles first. Never remove the original path to make rename succeed.
	if err := db.file.Close(); err != nil {
		return err
	}
	db.file = nil
	if err := replace(name, db.path); err != nil {
		return fmt.Errorf("replace database: %w", err)
	}
	name = ""
	next := &DB{path: db.path}
	if err := next.openReplacement(); err != nil {
		return errors.Join(err, next.Close())
	}
	db.file, db.offsets = next.file, next.offsets
	db.size, db.total = next.size, next.total
	db.before, db.after = before.Size(), db.size
	db.writeErr = nil
	return nil
}

// Read even superseded records so compaction cannot silently mask a bad CRC.
func (db *DB) writeCompact(tmp *os.File) error {
	w := bufio.NewWriter(tmp)
	if err := writeAll(w, []byte(fileHeader)); err != nil {
		return err
	}
	err := scan(db.file, db.size, func(offset int64, rec record) error {
		if rec.op != opSet {
			return nil
		}
		if latest, ok := db.offsets.Get(rec.key); !ok || latest != offset {
			return nil
		}
		buf, err := encodeRecord(rec)
		if err != nil {
			return err
		}
		return writeAll(w, buf)
	})
	if err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	return db.verifyCompact(tmp)
}

// Verify the actual bytes on disk, including the header, CRCs, unique SET
// count and each value. A valid but incomplete prefix must never pass.
func (db *DB) verifyCompact(tmp *os.File) error {
	next := &DB{file: tmp}
	if err := next.rebuild(); err != nil {
		return err
	}
	if next.total != int64(next.Count()) {
		return errors.New("unexpected duplicate key or tombstone in compacted file")
	}
	return db.compare(next)
}

func (db *DB) compare(other *DB) error {
	if db.count() != other.Count() {
		return errors.New("key counts differ")
	}
	checked := 0
	for key, offset := range db.offsets.All() {
		value, err := db.readValue(key, offset)
		if err != nil {
			return err
		}
		got, ok, err := other.Get(key)
		if err != nil {
			return err
		}
		if !ok || got != value {
			return errors.New("database contents differ")
		}
		checked++
	}
	if checked != db.count() {
		return errors.New("incomplete index traversal")
	}
	return nil
}
