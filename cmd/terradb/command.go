package main

import (
	"errors"
	"fmt"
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
func execute(db *storage.DB, line string) (reply string, exit bool, err error) {
	command, args := cutWord(line)
	key, value := cutWord(args)
	switch strings.ToUpper(command) {
	case "SET":
		if value == "" {
			return "ERR usage: SET key value", false, nil
		}
		if err := db.Set(key, value); err != nil {
			if errors.Is(err, storage.ErrInvalidRecord) {
				return "ERR " + err.Error(), false, nil
			}
			return "", false, err
		}
		return "OK", false, nil
	case "GET":
		if key == "" || value != "" {
			return "ERR usage: GET key", false, nil
		}
		v, ok, err := db.Get(key)
		if err != nil {
			return "", false, err
		}
		if ok {
			return v, false, nil
		}
		return "NOT FOUND", false, nil
	case "DELETE":
		if key == "" || value != "" {
			return "ERR usage: DELETE key", false, nil
		}
		deleted, err := db.Delete(key)
		if err != nil {
			return "", false, err
		}
		if deleted {
			return "OK", false, nil
		}
		return "NOT FOUND", false, nil
	case "EXISTS":
		if key == "" || value != "" {
			return "ERR usage: EXISTS key", false, nil
		}
		return strconv.FormatBool(db.Exists(key)), false, nil
	case "KEYS":
		if args != "" {
			return "ERR usage: KEYS", false, nil
		}
		keys := db.Keys()
		if len(keys) == 0 {
			return "(empty)", false, nil
		}
		return strings.Join(keys, "\n"), false, nil
	case "COUNT":
		if args != "" {
			return "ERR usage: COUNT", false, nil
		}
		return strconv.Itoa(db.Count()), false, nil
	case "STATS":
		if args != "" {
			return "ERR usage: STATS", false, nil
		}
		stats, err := db.Stats()
		if err != nil {
			return "", false, err
		}
		return formatStats(stats), false, nil
	case "COMPACT":
		if args != "" {
			return "ERR usage: COMPACT", false, nil
		}
		if err := db.Compact(); err != nil {
			if errors.Is(err, storage.ErrInMemory) {
				return "ERR COMPACT requires a database file", false, nil
			}
			return "", false, err
		}
		return "OK", false, nil
	case "HELP":
		if args != "" {
			return "ERR usage: HELP", false, nil
		}
		return help, false, nil
	case "EXIT":
		if args != "" {
			return "ERR usage: EXIT", false, nil
		}
		return "", true, nil
	default:
		return "ERR unknown command. Try HELP", false, nil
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
