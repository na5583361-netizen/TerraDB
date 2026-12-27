package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
	"github.com/na5583361-netizen/TerraDB/internal/wire"
)

const tcpWait = 10 * time.Second

func startTCP(t *testing.T, path string, timeout time.Duration) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	db := new(storage.DB)
	if path != "" {
		db, err = storage.Open(path)
		if err != nil {
			ln.Close()
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, ln, db, timeout) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(tcpWait):
			t.Error("server did not join its sessions")
			return
		}
		// DB.Close would also release a leaked writer. Check before closing.
		if tx, err := db.Begin(); err != nil {
			t.Error(err)
		} else {
			tx.Rollback()
		}
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return ln.Addr().String(), stop
}

func tcpClient(t *testing.T, addr string) *wire.Client {
	t.Helper()
	c, err := wire.Dial(addr, tcpWait)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func tcpWant(t *testing.T, c *wire.Client, command, want string) {
	t.Helper()
	kind, body, err := c.Do(command)
	if err != nil || kind != wire.Result || string(body) != want {
		t.Fatalf("%.80q: kind %d, %.200q, %v; want result %q", command, kind, body, err, want)
	}
}

func tcpReject(t *testing.T, c *wire.Client, command string) {
	t.Helper()
	kind, body, err := c.Do(command)
	if err != nil || kind != wire.Rejected || !bytes.HasPrefix(body, []byte("ERR ")) {
		t.Fatalf("%q: expected rejection, got %d, %.200q, %v", command, kind, body, err)
	}
}

func TestTCPSessionsAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.db")
	addr, stop := startTCP(t, path, time.Minute)
	a, b := tcpClient(t, addr), tcpClient(t, addr)
	// An ERR prefix in user data must not turn a result into a rejection.
	tcpWant(t, a, "SET a ERR 値  ", "OK\n")
	tcpWant(t, b, "GET a", "ERR 値  \n")
	tcpWant(t, b, "SET b two", "OK\n")
	tcpWant(t, a, "RANGE a b", "a ERR 値  \nb two\n")
	tcpWant(t, a, "DELETE b", "OK\n")
	tcpWant(t, b, "GET b", "NOT FOUND\n")

	const query = "SELECT n\nFROM t\nWHERE id=1;"
	const old = "n\n-\n1\n(1 row)\n"
	const updated = "n\n-\n2\n(1 row)\n"
	tcpWant(t, a, "CREATE TABLE t (\nid INT PRIMARY KEY,\nn INT\n);", "OK\n")
	tcpWant(t, a, "INSERT INTO t VALUES (1,1)", "OK 1\n")
	tcpWant(t, b, query, old)
	tcpWant(t, a, "BEGIN", "OK\n")
	tcpWant(t, a, "UPDATE t SET n=2 WHERE id=1", "OK 1\n")
	tcpReject(t, a, "COMMIT; DROP TABLE t;")
	tcpReject(t, a, "INSERT INTO t VALUES (1,3)")
	tcpWant(t, a, query, updated)
	for _, cmd := range []string{"BEGIN", "COMMIT", "ROLLBACK", "UPDATE t SET n=3 WHERE id=1", "SET x y"} {
		tcpReject(t, b, cmd)
	}
	tcpWant(t, b, query, old)
	tcpWant(t, a, "COMMIT;", "OK\n")
	tcpWant(t, b, query, updated)
	tcpWant(t, b, "BEGIN", "OK\n")
	tcpWant(t, b, "DELETE FROM t WHERE id=1", "OK 1\n")
	tcpWant(t, b, "ROLLBACK", "OK\n")
	tcpWant(t, b, query, updated)

	// Cancellation must interrupt idle reads without waiting for the timeout.
	tcpWant(t, b, "BEGIN", "OK\n")
	tcpWant(t, b, "DELETE FROM t WHERE id=1", "OK 1\n")
	stop()
	for _, c := range []*wire.Client{a, b} {
		if _, _, err := c.Do("COUNT"); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("server left connection open: %v", err)
		}
	}
	addr, _ = startTCP(t, path, time.Minute)
	c := tcpClient(t, addr)
	tcpWant(t, c, query, updated)
	tcpWant(t, c, "GET a", "ERR 値  \n")
	if kind, body, err := c.Do("EXIT"); kind != wire.Bye || len(body) != 0 || err != nil {
		t.Fatalf("EXIT: %d %q %v", kind, body, err)
	}
}

