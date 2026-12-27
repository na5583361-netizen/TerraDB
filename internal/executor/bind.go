package executor

import (
	"cmp"
	"fmt"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// Resolve names once per statement. Row evaluation uses only column indexes.
type table struct {
	schema.Table
	positions map[string]int
}

func bindTable(db storage.View, name string) (table, error) {
	t, err := db.DescribeTable(name)
	if err != nil {
		return table{}, err
	}
	positions := make(map[string]int, len(t.Columns))
	for i, c := range t.Columns {
		positions[c.Name] = i
	}
	return table{t, positions}, nil
}

func (t table) names() []string {
	names := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		names[i] = c.Name
	}
	return names
}

func (t table) resolve(name string) (int, error) {
	i, ok := t.positions[name]
	if !ok {
		return 0, fmt.Errorf("%w: column %q not found in table %q", ErrInvalid, name, t.Name)
	}
	return i, nil
}

func (t table) resolveList(names []string) ([]int, error) {
	indexes := make([]int, len(names))
	seen := make([]bool, len(t.Columns))
	for i, name := range names {
		j, err := t.resolve(name)
		if err != nil {
			return nil, err
		}
		if seen[j] {
			return nil, fmt.Errorf("%w: duplicate column %q", ErrInvalid, name)
		}
		seen[j] = true
		indexes[i] = j
	}
	return indexes, nil
}

type predicate func([]any) bool

// Bind both sides up front, even for an empty table. Only evaluation may
// short-circuit, never the checks for missing columns or incompatible types.
func (t table) bindCondition(expr sql.Condition) (predicate, error) {
	switch e := expr.(type) {
	case sql.Logical:
		left, err := t.bindCondition(e.Left)
		if err != nil {
			return nil, err
		}
		right, err := t.bindCondition(e.Right)
		if err != nil {
			return nil, err
		}
		switch e.Operator {
		case "AND":
			return func(row []any) bool { return left(row) && right(row) }, nil
		case "OR":
			return func(row []any) bool { return left(row) || right(row) }, nil
		}
	case sql.NullTest:
		j, err := t.resolve(e.Column)
		if err != nil {
			return nil, err
		}
		switch e.Operator {
		case "IS NULL":
			return func(row []any) bool { return row[j] == nil }, nil
		case "IS NOT NULL":
			return func(row []any) bool { return row[j] != nil }, nil
		}
	case sql.Comparison:
		j, err := t.resolve(e.Column)
		if err != nil {
			return nil, err
		}
		value := e.Value.Value
		if value != nil {
			if err := t.Columns[j].Validate(value); err != nil {
				return nil, err
			}
		}
		if test, ok := comparisons[e.Operator]; ok {
			// WHERE keeps only TRUE. For AND/OR without logical NOT, tracking
			// whether each branch is TRUE suffices even when UNKNOWN occurs.
			return func(row []any) bool {
				return value != nil && row[j] != nil && test(compare(row[j], value))
			}, nil
		}
	}
	return nil, fmt.Errorf("%w: invalid WHERE condition", ErrInvalid)
}

var comparisons = map[string]func(int) bool{
	"=":  func(n int) bool { return n == 0 },
	"!=": func(n int) bool { return n != 0 },
	"<>": func(n int) bool { return n != 0 },
	"<":  func(n int) bool { return n < 0 },
	"<=": func(n int) bool { return n <= 0 },
	">":  func(n int) bool { return n > 0 },
	">=": func(n int) bool { return n >= 0 },
}

// ORDER BY places NULL below all non-NULL values. WHERE handles NULL separately.
func compare(a, b any) int {
	if a == nil {
		if b == nil {
			return 0
		}
		return -1
	}
	if b == nil {
		return 1
	}
	switch x := a.(type) {
	case int64:
		return cmp.Compare(x, b.(int64))
	case string:
		return cmp.Compare(x, b.(string))
	case bool:
		if x == b.(bool) {
			return 0
		}
		if x {
			return 1
		}
		return -1
	default:
		panic("invalid value after schema validation")
	}
}
