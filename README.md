# eshu-collector-media-import

Standalone media-import transcription satellite for
[Eshu](https://github.com/eshu-hq/eshu). It drains reviewed local audio
artifacts through a pinned whisper.cpp backend and emits
`documentation_document` (1.0.0) and `documentation_section` (1.1.0)
transcript facts over `collector-sdk/v1alpha1` stdio. It builds pure-Go
(`CGO_ENABLED=0`), opens no database, and never connects to Postgres or
Neo4j.

## Modes

| Invocation | Behavior |
| --- | --- |
| `collector --version` (also `-version`, `version`) | Print the build version. |
| `collector seed --dest <dir> --image-ref <repo@sha256:...>` | Materialize the seed payload (caller binary, stamped `manifest.yaml`, pinned engine under `engine/`). |
| `collector --sdk-stdio` | Serve one host claim from stdin; write one SDK result to stdout. Grant denial acks terminal `grant_denied`. |

Any other invocation exits nonzero with a usage error naming those modes.

## Grant gate

Emission requires live core-issued producer grants in
`$ESHU_COMPONENT_HOME/registry.json` (read-only; see
`internal/componentgrant`). Missing, unreadable, or corrupt registry state
denies fail-closed. The manifest is validated before drain and every
envelope is re-checked after drain under one time snapshot.

## Layout

- `cmd/collector-media-import` — satellite binary (seed + stdio adapters).
- `internal/media` + `internal/media/whispercpp` — transcript extraction
  and the pinned whisper.cpp engine.
- `internal/preflight/media` — metadata-only media preflight.
- `internal/docfacts` — documentation payloads, stable IDs, SDK encoding.
- `internal/componentgrant` — manifest + producer-grant validation.
- `internal/textutil` — small shared text helpers.
- `docs/reference/telemetry.md` — OpenTelemetry metrics, spans, W3C trace
  propagation, byte-budget fallback, and canonical stderr logging reference.
- `Dockerfile` — seed image (whisper + model + pure-Go caller).
- `docker/satellites/transcription/Dockerfile` — transcription runtime image.
- `specs/satellite-pins/` — per-arch engine/library/model pins.

## Development

Requires Go 1.26.12:

```bash
make pre-push
make race
bash scripts/verify-media-transcript-sandbox.sh   # docker proof
bash scripts/verify-apk-floors.sh --dockerfile Dockerfile
```

## Documentation

- [Telemetry reference](docs/reference/telemetry.md) — `eshu_dp_media_transcript_*`
  metrics, `media.transcript_*` spans, W3C trace context propagation, and
  canonical JSON stderr logging.
- [Contributing](CONTRIBUTING.md) — module boundaries, coding standards, and
  local CI verification.
- Collector integration and deployment guides live in the
  [Eshu documentation](https://github.com/eshu-hq/eshu/tree/main/docs/public).
