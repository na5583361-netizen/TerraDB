package storage

import (
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

func TestRowPageIsolation(t *testing.T) {
	var db DB
	for _, table := range []schema.Table{intTable("a"), intTable("b")} {
		if err := db.DefineTable(table); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.ReplaceRows("b", [][]any{{int64(1)}, {int64(2)}}); err != nil {
		t.Fatal(err)
	}
	view, err := db.View()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.DropTable("b"); err != nil {
		t.Fatal(err)
	}
	counts := view.TableCounts()
	if !reflect.DeepEqual(counts, map[string]int{"a": 0, "b": 2}) {
		t.Fatalf("counts from prior view: %v", counts)
	}
	rows, total, err := view.RowPage("b", 1, math.MaxInt)
	if err != nil || total != 2 || !reflect.DeepEqual(rows, [][]any{{int64(2)}}) {
		t.Fatalf("second row: %v, total %d, %v", rows, total, err)
	}
	rows[0][0] = nil
	if again, _, err := view.RowPage("b", 1, 1); err != nil || again[0][0] != int64(2) {
		t.Fatalf("caller changed a published row: %v, %v", again, err)
	}
	if rows, total, err := view.RowPage("b", math.MaxInt, 1); err != nil || len(rows) != 0 || total != 2 {
		t.Fatalf("past last page: %v, total %d, %v", rows, total, err)
	}
	if _, _, err := view.RowPage("b", -1, 1); !errors.Is(err, schema.ErrInvalid) {
		t.Fatalf("negative offset: %v", err)
	}
}

func TestSetIfConcurrentCreate(t *testing.T) {
	var db DB
	ready := make(chan struct{})
	writes := make(chan bool, 8)
	for range cap(writes) {
		go func() {
			<-ready
			ok, err := db.SetIf("key", "", false)
			if err != nil {
				t.Error(err)
			}
			writes <- ok
		}()
	}
	close(ready)
	n := 0
	for range cap(writes) {
		if <-writes {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d conditional creates succeeded", n)
	}
	tx := beginTx(t, &db)
	if ok, err := db.SetIf("key", "busy", true); ok || !errors.Is(err, ErrTransaction) {
		t.Fatalf("updated during a transaction: %t, %v", ok, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.SetIf("key", "new", true); !ok || err != nil {
		t.Fatalf("updating an empty value: %t, %v", ok, err)
	}
}

func TestKeyPageAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pages.db")
	withDB(t, path, func(db *DB) {
		for _, key := range []string{"c", "a", "ba", "b", "d", "b", "bc", "\xff"} {
			if err := db.Set(key, "value"); err != nil {
				t.Fatal(err)
			}
		}
		if ok, err := db.Delete("c"); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
	})
	withDB(t, path, func(db *DB) {
		db.file = failingReaderAt{db.file} // Listing must never fetch values.
		tx := beginTx(t, db)
		for _, tc := range []struct {
			start, end, search string
			offset, limit      int
			want               []string
			total              int
		}{
			{"", "", "", 1, math.MaxInt, []string{"b", "ba", "bc", "d", "\xff"}, 6},
			{"", "", "", math.MaxInt, 1, []string{}, 6},
			{"ab", "c", "b", 1, 1, []string{"ba"}, 3},
			{"b", "b", "", 0, 1, []string{"b"}, 1},
			{"d", "", "", 0, 2, []string{"d", "\xff"}, 2},
			{"", "", "b", math.MaxInt, 1, []string{}, 3},
			{"", "bc", "", 0, 0, []string{}, 4},
			{"", "", "", -1, 1, nil, 0},
			{"", "", "b", 0, -1, nil, 0},
		} {
			page, total := db.KeyPage(tc.start, tc.end, tc.search, tc.offset, tc.limit)
			if !reflect.DeepEqual(page, tc.want) || total != tc.total {
				t.Fatalf("%+v: got %#v, total %d", tc, page, total)
			}
		}
		if err := db.Set("blocked", ""); !errors.Is(err, ErrTransaction) {
			t.Fatalf("lost write reservation: %v", err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestConcurrentKeyPages(t *testing.T) {
	var db DB
	if err := db.Set("b", ""); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, end := range []string{"", "b"} {
		wg.Go(func() {
			for range 1000 {
				page, total := db.KeyPage("", end, "", 0, 1)
				if len(page) != 1 || !(total == 1 && page[0] == "b" || total == 2 && page[0] == "a") {
					t.Errorf("inconsistent page %q and total %d", page, total)
					return
				}
			}
		})
	}
	defer wg.Wait()
	for range 500 {
		if err := db.Set("a", ""); err != nil {
			t.Fatal(err)
		}
		if ok, err := db.Delete("a"); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
}
