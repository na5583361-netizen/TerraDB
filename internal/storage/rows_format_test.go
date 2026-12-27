package storage

import (
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
)

// CREATE TABLE t (x INTEGER PRIMARY KEY); INSERT INTO t VALUES (-2);
const goldenRows = "TDBR\x01\x00\x01\x00\x00\x00" + goldenTable + "\x02\x01\x00\x00\x00" +
	"\x01\xfe\xff\xff\xff\xff\xff\xff\xff\x21\xda\xea\x1d"

func TestRowFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	withDB(t, path, func(db *DB) {
		if err := db.DefineTable(keyTable("t")); err != nil {
			t.Fatal(err)
		}
		if err := db.ReplaceRows("t", [][]any{{int64(-2)}}); err != nil {
			t.Fatal(err)
		}
	})
	checkFile(t, path, goldenHeader)
	checkFile(t, path+schemaSuffix, goldenSchema)
	checkFile(t, path+rowsSuffix, goldenRows)
	for i := range len(goldenRows) {
		bad := []byte(goldenRows)
		bad[i] ^= 1
		for _, data := range [][]byte{bad, bad[:i]} {
			if group, _, err := decodeRows(data); group != nil || err == nil {
				t.Fatalf("accepted damaged image %x", data)
			}
		}
	}
}

func TestRejectInvalidRowPayloads(t *testing.T) {
	// Independently construct malformed snapshots with a correct checksum.
	reject := func(payload string) {
		t.Helper()
		data := []byte(rowsHeader + payload)
		data = binary.LittleEndian.AppendUint32(data, crc32.ChecksumIEEE(data))
		if set, _, err := decodeRows(data); set != nil || err == nil {
			t.Fatalf("accepted %x", data)
		}
	}
	const one = "\x01\x00\x00\x00"
	const table = one + goldenTable
	const group = table + "\x02" + one
	const value = "\x01\x01\x00\x00\x00\x00\x00\x00\x00"
	raw := group + value
	for i := range len(raw) {
		reject(raw[:i])
	}
	for _, s := range []string{
		"\x00\x00\x00\x00", "\x01\x00\x02\x00" + raw[4:],
		table + "\x03" + one + value, table + "\x00\x00\x00\x00\x00", table + "\x02\xff\xff\xff\xff",
		group + "\x00", group + "\x02", raw + "!", table + "\x02\x02\x00\x00\x00" + value + value,
		"\x02\x00\x00\x00" + raw[4:] + raw[4:],
		one + "\x01t\x01\x00\x01x\x04BOOL\x00" + one + "\x01\x02",
		one + "\x01t\x01\x00\x01x\x06STRING\x00" + one + "\x01\xff\xff\xff\xff",
		one + "\x01t\x01\x00\x01x\x06STRING\x00" + one + "\x01" + one + "\xff",
	} {
		reject(s)
	}
}

func TestRowsCheckedBeforeLogCreationOrRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lost.db")
	putFile(t, path+rowsSuffix, goldenRows)
	checkRejected := func() {
		t.Helper()
		if db, err := Open(path); err == nil {
			db.Close()
			t.Fatal("opened mismatched files")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected primary: %v", err)
		}
		checkFile(t, path+rowsSuffix, goldenRows)
	}
	checkRejected() // rows without schema or log
	putFile(t, path+schemaSuffix, goldenSchema)
	checkRejected() // missing log
	putFile(t, path+backupSuffix, oldLog)
	var c schema.Catalog
	if err := c.Register(schema.Table{Name: "t", Columns: []schema.Column{{Name: "y", Type: schema.Int}}}); err != nil {
		t.Fatal(err)
	}
	putFile(t, path+schemaSuffix, string(encodeCatalog(c)))
	checkRejected() // different column, same type
	checkFile(t, path+backupSuffix, oldLog)
	putFile(t, path+schemaSuffix, goldenSchema)
	withDB(t, path, func(db *DB) { mustRows(t, db, "t", [][]any{{int64(-2)}}) })
}

func FuzzRowSnapshot(f *testing.F) {
	f.Add([]byte(goldenRows[:len(goldenRows)-4]))
	f.Add([]byte(rowsHeader))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxRowsSize-4 {
			return
		}
		raw := binary.LittleEndian.AppendUint32(data, crc32.ChecksumIEEE(data))
		set, marked, err := decodeRows(raw)
		if err == nil {
			if err := set.checkSize(); err != nil || string(encodeRows(set, marked)) != string(raw) {
				t.Fatalf("noncanonical image: %v", err)
			}
		} else if set != nil {
			t.Fatal("partial result")
		}
	})
}
