// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	sdkotel "github.com/eshu-hq/eshu-sdk/otel"
	"github.com/eshu-hq/eshu-sdk/runtimecontract/telemetrycontract"
	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/eshu-hq/eshu-collector-media-import/internal/media/whispercpp"
)

const (
	collectorServiceName   = "eshu-collector-media-import"
	collectorComponentName = "collector-media-import"
	collectorRuntimeRole   = "collector"

	// spanMediaTranscriptClaim brackets one --sdk-stdio claim lifecycle.
	spanMediaTranscriptClaim = "media.transcript_claim"

	// defaultMaxStdioResultBytes bounds one encoded SDK result written to
	// stdout, matching the 4 MiB default host stdout ceiling.
	defaultMaxStdioResultBytes int64 = 4 << 20

	claimOutcomeCompleted   = "completed"
	claimOutcomeUnchanged   = "unchanged"
	claimOutcomeGrantDenied = "grant_denied"
	claimOutcomeFailed      = "failed"

	claimReasonRequestInvalid    = "request_invalid"
	claimReasonConfigInvalid     = "config_invalid"
	claimReasonDisabled          = "disabled"
	claimReasonManifestInvalid   = "manifest_invalid"
	claimReasonGrantDenied       = "grant_denied"
	claimReasonSourceOpenFailed  = "source_open_failed"
	claimReasonDrainFailed       = "drain_failed"
	claimReasonCanceled          = "canceled"
	claimReasonDeadlineExceeded  = "deadline_exceeded"
	claimReasonResultInvalid     = "result_invalid"
	claimReasonResultOverBudget  = "result_over_budget"
	claimReasonEncodeFailed      = "encode_failed"
	claimReasonOTELBootstrap     = "otel_bootstrap_failed"
	claimReasonInstrumentsFailed = "instruments_init_failed"
	claimReasonOther             = "other"

	grantDenyActivation = "activation_grant_denied"
	grantDenyEmission   = "emission_grant_denied"
)

var (
	silenceOTELOnce sync.Once

	mediaTranscriptClaimBuckets = []float64{
		0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600,
	}
)

// silenceOTELGlobals installs a no-op OTEL error handler and discarding logr
// logger once so SDK internal errors never echo raw URLs, credentials, or
// transport diagnostics onto stderr.
func silenceOTELGlobals() {
	silenceOTELOnce.Do(func() {
		otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) {}))
		otel.SetLogger(logr.Discard())
	})
}

// stdioRuntimeOptions controls telemetry, logging, and budget behavior for
// one --sdk-stdio invocation. Zero values select production defaults.
type stdioRuntimeOptions struct {
	logWriter              io.Writer
	maxResultBytes         int64
	disableGlobalProviders bool
	spanProcessor          sdktrace.SpanProcessor
	shutdownTimeout        time.Duration
	afterDrain             func(context.Context)
}

// stdioTelemetry bundles the live OTEL meter, tracer, whispercpp instruments,
// and canonical JSON logger passed to the source opener.
type stdioTelemetry struct {
	meter       metric.Meter
	tracer      trace.Tracer
	instruments *whispercpp.Instruments
	logger      *slog.Logger
}

// claimInstruments holds claim-level OTEL instruments under the
// eshu_dp_media_transcript_ prefix declared in manifest.yaml.
type claimInstruments struct {
	claimsTotal   metric.Int64Counter
	claimDuration metric.Float64Histogram
}

