package storage

import (
	"errors"
	"math"
	"reflect"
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
