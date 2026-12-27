package storage

import (
	"fmt"
	"os"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

const schemaSuffix = "-schema"

// DefineTable publishes a definition only after a successful save in file mode.
func (db *DB) DefineTable(t schema.Table) error {
	return db.defineTable(t, os.Rename)
}

func (db *DB) defineTable(t schema.Table, replace func(string, string) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.canWrite(); err != nil {
		return err
	}
	next := db.catalog.Clone()
	if err := next.Register(t); err != nil {
		return err
	}
	// Retrieve the registered copy so SQL input and caller slices can be released.
	table, _ := next.Lookup(t.Name)
	rows := db.rows
	if hasFlags(table) {
		rows = db.rows.with(table.Name, &tableRows{table: table})
	}
	return db.changeTable(next, rows, table.Name, replace)
}

// DropTable removes rows and the definition, leaving same-named KV data alone.
func (db *DB) DropTable(name string) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.canWrite(); err != nil {
		return err
	}
	next := db.catalog.Clone()
	if err := next.Drop(name); err != nil {
		return err
	}
	return db.changeTable(next, db.rows.with(name, nil), name, os.Rename)
}

// The v1 catalog is the decision point for a CREATE or DROP spanning two
// snapshots. First mark the table in the image that includes it. On restart
// the catalog decides whether to keep it. No unmarked orphan is accepted.
func (db *DB) changeTable(next schema.Catalog, rows rowSet, name string, replace func(string, string) error) error {
	if rows[name] != nil {
		if err := rows.checkSize(); err != nil {
			return err
		}
	}
	if db.file != nil {
		previous := encodeCatalog(db.catalog)
		changesRows := db.rows[name] != rows[name]
		if changesRows {
			if err := checkSnapshot(db.path+schemaSuffix, maxSchemaSize, previous); err != nil {
				db.writeErr = err
				return err
			}
			inclusive := rows
			if rows[name] == nil {
				inclusive = db.rows
			}
			if err := db.saveRows(inclusive, name); err != nil {
				return err
			}
		}
		err := saveSnapshot(db.path+schemaSuffix, maxSchemaSize, previous, encodeCatalog(next), replace)
		if err != nil {
			db.writeErr = fmt.Errorf("save schema: %w", err)
			return db.writeErr
		}
		if changesRows {
			if err := db.saveRows(rows, ""); err != nil {
				return err
			}
		}
	}
	db.catalog, db.rows = next, rows
	return nil
}

func (db *DB) Tables() []string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.catalog.Names()
}

func (db *DB) DescribeTable(name string) (schema.Table, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.catalog.Lookup(name)
}

func (db *DB) ValidateRow(name string, values []any) error {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.catalog.ValidateRow(name, values)
}

func loadCatalog(path string) (schema.Catalog, error) {
	data, err := readSnapshot(path, maxSchemaSize)
	if err != nil || data == nil {
		return schema.Catalog{}, err
	}
	return decodeCatalog(data)
}
