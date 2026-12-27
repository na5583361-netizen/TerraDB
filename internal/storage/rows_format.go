package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"slices"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

const (
	rowsHeader  = "TDBR\x01\x00"
	maxRowsSize = 64 << 20
	maxCells    = 1 << 20
)

// Bound both encoded bytes and heap objects (a NULL occupies only one byte).
// Check before copying or validating a large literal repeated by an UPDATE.
func (set rowSet) checkSize() error {
	size := len(rowsHeader) + 2 + 2 + 4
	cells := 0
	for _, g := range set {
		cols := len(g.table.Columns)
		if len(g.values) > (maxCells-cells)/cols {
			return fmt.Errorf("%w: SQL data exceeds %d cells", schema.ErrInvalid, maxCells)
		}
		cells += len(g.values) * cols
		size += len(appendTable(nil, g.table)) + cols + 4
		for _, row := range g.values {
			if len(row) != cols {
				return g.table.ValidateRow(row)
			}
			for _, v := range row {
				size++ // NULL or present
				switch x := v.(type) {
				case string:
					if len(x) > maxRowsSize {
						return tooManyBytes()
					}
					size += 4 + len(x)
				case int64:
					size += 8
				case bool:
					size++
				}
				if size > maxRowsSize {
					return tooManyBytes()
				}
			}
		}
	}
	if size > maxRowsSize {
		return tooManyBytes()
	}
	return nil
}

func tooManyBytes() error {
	return fmt.Errorf("%w: SQL snapshot exceeds 64 MiB", schema.ErrInvalid)
}

// Only checked groups are encoded. Pending is a one-based group number,
// or zero outside an unfinished CREATE/DROP.
func encodeRows(set rowSet, pending string) []byte {
	if len(set) == 0 {
		return nil
	}
	order := binary.LittleEndian
	buf := order.AppendUint16([]byte(rowsHeader), uint16(len(set)))
	buf = order.AppendUint16(buf, 0)
	for i, name := range slices.Sorted(maps.Keys(set)) {
		if name == pending {
			order.PutUint16(buf[len(rowsHeader)+2:], uint16(i+1))
		}
		g := set[name]
		buf = appendTable(buf, g.table)
		for _, col := range g.table.Columns {
			var flag byte
			if col.Nullable {
				flag = 1
			}
			if col.PrimaryKey {
				flag = 2
			}
			buf = append(buf, flag)
		}
		buf = order.AppendUint32(buf, uint32(len(g.values)))
		for _, row := range g.values {
			for _, value := range row {
				if value == nil {
					buf = append(buf, 0)
					continue
				}
				buf = append(buf, 1)
				switch v := value.(type) {
				case int64:
					buf = order.AppendUint64(buf, uint64(v))
				case string:
					buf = order.AppendUint32(buf, uint32(len(v)))
					buf = append(buf, v...)
				case bool:
					if v {
						buf = append(buf, 1)
					} else {
						buf = append(buf, 0)
					}
				}
			}
		}
	}
	return order.AppendUint32(buf, crc32.ChecksumIEEE(buf))
}

func decodeRows(data []byte) (rowSet, string, error) {
	order := binary.LittleEndian
	end := len(data) - 4
	if len(data) > maxRowsSize || end < len(rowsHeader)+4 || string(data[:len(rowsHeader)]) != rowsHeader {
		return nil, "", errors.New("invalid row file size, magic or version")
	}
	if crc32.ChecksumIEEE(data[:end]) != order.Uint32(data[end:]) {
		return nil, "", errors.New("row checksum mismatch")
	}
	buf := bytes.NewBuffer(data[len(rowsHeader):end])
	count, err := readCount(buf, schema.MaxTables)
	if err != nil {
		return nil, "", err
	}
	marked := int(order.Uint16(buf.Next(2)))
	if marked > count {
		return nil, "", errors.New("invalid pending table")
	}
	var previous, pending string
	var definitions schema.Catalog
	set := make(rowSet)
	remaining := maxCells
	for i := range count {
		table, err := readTable(buf)
		if err != nil {
			return nil, "", err
		}
		if table.Name <= previous {
			return nil, "", errors.New("row tables out of order")
		}
		previous = table.Name
		if i+1 == marked {
			pending = table.Name
		}
		for j := range table.Columns {
			flag, err := buf.ReadByte()
			if err != nil || flag > 2 {
				return nil, "", errors.New("invalid column flag")
			}
			table.Columns[j].Nullable = flag == 1
			table.Columns[j].PrimaryKey = flag == 2
		}
		if err := definitions.Register(table); err != nil {
			return nil, "", err
		}
		if buf.Len() < 4 {
			return nil, "", io.ErrUnexpectedEOF
		}
		n := order.Uint32(buf.Next(4))
		cells := uint64(n) * uint64(len(table.Columns))
		if cells > uint64(remaining) || cells > uint64(buf.Len()) || n == 0 && !hasFlags(table) {
			return nil, "", errors.New("invalid row count")
		}
		remaining -= int(cells)
		g := &tableRows{table: table, values: make([][]any, int(n))}
		for j := range g.values {
			row := make([]any, len(table.Columns))
			for k, c := range table.Columns {
				v, err := readCell(buf, c.Type)
				if err != nil {
					return nil, "", fmt.Errorf("table %q row %d column %q: %w", table.Name, j+1, c.Name, err)
				}
				row[k] = v
			}
			g.values[j] = row
		}
		if err := g.validateAndIndex(); err != nil {
			return nil, "", err
		}
		set[table.Name] = g
	}
	if buf.Len() != 0 {
		return nil, "", errors.New("trailing bytes in row file")
	}
	return set, pending, nil
}

func readCell(buf *bytes.Buffer, typ schema.Type) (any, error) {
	present, err := buf.ReadByte()
	if err != nil {
		return nil, io.ErrUnexpectedEOF
	}
	if present == 0 {
		return nil, nil
	}
	if present != 1 {
		return nil, errors.New("invalid value marker")
	}
	switch typ {
	case schema.Int:
		if buf.Len() < 8 {
			return nil, io.ErrUnexpectedEOF
		}
		return int64(binary.LittleEndian.Uint64(buf.Next(8))), nil
	case schema.String:
		if buf.Len() < 4 {
			return nil, io.ErrUnexpectedEOF
		}
		n := binary.LittleEndian.Uint32(buf.Next(4))
		if uint64(n) > uint64(buf.Len()) {
			return nil, io.ErrUnexpectedEOF
		}
		return string(buf.Next(int(n))), nil
	default: // BOOL, type already validated by Register
		b, err := buf.ReadByte()
		if err != nil || b > 1 {
			return nil, errors.New("invalid BOOL")
		}
		return b == 1, nil
	}
}
