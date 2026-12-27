package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// Quote ambiguous text, including the string "NULL". Escape controls so
// one row always occupies one line and cannot send terminal commands.
func formatCell(value any) string {
	switch v := value.(type) {
	case nil:
		return "NULL"
	case string:
		if v == "" || v == "NULL" || strings.TrimSpace(v) != v ||
			strings.ContainsAny(v, "|\"\\") || strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return strconv.Quote(v)
		}
		return v
	default:
		return fmt.Sprint(v)
	}
}

// Approximate terminal columns for Japanese text and combining marks.
func cellWidth(s string) int {
	width := 0
	for _, r := range s {
		switch {
		case r < 128:
			width++
		case unicode.Is(unicode.Mn, r):
		case unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana),
			r >= 0x3000 && r <= 0x303f, r >= 0xff01 && r <= 0xff60:
			width += 2
		default:
			width++
		}
	}
	return width
}

func printTable(out io.Writer, columns []string, rows [][]any) error {
	// A long value must not cause unbounded padding on every other row.
	// The cap affects alignment only. No value is truncated.
	const maxPadding = 40
	widths := make([]int, len(columns))
	for i, name := range columns {
		widths[i] = min(maxPadding, cellWidth(name))
	}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = min(maxPadding, max(widths[i], cellWidth(formatCell(cell))))
		}
	}
	printLine := func(fields []string) error {
		var line strings.Builder
		for i, field := range fields {
			line.WriteString(field)
			if i != len(fields)-1 {
				line.WriteString(strings.Repeat(" ", max(0, widths[i]-cellWidth(field))))
				line.WriteString(" | ")
			}
		}
		_, err := fmt.Fprintln(out, line.String())
		return err
	}
	if err := printLine(columns); err != nil {
		return err
	}
	fields := make([]string, len(columns))
	for i, width := range widths {
		fields[i] = strings.Repeat("-", width)
	}
	if _, err := fmt.Fprintln(out, strings.Join(fields, "-+-")); err != nil {
		return err
	}
	for _, row := range rows {
		for i, value := range row {
			fields[i] = formatCell(value)
		}
		if err := printLine(fields); err != nil {
			return err
		}
	}
	unit := "rows"
	if len(rows) == 1 {
		unit = "row"
	}
	_, err := fmt.Fprintf(out, "(%d %s)\n", len(rows), unit)
	return err
}
