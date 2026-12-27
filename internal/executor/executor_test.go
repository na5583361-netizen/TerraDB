package executor

import (
	"errors"
	"math"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
	"github.com/na5583361-netizen/TerraDB/internal/sql"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

func parse(t *testing.T, input string) sql.Statement {
	t.Helper()
	s, err := sql.Parse(input)
	if err != nil {
		t.Fatalf("%s: %v", input, err)
	}
	return s
}

func run(t *testing.T, db *storage.DB, input string) Result {
	t.Helper()
	got, err := Execute(db, parse(t, input))
	if err != nil {
		t.Fatalf("%s: %v", input, err)
	}
	return got
}

func check(t *testing.T, db *storage.DB, input string, want Result) {
	t.Helper()
	if got := run(t, db, input); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, want %#v", input, got, want)
	}
}

func checkRows(t *testing.T, db *storage.DB, input string, columns []string, rows ...[]any) {
	t.Helper()
	if rows == nil {
		rows = [][]any{}
	}
	check(t, db, input, Result{Columns: columns, Rows: rows})
}

const users = "CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER)"

func TestExecuteUsers(t *testing.T) {
	var db storage.DB
	check(t, &db, users, Result{})
	one := Result{RowsAffected: 1}
	check(t, &db, "INSERT INTO users VALUES (1, 'Takuya', 20)", one)
	check(t, &db, "INSERT INTO users VALUES (2, 'Alice', 22)", one)
	cols := []string{"id", "name", "age"}
	checkRows(t, &db, "SELECT * FROM users", cols, []any{int64(1), "Takuya", int64(20)}, []any{int64(2), "Alice", int64(22)})
	checkRows(t, &db, "SELECT name FROM users WHERE age >= 21", []string{"name"}, []any{"Alice"})
	check(t, &db, "UPDATE users SET age = 21 WHERE id = 1", one)
	check(t, &db, "DELETE FROM users WHERE id = 2", one)
	checkRows(t, &db, "SELECT * FROM users", cols, []any{int64(1), "Takuya", int64(21)})

	check(t, &db, "INSERT INTO users (name,id) VALUES ('東京  O''Brien',2)", one)
	check(t, &db, "UPDATE users SET id = 3, age = NULL WHERE id = 1", one)
	checkRows(t, &db, "SELECT name FROM users WHERE id=1", []string{"name"})
	checkRows(t, &db, "SELECT age,name FROM users WHERE id=3", []string{"age", "name"}, []any{nil, "Takuya"})
	checkRows(t, &db, "SELECT * FROM users WHERE id=2", cols, []any{int64(2), "東京  O'Brien", nil})
	check(t, &db, "DELETE FROM users WHERE id=1", Result{})
	check(t, &db, "UPDATE users SET age=0 WHERE id=3 AND name='no'", Result{})
	check(t, &db, "UPDATE users SET age=5, name='' WHERE age IS NULL", Result{RowsAffected: 2})
	check(t, &db, "UPDATE users SET age=5 WHERE age=5", Result{RowsAffected: 2})

	// Results may be edited freely, without changing stored values or definitions.
	result := run(t, &db, "SELECT * FROM users WHERE id=3")
	result.Columns[0] = "changed"
	result.Rows[0][0] = nil
	checkRows(t, &db, "SELECT * FROM users", cols, []any{int64(3), "", int64(5)}, []any{int64(2), "", int64(5)})
	check(t, &db, "DROP TABLE users", Result{})
	check(t, &db, users, Result{})
	checkRows(t, &db, "SELECT * FROM users", cols)
}

