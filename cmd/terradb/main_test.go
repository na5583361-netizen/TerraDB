package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

const banner = "TerraDB v0.11.0\n"

func session(t *testing.T, input string) string {
	t.Helper()
	return sessionAt(t, ":memory:", input)
}

func sessionAt(t *testing.T, path, input string) string {
	t.Helper()
	var out bytes.Buffer
	if err := start(path, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	reply, ok := strings.CutPrefix(out.String(), banner)
	if !ok {
		t.Fatalf("missing banner %q", banner)
	}
	return reply
}

func TestRun(t *testing.T) {
	if got := session(t, ""); got != "" {
		t.Fatalf("unexpected response after EOF: %q", got)
	}
}

func TestSession(t *testing.T) {
	input := `COUNT
KEYS
get 名前
DELETE 名前
SeT 名前 山田 太郎
EXISTS 名前
GET 名前
SET 名前 佐藤 花子
SET b two
SET B one
KEYS
count
get 名前
Delete 名前
exists 名前
GET 名前
COUNT
eXit
COUNT
`
	want := `0
(empty)
NOT FOUND
NOT FOUND
OK
true
山田 太郎
OK
OK
OK
B
b
名前
3
佐藤 花子
OK
false
NOT FOUND
2
`
	if got := session(t, input); got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
	if got := session(t, "COUNT\n"); got != "0\n" {
		t.Fatalf("new session retained data: %q", got)
	}
}

func TestWhitespaceAndFinalLine(t *testing.T) {
	input := "\r\n \t\n SET\t挨拶　こんにちは  世界\t!  \r\nGET 挨拶  "
	if got, want := session(t, input), "OK\nこんにちは  世界\t!  \n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLongValue(t *testing.T) {
	value := strings.Repeat("長い 値", 20000)
	got := session(t, "SET k "+value+"\nGET k\nCOUNT\n")
	if got != "OK\n"+value+"\n1\n" {
		t.Fatalf("failed to round-trip %d bytes and continue", len(value))
	}
}

func TestInvalidCommands(t *testing.T) {
	for _, line := range []string{
		"unknown", "SET", "SET k", "SET k   ", "GET", "GET k x",
		"DELETE", "DELETE k x", "EXISTS", "EXISTS k x", "KEYS k",
		"RANGE", "RANGE k", "RANGE k   ", "RANGE a b c",
		"COUNT k", "STATS k", "COMPACT k", "HELP k", "EXIT k",
	} {
		t.Run(line, func(t *testing.T) {
			got := session(t, "SET k original\n"+line+"\nGET k\nCOUNT\n")
			parts := strings.Split(got, "\n")
			if len(parts) != 5 || !strings.HasPrefix(parts[1], "ERR ") ||
				!strings.HasSuffix(got, "\noriginal\n1\n") {
				t.Fatalf("expected one error and unchanged data, got %q", got)
			}
		})
	}
}

func TestHelp(t *testing.T) {
	got := session(t, "help\n")
	for _, usage := range []string{"SET key value", "GET key", "DELETE key", "EXISTS key", "KEYS", "RANGE start end", "COUNT", "STATS", "COMPACT",
		"DEFINE table name:TYPE", "TABLES", "DESCRIBE table", "VALIDATE table value", "LEX sql", "PARSE sql", "SQL statement", "EXPLAIN sql",
		"BEGIN", "COMMIT", "ROLLBACK", "HELP", "EXIT"} {
		if !strings.Contains(got, usage) {
			t.Errorf("missing %q in help output", usage)
		}
	}
}

func TestInMemoryStatsAndCompact(t *testing.T) {
	got := session(t, "SET k v\ncompact\nSTATS\nGET k\n")
	want := `OK
ERR COMPACT requires a database file
Active keys: 1
Total records: 0
File size (bytes): 0
Obsolete records: 0
Before compaction (bytes): 0
After compaction (bytes): 0
v
`
	if got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}
}

func TestRunReadError(t *testing.T) {
	in := io.MultiReader(strings.NewReader("COUNT\nSET k partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
	var out bytes.Buffer
	if err := start(":memory:", in, &out); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("start() error = %v, want %v", err, io.ErrUnexpectedEOF)
	}
	if got := out.String(); got != banner+"0\n" {
		t.Fatalf("incomplete input produced a reply: %q", got)
	}
}

type failingWriter struct{ writesLeft int }

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.writesLeft == 0 {
		return 0, io.ErrClosedPipe
	}
	w.writesLeft--
	return len(p), nil
}

func TestRunWriteError(t *testing.T) {
	// Fail either the banner or the first command reply.
	for _, n := range []int{0, 1} {
		err := start(":memory:", strings.NewReader("COUNT\n"), &failingWriter{writesLeft: n})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("after %d writes: got %v, want %v", n, err, io.ErrClosedPipe)
		}
	}
}
