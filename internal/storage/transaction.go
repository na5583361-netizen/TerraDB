package storage

import (
	"errors"
	"fmt"
	"maps"
	"os"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

// ErrTransaction marks a rejected operation, never a persistence failure.
var ErrTransaction = errors.New("transaction")

// View captures the catalog and all row groups at one statement boundary.
// Published catalog entries, groups and their primary indexes are immutable.
type View struct {
	catalog schema.Catalog
	rows    rowSet
}

// View returns only committed data, even while another session owns a Tx.
func (db *DB) View() (View, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()
	if db.writeErr != nil {
		return View{}, db.writeErr
	}
	return View{db.catalog, db.rows}, nil
}

func (v View) DescribeTable(name string) (schema.Table, error) {
	return v.catalog.Lookup(name)
}

func (v View) ValidateRow(name string, values []any) error {
	return v.catalog.ValidateRow(name, values)
}

// Tx holds the only write reservation. Each entry replaces one whole table
// and its index. A nil entry removes the group of a now empty, unflagged table.
type Tx struct {
	db     *DB
	writes rowSet
}

// Called with db.mu held by all writers outside the current transaction.
func (db *DB) canWrite() error {
	if db.writeErr != nil {
		return db.writeErr
	}
	if db.writer != nil {
		return fmt.Errorf("%w: a write transaction is active", ErrTransaction)
	}
	return nil
}

// Begin reserves the writer without holding a lock between statements.
func (db *DB) Begin() (*Tx, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.canWrite(); err != nil {
		return nil, err
	}
	db.writer = &Tx{db: db, writes: make(rowSet)}
	return db.writer, nil
}

func (tx *Tx) check() error {
	if tx.db.writer != tx {
		return fmt.Errorf("%w: transaction is no longer active", ErrTransaction)
	}
	return nil
}

// merged is called under db.mu. Copy only the map, never the untouched rows.
func (tx *Tx) merged() rowSet {
	if len(tx.writes) == 0 {
		return tx.db.rows
	}
	next := make(rowSet, len(tx.db.rows))
	maps.Copy(next, tx.db.rows)
	for name, group := range tx.writes {
		if group == nil {
			delete(next, name)
		} else {
			next[name] = group
		}
	}
	return next
}

// View includes this transaction's writes, for both scans and key lookups.
func (tx *Tx) View() (View, error) {
	tx.db.mu.RLock()
	defer tx.db.mu.RUnlock()
	if err := tx.check(); err != nil {
		return View{}, err
	}
	return View{tx.db.catalog, tx.merged()}, nil
}

// ReplaceRows checks the full candidate before changing the write set.
// A rejected statement leaves earlier successful statements available.
func (tx *Tx) ReplaceRows(name string, values [][]any) error {
	tx.db.mu.Lock()
	defer tx.db.mu.Unlock()
	if err := tx.check(); err != nil {
		return err
	}
	t, err := tx.db.catalog.Lookup(name)
	if err != nil {
		return err
	}
	var group *tableRows
	if len(values) > 0 || hasFlags(t) {
		group = &tableRows{table: t, values: values}
	}
	if err := tx.merged().with(t.Name, group).checkSize(); err != nil {
		return err
	}
	if group != nil {
		if err := group.validateAndIndex(); err != nil {
			return err
		}
		group.values = cloneRows(values)
	}
	tx.writes[t.Name] = group
	return nil
}

// Commit ends the transaction even on error. A failed save disables writes
// until reopen: the replacement may have preceded a directory sync error.
func (tx *Tx) Commit() error {
	return tx.commit(os.Rename)
}

func (tx *Tx) commit(replace func(string, string) error) error {
	db := tx.db
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := tx.check(); err != nil {
		return err
	}
	defer tx.finish()
	if len(tx.writes) == 0 {
		return nil
	}
	next := tx.merged()
	if db.file != nil {
		err := checkSnapshot(db.path+schemaSuffix, maxSchemaSize, encodeCatalog(db.catalog))
		if err == nil {
			err = db.commitRows(encodeRows(next, ""), replace)
		}
		if err != nil {
			db.writeErr = fmt.Errorf("commit outcome uncertain, close and reopen to check the outcome: %w", err)
			return db.writeErr
		}
	}
	db.rows = next
	return nil
}

func (tx *Tx) Rollback() error {
	tx.db.mu.Lock()
	defer tx.db.mu.Unlock()
	if err := tx.check(); err != nil {
		return err
	}
	tx.finish()
	return nil
}

// The caller has verified ownership under the exclusive lock.
func (tx *Tx) finish() {
	tx.writes = nil
	tx.db.writer = nil
}
