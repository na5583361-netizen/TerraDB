# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a database engine built from scratch in Go as a learning project. **Phase 2 (v0.2.0)** adds a persistent string key-value store using only the Go standard library. Updates are appended to a binary file. Reads use an in-memory map rebuilt at startup.

## Try it

With Go 1.26.0 or later on Linux or Windows, run the following from the repository root. Use a fresh file for this example.

```sh
go run ./cmd/terradb -db sensors.db
```

After `TerraDB v0.2.0` appears, enter these commands. Both writes return `OK`.

```text
SET sensor:1 23.5 C
SET sensor:1 24.0 C
EXIT
```

Run the same command again, then enter the next three lines. The replies are `24.0 C` and `1`. Updating a key replaces its value without adding another key.

```text
GET sensor:1
COUNT
EXIT
```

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
| `HELP` | Command reference |
| `EXIT` | Ends the session, as does end of input (EOF) |

Enter one command per line. Command names are case-insensitive. Keys are case-sensitive and cannot contain whitespace. Keys and values support Japanese text. In `SET`, the first non-whitespace character after the key starts the value. Internal and trailing spaces are preserved. Quotes are literal. Missing values and invalid commands produce an `ERR` reply and leave the session open.

## What survives a restart

- The [storage layer](internal/storage/db.go) appends a record and waits for `File.Sync` before updating the [in-memory index](internal/kv/store.go) and returning `OK`. Deletes append a marker. Old bytes remain on disk.
- Each file has one writer. On startup, TerraDB validates the [file format](docs/storage-format.md), checks every record's CRC32 and replays changes in order. An existing empty, damaged or incompatible file stops startup and is left unchanged.
- Persistent keys are limited to 64 KiB and values to 16 MiB. The [CLI](cmd/terradb/main.go) accepts up to 17 MiB per line including line endings.
- A failed write or sync stops the session. An unacknowledged update may still be present. Preserve the original file if a check fails. There is no automatic repair or guarantee against power loss.

## Development

Run `go test ./...` for the store, codec, restart and I/O failure tests. [CI](.github/workflows/ci.yml) also verifies a three-process CLI session on Linux and Windows. The [Phase 2 walkthrough](docs/learning/phase-02.md) includes a byte-by-byte example in Japanese.

The [roadmap](docs/roadmap.md) covers compaction, B+ trees, SQL, transactions and crash recovery. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

[Architecture](docs/architecture.md) · [Contributing](CONTRIBUTING.md)

## License

[MIT](LICENSE)
