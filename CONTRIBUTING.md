# Contributing to eshu-collector-media-import

## Prerequisites

- Go matching the exact version declared in `go.mod` (`1.26.12`).
- Docker (only required for the sandbox and seed-image proof scripts).

## Module Boundaries

This repository is a standalone pure-Go (`CGO_ENABLED=0`) collector
satellite:

- Zero imports of `github.com/eshu-hq/eshu` or any subpackage.
- Zero `replace` directives in `go.mod`.
- All `github.com/eshu-hq/eshu-*` module pins must be GA semver releases
  (`vMAJOR.MINOR.PATCH`).
- Zero database driver imports (Postgres, Neo4j, SQLite, `database/sql/driver`).
- At most 40 non-test `.go` files per directory and at most 500 lines per
  `.go` file (enforced by `depguard_test.go`).

## Code Standards

- Every `.go` file starts with the MIT SPDX header:
  ```go
  // SPDX-License-Identifier: MIT
  // Copyright (c) 2025-2026 eshu-hq
  ```
- Format with `gofumpt` (enforced via `golangci-lint`).
- Zero `//nolint` directives.
- Every Go package must have both `doc.go` and `README.md`. Update them
  when a package contract changes.
- Bug fixes start with a failing regression test.
- Telemetry signals (`eshu_dp_media_transcript_*` metrics,
  `media.transcript_*` spans, canonical JSON logs on `stderr`) must use
  closed-set allowlists, explicit histogram bucket boundaries in seconds or
  bytes, and never echo raw file paths, transcript text, speaker names, or
  credentials. See [docs/reference/telemetry.md](docs/reference/telemetry.md).

## Verification

Run the full local parity suite before pushing:

```bash
make pre-push
make race
go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -n 1
```

CI also enforces `gosec`, `govulncheck`, a 75% coverage floor, apk floors
(`scripts/verify-apk-floors.sh`), the sandbox proof
(`scripts/verify-media-transcript-sandbox.sh`), and seed-image build checks.
