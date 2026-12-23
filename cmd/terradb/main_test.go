package main

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestRun(t *testing.T) {
	var out bytes.Buffer
	if err := run(&out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "TerraDB dev\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestRunWriteError(t *testing.T) {
	err := run(failingWriter{})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("run() error = %v, want %v", err, io.ErrClosedPipe)
	}
}
