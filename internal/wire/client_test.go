package wire

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func clientPair(t *testing.T) (*Client, net.Conn) {
	t.Helper()
	const timeout = 5 * time.Second
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := Dial(ln.Addr().String(), timeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	peer, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { peer.Close() })
	if err := peer.SetDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatal(err)
	}
	return c, peer
}

func TestClientSession(t *testing.T) {
	if c, err := Dial("127.0.0.1:0", 0); err == nil || c != nil {
		t.Fatal("accepted zero timeout")
	}
	c, peer := clientPair(t)
	for _, cmd := range []string{"\xff", strings.Repeat("x", MaxRequest+1)} {
		if _, _, err := c.Do(cmd); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("bad input: %v", err)
		}
	}

	// Queue the scripted replies. No invalid command may have reached the peer.
	if _, err := io.WriteString(peer, errFrame+rowFrame+byeFrame); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd   string
		frame string
	}{
		{"invalid", errFrame}, {"GET 空", rowFrame}, {"EXIT", byeFrame},
	} {
		kind, body, err := c.Do(tc.cmd)
		if err != nil || kind != tc.frame[3] || string(body) != tc.frame[8:] {
			t.Fatalf("response to %q: %d %q %v", tc.cmd, kind, body, err)
		}
		if got, err := ReadRequest(peer); err != nil || got != tc.cmd {
			t.Fatalf("peer received %q, %v", got, err)
		}
	}
	if _, _, err := c.Do("COUNT"); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Do after BYE: %v", err)
	}
}

func TestClientUncertainOutcome(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply string
	}{
		{"disconnect", ""}, {"truncated", rowFrame[:10]}, {"wrong direction", getFrame[:8]},
		{"unexpected BYE", byeFrame}, {"timeout", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, peer := clientPair(t)
			if tc.name == "timeout" {
				c.timeout = 100 * time.Millisecond
			} else {
				if _, err := io.WriteString(peer, tc.reply); err != nil {
					t.Fatal(err)
				}
				if err := peer.(*net.TCPConn).CloseWrite(); err != nil {
					t.Fatal(err)
				}
			}
			kind, body, err := c.Do("COMMIT")
			if kind != 0 || body != nil || err == nil || !strings.Contains(err.Error(), "outcome uncertain") {
				t.Fatalf("expected uncertainty: %d, %q, %v", kind, body, err)
			}
			if tc.name == "timeout" && !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("expected deadline error, got %v", err)
			}
			if _, _, err := c.Do("COUNT"); !errors.Is(err, net.ErrClosed) {
				t.Fatalf("reused broken session: %v", err)
			}
			raw, err := io.ReadAll(peer)
			if err != nil || string(raw) != "TD\x01\x01\x00\x00\x00\x06COMMIT" {
				t.Fatalf("expected exactly one COMMIT and EOF, got %q, %v", raw, err)
			}
		})
	}
}