func TestWhereOrderLimitAndNull(t *testing.T) {
	var db storage.DB
	for _, input := range []string{
		`CREATE TABLE 測定 ("order" STRING, 値 INT, 有効 BOOL)`,
		"INSERT INTO 測定 VALUES ('B', 10, TRUE)",
		"INSERT INTO 測定 VALUES ('Z', NULL, TRUE)",
		"INSERT INTO 測定 VALUES ('b', 2, FALSE)",
		"INSERT INTO 測定 VALUES ('a', 2, FALSE)",
		"INSERT INTO 測定 VALUES ('猫', NULL, NULL)",
		"INSERT INTO 測定 VALUES ('', -9223372036854775808, TRUE)",
		"INSERT INTO 測定 VALUES ('NULL', 9223372036854775807, FALSE)",
	} {
		run(t, &db, input)
	}
	for _, tc := range []struct {
		clause string
		want   []string
	}{
		{"WHERE 値=2 OR 値=10 AND 有効=FALSE", []string{"b", "a"}},
		{"WHERE (値=2 OR 値=10) AND 有効=TRUE", []string{"B"}},
		{"WHERE 値 <> 2 AND 値 <= 10", []string{"B", ""}},
		{"WHERE 有効 != TRUE AND 値 > 2", []string{"NULL"}},
		{"WHERE 有効 < TRUE", []string{"b", "a", "NULL"}},
		{"WHERE 値 IS NULL", []string{"Z", "猫"}},
		{"WHERE 値 IS NOT NULL AND 値 >= 10", []string{"B", "NULL"}},
		{"WHERE 値 = NULL OR 有効 IS NULL", []string{"猫"}},
		{"WHERE 値 != NULL", nil},
		{"WHERE 値 < NULL", nil},
		{`WHERE "order" >= 'Z' ORDER BY "order"`, []string{"Z", "a", "b", "猫"}},
		{"ORDER BY 値", []string{"Z", "猫", "", "b", "a", "B", "NULL"}},
		{"ORDER BY 値 DESC", []string{"NULL", "B", "b", "a", "", "Z", "猫"}},
		{"WHERE 値 IS NOT NULL ORDER BY 有効 DESC, 値 ASC LIMIT 3", []string{"", "B", "b"}},
		{"ORDER BY 有効 LIMIT 0", nil},
		{"LIMIT 9223372036854775807", []string{"B", "Z", "b", "a", "猫", "", "NULL"}},
	} {
		var want [][]any
		for _, s := range tc.want {
			want = append(want, []any{s})
		}
		checkRows(t, &db, `SELECT "order" FROM 測定 `+tc.clause, []string{"order"}, want...)
	}
	check(t, &db, "UPDATE 測定 SET 値=1 WHERE 値=NULL", Result{})
	check(t, &db, "DELETE FROM 測定 WHERE 有効=TRUE OR 有効 IS NULL", Result{RowsAffected: 4})
	checkRows(t, &db, "SELECT 値 FROM 測定", []string{"値"}, []any{int64(2)}, []any{int64(2)}, []any{int64(math.MaxInt64)})
}

func TestExplainAndIndexAccess(t *testing.T) {
	var db storage.DB
	for _, input := range []string{users, "INSERT INTO users VALUES (1,'a',20)", "INSERT INTO users VALUES (2,'b',NULL)"} {
		run(t, &db, input)
	}
	before := run(t, &db, "SELECT * FROM users")
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"SELECT * FROM users", []string{"TableScan(users)", "Project(id, name, age)"}},
		{"SELECT age,name FROM users WHERE id=1 AND age=20 ORDER BY age LIMIT 0", []string{"PrimaryKeyLookup(users.id)", "Filter", "Sort", "Limit(0)", "Project(age, name)"}},
		{"SELECT id FROM users WHERE id=NULL", []string{"TableScan(users)", "Filter", "Project(id)"}},
		{"UPDATE users SET name='changed' WHERE age IS NULL AND id=2", []string{"PrimaryKeyLookup(users.id)", "Filter", "Update"}},
		{"DELETE FROM users WHERE id=1 OR id=2", []string{"TableScan(users)", "Filter", "Delete"}},
	} {
		var want [][]any
		for _, s := range tc.want {
			want = append(want, []any{s})
		}
		checkRows(t, &db, "EXPLAIN "+tc.input, []string{"plan"}, want...)
	}
	check(t, &db, "SELECT * FROM users", before)

	// Count actual predicate evaluations to distinguish a lookup from scanning
	// the full table and merely printing a different EXPLAIN label.
	for _, tc := range []struct {
		where           string
		checks, matched int
	}{
		{"id=3", 0, 0},
		{"id=1 AND id=2", 1, 0},
		{"id=2 AND (age=20 OR age IS NULL)", 1, 1},
		{"(id=1 AND age=20) OR id=2", 2, 2},
		{"id>0", 2, 2},
	} {
		view, err := db.View()
		if err != nil {
			t.Fatal(err)
		}
		p, err := buildPlan(view, parse(t, "SELECT id FROM users WHERE "+tc.where))
		if err != nil {
			t.Fatal(err)
		}
		original := p.filter
		checks := 0
		p.filter = func(row []any) bool { checks++; return original(row) }
		got, err := p.run(view, nil)
		if err != nil || checks != tc.checks || len(got.Rows) != tc.matched {
			t.Fatalf("%s: checks=%d, got=%#v, err=%v", tc.where, checks, got, err)
		}
	}
}

func TestPrimaryKeyTypesAndTables(t *testing.T) {
	var db storage.DB
	for _, input := range []string{
		"CREATE TABLE T (x INT, id TEXT PRIMARY KEY)",
		"CREATE TABLE t (x TEXT, id BOOLEAN PRIMARY KEY)",
		"INSERT INTO T VALUES (-9223372036854775808,'東京')",
		"INSERT INTO t VALUES ('東京',FALSE)",
		"INSERT INTO t VALUES ('大阪',TRUE)",
		"UPDATE t SET x='京都' WHERE id=TRUE",
		"DELETE FROM t WHERE id=FALSE",
	} {
		run(t, &db, input)
	}
	checkRows(t, &db, "SELECT x FROM T WHERE id='東京'", []string{"x"}, []any{int64(math.MinInt64)})
	checkRows(t, &db, "SELECT x FROM t WHERE id=TRUE", []string{"x"}, []any{"京都"})
	run(t, &db, "DROP TABLE T")
	checkRows(t, &db, "SELECT * FROM t", []string{"x", "id"}, []any{"京都", true})
}

