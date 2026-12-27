// Package executor resolves and executes a single TerraDB SQL syntax tree.
package executor

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// ErrInvalid and schema.ErrInvalid indicate a rejected statement. Storage
// failures propagate separately so callers can stop the session.
var ErrInvalid = errors.New("execution")

// Result carries either a table for display or a mutation count.
type Result struct {
	Columns      []string // SELECT and EXPLAIN, even if no rows match
	Rows         [][]any
	RowsAffected int // INSERT, UPDATE and DELETE count matched rows
}

// Execute takes the statement returned by sql.Parse. An error never returns a
// partial result. EXPLAIN only builds the plan, so it cannot change data.
func Execute(db *storage.DB, stmt sql.Statement) (Result, error) {
	switch s := stmt.(type) {
	case sql.CreateTable:
		t := schema.Table{Name: s.Table, Columns: make([]schema.Column, len(s.Columns))}
		for i, c := range s.Columns {
			t.Columns[i] = schema.Column{
				Name: c.Name, Type: c.Type,
				PrimaryKey: c.PrimaryKey, Nullable: !c.PrimaryKey && !c.NotNull,
			}
		}
		return Result{}, db.DefineTable(t)
	case sql.DropTable:
		return Result{}, db.DropTable(s.Table)
	case sql.Insert:
		return insert(db, s)
	case sql.Explain:
		p, err := buildPlan(db, s.Statement)
		if err != nil {
			return Result{}, err
		}
		return p.explain(), nil
	default:
		p, err := buildPlan(db, stmt)
		if err != nil {
			return Result{}, err
		}
		return p.run(db)
	}
}

// Don't keep a long SQL input alive for the lifetime of a short string value.
func storedValue(value any) any {
	if s, ok := value.(string); ok {
		return strings.Clone(s)
	}
	return value
}

func insert(db *storage.DB, s sql.Insert) (Result, error) {
	t, err := bindTable(db, s.Table)
	if err != nil {
		return Result{}, err
	}
	names := s.Columns
	if names == nil {
		names = t.names()
	}
	indexes, err := t.resolveList(names)
	if err != nil {
		return Result{}, err
	}
	if len(indexes) == 0 || len(indexes) != len(s.Values) {
		return Result{}, fmt.Errorf("%w: INSERT into %q specifies %d columns but %d values", ErrInvalid, t.Name, len(indexes), len(s.Values))
	}
	// Start with NULLs in declaration order. ValidateRow rejects missing
	// required columns as well as type mismatches.
	row := make([]any, len(t.Columns))
	for i, j := range indexes {
		row[j] = storedValue(s.Values[i].Value)
	}
	if err := db.ValidateRow(t.Name, row); err != nil {
		return Result{}, err
	}
	rows, err := db.Rows(t.Name)
	if err != nil {
		return Result{}, err
	}
	if err := db.ReplaceRows(t.Name, append(rows, row)); err != nil {
		return Result{}, err
	}
	return Result{RowsAffected: 1}, nil
}

// scan returns a private snapshot and the positions that passed WHERE. A point
// SELECT needs just one row. Writes stage a complete snapshot for ReplaceRows.
func (p *plan) scan(db *storage.DB) ([][]any, []int, error) {
	if p.key != nil {
		pos, row, ok, err := db.LookupPrimary(p.table, p.key.Value.Value)
		if err != nil || !ok || !p.filter(row) {
			return nil, nil, err
		}
		if p.kind == "SELECT" {
			return [][]any{row}, []int{0}, nil
		}
		rows, err := db.Rows(p.table)
		return rows, []int{pos}, err
	}
	rows, err := db.Rows(p.table)
	if err != nil {
		return nil, nil, err
	}
	var matches []int
	for i, row := range rows {
		if p.filter == nil || p.filter(row) {
			matches = append(matches, i)
		}
	}
	return rows, matches, nil
}

func (p *plan) run(db *storage.DB) (Result, error) {
	rows, matches, err := p.scan(db)
	if err != nil {
		return Result{}, err
	}
	if p.kind == "SELECT" {
		return p.selectRows(rows, matches), nil
	}
	if len(matches) == 0 {
		return Result{}, nil
	}

	// Stage every change before publishing. DELETE copies the gaps between
	// matches in ascending position order, preserving the other rows' order.
	switch p.kind {
	case "UPDATE":
		for _, i := range matches {
			for _, a := range p.set {
				rows[i][a.index] = a.value
			}
		}
	case "DELETE":
		next := rows[:0]
		start := 0
		for _, i := range matches {
			next = append(next, rows[start:i]...)
			start = i + 1
		}
		rows = append(next, rows[start:]...)
	}
	if err := db.ReplaceRows(p.table, rows); err != nil {
		return Result{}, err
	}
	return Result{RowsAffected: len(matches)}, nil
}

func (p *plan) selectRows(rows [][]any, matches []int) Result {
	// Sort before projecting so non-output columns are available. Equal keys
	// retain insertion order. Only the selected positions move.
	if len(p.order) > 0 {
		slices.SortStableFunc(matches, func(a, b int) int {
			for _, key := range p.order {
				if n := compare(rows[a][key.index], rows[b][key.index]); n != 0 {
					if key.desc {
						return -n
					}
					return n
				}
			}
			return 0
		})
	}
	if p.limit != nil && *p.limit < int64(len(matches)) {
		matches = matches[:*p.limit]
	}
	result := Result{Columns: p.columns, Rows: make([][]any, len(matches))}
	for i, pos := range matches {
		result.Rows[i] = make([]any, len(p.projection))
		for k, j := range p.projection {
			result.Rows[i][k] = rows[pos][j]
		}
	}
	return result
}
