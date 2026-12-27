package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

func TestTransactionCommands(t *testing.T) {
	const input = `CREATE TABLE 測定 (id INT PRIMARY KEY, n INT NOT NULL)
INSERT INTO 測定 VALUES (1,10)
bEgIn;
INSERT INTO 測定 VALUES (2,20)
UPDATE 測定 SET n=9 WHERE id>=1
PARSE COMMIT;
SELECT n FROM 測定 WHERE id=2
SQL ROLLBACK;
SELECT n FROM 測定
SQL begin
UPDATE 測定 SET id=3 WHERE id=1
INSERT INTO 測定 VALUES (1,30)
DELETE FROM 測定 WHERE id=3
CoMmIt ;
SELECT n FROM 測定`
	const final = "n\n--\n30\n(1 row)\n"
	const want = `OK
OK 1
OK
OK 1
OK 2
{"kind":"COMMIT","ast":{}}
n
-
9
(1 row)
OK
n
--
10
(1 row)
OK
OK 1
OK 1
OK 1
OK
` + final
	path := filepath.Join(t.TempDir(), "tx.db")
	for _, mode := range []string{":memory:", path} {
		if got := sessionAt(t, mode, input); got != want {
			t.Fatalf("%s got:\n%swant:\n%s", mode, got, want)
		}
	}
	if got := sessionAt(t, path, "SELECT n FROM 測定 WHERE id=1"); got != final {
		t.Fatalf("after restart: %q", got)
	}
}

func TestTransactionRejections(t *testing.T) {
	for _, line := range []string{"COMMIT;", "ROLLBACK;"} {
		got := session(t, line+"\nBEGIN\nCOMMIT")
		if !strings.HasPrefix(got, "ERR ") || !strings.HasSuffix(got, "\nOK\nOK\n") {
			t.Errorf("%q outside a transaction: %q", line, got)
		}
	}

	const setup = "SET k old\nCREATE TABLE t (n INT PRIMARY KEY)\nBEGIN\nINSERT INTO t VALUES(1)\n"
	const check = "\nSELECT * FROM t\nROLLBACK;\nSELECT * FROM t\nGET k\nTABLES\nSET k new"
	const want = "n\n-\n1\n(1 row)\nOK\nn\n-\n(0 rows)\nold\nt\nOK\n"
	for _, line := range []string{
		"BEGIN;", "ROLLBACK extra", "COMMIT; DELETE FROM t WHERE n=1",
		"CREATE TABLE broken (\nCOMMIT;", "SQL COMMIT;;", "EXPLAIN COMMIT",
		"SET k new", "DELETE k", "COMPACT", "DEFINE u n:INT", "CREATE TABLE u (n INT)", "DROP TABLE t",
		"INSERT INTO t VALUES(1)", "UPDATE t SET n=NULL WHERE n=1", "SELECT bad FROM t",
	} {
		got := session(t, setup+line+check)
		msg, ok := strings.CutPrefix(got, "OK\nOK\nOK\nOK 1\nERR ")
		_, after, _ := strings.Cut(msg, "\n")
		if !ok || after != want {
			t.Errorf("%q: expected a rejected statement with transaction intact, got %q", line, got)
		}
	}
}

// Reuse the same database to check the CLI releases the writer even before
// the database is closed. A later session must see only committed rows.
func TestTransactionEndOfSession(t *testing.T) {
	const input = "DEFINE t n:INT\nBEGIN\nINSERT INTO t VALUES(1)\n"
	for _, tc := range []struct {
		name string
		in   io.Reader
		out  io.Writer
		want error
	}{
		{"EOF", strings.NewReader(input), io.Discard, nil},
		{"EXIT", strings.NewReader(input + "EXIT\nCOMMIT"), io.Discard, nil},
		{"read error", io.MultiReader(strings.NewReader(input+"COMMIT"), iotest.ErrReader(io.ErrUnexpectedEOF)), io.Discard, io.ErrUnexpectedEOF},
		{"write error", strings.NewReader(input + "COMMIT"), &failingWriter{writesLeft: 3}, io.ErrClosedPipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var db storage.DB
			if err := run(&db, tc.in, tc.out); !errors.Is(err, tc.want) {
				t.Fatalf("session error: %v, want %v", err, tc.want)
			}
			var out strings.Builder
			if err := run(&db, strings.NewReader("BEGIN\nSELECT * FROM t\nROLLBACK"), &out); err != nil || out.String() != banner+"OK\nn\n-\n(0 rows)\nOK\n" {
				t.Fatalf("next session: %q, %v", out.String(), err)
			}
		})
	}
}

func TestCommitAndReplyFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commit.db")
	sessionAt(t, path, "DEFINE t n:INT")
	const input = "BEGIN;\nINSERT INTO t VALUES(1)\nCOMMIT;\nDROP TABLE t\n"

	// Simulate an unavailable row snapshot during COMMIT.
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := os.Mkdir(path+"-rows", 0700); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := run(db, strings.NewReader(input), &out); err == nil || out.String() != banner+"OK\nOK 1\n" {
		t.Fatalf("commit failure: %q, %v", out.String(), err)
	}

	// A successful COMMIT survives failure to deliver its OK.
	other := filepath.Join(t.TempDir(), "reply.db")
	sessionAt(t, other, "DEFINE t n:INT")
	if err := start(other, strings.NewReader(input), &failingWriter{writesLeft: 3}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("reply error: %v", err)
	}
	if got := sessionAt(t, other, "SELECT * FROM t"); got != "n\n-\n1\n(1 row)\n" {
		t.Fatalf("state after reply failure: %q", got)
	}
}
