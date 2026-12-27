# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a string key-value database built from scratch with the Go standard library. **Phase 6 (v0.6.0)** adds a SQL lexer, parser and abstract syntax tree (AST). SQL execution is planned for Phase 7. The existing key-value commands, B+ tree, table schemas and file formats are unchanged.

## Inspect SQL without executing it

With Go 1.26.0 or later on Linux or Windows, start a temporary session from the repository root.

```sh
go run ./cmd/terradb -db :memory:
```

```text
LEX SeLeCt * FROM readings;
PARSE SELECT * FROM readings;
PARSE SELECT site, FROM readings;
PARSE CREATE TABLE readings (site STRING, temp INT, active BOOL);
PARSE INSERT INTO readings VALUES ('King''s Cross', -2, TRUE);
PARSE UPDATE readings SET active = FALSE WHERE temp < 0;
PARSE SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
PARSE DELETE FROM readings WHERE active = FALSE;
PARSE DROP TABLE readings;
TABLES
COUNT
EXIT
```

`LEX` prints the line, column, token kind and original spelling through `EOF`. `PARSE` returns a single line of JSON. The first two `PARSE` inputs show how a trailing comma changes the result.

```text
{"kind":"SELECT","ast":{"table":"readings","columns":["*"]}}
ERR sql at line 1, column 14: expected identifier, got FROM
```

The session continues after the error. `TABLES` returns `(empty)` and `COUNT` returns `0`. `LEX` and `PARSE` work without consulting the catalog or storing data. Keep the `PARSE` prefix when trying SQL. Plain `DELETE key` still deletes a key.

- Use one statement per line with one optional trailing `;`. Keywords ignore ASCII case. Names follow the schema rules below. Double quotes allow a reserved name such as `"from"`. Single quotes delimit SQL strings and `''` escapes a quote. Integers are signed decimal `int64` values. Booleans are `TRUE` and `FALSE`.
- `WHERE` supports comparisons between a column and a literal using `=`, `!=`, `<>`, `<`, `<=`, `>` or `>=`. Use `IS NULL` or `IS NOT NULL` to test a column. Parentheses group conditions. `AND` binds more tightly than `OR`.
- `SELECT` accepts optional `WHERE`, `ORDER BY` and `LIMIT` clauses in that order. Each sort column can specify `ASC` (default) or `DESC`. The limit is a non-negative decimal count. `LIMIT 0` is distinct from omitting the clause.
- Lists have up to 256 items. Conditions allow 256 comparisons or null tests in total and 32 nested parentheses. `LEX` displays up to 20,000 tokens plus `EOF`.
- [Grammar and limits](docs/sql-grammar.md) · [Japanese walkthrough](docs/learning/phase-06.md). The parser accepts unknown tables and columns. Joins, subqueries, comments, standalone `NULL` literals and multiple statements are unsupported.

## Define a table and check a row

In a new temporary session, enter the following commands.

```text
DEFINE readings site:STRING temp:INT active:BOOL
TABLES
DESCRIBE readings
VALIDATE readings "Tokyo Station" 22 true
VALIDATE readings "Tokyo Station" "22" true
COUNT
EXIT
```

`TABLES` lists `readings`. `DESCRIBE` prints `site:STRING`, `temp:INT` and `active:BOOL` on separate lines. The first row passes with `OK`. The second returns `ERR schema: column "temp" expects INT`. `VALIDATE` only checks the row, so `COUNT` still returns `0`. To keep definitions across restarts, use a fresh path such as `-db readings.db`. On reopening, run `DESCRIBE readings` again.

- Table and column names start with a Unicode letter or `_`. Later characters may also be decimal digits or combining marks. Names are case-sensitive, with no Unicode normalization. Each name is at most 255 UTF-8 bytes. Each database accepts up to 256 tables, each with 1–256 uniquely named columns. Defining the same table twice is an error.
- Type names ignore ASCII case. In `VALIDATE`, supply all values in declaration order, separated by whitespace. Use double-quoted UTF-8 strings with Go escapes (including `""`), signed 64-bit decimal integers (optional `+` or `-`, leading zeros allowed), and lowercase `true` or `false`. There are no implicit conversions, defaults or nulls. Rejected input leaves definitions and keys unchanged.

## Try range queries and compaction

Choose an unused filename on a local file system that supports hard links.

```sh
go run ./cmd/terradb -db sensors.db
```

After `TerraDB v0.6.0` appears, enter these commands to check a range and compare the file before and after compaction.

```text
SET sensor:1 23.5 C
SET sensor:1 24.0 C
SET sensor:2 19.0 C
RANGE sensor:1 sensor:2
DELETE sensor:2
STATS
COMPACT
STATS
EXIT
```

The range returns `sensor:1 24.0 C` and `sensor:2 19.0 C` on separate lines. Both `STATS` reports show one active key. The first shows four records, three of them obsolete. After `COMPACT`, the file is smaller and contains one record. Run the same command again and check that the latest reading survived and the deleted sensor stayed deleted.

```text
GET sensor:1
GET sensor:2
RANGE sensor:1 sensor:2
EXIT
```

