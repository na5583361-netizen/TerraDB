package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/na5583361-netizen/TerraDB/internal/executor"
	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

const version = "TerraDB v0.10.0"

func main() {
	path := flag.String("db", "terradb.db", "database file or :memory: for a temporary database")
	server := flag.Bool("server", false, "serve one shared DB over loopback TCP")
	client := flag.Bool("client", false, "connect to a TerraDB TCP server")
	addr := flag.String("addr", "127.0.0.1:7432", "loopback IP:port (server port 0 selects a free port)")
	timeout := flag.Duration("timeout", 2*time.Minute, "server read/write or client dial/round-trip timeout")
	command := flag.String("exec", "", "send one command including embedded newlines (client only)")
	flag.Parse()
	given := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if flag.NArg() != 0 || *path == "" || (*server && *client) ||
		(*client && given["db"]) || (!*client && given["exec"]) ||
		(!*server && !*client && (given["addr"] || given["timeout"])) {
		flag.Usage()
		os.Exit(2)
	}
	if *server || *client {
		ap, err := netip.ParseAddrPort(*addr)
		if err != nil || !ap.Addr().IsLoopback() || (*client && ap.Port() == 0) || *timeout <= 0 {
			fmt.Fprintln(os.Stderr, "terradb: use a loopback IP:port and positive timeout (port 0 is server-only)")
			os.Exit(2)
		}
	}

	var err error
	switch {
	case *server:
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		err = withDB(*path, func(db *storage.DB) error {
			return listen(ctx, *addr, db, *timeout, os.Stdout)
		})
		stop()
	case *client:
		if !given["exec"] {
			command = nil
		}
		err = connect(*addr, *timeout, command, os.Stdin, os.Stdout)
	default:
		err = start(*path, os.Stdin, os.Stdout)
	}
	if err != nil {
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
