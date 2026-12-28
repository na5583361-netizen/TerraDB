# Changelog

## Unreleased

### Phase 12 — Performance and release preparation (v0.12.0)

- The web console now reads a page of keys and the exact matching count under one read lock. Unfiltered pages use the B+ tree count and skip whole leaves. Filters still scan the requested range. CLI `KEYS`, TCP v1, Web API fields and on-disk formats are unchanged.
- Added [benchmarks and measurements](docs/performance.md) covering key pages, response encoding, table pages, SQL and index lookups. See the [Japanese walkthrough](docs/learning/phase-12.md).
- Added a standalone binary test for embedded Web assets and recovery from a backup with a committed WAL. See the [release checklist](docs/release-checklist.md) and [verification notes](docs/phase-12-handoff.md).

### Phase 11 — Web administration (v0.11.0)

- Added a loopback-only `-web` server with an embedded Japanese dashboard, paged table browser, SQL editor, key-value editor and storage controls. Use `-server -web` to share a single database with TCP clients.
- Added a [JSON API](docs/web-api.md) that preserves 64-bit integers, nulls and whitespace. Each tab has an expiring session. A single writer still covers all sessions. Unfinished transactions roll back on session close, expiry or shutdown.
- Validate the host, origin, session token, JSON and size limits. Require confirmation for destructive operations. A missing response can still mean a committed change. The console does not retry writes automatically.
- Kept the CLI, TCP v1, on-disk formats and WAL recovery scope. See the [guide](docs/web-guide.md), [Japanese lesson](docs/learning/phase-11.md) and [verification notes](docs/phase-11-handoff.md).

### Phase 10 — TCP server and client (v0.10.0)

- Added loopback-only `-server` and `-client` modes, a single-command `-exec` option and a [versioned TCP protocol](docs/tcp-protocol.md) for multiline SQL and key-value commands. The default mode remains the local CLI.
- Share one DB across sessions with concurrent reads and one writer. Discard unfinished work on disconnect, timeout or shutdown. Bound connections and message sizes. Never automatically retry a command after losing its reply.
- Kept Phase 9 WAL recovery and all disk formats. Added process, isolation, transport and failure tests. See the [operating guide](docs/tcp-guide.md), [Japanese lesson](docs/learning/phase-10.md) and [verification notes](docs/phase-10-handoff.md).

### Phase 9 — WAL recovery (v0.9.0)

- Publish one synced physical redo image per persistent SQL row transaction. Verify and retire it after each checkpoint. Reopen under the path lock to recover interrupted commits.
- Preserve legacy file formats. Keep any `PATH-terradb.wal` with the database and recover with v0.9 before downgrading. See [recovery](docs/recovery.md) and the [Japanese lesson](docs/learning/phase-09.md).

### Phase 8 — SQL transactions (v0.8.0)

