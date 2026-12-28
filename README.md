# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a database built from scratch using the Go standard library. **Phase 12 (v0.12.0, development)** reduces the cost of listing keys in the Japanese web console. For the first 25 of 10,000 keys, the in-memory operation allocated 1,144 bytes per request in our benchmark, down from 164,984. This excludes HTTP and JSON response encoding. Browser tabs and TCP clients share one database with separate SQL sessions. The Web API, TCP v1 and file formats are unchanged.

[Measurements and reproduction](docs/performance.md) · [Release checklist](docs/release-checklist.md) · [Walkthrough](docs/learning/phase-12.md) (Japanese)

**Never open a database with a pending WAL in an older version.** Reopen with v0.12 first, verify the data and close cleanly. Keep all companion files together. The WAL covers SQL row changes only. OS crashes and power loss are outside the tested scope.

## Explore the database in a browser

[Load sample data](examples/web-demo/README.md) to try paginated keys, inventory transactions, missing readings and compaction in a separate database. The guide is in Japanese.

With Go 1.26.0 or later, run this from the repository root. The executable embeds the HTML, CSS and JavaScript. No Node.js, npm or CDN is required.

```sh
go run ./cmd/terradb -web -db :memory:
```

Open the printed address on the same machine (default `http://127.0.0.1:8088`). In **SQL エディター**, run each statement separately with Ctrl+Enter. Open **テーブル** and select `shelf` to inspect the schema and rows. The dashboard shows the row count. **Key-Value** and **ストレージ** manage keys and physical key-value records separately.

```sql
CREATE TABLE shelf (id INT PRIMARY KEY, qty INT NOT NULL);
INSERT INTO shelf VALUES (1, 8);
SELECT * FROM shelf;
```

- Stop with Ctrl+C. The in-memory DB disappears at shutdown. For persistence and TCP access, start **one** process with `go run ./cmd/terradb -server -web -db sample.db` using a fresh path. Connect with `-client` from a second terminal. Use `-web-addr 127.0.0.1:0` to choose a free HTTP port.
- **Use only on a trusted machine.** Both servers are loopback-only and have no login or TLS. Local programs can modify data. Do not forward the ports.
- SQL history stays in page memory. Idle web sessions expire after `-web-ttl 10m` by default, discarding uncommitted changes. A lost reply can follow a successful commit. Check the data before repeating any write. Only persistent SQL row changes use the WAL.
- The web API limits JSON requests to 1 MiB and responses to 4 MiB. SQL results show up to 100 rows. Use the table view to page through larger tables.

[Web guide](docs/web-guide.md) · [JSON API](docs/web-api.md) · [Two-tab walkthrough](docs/learning/phase-11.md) (Japanese)

## Try two processes

With Go 1.26.0 or later, open two terminals in the repository root. Start the server in the first terminal and wait for its listening address.

```sh
go run ./cmd/terradb -server -db :memory:
```

In the second terminal, open a client and enter commands such as `SET message Hello`, `GET message` and `EXIT`. You can also run the transaction example below through the client. Stop the server with Ctrl+C.

```sh
go run ./cmd/terradb -client
```

- Use a trusted machine. The default is `127.0.0.1:7432`. Both modes require a loopback IP. There is no authentication or encryption. Any local client can modify the data.
- Set `-addr 127.0.0.1:0` on the server for a free port, then pass the printed address to the client with `-addr`. Use `-db PATH` on the server for persistence. Without any mode flag the CLI still opens a local DB.
- `-client -exec 'COUNT'` sends one command. A quoted argument can contain multiline SQL. Keep a transaction on one connection. Scripts stop on rejection. Interactive clients can correct errors. Disconnecting discards pending changes.
- The server accepts 64 clients. Each request is limited to 1 MiB and each response to 4 MiB. The default `-timeout 2m` covers each server read or write, and client dialing and round trips. **If a reply is lost, check the outcome before retrying.** The client does not resend updates.
- [Operating guide](docs/tcp-guide.md) · [Protocol v1](docs/tcp-protocol.md) · [Two-client walkthrough](docs/learning/phase-10.md) (Japanese)

## Try a transaction

