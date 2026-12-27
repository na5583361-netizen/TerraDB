// Package sql parses TerraDB's SQL subset without opening a database.
package sql

import "github.com/na5583361-netizen/TerraDB/internal/schema"

// Statement is the root of one syntax tree. Parse never resolves a name or
// checks a row against a catalog.
type Statement interface {
	Kind() string
}

// Transaction control statements have no arguments.
type Begin struct{}
type Commit struct{}
type Rollback struct{}

// Explain keeps the query intact for planning without execution.
type Explain struct {
	Statement Statement `json:"statement"`
}

type CreateTable struct {
	Table   string      `json:"table"`
	Columns []ColumnDef `json:"columns"`
}

type ColumnDef struct {
	Name       string      `json:"name"`
	Type       schema.Type `json:"type"`
	PrimaryKey bool        `json:"primaryKey,omitempty"`
	NotNull    bool        `json:"notNull,omitempty"`
}

type DropTable struct {
	Table string `json:"table"`
}

type Insert struct {
	Table   string    `json:"table"`
	Columns []string  `json:"columns,omitempty"` // nil means declaration order
	Values  []Literal `json:"values"`
}

type Select struct {
	Table   string      `json:"table"`
	Columns []string    `json:"columns"` // "*" alone denotes all columns
	Where   Condition   `json:"where,omitempty"`
	OrderBy []OrderTerm `json:"orderBy,omitempty"`
	Limit   *int64      `json:"limit,omitempty"` // nil distinguishes omission from LIMIT 0
}

type OrderTerm struct {
	Column    string `json:"column"`
	Direction string `json:"direction"` // ASC (default) or DESC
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

func (Begin) Kind() string       { return "BEGIN" }
func (Commit) Kind() string      { return "COMMIT" }
func (Rollback) Kind() string    { return "ROLLBACK" }
func (Explain) Kind() string     { return "EXPLAIN" }
func (CreateTable) Kind() string { return "CREATE TABLE" }
func (DropTable) Kind() string   { return "DROP TABLE" }
func (Insert) Kind() string      { return "INSERT" }
func (Select) Kind() string      { return "SELECT" }
func (Update) Kind() string      { return "UPDATE" }
func (Delete) Kind() string      { return "DELETE" }

// Literal.Value is a string, int64 or bool. The zero Literal denotes SQL
// NULL, distinct from the string 'NULL' and the empty string.
type Literal struct {
	Type  schema.Type `json:"type"`
	Value any         `json:"value"`
}

// Condition is a comparison, a null test or a logical combination of two conditions.
type Condition interface {
	condition()
}

type Comparison struct {
	Column   string  `json:"column"`
	Operator string  `json:"operator"`
	Value    Literal `json:"value"`
}

// NullTest has no right-hand literal. In contrast, x = NULL is a Comparison.
type NullTest struct {
	Column   string `json:"column"`
	Operator string `json:"operator"` // IS NULL or IS NOT NULL
}

type Logical struct {
	Operator string    `json:"operator"`
	Left     Condition `json:"left"`
	Right    Condition `json:"right"`
}

func (Comparison) condition() {}
func (NullTest) condition()   {}
func (Logical) condition()    {}
