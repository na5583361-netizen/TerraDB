package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	fileHeader = "TDBF\x01\x00" // Magic followed by a little-endian uint16 version.

	opSet    byte = 1
	opDelete byte = 2

	maxKeySize   = 64 << 10
	maxValueSize = 16 << 20

	recordHeaderSize = 1 + 4 + 4            // Operation, key length, value length.
	recordOverhead   = recordHeaderSize + 4 // Includes the trailing CRC32.
)

// ErrInvalidRecord indicates an operation or byte length that the format rejects.
var ErrInvalidRecord = errors.New("invalid record")

type record struct {
	op         byte
	key, value string
}

// The caller knows a header or record is expected, so even an immediate EOF
// indicates truncation. Preserve other reader errors for the caller.
func readFull(r io.Reader, buf []byte) error {
	_, err := io.ReadFull(r, buf)
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

func readHeader(r io.Reader) error {
	var header [len(fileHeader)]byte
	if err := readFull(r, header[:]); err != nil {
		return err
	}
	if string(header[:4]) != fileHeader[:4] {
		return errors.New("invalid file magic")
	}
	if string(header[4:]) != fileHeader[4:] {
		return fmt.Errorf("unsupported file version %d", binary.LittleEndian.Uint16(header[4:]))
	}
	return nil
}

// Use uint64 so neither in-memory lengths nor uint32 fields are narrowed before validation.
func validateRecord(op byte, keyLen, valueLen uint64) error {
	switch {
	case op != opSet && op != opDelete:
		return fmt.Errorf("%w: unknown operation %d", ErrInvalidRecord, op)
	case keyLen == 0 || keyLen > maxKeySize:
		return fmt.Errorf("%w: key must be 1 to %d bytes", ErrInvalidRecord, maxKeySize)
	case valueLen > maxValueSize:
		return fmt.Errorf("%w: value exceeds %d bytes", ErrInvalidRecord, maxValueSize)
	case op == opDelete && valueLen != 0:
		return fmt.Errorf("%w: DELETE cannot carry a value", ErrInvalidRecord)
	}
	return nil
}

func encodeRecord(rec record) ([]byte, error) {
	if err := validateRecord(rec.op, uint64(len(rec.key)), uint64(len(rec.value))); err != nil {
		return nil, err
	}
	buf := make([]byte, 0, recordOverhead+len(rec.key)+len(rec.value))
	buf = append(buf, rec.op)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(rec.key)))
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(rec.value)))
	buf = append(buf, rec.key...)
	buf = append(buf, rec.value...)
	return binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf)), nil
}

func readRecord(r io.Reader, remaining int64) (record, error) {
	var header [recordHeaderSize]byte
	if remaining < recordHeaderSize {
		return record{}, io.ErrUnexpectedEOF
	}
	if err := readFull(r, header[:]); err != nil {
		return record{}, err
	}
	op := header[0]
	keyLen := binary.LittleEndian.Uint32(header[1:5])
	valueLen := binary.LittleEndian.Uint32(header[5:9])
	if err := validateRecord(op, uint64(keyLen), uint64(valueLen)); err != nil {
		return record{}, err
	}

	// Bound the allocation by both the format limits and bytes left in this file.
	size := recordOverhead + int(keyLen) + int(valueLen)
	if int64(size) > remaining {
		return record{}, io.ErrUnexpectedEOF
	}
	buf := make([]byte, size)
	copy(buf, header[:])
	if err := readFull(r, buf[recordHeaderSize:]); err != nil {
		return record{}, err
	}
	end := size - 4
	if crc32.ChecksumIEEE(buf[:end]) != binary.LittleEndian.Uint32(buf[end:]) {
		return record{}, errors.New("record checksum mismatch")
	}
	keyEnd := recordHeaderSize + int(keyLen)
	return record{
		op:    op,
		key:   string(buf[recordHeaderSize:keyEnd]),
		value: string(buf[keyEnd:end]),
	}, nil
}
