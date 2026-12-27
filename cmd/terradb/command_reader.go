package main

import (
	"bufio"
	"io"
	"strings"

	"github.com/na5583361-netizen/TerraDB/internal/sql"
)

type commandReader struct {
	reader  *bufio.Reader
	pending string
}

// Only a CREATE TABLE ending in '(' or ',' requests more input. Continue
// through column definitions and a closing ')'. If the statement is
// incomplete, leave the following command for the next call.
func (r *commandReader) next() (string, error) {
	line := r.pending
	r.pending = ""
	if line == "" {
		var err error
		line, err = readCommand(r.reader)
		if err != nil {
			return "", err
		}
	}
	if !startsCreate(line) {
		return line, nil
	}

	var stmt strings.Builder
	stmt.WriteString(line)
	for {
		part, err := readCommand(r.reader)
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		text := strings.TrimSpace(part)
		if text != "" && text[0] != ')' && !columnLine(text) {
			r.pending = part
			break
		}
		if stmt.Len()+1+len(part) > maxLineSize {
			return "", errLineTooLong
		}
		stmt.WriteByte('\n')
		stmt.WriteString(part)
		if strings.ContainsAny(part, ");") {
			break
		}
	}
	return stmt.String(), nil
}

func startsCreate(line string) bool {
	line = strings.TrimSpace(line)
	if !strings.HasSuffix(line, "(") && !strings.HasSuffix(line, ",") {
		return false
	}
	command, rest := cutWord(line)
	if strings.EqualFold(command, "SQL") {
		line = rest
	}
	lexer := sql.NewLexer(line)
	for _, kind := range []string{"CREATE", "TABLE", sql.Identifier, "("} {
		t, err := lexer.Next()
		if err != nil || t.Kind != kind {
			return false
		}
	}
	return !strings.ContainsAny(line, ");")
}

// This lookahead distinguishes a new CLI command from a column. sql.Parse
// remains responsible for checking the entire statement and constraints.
func columnLine(text string) bool {
	l := sql.NewLexer(text)
	name, _ := l.Next()
	if name.Kind != sql.Identifier {
		return false
	}
	typ, _ := l.Next()
	if typ.Kind == sql.EOF {
		return false
	}
	// Some CLI verbs are legal column names. Prefer a new command in an
	// ambiguous case (GET INT). Quoting the identifier forces a column.
	switch strings.ToUpper(name.Text) {
	case "GET", "EXISTS", "RANGE", "DEFINE", "DESCRIBE", "VALIDATE", "SQL", "EXPLAIN", "LEX", "PARSE":
		t, _ := l.Next()
		return t.Kind == "," || t.Kind == ")"
	}
	return true
}
