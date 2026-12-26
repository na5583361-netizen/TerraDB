package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const oldLog = goldenHeader + goldenSet + goldenDelete + goldenSet

func putFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedReplacement(t *testing.T) {
	for _, stage := range []string{"before rename", "after rename", "missing primary"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "interrupted.db")
			putFile(t, path, oldLog)
			failure := errors.New("injected interruption")
			withDB(t, path, func(db *DB) {
				err := db.compact(func(tmp, target string) error {
					// The file is closed here, but the path lock must still be held.
					if other, err := Open(target); err == nil {
						other.Close()
						t.Fatal("second writer allowed during replacement")
					}
					checkFile(t, tmp, goldenHeader+goldenSet)
					switch stage {
					case "after rename":
						if err := os.Rename(tmp, target); err != nil {
							return err
						}
					case "missing primary":
						if err := os.Remove(target); err != nil {
							return err
						}
					}
					return failure
				})
				if !errors.Is(err, failure) {
					t.Fatalf("expected interruption, got %v", err)
				}
				if err := db.Set("later", "unsafe"); err == nil {
					t.Fatal("write accepted after interruption")
				}
			})
			checkFile(t, path+backupSuffix, oldLog)
			if stage == "before rename" {
				checkFile(t, path, oldLog)
			}

			withDB(t, path, func(db *DB) {
				checkContents(t, db, map[string]string{"k": "v"})
				if err := db.Set("next", "ok"); err != nil {
					t.Fatal(err)
				}
			})
			if _, err := os.Stat(path + backupSuffix); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected backup after recovery: %v", err)
			}
			withDB(t, path, func(db *DB) {
				checkContents(t, db, map[string]string{"k": "v", "next": "ok"})
			})
		})
	}
}

func TestRejectIncompleteReplacementEvenWithValidCRC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "changed.db")
	putFile(t, path, oldLog)
	withDB(t, path, func(db *DB) {
		// Simulate loss of a complete record after the temp file was verified.
		err := db.compact(func(tmp, target string) error {
			putFile(t, tmp, goldenHeader)
			return os.Rename(tmp, target)
		})
		if err == nil {
			t.Fatal("accepted an incomplete replacement")
		}
	})
	if db, err := Open(path); err == nil {
		db.Close()
		t.Fatal("recovery guessed between inconsistent files")
	}
	checkFile(t, path, goldenHeader)
	checkFile(t, path+backupSuffix, oldLog)
}

func TestRecoveryNeverPromotesTempOrDamagedBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	tmp := path + "-compact-123.tmp"
	putFile(t, path, oldLog)
	putFile(t, tmp, goldenHeader)
	withDB(t, path, func(db *DB) {
		checkContents(t, db, map[string]string{"k": "v"})
	})
	checkFile(t, path, oldLog)
	if err := os.Rename(path, path+backupSuffix); err != nil {
		t.Fatal(err)
	}
	putFile(t, path+backupSuffix, "broken")
	if db, err := Open(path); err == nil {
		db.Close()
		t.Fatal("opened a new file instead of reporting a damaged backup")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected primary file: %v", err)
	}
	checkFile(t, path+backupSuffix, "broken")
}

func TestVerifyCompactRejectsInvalidOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "original.db")
	putFile(t, path, oldLog)
	wrongValue, err := encodeRecord(record{opSet, "k", "other"})
	if err != nil {
		t.Fatal(err)
	}
	withDB(t, path, func(db *DB) {
		for _, raw := range []string{
			goldenHeader, goldenHeader + string(wrongValue), oldLog,
			goldenHeader + goldenSet[:len(goldenSet)-1],
		} {
			tmp := filepath.Join(dir, "candidate")
			putFile(t, tmp, raw)
			f, err := os.Open(tmp)
			if err != nil {
				t.Fatal(err)
			}
			err = db.verifyCompact(f)
			if closeErr := f.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err == nil {
				t.Fatalf("accepted candidate %x", raw)
			}
		}
	})
	checkFile(t, path, oldLog)
}

type failingReaderAt struct {
	logFile
}

func (failingReaderAt) ReadAt([]byte, int64) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestDiskReadsAndCompactionPropagateReadFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reads.db")
	putFile(t, path, oldLog)
	withDB(t, path, func(db *DB) {
		db.file = failingReaderAt{db.file}
		if !db.Exists("k") || db.Count() != 1 {
			t.Fatal("metadata must remain available from the index")
		}
		if _, ok, err := db.Get("missing"); ok || err != nil {
			t.Fatal("an absent key should not read the file")
		}
		if _, ok, err := db.Get("k"); ok || !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("Get returned found=%t, error=%v", ok, err)
		}
		if err := db.Compact(); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("expected read error from Compact, got %v", err)
		}
	})
	checkFile(t, path, oldLog)
	if temps, err := filepath.Glob(path + "-compact-*"); err != nil || len(temps) != 0 {
		t.Fatalf("unexpected temporary files %v: %v", temps, err)
	}
	withDB(t, path, func(db *DB) {
		checkContents(t, db, map[string]string{"k": "v"})
	})
}
