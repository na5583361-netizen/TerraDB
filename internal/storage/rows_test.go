package storage

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

func keyTable(name string) schema.Table {
	t := intTable(name)
	t.Columns[0].PrimaryKey = true
	return t
}

func mustRows(t *testing.T, db *DB, name string, want [][]any) {
	t.Helper()
	got, err := db.Rows(name)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %#v, %v, want %#v", name, got, err, want)
	}
}

func TestSQLRowSnapshotAndPrimaryIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "索引.db")
	putFile(t, path, oldLog)
	table := schema.Table{Name: "記録", Columns: []schema.Column{
		{Name: "名前", Type: schema.String, Nullable: true},
		{Name: "id", Type: schema.Int, PrimaryKey: true},
		{Name: "有効", Type: schema.Bool, Nullable: true},
	}}
	values := [][]any{{nil, int64(math.MinInt64), true}, {"\x00東京\n", int64(math.MaxInt64), false}, {"", int64(0), nil}}
	for i := range 128 {
		values = append(values, []any{"試験", int64(-i - 1), true})
	}
	verify := func(db *DB) {
		t.Helper()
		for n, row := range values {
			i, got, ok, err := db.LookupPrimary(table.Name, row[1])
			if err != nil || !ok || i != n || !slices.Equal(got, row) {
				t.Fatalf("key %v: position %d, %#v, %t, %v", row[1], i, got, ok, err)
			}
			got[0] = "mutated"
		}
		if _, _, ok, err := db.LookupPrimary(table.Name, int64(1)); ok || err != nil {
			t.Fatalf("miss: %v, %v", ok, err)
		}
		for _, v := range []any{nil, "1", true} {
			if _, _, _, err := db.LookupPrimary(table.Name, v); !errors.Is(err, schema.ErrInvalid) {
				t.Fatalf("invalid key %v: %v", v, err)
			}
		}
		mustRows(t, db, table.Name, values)
		checkContents(t, db, map[string]string{"k": "v"})
	}
	withDB(t, path, func(db *DB) {
		if err := db.DefineTable(table); err != nil {
			t.Fatal(err)
		}
		input := cloneRows(values)
		if err := db.ReplaceRows(table.Name, input); err != nil {
			t.Fatal(err)
		}
		input[0][1] = int64(7)
		input[1] = nil
		output, err := db.Rows(table.Name)
		if err != nil {
			t.Fatal(err)
		}
		output[0][0] = "mutated"
		output[1] = nil
		verify(db)
		before := db.rowBytes
		for _, bad := range [][][]any{
			{values[0], values[0]},
			{values[0], {"x", nil, false}},
			{values[0], {"x", int64(1)}},
			{values[0], {"\xff", int64(1), true}},
		} {
			if err := db.ReplaceRows(table.Name, bad); !errors.Is(err, schema.ErrInvalid) {
				t.Fatalf("accepted invalid rows: %v", err)
			}
			checkFile(t, path+rowsSuffix, string(before))
			verify(db)
		}
	})
	// Windows denies a second handle access to the locked header byte.
	checkFile(t, path, oldLog)
	withDB(t, path, func(db *DB) {
		before := db.rowBytes
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
		checkFile(t, path+rowsSuffix, string(before))
		verify(db)
	})
	withDB(t, path, verify)
	withDB(t, path, func(db *DB) {
		if err := db.ReplaceRows(table.Name, nil); err != nil {
			t.Fatal(err)
		}
	})
	withDB(t, path, func(db *DB) {
		desc, err := db.DescribeTable(table.Name)
		if err != nil || !reflect.DeepEqual(desc, table) {
			t.Fatalf("lost constraints: %v, %v", desc, err)
		}
		if _, _, ok, err := db.LookupPrimary(table.Name, int64(0)); ok || err != nil {
			t.Fatalf("index after removal: %v, %v", ok, err)
		}
		if err := db.DropTable(table.Name); err != nil {
			t.Fatal(err)
		}
	})
	for _, suffix := range []string{schemaSuffix, rowsSuffix} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected sidecar %q: %v", suffix, err)
		}
	}
}