func newClaimInstruments(meter metric.Meter) (*claimInstruments, error) {
	claimsTotal, err := meter.Int64Counter(
		"eshu_dp_media_transcript_claims_total",
		metric.WithDescription("Media transcript stdio claims by closed outcome: completed, unchanged, grant_denied, or failed"),
		metric.WithUnit("{claim}"),
	)
	if err != nil {
		return nil, fmt.Errorf("register claim counter: %w", err)
	}
	claimDuration, err := meter.Float64Histogram(
		"eshu_dp_media_transcript_claim_duration_seconds",
		metric.WithDescription("Wall-clock seconds for one media transcript stdio claim by closed outcome"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(mediaTranscriptClaimBuckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("register claim duration histogram: %w", err)
	}
	return &claimInstruments{
		claimsTotal:   claimsTotal,
		claimDuration: claimDuration,
	}, nil
}

func (c *claimInstruments) record(ctx context.Context, outcome string, elapsed time.Duration) {
	if c == nil {
		return
	}
	safeOutcome := closedClaimOutcome(outcome)
	attrs := metric.WithAttributes(attribute.String(whispercpp.MetricDimensionOutcome, safeOutcome))
	c.claimsTotal.Add(ctx, 1, attrs)
	c.claimDuration.Record(ctx, elapsed.Seconds(), attrs)
}

// fallbackStdioLogger returns a canonical JSON logger bound to writer (or
// os.Stderr) for pre-bootstrap warnings so stderr never falls back to Go's
// default text logger.
func fallbackStdioLogger(writer io.Writer) *slog.Logger {
	if writer == nil {
		writer = os.Stderr
	}
	b, err := telemetrycontract.NewBootstrap(collectorServiceName)
	if err != nil {
		return slog.New(slog.NewJSONHandler(writer, nil))
	}
	return telemetrycontract.NewLoggerWithWriter(b, collectorComponentName, collectorRuntimeRole, writer)
}

// lookupEnv reads key from getenv when provided, falling back to os.Getenv so
// both injected test maps and process environment variables work consistently.
func lookupEnv(getenv func(string) string, key string) string {
	if getenv != nil {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
	}
	return strings.TrimSpace(os.Getenv(key))
}

// resolveRequestTraceContext prefers req.TraceContext when present and falls
// back to TRACEPARENT/TRACESTATE via getenv (and os.Getenv inside the SDK).
func resolveRequestTraceContext(tc *sdkcollector.TraceContext, getenv func(string) string) *sdkcollector.TraceContext {
	if tc != nil && strings.TrimSpace(tc.Traceparent) != "" {
		return tc
	}
	tp := lookupEnv(getenv, "TRACEPARENT")
	if tp == "" {
		return tc
	}
	return &sdkcollector.TraceContext{
		Traceparent: tp,
		Tracestate:  lookupEnv(getenv, "TRACESTATE"),
	}
}

// sanitizeOTLPEndpoint validates and strips credentials, query parameters, and
// fragments from OTEL_EXPORTER_OTLP_ENDPOINT before BootstrapCollector sees it,
// ensuring userinfo or malformed URLs can never echo into errors or stderr.
func sanitizeOTLPEndpoint(getenv func(string) string) (string, error) {
	raw := lookupEnv(getenv, "OTEL_EXPORTER_OTLP_ENDPOINT")
	if raw == "" {
		return "", nil
	}
	if hasUnsafeControlOrSpace(raw) {
		return "", errors.New("telemetry bootstrap failed")
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", errors.New("telemetry bootstrap failed")
		}
		scheme := strings.ToLower(u.Scheme)
		if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
			return "", errors.New("telemetry bootstrap failed")
		}
		clean := scheme + "://" + u.Host
		if p := strings.TrimRight(u.Path, "/"); p != "" {
			clean += p
		}
		return clean, nil
	}
	if strings.ContainsAny(raw, "@?#") {
		return "", errors.New("telemetry bootstrap failed")
	}
	return raw, nil
}

// sanitizeOTLPProtocol validates OTEL_EXPORTER_OTLP_PROTOCOL against the closed
// protocol set so hostile values never echo from BootstrapCollector errors.
func sanitizeOTLPProtocol(getenv func(string) string) (sdkotel.OTLPProtocol, error) {
	raw := strings.ToLower(lookupEnv(getenv, "OTEL_EXPORTER_OTLP_PROTOCOL"))
	switch raw {
	case "":
		return "", nil
	case "grpc":
		return sdkotel.OTLPProtocolGRPC, nil
	case "http", "http/protobuf":
		return sdkotel.OTLPProtocolHTTP, nil
	default:
		return "", errors.New("telemetry bootstrap failed")
	}
}

func hasUnsafeControlOrSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// bootstrapStdioTelemetry initializes the short-lived collector OTEL runtime
// using sdkotel.BootstrapCollector, wiring W3C trace context, ManualReader
// metrics, canonical JSON stderr logging, and closed-set claim instruments.
func bootstrapStdioTelemetry(
	ctx context.Context,
	request sdkStdioRequest,
	getenv func(string) string,
	opts stdioRuntimeOptions,
) (context.Context, *sdkotel.CollectorRuntime, *claimInstruments, error) {
	silenceOTELGlobals()
	logWriter := opts.logWriter
	if logWriter == nil {
		logWriter = os.Stderr
	}
	fallback := fallbackStdioLogger(logWriter)

	endpoint, err := sanitizeOTLPEndpoint(getenv)
	if err != nil {
		fallback.WarnContext(ctx, "collector telemetry bootstrap failed",
			slog.String("reason", closedClaimFailureReason(claimReasonOTELBootstrap)),
		)
		return ctx, nil, nil, errors.New("telemetry bootstrap failed")
	}
	proto, err := sanitizeOTLPProtocol(getenv)
	if err != nil {
		fallback.WarnContext(ctx, "collector telemetry bootstrap failed",
			slog.String("reason", closedClaimFailureReason(claimReasonOTELBootstrap)),
		)
		return ctx, nil, nil, errors.New("telemetry bootstrap failed")
	}
	insecure := strings.EqualFold(lookupEnv(getenv, "OTEL_EXPORTER_OTLP_INSECURE"), "true")

	sdkReq := sdkcollector.Request{
		ProtocolVersion: request.ProtocolVersion,
		Claim:           request.Claim,
		Contract:        request.Contract,
		Config:          request.Config,
		TraceContext:    resolveRequestTraceContext(request.TraceContext, getenv),
	}
	tracedCtx, rt, err := sdkotel.BootstrapCollector(ctx, sdkotel.CollectorConfig{
		ServiceName:            collectorServiceName,
		Component:              collectorComponentName,
		RuntimeRole:            collectorRuntimeRole,
		LogWriter:              logWriter,
		OTLPEndpoint:           endpoint,
		OTLPProtocol:           proto,
		OTLPInsecure:           insecure,
		ShutdownTimeout:        opts.shutdownTimeout,
		DisableGlobalProviders: opts.disableGlobalProviders,
	}, sdkReq)
	if err != nil {
		fallback.WarnContext(ctx, "collector telemetry bootstrap failed",
			slog.String("reason", closedClaimFailureReason(claimReasonOTELBootstrap)),
		)
		return ctx, nil, nil, errors.New("telemetry bootstrap failed")
	}
	if opts.spanProcessor != nil {
		rt.TracerProvider.RegisterSpanProcessor(opts.spanProcessor)
	}
	claimInst, err := newClaimInstruments(rt.Meter(""))
	if err != nil {
		rt.Logger.WarnContext(tracedCtx, "collector claim instruments initialization failed",
			slog.String("reason", closedClaimFailureReason(claimReasonInstrumentsFailed)),
		)
		shutdownTelemetrySafe(tracedCtx, rt)
		return tracedCtx, nil, nil, errors.New("initialize claim telemetry instruments failed")
	}
	return tracedCtx, rt, claimInst, nil
}

// collectTelemetrySafe snapshots in-process OTEL metrics using a cancel-safe
// context and logs any failure using a closed reason code (never raw err.Error).
func collectTelemetrySafe(ctx context.Context, rt *sdkotel.CollectorRuntime) *sdkcollector.Telemetry {
	if rt == nil {
		return nil
	}
	collectCtx := context.WithoutCancel(ctx)
	tel, err := rt.CollectTelemetry(collectCtx)
	if err != nil {
		rt.Logger.WarnContext(collectCtx, "collector telemetry collect failed",
			slog.String("reason", "telemetry_collect_failed"),
		)
		return nil
	}
	return tel
}

