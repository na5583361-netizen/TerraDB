package storage

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func checkContents(t *testing.T, db *DB, want map[string]string) {
	t.Helper()
	keys := slices.Sorted(maps.Keys(want))
	if got := db.Keys(); !slices.Equal(got, keys) || db.Count() != len(want) {
		t.Fatalf("keys = %q (count %d), want %q", got, db.Count(), keys)
	}
	for key, value := range want {
		got, ok, err := db.Get(key)
		if err != nil || !ok || got != value {
			t.Fatalf("Get(%q) returned %d bytes, found %t, error %v; want original %d bytes",
				key, len(got), ok, err, len(value))
		}
	}
}

func dbFileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func checkCompactStats(t *testing.T, db *DB, path string, active int, total, before, after int64) {
	t.Helper()
	got, err := db.Stats()
	if err != nil {
		t.Fatal(err)
	}
	want := Stats{
		ActiveKeys:      active,
		TotalRecords:    total,
		ObsoleteRecords: total - int64(active),
		FileSize:        dbFileSize(t, path),
		BeforeBytes:     before,
		AfterBytes:      after,
	}
	if got != want {
		t.Fatalf("Stats() = %+v, want %+v", got, want)
	}
}

func TestCompactPreservesLatestValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "測定.db")
	want := map[string]string{"空": "", "長文": strings.Repeat("値\x00\n", 20000)}
	withDB(t, path, func(db *DB) {
		for key, value := range want {
			if err := db.Set(key, value); err != nil {
				t.Fatal(err)
			}
		}
		records := int64(len(want))
		for round := range 8 {
			for i := range 24 {
				key := fmt.Sprintf("センサー:%d", i)
				value := fmt.Sprintf("測定値 %d %s", i, strings.Repeat("℃", round+1))
				if err := db.Set(key, value); err != nil {
					t.Fatal(err)
				}
				want[key] = value
				records++
			}
		}
		for i := 0; i < 24; i += 2 {
			key := fmt.Sprintf("センサー:%d", i)
			if deleted, err := db.Delete(key); err != nil || !deleted {
				t.Fatalf("Delete(%q) = %t, %v", key, deleted, err)
			}
			delete(want, key)
			records++
		}
		checkContents(t, db, want)
		checkCompactStats(t, db, path, len(want), records, 0, 0)

		before := dbFileSize(t, path)
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
		after := dbFileSize(t, path)
		expectedSize := int64(len(goldenHeader))
		for key, value := range want {
			expectedSize += int64(recordOverhead + len(key) + len(value))
		}
		if after >= before || after != expectedSize {
			t.Fatalf("file size changed from %d to %d, want %d", before, after, expectedSize)
		}
		checkContents(t, db, want)
		checkCompactStats(t, db, path, len(want), int64(len(want)), before, after)
	})
	withDB(t, path, func(db *DB) {
		checkContents(t, db, want)
		checkCompactStats(t, db, path, len(want), int64(len(want)), 0, 0)
	})
}

func TestCompactEmptyAndDeleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	headerSize := int64(len(goldenHeader))
	withDB(t, path, func(db *DB) {
		checkCompactStats(t, db, path, 0, 0, 0, 0)
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
		checkCompactStats(t, db, path, 0, 0, headerSize, headerSize)
		if err := db.Set("k", "v"); err != nil {
			t.Fatal(err)
		}
		if deleted, err := db.Delete("k"); err != nil || !deleted {
			t.Fatalf("Delete(k) = %t, %v", deleted, err)
		}
		if deleted, err := db.Delete("k"); err != nil || deleted {
			t.Fatalf("Delete(missing) = %t, %v", deleted, err)
		}
		checkCompactStats(t, db, path, 0, 2, headerSize, headerSize)
		before := dbFileSize(t, path)
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
		checkCompactStats(t, db, path, 0, 0, before, headerSize)
		checkContents(t, db, nil)
	})
	checkFile(t, path, goldenHeader)
	withDB(t, path, func(db *DB) {
		checkContents(t, db, nil)
		checkCompactStats(t, db, path, 0, 0, 0, 0)
	})
}

func TestCompactPhase2FileAndKeepWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "phase2.db")
	const original = goldenHeader + goldenSet + goldenDelete + goldenSet
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	withDB(t, path, func(db *DB) {
		checkCompactStats(t, db, path, 1, 3, 0, 0)
		before := int64(len(original))
		after := int64(len(goldenHeader + goldenSet))
		for range 2 {
			if err := db.Compact(); err != nil {
				t.Fatal(err)
			}
			checkContents(t, db, map[string]string{"k": "v"})
			checkCompactStats(t, db, path, 1, 1, before, after)
			before = after
		}

		// These writes must reach the replacement file while this DB is still open.
		if err := db.Set("new", "new value"); err != nil {
			t.Fatal(err)
		}
		if deleted, err := db.Delete("k"); err != nil || !deleted {
			t.Fatalf("Delete(k) = %t, %v", deleted, err)
		}
		checkCompactStats(t, db, path, 1, 3, after, after)
	})
	withDB(t, path, func(db *DB) {
		checkContents(t, db, map[string]string{"new": "new value"})
		checkCompactStats(t, db, path, 1, 3, 0, 0)
	})
}
