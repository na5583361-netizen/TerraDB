package storage

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// A missing sidecar is normal for v1 databases with no tables. An existing
// sidecar must be a complete snapshot, never an empty file or a symlink.
func readSnapshot(path string, limit int) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > int64(limit) {
		return nil, fmt.Errorf("invalid snapshot %q", path)
	}
	return os.ReadFile(path)
}

// A nil image means absence, including when the last table is dropped.
func saveSnapshot(path string, limit int, current, next []byte, replace func(string, string) error) (err error) {
	if len(next) == 0 {
		if err := checkSnapshot(path, limit, current); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		return syncParent(path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if name != "" {
			err = errors.Join(err, os.Remove(name))
		}
	}()
	// Windows requires closed file handles during replacement.
	if err := errors.Join(writeSnapshot(tmp, next), tmp.Close()); err != nil {
		return err
	}
	if err := checkSnapshot(path, limit, current); err != nil {
		return err
	}
	if err := replace(name, path); err != nil {
		return err
	}
	name = ""
	return syncParent(path)
}

// Never overwrite a different file or silently recreate a lost snapshot.
func checkSnapshot(path string, limit int, expected []byte) error {
	current, err := readSnapshot(path, limit)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return fmt.Errorf("snapshot %q changed since opening the database", path)
	}
	return nil
}

func writeSnapshot(tmp logFile, data []byte) error {
	if err := writeAll(tmp, data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	// Read back the complete snapshot before retiring the previous one.
	info, err := tmp.Stat()
	if err != nil {
		return err
	}
	if info.Size() != int64(len(data)) {
		return errors.New("unexpected snapshot size after write")
	}
	check := make([]byte, len(data))
	if _, err := tmp.ReadAt(check, 0); err != nil {
		return err
	}
	if !bytes.Equal(check, data) {
		return errors.New("snapshot verification failed")
	}
	return nil
}
