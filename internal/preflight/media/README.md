# Media Preflight

## Purpose

`internal/preflight/media` classifies audio and video documentation sources
before any transcript extractor reads audio samples, video frames, subtitles,
speaker labels, or transcript text. It gives future documentation collectors a
metadata-only guard for resource limits, malformed media, unsupported codecs,
no-audio markers, external references, sensitive-looking markers, and metadata
redaction.

## Ownership boundary

This package owns pure preflight classification for `.mp3`, `.wav`, `.m4a`,
`.ogg`, `.mp4`, `.mov`, `.webm`, and `.mkv` media sources. It reads bounded
source bytes only to decode safe WAV container metadata and classify warning
counts. It does not persist raw media bytes, transcript text, subtitle text,
speaker names, source names, local paths, private URLs, metadata values, audio
samples, or video frames.

It does not discover repositories, emit documentation facts, persist rows, write
graph state, expose API or MCP routes, add runtime knobs, run transcription,
execute codecs, trust subtitles, fetch network resources, create temporary
files, or enable hosted or repository ingestion. Transcription and fact
emission live in `internal/media` and `internal/media/whispercpp`; codec
expansion beyond WAV requires a dedicated dependency and security review.

## Exported surface

See `doc.go` for the godoc-rendered package contract.

- `Options` sets source-byte and duration budgets.
- `Result` reports format, safe/unsafe state, duration, audio stream count,
  bounded marker counts, and warning classes.
- `Warning` records a stable low-cardinality class and count.
- `Preflight` classifies one media source using an `io.ReaderAt`, source name,
  byte size, context, and options.
- Format constants cover MP3, WAV, M4A, Ogg, MP4, MOV, WebM, and MKV.
- Warning constants cover unsupported format, unsupported codec, malformed
  media, resource limits, timeout, transcript-no-speech, external references,
  sensitive value redaction, and metadata redaction.

## Dependencies

The package uses only the Go standard library. It decodes WAV metadata from
RIFF chunks and reports other supported media extensions as `unsupported_codec`
until a reviewed codec/container dependency exists. It does not use media
decoders, transcription libraries, model runtimes, temporary files, or network
access.

## Telemetry

None directly. This package has no runtime side effects and emits no facts,
metrics, spans, logs, status rows, or graph writes. Runtime signals for
extraction and engine runs are emitted by `internal/media/whispercpp` and
`cmd/collector-media-import`; see
[`docs/reference/telemetry.md`](../../../docs/reference/telemetry.md).

Performance check: `go test ./internal/preflight/media -count=1` proves
media preflight is bounded by source bytes, duration limits, and
metadata-only classification.

## Gotchas / invariants

- Preflight never stores media bytes, transcript text, subtitle text, speaker
  names, source names, local paths, private URLs, metadata values, audio
  samples, or video frames in `Result`.
- Non-WAV media extensions are recognized but classified as `unsupported_codec`
  until a reviewed parser/prober dependency exists.
- No-audio markers are metadata-only warnings. They are not proof that a later
  transcription engine heard no speech.
- Sensitive-looking or metadata-looking markers are counted only as warning
  classes. They are not returned as strings.
- A safe preflight result is not approval to ingest. It only means this guard
  did not find a disqualifying package-level issue.

## Related docs

- `internal/media/README.md`
- `internal/media/whispercpp/README.md`