The replies are `24.0 C`, `NOT FOUND` and `sensor:1 24.0 C`.

| Startup option | Storage |
| --- | --- |
| No flags | `terradb.db` in the current working directory |
| `-db PATH` | A local file in an existing directory, created if missing |
| `-db :memory:` | A temporary B+ tree holding values directly. All data disappears on exit |

## Commands

| Command | Response |
| --- | --- |
| `SET key value` | `OK` after inserting or replacing the value |
| `GET key` | The value, or `NOT FOUND` |
| `DELETE key` | `OK` if deleted, otherwise `NOT FOUND` |
| `EXISTS key` | `true` or `false` |
| `KEYS` | One key per line in Go string order, or `(empty)` |
| `RANGE start end` | One `key value` line per live key in ascending order, including both bounds, or `(empty)` |
| `COUNT` | Number of distinct keys |
| `STATS` | Active keys, total records, file size, obsolete records and sizes before and after the last successful compaction |
| `COMPACT` | Rewrites the file with one record per active key and returns `OK` |
| `DEFINE table name:TYPE [name:TYPE ...]` | Registers a new table and returns `OK` |
| `TABLES` | One table name per line in Go string order, or `(empty)` |
| `DESCRIBE table` | One `name:TYPE` per line in declaration order |
| `VALIDATE table value [value ...]` | `OK` for a matching row, otherwise `ERR`. Does not store rows |
| `LEX sql` | SQL tokens with one-based line and column numbers |
| `PARSE sql` | JSON syntax tree for a single statement, or a position and error message |
| `HELP` | Command reference |
| `EXIT` | Ends the session, as does end of input (EOF) |

Enter one command per line. Command names are case-insensitive. Keys are case-sensitive and cannot contain whitespace. Keys and values support Japanese text. In `SET`, the first non-whitespace character after the key starts the value. Internal and trailing spaces are preserved. Quotes are literal in `SET`. Missing values and invalid commands produce an `ERR` reply and leave the session open.

`RANGE` selects `start <= key <= end`. Neither bound needs to exist. Reversed bounds and ranges with no matches return `(empty)`. Like `KEYS`, it compares raw bytes lexicographically in Go string order, with case preserved and no normalization or numeric conversion. For example, `sensor:1`, `sensor:10`, `sensor:2` appear in that order. A single space separates each key from its value. Results stream one at a time, so a later read or output error can end the session after some rows have appeared.

Sizes are in bytes. The two compaction sizes reset to zero on restart. In memory-only mode, `STATS` reports the active key count and zeros for all other fields. `COMPACT` returns an error and the session stays open.

## How storage works

- **Writes and reads.** The [storage layer](internal/storage/db.go) appends each change and waits for `File.Sync` before updating the index and returning `OK`. A deletion appends a marker. For a live key, `GET` reads and validates the record at the indexed byte offset. `RANGE` finds the lower bound once, then follows linked leaves and performs the same record checks for each match. `KEYS` follows those links without sorting or reading values.
- **Restart.** TerraDB validates the file and rebuilds the index in record order, checking each record's CRC32. It leaves an existing empty, damaged or incompatible file unchanged if validation fails. [File format v1](docs/storage-format.md) is shared with Phases 2–5. The tree is rebuilt on open and never written to the file.
- **Compaction.** TerraDB scans the source in file order, copies only the latest `SET` for each live key into a temporary file in the same directory, then syncs and verifies it before replacing the original. The index switches to the new record locations.

## Limits and data safety

- **Back up both files together.** The first successful `DEFINE` creates a separate `PATH-schema` snapshot. Close the database before copying or moving the pair. With no snapshot, TerraDB assumes there are no definitions. A damaged snapshot stops startup. `COMPACT` and `STATS` only concern the key-value file. Reserve `-schema` and `-schema-*.tmp` for TerraDB.
- Only one process can open a database at a time. Reserve the suffixes `-terradb.lock` and `-compact.bak` for TerraDB. Compaction requires space for the new file and uses a hard link to retain the original during replacement. After an interruption, reopen the same path with its backup in place. See the [recovery procedure](docs/storage-format.md#コンパクション中断時の復旧).
- Persistent keys are limited to 64 KiB and values to 16 MiB. The [CLI](cmd/terradb/main.go) accepts up to 17 MiB per line including line endings.
- A failed write or sync stops the session. An unacknowledged update may still be present. Preserve the database and any backup if a check fails. There is no automatic repair or guarantee against power loss.

## Development

Start with [AGENTS.md](AGENTS.md), the [design](docs/architecture.md) and the [Phase 6 handoff](docs/phase-06-handoff.md). The [Japanese walkthrough](docs/learning/phase-05.md) traces row validation, storage and recovery. The [Phase 4 walkthrough](docs/learning/phase-04.md) explains the B+ tree and benchmarks.

Run `go test ./...` for SQL, schema, tree, storage, CLI and failure tests. [CI](.github/workflows/ci.yml) checks Linux and Windows, including separate CLI processes for restarts, range queries, compaction, schema validation and SQL inspection.

See the [roadmap](docs/roadmap.md) for the remaining phases. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

[Architecture](docs/architecture.md) · [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
