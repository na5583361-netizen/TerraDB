package sql

import "fmt"

// Bound both parser recursion and the depth of a left-associated AST.
const (
	maxNesting     = 32
	maxComparisons = 256
)

func (p *parser) where() Condition {
	if !p.accept("WHERE") {
		return nil
	}
	return p.disjunction(0)
}

// AND binds more tightly than OR. Both operators associate to the left.
func (p *parser) disjunction(depth int) Condition {
	left := p.conjunction(depth)
	for p.accept("OR") {
		left = Logical{"OR", left, p.conjunction(depth)}
	}
	return left
}

func (p *parser) conjunction(depth int) Condition {
	left := p.predicate(depth)
	for p.accept("AND") {
		left = Logical{"AND", left, p.predicate(depth)}
	}
	return left
}

func (p *parser) predicate(depth int) Condition {
	if p.tok.Kind == "(" {
		if depth >= maxNesting {
			p.fail(fmt.Sprintf("WHERE allows at most %d nested parentheses", maxNesting))
			return nil
		}
		p.next()
		inner := p.disjunction(depth + 1)
		p.require(")")
		return inner
	}
	if p.comparisons >= maxComparisons {
		p.fail(fmt.Sprintf("WHERE allows at most %d comparisons", maxComparisons))
		return nil
	}
	p.comparisons++
	column := p.name()
	if p.accept("IS") {
		op := "IS NULL"
		if p.accept("NOT") {
			op = "IS NOT NULL"
		}
		p.require("NULL")
		return NullTest{column, op}
	}
	op := p.tok.Kind
	switch op {
	case "=", "!=", "<>", "<", "<=", ">", ">=":
		p.next()
	default:
		p.expected("comparison operator")
		return nil
	}
	return Comparison{column, op, p.literal()}
}
