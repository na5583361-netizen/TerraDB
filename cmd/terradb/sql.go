package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

// Use the lexer only for dispatch. Parse reports any syntax error.
func firstSQLToken(input string) string {
	token, _ := sql.NewLexer(input).Next()
	return token.Kind
}

// Invalid input is recoverable, but storage errors must stop the session.
func executeSQL(db *storage.DB, input string, out io.Writer) error {
	if input == "" {
		_, err := fmt.Fprintln(out, "ERR usage: SQL statement")
		return err
	}
	stmt, err := sql.Parse(input)
	if err != nil {
		_, writeErr := fmt.Fprintln(out, "ERR", err)
		return writeErr
	}
	result, err := executor.Execute(db, stmt)
	if errors.Is(err, schema.ErrInvalid) || errors.Is(err, executor.ErrInvalid) {
		_, writeErr := fmt.Fprintln(out, "ERR", err)
		return writeErr
	}
	if err != nil {
		return err
	}
	switch stmt.(type) {
	case sql.Select, sql.Explain:
		return printTable(out, result.Columns, result.Rows)
	case sql.CreateTable, sql.DropTable:
		_, err = fmt.Fprintln(out, "OK")
	default:
		_, err = fmt.Fprintln(out, "OK", result.RowsAffected)
	}
	return err
}

// Neither inspection command needs a database handle. Input errors are
// recoverable replies, while output errors stop the session.
func inspectSQL(command, input string, out io.Writer) error {
	if input == "" {
		_, err := fmt.Fprintln(out, "ERR usage:", command, "sql")
		return err
	}
	if command == "LEX" {
		return printTokens(input, out)
	}
	stmt, err := sql.Parse(input)
	if err != nil {
		_, writeErr := fmt.Fprintln(out, "ERR", err)
		return writeErr
	}
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false) // Keep comparison operators readable.
	return encoder.Encode(struct {
		Kind string        `json:"kind"`
		AST  sql.Statement `json:"ast"`
	}{stmt.Kind(), stmt})
}

// Buffer tokens so a lexical error produces only one error reply. Cap the
// diagnostic output for dense inputs such as a line of millions of commas.
const maxLexTokens = 20000

func printTokens(input string, out io.Writer) error {
	lexer := sql.NewLexer(input)
	var tokens []sql.Token
	for {
		tok, err := lexer.Next()
		if err != nil {
			_, writeErr := fmt.Fprintln(out, "ERR", err)
			return writeErr
		}
		if len(tokens) == maxLexTokens && tok.Kind != sql.EOF {
			_, err := fmt.Fprintf(out, "ERR LEX exceeds %d tokens\n", maxLexTokens)
			return err
		}
		tokens = append(tokens, tok)
		if tok.Kind == sql.EOF {
			break
		}
	}
	for _, tok := range tokens {
		if _, err := fmt.Fprintf(out, "%d:%d %s %q\n", tok.Pos.Line, tok.Pos.Column, tok.Kind, tok.Text); err != nil {
			return err
		}
	}
	return nil
}
