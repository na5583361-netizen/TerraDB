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
		{"BEGIN;", "BEGIN", Begin{}},
		{"bEgIn　", "BEGIN", Begin{}},
		{"commit", "COMMIT", Commit{}},
		{"COMMIT ;", "COMMIT", Commit{}},
		{"RoLlBaCk;", "ROLLBACK", Rollback{}},
		{"ROLLBACK", "ROLLBACK", Rollback{}},
		{"SELECT begin, commit, rollback FROM transaction", "SELECT",
			Select{Table: "transaction", Columns: []string{"begin", "commit", "rollback"}}},
		{"cReAtE TABLE 測定(場所 string,気温 INT,有効 Bool);", "CREATE TABLE",
			CreateTable{"測定", []ColumnDef{{Name: "場所", Type: schema.String}, {Name: "気温", Type: schema.Int}, {Name: "有効", Type: schema.Bool}}}},
		{"CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER);", "CREATE TABLE",
			CreateTable{"users", []ColumnDef{
				{Name: "id", Type: schema.Int, PrimaryKey: true},
				{Name: "name", Type: schema.String, NotNull: true},
				{Name: "age", Type: schema.Int},
			}}},
		{"CREATE TABLE explain (primary tExT NOT NULL pRiMaRy kEy, key bOoLeAn)", "CREATE TABLE",
			CreateTable{"explain", []ColumnDef{
				{Name: "primary", Type: schema.String, PrimaryKey: true, NotNull: true},
				{Name: "key", Type: schema.Bool},
			}}},
		{"CREATE TABLE text (integer inTeGer PRIMARY KEY NOT NULL)", "CREATE TABLE",
			CreateTable{"text", []ColumnDef{{Name: "integer", Type: schema.Int, PrimaryKey: true, NotNull: true}}}},
		{"SELECT Text, integer, Boolean, primary, key FROM explain", "SELECT",
			Select{Table: "explain", Columns: []string{"Text", "integer", "Boolean", "primary", "key"}}},
		{"INSERT INTO users VALUES (1, 'Takuya', 20);", "INSERT",
			Insert{"users", nil, []Literal{{schema.Int, int64(1)}, {schema.String, "Takuya"}, {schema.Int, int64(20)}}}},
		{"INSERT INTO users VALUES (2, 'Alice', 22);", "INSERT",
			Insert{"users", nil, []Literal{{schema.Int, int64(2)}, {schema.String, "Alice"}, {schema.Int, int64(22)}}}},
		{"SELECT * FROM users;", "SELECT", Select{Table: "users", Columns: []string{"*"}}},
		{"SELECT name FROM users WHERE age >= 21;", "SELECT",
			Select{Table: "users", Columns: []string{"name"}, Where: Comparison{"age", ">=", Literal{schema.Int, int64(21)}}}},
		{"UPDATE users SET age = 21 WHERE id = 1;", "UPDATE",
			Update{"users", []Assignment{{"age", Literal{schema.Int, int64(21)}}}, Comparison{"id", "=", Literal{schema.Int, int64(1)}}}},
		{"DELETE FROM users WHERE id = 2;", "DELETE", Delete{"users", Comparison{"id", "=", Literal{schema.Int, int64(2)}}}},
		{"INSERT INTO t VALUES (NULL)", "INSERT", Insert{"t", nil, []Literal{{}}}},
		{"SELECT * FROM t WHERE x = NULL", "SELECT", Select{Table: "t", Columns: []string{"*"}, Where: Comparison{"x", "=", Literal{}}}},
		{"UPDATE t SET x=nUlL WHERE x <> 'NULL'", "UPDATE",
			Update{"t", []Assignment{{"x", Literal{}}}, Comparison{"x", "<>", Literal{schema.String, "NULL"}}}},
		{"DrOp TaBlE 測定;", "DROP TABLE", DropTable{Table: "測定"}},
		{`DROP TABLE "order"`, "DROP TABLE", DropTable{Table: "order"}},
		{"insert into t VALUES ('O''Brien; 猫',-02,TrUe,'','a\\b','12')", "INSERT",
			Insert{"t", nil, []Literal{{schema.String, "O'Brien; 猫"}, {schema.Int, int64(-2)}, {schema.Bool, true},
				{schema.String, ""}, {schema.String, "a\\b"}, {schema.String, "12"}}}},
		{"INSERT INTO T (B,a) VALUES (-9223372036854775808,+9223372036854775807)", "INSERT",
			Insert{"T", []string{"B", "a"}, []Literal{{schema.Int, int64(math.MinInt64)}, {schema.Int, int64(math.MaxInt64)}}}},
		{" SELECT*FROM 未登録 ;\r\n", "SELECT", Select{Table: "未登録", Columns: []string{"*"}}},
		{"select か\u3099, が, _4, ſet, \"FROM\"\nFrom \"select\"", "SELECT",
			Select{Table: "select", Columns: []string{"か\u3099", "が", "_4", "ſet", "FROM"}}},
		{"UPDATE t SET v='  未登録''A  ' WHERE v is null", "UPDATE",
			Update{"t", []Assignment{{"v", Literal{schema.String, "  未登録'A  "}}}, NullTest{"v", "IS NULL"}}},
		{"DELETE FROM t WHERE v IS NOT NULL", "DELETE", Delete{"t", NullTest{"v", "IS NOT NULL"}}},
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

