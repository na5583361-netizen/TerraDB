package storage

import (
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/na5583361-netizen/TerraDB/internal/bptree"
	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

const rowsSuffix = "-rows"

// Published tables are immutable. A statement stages only the affected table.
// A group without rows still carries SQL constraints absent in the v1 catalog.
type rowSet map[string]*tableRows

type tableRows struct {
	table   schema.Table
	values  [][]any
	primary bptree.Tree[int] // encoded primary key -> insertion-order position
}

func hasFlags(table schema.Table) bool {
	for _, c := range table.Columns {
		if c.PrimaryKey || c.Nullable {
			return true
		}
	}
	return false
}

func (set rowSet) with(name string, group *tableRows) rowSet {
	next := maps.Clone(set)
	if group == nil {
		delete(next, name)
	} else {
		if next == nil {
			next = make(rowSet)
		}
		next[name] = group
	}
	return next
}

func primaryColumn(t schema.Table) int {
	for i, c := range t.Columns {
		if c.PrimaryKey {
			return i
		}
	}
	return -1
}

// Each tree contains one declared type. Bias the sign bit before big-endian
// encoding so byte order also respects signed integer order.
func indexKey(value any) string {
	switch v := value.(type) {
	case int64:
		return string(binary.BigEndian.AppendUint64(nil, uint64(v)^(1<<63)))
	case bool:
		if v {
			return "\x01"
		}
		return "\x00"
	default:
		return value.(string)
	}
}

// validateAndIndex is called only on a fresh group, including during replay.
func (g *tableRows) validateAndIndex() error {
	key := primaryColumn(g.table)
	for i, row := range g.values {
		if err := g.table.ValidateRow(row); err != nil {
			return err
		}
		if key >= 0 {
			k := indexKey(row[key])
			if g.primary.Exists(k) {
				return fmt.Errorf("%w: duplicate primary key in table %q", schema.ErrInvalid, g.table.Name)
			}
			g.primary.Set(k, i)
		}
	}
	return nil
}

func cloneRows(rows [][]any) [][]any {
	out := make([][]any, len(rows))
	for i, row := range rows {
		out[i] = slices.Clone(row)
	}
	return out
}

// TableCounts includes empty tables even when they have no row group.
func (v View) TableCounts() map[string]int {
	counts := make(map[string]int, v.catalog.Len())
	for _, name := range v.catalog.Names() {
		n := 0
		if group := v.rows[name]; group != nil {
			n = len(group.values)
		}
		counts[name] = n
	}
	return counts
}

// RowPage copies just the requested rows and counts all rows in the same view.
func (v View) RowPage(name string, offset, limit int) ([][]any, int, error) {
	if offset < 0 || limit < 0 {
		return nil, 0, fmt.Errorf("%w: negative offset or limit", schema.ErrInvalid)
	}
	if _, err := v.DescribeTable(name); err != nil {
		return nil, 0, err
	}
	group := v.rows[name]
	if group == nil {
		return nil, 0, nil
	}
	total := len(group.values)
	offset = min(offset, total)
	return cloneRows(group.values[offset : offset+min(limit, total-offset)]), total, nil
}

// Rows gives the caller a private, mutable snapshot in insertion order.
func (v View) Rows(name string) ([][]any, error) {
	rows, _, err := v.RowPage(name, 0, maxCells)
	return rows, err
}

// LookupPrimary copies only the matching row. The position belongs to this view.
func (v View) LookupPrimary(name string, value any) (int, []any, bool, error) {
	t, err := v.DescribeTable(name)
	if err != nil {
		return 0, nil, false, err
	}
	key := primaryColumn(t)
	if key < 0 {
		return 0, nil, false, fmt.Errorf("%w: table %q has no primary key", schema.ErrInvalid, name)
	}
	if err := t.Columns[key].Validate(value); err != nil {
		return 0, nil, false, err
	}
	group := v.rows[name]
	i, ok := group.primary.Get(indexKey(value))
	if !ok {
		return 0, nil, false, nil
	}
	return i, slices.Clone(group.values[i]), true, nil
}

// Rows and LookupPrimary are single-operation reads of committed data.
func (db *DB) Rows(name string) ([][]any, error) {
	v, err := db.View()
	if err != nil {
		return nil, err
	}
	return v.Rows(name)
}

func (db *DB) LookupPrimary(name string, value any) (int, []any, bool, error) {
	v, err := db.View()
	if err != nil {
		return 0, nil, false, err
	}
	return v.LookupPrimary(name, value)
}

// ReplaceRows is the autocommit form of Tx.ReplaceRows.
func (db *DB) ReplaceRows(name string, values [][]any) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if err := tx.ReplaceRows(name, values); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (db *DB) saveRows(set rowSet, pending string) error {
	next := encodeRows(set, pending)
	if next == nil && db.rowBytes == nil {
		return checkSnapshot(db.path+rowsSuffix, maxRowsSize, nil)
	}
	if err := saveSnapshot(db.path+rowsSuffix, maxRowsSize, db.rowBytes, next, os.Rename); err != nil {
		db.writeErr = fmt.Errorf("save rows: %w", err)
		return db.writeErr
	}
	db.rowBytes = next
	return nil
}

// Reconcile the extended definitions with the original names, types and
// column order. A single marked table may be absent after interrupted DDL.
func (db *DB) loadRows() (bool, error) {
	data, err := readSnapshot(db.path+rowsSuffix, maxRowsSize)
	if err != nil || data == nil {
		return false, err
	}
	groups, pending, err := decodeRows(data)
	if err != nil {
		return false, err
	}
	for name, g := range groups {
		base, err := db.catalog.Lookup(name)
		if err != nil {
			if name != pending {
				return false, err
			}
			delete(groups, name)
			continue
		}
		if !slices.EqualFunc(base.Columns, g.table.Columns, func(a, b schema.Column) bool {
			return a.Name == b.Name && a.Type == b.Type
		}) {
			return false, fmt.Errorf("row definition does not match table %q", name)
		}
		if err := db.catalog.Drop(name); err != nil {
			return false, err
		}
		if err := db.catalog.Register(g.table); err != nil {
			return false, err
		}
	}
	db.rows, db.rowBytes = groups, data
	return pending != "", nil
}
