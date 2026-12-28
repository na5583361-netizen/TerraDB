package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
	"github.com/na5583361-netizen/TerraDB/internal/wire"
)

const maxConnections = 64

func listen(ctx context.Context, addr string, db *storage.DB, timeout time.Duration, out io.Writer) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, version, "listening on", ln.Addr()); err != nil {
		ln.Close()
		return err
	}
	return serve(ctx, ln, db, timeout)
}

// serve owns the listener and connections. The caller can close the shared
// database once all in-flight statements and session rollbacks have finished.
func serve(parent context.Context, ln net.Listener, db *storage.DB, timeout time.Duration) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	context.AfterFunc(ctx, func() { ln.Close() })

	slots := make(chan struct{}, maxConnections)
	var workers sync.WaitGroup
	var failure error
	var once sync.Once
	fail := func(err error) {
		once.Do(func() {
			failure = err
			cancel()
		})
	}

	for ctx.Err() == nil {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				fail(err)
			}
			break
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		workers.Go(func() {
			defer func() { <-slots }()
			defer conn.Close()
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			if err := serveConn(ctx, conn, db, timeout); err != nil {
				fail(err)
			}
		})
	}
	ln.Close()
	workers.Wait()
	return failure
}

// Network and framing errors end only this session. A storage failure
// invalidates the shared DB, so propagate it to the accept loop.
func serveConn(ctx context.Context, conn net.Conn, db *storage.DB, timeout time.Duration) error {
	session := executor.NewSession(db)
	defer session.Close()
	for ctx.Err() == nil {
		if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			break
		}
		line, err := wire.ReadRequest(conn)
		if err != nil || ctx.Err() != nil {
			break
		}
		kind, body, err := response(session, line)
		if err != nil {
			return err
		}
		if kind == wire.Bye {
			// Release any writer before acknowledging EXIT, even when
			// the peer stops reading in the middle of the header.
			session.Close()
		}
		if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
			break
		}
		if err := wire.Write(conn, kind, body); err != nil || kind == wire.Bye {
			break
		}
	}
	return nil
}

// Buffer a complete reply before sending its header. Reject oversized
// results without sending a prefix or blocking a DB scan on a slow peer.
type replyBuffer struct {
	buf bytes.Buffer
}

const tooLarge = rejection("response exceeds 4 MiB")

func (b *replyBuffer) Write(p []byte) (int, error) {
	if len(p) > wire.MaxResponse-b.buf.Len() {
		return 0, tooLarge
	}
	return b.buf.Write(p)
}

func response(session *executor.Session, line string) (byte, []byte, error) {
	var out replyBuffer
	var exit bool
	var err error
	if strings.ContainsAny(line, "\r\n") {
		// Never treat an incomplete multiline DELETE FROM as DELETE key,
		// or accept a second command as part of a SET value.
		word, args := cutWord(line)
		switch strings.ToUpper(word) {
		case "SQL":
			err = executeSQL(session, args, &out)
		case "LEX", "PARSE":
			err = inspectSQL(strings.ToUpper(word), args, &out)
		default:
			err = executeSQL(session, line, &out)
		}
	} else {
		exit, err = execute(session, line, &out)
	}
	if rejected, ok := errors.AsType[rejection](err); ok {
		if len(rejected)+5 > wire.MaxResponse {
			rejected = tooLarge
		}
		return wire.Rejected, []byte(rejected.Error() + "\n"), nil
	}
	if err != nil {
		return 0, nil, err
	}
	if exit {
		return wire.Bye, nil, nil
	}
	return wire.Result, out.buf.Bytes(), nil
}
