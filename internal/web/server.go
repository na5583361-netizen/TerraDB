// Package web serves TerraDB's local browser interface over a shared DB.
package web

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

//go:embed static/index.html static/app.js static/style.css
var assets embed.FS
var index = template.Must(template.ParseFS(assets, "static/index.html"))

type Config struct {
	Version, Name string
	Timeout, TTL  time.Duration
}

type admin struct {
	cfg      Config
	host     string
	sessions registry
	fatal    chan error
	slots    chan struct{}
}

// Serve owns the listener, not the DB. Stop admitting work before draining HTTP.
// A slow peer can lose its response, but we must join every running statement
// and roll back outstanding transactions before the caller can close the DB.
func Serve(ctx context.Context, ln net.Listener, db *storage.DB, cfg Config) error {
	addr, err := netip.ParseAddrPort(ln.Addr().String())
	if err != nil || !addr.Addr().IsLoopback() || addr.Addr().Zone() != "" || cfg.Timeout <= 0 || cfg.TTL <= 0 {
		ln.Close()
		return errors.New("web: expected loopback listener and positive timeouts")
	}
	host := addr.String()
	if addr.Port() == 80 {
		host = strings.TrimSuffix(host, ":80")
	}
	a := &admin{cfg: cfg, host: host, fatal: make(chan error, 1), slots: make(chan struct{}, maxSessions),
		sessions: registry{db: db, all: make(map[string]*session), ttl: cfg.TTL}}
	server := &http.Server{Handler: a, DisableGeneralOptionsHandler: true, ReadHeaderTimeout: cfg.Timeout, ReadTimeout: cfg.Timeout,
		WriteTimeout: cfg.Timeout, IdleTimeout: cfg.Timeout, MaxHeaderBytes: 16 << 10}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	ticker := time.NewTicker(min(time.Second, max(time.Millisecond, cfg.TTL/4)))
	defer ticker.Stop()
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case err = <-done:
			done = nil
			break loop
		case err = <-a.fatal:
			break loop
		case <-ticker.C:
			a.sessions.expire()
		}
	}
	a.sessions.stop()
	drain, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if server.Shutdown(drain) != nil {
		server.Close()
	}
	if done != nil {
		if e := <-done; !errors.Is(e, http.ErrServerClosed) {
			err = errors.Join(err, e)
		}
	}
	a.sessions.closeAll()
	select {
	case e := <-a.fatal:
		err = errors.Join(err, e)
	default:
	}
	return err
}

func (a *admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	if r.Host != a.host || r.URL.IsAbs() || r.URL.RawQuery != "" {
		reject(w, 403, "forbidden", "このアドレスは許可されていません。")
		return
	}
	if r.URL.RawPath != "" {
		http.NotFound(w, r)
		return
	}
	if op, api := strings.CutPrefix(r.URL.Path, "/api/"); api {
		if r.Method != http.MethodPost {
			methodError(w, "POST")
			return
		}
		// No cookies or CORS. Even creating a session requires the exact origin.
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != "http://"+a.host {
			reject(w, 403, "forbidden", "同じオリジンから操作してください。")
			return
		}
		select {
		case a.slots <- struct{}{}:
			defer func() { <-a.slots }()
		default:
			reject(w, 429, "busy", "要求が集中しています。")
			return
		}
		fields, problem := readObject(w, r)
		if problem != nil {
			respond(w, reply{Error: problem})
			return
		}
		if r.Context().Err() != nil {
			return
		}
		token := r.Header.Get("X-Terra-Session")
		if len(r.Header.Values("X-Terra-Session")) > 1 {
			token = ""
		}
		result, err := a.dispatch(token, op, fields)
		if err != nil {
			reject(w, 500, "storage", "保存処理に失敗しました。再送せず、DB を開き直して結果を確認してください。")
			return
		}
		respond(w, result)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		methodError(w, "GET, HEAD")
		return
	}
	switch r.URL.Path {
	case "/":
		h.Set("Content-Type", "text/html; charset=utf-8")
		index.Execute(w, a.cfg.Version)
	case "/style.css", "/app.js":
		data, _ := assets.ReadFile("static" + r.URL.Path)
		if r.URL.Path == "/style.css" {
			h.Set("Content-Type", "text/css; charset=utf-8")
		} else {
			h.Set("Content-Type", "text/javascript; charset=utf-8")
		}
		w.Write(data)
	default:
		http.NotFound(w, r)
	}
}

func methodError(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	reject(w, 405, "method", "HTTP メソッドが違います。")
}
