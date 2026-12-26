// Package sql parses TerraDB's SQL subset without opening a database.
package sql

import "github.com/na5583361-netizen/TerraDB/internal/schema"

// Statement is the root of one syntax tree. Parse never resolves a name or
// checks a row against a catalog.
type Statement interface {
	Kind() string
}

type CreateTable struct {
	Table   string      `json:"table"`
	Columns []ColumnDef `json:"columns"`
}

type ColumnDef struct {
	Name string      `json:"name"`
	Type schema.Type `json:"type"`
}

type Insert struct {
	Table   string    `json:"table"`
	Columns []string  `json:"columns,omitempty"` // nil means declaration order
	Values  []Literal `json:"values"`
}

type Select struct {
	Table   string    `json:"table"`
	Columns []string  `json:"columns"` // "*" alone denotes all columns
	Where   Condition `json:"where,omitempty"`
}

type Update struct {
	Table       string       `json:"table"`
	Assignments []Assignment `json:"assignments"`
	Where       Condition    `json:"where,omitempty"`
}

type Assignment struct {
	Column string  `json:"column"`
	Value  Literal `json:"value"`
}

type Delete struct {
	Table string    `json:"table"`
	Where Condition `json:"where,omitempty"`
}

func (CreateTable) Kind() string { return "CREATE TABLE" }
func (Insert) Kind() string      { return "INSERT" }
func (Select) Kind() string      { return "SELECT" }
func (Update) Kind() string      { return "UPDATE" }
func (Delete) Kind() string      { return "DELETE" }

// Literal.Value uses the exact Go types accepted by schema.ValidateRow:
// string, int64 or bool. Quoted digits are always strings.
type Literal struct {
	Type  schema.Type `json:"type"`
	Value any         `json:"value"`
}

// Condition is a comparison or a logical combination of two conditions.
type Condition interface {
	condition()
}

type Comparison struct {
	Column   string  `json:"column"`
	Operator string  `json:"operator"`
	Value    Literal `json:"value"`
}

type Logical struct {
	Operator string    `json:"operator"`
	Left     Condition `json:"left"`
	Right    Condition `json:"right"`
}

func (Comparison) condition() {}
func (Logical) condition()    {}