func TestRejectedStatementsPreserveData(t *testing.T) {
	var db storage.DB
	run(t, &db, users)
	reject := func(inputs ...string) {
		t.Helper()
		before := run(t, &db, "SELECT * FROM users")
		for _, input := range inputs {
			got, err := Execute(&db, parse(t, input))
			if !(errors.Is(err, ErrInvalid) || errors.Is(err, schema.ErrInvalid)) || !reflect.DeepEqual(got, Result{}) {
				t.Fatalf("%s: got %#v, %v", input, got, err)
			}
			check(t, &db, "SELECT * FROM users", before)
			if !slices.Equal(db.Tables(), []string{"users"}) {
				t.Fatalf("%s: tables %v", input, db.Tables())
			}
		}
	}
	reject(
		"CREATE TABLE users (other BOOL)",
		"CREATE TABLE bad (a INT, a BOOL)",
		"CREATE TABLE bad (a INT PRIMARY KEY, b BOOL PRIMARY KEY)",
		"DROP TABLE missing",
		"INSERT INTO missing VALUES(1)",
		"SELECT * FROM missing",
		"UPDATE missing SET x=1 WHERE x=2",
		"DELETE FROM missing WHERE x=2",
		"INSERT INTO users VALUES (1,'x')",
		"INSERT INTO users (name,id) VALUES ('x')",
		"INSERT INTO users (id,id,name) VALUES (1,2,'x')",
		"INSERT INTO users (id,other) VALUES (1,'x')",
		"INSERT INTO users (id) VALUES (1)",
		"INSERT INTO users VALUES (NULL,'x',1)",
		"INSERT INTO users VALUES (1,'x','20')",
		"SELECT id,id FROM users",
		"SELECT ID FROM users LIMIT 0",
		"SELECT * FROM users ORDER BY other LIMIT 0",
		"SELECT * FROM users ORDER BY age, age DESC",
		"SELECT * FROM users WHERE bad IS NULL",
		"SELECT * FROM users WHERE bad=1 OR age=2",
		"SELECT * FROM users WHERE age='1' LIMIT 0",
		"EXPLAIN SELECT * FROM users WHERE id='1'",
		"UPDATE users SET age='1' WHERE id=5",
		"UPDATE users SET other=1 WHERE id=5",
		"UPDATE users SET age=1,age=2 WHERE id=5",
		"UPDATE users SET name=NULL WHERE id=5",
		"UPDATE users SET age=1 WHERE id=1 AND bad=2",
		"DELETE FROM users WHERE age=TRUE",
	)
	run(t, &db, "INSERT INTO users VALUES(1,'a',20)")
	run(t, &db, "INSERT INTO users VALUES(2,'b',20)")
	reject(
		"INSERT INTO users VALUES (1,'changed',NULL)",
		"UPDATE users SET name='changed'",
		"DELETE FROM users",
		"UPDATE users SET id=1 WHERE id=2",
		"UPDATE users SET name='changed',id=9 WHERE age=20",
		"UPDATE users SET age=1 WHERE id IS NOT NULL OR missing=1",
		"DELETE FROM users WHERE id=1 OR age='1'",
		"EXPLAIN UPDATE users SET id=NULL WHERE age=20",
	)
}

// Check malformed trees directly. In particular, an EXPLAIN must never
// execute a write even if its inner statement was constructed by hand.
func TestInvalidTreesDoNotMutate(t *testing.T) {
	var db storage.DB
	run(t, &db, users)
	run(t, &db, "INSERT INTO users VALUES(1,'a',NULL)")
	before := run(t, &db, "SELECT * FROM users")
	negative := int64(-1)
	for _, stmt := range []sql.Statement{
		sql.Explain{Statement: sql.DropTable{Table: "users"}},
		sql.Select{Table: "users"},
		sql.Select{Table: "users", Columns: []string{"*"}, Limit: &negative},
		sql.Select{Table: "users", Columns: []string{"*"}, OrderBy: []sql.OrderTerm{{Column: "age", Direction: "unknown"}}},
		sql.Update{Table: "users", Where: sql.NullTest{Column: "age", Operator: "IS NULL"}},
		sql.Delete{Table: "users", Where: sql.NullTest{Column: "age", Operator: "IS"}},
	} {
		if _, err := Execute(&db, stmt); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%#v: %v", stmt, err)
		}
		check(t, &db, "SELECT * FROM users", before)
	}
}

func TestStorageErrorsPropagate(t *testing.T) {
	var db storage.DB
	run(t, &db, users)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"INSERT INTO users VALUES(1,'a',20)", "SELECT * FROM users", "SELECT * FROM users WHERE id=1", "DELETE FROM users WHERE id=1"} {
		got, err := Execute(&db, parse(t, input))
		if !errors.Is(err, os.ErrClosed) || !reflect.DeepEqual(got, Result{}) {
			t.Fatalf("%s: got %#v, %v", input, got, err)
		}
	}
}
