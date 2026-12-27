package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

const (
	schemaHeader = "TDBS\x01\x00"
	// Names and type labels have a one-byte length. STRING is the longest type.
	maxColumnSize = 1 + schema.MaxNameBytes + 1 + len(schema.String)
	maxTableSize  = 1 + schema.MaxNameBytes + 2 + schema.MaxColumns*maxColumnSize
	maxSchemaSize = len(schemaHeader) + 2 + schema.MaxTables*maxTableSize + 4
)

// Only registered tables can be encoded. Sort tables, but never reorder columns.
// An empty catalog is represented by the absence of a file.
func encodeCatalog(c schema.Catalog) []byte {
	if c.Len() == 0 {
		return nil
	}
	buf := binary.LittleEndian.AppendUint16([]byte(schemaHeader), uint16(c.Len()))
	for _, name := range c.Names() {
		table, _ := c.Lookup(name)
		buf = appendTable(buf, table)
	}
	return binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf))
}

// This is the original Phase 5 layout. Extended column flags live in -rows.
func appendTable(buf []byte, table schema.Table) []byte {
	appendText := func(s string) {
		buf = append(buf, byte(len(s)))
		buf = append(buf, s...)
	}
	appendText(table.Name)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(len(table.Columns)))
	for _, col := range table.Columns {
		appendText(col.Name)
		appendText(string(col.Type))
	}
	return buf
}

func decodeCatalog(data []byte) (schema.Catalog, error) {
	var empty, c schema.Catalog
	if len(data) < len(schemaHeader)+2+4 || len(data) > maxSchemaSize {
		return empty, errors.New("invalid schema file size")
	}
	if string(data[:len(schemaHeader)]) != schemaHeader {
		return empty, errors.New("invalid schema magic or version")
	}
	end := len(data) - 4
	if crc32.ChecksumIEEE(data[:end]) != binary.LittleEndian.Uint32(data[end:]) {
		return empty, errors.New("schema checksum mismatch")
	}
	buf := bytes.NewBuffer(data[len(schemaHeader):end])
	count, err := readCount(buf, schema.MaxTables)
	if err != nil {
		return empty, fmt.Errorf("table count: %w", err)
	}
	var previous string
	for range count {
		t, err := readTable(buf)
		if err != nil {
			return empty, err
		}
		if err := c.Register(t); err != nil {
			return empty, err
		}
		if t.Name <= previous {
			return empty, errors.New("schema tables out of order")
		}
		previous = t.Name
	}
	if buf.Len() != 0 {
		return empty, errors.New("trailing bytes in schema file")
	}
	return c, nil
}

func readCount(buf *bytes.Buffer, limit int) (int, error) {
	if buf.Len() < 2 {
		return 0, io.ErrUnexpectedEOF
	}
	n := int(binary.LittleEndian.Uint16(buf.Next(2)))
	if n == 0 || n > limit {
		return 0, fmt.Errorf("expected 1 to %d, got %d", limit, n)
	}
	return n, nil
}

func readText(buf *bytes.Buffer) (string, error) {
	n, err := buf.ReadByte()
	if err != nil || int(n) > buf.Len() {
		return "", io.ErrUnexpectedEOF
	}
	return string(buf.Next(int(n))), nil
}

func readTable(buf *bytes.Buffer) (schema.Table, error) {
	var t schema.Table
	name, err := readText(buf)
	if err != nil {
		return t, err
	}
	count, err := readCount(buf, schema.MaxColumns)
	if err != nil {
		return t, fmt.Errorf("column count: %w", err)
	}
	t.Name = name
	t.Columns = make([]schema.Column, count)
	for i := range t.Columns {
		name, err := readText(buf)
		if err != nil {
			return t, err
		}
		typ, err := readText(buf)
		if err != nil {
			return t, err
		}
		t.Columns[i] = schema.Column{Name: name, Type: schema.Type(typ)}
	}
	return t, nil
}
