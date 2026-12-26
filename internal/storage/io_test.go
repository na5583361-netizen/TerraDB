package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Simulate failures that are hard to trigger reliably on every OS.
type faultFile struct {
	*os.File
	writeErr, syncErr, closeErr error
	short                       bool
	writes, syncs, closes       int
}

func (f *faultFile) Write(p []byte) (int, error) {
	f.writes++
	if f.short || f.writeErr != nil {
		return len(p) - 1, f.writeErr
	}
	return len(p), nil
}

func (f *faultFile) Sync() error {
	f.syncs++
	return f.syncErr
}

func (f *faultFile) Close() error {
	f.closes++
	return f.closeErr
}

func TestFailedWriteStopsFurtherAppends(t *testing.T) {
	failure := errors.New("device failure")
	for _, tc := range []struct {
		name  string
		file  faultFile
		want  error
		syncs int
	}{
		{"write", faultFile{writeErr: failure}, failure, 0},
		{"short", faultFile{short: true}, io.ErrShortWrite, 0},
		{"sync", faultFile{syncErr: failure}, failure, 1},
	} {
		for _, op := range []string{"SET", "DELETE"} {
			t.Run(tc.name+"/"+op, func(t *testing.T) {
				file := tc.file
				db, err := Open(filepath.Join(t.TempDir(), "io.db"))
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Set("k", "old"); err != nil {
					t.Fatal(err)
				}
				file.File = db.file.(*os.File)
				defer file.File.Close()
				db.file = &file
				if op == "SET" {
					err = db.Set("k", "new")
				} else {
					var deleted bool
					deleted, err = db.Delete("k")
					if deleted {
						t.Fatal("reported a failed deletion as successful")
					}
				}
				if !errors.Is(err, tc.want) {
					t.Fatalf("got %v, want %v", err, tc.want)
				}
				if err := db.Set("k", "again"); !errors.Is(err, tc.want) {
					t.Fatalf("second Set returned %v", err)
				}
				if deleted, err := db.Delete("k"); deleted || !errors.Is(err, tc.want) {
					t.Fatalf("second Delete returned %t, %v", deleted, err)
				}
				if v, ok, err := db.Get("k"); err != nil || !ok || v != "old" {
					t.Fatal("index changed despite failed operation")
				}
				if file.writes != 1 || file.syncs != tc.syncs {
					t.Fatalf("unexpected writes/syncs: %d/%d", file.writes, file.syncs)
				}
				if err := db.Close(); err != nil || file.closes != 1 {
					t.Fatalf("close after error: %v, calls: %d", err, file.closes)
				}
			})
		}
	}
}

func TestSyncPerChangeAndCloseError(t *testing.T) {
	want := errors.New("close failed")
	file := &faultFile{closeErr: want}
	db := &DB{file: file, offsets: make(map[string]int64)}
	if err := db.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if file.writes != 1 || file.syncs != 1 {
		t.Fatal("Set returned before write and sync")
	}
	if deleted, err := db.Delete("k"); !deleted || err != nil {
		t.Fatalf("Delete got %t, %v", deleted, err)
	}
	if file.writes != 2 || file.syncs != 2 {
		t.Fatal("Delete returned before write and sync")
	}
	if err := db.Close(); !errors.Is(err, want) {
		t.Fatalf("Close got %v, want %v", err, want)
	}
	if err := db.Set("k", "again"); err == nil {
		t.Fatal("write accepted after Close")
	}
}
