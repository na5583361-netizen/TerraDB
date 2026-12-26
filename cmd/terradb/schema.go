package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

func parseColumns(args string) ([]schema.Column, error) {
	var columns []schema.Column
	for args != "" {
		if len(columns) == schema.MaxColumns {
			return nil, fmt.Errorf("at most %d columns allowed", schema.MaxColumns)
		}
		word, rest := cutWord(args)
		name, kind, ok := strings.Cut(word, ":")
		if !ok || name == "" || kind == "" || strings.Contains(kind, ":") {
			return nil, fmt.Errorf("column %d: expected name:TYPE", len(columns)+1)
		}
		// Only ASCII type keywords are case-insensitive. Preserve names exactly.
		if strings.IndexFunc(kind, func(r rune) bool { return r > unicode.MaxASCII }) >= 0 {
			return nil, fmt.Errorf("column %d: expected STRING, INT or BOOL", len(columns)+1)
		}
		columns = append(columns, schema.Column{Name: name, Type: schema.Type(strings.ToUpper(kind))})
		args = rest
	}
	return columns, nil
}

// Only VALIDATE interprets literals. SET still treats quotes and escapes as data.
func parseValues(args string) ([]any, error) {
	var values []any
	for args != "" {
		if len(values) == schema.MaxColumns {
			return nil, fmt.Errorf("at most %d values allowed", schema.MaxColumns)
		}
		value, rest, err := cutValue(args)
		if err != nil {
			return nil, fmt.Errorf("value %d: %w", len(values)+1, err)
		}
		values = append(values, value)
		args = rest
	}
	return values, nil
}

// cutValue expects a nonempty argument starting at the next literal.
func cutValue(args string) (any, string, error) {
	if args[0] == '"' {
		quoted, err := strconv.QuotedPrefix(args)
		if err != nil || !utf8.ValidString(quoted) {
			return nil, "", errors.New("invalid double-quoted string")
		}
		s, err := strconv.Unquote(quoted)
		if err != nil || !utf8.ValidString(s) {
			return nil, "", errors.New("invalid UTF-8 string")
		}
		tail := args[len(quoted):]
		rest := strings.TrimLeftFunc(tail, unicode.IsSpace)
		if tail != "" && len(tail) == len(rest) {
			return nil, "", errors.New("expected whitespace after string")
		}
		return s, rest, nil
	}

	word, rest := cutWord(args)
	switch word {
	case "true", "false":
		return word == "true", rest, nil
	}
	n, err := strconv.ParseInt(word, 10, 64)
	if errors.Is(err, strconv.ErrRange) {
		return nil, "", errors.New("integer outside int64 range")
	}
	if err != nil {
		return nil, "", errors.New("expected a double-quoted string, decimal integer, true or false")
	}
	return n, rest, nil
}
