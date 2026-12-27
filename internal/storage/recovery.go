package storage

import (
	"errors"
	"fmt"
	"os"
)

// recoverAndOpen runs under the path lock, before any empty file can be created.
// A temporary rewrite might be a valid prefix, so it is never promoted on startup.
func (db *DB) recoverAndOpen() error {
	backup := db.path + backupSuffix
	old, err := os.Lstat(backup)
	if errors.Is(err, os.ErrNotExist) {
		// A catalog without a log may mean the primary was lost. Do not
		// silently attach those tables to a newly created empty database.
		return db.openData(db.catalog.Len() == 0 && db.rowBytes == nil)
	}
	if err != nil {
		return err
	}
	if !old.Mode().IsRegular() {
		return fmt.Errorf("invalid compaction backup %q", backup)
	}

	current, err := os.Lstat(db.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if current != nil && !os.SameFile(current, old) {
		return db.openReplacement()
	}

	// Both names refer to the original, or only its backup name remains.
	// Validate it before restoring the name. Windows requires closing all
	// handles to this file before we can remove the duplicate hard link.
	original := &DB{path: backup}
	if err := errors.Join(original.openData(false), original.Close()); err != nil {
		return fmt.Errorf("validate compaction backup: %w", err)
	}
	if current == nil {
		if err := os.Link(backup, db.path); err != nil {
			return err
		}
	}
	if err := db.finishReplacement(); err != nil {
		return err
	}
	return db.openData(false)
}

// openReplacement checks the installed file against the retained original, both
// at commit time and when a restart finds an interrupted replacement.
func (db *DB) openReplacement() error {
	original := &DB{path: db.path + backupSuffix}
	if err := original.openData(false); err != nil {
		return errors.Join(fmt.Errorf("open original: %w", err), original.Close())
	}
	err := db.openData(false)
	if err == nil {
		if db.total != int64(db.Count()) {
			err = errors.New("unexpected duplicate key or tombstone in replacement")
		} else {
			err = db.compare(original)
		}
	}
	if err := errors.Join(err, original.Close()); err != nil {
		return fmt.Errorf("verify replacement against %q: %w", original.path, err)
	}
	return db.finishReplacement()
}

func (db *DB) finishReplacement() error {
	if err := syncParent(db.path); err != nil {
		return err
	}
	if err := os.Remove(db.path + backupSuffix); err != nil {
		return err
	}
	return syncParent(db.path)
}
