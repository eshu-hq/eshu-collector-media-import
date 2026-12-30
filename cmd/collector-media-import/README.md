# Collector Media Import

## Purpose

Satellite binary for media-import transcription. It serves only
`--version`, `seed`, and `--sdk-stdio` (see `doc.go`); any other invocation
exits nonzero with a usage error. There is no direct-Postgres drain: the
host commits what `--sdk-stdio` acks after grant checks pass.

## Ownership boundary

This binary owns explicit-artifact transcript drains for one host claim:
list the activation artifact directory, extract each file through the
pinned whisper.cpp backend, project envelopes onto the SDK wire shape,
ack. It does not own discovery, scheduling, persistence, or graph
projection. A missing engine pin is a startup error, never a fallback.
Only the `qa` tier enables injection; no production caller beyond the QA
tier is claimed. Only WAV reaches the engine; other formats drain as
skipped observations.

## Exported surface

Package `main`; nothing is imported by other packages.

- `Config`, `loadMediaImportConfig` — startup configuration.
- `dirSource`, `newDirSource` — `Source` adapter: one generation per
  distinct artifact, identity from content SHA-256.
- `drainOnce` — commit loop over the source into a `Committer`.
- `buildEngine` — pinned backend verification.
- `runSeed`, `runSeedCommand` — `collector seed` dispatch.
- `serveStdioClaim`, `runSDKStdioCommand`, `captureCommitter`,
  `ackResult` — `--sdk-stdio` grant-checked claim adapter.

## Satellite seed

Repo-root `manifest.yaml` is the component package
(`dev.eshu.collector.media_import` 0.1.0, `collector-sdk/v1alpha1`,
emitted families `documentation_document` 1.0.0 plus
`documentation_section` 1.1.0), embedded via root `EmbeddedManifest`.
Repo-root `Dockerfile` rebuilds the pinned whisper/model stages and adds
the pure-Go caller at `/usr/local/bin/collector` (with `/collector` and
`/usr/local/bin/eshu-collector-media-import` symlinks) plus
`/manifest.yaml`.

`collector seed --dest <dir> --image-ref <repo@sha256:...>` materializes
the payload (binary as `collector`, stamped manifest, verified engine
payload under `engine/`, `pin-manifest.yaml`, `lib-path`) and fails
closed — removing the destination — on any non-digest or foreign-repo
reference, missing platform slot, or copy/digest failure.

## Dependencies

- `internal/media` — extraction and redaction.
- `internal/media/whispercpp` — the only engine backend (pinned digests).
- `internal/preflight/media` — metadata-only preflight (transitive).
- `runtimecontract/scope`, `runtimecontract/buildinfo`,
  `runtimecontract/telemetrycontract`, `eshu-sdk/collector` (`componentgrant`),
  `eshu-sdk/factschema/docfacts`, `eshu-sdk/otel` — SDK contracts,
  manifest + producer-grant gate, documentation payloads and stable IDs, and
  OpenTelemetry collector bootstrap.

## Configuration

| Variable | Required when enabled | Role |
| --- | --- | --- |
| `ESHU_MEDIA_IMPORT_ENABLED` | — | Case-insensitive `true` opts in. |
| `ESHU_MEDIA_IMPORT_TIER` | yes | Must be exactly `qa`. |
| `ESHU_MEDIA_IMPORT_ARTIFACT_DIR` | yes | Absolute artifact directory. |
| `ESHU_MEDIA_IMPORT_WHISPER_BINARY_PATH` | yes | Absolute whisper-cli path. |
| `ESHU_MEDIA_IMPORT_WHISPER_BINARY_SHA256` | yes | Pinned binary digest. |
| `ESHU_MEDIA_IMPORT_WHISPER_MODEL_PATH` | yes | Absolute model path. |
| `ESHU_MEDIA_IMPORT_WHISPER_MODEL_SHA256` | yes | Pinned model digest. |
| `ESHU_MEDIA_IMPORT_WHISPER_ENGINE_VERSION` | yes | Reviewed engine version. |
| `ESHU_MEDIA_IMPORT_SCOPE_PREFIX` | no | Default `media-import-transcript`. |
| `ESHU_MEDIA_IMPORT_SOURCE_SYSTEM` | no | Default `media_import`. |
| `ESHU_MEDIA_IMPORT_MAX_ARTIFACTS` | no | Default 1024, must stay positive. |
| `ESHU_COMPONENT_HOME` | stdio | Registry home holding producer grants. |

## Telemetry

`--sdk-stdio` bootstraps OpenTelemetry via `sdkotel.BootstrapCollector`:

- Extracts host W3C trace context from `Request.TraceContext` with
  `TRACEPARENT`/`TRACESTATE` env fallback.
- Emits `media.transcript_claim`, `media.transcript_extract`, and
  `media.transcript_engine.run` spans (with `codes.Error` on failure paths
  and grant denials).
- Records `eshu_dp_media_transcript_*` claim, extraction, and engine
  counters plus explicit-bucket seconds histograms, relayed in
  `collector.Result.Telemetry` (dropped with a bounded canonical `WARN` if
  attaching telemetry would exceed the 4 MiB stdout byte budget).
- Emits canonical JSON logs on `stderr` only and never logs raw file paths,
  OTLP credentials, hostile `protocol_version` values, or transcript text.

See `docs/reference/telemetry.md` for the full metric, span, and redaction
contract.

## Gotchas / invariants

- One generation per distinct content hash; re-runs are idempotent.
- Symlinks, directories, devices, oversize files, and over-cap entries
  are skipped and counted, never committed.
- A file rewritten between scan and drain fails the run.
- Artifact file names persist in `Title`/`artifact_name`; use inert names.
- Grant denial acks terminal `grant_denied` with zero facts; any other
  failure exits nonzero with no ack.
