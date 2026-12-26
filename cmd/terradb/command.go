package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/na5583361-netizen/TerraDB/internal/storage"
)

const help = `SET key value   Add or replace a value
GET key         Read a value
DELETE key      Remove a key
EXISTS key      Check whether a key exists
KEYS            List keys in sorted order
RANGE start end List key value pairs in byte order, both bounds inclusive
COUNT           Count keys
STATS           Show key, record and file statistics
COMPACT         Rewrite the database file with only current values
HELP            Show this help
EXIT            End the session`

// cutWord consumes one token and its separators, leaving the rest of a SET value intact.
func cutWord(s string) (word, rest string) {
	s = strings.TrimLeftFunc(s, unicode.IsSpace)
	i := strings.IndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimLeftFunc(s[i:], unicode.IsSpace)
}

// Command errors are replies, so the next line can still be processed.
func execute(db *storage.DB, line string, out io.Writer) (exit bool, err error) {
	reply := func(text string) (bool, error) {
		_, err := fmt.Fprintln(out, text)
		return false, err
	}
	command, args := cutWord(line)
	key, value := cutWord(args)
	switch strings.ToUpper(command) {
	case "SET":
		if value == "" {
			return reply("ERR usage: SET key value")
		}
		if err := db.Set(key, value); err != nil {
			if errors.Is(err, storage.ErrInvalidRecord) {
				return reply("ERR " + err.Error())
			}
			return false, err
		}
		return reply("OK")
	case "GET":
		if key == "" || value != "" {
			return reply("ERR usage: GET key")
		}
		v, ok, err := db.Get(key)
		if err != nil {
			return false, err
		}
		if ok {
			return reply(v)
		}
		return reply("NOT FOUND")
	case "DELETE":
		if key == "" || value != "" {
			return reply("ERR usage: DELETE key")
		}
		deleted, err := db.Delete(key)
		if err != nil {
			return false, err
		}
		if deleted {
			return reply("OK")
		}
		return reply("NOT FOUND")
	case "EXISTS":
		if key == "" || value != "" {
			return reply("ERR usage: EXISTS key")
		}
		return reply(strconv.FormatBool(db.Exists(key)))
	case "KEYS":
		if args != "" {
			return reply("ERR usage: KEYS")
		}
		keys := db.Keys()
		if len(keys) == 0 {
			return reply("(empty)")
		}
		return reply(strings.Join(keys, "\n"))
	case "RANGE":
		end, extra := cutWord(value)
		if key == "" || end == "" || extra != "" {
			return reply("ERR usage: RANGE start end")
		}
		// Stream results so even a wide range needs only one value at a time.
		empty := true
		err := db.Range(key, end, func(k, v string) error {
			empty = false
			_, err := fmt.Fprintln(out, k, v)
			return err
		})
		if err != nil {
			return false, err
		}
		if empty {
			return reply("(empty)")
		}
		return false, nil
	case "COUNT":
		if args != "" {
			return reply("ERR usage: COUNT")
		}
		return reply(strconv.Itoa(db.Count()))
	case "STATS":
		if args != "" {
			return reply("ERR usage: STATS")
		}
		stats, err := db.Stats()
		if err != nil {
			return false, err
		}
		return reply(formatStats(stats))
	case "COMPACT":
		if args != "" {
			return reply("ERR usage: COMPACT")
		}
		if err := db.Compact(); err != nil {
			if errors.Is(err, storage.ErrInMemory) {
				return reply("ERR COMPACT requires a database file")
			}
			return false, err
		}
		return reply("OK")
	case "HELP":
		if args != "" {
			return reply("ERR usage: HELP")
		}
		return reply(help)
	case "EXIT":
		if args != "" {
			return reply("ERR usage: EXIT")
		}
		return true, nil
	default:
		return reply("ERR unknown command. Try HELP")
	}
}

func formatStats(s storage.Stats) string {
	return fmt.Sprintf(`Active keys: %d
Total records: %d
File size (bytes): %d
Obsolete records: %d
Before compaction (bytes): %d
After compaction (bytes): %d`,
		s.ActiveKeys, s.TotalRecords, s.FileSize, s.ObsoleteRecords, s.BeforeBytes, s.AfterBytes)
}
