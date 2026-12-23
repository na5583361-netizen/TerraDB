package main

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/na5583361-netizen/TerraDB/internal/kv"
)

const help = `SET key value   Add or replace a value
GET key         Read a value
DELETE key      Remove a key
EXISTS key      Check whether a key exists
KEYS            List keys in sorted order
COUNT           Count keys
HELP            Show this help
EXIT            End the session and discard all data`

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
func execute(db *kv.Store, line string) (reply string, exit bool) {
	command, args := cutWord(line)
	key, value := cutWord(args)
	switch strings.ToUpper(command) {
	case "":
		return "", false
	case "SET":
		if value == "" {
			return "ERR usage: SET key value", false
		}
		db.Set(key, value)
		return "OK", false
	case "GET":
		if key == "" || value != "" {
			return "ERR usage: GET key", false
		}
		if v, ok := db.Get(key); ok {
			return v, false
		}
		return "NOT FOUND", false
	case "DELETE":
		if key == "" || value != "" {
			return "ERR usage: DELETE key", false
		}
		if db.Delete(key) {
			return "OK", false
		}
		return "NOT FOUND", false
	case "EXISTS":
		if key == "" || value != "" {
			return "ERR usage: EXISTS key", false
		}
		return strconv.FormatBool(db.Exists(key)), false
	case "KEYS":
		if args != "" {
			return "ERR usage: KEYS", false
		}
		keys := db.Keys()
		if len(keys) == 0 {
			return "(empty)", false
		}
		return strings.Join(keys, "\n"), false
	case "COUNT":
		if args != "" {
			return "ERR usage: COUNT", false
		}
		return strconv.Itoa(db.Count()), false
	case "HELP":
		if args != "" {
			return "ERR usage: HELP", false
		}
		return help, false
	case "EXIT":
		if args != "" {
			return "ERR usage: EXIT", false
		}
		return "", true
	default:
		return "ERR unknown command. Try HELP", false
	}
}
