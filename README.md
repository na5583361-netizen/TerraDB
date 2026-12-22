# TerraDB

[日本語](README.ja.md) · [Architecture](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Changelog](CHANGELOG.md)

TerraDB is a learning project that builds a database engine from scratch in Go. It follows a record from an in-memory key-value store to on-disk storage, indexed queries and crash recovery. Each phase pairs working code with tests and Japanese notes on how it works.

**Phase 0 — CLI and development setup.** The CLI prints a startup message and exits. It does not yet store data or accept queries. The only dependency is the Go standard library.

## Run it

With Go 1.26.0 or later, run this command from the repository root on Linux or Windows.

```sh
go run ./cmd/terradb
```

```text
TerraDB dev
```

## What to review

- [CLI](cmd/terradb/main.go) — `main` handles process exit and diagnostics. The small `run` function accepts an `io.Writer` so the same code can write to a terminal or a test buffer.
- [Tests](cmd/terradb/main_test.go) — One test checks the exact output, including the newline. A second test forces a write failure and checks that the caller receives the error.
- [CI](.github/workflows/ci.yml) — GitHub Actions is configured to check formatting, run static analysis and tests, build the project and start the CLI on Linux and Windows.

## Development path

| Planned phases | Engineering question |
| --- | --- |
| 1–4 · Storage | How do updates survive a restart, and how can a B+ tree speed up lookups? |
| 5–7 · Queries | How does SQL become operations on typed rows? |
| 8–9 · Transactions | Which changes should survive a crash, and how can a write-ahead log recover them? |
| 10–12 · Tools and evaluation | How can clients access the engine, and how can we measure its performance? |

The plan is to implement storage, indexing and SQL processing directly in Go. A potential future use is metadata management for TerraDrive, a separate cloud storage project.

See the [Phase 0 walkthrough](docs/learning/phase-00.md) and [contribution guide](CONTRIBUTING.md) for local checks and design notes in Japanese.

## License

[MIT](LICENSE)
