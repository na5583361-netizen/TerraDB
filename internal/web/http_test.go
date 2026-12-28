package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
	"github.com/na5583361-netizen/TerraDB/internal/web"
)

const webWait = 10 * time.Second

type site struct {
	base        string
	client      *http.Client
	db          *storage.DB
	stop        func()
	wantFailure bool
	drop        atomic.Bool
}

func startSite(t *testing.T, path string, ttl time.Duration) *site {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	db := new(storage.DB)
	if path != ":memory:" {
		db, err = storage.Open(path)
		if err != nil {
			ln.Close()
			t.Fatal(err)
		}
	}
	config := web.Config{Version: "TerraDB v0.11.0", Name: filepath.Base(path), Timeout: webWait, TTL: ttl}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	s := &site{
		base: "http://" + ln.Addr().String(),
		client: &http.Client{
			Timeout: webWait, Transport: &http.Transport{},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		db: db,
	}
	go func() { done <- web.Serve(ctx, dropListener{ln, &s.drop}, db, config) }()
	s.stop = sync.OnceFunc(func() {
		cancel()
		defer s.client.CloseIdleConnections()
		select {
		case err := <-done:
			// DB.Close would conceal a leaked transaction.
			if err == nil {
				if tx, e := db.Begin(); e != nil {
					t.Error(e)
				} else {
					tx.Rollback()
				}
			}
			if e := db.Close(); e != nil {
				t.Error(e)
			}
			if (err != nil) != s.wantFailure {
				t.Errorf("server exit: %v, want failure %t", err, s.wantFailure)
			}
		case <-time.After(webWait):
			t.Fatal("HTTP server failed to stop")
		}
	})
	t.Cleanup(s.stop)
	return s
}

func (s *site) request(t *testing.T, token, op, body string) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), "POST", s.base+"/api/"+op, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", s.base)
	if token != "" {
		r.Header.Set("X-Terra-Session", token)
	}
	return r
}

func (s *site) send(t *testing.T, r *http.Request, want ...int) (http.Header, string) {
	t.Helper()
	resp, err := s.client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil || len(body) > 4<<20 || !slices.Contains(want, resp.StatusCode) {
		t.Fatalf("%s %s: %v, status %d (want %v), %d bytes %.200q", r.Method, r.URL.Path, err, resp.StatusCode, want, len(body), body)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unexpected CORS grant")
	}
	return resp.Header, string(body)
}

type reply struct {
	Data struct {
		Token, Version, Value string
		Found                 bool
		Total                 int
		Rows                  [][]any
	}
	Transaction struct {
		Active, Dirty bool
		ExpiresAt     time.Time
	}
	Error struct{ Code, Message string }
}

func (s *site) call(t *testing.T, token, op, body string, want int) reply {
	t.Helper()
	h, raw := s.send(t, s.request(t, token, op, body), want)
	var v reply
	if err := json.Unmarshal([]byte(raw), &v); err != nil || !strings.HasPrefix(h.Get("Content-Type"), "application/json") || !strings.Contains(h.Get("Cache-Control"), "no-store") {
		t.Fatalf("invalid API response: %v, %v, %.200q", err, h, raw)
	}
	if want == 200 && v.Error.Code != "" {
		t.Fatalf("unexpected error for %s: %.200q", op, raw)
	}
	if want >= 400 && (v.Error.Code == "" || v.Error.Message == "") {
		t.Fatalf("missing error for %s: %.200q", op, raw)
	}
	return v
}

func (s *site) session(t *testing.T) string {
	t.Helper()
	v := s.call(t, "", "session", "{}", 200)
	if len(v.Data.Token) < 26 || v.Data.Version != "TerraDB v0.11.0" || v.Transaction.Active || v.Transaction.Dirty || v.Transaction.ExpiresAt.IsZero() {
		t.Fatal("invalid new session")
	}
	return v.Data.Token
}

