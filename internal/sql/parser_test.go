package sql

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

func TestStatements(t *testing.T) {
	for _, tt := range []struct {
		input string
		kind  string
		want  Statement
	}{
		{"cReAtE TABLE 測定(場所 string,気温 INT,有効 Bool);", "CREATE TABLE",
			CreateTable{"測定", []ColumnDef{{"場所", schema.String}, {"気温", schema.Int}, {"有効", schema.Bool}}}},
		{"insert into t VALUES ('O''Brien; 猫',-02,TrUe,'','a\\b','12')", "INSERT",
			Insert{"t", nil, []Literal{{schema.String, "O'Brien; 猫"}, {schema.Int, int64(-2)}, {schema.Bool, true},
				{schema.String, ""}, {schema.String, "a\\b"}, {schema.String, "12"}}}},
		{"INSERT INTO T (B,a) VALUES (-9223372036854775808,+9223372036854775807)", "INSERT",
			Insert{"T", []string{"B", "a"}, []Literal{{schema.Int, int64(math.MinInt64)}, {schema.Int, int64(math.MaxInt64)}}}},
		{" SELECT*FROM 未登録 ;\r\n", "SELECT", Select{"未登録", []string{"*"}, nil}},
		{"select か\u3099, が, _4, ſet, \"FROM\"\nFrom \"select\"", "SELECT",
			Select{"select", []string{"か\u3099", "が", "_4", "ſet", "FROM"}, nil}},
		{"UPDATE t SET a=FALSE, b='true' WHERE id <> 0;", "UPDATE",
			Update{"t", []Assignment{{"a", Literal{schema.Bool, false}}, {"b", Literal{schema.String, "true"}}},
				Comparison{"id", "<>", Literal{schema.Int, int64(0)}}}},
		{"UPDATE T SET x=+03", "UPDATE", Update{"T", []Assignment{{"x", Literal{schema.Int, int64(3)}}}, nil}},
		{"dElEtE FROM T WHERE x != 'a''b'", "DELETE", Delete{"T", Comparison{"x", "!=", Literal{schema.String, "a'b"}}}},
		{"DELETE FROM t;", "DELETE", Delete{"t", nil}},
	} {
		got, err := Parse(tt.input)
		if err != nil || !reflect.DeepEqual(got, tt.want) || got.Kind() != tt.kind {
			t.Errorf("Parse(%q) = %#v, %v, want %s %#v", tt.input, got, err, tt.kind, tt.want)
		}
	}
}

