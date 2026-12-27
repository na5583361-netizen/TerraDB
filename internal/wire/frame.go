// Package wire implements the TerraDB TCP protocol. A connection carries
// ordered command/response pairs. Line breaks are ordinary payload bytes.
package wire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

const (
	Request  byte = 1
	Result   byte = 2
	Rejected byte = 3
	Bye      byte = 4

	MaxRequest  = 1 << 20
	MaxResponse = 4 << 20

	prefix = "TD\x01" // Magic and protocol version.
)

// ErrInvalidRequest means the command does not fit in a request frame.
var ErrInvalidRequest = errors.New("invalid request")

// Check lengths in bytes before allocating a payload or narrowing to uint32.
func checkSize(kind byte, n uint64) error {
	switch kind {
	case Request:
		if n == 0 || n > MaxRequest {
			return fmt.Errorf("%w: expected 1 to %d bytes", ErrInvalidRequest, MaxRequest)
		}
	case Result, Rejected:
		if n == 0 || n > MaxResponse {
			return fmt.Errorf("invalid response length %d", n)
		}
	case Bye:
		if n != 0 {
			return errors.New("unexpected payload on BYE")
		}
	default:
		return fmt.Errorf("unknown frame type %d", kind)
	}
	return nil
}

func checkCommand(body []byte) error {
	if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 || len(bytes.TrimSpace(body)) == 0 {
		return fmt.Errorf("%w: expected nonblank UTF-8 without NUL", ErrInvalidRequest)
	}
	return nil
}

// ReadRequest consumes one complete request, leaving any following frame
// unread. On any error the caller must discard the connection.
func ReadRequest(r io.Reader) (string, error) {
	_, body, err := readFrame(r, true)
	if err != nil {
		return "", err
	}
	if err := checkCommand(body); err != nil {
		return "", err
	}
	return string(body), nil
}

// ReadResponse returns Result or Rejected with the exact reply bytes, or
// Bye without a body. Replies can include binary values from a local DB.
func ReadResponse(r io.Reader) (byte, []byte, error) {
	return readFrame(r, false)
}

func readFrame(r io.Reader, request bool) (byte, []byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	if string(header[:3]) != prefix {
		return 0, nil, errors.New("invalid magic or unsupported protocol version")
	}
	kind := header[3]
	if (kind == Request) != request {
		return 0, nil, fmt.Errorf("unexpected frame type %d", kind)
	}
	n := binary.BigEndian.Uint32(header[4:])
	if err := checkSize(kind, uint64(n)); err != nil {
		return 0, nil, err
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF // EOF is clean only between frames.
		}
		return 0, nil, err
	}
	return kind, body, nil
}

// Write validates the complete message before sending any bytes.
func Write(w io.Writer, kind byte, body []byte) error {
	if err := checkSize(kind, uint64(len(body))); err != nil {
		return err
	}
	if kind == Request {
		if err := checkCommand(body); err != nil {
			return err
		}
	}
	var header [8]byte
	copy(header[:], prefix)
	header[3] = kind
	binary.BigEndian.PutUint32(header[4:], uint32(len(body)))
	if err := writeAll(w, header[:]); err != nil {
		return err
	}
	return writeAll(w, body)
}

func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(p) {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}
