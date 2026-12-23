package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/na5583361-netizen/TerraDB/internal/kv"
)

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "terradb:", err)
		os.Exit(1)
	}
}

func run(in io.Reader, out io.Writer) error {
	if _, err := fmt.Fprintln(out, "TerraDB v0.1.0"); err != nil {
		return err
	}

	var db kv.Store
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}

		// EOF can arrive with a final command that has no newline.
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		reply, exit := execute(&db, line)
		if exit {
			return nil
		}
		if reply != "" {
			if _, err := fmt.Fprintln(out, reply); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
	}
}
