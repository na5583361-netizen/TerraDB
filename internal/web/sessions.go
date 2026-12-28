package web

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

const maxSessions = 64

type session struct {
	exec    *executor.Session
	dirty   bool
	busy    bool
	expires time.Time
}

type registry struct {
	db      *storage.DB
	ttl     time.Duration
	mu      sync.Mutex
	all     map[string]*session
	stopped bool
	running sync.WaitGroup
}

func (r *registry) expire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireLocked()
}

func (r *registry) expireLocked() {
	now := time.Now()
	for id, s := range r.all {
		if !s.busy && !now.Before(s.expires) {
			delete(r.all, id)
			s.exec.Close()
		}
	}
}

// No registry lock during SQL or network I/O. Reject overlapping requests
// instead of queueing a second statement across a transaction boundary.
func (r *registry) acquire(id string, create bool) (*session, *apiError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return nil, &apiError{Status: 503, Code: "shutdown", Message: "終了処理中です。"}
	}
	r.expireLocked()
	s := r.all[id]
	if create {
		if len(r.all) >= maxSessions {
			return nil, &apiError{Status: 429, Code: "busy", Message: "セッション数が上限に達しました。"}
		}
		s = &session{exec: executor.NewSession(r.db)}
		r.all[id] = s
	} else if s == nil {
		return nil, &apiError{Status: 401, Code: "expired", Message: "セッションが無効です。再接続してください。"}
	} else if s.busy {
		return nil, &apiError{Status: 409, Code: "busy", Message: "このセッションは処理中です。"}
	}
	r.running.Add(1)
	s.busy = true
	return s, nil
}

func (r *registry) release(id string, s *session, remove bool) {
	defer r.running.Done()
	r.mu.Lock()
	defer r.mu.Unlock()
	if remove {
		delete(r.all, id)
		s.exec.Close()
	} else {
		s.busy = false
	}
}

func (r *registry) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
}

func (r *registry) closeAll() {
	r.running.Wait()
	for _, s := range r.all {
		s.exec.Close()
	}
}

type transaction struct {
	Active    bool      `json:"active"`
	Dirty     bool      `json:"dirty"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (a *admin) dispatch(id, op string, fields map[string]json.RawMessage) (reply, error) {
	if op == "session" || op == "close" {
		if len(fields) != 0 {
			return reply{Error: invalidJSON}, nil
		}
	}
	if op == "session" {
		var token [32]byte
		rand.Read(token[:])
		id = base64.RawURLEncoding.EncodeToString(token[:])
	}
	s, problem := a.sessions.acquire(id, op == "session")
	if problem != nil {
		return reply{Error: problem}, nil
	}
	// Leave no writer behind if a handler panics.
	remove := true
	defer func() { a.sessions.release(id, s, remove) }()
	var data any
	switch op {
	case "session":
		data = map[string]any{"token": id, "name": a.cfg.Name, "version": a.cfg.Version, "memory": a.cfg.Name == ":memory:"}
	case "close":
		return reply{Data: struct{}{}}, nil
	default:
		var err error
		data, err = s.execute(op, fields)
		if err != nil && !errors.As(err, &problem) {
			// Report failure before releasing the last running reference.
			select {
			case a.fatal <- fmt.Errorf("web: %w", err):
			default:
			}
			return reply{}, err
		}
	}
	active, dirty := s.transaction()
	s.expires = time.Now().Add(a.cfg.TTL)
	remove = false
	return reply{Data: data, Error: problem, Transaction: &transaction{active, dirty, s.expires.UTC()}}, nil
}
