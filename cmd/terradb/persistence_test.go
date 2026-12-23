package main

import (
	"errors"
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
		var out strings.Builder
		if err := start(path, strings.NewReader(session.input), &out); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); got != banner+session.want {
			t.Fatalf("got %q, want %q", got, banner+session.want)
		}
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