- Added `BEGIN`, `COMMIT` and `ROLLBACK` for row changes across existing tables. Each session sees its own writes, including primary key updates. A rejected statement preserves earlier changes. Closing a session discards pending work.
- Added a single writer per database and consistent statement reads in independent sessions. Concurrent writers, schema changes, key writes and compaction are rejected during a transaction. SQL row changes outside an explicit transaction commit automatically.
- Kept the v1 key log, schema and row formats. One commit saves a single row snapshot. A storage failure ends the transaction and blocks writes until reopen. Verify the result before retrying. Full crash recovery remains a Phase 9 goal.
- Added concurrency, constraint, rollback, restart and interrupted commit tests. CI runs the race detector on Linux. See the [Japanese lesson](docs/learning/phase-08.md), [ACID scope](docs/architecture.md#acid-の保証範囲) and [verification notes](docs/phase-08-handoff.md).

### Phase 7 — SQL execution engine (v0.7.0)

- Execute `CREATE TABLE`, `DROP TABLE`, `INSERT`, `SELECT`, `UPDATE` and `DELETE FROM` in the CLI. Results show column names, values and row counts. Existing key commands, `LEX` and `PARSE` retain their roles.
- Added type aliases, a single-column `PRIMARY KEY`, `NOT NULL` and nullable SQL values. Name and type checks precede execution. Updates and deletions require a `WHERE` clause. Duplicate primary keys and invalid changes leave all rows intact.
- Added `EXPLAIN` for reads, updates and deletions. Mandatory primary key equalities use a B+ tree. Other predicates use a table scan. `SELECT` can sort by several columns and limit results before projection.
- Preserved the v1 log and Phase 5 schema format. The new `PATH-rows` snapshot stores rows and SQL constraints under the existing path lock. **Back up the closed database with both companion files when present.** See [storage and recovery](docs/storage-format.md), [SQL syntax](docs/sql-grammar.md), the [Japanese walkthrough](docs/learning/phase-07.md) and [verification notes](docs/phase-07-handoff.md).

### Phase 6 — SQL lexer, parser and abstract syntax trees (v0.6.0)

- Added `LEX` for token positions and original spelling, and `PARSE` for a single JSON syntax tree. The parser handles `CREATE TABLE`, `DROP TABLE`, `INSERT`, `SELECT`, `UPDATE` and `DELETE`, with typed literals, comparisons, `IS NULL`, `IS NOT NULL`, parentheses and `AND` / `OR` precedence. `SELECT` also supports multiple `ORDER BY` columns and a non-negative `LIMIT`.
- Report the first lexical or syntax error with its line and Unicode column. Reject trailing statements, invalid UTF-8 and out-of-range integers. Neither command accesses the catalog or changes keys, schema snapshots or v1 files.
- Added syntax tree, boundary, fuzz and CLI tests. CI exercises SQL inspection on Linux and Windows. See the [grammar](docs/sql-grammar.md), [Japanese walkthrough](docs/learning/phase-06.md) and [verification notes](docs/phase-06-handoff.md).

### Phase 5 — Table schemas and row validation (v0.5.0)

- Added `DEFINE`, `TABLES`, `DESCRIBE` and `VALIDATE` in file and memory modes. Tables retain column order and support UTF-8 strings, signed 64-bit integers and booleans. Validation checks a complete row without storing it or coercing values.
- Added an independent, versioned `PATH-schema` snapshot with a whole-file CRC32. A successful definition replaces the verified snapshot under the existing path lock. Keep this file with the database when moving or backing it up. Existing v1 logs, user keys, ranges, statistics and compaction remain independent of table metadata.
- Added tests for invalid input, exact file bytes, corruption, failed writes, interrupted replacement and restarts. CI now exercises the new commands across processes on Linux and Windows. See the [Japanese walkthrough](docs/learning/phase-05.md) and [handoff](docs/phase-05-handoff.md).

### Phase 4 — B+ tree index and range queries (v0.4.0)

- Implemented an in-memory B+ tree using the Go standard library. Linked leaves support ordered scans. Inserts split full nodes and deletions redistribute or merge nodes, including root changes.
- Added `RANGE start end` in both storage modes. It streams live key-value pairs in Go byte-string order, includes both bounds and returns `(empty)` for reversed or empty ranges. `KEYS` no longer needs a sort.
- Switched startup and compaction to rebuilding the offset tree from validated v1 records. `GET` and `RANGE` share record validation. The Phase 2 and 3 file format and recovery protocol are unchanged.
- Added invariant checks, randomized reference tests, compaction and restart tests, and [benchmarks](internal/bptree/benchmark_test.go) for linear scans, Go maps and B+ trees. See the [Japanese walkthrough](docs/learning/phase-04.md) for diagrams and measured results.

### Phase 3 — Compaction and storage statistics (v0.3.0)

- Replaced the file-backed value map with an index of byte offsets. `GET` now reads the requested record, checks its CRC32 and verifies that the key matches. The Phase 2 file format remains unchanged.
- Added `COMPACT` to retain the latest record for each live key. TerraDB syncs and verifies a temporary file before replacement and keeps a hard link to the original during the switch. Startup checks for interrupted replacements.
- Added `STATS` for active keys, physical and obsolete records, file size and sizes before and after the last successful compaction in this session. In `-db :memory:` mode only the active key count varies and `COMPACT` returns an error.
- Extended tests and CI to cover compaction, file shrinkage and data across restarts. Added a [Japanese walkthrough](docs/learning/phase-03.md) and [development handoff](docs/phase-03-handoff.md).

### Phase 2 — Persistent key-value store (v0.2.0)

- The CLI now opens `terradb.db` in the working directory by default. Choose a path with `-db PATH` or use `-db :memory:` for a temporary Phase 1 session.
- Added an append-only binary format with a versioned header, length checks, per-record CRC32 and deletion markers. Startup reconstructs the current state in write order.
- File-backed changes return `OK` after append and file sync. An I/O failure stops the session. An existing empty, damaged or incompatible file is rejected without rewriting it.
- Added an exclusive file lock, restart and I/O failure tests, a format specification and a Japanese walkthrough with byte dumps. CLI input is limited to 17 MiB per line including line endings.

### Phase 1 — In-memory key-value store (v0.1.0)

- Added a session-local string store with overwrite, lookup, deletion, existence checks, sorted key listing and counting.
- Extended the CLI to accept `SET`, `GET`, `DELETE`, `EXISTS`, `KEYS`, `COUNT`, `HELP` and `EXIT`. It now reads commands until `EXIT` or EOF. Closing the session discards its data.
- Added tests for Japanese text, whitespace, long lines, missing keys, invalid commands and I/O failures. CI now runs a write and read through the built-in CLI.
- Updated the design and roadmap and added a Japanese walkthrough of Go maps and hash tables.

### Phase 0 — Development setup

- Initialized the Go module and added a CLI that prints `TerraDB dev` and exits.
- Added tests for the exact startup message and write error propagation.
- Configured GitHub Actions for formatting checks, vet, tests, builds and CLI startup on Linux and Windows.
- Added English and Japanese project overviews, architecture and roadmap documents, a Japanese Phase 0 walkthrough and contribution guidelines for developers and Codex.
