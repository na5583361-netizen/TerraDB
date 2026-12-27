package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/na5583361-netizen/TerraDB/internal/schema"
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
DEFINE table name:TYPE [name:TYPE ...]
                Register a new table (STRING, INT, BOOL)
TABLES          List tables in sorted order
DESCRIBE table  List columns, marking PRIMARY KEY and nullable columns
VALIDATE table value [value ...]
                Check a row without storing it
                Use "quoted strings" with Go escapes, decimal int64, true or false
LEX sql         List SQL tokens with line and column numbers
PARSE sql       Show one SQL statement as a JSON syntax tree without executing it
SQL statement   Execute one statement (the SQL prefix is optional)
                CREATE TABLE, DROP TABLE, INSERT, SELECT, UPDATE, DELETE FROM
                SELECT supports WHERE, ORDER BY and LIMIT
                UPDATE and DELETE FROM require WHERE
                INSERT, UPDATE and DELETE FROM return OK and the affected row count
EXPLAIN sql     Show a SELECT, UPDATE or DELETE plan without executing it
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
	schemaReply := func(text string, err error) (bool, error) {
		if errors.Is(err, schema.ErrInvalid) {
			return reply("ERR " + err.Error())
		}
		if err != nil {
			return false, err
		}
		return reply(text)
	}
	command, args := cutWord(line)
	key, value := cutWord(args)
	command = strings.ToUpper(command)
	switch command {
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
		// A single argument is always a key, including the key FROM.
		if value != "" && firstSQLToken(args) == "FROM" {
			return false, executeSQL(db, line, out)
		}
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
	case "DEFINE":
		if key == "" || value == "" {
			return reply("ERR usage: DEFINE table name:TYPE [name:TYPE ...]")
		}
		cols, err := parseColumns(value)
		if err != nil {
			return reply("ERR " + err.Error())
		}
		return schemaReply("OK", db.DefineTable(schema.Table{Name: key, Columns: cols}))
	case "TABLES":
		if args != "" {
			return reply("ERR usage: TABLES")
		}
		names := db.Tables()
		if len(names) == 0 {
			return reply("(empty)")
		}
		return reply(strings.Join(names, "\n"))
	case "DESCRIBE":
		if key == "" || value != "" {
			return reply("ERR usage: DESCRIBE table")
		}
		table, err := db.DescribeTable(key)
		if err != nil {
			return schemaReply("", err)
		}
		lines := make([]string, len(table.Columns))
		for i, col := range table.Columns {
			lines[i] = col.Name + ":" + string(col.Type)
			if col.PrimaryKey {
				lines[i] += " PRIMARY KEY"
			} else if col.Nullable {
				lines[i] += " NULL"
			}
		}
		return reply(strings.Join(lines, "\n"))
	case "VALIDATE":
		if key == "" || value == "" {
			return reply("ERR usage: VALIDATE table value [value ...]")
		}
		values, err := parseValues(value)
		if err != nil {
			return reply("ERR " + err.Error())
		}
		return schemaReply("OK", db.ValidateRow(key, values))
	case "LEX", "PARSE":
		return false, inspectSQL(command, args, out)
	case "SQL":
		return false, executeSQL(db, args, out)
	case "EXPLAIN":
		return false, executeSQL(db, line, out)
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
		// SQL does not need a space before punctuation, as in SELECT*.
		switch firstSQLToken(line) {
		case "CREATE", "DROP", "INSERT", "SELECT", "UPDATE":
			return false, executeSQL(db, line, out)
		}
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
