package storage

import (
	"os"
	"syscall"
)

var lockFileProc = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFile")

// Lock the first byte, even on a new file. The OS releases the lock on Close.
func lockFile(f *os.File) error {
	ok, _, err := lockFileProc.Call(f.Fd(), 0, 0, 1, 0)
	if ok == 0 {
		return err
	}
	return nil
}

// Windows has no portable equivalent of fsync on a parent directory.
// File contents are synced before os.Rename uses MoveFileEx with replacement.
func syncParent(string) error { return nil }
