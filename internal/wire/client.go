package wire

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// Client owns a single TCP session. Call its methods serially.
type Client struct {
	conn    net.Conn
	timeout time.Duration
}

// Dial sets a limit for connecting and for each subsequent round trip.
func Dial(address string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		return nil, errors.New("timeout must be positive")
	}
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, timeout: timeout}, nil
}

// Do sends one command without retrying. ErrInvalidRequest means no bytes
// were sent. Rejected is a server reply and leaves the session usable.
func (c *Client) Do(command string) (byte, []byte, error) {
	if c.conn == nil {
		return 0, nil, net.ErrClosed
	}
	if err := checkSize(Request, uint64(len(command))); err != nil {
		return 0, nil, err
	}
	if err := c.conn.SetDeadline(time.Now().Add(c.timeout)); err != nil {
		c.Close()
		return 0, nil, err
	}
	if err := Write(c.conn, Request, []byte(command)); err != nil {
		if errors.Is(err, ErrInvalidRequest) {
			return 0, nil, err
		}
		return 0, nil, c.fail(err)
	}
	kind, body, err := ReadResponse(c.conn)
	if err != nil {
		return 0, nil, c.fail(err)
	}
	if kind == Bye {
		if !strings.EqualFold(strings.TrimSpace(command), "EXIT") {
			return 0, nil, c.fail(errors.New("unexpected BYE"))
		}
		c.Close()
	}
	return kind, body, nil
}

func (c *Client) fail(err error) error {
	// Even a missing reply can follow a successful COMMIT. A partial
	// exchange also leaves the stream unsuitable for another command.
	c.Close()
	return fmt.Errorf("outcome uncertain, verify before retrying: %w", err)
}

func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}
