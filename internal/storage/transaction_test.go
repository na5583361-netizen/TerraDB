package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

func beginTx(t *testing.T, db *DB) *Tx {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestWriteSetAndViews(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tables.db")
	putFile(t, path, oldLog)
	original := [][]any{{int64(1)}}
	next := [][]any{{int64(2)}, {int64(3)}}
	withDB(t, path, func(db *DB) {
		for _, table := range []schema.Table{keyTable("a"), intTable("b")} {
			if err := db.DefineTable(table); err != nil {
				t.Fatal(err)
			}
			if err := db.ReplaceRows(table.Name, original); err != nil {
				t.Fatal(err)
			}
		}
		before, err := db.View()
		if err != nil {
			t.Fatal(err)
		}
		beforeBytes := string(db.rowBytes)
		for _, rollback := range []bool{true, false} {
			tx := beginTx(t, db)
			rows := cloneRows(next)
			if err := tx.ReplaceRows("a", rows); err != nil {
				t.Fatal(err)
			}
			rows[0][0] = int64(4)
			if err := tx.ReplaceRows("b", nil); err != nil {
				t.Fatal(err)
			}
			if err := tx.ReplaceRows("a", [][]any{next[0], next[0]}); !errors.Is(err, schema.ErrInvalid) {
				t.Fatalf("duplicate key accepted: %v", err)
			}
			v, err := tx.View()
			if err != nil {
				t.Fatal(err)
			}
			if _, row, ok, err := v.LookupPrimary("a", int64(2)); err != nil || !ok || row[0] != int64(2) {
				t.Fatalf("staged index: %v, %v, %v", row, ok, err)
			} else {
				row[0] = nil
			}
			if rows, err := v.Rows("b"); err != nil || len(rows) != 0 {
				t.Fatalf("staged deletion: %v, %v", rows, err)
			}
			for _, name := range []string{"a", "b"} {
				mustRows(t, db, name, original)
			}
			checkFile(t, path+rowsSuffix, beforeBytes)
			if rollback {
				if err := tx.Rollback(); err != nil {
					t.Fatal(err)
				}
				checkFile(t, path+rowsSuffix, beforeBytes)
				continue
			}
			replacements := 0
			err = tx.commit(func(tmp, dest string) error {
				replacements++
				return os.Rename(tmp, dest)
			})
			if err != nil || replacements != 1 {
				t.Fatalf("expected one replacement, got %d: %v", replacements, err)
			}
		}
		// A statement that started before the commit keeps its original
		// definitions, rows and primary index until it finishes.
		if _, _, ok, err := before.LookupPrimary("a", int64(1)); err != nil || !ok {
			t.Fatalf("old primary key disappeared: %v", err)
		}
		if rows, err := before.Rows("b"); err != nil || !reflect.DeepEqual(rows, original) {
			t.Fatalf("old view: %v, %v", rows, err)
		}
		mustRows(t, db, "a", next)
		mustRows(t, db, "b", nil)
	})
	checkFile(t, path, oldLog)
	withDB(t, path, func(db *DB) {
		mustRows(t, db, "a", next)
		mustRows(t, db, "b", nil)
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
	})
	withDB(t, path, func(db *DB) {
		mustRows(t, db, "a", next)
		mustRows(t, db, "b", nil)
	})
}

func TestCommitFailureBoundary(t *testing.T) {
	for _, installed := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "failure.db")
		putFile(t, path, goldenHeader)
		putFile(t, path+schemaSuffix, goldenSchema)
		putFile(t, path+rowsSuffix, goldenRows)
		after := [][]any{{int64(7)}, {int64(8)}}
		withDB(t, path, func(db *DB) {
			tx := beginTx(t, db)
			if err := tx.ReplaceRows("t", after); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("interrupted")
			err := tx.commit(func(tmp, dest string) error {
				if installed {
					if err := os.Rename(tmp, dest); err != nil {
						t.Fatal(err)
					}
				}
				return failure
			})
			if !errors.Is(err, failure) || errors.Is(err, ErrTransaction) || db.writer != nil || tx.writes != nil {
				t.Fatalf("commit failed without retiring writer: %v", err)
			}
			if !errors.Is(tx.Commit(), ErrTransaction) || !errors.Is(tx.Rollback(), ErrTransaction) {
				t.Fatal("retired transaction accepted another operation")
			}
			if _, err := db.Begin(); !errors.Is(err, failure) || !errors.Is(db.Set("k", "v"), failure) {
				t.Fatal("accepted a write after ambiguous commit")
			}
			if _, err := db.View(); !errors.Is(err, failure) {
				t.Fatal("published a view after ambiguous commit")
			}
			if got := db.rows["t"].values; !reflect.DeepEqual(got, [][]any{{int64(-2)}}) {
				t.Fatalf("memory switched on failed commit: %v", got)
			}
		})
		withDB(t, path, func(db *DB) {
			if installed {
				mustRows(t, db, "t", after)
			} else {
				mustRows(t, db, "t", [][]any{{int64(-2)}})
			}
		})
	}
}

