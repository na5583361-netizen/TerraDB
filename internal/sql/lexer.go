package sql

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Position uses a zero-based byte offset and one-based line and rune numbers.
// LF starts a line. A tab counts as one rune.
type Position struct {
	Offset, Line, Column int
}

// Error locates the first lexical or syntax error in the SQL input.
type Error struct {
	Pos     Position
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("sql at line %d, column %d: %s", e.Pos.Line, e.Pos.Column, e.Message)
}

const (
	// MaxInputBytes also bounds SQL supplied directly through the Go API.
	MaxInputBytes = 17 << 20

	Identifier = "identifier"
	Integer    = "integer"
	String     = "string"
	EOF        = "EOF"
)

type Token struct {
	Kind string // One of the constants above, an uppercase keyword or a symbol.
	Text string // Original spelling, including any quotes and sign.
	Pos  Position
}

// Lexer reads one token at a time without building a token list.
type Lexer struct {
	input string
	pos   Position
}

func NewLexer(input string) *Lexer {
	return &Lexer{input: input, pos: Position{Line: 1, Column: 1}}
}

func (l *Lexer) peek() (rune, int) {
	return utf8.DecodeRuneInString(l.input[l.pos.Offset:])
}

func (l *Lexer) advance(r rune, size int) {
	l.pos.Offset += size
	l.pos.Column++
	if r == '\n' {
		l.pos.Line++
		l.pos.Column = 1
	}
}

// match consumes a single ASCII character if present.
func (l *Lexer) match(c byte) bool {
	if l.pos.Offset == len(l.input) || l.input[l.pos.Offset] != c {
		return false
	}
	l.advance(rune(c), 1)
	return true
}

func wordStart(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func wordPart(r rune) bool {
	return wordStart(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

func decimalDigit(r rune) bool {
	return '0' <= r && r <= '9'
}

func asciiWord(text string) string {
	// A Unicode case fold could turn a valid identifier such as ſet into SET.
	if strings.IndexFunc(text, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
		return ""
	}
	return strings.ToUpper(text)
}

func wordKind(text string) string {
	switch upper := asciiWord(text); upper {
	case "CREATE", "DROP", "TABLE", "INSERT", "INTO", "VALUES", "SELECT", "FROM",
		"UPDATE", "SET", "DELETE", "WHERE", "STRING", "INT", "BOOL",
		"TRUE", "FALSE", "AND", "OR", "IS", "NOT", "NULL",
		"ORDER", "BY", "ASC", "DESC", "LIMIT":
		return upper
	}
	return Identifier
}

// Next returns a stable EOF at the end of input. Stop on the first error.
func (l *Lexer) Next() (Token, error) {
	if len(l.input) > MaxInputBytes {
		return Token{}, &Error{l.pos, "SQL input exceeds 17 MiB"}
	}
	r, size := l.peek()
	for unicode.IsSpace(r) {
		l.advance(r, size)
		r, size = l.peek()
	}
	start := l.pos
	if size == 0 {
		return Token{Kind: EOF, Pos: start}, nil
	}
	if r == utf8.RuneError && size == 1 {
		return Token{}, &Error{start, "invalid UTF-8"}
	}
	l.advance(r, size)
	var kind string
	switch {
	case wordStart(r):
		for {
			c, n := l.peek()
			if !wordPart(c) {
				break
			}
			l.advance(c, n)
		}
		kind = wordKind(l.input[start.Offset:l.pos.Offset])
	case r == '\'' || r == '"':
		kind = String
		if r == '"' {
			kind = Identifier
		}
		if err := l.quoted(r, start); err != nil {
			return Token{}, err
		}
	case r == '+' || r == '-' || decimalDigit(r):
		kind = Integer
		c, _ := l.peek()
		if (r == '+' || r == '-') && !decimalDigit(c) {
			return Token{}, &Error{start, "expected digits after sign"}
		}
		for decimalDigit(c) {
			l.advance(c, 1)
			c, _ = l.peek()
		}
		if wordPart(c) {
			return Token{}, &Error{l.pos, "expected separator after integer"}
		}
	case strings.ContainsRune("(),;*=<>!", r):
		switch r {
		case '!':
			if !l.match('=') {
				return Token{}, &Error{start, "expected !="}
			}
		case '<':
			if !l.match('=') {
				l.match('>')
			}
		case '>':
			l.match('=')
		}
		kind = l.input[start.Offset:l.pos.Offset]
	default:
		return Token{}, &Error{start, fmt.Sprintf("unexpected character %q", r)}
	}
	return Token{Kind: kind, Text: l.input[start.Offset:l.pos.Offset], Pos: start}, nil
}

func (l *Lexer) quoted(quote rune, start Position) error {
	for l.pos.Offset < len(l.input) {
		r, n := l.peek()
		if r == utf8.RuneError && n == 1 {
			return &Error{l.pos, "invalid UTF-8"}
		}
		l.advance(r, n)
		// Two adjacent quotes encode one literal quote.
		if r == quote && !l.match(byte(quote)) {
			return nil
		}
	}
	if quote == '"' {
		return &Error{start, "unterminated quoted identifier"}
	}
	return &Error{start, "unterminated string"}
}
