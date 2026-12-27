// Package schema defines tables and validates positional rows without doing I/O.
package schema

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bound the work and memory needed to load a complete catalog.
const (
	MaxNameBytes = 255
	MaxColumns   = 256
	MaxTables    = 256
)

type Type string

const (
	String Type = "STRING"
	Int    Type = "INT"
	Bool   Type = "BOOL"
)

type Column struct {
	Name       string
	Type       Type
	PrimaryKey bool
	Nullable   bool
}

type Table struct {
	Name    string
	Columns []Column // declaration order, also the order of values in a row
}

// ErrInvalid distinguishes rejected input from a storage failure.
var ErrInvalid = errors.New("schema")

// ValidName reports whether a table or column name fits the schema format.
func ValidName(name string) bool {
	if len(name) == 0 || len(name) > MaxNameBytes || !utf8.ValidString(name) {
		return false
	}
	for i, r := range name {
		if r == '_' || unicode.IsLetter(r) {
			continue
		}
		if i == 0 || !(unicode.IsDigit(r) || unicode.IsMark(r)) {
			return false
		}
	}
	return true
}

func (t Table) validate() error {
	if !ValidName(t.Name) {
		return fmt.Errorf("%w: invalid table name", ErrInvalid)
	}
	if len(t.Columns) == 0 || len(t.Columns) > MaxColumns {
		return fmt.Errorf("%w: expected 1 to %d columns", ErrInvalid, MaxColumns)
	}
	seen := make(map[string]bool, len(t.Columns))
	hasKey := false
	for i, col := range t.Columns {
		if !ValidName(col.Name) {
			return fmt.Errorf("%w: invalid name for column %d", ErrInvalid, i+1)
		}
		if seen[col.Name] {
			return fmt.Errorf("%w: duplicate column %q", ErrInvalid, col.Name)
		}
		seen[col.Name] = true
		if col.PrimaryKey {
			if hasKey || col.Nullable {
				return fmt.Errorf("%w: only one non-null PRIMARY KEY is allowed", ErrInvalid)
			}
			hasKey = true
		}
		switch col.Type {
		case String, Int, Bool:
		default:
			return fmt.Errorf("%w: unknown type for column %q (use STRING, INT or BOOL)", ErrInvalid, col.Name)
		}
	}
	return nil
}

// Catalog owns its definitions. Its zero value is ready for use.
type Catalog struct {
	tables map[string]Table
}

// Clone lets the storage layer stage a registration before publishing it.
// Existing definitions are immutable and can be shared.
func (c Catalog) Clone() Catalog {
	return Catalog{tables: maps.Clone(c.tables)}
}

func (c *Catalog) Register(t Table) error {
	if err := t.validate(); err != nil {
		return err
	}
	if _, ok := c.tables[t.Name]; ok {
		return fmt.Errorf("%w: table %q already exists", ErrInvalid, t.Name)
	}
	if len(c.tables) >= MaxTables {
		return fmt.Errorf("%w: at most %d tables allowed", ErrInvalid, MaxTables)
	}
	if c.tables == nil {
		c.tables = make(map[string]Table)
	}
	// Keep neither the caller's slice nor substrings of a large command line.
	t.Name = strings.Clone(t.Name)
	t.Columns = slices.Clone(t.Columns)
	for i, col := range t.Columns {
		t.Columns[i].Name = strings.Clone(col.Name)
		t.Columns[i].Type = Type(strings.Clone(string(col.Type)))
	}
	c.tables[t.Name] = t
	return nil
}

// Drop removes the definition from a staged catalog.
func (c *Catalog) Drop(name string) error {
	if _, err := c.lookup(name); err != nil {
		return err
	}
	delete(c.tables, name)
	return nil
}

// Len is the number of registered tables.
func (c Catalog) Len() int { return len(c.tables) }

// Names returns the table names in Go string order.
func (c Catalog) Names() []string {
	return slices.Sorted(maps.Keys(c.tables))
}

func (c Catalog) lookup(name string) (Table, error) {
	t, ok := c.tables[name]
	if !ok {
		if !ValidName(name) {
			return Table{}, fmt.Errorf("%w: invalid table name", ErrInvalid)
		}
		return Table{}, fmt.Errorf("%w: table %q not found", ErrInvalid, name)
	}
	return t, nil
}

// Lookup returns a snapshot so callers cannot change registered columns.
func (c Catalog) Lookup(name string) (Table, error) {
	t, err := c.lookup(name)
	t.Columns = slices.Clone(t.Columns)
	return t, err
}

// ValidateRow checks a complete row. Only nullable columns admit nil.
func (c Catalog) ValidateRow(name string, values []any) error {
	t, err := c.lookup(name)
	if err != nil {
		return err
	}
	return t.ValidateRow(values)
}

// ValidateRow checks values in declaration order without converting types.
func (t Table) ValidateRow(values []any) error {
	if len(values) != len(t.Columns) {
		return fmt.Errorf("%w: wrong value count for table %q: expected %d, got %d", ErrInvalid, t.Name, len(t.Columns), len(values))
	}
	for i, col := range t.Columns {
		if err := col.Validate(values[i]); err != nil {
			return err
		}
	}
	return nil
}

// Validate also checks literals bound to a column before the first row is read.
func (col Column) Validate(value any) error {
	if value == nil {
		if col.Nullable {
			return nil
		}
		return fmt.Errorf("%w: column %q does not allow NULL", ErrInvalid, col.Name)
	}
	var ok bool
	switch col.Type {
	case String:
		var s string
		s, ok = value.(string)
		ok = ok && utf8.ValidString(s)
	case Int:
		_, ok = value.(int64)
	case Bool:
		_, ok = value.(bool)
	}
	if !ok {
		return fmt.Errorf("%w: column %q expects %s", ErrInvalid, col.Name, col.Type)
	}
	return nil
}
