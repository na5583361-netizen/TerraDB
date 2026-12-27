package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

func TestSchemasAreSeparateFromV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "旧版.db")
	putFile(t, path, oldLog)
	sidecar := path + schemaSuffix
	want := map[string]string{"k": "v", "t": "user", "_schema": "user", "\x00schema\xff": "user"}
	withDB(t, path, func(db *DB) {
		if err := db.DefineTable(schema.Table{Name: "t"}); !errors.Is(err, schema.ErrInvalid) {
			t.Fatalf("invalid definition: %v", err)
		}
		if _, err := os.Stat(sidecar); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected sidecar: %v", err)
		}
		if err := db.DefineTable(intTable("t")); err != nil {
			t.Fatal(err)
		}
		if err := db.DefineTable(intTable("t")); !errors.Is(err, schema.ErrInvalid) {
			t.Fatalf("duplicate definition: %v", err)
		}
		if err := db.ValidateRow("t", []any{"1"}); !errors.Is(err, schema.ErrInvalid) {
			t.Fatalf("wrong type: %v", err)
		}
		checkFile(t, sidecar, goldenSchema)
		checkCompactStats(t, db, path, 1, 3, 0, 0)
	})
	checkFile(t, path, oldLog)
	withDB(t, path, func(db *DB) {
		for key, value := range want {
			if key != "k" {
				if err := db.Set(key, value); err != nil {
					t.Fatal(err)
				}
			}
		}
		checkRange(t, db, want, "", "\xff")
		if err := db.Compact(); err != nil {
			t.Fatal(err)
		}
		checkFile(t, sidecar, goldenSchema)
		if err := db.ValidateRow("t", []any{int64(0)}); err != nil {
			t.Fatal(err)
		}
		if err := db.DefineTable(intTable("別表")); err != nil {
			t.Fatal(err)
		}
	})
	withDB(t, path, func(db *DB) {
		checkContents(t, db, want)
		checkRange(t, db, want, "", "\xff")
		checkCompactStats(t, db, path, len(want), int64(len(want)), 0, 0)
		if !slices.Equal(db.Tables(), []string{"t", "別表"}) {
			t.Fatalf("restored tables = %q", db.Tables())
		}
	})
}

func TestOpenChecksSchemaBeforeCreatingOrRecoveringLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restore.db")
	sidecar := path + schemaSuffix
	reject := func() {
		t.Helper()
		if db, err := Open(path); err == nil {
			db.Close()
			t.Fatal("unexpected open")
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected primary: %v", err)
		}
	}
	// Never attach an orphaned snapshot to a new log.
	putFile(t, sidecar, goldenSchema)
	reject()
	checkFile(t, sidecar, goldenSchema)
	putFile(t, path+backupSuffix, oldLog)
	for _, raw := range []string{"", goldenSchema[:10], goldenSchema + "!", oldLog} {
		putFile(t, sidecar, raw)
		reject()
		checkFile(t, path+backupSuffix, oldLog)
		checkFile(t, sidecar, raw)
	}
	putFile(t, sidecar, goldenSchema)
	withDB(t, path, func(db *DB) {
		checkContents(t, db, map[string]string{"k": "v"})
		if err := db.ValidateRow("t", []any{int64(1)}); err != nil {
			t.Fatal(err)
		}
	})
	checkFile(t, path, oldLog)
}

func TestSchemaTempIsNeverPromoted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stale.db")
	tmp := path + schemaSuffix + "-123.tmp"
	putFile(t, tmp, goldenSchema)
	putFile(t, path, oldLog)
	withDB(t, path, func(db *DB) {
		if len(db.Tables()) != 0 {
			t.Fatal("adopted an uncommitted snapshot")
		}
		if err := db.DefineTable(intTable("other")); err != nil {
			t.Fatal(err)
		}
	})
	withDB(t, path, func(db *DB) {
		if !slices.Equal(db.Tables(), []string{"other"}) {
			t.Fatalf("unexpected tables: %q", db.Tables())
		}
	})
	checkFile(t, tmp, goldenSchema)
}

func TestSchemaSurvivesInterruptedCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compact.db")
	putFile(t, path, oldLog)
	putFile(t, path+schemaSuffix, goldenSchema)
	stop := errors.New("interrupted")
	withDB(t, path, func(db *DB) {
		err := db.compact(func(tmp, target string) error {
			if err := os.Rename(tmp, target); err != nil {
				return err
			}
			return stop
		})
		if !errors.Is(err, stop) || db.DefineTable(intTable("new")) == nil {
			t.Fatalf("unsafe state after compaction: %v", err)
		}
	})
	withDB(t, path, func(db *DB) {
		checkFile(t, path+schemaSuffix, goldenSchema)
		if !slices.Equal(db.Tables(), []string{"t"}) {
			t.Fatalf("unexpected tables: %q", db.Tables())
		}
	})
	checkFile(t, path, goldenHeader+goldenSet)
}

func TestSchemaReplacementFailure(t *testing.T) {
	for _, installed := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "replace.db")
		putFile(t, path, oldLog)
		putFile(t, path+schemaSuffix, goldenSchema)
		stop := errors.New("interrupted")
		withDB(t, path, func(db *DB) {
			err := db.defineTable(intTable("u"), func(tmp, target string) error {
				if other, err := Open(path); err == nil {
					other.Close()
					t.Fatal("lost path lock during schema update")
				}
				if installed {
					if err := os.Rename(tmp, target); err != nil {
						return err
					}
				}
				return stop
			})
			if !errors.Is(err, stop) || !slices.Equal(db.Tables(), []string{"t"}) {
				t.Fatalf("published failed registration: %q, %v", db.Tables(), err)
			}
			if db.DefineTable(intTable("v")) == nil || db.Set("later", "x") == nil {
				t.Fatal("writes accepted after schema failure")
			}
		})
		want := []string{"t"}
		if installed {
			want = append(want, "u")
		} else {
			checkFile(t, path+schemaSuffix, goldenSchema)
		}
		withDB(t, path, func(db *DB) {
			if !slices.Equal(db.Tables(), want) {
				t.Fatalf("restored %q, want %q", db.Tables(), want)
			}
		})
		checkFile(t, path, oldLog)
		if temps, err := filepath.Glob(path + schemaSuffix + "-*.tmp"); err != nil || len(temps) != 0 {
			t.Fatalf("unexpected temporary files %v: %v", temps, err)
		}
	}
}

func TestSchemaDoesNotOverwriteUnexpectedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clash.db")
	withDB(t, path, func(db *DB) {
		putFile(t, path+schemaSuffix, oldLog)
		if err := db.DefineTable(intTable("t")); err == nil || len(db.Tables()) != 0 {
			t.Fatal("replaced unexpected file")
		}
		checkFile(t, path+schemaSuffix, oldLog)
	})
	checkFile(t, path, goldenHeader)
}

func TestSchemaWriteFailures(t *testing.T) {
	fail := errors.New("device failure")
	for _, tc := range []struct {
		file faultFile
		want error
	}{
		{faultFile{short: true}, io.ErrShortWrite},
		{faultFile{writeErr: fail}, fail},
		{faultFile{syncErr: fail}, fail},
	} {
		if err := writeSnapshot(&tc.file, []byte(goldenSchema)); !errors.Is(err, tc.want) {
			t.Fatalf("writeSnapshot = %v, want %v", err, tc.want)
		}
	}
}

func TestSchemaVerifiesWholeTemporaryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot")
	for _, data := range []string{goldenSchema + "extra", goldenSchema[:len(goldenSchema)-1], "!" + goldenSchema[1:]} {
		putFile(t, path, data)
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		// The fake writer reports success but leaves the bad bytes in place.
		err = writeSnapshot(&faultFile{File: f}, []byte(goldenSchema))
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err == nil {
			t.Fatalf("accepted changed snapshot %x", data)
		}
	}
}
