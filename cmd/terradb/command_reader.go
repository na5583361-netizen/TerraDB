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
// incomplete, allow a read-only command to start a fresh line.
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
	tooLong := false
	for {
		part, err := readCommand(r.reader)
		if err == io.EOF {
			break
		}
		if err == errLineTooLong {
			tooLong = true
			continue
		}
		if err != nil {
			return "", err
		}
		if resumesSession(part) {
			r.pending = part
			break
		}
		if stmt.Len()+1+len(part) > maxLineSize {
			tooLong = true
		}
		if !tooLong {
			stmt.WriteByte('\n')
			stmt.WriteString(part)
		}
		if strings.ContainsAny(part, ");") {
			break
		}
	}
	if tooLong {
		return "", errLineTooLong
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

// Never dispatch a possible write (such as "SET TEXT NOT NULL," or
// "DELETE INT") as a separate command inside a malformed CREATE TABLE.
// Keep draining an oversized statement under the same rule.
func resumesSession(part string) bool {
	word, args := cutWord(part)
	switch strings.ToUpper(word) {
	case "HELP", "EXIT", "KEYS", "COUNT", "STATS", "TABLES":
		return args == ""
	case "GET", "EXISTS", "RANGE", "DESCRIBE", "VALIDATE", "EXPLAIN", "LEX", "PARSE":
		// A quoted column name avoids ambiguity with e.g. GET INT.
		text := strings.TrimSpace(part)
		return !strings.HasSuffix(text, ",") && !strings.HasSuffix(text, ")")
	default:
		return firstSQLToken(part) == "SELECT"
	}
}