func (s *site) sql(t *testing.T, token, query string, want int) reply {
	t.Helper()
	body, err := json.Marshal(map[string]string{"sql": query})
	if err != nil {
		t.Fatal(err)
	}
	return s.call(t, token, "sql", string(body), want)
}

func TestWebListenerFailure(t *testing.T) {
	db := new(storage.DB)
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), webWait)
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := web.Config{Timeout: time.Minute}
	// Invalid configuration must release the socket. Starting again on
	// that closed listener must surface the accept error to the owner.
	if err := web.Serve(ctx, ln, db, cfg); err == nil {
		t.Fatal("accepted zero TTL")
	}
	cfg.TTL = time.Minute
	if err := web.Serve(ctx, ln, db, cfg); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("listener failure: %v", err)
	}
}

func TestWebStaticFiles(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	for path, media := range map[string]string{
		"/": "html", "/app.js": "javascript", "/style.css": "css",
		"/go.mod": "", "/static/": "", "/README.md": "", "/%2e%2e/README.md": "",
	} {
		r, err := http.NewRequest("GET", s.base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if media == "" {
			s.send(t, r, 404)
			continue
		}
		h, body := s.send(t, r, 200)
		if body == "" || !strings.Contains(h.Get("Content-Type"), media) || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %v, %d bytes", path, h, len(body))
		}
		if path == "/" {
			csp := h.Get("Content-Security-Policy")
			if !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe-inline") || !strings.Contains(body, "TerraDB v0.11.0") {
				t.Fatalf("unexpected index or policy: %q", csp)
			}
			r.Method = "POST"
			s.send(t, r, 405)
		}
		r.Method = "HEAD"
		if _, body := s.send(t, r, 200); body != "" {
			t.Fatal("HEAD returned a body")
		}
	}
}

