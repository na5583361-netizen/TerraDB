package storage

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"slices"
	"strings"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

// Fixed bytes for DEFINE t x:INT, including the CRC32 of the first 18 bytes.
const (
	goldenSchemaHeader = "TDBS\x01\x00"
	goldenTable        = "\x01t\x01\x00\x01x\x03INT"
	goldenSchema       = goldenSchemaHeader + "\x01\x00" + goldenTable + "\xd6\xe9\x98\x05"
)

func intTable(name string) schema.Table {
	return schema.Table{Name: name, Columns: []schema.Column{{Name: "x", Type: schema.Int}}}
}

func TestSchemaFormat(t *testing.T) {
	var c schema.Catalog
	if err := c.Register(intTable("t")); err != nil {
		t.Fatal(err)
	}
	if data := encodeCatalog(c); string(data) != goldenSchema {
		t.Fatalf("unexpected schema bytes: %x", data)
	}
	got, err := decodeCatalog([]byte(goldenSchema))
	if err != nil {
		t.Fatal(err)
	}
	table, err := got.Lookup("t")
	if err != nil || table.Name != "t" || !slices.Equal(table.Columns, intTable("t").Columns) {
		t.Fatalf("decoded table = %+v, %v", table, err)
	}
	for n := range len(goldenSchema) {
		if _, err := decodeCatalog([]byte(goldenSchema[:n])); err == nil {
			t.Fatalf("accepted truncation at byte %d", n)
		}
		bad := []byte(goldenSchema)
		bad[n] ^= 1
		if _, err := decodeCatalog(bad); err == nil {
			t.Fatalf("accepted corruption at byte %d", n)
		}
	}
}

// A valid checksum is insufficient: check counts, every field and the exact end.
func TestSchemaRejectsMalformedPayloads(t *testing.T) {
	reject := func(payload string) {
		t.Helper()
		buf := []byte(goldenSchemaHeader + payload)
		buf = binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf))
		if c, err := decodeCatalog(buf); err == nil || c.Len() != 0 {
			t.Errorf("accepted all or part of %x: %v", buf, err)
		}
	}
	for i := range len(goldenTable) {
		reject("\x01\x00" + goldenTable[:i])
	}
	for _, payload := range []string{
		"\x00\x00", "\x01\x01", "\x01\x00" + goldenTable + "!",
		"\x01\x00\x01t\x00\x00", "\x01\x00\x01t\xff\xff",
		"\x01\x00\x01t\x01\x00\x01x\x03BAD",
		"\x01\x00\x01t\x02\x00\x01x\x03INT\x01x\x04BOOL",
		"\x01\x00\x01\xff\x01\x00\x01x\x03INT",
		"\x02\x00" + goldenTable + goldenTable,
		"\x02\x00" + goldenTable + strings.Replace(goldenTable, "t", "a", 1),
	} {
		reject(payload)
	}
}

func TestLargestSchemaSnapshot(t *testing.T) {
	var c schema.Catalog
	cols := make([]schema.Column, schema.MaxColumns)
	for i := range cols {
		cols[i] = schema.Column{Name: fmt.Sprintf("c%0*d", schema.MaxNameBytes-1, i), Type: schema.String}
	}
	for i := range schema.MaxTables {
		name := fmt.Sprintf("t%0*d", schema.MaxNameBytes-1, i)
		if err := c.Register(schema.Table{Name: name, Columns: cols}); err != nil {
			t.Fatal(err)
		}
	}
	data := encodeCatalog(c)
	if len(data) != maxSchemaSize {
		t.Fatalf("size = %d, want %d", len(data), maxSchemaSize)
	}
	got, err := decodeCatalog(data)
	if err != nil || !slices.Equal(got.Names(), c.Names()) {
		t.Fatalf("largest snapshot: %d tables, %v", got.Len(), err)
	}
}
