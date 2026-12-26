package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// Fixed version 1 bytes, independent of the encoder and decoder under test.
const (
	goldenHeader = "TDBF\x01\x00"
	goldenSet    = "\x01\x01\x00\x00\x00\x01\x00\x00\x00kv\xd2\xb0\xf8\xb1"
	goldenDelete = "\x02\x01\x00\x00\x00\x00\x00\x00\x00k\xd8\x14\x64\x2a"
)

func TestFormatV1(t *testing.T) {
	if fileHeader != goldenHeader {
		t.Fatalf("file header = %x, want %x", fileHeader, goldenHeader)
	}
	r := strings.NewReader(goldenHeader + goldenSet + goldenDelete)
	if err := readHeader(r); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rec record
		raw string
	}{
		{record{opSet, "k", "v"}, goldenSet},
		{record{opDelete, "k", ""}, goldenDelete},
	} {
		got, err := encodeRecord(tc.rec)
		if err != nil || string(got) != tc.raw {
			t.Fatalf("encodeRecord(%v) = %x, %v, want %x", tc.rec, got, err, tc.raw)
		}
		rec, err := readRecord(r, int64(r.Len()))
		if err != nil || rec != tc.rec {
			t.Fatalf("readRecord() = %v, %v, want %v", rec, err, tc.rec)
		}
	}
	if r.Len() != 0 {
		t.Fatalf("%d bytes left after decoding", r.Len())
	}
}

func TestInvalidHeader(t *testing.T) {
	for _, raw := range []string{"BAD!\x01\x00", "TDBF\x00\x00", "TDBF\x01\x01"} {
		if err := readHeader(strings.NewReader(raw)); err == nil {
			t.Errorf("accepted header %x", raw)
		}
	}
	for n := 0; n < len(goldenHeader); n++ {
		if err := readHeader(strings.NewReader(goldenHeader[:n])); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("header cut at %d: got %v, want unexpected EOF", n, err)
		}
	}
}

func TestRecordRoundTrip(t *testing.T) {
	for _, rec := range []record{
		{opSet, "空", ""},
		{opSet, "温度", "室温 24°C\x00\n"},
		{opSet, strings.Repeat("k", maxKeySize), strings.Repeat("v", maxValueSize)},
	} {
		raw, err := encodeRecord(rec)
		if err != nil {
			t.Fatal(err)
		}
		got, err := readRecord(bytes.NewReader(raw), int64(len(raw)))
		if err != nil || got != rec {
			t.Fatalf("round trip failed for key/value lengths %d/%d: %v", len(rec.key), len(rec.value), err)
		}
	}
}

func TestEncodeInvalidRecord(t *testing.T) {
	for _, rec := range []record{
		{0, "k", ""},
		{opSet, "", "v"},
		{opDelete, "k", "v"},
		{opDelete, strings.Repeat("k", maxKeySize+1), ""},
		{opSet, "k", strings.Repeat("v", maxValueSize+1)},
	} {
		if _, err := encodeRecord(rec); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("operation %d lengths %d/%d: got %v, want ErrInvalidRecord", rec.op, len(rec.key), len(rec.value), err)
		}
	}
}

func TestRejectInvalidRecordBeforeReadingPayload(t *testing.T) {
	for _, tc := range []struct {
		op               byte
		keyLen, valueLen uint32
	}{
		{3, 1, 0},
		{opSet, 0, 0},
		{opDelete, 1, 1},
		{opSet, maxKeySize + 1, 0},
		{opSet, 1, maxValueSize + 1},
		{opSet, 0xffffffff, 0xffffffff},
	} {
		header := binary.LittleEndian.AppendUint32([]byte{tc.op}, tc.keyLen)
		header = binary.LittleEndian.AppendUint32(header, tc.valueLen)
		if _, err := readRecord(bytes.NewReader(header), 1<<34); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("header %x: got %v, want ErrInvalidRecord", header, err)
		}
	}
}

func TestTruncatedRecord(t *testing.T) {
	size := int64(len(goldenSet))
	for n := 0; n < len(goldenSet); n++ {
		// Either the size check or the underlying reader can reveal a short record.
		if _, err := readRecord(strings.NewReader(goldenSet), int64(n)); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("remaining %d: got %v, want unexpected EOF", n, err)
		}
		if _, err := readRecord(strings.NewReader(goldenSet[:n]), size); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("reader cut at %d: got %v, want unexpected EOF", n, err)
		}
	}
}

func TestRecordChecksum(t *testing.T) {
	for _, index := range []int{9, 10, 11} { // key, value, checksum
		raw := []byte(goldenSet)
		raw[index] ^= 1
		if _, err := readRecord(bytes.NewReader(raw), int64(len(raw))); err == nil {
			t.Errorf("accepted corruption at byte %d", index)
		}
	}
}

func TestFormatReadErrors(t *testing.T) {
	failure := errors.New("read failed")
	if err := readHeader(iotest.ErrReader(failure)); !errors.Is(err, failure) {
		t.Fatalf("readHeader() error = %v, want %v", err, failure)
	}
	for _, n := range []int{0, 1, recordHeaderSize, len(goldenSet) - 1} {
		r := io.MultiReader(strings.NewReader(goldenSet[:n]), iotest.ErrReader(failure))
		if _, err := readRecord(r, int64(len(goldenSet))); !errors.Is(err, failure) {
			t.Errorf("read error at %d: got %v, want %v", n, err, failure)
		}
	}
}