func TestWebOriginAndMethod(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	token := s.session(t)
	for _, test := range []struct {
		name string
		edit func(*http.Request)
		want int
	}{
		{"host", func(r *http.Request) { r.Host = "elsewhere.invalid" }, 403},
		{"missing", func(r *http.Request) { r.Header.Del("Origin") }, 403},
		{"null", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		{"foreign", func(r *http.Request) { r.Header.Set("Origin", s.base+".invalid") }, 403},
		{"port", func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1") }, 403},
		{"duplicate", func(r *http.Request) { r.Header.Add("Origin", "http://elsewhere.invalid") }, 403},
		{"simple", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
		{"wrongMethod", func(r *http.Request) { r.Method = "PUT" }, 405},
		{"preflight", func(r *http.Request) { r.Method = "OPTIONS" }, 405},
		{"duplicateToken", func(r *http.Request) { r.Header.Add("X-Terra-Session", token) }, 401},
		{"query", func(r *http.Request) { r.URL.RawQuery = "q=secret" }, 403},
		{"noToken", func(r *http.Request) { r.Header.Del("X-Terra-Session") }, 401},
		{"query", func(r *http.Request) { r.URL.RawQuery = "key=k" }, 403},
		{"duplicateToken", func(r *http.Request) { r.Header.Add("X-Terra-Session", token) }, 401},
		{"charset", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=iso-8859-1") }, 415},
		{"unknownToken", func(r *http.Request) { r.Header.Set("X-Terra-Session", "invalid") }, 401},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := s.request(t, token, "kv/set", `{"key":"k","value":"x"}`)
			test.edit(r)
			s.send(t, r, test.want)
		})
	}
	r := s.request(t, "", "session", "{}")
	r.Header.Set("Origin", "https://elsewhere.invalid")
	s.send(t, r, 403)
	s.call(t, token, "not-an-operation", "{}", 404)
	s.call(t, token, "close", `{"extra":"field"}`, 400)
	s.call(t, token, "status", "{}", 200)
	if s.db.Count() != 0 {
		t.Fatal("rejected request mutated the database")
	}
}

func TestWebJSONValidation(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	token := s.session(t)
	for _, body := range []string{"", "null", "[]", "{", `{"key":33,"value":"x"}`, `{"key":"a","KEY":"b","value":"x"}`,
		`{"key":"k","value":null}`, `{"key":"k","value":"x","extra":1}`,
		`{"key":"k","value":"x","key":"other"}`, `{"key":"k","value":"x"} {}`,
		`{"key":"k","value":"` + "\xff" + `"}`, `{"key":"k","value":"\ud800"}`, `{"key":"k","value":"\ud800\u0000"}`,
		`{"key":"k","value":"\udc00"}`, `{"key":"k","value":"x","Value":"y"}`,
	} {
		s.call(t, token, "kv/set", body, 400)
	}
	// Exact boundary and a chunked request without a declared size.
	const body = `{"key":"k","value":"x"}`
	padded := body + strings.Repeat(" ", (1<<20)-len(body))
	s.call(t, token, "kv/set", padded+" ", 413)
	r := s.request(t, token, "kv/set", padded+" ")
	r.ContentLength = -1
	s.send(t, r, 413)
	if s.db.Count() != 0 {
		t.Fatal("invalid JSON was applied")
	}
	s.call(t, token, "kv/set", padded, 200)
	s.call(t, token, "kv/set", `{"key":"\ud83d\udcbe","value":"\\ud800"}`, 200)
	if v := s.call(t, token, "kv/get", `{"key":"💾"}`, 200); !v.Data.Found || v.Data.Value != `\ud800` {
		t.Fatal("valid surrogate pair or escaped backslash changed")
	}
}

func TestWebResponseLimit(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	token := s.session(t)
	// Raw value fits; the JSON representation exceeds the response limit.
	if err := s.db.Set("big", strings.Repeat("\x00", 1<<20)); err != nil {
		t.Fatal(err)
	}
	v := s.call(t, token, "kv/get", `{"key":"big"}`, 422)
	if v.Error.Code != "too_large" || v.Data.Value != "" {
		t.Fatal("oversized result should be rejected before sending any value")
	}
	s.call(t, token, "status", "{}", 200)
}

func TestWebSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := startSite(t, path, time.Minute)
	a, b := s.session(t), s.session(t)
	if a == b {
		t.Fatal("sessions reused a token")
	}
	s.sql(t, a, "CREATE TABLE t (n INT PRIMARY KEY)", 200)
	s.sql(t, b, "INSERT INTO t VALUES(1)", 200)
	if tx := s.sql(t, a, "BEGIN", 200).Transaction; !tx.Active || tx.Dirty {
		t.Fatal("missing new transaction")
	}
	if tx := s.sql(t, a, "INSERT INTO t VALUES(2)", 200).Transaction; !tx.Active || !tx.Dirty {
		t.Fatal("missing pending change")
	}
	s.sql(t, a, "INSERT INTO t VALUES(2)", 422)
	for _, query := range []string{"BEGIN", "COMMIT", "ROLLBACK", "INSERT INTO t VALUES(3)"} {
		s.sql(t, b, query, 409)
	}
	s.call(t, b, "kv/set", `{"key":"k","value":"v"}`, 409)
	const query = "SELECT n\nFROM t"
	if len(s.sql(t, b, query, 200).Data.Rows) != 1 || len(s.sql(t, a, query, 200).Data.Rows) != 2 {
		t.Fatal("uncommitted rows not isolated")
	}
	if tx := s.sql(t, a, "ROLLBACK", 200).Transaction; tx.Active || tx.Dirty {
		t.Fatal("transaction still active after rollback")
	}
	s.sql(t, b, "BEGIN", 200)
	s.sql(t, b, "INSERT INTO t VALUES(2)", 200)
	s.call(t, b, "close", "{}", 200)
	s.sql(t, b, "COMMIT", 401)
	s.sql(t, a, "BEGIN", 200)
	s.sql(t, a, "INSERT INTO t VALUES(2)", 200)
	s.stop()
	// Reopening checks that all handles were released. Only the original
	// autocommit survives explicit rollback, session close and shutdown.
	s = startSite(t, path, time.Minute)
	if rows := s.sql(t, s.session(t), query, 200).Data.Rows; len(rows) != 1 {
		t.Fatalf("after restart: %v", rows)
	}
}

func TestWebSessionExpiry(t *testing.T) {
	s := startSite(t, ":memory:", 500*time.Millisecond)
	a := s.session(t)
	s.sql(t, a, "CREATE TABLE t (n INT)", 200)
	s.sql(t, a, "BEGIN", 200)
	s.sql(t, a, "INSERT INTO t VALUES(1)", 200)
	if tx, err := s.db.Begin(); !errors.Is(err, storage.ErrTransaction) {
		if err == nil {
			tx.Rollback()
		}
		t.Fatalf("missing writer reservation: %v", err)
	}
	// No HTTP request or browser close notification triggers the rollback.
	until := time.Now().Add(webWait)
	for {
		if tx, err := s.db.Begin(); err == nil {
			tx.Rollback()
			break
		}
		if time.Now().After(until) {
			t.Fatal("expired session still owns writer")
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.sql(t, a, "COMMIT", 401)
	if len(s.sql(t, s.session(t), "SELECT * FROM t", 200).Data.Rows) != 0 {
		t.Fatal("expired transaction committed")
	}
}

func TestWebSessionLimit(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	a := s.session(t)
	for range 63 {
		s.session(t)
	}
	s.call(t, "", "session", "{}", 429)
	s.call(t, a, "close", "{}", 200)
	s.session(t)
}

func TestWebConcurrentReadersAndWriter(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	a := s.session(t)
	s.sql(t, a, "CREATE TABLE t (n INT PRIMARY KEY)", 200)
	s.sql(t, a, "BEGIN", 200)
	var accepted atomic.Int32
	t.Run("requests", func(t *testing.T) {
		for i := range 8 {
			t.Run("sameSession", func(t *testing.T) {
				t.Parallel()
				// Overlapping requests with a single token may be rejected as
				// busy. Only acknowledged inserts should survive the commit.
				body := fmt.Sprintf(`{"sql":"INSERT INTO t VALUES(%d)"}`, i)
				_, raw := s.send(t, s.request(t, a, "sql", body), 200, 409)
				var v reply
				if err := json.Unmarshal([]byte(raw), &v); err != nil {
					t.Fatal(err)
				}
				if v.Error.Code == "busy" {
					return
				}
				if v.Error.Code != "" || !v.Transaction.Dirty {
					t.Fatalf("insert: %s", raw)
				}
				accepted.Add(1)
			})
			t.Run("reader", func(t *testing.T) {
				t.Parallel()
				b := s.session(t)
				if len(s.sql(t, b, "SELECT * FROM t", 200).Data.Rows) != 0 {
					t.Fatal("dirty read")
				}
				s.sql(t, b, "BEGIN", 409)
			})
		}
	})
	s.sql(t, a, "COMMIT", 200)
	if rows := s.sql(t, s.session(t), "SELECT * FROM t", 200).Data.Rows; len(rows) == 0 || len(rows) != int(accepted.Load()) {
		t.Fatalf("lost concurrent updates: %v", rows)
	}
}

// Fail exactly one server write after SQL execution, before the client sees
// any part of the response. Closing the client before COMMIT would race the
// server reading the request.
type dropListener struct {
	net.Listener
	drop *atomic.Bool
}

type dropConn struct {
	net.Conn
	drop *atomic.Bool
}

func (l dropListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return dropConn{c, l.drop}, nil
}

func (c dropConn) Write(p []byte) (int, error) {
	if c.drop.Swap(false) {
		return 0, io.ErrClosedPipe
	}
	return c.Conn.Write(p)
}

func TestWebCommitReplyLost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lost.db")
	s := startSite(t, path, time.Minute)
	a := s.session(t)
	s.sql(t, a, "CREATE TABLE t (n STRING)", 200)
	s.sql(t, a, "BEGIN", 200)
	s.sql(t, a, "INSERT INTO t VALUES('確定')", 200)
	r := s.request(t, a, "sql", `{"sql":"COMMIT"}`)
	s.drop.Store(true)
	if resp, err := s.client.Do(r); err == nil {
		resp.Body.Close()
		t.Fatal("client received a response")
	}
	if s.drop.Load() {
		t.Fatal("server did not try to reply")
	}
	s.stop()
	s = startSite(t, path, time.Minute)
	rows := s.sql(t, s.session(t), "SELECT * FROM t", 200).Data.Rows
	if len(rows) != 1 || len(rows[0]) != 1 || rows[0][0] != "確定" {
		t.Fatalf("committed rows: %v", rows)
	}
}

func TestWebStorageFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := startSite(t, path, time.Minute)
	a := s.session(t)
	s.sql(t, a, "CREATE TABLE t (n INT NOT NULL)", 200)
	s.sql(t, a, "BEGIN", 200)
	s.sql(t, a, "INSERT INTO t VALUES(1)", 200)
	if err := os.Mkdir(path+"-rows", 0700); err != nil {
		t.Fatal(err)
	}
	s.wantFailure = true
	v := s.sql(t, a, "COMMIT", 500)
	if strings.Contains(v.Error.Message, filepath.Dir(path)) || strings.Contains(v.Error.Message, filepath.Base(path)) {
		t.Fatal("storage error disclosed database path")
	}
}

// A real socket would keep synctest's clock from advancing. Exercise the
// HTTP server with an unbuffered pipe so blocked I/O and leaked goroutines
// are observable without counting unrelated process-wide goroutines.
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

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.pending) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

func TestWebTimeoutAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := &pipeListener{pending: make(chan net.Conn, 1)}
		db := new(storage.DB)
		defer db.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		cfg := web.Config{Version: "TerraDB v0.11.0", Name: ":memory:", TTL: time.Minute, Timeout: time.Minute}
		go func() { done <- web.Serve(ctx, ln, db, cfg) }()
		partial := func() net.Conn {
			client, server := net.Pipe()
			ln.pending <- server
			if _, err := io.WriteString(client, "GET / HTTP/1.1\r\nHost: "); err != nil {
				t.Fatal(err)
			}
			return client
		}
		idle := partial()
		defer idle.Close()
		start := time.Now()
		if err := idle.SetReadDeadline(start.Add(2 * cfg.Timeout)); err != nil {
			t.Fatal(err)
		}
		if _, err := idle.Read(make([]byte, 1)); err != io.EOF || time.Since(start) != cfg.Timeout {
			t.Fatalf("unfinished headers: %v after %v", err, time.Since(start))
		}
		blocked := partial()
		defer blocked.Close()
		start = time.Now()
		cancel()
		if err := <-done; err != nil || time.Since(start) >= cfg.Timeout {
			t.Fatalf("shutdown: %v after %v", err, time.Since(start))
		}
		if _, err := blocked.Read(make([]byte, 1)); err != io.EOF {
			t.Fatalf("pending read: %v", err)
		}
	})
}

func TestWebServerWideOptions(t *testing.T) {
	s := startSite(t, ":memory:", time.Minute)
	addr := strings.TrimPrefix(s.base, "http://")
	conn, err := net.DialTimeout("tcp", addr, webWait)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(webWait)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "OPTIONS * HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", addr); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(conn)
	if err != nil || !strings.HasPrefix(string(body), "HTTP/1.1 405 ") || !strings.Contains(string(body), "X-Content-Type-Options: nosniff") {
		t.Fatalf("unhandled OPTIONS: %.300s %v", body, err)
	}
}
