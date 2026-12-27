package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

const version = "TerraDB v0.10.0"

func main() {
	path := flag.String("db", "terradb.db", "database file or :memory: for a temporary session")
	flag.Parse()
	if flag.NArg() != 0 || *path == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := start(*path, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "terradb:", err)
		os.Exit(1)
	}
}

func start(path string, in io.Reader, out io.Writer) error {
	return withDB(path, func(db *storage.DB) error { return run(db, in, out) })
}

func withDB(path string, use func(*storage.DB) error) error {
	db := new(storage.DB)
	if path != ":memory:" {
		var err error
		db, err = storage.Open(path)
		if err != nil {
			return err
		}
	}
	err := use(db)
	return errors.Join(err, db.Close())
}

// Allow a full record plus separators. Drain an oversized line without retaining it.
const maxLineSize = 17 << 20

var errLineTooLong = errors.New("command exceeds 17 MiB")

func readCommand(reader *bufio.Reader) (string, error) {
	var line strings.Builder
	tooLong := false
	for {
		part, err := reader.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			return "", err
		}
		if line.Len()+len(part) > maxLineSize {
			tooLong = true
		}
		if !tooLong {
			line.Write(part)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if tooLong {
			return "", errLineTooLong
		}
		if err == io.EOF && line.Len() == 0 {
			return "", io.EOF
		}
		// A final command without a newline is valid.
		s := strings.TrimSuffix(line.String(), "\n")
		return strings.TrimSuffix(s, "\r"), nil
	}
}

func run(db *storage.DB, in io.Reader, out io.Writer) error {
	session := executor.NewSession(db)
	defer session.Close() // Discard an open transaction on EXIT, EOF or I/O failure.
	return runCommands(in, out, false, func(line string) (bool, error) {
		return execute(session, line, out)
	})
}

func runCommands(in io.Reader, out io.Writer, stopOnError bool, send func(string) (bool, error)) error {
	if _, err := fmt.Fprintln(out, version); err != nil {
		return err
	}
	reader := commandReader{reader: bufio.NewReader(in)}
	for {
		line, err := reader.next()
		if err == io.EOF {
			return nil
		}
		var exit bool
		switch err {
		case errLineTooLong:
			err = rejection(err.Error())
		case nil:
			if strings.TrimSpace(line) == "" {
				continue
			}
			exit, err = send(line)
		}
		if _, rejected := err.(rejection); rejected && !stopOnError {
			_, err = fmt.Fprintln(out, err)
		}
		if exit || err != nil {
			return err
		}
	}
}
