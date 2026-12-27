package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

func TestSQLSessions(t *testing.T) {
	const input = `CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    age INTEGER
);

INSERT INTO users VALUES (1, 'Takuya', 20);
INSERT INTO users VALUES (2, 'Alice', 22);

SELECT * FROM users;
SELECT name FROM users WHERE age >= 21;

UPDATE users SET age = 21 WHERE id = 1;

DELETE FROM users WHERE id = 2;

SELECT * FROM users;`
	const final = `id | name   | age
---+--------+----
1  | Takuya | 21
(1 row)
`
	const want = `OK
OK 1
OK 1
id | name   | age
---+--------+----
1  | Takuya | 20
2  | Alice  | 22
(2 rows)
name
-----
Alice
(1 row)
OK 1
OK 1
` + final
	path := filepath.Join(t.TempDir(), "users.db")
	for _, mode := range []string{":memory:", path} {
		if got := sessionAt(t, mode, input); got != want {
			t.Fatalf("%s got:\n%swant:\n%s", mode, got, want)
		}
	}
	if got := session(t, "TABLES"); got != "(empty)\n" {
		t.Fatalf("memory session leaked tables: %q", got)
	}
	const again = `DESCRIBE users
EXPLAIN DELETE FROM users WHERE id = 1;
SELECT * FROM users WHERE id = 1;
SELECT name FROM users WHERE age >= 21;`
	got := sessionAt(t, path, again)
	if !strings.HasPrefix(got, "id:INT PRIMARY KEY\nname:STRING\nage:INT NULL\nplan\n") ||
		!strings.Contains(got, "\nPrimaryKeyLookup(users.id)\n") ||
		!strings.HasSuffix(got, final+"name\n------\nTakuya\n(1 row)\n") {
		t.Fatalf("reopening and checking the plan:\n%s", got)
	}
}

func TestSQLAndKeyCommandsAcrossSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.db")
	sessionAt(t, path, "SET from user\nDEFINE t n:INT\n")
	const input = `sQl　INSERT INTO t VALUES (1)
INSERT INTO t VALUES (2)
UPDATE t SET n=3 WHERE n >= 1
PARSE DROP TABLE t;
COMPACT
SELECT * FROM t`
	const want = `OK 1
OK 1
OK 2
{"kind":"DROP TABLE","ast":{"table":"t"}}
OK
n
-
3
3
(2 rows)
`
	if got := sessionAt(t, path, input); got != want {
		t.Fatalf("using a DEFINE table: %q", got)
	}
	const next = `SELECT * FROM t LIMIT 0
DELETE FROM t WHERE n < 0
KEYS
COUNT
RANGE from from
DELETE from
SELECT * FROM t
DROP TABLE t`
	const result = `n
-
(0 rows)
OK 0
from
1
from user
OK
n
-
3
3
(2 rows)
OK
`
	if got := sessionAt(t, path, next); got != result {
		t.Fatalf("reopening after compaction: %q", got)
	}
	got := sessionAt(t, path, "TABLES\nDEFINE t n:INT\nSQL SELECT * FROM t\nCOUNT")
	if got != "(empty)\nOK\nn\n-\n(0 rows)\n0\n" {
		t.Fatalf("reopening after DROP: %q", got)
	}
}

func TestSQLTableFormatting(t *testing.T) {
	const input = `CREATE TABLE 測定 (番号 INTEGER, 名前 TEXT, 値 TEXT)
INSERT INTO 測定 VALUES (1, '東京', NULL)
INSERT INTO 測定 VALUES (2, 'A', 'NULL')
INSERT INTO 測定 VALUES (3, '', '前|後')
INSERT INTO 測定 VALUES (4, 'é', ' 前  後 ')
SELECT * FROM 測定 ORDER BY 番号`
	const want = `OK
OK 1
OK 1
OK 1
OK 1
番号 | 名前 | 値
-----+------+-----------
1    | 東京 | NULL
2    | A    | "NULL"
3    | ""   | "前|後"
4    | é    | " 前  後 "
(4 rows)
`
	if got := session(t, input); got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
	if got := formatCell("\t\x1b[31m\n"); got != `"\t\x1b[31m\n"` {
		t.Fatalf("unescaped controls: %q", got)
	}
}

