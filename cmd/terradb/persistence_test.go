package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

func TestFileSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "測定 値.db")
	for _, session := range []struct{ input, want string }{
		{"SET k last\nSET 気温 20 C\nSET 気温 21 C\nEXIT\n", "OK\nOK\nOK\n"},
		{"KEYS\nGET 気温\nDELETE k", "k\n気温\n21 C\nOK\n"},
		{"EXISTS k\nGET k\nCOUNT\n", "false\nNOT FOUND\n1\n"},
	} {
		if got := sessionAt(t, path, session.input); got != session.want {
			t.Fatalf("got %q, want %q", got, session.want)
		}
	}
}

func TestCompactionAcrossSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compact.db")
	input := "SET k old\nSET k new\nSET gone x\nDELETE gone\n"
	if got := sessionAt(t, path, input); got != "OK\nOK\nOK\nOK\n" {
		t.Fatalf("setup: %q", got)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	got := sessionAt(t, path, "COMPACT extra\nstats\nCoMpAcT\nSTATS\nGET k\nGET gone\n")
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() >= before.Size() {
		t.Fatalf("file did not shrink: %d to %d bytes", before.Size(), after.Size())
	}
	want := fmt.Sprintf(`ERR usage: COMPACT
Active keys: 1
Total records: 4
File size (bytes): %d
Obsolete records: 3
Before compaction (bytes): 0
After compaction (bytes): 0
OK
Active keys: 1
Total records: 1
File size (bytes): %d
Obsolete records: 0
Before compaction (bytes): %d
After compaction (bytes): %d
new
NOT FOUND
`, before.Size(), after.Size(), before.Size(), after.Size())
	if got != want {
		t.Fatalf("got:\n%swant:\n%s", got, want)
	}

	got = sessionAt(t, path, "GET k\nGET gone\nSTATS\n")
	want = fmt.Sprintf(`new
NOT FOUND
Active keys: 1
Total records: 1
File size (bytes): %d
Obsolete records: 0
Before compaction (bytes): 0
After compaction (bytes): 0
`, after.Size())
	if got != want {
		t.Fatalf("after restart got:\n%swant:\n%s", got, want)
	}
}

func TestRejectCorruptionBeforeProcessingInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.db")
	if err := os.WriteFile(path, []byte("TDBF"), 0600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := start(path, strings.NewReader("SET k v\n"), &out)
	if !errors.Is(err, io.ErrUnexpectedEOF) || out.Len() != 0 {
		t.Fatalf("got %v and output %q", err, out.String())
	}
}

func TestEmptyStoredValueProducesOneLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty-value.db")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Set("k", ""), db.Close()); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := start(path, strings.NewReader("GET k\nGET other\n"), &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != banner+"\nNOT FOUND\n" {
		t.Fatalf("empty and missing values: %q", got)
	}
}

func TestOutputFailureAfterCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.db")
	err := start(path, strings.NewReader("SET k v\nDELETE k\n"), &failingWriter{writesLeft: 1})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected failed reply, got %v", err)
	}
	// The SET was synced before the failed reply. No later commands should run.
	var out strings.Builder
	if err := start(path, strings.NewReader("GET k\n"), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != banner+"v\n" {
		t.Fatalf("unexpected state after output failure: %q", out.String())
	}
}

func TestOversizedInputPreservesStateAndResumes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "limits.db")
	in := io.MultiReader(
		strings.NewReader("SET k old\nSET "+strings.Repeat("k", 65537)+" value\n"),
		strings.NewReader("SET k "+strings.Repeat("x", maxLineSize)),
		strings.NewReader("DELETE k\nGET k\nCOUNT\n"),
	)
	var out strings.Builder
	if err := start(path, in, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimPrefix(out.String(), banner), "\n")
	if len(lines) != 6 || lines[0] != "OK" || !strings.HasPrefix(lines[1], "ERR ") ||
		!strings.HasPrefix(lines[2], "ERR ") || lines[3] != "old" || lines[4] != "1" {
		t.Fatalf("unexpected replies: %.200q", out.String())
	}
}

func TestRangeSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "range.db")
	input := "RANGE a z\nSET a old\nSET A first\nSET aa gone\nSET 猫 ねこ\n" +
		"SET a two words  \nSET あ かな\nDELETE aa\nrAnGe\tA　あ  \n" +
		"RANGE a a\nRANGE b z\nRANGE 猫 A\nRANGE a 猫\nCOUNT\n"
	want := "(empty)\n" + strings.Repeat("OK\n", 7) +
		"A first\na two words  \nあ かな\na two words  \n(empty)\n(empty)\n" +
		"a two words  \nあ かな\n猫 ねこ\n4\n"
	for _, mode := range []string{":memory:", path} {
		if got := sessionAt(t, mode, input); got != want {
			t.Fatalf("%s got %q, want %q", mode, got, want)
		}
	}
	const rows = "A first\na two words  \nあ かな\n猫 ねこ\n"
	if got := sessionAt(t, path, "COMPACT\nRANGE A 猫\n"); got != "OK\n"+rows {
		t.Fatalf("after COMPACT: %q", got)
	}
	if got := sessionAt(t, path, "RANGE A 猫"); got != rows {
		t.Fatalf("after restart: %q", got)
	}
}

func TestRangeOutputFailureStopsSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.db")
	sessionAt(t, path, "SET a 1\nSET b 2\n")
	// Write the banner and the first pair, then fail during RANGE.
	err := start(path, strings.NewReader("RANGE a b\nDELETE a\n"), &failingWriter{writesLeft: 2})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("range output error = %v", err)
	}
	if got := sessionAt(t, path, "GET a"); got != "1\n" {
		t.Fatalf("processed a command after output failed: %q", got)
	}
}
