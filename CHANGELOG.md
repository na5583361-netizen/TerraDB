# Changelog

## Unreleased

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
