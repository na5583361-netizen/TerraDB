# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a string key-value database built from scratch with the Go standard library. **Phase 3 (v0.3.0)** adds manual compaction and storage statistics. The in-memory index now tracks the location of each key's latest record. Values are read from disk on demand.

## Try it

With Go 1.26.0 or later on Linux or Windows, run the following from the repository root. Choose an unused filename on a local file system that supports hard links.

```sh
go run ./cmd/terradb -db sensors.db
```

After `TerraDB v0.3.0` appears, enter these commands to compare the file before and after compaction.

```text
SET sensor:1 23.5 C
SET sensor:1 24.0 C
SET sensor:2 19.0 C
DELETE sensor:2
STATS
COMPACT
STATS
EXIT
```

Both `STATS` reports show one active key. The first shows four records, three of them obsolete. After `COMPACT`, the file is smaller and contains one record. Run the same command again and check that the latest reading survived and the deleted sensor stayed deleted.

```text
GET sensor:1
GET sensor:2
EXIT
```

The replies are `24.0 C` and `NOT FOUND`.

| Startup option | Storage |
| --- | --- |
| No flags | `terradb.db` in the current working directory |
| `-db PATH` | A local file in an existing directory, created if missing |
| `-db :memory:` | Phase 1 behavior. All data disappears on exit |

## Commands

| Command | Response |
| --- | --- |
| `SET key value` | `OK` after inserting or replacing the value |
| `GET key` | The value, or `NOT FOUND` |
| `DELETE key` | `OK` if deleted, otherwise `NOT FOUND` |
| `EXISTS key` | `true` or `false` |
| `KEYS` | One key per line in Go string order, or `(empty)` |
| `COUNT` | Number of distinct keys |
| `STATS` | Active keys, total records, file size, obsolete records and sizes before and after the last successful compaction |
| `COMPACT` | Rewrites the file with one record per active key and returns `OK` |
| `HELP` | Command reference |
| `EXIT` | Ends the session, as does end of input (EOF) |

Enter one command per line. Command names are case-insensitive. Keys are case-sensitive and cannot contain whitespace. Keys and values support Japanese text. In `SET`, the first non-whitespace character after the key starts the value. Internal and trailing spaces are preserved. Quotes are literal. Missing values and invalid commands produce an `ERR` reply and leave the session open.

Sizes are in bytes. The two compaction sizes reset to zero on restart. In memory-only mode, `STATS` reports the active key count and zeros for all other fields. `COMPACT` returns an error and the session stays open.

## How storage works

- **Writes and reads.** The [storage layer](internal/storage/db.go) appends each change and waits for `File.Sync` before updating the index and returning `OK`. A deletion appends a marker. For a live key, `GET` reads and validates the record at the indexed byte offset. This saves memory at the cost of a file read per lookup.
- **Restart.** TerraDB validates the file and rebuilds the index in record order, checking each record's CRC32. It leaves an existing empty, damaged or incompatible file unchanged if validation fails. [File format v1](docs/storage-format.md) is unchanged from Phase 2.
- **Compaction.** TerraDB scans the source in file order, copies only the latest `SET` for each live key into a temporary file in the same directory, then syncs and verifies it before replacing the original. The index switches to the new record locations.

## Limits and data safety

- Only one process can open a database at a time. Reserve the suffixes `-terradb.lock` and `-compact.bak` for TerraDB. Compaction requires space for the new file and uses a hard link to retain the original during replacement. After an interruption, reopen the same path with its backup in place. See the [recovery procedure](docs/storage-format.md#コンパクション中断時の復旧).
- Persistent keys are limited to 64 KiB and values to 16 MiB. The [CLI](cmd/terradb/main.go) accepts up to 17 MiB per line including line endings.
- A failed write or sync stops the session. An unacknowledged update may still be present. Preserve the database and any backup if a check fails. There is no automatic repair or guarantee against power loss.

## Development

Start with [AGENTS.md](AGENTS.md) and the [Phase 3 handoff](docs/phase-03-handoff.md) for the tested revision, design decisions, recovery steps and remaining work.

Run `go test ./...` for storage, CLI, restart and failure tests. [CI](.github/workflows/ci.yml) checks file shrinkage and data across three CLI processes on Linux and Windows. The [Phase 3 walkthrough](docs/learning/phase-03.md) traces record offsets before and after compaction in Japanese.

The [roadmap](docs/roadmap.md) covers B+ trees, SQL, transactions and crash recovery. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

[Architecture](docs/architecture.md) · [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