func TestSQLRejectedInputPreservesSession(t *testing.T) {
	for _, line := range []string{
		"SQL", "SELECT n, FROM t", "DROP TABLE t; SELECT * FROM t",
		"CREATE TABLE t (x STRING)", "INSERT INTO t VALUES ('1')",
		"UPDATE t SET n=2", "DELETE FROM t", "DELETE FROM t WHERE x=1",
		"SELECT * FROM missing", "UPDATE t SET n=2 WHERE n='1'",
		"INSERT INTO t VALUES (NULL)", "INSERT INTO t VALUES (1)",
		"EXPLAIN DELETE FROM t WHERE x=1", "EXPLAIN DROP TABLE t",
		"CREATE TABLE u (", "SQL CREATE TABLE u (n INT,\n x TEXT",
	} {
		input := "CREATE TABLE t (n INT PRIMARY KEY)\nINSERT INTO t VALUES (1)\n" + line + "\nSELECT * FROM t"
		got := session(t, input)
		msg, ok := strings.CutPrefix(got, "OK\nOK 1\nERR ")
		_, after, _ := strings.Cut(msg, "\n")
		if !ok || after != "n\n-\n1\n(1 row)\n" {
			t.Errorf("%q: expected one error and unchanged rows, got %q", line, got)
		}
	}
}

func TestSQLCommandBoundaries(t *testing.T) {
	const input = `SET int user
CREATE TABLE broken (
GET int
SQL CREATE TABLE "from" ("get" TEXT NOT NULL,
    i INTEGER
);
INSERT INTO "from" VALUES ('abc', 2);
dElEtE FROM"from" WHERE i=1
SELECT*FROM "from";
CREATE TABLE invalid (
    n FLOAT,
    id INT
);
TABLES`
	const want = `OK
ERR sql at line 1, column 22: expected identifier, got EOF
user
OK
OK 1
OK 0
get | i
----+--
abc | 2
(1 row)
ERR sql at line 2, column 7: expected STRING, TEXT, INT, INTEGER, BOOL or BOOLEAN, got identifier
from
`
	if got := session(t, input); got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
}

func TestSQLMultilineLimits(t *testing.T) {
	if got := session(t, "CREATE TABLE t (\n n INTEGER"); !strings.HasPrefix(got, "ERR sql at line 2,") {
		t.Fatalf("incomplete statement at EOF: %q", got)
	}
	input := "CREATE TABLE t (\n n INT" + strings.Repeat(" ", maxLineSize-10) + ")\nTABLES"
	if got := session(t, input); got != "ERR command exceeds 17 MiB\n(empty)\n" {
		t.Fatalf("oversized statement: %q", got)
	}
}

func TestSQLIOErrorsStopSession(t *testing.T) {
	var db storage.DB
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if _, err := execute(executor.NewSession(&db), "CREATE TABLE t (n INT)", &out); !errors.Is(err, os.ErrClosed) || out.Len() != 0 {
		t.Fatalf("closed DB produced reply %q and error %v", out.String(), err)
	}

	path := filepath.Join(t.TempDir(), "output.db")
	sessionAt(t, path, "DEFINE t n:INT")
	for _, tc := range []struct {
		input  string
		writes int
	}{
		{"INSERT INTO t VALUES (1)", 1}, // fail after committing the INSERT
		{"SELECT * FROM t", 3},          // fail during table output
	} {
		input := strings.NewReader(tc.input + "\nDROP TABLE t\n")
		if err := start(path, input, &failingWriter{writesLeft: tc.writes}); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("expected failed reply, got %v", err)
		}
		if got := sessionAt(t, path, "SELECT n FROM t"); got != "n\n-\n1\n(1 row)\n" {
			t.Fatalf("unexpected state after reply failure: %q", got)
		}
	}
}

func TestBrokenCreateCannotRunWriteCommands(t *testing.T) {
	const input = "SET TEXT original\nSET INT keep\nCREATE TABLE bad (\n    set TEXT NOT NULL,\n    DELETE INT\n);\nGET TEXT\nGET INT\nTABLES"
	for _, path := range []string{":memory:", filepath.Join(t.TempDir(), "sql.db")} {
		got := sessionAt(t, path, input)
		if !strings.HasPrefix(got, "OK\nOK\nERR sql at line 2,") || strings.Count(got, "ERR ") != 1 || !strings.HasSuffix(got, "\noriginal\nkeep\n(empty)\n") {
			t.Fatalf("column definitions became key commands: %q", got)
		}
	}
	inputLarge := "SET INT keep\nCREATE TABLE bad (\n s STRING," + strings.Repeat(" ", maxLineSize-16) + "\nDELETE INT\n);\nGET INT"
	if got := session(t, inputLarge); got != "OK\nERR command exceeds 17 MiB\nkeep\n" {
		t.Fatalf("oversized CREATE leaked a write: %q", got)
	}
}
