package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func requireWALStep(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestWALValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	putFile(t, path, goldenHeader)
	putFile(t, path+schemaSuffix, goldenSchema)
	putFile(t, path+rowsSuffix, goldenRows)
	wal := makeWAL([]byte(goldenSchema), []byte(goldenRows), nil)
	for n := range len(wal) {
		if _, err := parseWAL(wal[:n], []byte(goldenSchema), []byte(goldenRows)); err == nil {
			t.Fatalf("accepted prefix %d", n)
		}
	}
	for i := range wal {
		broken := bytes.Clone(wal)
		broken[i] ^= 0xff
		if _, err := parseWAL(broken, []byte(goldenSchema), []byte(goldenRows)); err == nil {
			t.Fatalf("accepted corruption at %d", i)
		}
	}
	for _, bad := range [][]byte{wal, wal[:len(wal)-1], append(bytes.Clone(wal), 0), makeWAL(nil, nil, nil), makeWAL([]byte(goldenSchema), nil, []byte("wrong base")), makeWAL([]byte(goldenSchema), []byte(goldenRows), []byte("invalid rows"))} {
		putFile(t, path+walSuffix, string(bad))
		if db, err := Open(path); err == nil {
			db.Close()
			t.Fatal("accepted invalid WAL")
		}
		checkFile(t, path+walSuffix, string(bad))
		checkFile(t, path+rowsSuffix, goldenRows)
	}
	path = filepath.Join(t.TempDir(), "delete.db")
	withDB(t, path, func(db *DB) {
		requireWALStep(t, db.DefineTable(intTable("t")))
		requireWALStep(t, db.ReplaceRows("t", [][]any{{int64(1)}}))
		wal = makeWAL(encodeCatalog(db.catalog), db.rowBytes, nil)
	})
	// A deletion has an empty after-image. Replaying it twice must not
	// require a row file on the second open.
	for range 2 {
		putFile(t, path+walSuffix, string(wal))
		withDB(t, path, func(db *DB) { mustRows(t, db, "t", nil) })
	}
}

func TestWALIO(t *testing.T) {
	failure := errors.New("device error")
	for _, f := range []*faultFile{{writeErr: failure}, {syncErr: failure}} {
		if err := writeSnapshot(f, makeWAL(nil, nil, nil)); !errors.Is(err, failure) {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "io.db")
	withDB(t, path, func(db *DB) {
		requireWALStep(t, db.DefineTable(keyTable("a")))
		tx := beginTx(t, db)
		requireWALStep(t, tx.ReplaceRows("a", [][]any{{int64(5)}}))
		after := encodeRows(tx.merged(), "")
		wal := makeWAL(encodeCatalog(db.catalog), db.rowBytes, after)
		putFile(t, path+walSuffix, string(wal))
		err := db.checkpoint(wal, db.rowBytes, after, func(string, string) error { return failure })
		if !errors.Is(err, failure) {
			t.Fatal(err)
		}
		checkFile(t, path+walSuffix, string(wal))
	})
	withDB(t, path, func(db *DB) { mustRows(t, db, "a", [][]any{{int64(5)}}) })
}

func TestWALCrash(t *testing.T) {
	rows := [][]any{{int64(7)}, {int64(8)}}
	if stage := os.Getenv("TERRADB_TEST_KILL_STAGE"); stage != "" {
		path := os.Getenv("TERRADB_TEST_KILL_PATH")
		db, err := Open(path)
		requireWALStep(t, err)
		tx := beginTx(t, db)
		for _, name := range []string{"a", "b"} {
			requireWALStep(t, tx.ReplaceRows(name, rows))
		}
		stop := func() {
			requireWALStep(t, os.WriteFile(path+".reached", []byte(stage), 0600))
			self, err := os.FindProcess(os.Getpid())
			requireWALStep(t, err)
			requireWALStep(t, self.Kill())
		}
		if stage == "partial" || stage == "unsynced" {
			buf := makeWAL(encodeCatalog(db.catalog), db.rowBytes, encodeRows(tx.merged(), ""))
			if stage == "partial" {
				buf = buf[:len(buf)/2]
			}
			f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+walSuffix+"-*.tmp")
			requireWALStep(t, err)
			requireWALStep(t, writeAll(f, buf))
			stop()
		}
		if stage == "ack" {
			requireWALStep(t, tx.Commit())
			stop()
		}
		err = tx.commit(func(tmp, dest string) error {
			if stage == "synced" {
				stop()
			}
			requireWALStep(t, os.Rename(tmp, dest))
			requireWALStep(t, syncParent(dest))
			if stage == "published" {
				stop()
			}
			wal, err := os.ReadFile(dest)
			requireWALStep(t, err)
			return db.replayWAL(wal, func(src, dst string) error {
				if stage == "applying" {
					stop()
				}
				requireWALStep(t, os.Rename(src, dst))
				stop()
				return nil
			})
		})
		t.Fatal("child survived", err)
	}
	for _, stage := range []string{"partial", "unsynced", "synced", "published", "applying", "installed", "ack"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "kill.db")
			withDB(t, path, func(db *DB) {
				for _, name := range []string{"a", "b"} {
					requireWALStep(t, db.DefineTable(keyTable(name)))
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWALCrash$")
			cmd.Env = append(os.Environ(), "TERRADB_TEST_KILL_STAGE="+stage, "TERRADB_TEST_KILL_PATH="+path)
			if out, err := cmd.CombinedOutput(); err == nil || ctx.Err() != nil || len(out) != 0 {
				t.Fatalf("child: %v %s", err, out)
			}
			checkFile(t, path+".reached", stage)
			wal, err := os.ReadFile(path + walSuffix)
			committed := stage != "synced" && stage != "partial" && stage != "unsynced"
			if stage == "ack" || !committed {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected WAL: %v", err)
				}
			} else {
				requireWALStep(t, err)
			}
			for i := range 2 {
				if i == 1 && wal != nil {
					putFile(t, path+walSuffix, string(wal))
				}
				withDB(t, path, func(db *DB) {
					for _, name := range []string{"a", "b"} {
						if committed {
							mustRows(t, db, name, rows)
						} else if got, err := db.Rows(name); err != nil || len(got) != 0 {
							t.Fatal(got, err)
						}
						if _, _, ok, err := db.LookupPrimary(name, int64(8)); err != nil || ok != committed {
							t.Fatal(ok, err)
						}
					}
				})
				if _, err := os.Stat(path + walSuffix); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("WAL not retired", err)
				}
			}
		})
	}
}