func TestTCPConcurrentReadersAndDisconnect(t *testing.T) {
	addr, _ := startTCP(t, "", time.Minute)
	writer := tcpClient(t, addr)
	tcpWant(t, writer, "CREATE TABLE t(n INT)", "OK\n")
	tcpWant(t, writer, "BEGIN", "OK\n")
	tcpWant(t, writer, "INSERT INTO t VALUES(1)", "OK 1\n")
	const empty = "n\n-\n(0 rows)\n"
	t.Run("readers", func(t *testing.T) {
		for range 6 {
			t.Run("session", func(t *testing.T) {
				t.Parallel()
				c := tcpClient(t, addr)
				tcpWant(t, c, "SELECT * FROM t", empty)
				tcpReject(t, c, "INSERT INTO t VALUES(2)")
			})
		}
	})
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	c := tcpClient(t, addr)
	// The server may accept the new connection before observing the old EOF.
	until := time.Now().Add(tcpWait)
	for {
		kind, body, err := c.Do("BEGIN")
		if err == nil && kind == wire.Result && string(body) == "OK\n" {
			break
		}
		if err != nil || kind != wire.Rejected || time.Now().After(until) {
			t.Fatalf("writer not released: %q %v", body, err)
		}
		time.Sleep(time.Millisecond)
	}
	tcpWant(t, c, "SELECT * FROM t", empty)
	tcpWant(t, c, "ROLLBACK", "OK\n")
}

func rawTCP(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, tcpWait)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(tcpWait)); err != nil {
		t.Fatal(err)
	}
	return conn
}

func expectDisconnect(t *testing.T, conn net.Conn) {
	t.Helper()
	var buf [1]byte
	if n, err := conn.Read(buf[:]); n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("expected server disconnect, got %d bytes, %v", n, err)
	}
}

func TestTCPFrameBoundaries(t *testing.T) {
	addr, _ := startTCP(t, "", time.Minute)
	conn := rawTCP(t, addr)
	var frames bytes.Buffer
	for _, cmd := range []string{"SET k one", "GET k", "SET k truncated"} {
		if err := wire.Write(&frames, wire.Request, []byte(cmd)); err != nil {
			t.Fatal(err)
		}
	}
	p := frames.Bytes()
	for _, part := range [][]byte{p[:3], p[3:10], p[10 : len(p)-1]} {
		if _, err := conn.Write(part); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"OK\n", "one\n"} {
		if kind, body, err := wire.ReadResponse(conn); err != nil || kind != wire.Result || string(body) != want {
			t.Fatalf("frame: %d %q %v", kind, body, err)
		}
	}
	expectDisconnect(t, conn)
	for _, bad := range []string{
		"XX\x01\x01\x00\x00\x00\x01x",
		"TD\x01\x01\xff\xff\xff\xff",
		"TD\x01\x01\x00\x00\x00\x01\xff",
	} {
		conn := rawTCP(t, addr)
		if _, err := conn.Write([]byte(bad)); err != nil {
			t.Fatal(err)
		}
		expectDisconnect(t, conn)
	}
	c := tcpClient(t, addr)
	tcpWant(t, c, "SET FROM safe", "OK\n")
	tcpReject(t, c, "SET k hi\nDELETE k")
	tcpReject(t, c, "DELETE\nFROM")
	tcpWant(t, c, "GET k", "one\n")
	tcpWant(t, c, "GET FROM", "safe\n")
}

func TestTCPReadTimeoutReleasesWriter(t *testing.T) {
	addr, _ := startTCP(t, "", 500*time.Millisecond)
	conn := rawTCP(t, addr)
	if err := wire.Write(conn, wire.Request, []byte("BEGIN")); err != nil {
		t.Fatal(err)
	}
	if kind, body, err := wire.ReadResponse(conn); err != nil || kind != wire.Result || string(body) != "OK\n" {
		t.Fatalf("BEGIN: %d %q %v", kind, body, err)
	}
	if _, err := conn.Write([]byte("TD")); err != nil {
		t.Fatal(err)
	}
	expectDisconnect(t, conn)
	tcpWant(t, tcpClient(t, addr), "SET k v", "OK\n")
}

func TestTCPResponseLimit(t *testing.T) {
	addr, _ := startTCP(t, "", time.Minute)
	c := tcpClient(t, addr)
	value := strings.Repeat("x", wire.MaxRequest-6)
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		tcpWant(t, c, "SET "+key+" "+value, "OK\n")
	}
	tcpReject(t, c, "RANGE a e")
	tcpWant(t, c, "DELETE a", "OK\n")
}

func TestTCPConnectionLimit(t *testing.T) {
	addr, _ := startTCP(t, "", time.Minute)
	var c *wire.Client
	for range maxConnections {
		c = tcpClient(t, addr)
		tcpWant(t, c, "COUNT", "0\n")
	}
	expectDisconnect(t, rawTCP(t, addr))
	tcpWant(t, c, "COUNT", "0\n")
}
