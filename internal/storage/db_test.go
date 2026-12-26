package storage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func withDB(t *testing.T, path string, run func(*DB)) {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	run(db)
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("database bytes = %x, want %x", got, want)
	}
}

func TestAppendAndReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	withDB(t, path, func(db *DB) {
		if db.Count() != 0 {
			t.Fatal("new database is not empty")
		}
	})
	checkFile(t, path, goldenHeader)

	withDB(t, path, func(db *DB) {
		for _, value := range []string{"v", "x"} {
			if err := db.Set("k", value); err != nil {
				t.Fatal(err)
			}
		}
	})
	const update = "\x01\x01\x00\x00\x00\x01\x00\x00\x00kx\xd5\x9d\x40\x56"
	const updated = goldenHeader + goldenSet + update
	checkFile(t, path, updated)

	withDB(t, path, func(db *DB) {
		if got, ok, err := db.Get("k"); err != nil || !ok || got != "x" || db.Count() != 1 {
			t.Fatalf("latest value not restored: %q, %t", got, ok)
		}
		if deleted, err := db.Delete("k"); !deleted || err != nil {
			t.Fatalf("Delete(k) = %t, %v", deleted, err)
		}
	})
	checkFile(t, path, updated+goldenDelete)

	withDB(t, path, func(db *DB) {
		if db.Exists("k") || db.Count() != 0 {
			t.Fatal("deleted key restored")
		}
		if deleted, err := db.Delete("k"); deleted || err != nil {
			t.Fatalf("Delete(missing) = %t, %v", deleted, err)
		}
	})
	checkFile(t, path, updated+goldenDelete)

	withDB(t, path, func(db *DB) {
		if err := db.Set("k", "v"); err != nil {
			t.Fatal(err)
		}
	})
	checkFile(t, path, updated+goldenDelete+goldenSet)
	withDB(t, path, func(db *DB) {
		if got, ok, err := db.Get("k"); err != nil || !ok || got != "v" {
			t.Fatalf("key reinserted after deletion = %q, %t", got, ok)
		}
	})
}

func TestReplayStrings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "測定.db")
	values := map[string]string{"温度": "室温 24°C", "A": "", "a": strings.Repeat("長い値", 10000)}
	withDB(t, path, func(db *DB) {
		for key, value := range values {
			if err := db.Set(key, value); err != nil {
				t.Fatal(err)
			}
		}
	})
	withDB(t, path, func(db *DB) {
		if got := db.Keys(); !slices.Equal(got, []string{"A", "a", "温度"}) || db.Count() != len(values) {
			t.Fatalf("restored keys = %q, count = %d", got, db.Count())
		}
		for key, want := range values {
			if got, ok, err := db.Get(key); err != nil || !ok || got != want || !db.Exists(key) {
				t.Errorf("failed to restore key %q", key)
			}
		}
	})
}

func TestOpenRejectsCorruptionWithoutChangingFile(t *testing.T) {
	badCRC := []byte(goldenDelete)
	badCRC[len(badCRC)-1] ^= 1
	for name, raw := range map[string]string{
		"empty":          "",
		"bad magic":      "oops\x01\x00",
		"future version": "TDBF\x02\x00",
		"middle CRC":     goldenHeader + goldenSet + string(badCRC) + goldenSet,
		"truncated tail": goldenHeader + goldenSet + goldenDelete[:len(goldenDelete)-1],
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "broken.db")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if db, err := Open(path); db != nil || err == nil {
				t.Fatal("Open should return no database and a non-nil error")
			}
			checkFile(t, path, raw)
		})
	}
}

func TestOpenMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "store.db")
	if db, err := Open(path); db != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Open with missing parent: got %v, want path not found", err)
	}
}

func TestExclusiveOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	withDB(t, path, func(*DB) {
		if second, err := Open(path); second != nil || err == nil {
			t.Fatal("opened the same file twice concurrently")
		}
	})
	withDB(t, path, func(db *DB) {
		if err := db.Set("k", "v"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestInvalidSetLeavesDBWritable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	withDB(t, path, func(db *DB) {
		if err := db.Set("k", "v"); err != nil {
			t.Fatal(err)
		}
		for _, input := range []struct{ key, value string }{
			{"", "v"},
			{strings.Repeat("k", maxKeySize+1), "v"},
			{"k", strings.Repeat("v", maxValueSize+1)},
		} {
			if err := db.Set(input.key, input.value); !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("invalid Set error = %v, want ErrInvalidRecord", err)
			}
		}
		if got, ok, err := db.Get("k"); err != nil || !ok || got != "v" || db.Count() != 1 {
			t.Fatal("invalid Set changed the in-memory index")
		}
		if deleted, err := db.Delete("k"); !deleted || err != nil {
			t.Fatalf("Delete after invalid Set = %t, %v", deleted, err)
		}
	})
	checkFile(t, path, goldenHeader+goldenSet+goldenDelete)
}
