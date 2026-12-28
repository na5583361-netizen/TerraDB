package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the distributable binary from a directory without the source tree.
// Restore twice from the same closed fixture. The second restore must still
// see the original committed row, not the update made to the first copy.
func TestStandaloneRestore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	bin := filepath.Join(t.TempDir(), "terradb.exe")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	const name = "trial.db"
	backup := t.TempDir()
	preparePendingWAL(t, filepath.Join(backup, name))
	restore := func() string {
		t.Helper()
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(backup)); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	dir := restore()
	srv := exec.CommandContext(ctx, bin, "-db", name, "-web", "-web-addr", loopback)
	srv.Dir = dir
	stdout, stderr := startChild(t, srv)
	origin := bannerAddr(t, stdout, " web listening on ")
	client := http.Client{Timeout: tcpWait}
	defer client.CloseIdleConnections()
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		res, err := client.Get(origin + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || len(body) == 0 || (path == "/" && !strings.Contains(string(body), version)) {
			t.Fatalf("%s: HTTP %d, %d bytes, %v", path, res.StatusCode, len(body), err)
		}
	}
	stopChild(t, ctx, srv, stderr)

	check := func(work, input, want string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, bin, "-db", name)
		cmd.Dir = work
		cmd.Stdin = strings.NewReader(input + "\nEXIT\n")
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != banner+want {
			t.Fatalf("standalone CLI: %q, %v, want %q", out, err, banner+want)
		}
	}
	const query = "SELECT n FROM t"
	const original = "n\n-\n7\n(1 row)\n"
	check(dir, query+"\nUPDATE t SET n=8 WHERE n=7", original+"OK 1\n")
	check(dir, query, "n\n-\n8\n(1 row)\n")
	check(restore(), query, original)
}