From the repository root, start a temporary database with Go 1.26.0 or later.

```sh
go run ./cmd/terradb -db :memory:
```

```sql
CREATE TABLE stock (id INT PRIMARY KEY, n INT NOT NULL);
INSERT INTO stock VALUES (1, 10);
BEGIN;
UPDATE stock SET n=7 WHERE id=1;
SELECT n FROM stock WHERE id=1;
ROLLBACK;
SELECT n FROM stock WHERE id=1;
BEGIN;
UPDATE stock SET n=8 WHERE id=1;
INSERT INTO stock VALUES (2, 2);
COMMIT;
SELECT * FROM stock ORDER BY id;
```

The first query sees your pending value of 7. After `ROLLBACK` it reads 10. The second transaction commits both changes together, leaving rows `(1, 8)` and `(2, 2)`. Use an unused file such as `-db stock.db` to check the result after restarting.

- Outside `BEGIN`, each successful change commits automatically. Within a transaction, `OK 1` reports a staged change. `EXIT`, EOF and session shutdown discard unfinished work.
- A syntax error, constraint violation or second `BEGIN` leaves earlier changes pending. Correct the statement or run `ROLLBACK`. A later `COMMIT` will include all successful statements.
- A transaction can change rows in several existing tables. While a writer holds the database, TerraDB rejects other writers, `CREATE TABLE`, `DROP TABLE`, `DEFINE`, `SET`, `DELETE key` and `COMPACT`. Key reads, `SELECT` and `EXPLAIN` are available.
- In one process, separate SQL sessions can share a DB. Each reader sees committed data at the start of its statement. Only the writer sees its pending rows. The file lock still prevents a second CLI from opening the same database.
- A storage error during commit ends the transaction and stops writes. **Reopen and check the rows before retrying.** A replacement may have completed before a sync or reply failure. A synced redo image is published before replacing rows. Opening the DB replays a pending [WAL](docs/wal-format.md). See the [guarantees and limitations](docs/architecture.md#acid-の保証範囲).

## Run SQL and reopen the database

On Linux or Windows with Go 1.26.0 or later, run this command from the repository root. Choose an unused path for the example.

```sh
go run ./cmd/terradb -db users.db
```

When `TerraDB v0.12.0` appears, enter the following statements.

```sql
CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    age INTEGER
);

INSERT INTO users VALUES (1, 'Takuya', 20);
INSERT INTO users VALUES (2, 'Alice', 22);

SELECT * FROM users;
SELECT name FROM users WHERE age >= 21;

UPDATE users SET age = 21 WHERE id = 1;

DELETE FROM users WHERE id = 2;

SELECT * FROM users;
```

The first query returns both users. The age filter selects Alice. The update and deletion each report `OK 1`, and the last query returns one row.

```text
id | name   | age
---+--------+----
1  | Takuya | 21
(1 row)
```

Enter `EXIT`, run the same startup command again, then try these commands.

```text
EXPLAIN SELECT name FROM users WHERE age >= 21 ORDER BY name LIMIT 10;
EXPLAIN SELECT * FROM users WHERE id = 1;
SELECT * FROM users WHERE id = 1;
EXIT
```

The first plan starts with `TableScan(users)`. It tests the rows, sorts the matches and applies the limit. The second starts with `PrimaryKeyLookup(users.id)`. The B+ tree finds the candidate by key and the executor checks the condition. The final `SELECT` still returns Takuya, age 21.

## SQL rules

- Enter one statement per line with one optional trailing `;`. To split a `CREATE TABLE` across lines, end its first line with `(` or `,` as above. Keep each column and type together. Quote a column name such as `"get"` if it could start a CLI command.
- SQL keywords ignore ASCII case. Names follow the schema rules below. Double quotes allow reserved names such as `"from"`. Use single quotes for strings and double an embedded quote, as in `'King''s Cross'`.
- `CREATE TABLE` accepts `INTEGER` (`INT`), `TEXT` (`STRING`) and `BOOLEAN` (`BOOL`). Integers are signed decimal `int64` values. Booleans are `TRUE` and `FALSE`. One column can be a unique, non-null `PRIMARY KEY`. Other columns allow `NULL` unless declared `NOT NULL`.
- `INSERT` accepts one row. Supply all values in declaration order or give a column list. Omitted columns in the latter case receive `NULL`. The executor rejects missing required values, duplicate keys and type mismatches without changing the table.
- `WHERE` compares a column and a literal with `=`, `!=`, `<>`, `<`, `<=`, `>` or `>=`. Comparisons involving `NULL` yield unknown, even `age = NULL`. Use `IS NULL` or `IS NOT NULL`. Only true conditions match. `AND` binds more tightly than `OR`, and parentheses group expressions.
- `SELECT` accepts `WHERE`, `ORDER BY` and `LIMIT` in that order. Sort by multiple columns with `ASC` (default) or `DESC`. Ascending order puts `NULL` first, compares strings by bytes and places `FALSE` before `TRUE`. Ties retain insertion order. `LIMIT 0` returns just the header, separator and count.
- **`UPDATE` and `DELETE FROM` require `WHERE`.** `DELETE key` still removes one key, even when the key is `FROM`. Use the optional `SQL` prefix to force SQL parsing. `DROP TABLE` removes the definition and all its rows. A key with the same name is independent.
- Joins, subqueries, aggregates, arithmetic expressions, comments, multiple statements per command and savepoints are unsupported. See the [grammar and limits](docs/sql-grammar.md) and [Japanese walkthrough](docs/learning/phase-07.md).

## Inspect SQL without executing it

Start a separate temporary session.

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

The session continues after the error. `TABLES` returns `(empty)` and `COUNT` returns `0`. `LEX` and `PARSE` work without consulting the catalog. `PARSE` can show the abstract syntax tree (AST) for an unknown table. `EXPLAIN` checks names and types against the catalog and displays a plan without running the statement.

Lists have up to 256 items. Conditions allow 256 comparisons or null tests in total and 32 nested parentheses. `LEX` displays up to 20,000 tokens plus `EOF`. See the [parser walkthrough](docs/learning/phase-06.md).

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
- Type names ignore ASCII case. In `VALIDATE`, supply all values in declaration order, separated by whitespace. Use double-quoted UTF-8 strings with Go escapes (including `""`), signed 64-bit decimal integers (optional `+` or `-`, leading zeros allowed), and lowercase `true` or `false`. `DEFINE` creates non-nullable columns. `VALIDATE` does not accept `NULL`. You can use SQL on these same tables. There are no implicit type conversions.

## Try range queries and compaction

Choose an unused filename on a local file system that supports hard links.

```sh
go run ./cmd/terradb -db sensors.db
```

After `TerraDB v0.12.0` appears, enter these commands to check a range and compare the file before and after compaction.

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
| `DESCRIBE table` | One `name:TYPE` per line in declaration order, with `PRIMARY KEY` or `NULL` where applicable |
| `VALIDATE table value [value ...]` | `OK` for a matching row, otherwise `ERR`. Does not store rows |
| `LEX sql` | SQL tokens with one-based line and column numbers |
| `PARSE sql` | JSON syntax tree for a single statement, or a position and error message |
| `BEGIN` | Reserve the single writer and start a transaction on SQL rows |
| `COMMIT` | Publish all pending row changes together and return `OK` on success |
| `ROLLBACK` | Discard all pending changes and release the writer |
| `CREATE TABLE`, `DROP TABLE` | `OK` after creating or dropping the table |
| `INSERT`, `UPDATE`, `DELETE FROM` | `OK` and the number of inserted or matched rows |
| `SELECT` | Column names, rows and a count. Text such as `"NULL"` or `""` is quoted to distinguish it from `NULL` |
| `EXPLAIN sql` | Execution plan for a `SELECT`, `UPDATE` or `DELETE` |
| `HELP` | Command reference |
| `EXIT` | Ends the session, as does end of input (EOF) |

In the CLI, key-value commands take one line each. Command names are case-insensitive. Keys are case-sensitive and cannot contain whitespace. Keys and values support Japanese text. In `SET`, the first non-whitespace character after the key starts the value. Internal and trailing spaces are preserved. Quotes are literal in `SET`. Missing values and invalid commands produce an `ERR` reply and leave the session open.

`RANGE` selects `start <= key <= end`. Neither bound needs to exist. Reversed bounds and ranges with no matches return `(empty)`. Like `KEYS`, it compares raw bytes lexicographically in Go string order, with case preserved and no normalization or numeric conversion. For example, `sensor:1`, `sensor:10`, `sensor:2` appear in that order. A single space separates each key from its value. In the local CLI, results stream one at a time, so a later read or output error can end the session after some rows have appeared.

Sizes are in bytes. The two compaction sizes reset to zero on restart. In memory-only mode, `STATS` reports the active key count and zeros for all other fields. `COMPACT` returns an error and the session stays open.

## How storage works

- **Key-value writes and reads.** The [storage layer](internal/storage/db.go) appends each change and waits for `File.Sync` before updating the index and returning `OK`. A deletion appends a marker. For a live key, `GET` reads and validates the record at the indexed byte offset. `RANGE` finds the lower bound once, then follows linked leaves and performs the same record checks for each match. `KEYS` follows those links without sorting or reading values. The web console copies only the requested page. Substring searches still scan the specified range to count all matches.
- **Restart.** TerraDB validates the file and rebuilds the index in record order, checking each record's CRC32. It leaves an existing empty, damaged or incompatible file unchanged if validation fails. [File format v1](docs/storage-format.md) is shared with Phases 2–7. The tree is rebuilt on open and never written to the file.
- **Compaction.** TerraDB scans the source in file order, copies only the latest `SET` for each live key into a temporary file in the same directory, then syncs and verifies it before replacing the original. The index switches to the new record locations.
- **SQL rows.** `PATH-schema` stores names and types in the Phase 5 format. The optional `PATH-rows` snapshot contains rows, primary key declarations and nullability. A commit with row changes saves one complete snapshot, removing it when no row groups remain. On startup, TerraDB checks its CRC32 and definitions and rebuilds the primary key indexes. `KEYS`, `RANGE`, `COUNT`, `STATS` and `COMPACT` cover key-value data only.

## Limits and data safety

- **Close the database and back up `PATH`, `PATH-schema`, `PATH-rows` and `PATH-terradb.wal` together, including every file that exists.** A lost `PATH-rows` file is indistinguishable from a legacy database with no SQL rows. Versions before v0.7.0 cannot see the rows or their extended constraints. Reserve `-schema`, `-rows` and their `-*.tmp` files for TerraDB.
- SQL rows are held in memory. Both modes limit a database to 1,048,576 cells and a 64 MiB encoded row snapshot. Large reads and updates can require additional memory.
- Only one process can open a database at a time. Reserve the suffixes `-terradb.lock` and `-compact.bak` for TerraDB. Compaction requires space for the new file and uses a hard link to retain the original during replacement. After an interruption, reopen the same path with its backup in place. See the [recovery procedure](docs/storage-format.md#コンパクション中断時の復旧).
- Persistent keys are limited to 64 KiB and values to 16 MiB. The [CLI](cmd/terradb/main.go) accepts up to 17 MiB per line including line endings. The assembled `CREATE TABLE` statement also has a 17 MiB limit.
- A failed write or sync stops the session. An unacknowledged update may still be present. Preserve the database and any backup if a check fails. There is no automatic repair or guarantee against power loss.

## Development

Start with [AGENTS.md](AGENTS.md), the [design](docs/architecture.md) and the [Phase 12 handoff](docs/phase-12-handoff.md). The [Japanese transaction walkthrough](docs/learning/phase-08.md) explains isolation, locks and ACID with a two-row example. The [Phase 4 walkthrough](docs/learning/phase-04.md) explains the B+ tree and benchmarks.

Run `go test ./...` for SQL, schema, tree, storage, CLI, TCP, HTTP and failure tests. [CI](.github/workflows/ci.yml) checks Linux and Windows, including separate CLI processes for restarts, range queries, compaction, schema validation, SQL execution and transaction boundaries. Linux also runs `go test -race -count=1 ./...`.

See the [roadmap](docs/roadmap.md) for the remaining phases. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

[Architecture](docs/architecture.md) · [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
