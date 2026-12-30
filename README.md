# eshu-collector-media-import

This collector turns local audio recordings into searchable transcript facts
for [Eshu](https://github.com/eshu-hq/eshu). It reads reviewed WAV files from
an artifact directory, transcribes them offline with a digest-pinned
whisper.cpp engine, withholds anything that sounds like a secret, and hands
the result to the Eshu host as `documentation_document` (1.0.0) and
`documentation_section` (1.1.0) facts.

It is a pure-Go binary (`CGO_ENABLED=0`). It opens no database and never
connects to Postgres or Neo4j. Transcription runs fully offline; the only
optional network use is OTLP trace export when `OTEL_EXPORTER_OTLP_ENDPOINT`
is set. Product documentation lives at
[docs.geteshu.com](https://docs.geteshu.com/).

## How a claim flows

```mermaid
flowchart LR
    host["Eshu host claim (stdin)"] --> stdio["collector --sdk-stdio"]
    stdio --> grant["componentgrant: manifest + producer grants"]
    grant --> preflight["preflight/media: metadata-only checks"]
    preflight --> engine["whispercpp: whisper-cli subprocess"]
    engine --> extract["media.Extract: redaction + section facts"]
    extract --> recheck["componentgrant: post-drain envelope recheck"]
    recheck --> result["collector.Result (stdout)"]
```

1. The host sends one claim on stdin. The collector validates its manifest
   and the live producer grants before it touches any media.
2. `internal/preflight/media` checks each artifact's size, format, and
   duration from metadata alone. Anything other than WAV is reported as
   unsupported, not decoded.
3. `internal/media/whispercpp` runs the pinned `whisper-cli` binary out of
   process with an empty environment and hard caps on input size, duration,
   wall time, and output size.
4. `internal/media` redacts sensitive segments, plus the segments around a
   spoken keyword such as "password", and builds the fact envelopes.
5. Every envelope is checked against the grants again, then one
   `collector.Result` is written to stdout.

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

## Sandbox

The engine does not sandbox itself. The caller must run the collector with no
network, a read-only root filesystem, all capabilities dropped,
`no-new-privileges`, a non-root user, and memory and PID caps.
`scripts/verify-media-transcript-sandbox.sh` proves that profile. See
[`internal/media/whispercpp/README.md`](internal/media/whispercpp/README.md)
for the full profile and pins.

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

- [Eshu documentation](https://docs.geteshu.com/) — product, collector
  integration, and deployment guides.
- [Telemetry reference](docs/reference/telemetry.md) — `eshu_dp_media_transcript_*`
  metrics, `media.transcript_*` spans, W3C trace context propagation, and
  canonical JSON stderr logging.
- [Contributing](CONTRIBUTING.md) — module boundaries, coding standards, and
  local CI verification.
- [Security policy](SECURITY.md) — how to report a vulnerability.
