package wire

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// Independent fixtures pin down version, direction and byte order.
const (
	getFrame = "TD\x01\x01\x00\x00\x00\x07GET 空"
	rowFrame = "TD\x01\x02\x00\x00\x00\x04\xff\nA\n"
	errFrame = "TD\x01\x03\x00\x00\x00\x04ERR\n"
	byeFrame = "TD\x01\x04\x00\x00\x00\x00"
)

type shortWriter struct {
	bytes.Buffer
}

func (w *shortWriter) Write(p []byte) (int, error) {
	return w.Buffer.Write(p[:min(2, len(p))])
}

func TestFraming(t *testing.T) {
	var w shortWriter
	for _, frame := range []string{getFrame, getFrame, rowFrame, errFrame, byeFrame} {
		if err := Write(&w, frame[3], []byte(frame[8:])); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.String(); got != getFrame+getFrame+rowFrame+errFrame+byeFrame {
		t.Fatalf("wire bytes = %x", got)
	}
	r := iotest.OneByteReader(&w)
	for range 2 {
		if cmd, err := ReadRequest(r); err != nil || cmd != "GET 空" {
			t.Fatalf("read command = %q, %v", cmd, err)
		}
	}
	for _, frame := range []string{rowFrame, errFrame, byeFrame} {
		kind, body, err := ReadResponse(&w)
		if err != nil || kind != frame[3] || string(body) != frame[8:] {
			t.Fatalf("read response = %d, %q, %v", kind, body, err)
		}
	}
	if _, _, err := ReadResponse(&w); err != io.EOF {
		t.Fatalf("expected EOF between frames, got %v", err)
	}
}

func TestFrameLimits(t *testing.T) {
	var buf bytes.Buffer
	cmd := "SELECT\n" + strings.Repeat(" ", MaxRequest-7)
	if err := Write(&buf, Request, []byte(cmd)); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadRequest(&buf); err != nil || got != cmd {
		t.Fatalf("max request: %d bytes, %v", len(got), err)
	}
	reply := make([]byte, MaxResponse)
	if err := Write(&buf, Result, reply); err != nil {
		t.Fatal(err)
	}
	if kind, got, err := ReadResponse(&buf); err != nil || kind != Result || !bytes.Equal(got, reply) {
		t.Fatalf("max response: kind %d, %d bytes, %v", kind, len(got), err)
	}
	for _, invalid := range []struct {
		kind byte
		body []byte
	}{
		{Request, nil}, {Request, []byte(cmd + "x")}, {Request, []byte("\xff")},
		{Request, []byte(" \u3000\n")}, {Request, []byte("SET k v\x00")},
		{Result, nil}, {Rejected, nil}, {Result, append(reply, 0)}, {Bye, []byte("x")}, {0xff, nil},
	} {
		if err := Write(&buf, invalid.kind, invalid.body); err == nil || buf.Len() != 0 {
			t.Fatalf("wrote invalid type %d, length %d: %v", invalid.kind, len(invalid.body), err)
		}
	}
}

func TestInvalidFrame(t *testing.T) {
	for i := 1; i < len(getFrame); i++ {
		if cmd, err := ReadRequest(strings.NewReader(getFrame[:i])); cmd != "" || err != io.ErrUnexpectedEOF {
			t.Fatalf("cut after %d bytes: %q, %v", i, cmd, err)
		}
	}
	for _, raw := range []string{
		rowFrame, byeFrame, "X" + getFrame[1:], "TD\x02" + getFrame[3:],
		"TD\x01\x01\x00\x00\x00\x00", "TD\x01\x01\x00\x10\x00\x01",
		getFrame[:8] + "       ", getFrame[:8] + "GET k\xff!", getFrame[:8] + "GET k\x00!",
	} {
		if cmd, err := ReadRequest(strings.NewReader(raw)); cmd != "" || err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("bad request %x: %q, %v", raw, cmd, err)
		}
	}
	for _, raw := range []string{
		getFrame, "TD\x01\xff\x00\x00\x00\x01",
		"TD\x01\x02\x00\x40\x00\x01", "TD\x01\x03\xff\xff\xff\xff",
		"TD\x01\x04\x00\x00\x00\x01",
	} {
		if _, _, err := ReadResponse(strings.NewReader(raw)); err == nil || err == io.ErrUnexpectedEOF {
			t.Fatalf("bad response header %x: %v", raw, err)
		}
	}
}

type partialWriter struct {
	calls int
	n     int
	err   error
}

func (w *partialWriter) Write([]byte) (int, error) {
	w.calls++
	return w.n, w.err
}

func TestWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		n         int
		err, want error
	}{
		{0, nil, io.ErrShortWrite},
		{3, io.ErrClosedPipe, io.ErrClosedPipe},
	} {
		w := &partialWriter{n: tc.n, err: tc.err}
		if got := Write(w, Request, []byte("GET k")); got != tc.want || w.calls != 1 {
			t.Fatalf("write returning (%d, %v): got %v after %d calls", tc.n, tc.err, got, w.calls)
		}
	}
}
