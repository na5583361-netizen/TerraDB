package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Run the real CLI entry point in a child without requiring a prebuilt binary.
func TestTCPProcesses(t *testing.T) {
	if os.Getenv("TERRADB_TEST_CLI") == "1" {
		os.Args = append([]string{os.Args[0]}, flag.Args()...)
		flag.CommandLine = flag.NewFlagSet("terradb", flag.ExitOnError)
		main()
		os.Exit(0)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "server.db")
	preparePendingWAL(t, path)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	child := func(args ...string) *exec.Cmd { return cliChild(ctx, dir, args...) }
	for _, args := range [][]string{
		{"-server", "-addr", "0.0.0.0:0"}, {"-client", "-db", path}, {"-client", "-server"}, {"-client", "-timeout", "0"},
	} {
		err := child(args...).Run()
		if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 2 {
			t.Fatalf("expected usage error for %q, got %v", args, err)
		}
	}

	srv := child("-server", "-db", path, "-addr", "127.0.0.1:0")
	stdout, stderr := startChild(t, srv)
	line, err := stdout.ReadString('\n')
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), version+" listening on ")
	if err != nil || !ok {
		srv.Process.Kill()
		srv.Wait()
		t.Fatalf("startup: %q %v %s", line, err, stderr.String())
	}
	if _, err := os.Stat(path + "-terradb.wal"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending WAL not retired before startup: %v", err)
	}

	client := child("-client", "-addr", addr, "-exec", "SELECT n\nFROM t;")
	if out, err := client.CombinedOutput(); err != nil || string(out) != "n\n-\n7\n(1 row)\n" {
		t.Fatalf("recovered query: %q %v", out, err)
	}
	script := child("-client", "-addr", addr)
	script.Stdin = strings.NewReader("SET a saved\nBEGIN\nINSERT INTO t VALUES(8)\nBEGIN\nCOMMIT\n")
	out, err := script.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "ERR transaction: transaction already active") {
		t.Fatalf("script should stop before COMMIT: %q %v", out, err)
	}
	stopChild(t, ctx, srv, stderr)
	if got := sessionAt(t, path, "GET a\nSELECT n FROM t"); got != "saved\nn\n-\n7\n(1 row)\n" {
		t.Fatalf("reopen: %q", got)
	}
}

func cliChild(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestTCPProcesses$", "--"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERRADB_TEST_CLI=1")
	return cmd
}

func startChild(t *testing.T, srv *exec.Cmd) (*bufio.Reader, *bytes.Buffer) {
	t.Helper()
	stdout, err := srv.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	srv.Stderr = &stderr
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if srv.ProcessState == nil {
			srv.Process.Kill()
			srv.Wait()
		}
	})
	return bufio.NewReader(stdout), &stderr
}

func stopChild(t *testing.T, ctx context.Context, srv *exec.Cmd, stderr *bytes.Buffer) {
	t.Helper()
	// Windows cannot send Interrupt to another process via os.Process.
	if runtime.GOOS == "windows" {
		if err := srv.Process.Kill(); err != nil {
			t.Fatal(err)
		}
	} else if err := srv.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := srv.Wait(); (err != nil && runtime.GOOS != "windows") || stderr.Len() != 0 || ctx.Err() != nil {
		t.Fatalf("shutdown: %v %s", err, stderr.String())
	}
}

// Recreate the v1 state after WAL publication but before installing rows.
// DEFINE carries no constraints so its initial row snapshot is absent.
func preparePendingWAL(t *testing.T, path string) {
	t.Helper()
	if out := sessionAt(t, path, "DEFINE t n:INT\nINSERT INTO t VALUES(7)"); out != "OK\nOK 1\n" {
		t.Fatal(out)
	}
	schema, err := os.ReadFile(path + "-schema")
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path + "-rows")
	if err != nil {
		t.Fatal(err)
	}
	id := []byte("process-test-id1")
	wal := append([]byte("TDBW\x01"), id...)
	wal = binary.LittleEndian.AppendUint32(append(wal, 1, 1), uint32(len(after)))
	for _, data := range [][]byte{schema, nil} {
		sum := sha256.Sum256(data)
		wal = append(wal, sum[:]...)
	}
	wal = append(wal, after...)
	wal = append(append(wal, 2, 2), id...)
	sum := sha256.Sum256(wal)
	if err := os.WriteFile(path+"-terradb.wal", append(wal, sum[:]...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + "-rows"); err != nil {
		t.Fatal(err)
	}
}
