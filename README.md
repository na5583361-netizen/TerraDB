# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a database engine built from scratch in Go as a learning project. **Phase 1 (v0.1.0)** implements an in-memory string key-value store and a command-line interface using only the Go standard library.

Each session starts empty. **All data is lost when the process exits.** Persistence and SQL are planned for later phases.

## Try it

From the repository root on Linux or Windows, use Go 1.26.0 or later.

```sh
go run ./cmd/terradb
```

After `TerraDB v0.1.0` appears, paste these commands. Updating the same sensor twice leaves one key.

```text
SET sensor:1 23.5 C
SET sensor:1 24.0 C
GET sensor:1
COUNT
EXIT
```

Expected replies

```text
OK
OK
24.0 C
1
```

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

## How it works

- [Store](internal/kv/store.go) keeps a private `map[string]string`. It distinguishes missing keys from empty strings and sorts keys only when listing them.
- [CLI](cmd/terradb/main.go) reads lines and writes replies. The [command handler](cmd/terradb/command.go) validates arguments before changing the store.
- [Store tests](internal/kv/store_test.go) and [CLI tests](cmd/terradb/main_test.go) run with `go test ./...`. [GitHub Actions](.github/workflows/ci.yml) also checks formatting, static analysis, builds and a CLI session on Linux and Windows.

The [roadmap](docs/roadmap.md) covers binary storage, B+ trees, SQL, transactions and crash recovery. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

The [Phase 1 walkthrough](docs/learning/phase-01.md) and [contribution guide](CONTRIBUTING.md) are available in Japanese.

## License

[MIT](LICENSE)
