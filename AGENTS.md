# eshu-collector-media-import Agent Rules

Standalone pure-Go (`CGO_ENABLED=0`) media-import transcription satellite
for Eshu. It drains reviewed local audio artifacts through a digest-pinned
`whisper.cpp` subprocess and speaks `collector-sdk/v1alpha1` over
`--sdk-stdio` (plus `seed` and `--version` modes). It opens no database and
never connects to Postgres or Neo4j.

## Hard Invariants

- Stay pure-Go (`CGO_ENABLED=0` for builds). Never import
  `github.com/eshu-hq/eshu/...`, database drivers, or add `replace`
  directives to `go.mod`. Pin only GA semver (`vX.Y.Z`) `eshu-hq/eshu-*`
  releases.
- Keep every `.go` file `<= 500` lines and every directory `<= 40` non-test
  `.go` files (`depguard_test.go` enforces both).
- Every `.go` file must carry the MIT SPDX header
  (`// SPDX-License-Identifier: MIT` / `// Copyright (c) 2025-2026 eshu-hq`).
- Zero `//nolint` directives. Never weaken coverage floors (CI floor is 75%)
  or skip boundary/security checks.
- Every Go package must keep `doc.go` and `README.md` current when its
  contract changes.

## Telemetry and Safety Rules (`--sdk-stdio`)

- `stdout` carries strictly one JSON `collector.Result`; canonical JSON logs
  go to `stderr` only via `sdkotel.BootstrapCollector` (`rt.Logger`).
- Never echo raw file paths, artifact directories, media URLs, OTLP
  endpoint credentials, hostile `protocol_version` values, engine stderr,
  transcript text, or speaker PII in logs, errors, metric labels, or span
  attributes.
- All metric labels and span attributes must pass through explicit
  closed-set allowlists. All duration/size histograms must declare explicit
  bucket boundaries (`metric.WithExplicitBucketBoundaries`).
- Always pass `context.WithoutCancel(ctx)` to `rt.CollectTelemetry` and
  `rt.Shutdown`, and enforce the stdout result byte cap after attaching
  `Result.Telemetry` (dropping telemetry with a bounded `WARN` so facts
  survive).
- See `docs/reference/telemetry.md` for the full telemetry contract.

## Verification Before Handoff

Run before committing or pushing:

```bash
make pre-push
make race
go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -n 1
```
