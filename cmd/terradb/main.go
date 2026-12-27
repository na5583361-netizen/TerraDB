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
	db := new(storage.DB)
	if path != ":memory:" {
		var err error
		db, err = storage.Open(path)
		if err != nil {
			return err
		}
	}
	err := run(db, in, out)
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
	if _, err := fmt.Fprintln(out, "TerraDB v0.9.0"); err != nil {
		return err
	}

	session := executor.NewSession(db)
	defer session.Close() // Discard an open transaction on EXIT, EOF or I/O failure.
	reader := commandReader{reader: bufio.NewReader(in)}
	for {
		line, err := reader.next()
		if err == io.EOF {
			return nil
		}
		if errors.Is(err, errLineTooLong) {
			if _, err := fmt.Fprintln(out, "ERR", err); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		exit, err := execute(session, line, out)
		if exit || err != nil {
			return err
		}
	}
}
