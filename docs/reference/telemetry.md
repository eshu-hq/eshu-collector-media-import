# Telemetry Reference

`eshu-collector-media-import` uses `github.com/eshu-hq/eshu-sdk/otel`
(`BootstrapCollector`) in `--sdk-stdio` mode to emit low-cardinality
OpenTelemetry metrics, W3C-parented spans, and canonical JSON logs on
`stderr`. `stdout` carries strictly one JSON `collector.Result` document.

## Bootstrap and Propagation

- **Service identity**: `service.name=eshu-collector-media-import`,
  `service.namespace=eshu`, `component=collector-media-import`,
  `runtime_role=collector`.
- **W3C Trace Context**: extracted from `Request.TraceContext`
  (`traceparent` / `tracestate`) when supplied, falling back to
  `TRACEPARENT` and `TRACESTATE` environment variables.
- **OTLP trace export**: optional; enabled only when
  `OTEL_EXPORTER_OTLP_ENDPOINT` is configured (`OTEL_EXPORTER_OTLP_PROTOCOL`
  accepts `grpc` or `http/protobuf`; `OTEL_EXPORTER_OTLP_INSECURE=true`
  disables TLS for bare `host:port`). Userinfo, query strings, and
  fragments are stripped from endpoint URLs before exporter setup, and
  malformed endpoints fail closed with a bounded reason code.
- **Cancel-safe flush**: both `CollectorRuntime.CollectTelemetry` and
  `CollectorRuntime.Shutdown` run under `context.WithoutCancel(ctx)` with a
  bounded shutdown timeout (`DefaultCollectorShutdownTimeout`, 500 ms), so a
  canceled claim still harvests metrics and flushes ended spans cleanly.
- **SDK silence**: `otel.SetErrorHandler` is set to a no-op and
  `otel.SetLogger` is set to `logr.Discard()` so OpenTelemetry internals
  never write unstructured diagnostics or endpoint URLs to `stderr`.

## Metrics (`eshu_dp_media_transcript_*`)

All metrics align with `spec.telemetry.metricsPrefix: eshu_dp_media_transcript_`
in `manifest.yaml`, are recorded via an in-process `sdkmetric.ManualReader`,
and are relayed back to the host in `collector.Result.Telemetry`.

### Claim Metrics

| Metric | Type | Unit | Closed Labels |
| --- | --- | --- | --- |
| `eshu_dp_media_transcript_claims_total` | Counter | `{claim}` | `outcome`: `completed`, `unchanged`, `grant_denied`, `failed` |
| `eshu_dp_media_transcript_claim_duration_seconds` | Histogram | `s` | `outcome`: `completed`, `unchanged`, `grant_denied`, `failed` |

Explicit `claim_duration_seconds` buckets (seconds):
`0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600`.

### Extraction and Engine Metrics (`internal/media/whispercpp`)

| Metric | Type | Unit | Closed Labels |
| --- | --- | --- | --- |
| `eshu_dp_media_transcript_engine_runs_total` | Counter | — | `outcome`: `completed`, `no_speech`, `timeout`, `canceled`, `resource_limit_exceeded`, `unsupported_format`, `malformed_media`, `malformed_output`, `engine_failed` |
| `eshu_dp_media_transcript_engine_duration_seconds` | Histogram | `s` | `outcome`: same closed set |
| `eshu_dp_media_transcript_engine_segments_total` | Counter | — | `kind`: `kept`, `non_speech_dropped` |
| `eshu_dp_media_transcript_extractions_total` | Counter | — | `status`: `completed`, `no_text`, `no_speech`, `skipped`, `failed` |
| `eshu_dp_media_transcript_redacted_segments_total` | Counter | — | none |

Explicit `engine_duration_seconds` buckets (seconds):
`0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600, 1200`.

## Post-Telemetry Byte Cap

The 4 MiB stdout result budget (`defaultMaxStdioResultBytes`) is enforced
**after** attaching `Result.Telemetry`. If attaching telemetry pushes the
encoded JSON result over budget, `Result.Telemetry` is dropped (`nil`) and a
bounded canonical `WARN` (`reason=telemetry_dropped_over_budget`) is logged
to `stderr` so collected facts still commit intact. If the facts-only result
still exceeds the budget, the invocation fails closed with zero bytes on
`stdout`.

## Spans (`media.transcript_*`)

| Span | Scope | Attributes | Error Status |
| --- | --- | --- | --- |
| `media.transcript_claim` | One `--sdk-stdio` host claim (parented to host W3C trace context) | `media.transcript.component`, `media.transcript.claim_outcome`, `media.transcript.generations`, `media.transcript.facts`, `media.transcript.failure_reason` (on error/denial) | `codes.Error` with closed failure reason on failure or `grant_denied` |
| `media.transcript_extract` | One `Engine.Extract` artifact extraction | `status`, `media.transcript.segment_count`, `media.transcript.redacted_segment_count`, `media.transcript.source_bytes` | `codes.Error` with closed failure class on error |
| `media.transcript_engine.run` | One `whisper-cli` subprocess run | `media.transcript.engine`, `media.transcript.engine_version`, `media.transcript.model_digest`, `media.transcript.format` (closed set), `media.transcript.outcome`, numeric byte/duration/RSS/segment counts | `codes.Error` with closed outcome on error (excluding `no_speech`) |

## Logging and Redaction Invariants

- All runtime logs in `--sdk-stdio` mode are canonical JSON emitted to
  `stderr` via `telemetrycontract.NewLoggerWithWriter` / `rt.Logger` and
  automatically carry `trace_id` and `span_id` when a span is active.
- No metric label, span attribute, log field, or error string may echo raw
  file paths, artifact directories, media URLs, OTLP endpoint credentials,
  hostile `protocol_version` strings, engine stderr, transcript text, or
  speaker PII.
- All label values and failure reasons pass through explicit closed-set
  `switch` allowlists.
