package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
	"github.com/na5583361-netizen/TerraDB/internal/web"
)

const loopback = "127.0.0.1:0"

func TestWebName(t *testing.T) {
	for path, want := range map[string]string{
		":memory:":                             ":memory:",
		filepath.Join("private", "example.db"): "example.db",
		filepath.Join("private", ":memory:"):   "./:memory:",
	} {
		if got := webName(path); got != want {
			t.Fatalf("webName(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestWebArguments(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"-web", "-client"}, {"-web", "-exec", "COUNT"},
		{"-web", "-addr", loopback}, {"-server", "-web-addr", loopback},
		{"-web-ttl", "1m"}, {"-web", "-timeout", "0"}, {"-web", "-web-ttl", "-1s"},
		{"-web", "-web-addr", "localhost:0"}, {"-web", "-web-addr", "[::1%zone]:0"},
		{"-server", "-web", "-addr", loopback, "-web-addr", "0.0.0.0:0"},
	} {
		err := cliChild(ctx, dir, args...).Run()
		if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 2 {
			t.Fatalf("expected usage error for %q, got %v", args, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "terradb.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid arguments touched DB: %v", err)
	}
}

func TestWebPartialStartup(t *testing.T) {
	occupied, err := net.Listen("tcp", loopback)
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	db := new(storage.DB)
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), tcpWait)
	defer cancel()
	cfg := web.Config{Version: version, Name: ":memory:", Timeout: tcpWait, TTL: tcpWait}
	var out strings.Builder
	for _, addr := range [][2]string{{occupied.Addr().String(), loopback}, {loopback, occupied.Addr().String()}} {
		if err := listen(ctx, db, addr[0], addr[1], cfg, &out); err == nil || out.Len() != 0 {
			t.Fatalf("bind failure advertised a service: %q %v", out.String(), err)
		}
	}
	for i := range 2 {
		err := listen(ctx, db, loopback, loopback, cfg, &failingWriter{writesLeft: i})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("banner %d: %v", i, err)
		}
	}
}

func bannerAddr(t *testing.T, stdout *bufio.Reader, prefix string) string {
	t.Helper()
	line, err := stdout.ReadString('\n')
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), version+prefix)
	if err != nil || !ok {
		t.Fatalf("startup: %q %v", line, err)
	}
	return addr
}

func TestWebProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	srv := cliChild(ctx, t.TempDir(), "-web", "-db", ":memory:", "-web-addr", loopback, "-web-ttl", "30s", "-timeout", "15s")
	stdout, stderr := startChild(t, srv)
	origin := bannerAddr(t, stdout, " web listening on ")
	client := http.Client{Timeout: tcpWait}
	defer client.CloseIdleConnections()
	res, err := client.Get(origin + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != http.StatusOK || !strings.Contains(string(body), "TerraDB") {
		t.Fatalf("index: HTTP %d %v", res.StatusCode, err)
	}
	stopChild(t, ctx, srv, stderr)
}

func TestWebAndTCPStorageFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "failure.db")
	sessionAt(t, path, "DEFINE t n:INT")
	srv := cliChild(ctx, dir, "-db", path, "-server", "-addr", loopback, "-web", "-web-addr", loopback)
	stdout, stderr := startChild(t, srv)
	tcp := tcpClient(t, bannerAddr(t, stdout, " listening on "))
	origin := bannerAddr(t, stdout, " web listening on http://")
	// An unfinished HTTP request must not prevent a fatal TCP-side
	// storage error from shutting down the entire server.
	conn := rawTCP(t, origin)
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+"-rows", 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tcp.Do("INSERT INTO t VALUES(1)"); err == nil {
		t.Fatal("expected failed commit")
	}
	if err := srv.Wait(); err == nil || ctx.Err() != nil || !strings.Contains(stderr.String(), "commit outcome uncertain") {
		t.Fatalf("shutdown: %v %v %s", err, ctx.Err(), stderr.String())
	}
	expectDisconnect(t, conn)
}

// Exercise both protocols against the same process. The server must finish
// recovery before either listener accepts work.
func TestWebAndTCPProcesses(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "web.db")
	preparePendingWAL(t, path)
	srv := cliChild(ctx, dir, "-db", path, "-server", "-addr", loopback, "-web", "-web-addr", loopback)
	stdout, stderr := startChild(t, srv)
	tcp := tcpClient(t, bannerAddr(t, stdout, " listening on "))
	origin := bannerAddr(t, stdout, " web listening on ")
	if _, err := os.Stat(path + "-terradb.wal"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published WAL still present: %v", err)
	}

	client := http.Client{Timeout: tcpWait}
	defer client.CloseIdleConnections()
	var token string
	call := func(sql string, status int) string {
		t.Helper()
		op, body := "session", "{}"
		if sql != "" {
			op, body = "sql", fmt.Sprintf(`{"sql":%q,"confirm":true}`, sql)
		}
		req, err := http.NewRequestWithContext(ctx, "POST", origin+"/api/"+op, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("X-Terra-Session", token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var reply struct {
			Data struct {
				Token string
				Rows  json.RawMessage
			}
		}
		if err := json.NewDecoder(res.Body).Decode(&reply); err != nil || res.StatusCode != status {
			t.Fatalf("%q: HTTP %d, %v", sql, res.StatusCode, err)
		}
		if sql == "" {
			token = reply.Data.Token
			if token == "" {
				t.Fatal("missing session token")
			}
		}
		return string(reply.Data.Rows)
	}
	const query = "SELECT n FROM t"
	call("", 200)
	if rows := call(query, 200); rows != `[[{"int":"7"}]]` {
		t.Fatalf("recovery: %s", rows)
	}
	call("BEGIN", 200)
	call("UPDATE t SET n=8 WHERE n=7", 200)
	tcpWant(t, tcp, query, "n\n-\n7\n(1 row)\n")
	tcpReject(t, tcp, "COMMIT")
	tcpReject(t, tcp, "SET a conflict")
	call("COMMIT", 200)
	tcpWant(t, tcp, query, "n\n-\n8\n(1 row)\n")
	tcpWant(t, tcp, "BEGIN", "OK\n")
	tcpWant(t, tcp, "UPDATE t SET n=9 WHERE n=8", "OK 1\n")
	if rows := call(query, 200); rows != `[[{"int":"8"}]]` {
		t.Fatalf("TCP staged changes visible in Web: %s", rows)
	}
	call("ROLLBACK", 409)
	call("BEGIN", 409)
	tcpWant(t, tcp, "ROLLBACK", "OK\n")
	call("BEGIN", 200)
	call("UPDATE t SET n=10 WHERE n=8", 200)
	stopChild(t, ctx, srv, stderr)
	if got := sessionAt(t, path, query); got != "n\n-\n8\n(1 row)\n" {
		t.Fatalf("reopen: %q", got)
	}
}
