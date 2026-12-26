package storage

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func checkRange(t *testing.T, db *DB, want map[string]string, start, end string) {
	t.Helper()
	var keys []string
	for key := range want {
		if start <= key && key <= end {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	i := 0
	err := db.Range(start, end, func(key, value string) error {
		if i >= len(keys) || key != keys[i] || value != want[key] {
			t.Fatalf("unexpected result %d: %q = %q", i, key, value)
		}
		i++
		return nil
	})
	if err != nil || i != len(keys) {
		t.Fatalf("Range(%q, %q) returned %d of %d pairs, error %v", start, end, i, len(keys), err)
	}
}

func TestRangeAfterReplayAndCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "range.db")
	// Build a v1 log in non-key order, with enough live keys for multiple
	// internal levels. Write the fixture once to avoid thousands of syncs.
	raw := []byte(goldenHeader)
	want := make(map[string]string)
	appendRecord := func(rec record) {
		buf, err := encodeRecord(rec)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, buf...)
		if rec.op == opSet {
			want[rec.key] = rec.value
		} else {
			delete(want, rec.key)
		}
	}
	const size = 1500
	for i := range size {
		key := fmt.Sprintf("k%04d", (i*37)%size)
		appendRecord(record{opSet, key, "old"})
		appendRecord(record{opSet, key, "value of " + key})
		if i%4 == 0 {
			appendRecord(record{opDelete, key, ""})
		}
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}

	check := func(db *DB) {
		checkContents(t, db, want)
		checkRange(t, db, want, "k0000", "k1499")
		checkRange(t, db, want, "k0017", "k1433")
		checkRange(t, db, want, "k0032", "k0032")
		checkRange(t, db, want, "k0100", "k0200")
	}
	withDB(t, path, func(db *DB) {
		check(db)
		for key, value := range map[string]string{"k0032": "", "k0017": "updated 日本語"} {
			if err := db.Set(key, value); err != nil {
				t.Fatal(err)
			}
			want[key] = value
		}
		if deleted, err := db.Delete("k0101"); err != nil || !deleted {
			t.Fatalf("Delete(k0101) = %t, %v", deleted, err)
		}
		delete(want, "k0101")
		check(db)
		old, _ := db.offsets.Get("k0017")
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
		if offset, ok := db.offsets.Get("k0017"); !ok || offset >= old {
			t.Fatalf("expected a new, lower offset for k0017, got %d after %d", offset, old)
		}
		check(db)
		if err := db.Set("k0101", "back"); err != nil {
			t.Fatal(err)
		}
		want["k0101"] = "back"
		check(db)
	})
	withDB(t, path, check)
}

func TestRangeReadAndVisitorErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reads.db")
	withDB(t, path, func(db *DB) {
		for _, key := range []string{"a", "b", "c"} {
			if err := db.Set(key, key); err != nil {
				t.Fatal(err)
			}
		}
		// A valid record with the wrong key must fail the same check as GET.
		offset, _ := db.offsets.Get("c")
		db.offsets.Set("b", offset)
		checkRange(t, db, map[string]string{"a": "a"}, "a", "a")
		var visited []string
		err := db.Range("a", "c", func(key, _ string) error {
			visited = append(visited, key)
			return nil
		})
		if err == nil || !slices.Equal(visited, []string{"a"}) {
			t.Fatalf("mismatched index: visited %q, error %v", visited, err)
		}
		err = db.Range("a", "c", func(_, _ string) error { return io.ErrClosedPipe })
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("visitor error = %v", err)
		}
		db.file = failingReaderAt{db.file}
		checkRange(t, db, nil, "d", "z")
		checkRange(t, db, nil, "c", "a")
		err = db.Range("a", "a", func(_, _ string) error {
			t.Fatal("received unreadable value")
			return nil
		})
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("read error = %v", err)
		}
	})
}