func TestRowLimitsRejectBeforePublishing(t *testing.T) {
	var db DB
	table := schema.Table{Name: "t", Columns: []schema.Column{{Name: "s", Type: schema.String}}}
	if err := db.DefineTable(table); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceRows("t", [][]any{{"kept"}}); err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("x", 1<<20)
	tooBig := make([][]any, 64)
	for i := range tooBig {
		tooBig[i] = []any{large}
	}
	for _, bad := range [][][]any{tooBig, make([][]any, maxCells+1)} {
		if err := db.ReplaceRows("t", bad); !errors.Is(err, schema.ErrInvalid) {
			t.Fatalf("size: %v", err)
		}
		mustRows(t, &db, "t", [][]any{{"kept"}})
	}
	if err := db.ReplaceRows("t", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := db.LookupPrimary("t", "key"); !errors.Is(err, schema.ErrInvalid) {
		t.Fatalf("missing key: %v", err)
	}
}

// Interrupt the v1 catalog replacement on either side of the decision point.
// Unrelated values must survive, and the pending flag must clear exactly once.
func TestInterruptedTableChange(t *testing.T) {
	for _, create := range []bool{false, true} {
		for _, installed := range []bool{false, true} {
			t.Run(fmt.Sprintf("create=%t/installed=%t", create, installed), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "tables.db")
				stop := errors.New("interrupted")
				replace := func(tmp, dest string) error {
					if installed {
						if err := os.Rename(tmp, dest); err != nil {
							t.Fatal(err)
						}
					}
					return stop
				}
				withDB(t, path, func(db *DB) {
					if err := db.DefineTable(keyTable("base")); err != nil {
						t.Fatal(err)
					}
					if err := db.ReplaceRows("base", [][]any{{int64(1)}}); err != nil {
						t.Fatal(err)
					}
					var err error
					if create {
						err = db.defineTable(keyTable("t"), replace)
					} else {
						if err := db.DefineTable(keyTable("t")); err != nil {
							t.Fatal(err)
						}
						if err := db.ReplaceRows("t", [][]any{{int64(7)}}); err != nil {
							t.Fatal(err)
						}
						next := db.catalog.Clone()
						if err := next.Drop("t"); err != nil {
							t.Fatal(err)
						}
						err = db.changeTable(next, db.rows.with("t", nil), "t", replace)
					}
					if !errors.Is(err, stop) || db.Set("later", "value") == nil || db.ReplaceRows("base", nil) == nil || db.DropTable("base") == nil {
						t.Fatalf("writes after interrupted change: %v", err)
					}
				})
				for range 2 {
					withDB(t, path, func(db *DB) {
						mustRows(t, db, "base", [][]any{{int64(1)}})
						_, err := db.DescribeTable("t")
						if (err == nil) != (create == installed) {
							t.Fatalf("wrong restored catalog: %v", db.Tables())
						}
						if !create && !installed {
							mustRows(t, db, "t", [][]any{{int64(7)}})
						}
						if !bytes.Equal(db.rowBytes, encodeRows(db.rows, "")) {
							t.Fatal("marker survived recovery")
						}
						checkFile(t, path+rowsSuffix, string(db.rowBytes))
					})
				}
			})
		}
	}
}

func TestChangedSidecarStopsWrites(t *testing.T) {
	for _, suffix := range []string{schemaSuffix, rowsSuffix} {
		path := filepath.Join(t.TempDir(), "external.db")
		withDB(t, path, func(db *DB) {
			if err := db.DefineTable(keyTable("t")); err != nil {
				t.Fatal(err)
			}
			putFile(t, path+suffix, "other")
			if err := db.ReplaceRows("t", [][]any{{int64(1)}}); err == nil || db.Set("k", "x") == nil {
				t.Fatal("overwrote changed snapshot")
			}
			checkFile(t, path+suffix, "other")
		})
	}
}

// The first CREATE and last DROP have an absent catalog on one side of the
// change. A pending group must not be resurrected under the same table name.
func TestPendingRowsWithoutCatalog(t *testing.T) {
	for _, populated := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "only.db")
		g := &tableRows{table: keyTable("t")}
		if populated {
			g.values = [][]any{{int64(7)}}
		}
		pending := string(encodeRows(rowSet{"t": g}, "t"))
		putFile(t, path+rowsSuffix, pending)
		// Do not clean up metadata until the primary has passed validation.
		for _, missing := range []bool{true, false} {
			if !missing {
				putFile(t, path, "broken")
			}
			if db, err := Open(path); err == nil {
				db.Close()
				t.Fatal("unexpected open")
			}
			checkFile(t, path+rowsSuffix, pending)
		}
		putFile(t, path, goldenHeader)
		withDB(t, path, func(db *DB) {
			if len(db.Tables()) != 0 {
				t.Fatal("uncommitted table restored")
			}
			if err := db.DefineTable(keyTable("t")); err != nil {
				t.Fatal(err)
			}
		})
		withDB(t, path, func(db *DB) {
			if _, _, ok, err := db.LookupPrimary("t", int64(7)); err != nil || ok {
				t.Fatalf("stale row after CREATE: %v, %v", ok, err)
			}
		})
	}
}

func TestRowReplacementInterrupted(t *testing.T) {
	for _, installed := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "update.db")
		putFile(t, path, goldenHeader)
		putFile(t, path+schemaSuffix, goldenSchema)
		putFile(t, path+rowsSuffix, goldenRows)
		next := encodeRows(rowSet{"t": {table: keyTable("t"), values: [][]any{{int64(2)}, {int64(3)}}}}, "")
		stop := errors.New("interrupted")
		err := saveSnapshot(path+rowsSuffix, maxRowsSize, []byte(goldenRows), next, func(tmp, dest string) error {
			if installed {
				if err := os.Rename(tmp, dest); err != nil {
					t.Fatal(err)
				}
			}
			return stop
		})
		if !errors.Is(err, stop) {
			t.Fatalf("replacement error: %v", err)
		}
		withDB(t, path, func(db *DB) {
			if installed {
				mustRows(t, db, "t", [][]any{{int64(2)}, {int64(3)}})
			} else {
				mustRows(t, db, "t", [][]any{{int64(-2)}})
			}
		})
	}
}
