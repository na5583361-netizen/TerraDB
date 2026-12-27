package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
	"github.com/na5583361-netizen/TerraDB/internal/wire"
)

func TestTCPCommitReplyLost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lost.db")
	sessionAt(t, path, "DEFINE t n:INT")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// net.Pipe has no send buffer. Stop reading just before the COMMIT
	// response so the write deadline must interrupt the server's Write.
	server, client := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(tcpWait)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		done <- serveConn(t.Context(), server, db, 500*time.Millisecond)
	}()
	for _, cmd := range []string{"BEGIN", "INSERT INTO t VALUES(7)", "COMMIT"} {
		if err := wire.Write(client, wire.Request, []byte(cmd)); err != nil {
			t.Fatal(err)
		}
		if cmd != "COMMIT" {
			if k, body, err := wire.ReadResponse(client); err != nil || k != wire.Result {
				t.Fatalf("%s: %q %v", cmd, body, err)
			}
		}
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(tcpWait):
		t.Fatal("blocked sending COMMIT reply")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	addr, _ := startTCP(t, path, time.Minute)
	tcpWant(t, tcpClient(t, addr), "SELECT * FROM t", "n\n-\n7\n(1 row)\n")
}

func TestTCPStorageFailureStopsServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "failure.db")
	sessionAt(t, path, "DEFINE t n:INT")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serve(ctx, ln, db, time.Minute) }()
	addr := ln.Addr().String()
	c := tcpClient(t, addr)
	other := rawTCP(t, addr)
	tcpWant(t, c, "BEGIN", "OK\n")
	tcpWant(t, c, "INSERT INTO t VALUES(1)", "OK 1\n")
	// Make the snapshot path unusable after opening the temporary DB.
	if err := os.Mkdir(path+"-rows", 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Do("COMMIT"); err == nil || !strings.Contains(err.Error(), "outcome uncertain") {
		t.Fatalf("commit: %v", err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "commit outcome uncertain") {
			t.Fatalf("server: %v", err)
		}
	case <-time.After(tcpWait):
		t.Fatal("server did not stop on persistence failure")
	}
	expectDisconnect(t, other)
}

func TestTCPExitReleasesWriterBeforeReply(t *testing.T) {
	db := new(storage.DB)
	defer db.Close()
	server, client := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(tcpWait)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		done <- serveConn(t.Context(), server, db, tcpWait)
	}()
	if err := wire.Write(client, wire.Request, []byte("BEGIN")); err != nil {
		t.Fatal(err)
	}
	if kind, _, err := wire.ReadResponse(client); err != nil || kind != wire.Result {
		t.Fatalf("BEGIN: %d %v", kind, err)
	}
	if err := wire.Write(client, wire.Request, []byte("EXIT")); err != nil {
		t.Fatal(err)
	}
	// Read just the first byte so the server is still blocked in Write.
	var first [1]byte
	if _, err := client.Read(first[:]); err != nil {
		t.Fatal(err)
	}
	if err := db.Set("a", "v"); err != nil {
		t.Errorf("EXIT still owns writer: %v", err)
	}
	client.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Use in-memory connections so synctest can detect a leaked goroutine or
// deadlock without sampling process-wide goroutine counts.
type pipeListener struct {
	pending chan net.Conn
	once    sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	c, ok := <-l.pending
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }
func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.pending) })
	return nil
}

func TestTCPShutdownJoinsWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(storage.DB)
		defer db.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ln := &pipeListener{pending: make(chan net.Conn, 2)}
		idle, a := net.Pipe()
		blocked, b := net.Pipe()
		defer idle.Close()
		defer blocked.Close()
		ln.pending <- a
		ln.pending <- b
		done := make(chan error, 1)
		go func() { done <- serve(ctx, ln, db, time.Hour) }()
		if err := wire.Write(blocked, wire.Request, []byte("BEGIN")); err != nil {
			t.Fatal(err)
		}
		// One worker is waiting for input and one is waiting to send OK.
		synctest.Wait()
		if err := db.Set("a", "v"); !errors.Is(err, storage.ErrTransaction) {
			t.Fatalf("missing writer: %v", err)
		}
		start := time.Now()
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if time.Since(start) != 0 {
			t.Fatal("shutdown waited for a socket deadline")
		}
		if err := db.Set("a", "v"); err != nil {
			t.Fatal(err)
		}
		expectDisconnect(t, idle)
		expectDisconnect(t, blocked)
	})
}