func TestExplain(t *testing.T) {
	for _, query := range []string{
		"SELECT name FROM users WHERE age >= 21 ORDER BY name LIMIT 3;",
		"UPDATE users SET age = NULL WHERE id = 1;",
		"DELETE FROM users WHERE id = 2;",
	} {
		want, err := Parse(query)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse("eXpLaIn " + query)
		if err != nil || !reflect.DeepEqual(got, Explain{Statement: want}) || got.Kind() != "EXPLAIN" {
			t.Errorf("EXPLAIN %s: got %#v, %v", query, got, err)
		}
	}
}

func TestSelectClauses(t *testing.T) {
	ten, zero, max := int64(10), int64(0), int64(math.MaxInt64)
	for _, tt := range []struct {
		input string
		want  Select
	}{
		{"SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;", Select{
			Table: "users", Columns: []string{"name"},
			Where:   Comparison{"age", ">=", Literal{schema.Int, int64(18)}},
			OrderBy: []OrderTerm{{"name", "ASC"}}, Limit: &ten,
		}},
		{`select * from 測定 where 値 is Not Null
			OrDeR By 場所 dEsC, "limit" AsC, 名前 LiMiT 000;`, Select{
			Table: "測定", Columns: []string{"*"}, Where: NullTest{"値", "IS NOT NULL"},
			OrderBy: []OrderTerm{{"場所", "DESC"}, {"limit", "ASC"}, {"名前", "ASC"}}, Limit: &zero,
		}},
		{"SELECT * FROM t ORDER BY x DESC", Select{Table: "t", Columns: []string{"*"}, OrderBy: []OrderTerm{{"x", "DESC"}}}},
		{"SELECT * FROM t LIMIT 9223372036854775807", Select{Table: "t", Columns: []string{"*"}, Limit: &max}},
	} {
		if got, err := Parse(tt.input); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Parse(%q) = %#v, %v, want %#v", tt.input, got, err, tt.want)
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
		{"a<0 OR b IS NULL AND (c IS NOT NULL OR d>3)",
			Logical{"OR", a, Logical{"AND", NullTest{"b", "IS NULL"}, Logical{"OR", NullTest{"c", "IS NOT NULL"}, d}}}},
	} {
		got, err := Parse("SELECT a FROM t WHERE " + tt.where)
		if err != nil || !reflect.DeepEqual(got, Select{Table: "t", Columns: []string{"a"}, Where: tt.want}) {
			t.Errorf("%s: got %#v, %v, want WHERE %#v", tt.where, got, err, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, input := range []string{
		"", " \t\r\n", " ;", "DROP x", "DROP TABLE", "DROP TABLE x,y", "DROP TABLE x; DROP TABLE y",
		"ſelect * from x", "SELECT * FROM t;;", "DELETE FROM a; DELETE FROM b",
		"BEGIN; COMMIT", "BEGIN TRANSACTION", "COMMIT WORK", "ROLLBACK TO savepoint", "EXPLAIN ROLLBACK",
		`"BEGIN"`, "COMMIT;;", "COMMIT; DELETE FROM t", "ROLLBACK", "ROLLBACK;\xff",
		"CREATE t (a INT)", "CREATE TABLE t()", "CREATE TABLE t (x)", "CREATE TABLE t (x FLOAT)",
		"CREATE TABLE t (x ınt)", "CREATE TABLE t(a INT,)", "CREATE TABLE t(a INT b INT)",
		"CREATE TABLE t (x PRIMARY KEY)", "CREATE TABLE t (x INT PRIMARY)", "CREATE TABLE t (x INT KEY)",
		"CREATE TABLE t (x INT PRIMARY KEY)", `CREATE TABLE t (x "INTEGER")`, `CREATE TABLE t (x INT PRIMARY "KEY")`,
		"CREATE TABLE t (x INT PRIMARY KEY PRIMARY KEY)", "CREATE TABLE t (x INT NOT NULL NOT NULL)",
		"CREATE TABLE t (x INT NOT)", "CREATE TABLE t (x INTEGER NULL)", "CREATE TABLE t (x INT, PRIMARY KEY(x))",
		"EXPLAIN", "EXPLAIN EXPLAIN SELECT * FROM t", "EXPLAIN CREATE TABLE t (x INT)", "EXPLAIN DROP TABLE t",
		"EXPLAIN INSERT INTO t VALUES (1)", "EXPLAIN SELECT", "EXPLAIN DELETE FROM t; DELETE FROM u",
		"INSERT t VALUES (1)", "INSERT INTO t () VALUES(1)", "INSERT INTO t (a,) VALUES (1)",
		"INSERT INTO t VALUES ()", "INSERT INTO t VALUES (1,)", "INSERT INTO t VALUES (1),(2)",
		"INSERT INTO t VALUES (+9223372036854775808)", "INSERT INTO t VALUES (-9223372036854775809)",
		"INSERT INTO t VALUES (f)", "INSERT INTO t VALUES (1.1)", "INSERT INTO t VALUES (NULL NULL)",
		"INSERT INTO t VALUES ('a' 'b')", "INSERT INTO t VALUES (\"s\")", "INSERT INTO t VALUES ('bad\xff')",
		"SELECT FROM t", "SELECT *,a FROM t", "SELECT * t", "SELECT a b FROM t", "SELECT * FROM WHERE",
		"SELECT * FROM 1t", "SELECT * FROM \"\"", "SELECT * FROM \"x y\"", "SELECT * FROM \"a\"\"b\"",
		"SELECT * FROM t trailing", "SELECT * FROM t;@", "SELECT * FROM t JOIN u", "SELECT * FROM t WHERE ()",
		"SELECT * FROM t WHERE x == 1", "SELECT * FROM t WHERE x > y", "SELECT * FROM t WHERE y=1 AND",
		"SELECT * FROM t WHERE (x = 0", "SELECT * FROM t WHERE x=0)", "SELECT a FROM t WHERE x = 1 OR OR x = 2",
		"SELECT * FROM t WHERE x IS", "SELECT * FROM t WHERE x IS NOT", "SELECT * FROM t WHERE x IS TRUE",
		"SELECT * FROM t WHERE x = NULL NULL", "SELECT * FROM t WHERE x NOT NULL", "SELECT * FROM t WHERE x IS NULL NULL",
		"SELECT * FROM t ORDER", "SELECT * FROM t ORDER BY", "SELECT * FROM t ORDER BY x,",
		"SELECT * FROM t ORDER BY x DESC ASC", "SELECT * FROM t ORDER BY x WHERE a=1",
		"SELECT * FROM t LIMIT", "SELECT * FROM t LIMIT -1", "SELECT * FROM t LIMIT +1",
		"SELECT * FROM t LIMIT 1.2", "SELECT * FROM t LIMIT '10'", "SELECT * FROM t LIMIT 9223372036854775808",
		"SELECT * FROM t LIMIT 1 ORDER BY x", "SELECT * FROM t LIMIT 1 LIMIT 2", "SELECT * FROM t LIMIT 1;@",
		"UPDATE t SET x=1 LIMIT 1", "DELETE FROM t ORDER BY x",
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
		{"SELECT * FROM t WHERE a = ", "", "expected string, integer, TRUE, FALSE or NULL, got EOF"},
		{"EXPLAIN ", "INSERT INTO t VALUES (1)", "expected SELECT, UPDATE or DELETE after EXPLAIN, got INSERT"},
		{"CREATE TABLE 測定 (番号 INTEGER PRIMARY ", "NOT NULL)", "expected KEY after PRIMARY, got NOT"},
		{"INSERT INTO t VALUES (", "'未完)", "unterminated string"},
		{"UPDATE t SET 名=", "9223372036854775808;", "integer outside int64 range"},
		{"DELETE FROM t; ", "SELECT * FROM u", "expected end of statement, got SELECT"},
		{"COMMIT; ", "ROLLBACK", "expected end of statement, got identifier"},
		{"SELECT * FROM 表; ", "\xff", "invalid UTF-8"},
		{"DROP ", "測定", "expected TABLE, got identifier"},
		{"SELECT * FROM 表 WHERE 列 IS NOT ", ";", "expected NULL, got ;"},
		{"SELECT * FROM 表\nORDER BY 名, ", "LIMIT 1", "expected identifier, got LIMIT"},
		{"SELECT * FROM 表 LIMIT ", "", "expected non-negative integer after LIMIT, got EOF"},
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
	nulls := strings.Repeat("x IS NULL AND ", maxComparisons-1) + "x IS NOT NULL"
	sort := "SELECT * FROM t ORDER BY " + columns
	for _, tt := range []struct{ valid, tooMany string }{
		{"SELECT * FROM " + name, "SELECT * FROM " + name + "a"},
		{"SELECT " + columns + " FROM t", "SELECT " + columns + ",b FROM t"},
		{where + nested, where + "(" + nested + ")"},
		{where + chain, where + chain + " OR x=1"},
		{where + nulls, where + nulls + " AND y=1"},
		{sort, sort + ",b"},
	} {
		if _, err := Parse(tt.valid); err != nil {
			t.Errorf("error at limit: %v", err)
		}
		if stmt, err := Parse(tt.tooMany); err == nil || stmt != nil {
			t.Error("accepted input beyond limit")
		}
	}
}

func TestSQLInputSize(t *testing.T) {
	const query = "SELECT * FROM t"
	input := query + strings.Repeat(" ", MaxInputBytes-len(query)+1)
	if _, err := Parse(input[:MaxInputBytes]); err != nil {
		t.Fatalf("SQL at limit: %v", err)
	}
	for _, input := range []string{input, strings.Repeat("表", MaxInputBytes/3+1)} {
		_, lexErr := NewLexer(input).Next()
		stmt, parseErr := Parse(input)
		if stmt != nil || lexErr == nil || parseErr == nil || !reflect.DeepEqual(lexErr, parseErr) ||
			parseErr.Error() != "sql at line 1, column 1: SQL input exceeds 17 MiB" {
			t.Fatalf("oversize SQL: got %#v, %v, %v", stmt, lexErr, parseErr)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, input := range []string{"", "\xff", "select 名前 from 表 where a=0 or (x=1 and y='a'';b')",
		"BEGIN;", "COMMIT; ROLLBACK;", "rollback",
		"EXPLAIN UPDATE t SET v=NULL WHERE id=1", "CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT NOT NULL)",
		"DROP TABLE t;", "SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;",
		"select * from t where a is null or b is not null order by a desc, b limit 0",
		"SELECT * FROM t WHERE x IS NOT", "SELECT * FROM t LIMIT -1", "UPDATE t SET x='未完",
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
