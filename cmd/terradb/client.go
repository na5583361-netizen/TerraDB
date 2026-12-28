package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/wire"
)

func connect(addr string, timeout time.Duration, command *string, in *os.File, out io.Writer) error {
	client, err := wire.Dial(addr, timeout)
	if err != nil {
		return err
	}
	defer client.Close()
	send := func(line string) (bool, error) {
		kind, body, err := client.Do(line)
		if errors.Is(err, wire.ErrInvalidRequest) {
			return false, rejection(err.Error())
		}
		if err != nil {
			return false, err
		}
		switch kind {
		case wire.Bye:
			return true, nil
		case wire.Rejected:
			msg := strings.TrimSuffix(strings.TrimPrefix(string(body), "ERR "), "\n")
			return false, rejection(msg)
		}
		if _, err := out.Write(body); err != nil {
			return false, fmt.Errorf("response output failed, verify before retrying: %w", err)
		}
		return false, nil
	}
	if command != nil {
		_, err := send(*command)
		return err
	}
	// Stop a script on the first rejection. Continuing after a failed
	// BEGIN could inadvertently run its following updates in autocommit.
	info, err := in.Stat()
	if err != nil {
		return err
	}
	return runCommands(in, out, info.Mode()&os.ModeCharDevice == 0, send)
}
