package executor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// SELECT, UPDATE and DELETE share one access path and predicate. Only
// SELECT may sort, limit and project. Only UPDATE carries assignments.
type plan struct {
	kind, table string
	key         *sql.Comparison // nil means table scan
	filter      predicate
	order       []sortKey
	limit       *int64
	columns     []string
	projection  []int
	set         []assignment
}

type sortKey struct {
	index int
	desc  bool
}

type assignment struct {
	index int
	value any
}

func buildPlan(db storage.View, stmt sql.Statement) (*plan, error) {
	var name string
	var where sql.Condition
	switch s := stmt.(type) {
	case sql.Select:
		name, where = s.Table, s.Where
	case sql.Update:
		name, where = s.Table, s.Where
	case sql.Delete:
		name, where = s.Table, s.Where
	default:
		return nil, fmt.Errorf("%w: expected SELECT, UPDATE or DELETE", ErrInvalid)
	}

	t, err := bindTable(db, name)
	if err != nil {
		return nil, err
	}
	p := &plan{kind: stmt.Kind(), table: name}
	if where != nil {
		p.filter, err = t.bindCondition(where)
		if err != nil {
			return nil, err
		}
		p.key = t.primaryMatch(where)
	} else if p.kind != "SELECT" {
		return nil, fmt.Errorf("%w: %s requires WHERE", ErrInvalid, p.kind)
	}
	switch s := stmt.(type) {
	case sql.Select:
		err = p.bindSelect(t, s)
	case sql.Update:
		err = p.bindUpdate(t, s)
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// A primary key equality under AND is mandatory. Do not descend into OR:
// other rows could satisfy another branch. Always recheck the entire filter.
func (t table) primaryMatch(expr sql.Condition) *sql.Comparison {
	switch e := expr.(type) {
	case sql.Comparison:
		if e.Operator == "=" && e.Value.Value != nil && t.Columns[t.positions[e.Column]].PrimaryKey {
			return &e
		}
	case sql.Logical:
		if e.Operator == "AND" {
			if key := t.primaryMatch(e.Left); key != nil {
				return key
			}
			return t.primaryMatch(e.Right)
		}
	}
	return nil
}

func (p *plan) bindSelect(t table, s sql.Select) error {
	if len(s.Columns) == 0 {
		return fmt.Errorf("%w: SELECT requires columns", ErrInvalid)
	}
	p.columns = slices.Clone(s.Columns)
	if len(p.columns) == 1 && p.columns[0] == "*" {
		p.columns = t.names()
	}
	projection, err := t.resolveList(p.columns)
	if err != nil {
		return err
	}
	p.projection = projection
	names := make([]string, len(s.OrderBy))
	for i, term := range s.OrderBy {
		if term.Direction != "ASC" && term.Direction != "DESC" {
			return fmt.Errorf("%w: expected ASC or DESC", ErrInvalid)
		}
		names[i] = term.Column
	}
	keys, err := t.resolveList(names)
	if err != nil {
		return err
	}
	for i, j := range keys {
		p.order = append(p.order, sortKey{j, s.OrderBy[i].Direction == "DESC"})
	}
	if s.Limit != nil && *s.Limit < 0 {
		return fmt.Errorf("%w: negative LIMIT", ErrInvalid)
	}
	p.limit = s.Limit
	return nil
}

func (p *plan) bindUpdate(t table, s sql.Update) error {
	if len(s.Assignments) == 0 {
		return fmt.Errorf("%w: UPDATE requires assignments", ErrInvalid)
	}
	names := make([]string, len(s.Assignments))
	for i, a := range s.Assignments {
		names[i] = a.Column
	}
	indexes, err := t.resolveList(names)
	if err != nil {
		return err
	}
	for i, j := range indexes {
		value := s.Assignments[i].Value.Value
		if err := t.Columns[j].Validate(value); err != nil {
			return err
		}
		p.set = append(p.set, assignment{j, storedValue(value)})
	}
	return nil
}

func (p *plan) explain() Result {
	result := Result{Columns: []string{"plan"}}
	step := func(text string) { result.Rows = append(result.Rows, []any{text}) }
	if p.key == nil {
		step("TableScan(" + p.table + ")")
	} else {
		step("PrimaryKeyLookup(" + p.table + "." + p.key.Column + ")")
	}
	if p.filter != nil {
		step("Filter")
	}
	if len(p.order) > 0 {
		step("Sort")
	}
	if p.limit != nil {
		step(fmt.Sprintf("Limit(%d)", *p.limit))
	}
	switch p.kind {
	case "SELECT":
		step("Project(" + strings.Join(p.columns, ", ") + ")")
	case "UPDATE":
		step("Update")
	case "DELETE":
		step("Delete")
	}
	return result
}
