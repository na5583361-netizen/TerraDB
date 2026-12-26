package storage

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

const schemaSuffix = "-schema"

// DefineTable publishes a definition only after a successful save in file mode.
func (db *DB) DefineTable(t schema.Table) error {
	return db.defineTable(t, os.Rename)
}

func (db *DB) defineTable(t schema.Table, replace func(string, string) error) error {
	if db.writeErr != nil {
		return db.writeErr
	}
	next := db.catalog.Clone()
	if err := next.Register(t); err != nil {
		return err
	}
	if db.file != nil {
		if err := db.saveCatalog(next, replace); err != nil {
			// Replacement may have succeeded before a directory sync failed.
			// Do not let a stale catalog overwrite the new snapshot.
			db.writeErr = fmt.Errorf("save schema: %w", err)
			return db.writeErr
		}
	}
	db.catalog = next
	return nil
}

func (db *DB) Tables() []string {
	return db.catalog.Names()
}

func (db *DB) DescribeTable(name string) (schema.Table, error) {
	return db.catalog.Lookup(name)
}

func (db *DB) ValidateRow(name string, values []any) error {
	return db.catalog.ValidateRow(name, values)
}

// A missing sidecar is normal for v1 databases with no tables. An existing
// sidecar must be a complete snapshot, never an empty file or a symlink.
func readCatalogFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > int64(maxSchemaSize) {
		return nil, fmt.Errorf("invalid schema file %q", path)
	}
	return os.ReadFile(path)
}

func loadCatalog(path string) (schema.Catalog, error) {
	data, err := readCatalogFile(path)
	if err != nil || data == nil {
		return schema.Catalog{}, err
	}
	return decodeCatalog(data)
}

func (db *DB) saveCatalog(next schema.Catalog, replace func(string, string) error) (err error) {
	path := db.path + schemaSuffix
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
	if err := errors.Join(writeCatalog(tmp, encodeCatalog(next)), tmp.Close()); err != nil {
		return err
	}
	// Never overwrite a different file or silently recreate a lost snapshot.
	current, err := readCatalogFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, encodeCatalog(db.catalog)) {
		return errors.New("schema file changed since opening the database")
	}
	if err := replace(name, path); err != nil {
		return err
	}
	name = ""
	return syncParent(path)
}

func writeCatalog(tmp logFile, data []byte) error {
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
		return errors.New("unexpected schema file size after write")
	}
	check := make([]byte, len(data))
	if _, err := tmp.ReadAt(check, 0); err != nil {
		return err
	}
	if !bytes.Equal(check, data) {
		return errors.New("schema verification failed")
	}
	return nil
}