// shutdownTelemetrySafe flushes and shuts down the collector OTEL runtime using
// a cancel-safe context and logs any non-nil error via bounded canonical JSON.
func shutdownTelemetrySafe(ctx context.Context, rt *sdkotel.CollectorRuntime) {
	if rt == nil {
		return
	}
	shutdownCtx := context.WithoutCancel(ctx)
	if err := rt.Shutdown(shutdownCtx); err != nil {
		rt.Logger.WarnContext(shutdownCtx, "collector telemetry shutdown failed",
			slog.String("reason", "telemetry_shutdown_failed"),
		)
	}
}

// stageStdioResultWithinBudget encodes result to JSON and enforces maxBytes
// after Result.Telemetry is attached. If attaching telemetry pushes the encoded
// payload over budget, Result.Telemetry is dropped and a bounded canonical WARN
// is logged so the collected facts still survive.
func stageStdioResultWithinBudget(
	ctx context.Context,
	result *sdkcollector.Result,
	maxBytes int64,
	logger *slog.Logger,
) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = defaultMaxStdioResultBytes
	}
	raw, err := encodeResultBytes(*result)
	if err != nil {
		return nil, errors.New("encode claim result failed")
	}
	if int64(len(raw)) > maxBytes && result.Telemetry != nil {
		if logger != nil {
			logger.WarnContext(ctx, "dropping result telemetry to fit byte budget",
				slog.String("reason", "telemetry_dropped_over_budget"),
				slog.Int("encoded_bytes", len(raw)),
				slog.Int64("max_result_bytes", maxBytes),
			)
		}
		result.Telemetry = nil
		raw, err = encodeResultBytes(*result)
		if err != nil {
			return nil, errors.New("encode claim result failed")
		}
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("claim result exceeds %d bytes", maxBytes)
	}
	return raw, nil
}

func encodeResultBytes(result sdkcollector.Result) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func closedClaimOutcome(outcome string) string {
	switch outcome {
	case claimOutcomeCompleted, claimOutcomeUnchanged, claimOutcomeGrantDenied, claimOutcomeFailed:
		return outcome
	default:
		return claimOutcomeFailed
	}
}

func closedClaimFailureReason(reason string) string {
	switch reason {
	case claimReasonRequestInvalid,
		claimReasonConfigInvalid,
		claimReasonDisabled,
		claimReasonManifestInvalid,
		claimReasonGrantDenied,
		claimReasonSourceOpenFailed,
		claimReasonDrainFailed,
		claimReasonCanceled,
		claimReasonDeadlineExceeded,
		claimReasonResultInvalid,
		claimReasonResultOverBudget,
		claimReasonEncodeFailed,
		claimReasonOTELBootstrap,
		claimReasonInstrumentsFailed,
		string(whispercpp.ClassUnsupportedFormat),
		string(whispercpp.ClassMalformedMedia),
		string(whispercpp.ClassResourceLimit),
		string(whispercpp.ClassTimeout),
		string(whispercpp.ClassEngineFailed),
		string(whispercpp.ClassMalformedOutput),
		string(whispercpp.ClassNoSpeech):
		return reason
	default:
		return claimReasonOther
	}
}

func closedGrantDenyReason(reason string) string {
	switch reason {
	case grantDenyActivation, grantDenyEmission:
		return reason
	default:
		return claimReasonGrantDenied
	}
}

func classifyDrainFailureReason(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return claimReasonCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return claimReasonDeadlineExceeded
	default:
		if class := whispercpp.ClassOf(err); class != "" {
			return closedClaimFailureReason(string(class))
		}
		return claimReasonDrainFailed
	}
}
