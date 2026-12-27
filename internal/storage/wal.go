package storage

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
)

// Each generation contains exactly one image and one commit record.
// Publishing a synced generation by rename is the commit point.
const (
	walSuffix     = "-terradb.wal"
	walMagic      = "TDBW\x01"
	imageRecord   = "\x01\x01" // sequence, type
	commitRecord  = "\x02\x02"
	idSize        = 16
	walHeaderSize = len(walMagic) + idSize + len(imageRecord) + 4 + 2*sha256.Size
	walOverhead   = walHeaderSize + len(commitRecord) + idSize + sha256.Size
	maxWALSize    = maxRowsSize + walOverhead
)

func makeWAL(schema, before, after []byte) []byte {
	var id [idSize]byte
	rand.Read(id[:])
	buf := make([]byte, 0, len(after)+walOverhead)
	buf = append(buf, walMagic...)
	buf = append(buf, id[:]...)
	buf = append(buf, imageRecord...)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(after)))
	for _, data := range [][]byte{schema, before} {
		sum := sha256.Sum256(data)
		buf = append(buf, sum[:]...)
	}
	buf = append(buf, after...)
	buf = append(buf, commitRecord...)
	buf = append(buf, id[:]...)
	sum := sha256.Sum256(buf)
	return append(buf, sum[:]...)
}

// A short public file is corruption. Only unpublished temporary files
// can safely be ignored, even if they contain a complete commit trailer.
func parseWAL(buf, schema, current []byte) ([]byte, error) {
	if len(buf) < walOverhead || len(buf) > maxWALSize || !bytes.HasPrefix(buf, []byte(walMagic)) {
		return nil, errors.New("invalid WAL size, magic or version")
	}
	id := buf[len(walMagic) : len(walMagic)+idSize]
	body := buf[len(walMagic)+idSize:]
	n := len(buf) - walOverhead
	tail := buf[walHeaderSize+n:]
	if !bytes.HasPrefix(body, []byte(imageRecord)) || binary.LittleEndian.Uint32(body[2:]) != uint32(n) ||
		!bytes.HasPrefix(tail, []byte(commitRecord)) || !bytes.Equal(id, tail[2:2+idSize]) {
		return nil, errors.New("invalid WAL records")
	}
	sum := sha256.Sum256(buf[:len(buf)-sha256.Size])
	if !bytes.Equal(sum[:], tail[2+idSize:]) {
		return nil, errors.New("WAL checksum mismatch")
	}
	after := buf[walHeaderSize : walHeaderSize+n]
	catalog := sha256.Sum256(schema)
	base := sha256.Sum256(current)
	if !bytes.Equal(catalog[:], body[6:38]) || (!bytes.Equal(base[:], body[38:70]) && !bytes.Equal(current, after)) {
		return nil, errors.New("WAL does not match schema or row snapshot")
	}
	return after, nil
}

func (db *DB) commitRows(after []byte, publish func(string, string) error) error {
	if err := checkSnapshot(db.path+rowsSuffix, maxRowsSize, db.rowBytes); err != nil {
		return err
	}
	wal := makeWAL(encodeCatalog(db.catalog), db.rowBytes, after)
	if err := saveSnapshot(db.path+walSuffix, maxWALSize, nil, wal, publish); err != nil {
		return fmt.Errorf("publish WAL: %w", err)
	}
	return db.checkpoint(wal, db.rowBytes, after, os.Rename)
}

func (db *DB) checkpoint(wal, current, after []byte, replace func(string, string) error) error {
	path := db.path + rowsSuffix
	if !bytes.Equal(current, after) {
		if err := saveSnapshot(path, maxRowsSize, current, after, replace); err != nil {
			return fmt.Errorf("apply committed WAL: %w", err)
		}
	} else if err := syncParent(path); err != nil {
		return err
	}
	if err := checkSnapshot(path, maxRowsSize, after); err != nil {
		return err
	}
	if err := saveSnapshot(db.path+walSuffix, maxWALSize, wal, nil, nil); err != nil {
		return fmt.Errorf("retire committed WAL: %w", err)
	}
	db.rowBytes = after
	return nil
}

func (db *DB) replayWAL(wal []byte, replace func(string, string) error) error {
	after, err := parseWAL(wal, encodeCatalog(db.catalog), db.rowBytes)
	if err != nil {
		return err
	}
	// Row DML cannot add tables, remove constraints or alter column types.
	var groups rowSet
	if len(after) > 0 {
		var marker string
		groups, marker, err = decodeRows(after)
		if err != nil {
			return err
		}
		if marker != "" {
			return errors.New("DDL marker in WAL")
		}
	}
	for name, g := range groups {
		t, err := db.catalog.Lookup(name)
		if err != nil || !slices.Equal(t.Columns, g.table.Columns) {
			return fmt.Errorf("unexpected WAL table %q", name)
		}
	}
	for name, g := range db.rows {
		if hasFlags(g.table) && groups[name] == nil {
			return fmt.Errorf("missing constrained table %q", name)
		}
	}
	if err := db.checkpoint(wal, db.rowBytes, after, replace); err != nil {
		return err
	}
	db.rows = groups
	return nil
}
