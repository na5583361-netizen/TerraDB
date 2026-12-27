package sql

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

// Parse accepts exactly one statement, optionally terminated by a semicolon.
// A malformed suffix invalidates the whole statement.
func Parse(input string) (Statement, error) {
	p := parser{lexer: NewLexer(input)}
	p.next()
	stmt := p.statement()
	p.accept(";")
	if p.err == nil && p.tok.Kind != EOF {
		p.expected("end of statement")
	}
	if p.err != nil {
		return nil, p.err
	}
	return stmt, nil
}

// Keep one lookahead token. The first error stops token consumption and
// makes further matches fail, so callers never skip past an error.
type parser struct {
	lexer       *Lexer
	tok         Token
	err         error
	comparisons int
}

func (p *parser) next() {
	if p.err == nil {
		p.tok, p.err = p.lexer.Next()
	}
}

func (p *parser) accept(kind string) bool {
	if p.err != nil || p.tok.Kind != kind {
		return false
	}
	p.next()
	return true
}

// New words like TEXT and KEY can also name existing tables and columns.
// Match only their unquoted spellings in the relevant grammar positions.
func (p *parser) acceptWord(word string) bool {
	return p.tok.Kind == Identifier && len(p.tok.Text) == len(word) &&
		asciiWord(p.tok.Text) == word && p.accept(Identifier)
}

func (p *parser) fail(message string) {
	if p.err == nil {
		p.err = &Error{p.tok.Pos, message}
	}
}

func (p *parser) expected(what string) {
	p.fail(fmt.Sprintf("expected %s, got %s", what, p.tok.Kind))
}

func (p *parser) require(kind string) {
	if !p.accept(kind) {
		p.expected(kind)
	}
}

func (p *parser) statement() Statement {
	switch {
	case p.acceptWord("BEGIN"):
		return Begin{}
	case p.acceptWord("COMMIT"):
		return Commit{}
	case p.acceptWord("ROLLBACK"):
		return Rollback{}
	case p.acceptWord("EXPLAIN"):
		// Check the next token first, so EXPLAIN can never nest.
		switch p.tok.Kind {
		case "SELECT", "UPDATE", "DELETE":
			return Explain{Statement: p.statement()}
		default:
			p.expected("SELECT, UPDATE or DELETE after EXPLAIN")
			return nil
		}
	case p.accept("CREATE"):
		p.require("TABLE")
		stmt := CreateTable{Table: p.name()}
		p.require("(")
		stmt.Columns = list(p, p.columnDef)
		p.require(")")
		return stmt
	case p.accept("DROP"):
		p.require("TABLE")
		return DropTable{Table: p.name()}
	case p.accept("INSERT"):
		p.require("INTO")
		stmt := Insert{Table: p.name()}
		if p.accept("(") {
			stmt.Columns = list(p, p.name)
			p.require(")")
		}
		p.require("VALUES")
		p.require("(")
		stmt.Values = list(p, p.literal)
		p.require(")")
		return stmt
	case p.accept("SELECT"):
		return p.selectStatement()
	case p.accept("UPDATE"):
		stmt := Update{Table: p.name()}
		p.require("SET")
		stmt.Assignments = list(p, p.assignment)
		stmt.Where = p.where()
		return stmt
	case p.accept("DELETE"):
		p.require("FROM")
		return Delete{Table: p.name(), Where: p.where()}
	default:
		p.expected("CREATE, DROP, INSERT, SELECT, UPDATE, DELETE, EXPLAIN, BEGIN, COMMIT or ROLLBACK")
		return nil
	}
}

func (p *parser) selectStatement() Select {
	var stmt Select
	if p.accept("*") {
		stmt.Columns = []string{"*"}
	} else {
		stmt.Columns = list(p, p.name)
	}
	p.require("FROM")
	stmt.Table = p.name()
	stmt.Where = p.where()
	if p.accept("ORDER") {
		p.require("BY")
		stmt.OrderBy = list(p, p.orderTerm)
	}
	if p.accept("LIMIT") {
		stmt.Limit = p.limit()
	}
	return stmt
}

func (p *parser) orderTerm() OrderTerm {
	term := OrderTerm{Column: p.name(), Direction: "ASC"}
	if p.accept("DESC") {
		term.Direction = "DESC"
	} else {
		p.accept("ASC")
	}
	return term
}

func (p *parser) limit() *int64 {
	if p.tok.Kind != Integer {
		p.expected("non-negative integer after LIMIT")
		return nil
	}
	// LIMIT takes decimal digits only, within the positive half of int64.
	n, err := strconv.ParseUint(p.tok.Text, 10, 63)
	if err != nil {
		p.fail("LIMIT must be decimal digits in the range 0 to 9223372036854775807")
		return nil
	}
	p.next()
	limit := int64(n)
	return &limit
}

// All comma-separated lists are nonempty and follow the schema's row limit.
func list[T any](p *parser, item func() T) []T {
	var items []T
	for p.err == nil {
		if len(items) == schema.MaxColumns {
			p.fail(fmt.Sprintf("expected at most %d items", schema.MaxColumns))
			break
		}
		items = append(items, item())
		if !p.accept(",") {
			break
		}
	}
	return items
}

func (p *parser) name() string {
	if p.tok.Kind != Identifier {
		p.expected("identifier")
		return ""
	}
	name := p.tok.Text
	if name[0] == '"' {
		// Quoting permits keywords. Embedded quotes, even doubled, are
		// outside the schema's identifier alphabet.
		name = name[1 : len(name)-1]
	}
	if !schema.ValidName(name) {
		p.fail(fmt.Sprintf("invalid identifier (use a schema name of at most %d bytes)", schema.MaxNameBytes))
		return ""
	}
	p.next()
	return name
}

func (p *parser) columnDef() ColumnDef {
	col := ColumnDef{Name: p.name()}
	switch {
	case p.accept("STRING"), p.acceptWord("TEXT"):
		col.Type = schema.String
	case p.accept("INT"), p.acceptWord("INTEGER"):
		col.Type = schema.Int
	case p.accept("BOOL"), p.acceptWord("BOOLEAN"):
		col.Type = schema.Bool
	default:
		p.expected("STRING, TEXT, INT, INTEGER, BOOL or BOOLEAN")
	}
	// The two constraints may appear in either order, once each.
	for p.err == nil {
		switch {
		case !col.PrimaryKey && p.acceptWord("PRIMARY"):
			if !p.acceptWord("KEY") {
				p.expected("KEY after PRIMARY")
			}
			col.PrimaryKey = true
		case !col.NotNull && p.accept("NOT"):
			p.require("NULL")
			col.NotNull = true
		default:
			return col
		}
	}
	return col
}

func (p *parser) assignment() Assignment {
	name := p.name()
	p.require("=")
	return Assignment{Column: name, Value: p.literal()}
}

func (p *parser) literal() Literal {
	t := p.tok
	var value Literal
	switch t.Kind {
	case String:
		value = Literal{schema.String, strings.ReplaceAll(t.Text[1:len(t.Text)-1], "''", "'")}
	case Integer:
		n, err := strconv.ParseInt(t.Text, 10, 64)
		if err != nil {
			p.fail("integer outside int64 range")
			return Literal{}
		}
		value = Literal{schema.Int, n}
	case "TRUE", "FALSE":
		value = Literal{schema.Bool, t.Kind == "TRUE"}
	case "NULL":
		value = Literal{}
	default:
		p.expected("string, integer, TRUE, FALSE or NULL")
		return Literal{}
	}
	p.next()
	return value
}
