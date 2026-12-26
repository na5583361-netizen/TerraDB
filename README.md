# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a string key-value database built from scratch with the Go standard library. **Phase 4 (v0.4.0)** adds an in-memory [B+ tree](internal/bptree/tree.go) and the `RANGE` command. File-backed databases keep the byte offset of each live key’s latest record in the leaves and read values on demand.

## Try it

With Go 1.26.0 or later on Linux or Windows, run the following from the repository root. Choose an unused filename on a local file system that supports hard links.

```sh
go run ./cmd/terradb -db sensors.db
```

After `TerraDB v0.4.0` appears, enter these commands to check a range and compare the file before and after compaction.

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
| `HELP` | Command reference |
| `EXIT` | Ends the session, as does end of input (EOF) |

Enter one command per line. Command names are case-insensitive. Keys are case-sensitive and cannot contain whitespace. Keys and values support Japanese text. In `SET`, the first non-whitespace character after the key starts the value. Internal and trailing spaces are preserved. Quotes are literal. Missing values and invalid commands produce an `ERR` reply and leave the session open.

`RANGE` selects `start <= key <= end`. Neither bound needs to exist. Reversed bounds and ranges with no matches return `(empty)`. Like `KEYS`, it compares raw bytes lexicographically in Go string order, with case preserved and no normalization or numeric conversion. For example, `sensor:1`, `sensor:10`, `sensor:2` appear in that order. A single space separates each key from its value. Results stream one at a time, so a later read or output error can end the session after some rows have appeared.

Sizes are in bytes. The two compaction sizes reset to zero on restart. In memory-only mode, `STATS` reports the active key count and zeros for all other fields. `COMPACT` returns an error and the session stays open.

## How storage works

- **Writes and reads.** The [storage layer](internal/storage/db.go) appends each change and waits for `File.Sync` before updating the index and returning `OK`. A deletion appends a marker. For a live key, `GET` reads and validates the record at the indexed byte offset. `RANGE` finds the lower bound once, then follows linked leaves and performs the same record checks for each match. `KEYS` follows those links without sorting or reading values.
- **Restart.** TerraDB validates the file and rebuilds the index in record order, checking each record's CRC32. It leaves an existing empty, damaged or incompatible file unchanged if validation fails. [File format v1](docs/storage-format.md) is shared with Phases 2 and 3. The tree is rebuilt on open and never written to the file.
- **Compaction.** TerraDB scans the source in file order, copies only the latest `SET` for each live key into a temporary file in the same directory, then syncs and verifies it before replacing the original. The index switches to the new record locations.

## Limits and data safety

- Only one process can open a database at a time. Reserve the suffixes `-terradb.lock` and `-compact.bak` for TerraDB. Compaction requires space for the new file and uses a hard link to retain the original during replacement. After an interruption, reopen the same path with its backup in place. See the [recovery procedure](docs/storage-format.md#コンパクション中断時の復旧).
- Persistent keys are limited to 64 KiB and values to 16 MiB. The [CLI](cmd/terradb/main.go) accepts up to 17 MiB per line including line endings.
- A failed write or sync stops the session. An unacknowledged update may still be present. Preserve the database and any backup if a check fails. There is no automatic repair or guarantee against power loss.

## Development

Start with [AGENTS.md](AGENTS.md) and the [design](docs/architecture.md). The [Phase 4 handoff](docs/phase-04-handoff.md) records implementation steps, tests and compatibility checks with earlier versions.

Run `go test ./...` for tree invariants, randomized comparisons against a sorted map, storage, CLI, restart and failure tests. [CI](.github/workflows/ci.yml) checks file shrinkage, ranges and data across three CLI processes on Linux and Windows. The [Phase 4 walkthrough](docs/learning/phase-04.md) explains splits, deletion and the exact and range benchmarks in Japanese.

The [roadmap](docs/roadmap.md) covers schemas, SQL, transactions and crash recovery. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

[Architecture](docs/architecture.md) · [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