func TestConditionPrecedence(t *testing.T) {
	a := Comparison{"a", "<", Literal{schema.Int, int64(0)}}
	b := Comparison{"b", ">=", Literal{schema.Int, int64(1)}}
	c := Comparison{"c", "<=", Literal{schema.Int, int64(2)}}
	d := Comparison{"d", ">", Literal{schema.Int, int64(3)}}
	for _, tt := range []struct {
		where string
		want  Condition
	}{
		{"a<0 or b>=1 AND c<=2 OR d>3", Logical{"OR", Logical{"OR", a, Logical{"AND", b, c}}, d}},
		{"(a<0 OR b>=1) and (c<=2 or d>3)", Logical{"AND", Logical{"OR", a, b}, Logical{"OR", c, d}}},
		{"((a<0)) AND b>=1 AND c<=2", Logical{"AND", Logical{"AND", a, b}, c}},
	} {
		got, err := Parse("SELECT a FROM t WHERE " + tt.where)
		if err != nil || !reflect.DeepEqual(got, Select{"t", []string{"a"}, tt.want}) {
			t.Errorf("%s: got %#v, %v, want WHERE %#v", tt.where, got, err, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, input := range []string{
		"", " ;", "DROP TABLE x", "ſelect * from x", "SELECT * FROM t;;", "DELETE FROM a; DELETE FROM b",
		"CREATE t (a INT)", "CREATE TABLE t()", "CREATE TABLE t (x)", "CREATE TABLE t (x FLOAT)",
		"CREATE TABLE t (x ınt)", "CREATE TABLE t(a INT,)", "CREATE TABLE t(a INT b INT)",
		"INSERT t VALUES (1)", "INSERT INTO t () VALUES(1)", "INSERT INTO t (a,) VALUES (1)",
		"INSERT INTO t VALUES ()", "INSERT INTO t VALUES (1,)", "INSERT INTO t VALUES (1),(2)",
		"INSERT INTO t VALUES (+9223372036854775808)", "INSERT INTO t VALUES (-9223372036854775809)",
		"INSERT INTO t VALUES (f)", "INSERT INTO t VALUES (1.1)", "INSERT INTO t VALUES (NULL)",
		"INSERT INTO t VALUES ('a' 'b')", "INSERT INTO t VALUES (\"s\")", "INSERT INTO t VALUES ('bad\xff')",
		"SELECT FROM t", "SELECT *,a FROM t", "SELECT * t", "SELECT a b FROM t", "SELECT * FROM WHERE",
		"SELECT * FROM 1t", "SELECT * FROM \"\"", "SELECT * FROM \"x y\"", "SELECT * FROM \"a\"\"b\"",
		"SELECT * FROM t trailing", "SELECT * FROM t;@", "SELECT * FROM t JOIN u", "SELECT * FROM t WHERE ()",
		"SELECT * FROM t WHERE x == 1", "SELECT * FROM t WHERE x > y", "SELECT * FROM t WHERE y=1 AND",
		"SELECT * FROM t WHERE (x = 0", "SELECT * FROM t WHERE x=0)", "SELECT a FROM t WHERE x = 1 OR OR x = 2",
		"UPDATE t SET", "UPDATE t SET x!=2", "UPDATE t SET x=1,", "UPDATE t SET x=1+2", "UPDATE t SET x='oops",
		"DELETE t", "DELETE FROM t WHERE", "DELETE FROM t WHERE x", "DELETE FROM t WHERE =1",
	} {
		if stmt, err := Parse(input); err == nil || stmt != nil {
			t.Errorf("Parse(%q) = %#v, %v, want only an error", input, stmt, err)
		}
	}
}

func TestParseDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		before, at, msg string
	}{
		{"SELECT 場所, ", "FROM 測定", "expected identifier, got FROM"},
		{"SELECT 名\nFROM　表\r\nWHERE x ", "TRUE", "expected comparison operator, got TRUE"},
		{"SELECT * FROM t WHERE a = ", "", "expected string, integer, TRUE or FALSE, got EOF"},
		{"INSERT INTO t VALUES (", "'未完)", "unterminated string"},
		{"UPDATE t SET 名=", "9223372036854775808;", "integer outside int64 range"},
		{"DELETE FROM t; ", "SELECT * FROM u", "expected end of statement, got SELECT"},
		{"SELECT * FROM 表; ", "\xff", "invalid UTF-8"},
	} {
		_, err := Parse(tt.before + tt.at)
		line := tt.before[strings.LastIndexByte(tt.before, '\n')+1:]
		want := Position{len(tt.before), strings.Count(tt.before, "\n") + 1, 1 + utf8.RuneCountInString(line)}
		if e, ok := err.(*Error); !ok || e.Pos != want || e.Message != tt.msg {
			t.Errorf("after %q: got %v, want %+v %q", tt.before, err, want, tt.msg)
		}
	}
}

func TestParseLimits(t *testing.T) {
	name := strings.Repeat("名", schema.MaxNameBytes/3)
	columns := strings.Repeat("a,", schema.MaxColumns-1) + "a"
	where := "SELECT * FROM t WHERE "
	nested := strings.Repeat("(", maxNesting) + "x=1" + strings.Repeat(")", maxNesting)
	chain := strings.Repeat("x=1 OR ", maxComparisons-1) + "x=1"
	for _, tt := range []struct{ valid, tooMany string }{
		{"SELECT * FROM " + name, "SELECT * FROM " + name + "a"},
		{"SELECT " + columns + " FROM t", "SELECT " + columns + ",b FROM t"},
		{where + nested, where + "(" + nested + ")"},
		{where + chain, where + chain + " OR x=1"},
	} {
		if _, err := Parse(tt.valid); err != nil {
			t.Errorf("error at limit: %v", err)
		}
		if stmt, err := Parse(tt.tooMany); err == nil || stmt != nil {
			t.Error("accepted input beyond limit")
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, input := range []string{"", "\xff", "select 名前 from 表 where a=0 or (x=1 and y='a'';b')",
		"CREATE TABLE t (x BOOL)", "UPDATE t SET v=-1", "DELETE FROM t;", "INSERT INTO t VALUES ('猫',TRUE)"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		stmt, err := Parse(input)
		if err != nil {
			e, ok := err.(*Error)
			if stmt != nil || !ok || e.Pos.Offset < 0 || e.Pos.Offset > len(input) || e.Pos.Line < 1 || e.Pos.Column < 1 {
				t.Fatalf("invalid error result: %#v, %v", stmt, err)
			}
			return
		}
		if stmt == nil || !utf8.ValidString(input) {
			t.Fatal("invalid successful result")
		}
		if _, err := Parse(input + ";SELECT * FROM t"); err == nil {
			t.Fatal("accepted multiple statements")
		}
	})
}
