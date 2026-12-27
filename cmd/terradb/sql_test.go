package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSessions(t *testing.T) {
	const input = `SET 測定 original
DEFINE 測定 場所:STRING 値:INT
pArSe　CREATE TABLE 測定 (別名 BOOL);
PARSE INSERT INTO 測定 VALUES ('東京 駅', -2)
PARSE SELECT * FROM 測定;
PARSE UPDATE 測定 SET 値 = 0 WHERE 場所 = '東京 駅'
PARSE DELETE FROM 測定;
PARSE DROP TABLE 測定;
PARSE
PARSE SELECT 名, FROM 測定
PARSE INSERT INTO 測定 VALUES ('未完)
PARSE DELETE FROM 測定; DELETE FROM 測定;
PARSE SELECT * FROM 測定 LIMIT -1
TABLES
DESCRIBE 測定
VALIDATE 測定 "東京 駅" -2
RANGE 測定 測定
DELETE 測定
COUNT`
	for _, path := range []string{":memory:", filepath.Join(t.TempDir(), "test.db")} {
		out, ok := strings.CutPrefix(sessionAt(t, path, input), "OK\nOK\n")
		if !ok {
			t.Fatalf("%s: setup failed:\n%s", path, out)
		}
		// Even CREATE for an existing table must parse without checking the catalog.
		var line string
		for _, kind := range []string{"CREATE TABLE", "INSERT", "SELECT", "UPDATE", "DELETE", "DROP TABLE"} {
			var reply struct {
				Kind string
				AST  struct{ Table string }
			}
			line, out, _ = strings.Cut(out, "\n")
			if err := json.Unmarshal([]byte(line), &reply); err != nil || reply.Kind != kind || reply.AST.Table != "測定" {
				t.Errorf("%s: expected %s AST, got %q", path, kind, line)
			}
		}
		for _, prefix := range []string{
			"ERR ",
			"ERR sql at line 1, column 11:", // FROM after the comma
			"ERR sql at line 1, column 24:", // unclosed quote
			"ERR sql at line 1, column 17:", // second DELETE
			"ERR sql at line 1, column 24:", // negative LIMIT
		} {
			line, out, _ = strings.Cut(out, "\n")
			if !strings.HasPrefix(line, prefix) {
				t.Errorf("%s: expected %q, got %q", path, prefix, line)
			}
		}
		if out != "測定\n場所:STRING\n値:INT\nOK\n測定 original\nOK\n0\n" {
			t.Fatalf("%s: unexpected state after PARSE:\n%s", path, out)
		}
	}
}

func TestParseSelectClauses(t *testing.T) {
	const input = `PARSE SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
PARSE SELECT * FROM 測定 WHERE 場所 IS NOT NULL LIMIT 0;`
	const want = `{"kind":"SELECT","ast":{"table":"users","columns":["name"],"where":{"column":"age","operator":">=","value":{"type":"INT","value":18}},"orderBy":[{"column":"name","direction":"ASC"}],"limit":10}}
{"kind":"SELECT","ast":{"table":"測定","columns":["*"],"where":{"column":"場所","operator":"IS NOT NULL"},"limit":0}}
`
	if got := session(t, input); got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
}

func TestParsePreservesFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	sessionAt(t, path, "SET t old\nSET t new")
	before := read(path)
	const input = "PARSE CREATE TABLE extra (v INT)\nPARSE DELETE FROM t\nPARSE DROP TABLE t\nPARSE SELECT * FROM\n"
	sessionAt(t, path, input)
	if _, err := os.Stat(path + "-schema"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no schema file, stat error = %v", err)
	}
	sessionAt(t, path, "DEFINE t v:INT")
	schema := read(path + "-schema")
	sessionAt(t, path, input)
	if read(path) != before || read(path+"-schema") != schema {
		t.Fatal("PARSE changed the log or schema snapshot")
	}
	if got := sessionAt(t, path, "GET t\nTABLES\nDESCRIBE t"); got != "new\nt\nv:INT\n" {
		t.Fatalf("after restart: %q", got)
	}
}

func TestParseOutputFailureStopsSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.db")
	input := strings.NewReader("PARSE SELECT * FROM t\nSET k later\n")
	if err := start(path, input, &failingWriter{writesLeft: 1}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected reply failure, got %v", err)
	}
	if got := sessionAt(t, path, "COUNT"); got != "0\n" {
		t.Fatalf("processed a command after output failed: %q", got)
	}
}

func TestLexSession(t *testing.T) {
	const input = "lEx　SeLeCt 名 FROM 表;\nLEX SELECT FROM\nLEX x '未完\nLEX\nCOUNT"
	const want = `1:1 SELECT "SeLeCt"
1:8 identifier "名"
1:10 FROM "FROM"
1:15 identifier "表"
1:16 ; ";"
1:17 EOF ""
1:1 SELECT "SELECT"
1:8 FROM "FROM"
1:12 EOF ""
ERR sql at line 1, column 3: unterminated string
ERR usage: LEX sql
0
`
	if got := session(t, input); got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
	if got := session(t, "LEX "+strings.Repeat(",", maxLexTokens+1)+"\nCOUNT"); got != "ERR LEX exceeds 20000 tokens\n0\n" {
		t.Fatalf("unexpected LEX limit reply: %.100q", got)
	}
	err := start(":memory:", strings.NewReader("LEX SELECT * FROM t"), &failingWriter{writesLeft: 2})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("failed output: %v", err)
	}
}
