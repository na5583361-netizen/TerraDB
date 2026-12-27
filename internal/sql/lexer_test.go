package sql

import (
	"strings"
	"testing"
)

func TestLexerPositions(t *testing.T) {
	l := NewLexer("\tSeLeCt　列１,\r\n\"FROM\" >= -02;\n 'a''\n猫' *")
	for _, want := range []Token{
		{"SELECT", "SeLeCt", Position{1, 1, 2}},
		{Identifier, "列１", Position{10, 1, 9}},
		{",", ",", Position{16, 1, 11}},
		{Identifier, "\"FROM\"", Position{19, 2, 1}},
		{">=", ">=", Position{26, 2, 8}},
		{Integer, "-02", Position{29, 2, 11}},
		{";", ";", Position{32, 2, 14}},
		{String, "'a''\n猫'", Position{35, 3, 2}},
		{"*", "*", Position{45, 4, 4}},
		{EOF, "", Position{46, 4, 5}},
		{EOF, "", Position{46, 4, 5}},
	} {
		if got, err := l.Next(); err != nil || got != want {
			t.Fatalf("Next() = %+v, %v, want %+v", got, err, want)
		}
	}
}

func TestLexerKinds(t *testing.T) {
	const symbols = "create drop table insert into values select from update set delete where " +
		"order by asc desc limit is not " +
		"string int bool true false and or null ( ) , ; * = != <> < <= > >="
	for _, word := range strings.Fields(symbols) {
		got, err := NewLexer(word).Next()
		if err != nil || got.Kind != strings.ToUpper(word) || got.Text != word {
			t.Errorf("%q: got %+v, %v", word, got, err)
		}
	}
	for _, tt := range []struct{ text, kind string }{
		{"_1", Identifier}, {"a\u0301", Identifier}, {"Select2", Identifier},
		{"INTEGER", Identifier}, {"Text", Identifier}, {"boolean", Identifier},
		{"PRIMARY", Identifier}, {"key", Identifier}, {"EXPLAIN", Identifier},
		{"ſet", Identifier}, {"ınt", Identifier}, {"\"a\"\"b\"", Identifier},
		{"''", String}, {"'a\\'", String}, {"'�;'' x'", String},
		{"+001", Integer}, {"-9223372036854775808", Integer}, {"0", Integer},
	} {
		got, err := NewLexer(tt.text).Next()
		if err != nil || got.Kind != tt.kind || got.Text != tt.text {
			t.Errorf("%q: got %+v, %v, want %s", tt.text, got, err, tt.kind)
		}
	}
}

func TestLexerErrors(t *testing.T) {
	for _, tt := range []struct {
		input string
		pos   Position
		msg   string
	}{
		{" \t#", Position{2, 1, 3}, "unexpected character '#'"},
		{"\n　!", Position{4, 2, 2}, "expected !="},
		{"\n'未完''", Position{1, 2, 1}, "unterminated string"},
		{" \"未完", Position{1, 1, 2}, "unterminated quoted identifier"},
		{" \xff", Position{1, 1, 2}, "invalid UTF-8"},
		{" '東\n\xff'", Position{6, 2, 1}, "invalid UTF-8"},
		{"+ 1", Position{0, 1, 1}, "expected digits after sign"},
		{"1e2", Position{1, 1, 2}, "expected separator after integer"},
		{"-12AND", Position{3, 1, 4}, "expected separator after integer"},
	} {
		_, err := NewLexer(tt.input).Next()
		if e, ok := err.(*Error); !ok || e.Pos != tt.pos || e.Message != tt.msg {
			t.Errorf("%q: got %v, want %+v, %s", tt.input, err, tt.pos, tt.msg)
		}
	}
}

func TestErrorLocation(t *testing.T) {
	lexer := NewLexer("\n　'未完")
	_, err := lexer.Next()
	if err == nil || err.Error() != "sql at line 2, column 2: unterminated string" {
		t.Fatalf("unexpected diagnostic: %v", err)
	}
}

func FuzzLexer(f *testing.F) {
	for _, input := range []string{"", "\xff", " '東京''駅' >= -2", "SELECT * FROM 表 WHERE 名前 IS NOT NULL", "x\r\n'未完", "😄"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		l := NewLexer(input)
		end := 0
		for {
			tok, err := l.Next()
			if err != nil {
				e, ok := err.(*Error)
				if !ok || e.Pos.Offset < end || e.Pos.Offset > len(input) {
					t.Fatalf("invalid error after byte %d: %v", end, err)
				}
				return
			}
			start := tok.Pos.Offset
			if start < end || start > len(input) || strings.TrimSpace(input[end:start]) != "" {
				t.Fatalf("invalid token position after byte %d: %+v", end, tok)
			}
			if tok.Kind == EOF {
				if start != len(input) {
					t.Fatal("premature EOF")
				}
				return
			}
			if len(tok.Text) == 0 || !strings.HasPrefix(input[start:], tok.Text) {
				t.Fatalf("lexer did not consume the original text: %+v", tok)
			}
			end = start + len(tok.Text)
		}
	})
}