func TestWriterOwnershipAndClose(t *testing.T) {
	var db DB
	previous := beginTx(t, &db)
	if err := previous.Commit(); err != nil {
		t.Fatal(err)
	}
	active := beginTx(t, &db)
	if _, err := previous.View(); !errors.Is(err, ErrTransaction) {
		t.Fatalf("old view: %v", err)
	}
	_, del := db.Delete("k")
	for _, err := range []error{
		previous.ReplaceRows("x", nil), previous.Rollback(), previous.Commit(),
		db.Set("k", "v"), del, db.Compact(), db.DefineTable(intTable("x")),
		db.DropTable("x"), db.ReplaceRows("x", nil),
	} {
		if !errors.Is(err, ErrTransaction) {
			t.Fatalf("writer bypass: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(active.Commit(), ErrTransaction) || active.writes != nil {
		t.Fatal("Close did not invalidate the writer")
	}
	if _, err := db.Begin(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("BEGIN after Close: %v", err)
	}
}

func TestEmptyWriteSetAndLastRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	withDB(t, path, func(db *DB) {
		if err := db.DefineTable(intTable("t")); err != nil {
			t.Fatal(err)
		}
		// No writes and no row file. A read-only COMMIT must skip I/O.
		tx := beginTx(t, db)
		if err := tx.commit(func(string, string) error {
			t.Fatal("unexpected replacement")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, seed := range []bool{false, true} {
			rows := [][]any{{int64(1)}}
			if seed {
				if err := db.ReplaceRows("t", rows); err != nil {
					t.Fatal(err)
				}
			}
			tx := beginTx(t, db)
			if !seed {
				if err := tx.ReplaceRows("t", rows); err != nil {
					t.Fatal(err)
				}
			}
			if err := tx.ReplaceRows("t", nil); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path + rowsSuffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected row file: %v", err)
			}
		}
	})
	withDB(t, path, func(db *DB) { mustRows(t, db, "t", nil) })
}

// The callback can read the DB even if a competing writer arrives. The KV
// index and file are pinned until the visitor returns, including on error.
func TestRangeDuringTransaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scan.db")
	withDB(t, path, func(db *DB) {
		if err := db.Set("k", "v"); err != nil {
			t.Fatal(err)
		}
		tx := beginTx(t, db)
		stop := errors.New("stop")
		err := db.Range("k", "k", func(k, v string) error {
			if got, ok, err := db.Get(k); !ok || err != nil || got != v {
				t.Fatalf("nested read: %v, %v, %v", got, ok, err)
			}
			done := make(chan error, 1)
			go func() { done <- tx.Commit() }()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if !errors.Is(db.Compact(), errScanning) || !errors.Is(db.Set("k", "new"), errScanning) || !errors.Is(db.Close(), errScanning) {
				t.Fatal("range was not protected")
			}
			return stop
		})
		if !errors.Is(err, stop) {
			t.Fatal(err)
		}
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
	})
}
