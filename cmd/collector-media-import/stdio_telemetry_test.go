// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/eshu-hq/eshu-collector-media-import/internal/media/whispercpp"
)

func writeFakeWhisperFixture(t *testing.T, scriptBody string) (binPath, binSHA, modelPath, modelSHA string) {
	t.Helper()
	dir := t.TempDir()
	binPath = filepath.Join(dir, "whisper-cli")
	binBytes := []byte(scriptBody)
	if err := os.WriteFile(binPath, binBytes, 0o700); err != nil { // #nosec G306 -- executable fake engine fixture in t.TempDir.
		t.Fatalf("write fake whisper-cli: %v", err)
	}
	modelPath = filepath.Join(dir, "ggml-base.en.bin")
	modelBytes := []byte("fake-ggml-model-bytes")
	if err := os.WriteFile(modelPath, modelBytes, 0o600); err != nil {
		t.Fatalf("write fake model: %v", err)
	}
	bSum := sha256.Sum256(binBytes)
	mSum := sha256.Sum256(modelBytes)
	return binPath, hex.EncodeToString(bSum[:]), modelPath, hex.EncodeToString(mSum[:])
}

func assertValidJSONLines(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var entries []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("stderr line is not canonical JSON: %v\nline: %s", err, line)
		}
		entries = append(entries, entry)
	}
	return entries
}

func findSpanByName(spans []sdktrace.ReadOnlySpan, name string) (sdktrace.ReadOnlySpan, bool) {
	for _, s := range spans {
		if s.Name() == name {
			return s, true
		}
	}
	return nil, false
}

// TestStdioTelemetryEndToEndProductionWiring proves openProductionSource wires
// live OTEL meter, tracer, whispercpp instruments, and canonical JSON logger:
// W3C trace context parents media.transcript_* spans, all eshu_dp_media_transcript_*
// counters and explicit-bucket histograms relay in Result.Telemetry, and stderr
// carries only trace-correlated canonical JSON with no raw file paths.
func TestStdioTelemetryEndToEndProductionWiring(t *testing.T) {
	t.Parallel()

	catPath, err := exec.LookPath("cat")
	if err != nil {
		t.Skip("cat binary unavailable for fake whisper-cli fixture")
	}
	script := "#!/bin/sh\n" + catPath + " >/dev/null\n" +
		`printf '%s' '{"result":{"language":"en"},"transcription":[{"offsets":{"from":0,"to":1200},"text":" Restart the payments worker."},{"offsets":{"from":1200,"to":2400},"text":" My password is hunter2-secret-value."},{"offsets":{"from":2400,"to":3000},"text":" [BLANK_AUDIO]"}]}'` + "\n"
	binPath, binSHA, modelPath, modelSHA := writeFakeWhisperFixture(t, script)

	secretDir := filepath.Join(t.TempDir(), "CANARY_DIR_SEGMENT_77")
	if err := os.MkdirAll(secretDir, 0o750); err != nil {
		t.Fatalf("mkdir secretDir: %v", err)
	}
	writeArtifact(t, secretDir, "standup.wav", encodeWAV(t))
	grantHome := t.TempDir()
	recordMediaGrants(t, grantHome)

	const wantTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	const wantParentSpanID = "00f067aa0ba902b7"
	reqBytes := stdioClaimRequest(t, func(r *sdkStdioRequest) {
		r.TraceContext = &sdkcollector.TraceContext{
			Traceparent: "00-" + wantTraceID + "-" + wantParentSpanID + "-01",
			Tracestate:  "eshu=media",
		}
	})

	env := grantedEnv(secretDir, grantHome)
	env[envBinaryPath] = binPath
	env[envBinarySHA256] = binSHA
	env[envModelPath] = modelPath
	env[envModelSHA256] = modelSHA

	recorder := tracetest.NewSpanRecorder()
	var stdout, stderr bytes.Buffer
	err = serveStdioClaimWithOptions(
		context.Background(),
		bytes.NewReader(reqBytes),
		&stdout,
		testGetenv(env),
		openProductionSource,
		stdioRuntimeOptions{
			logWriter:              &stderr,
			disableGlobalProviders: true,
			spanProcessor:          recorder,
		},
	)
	if err != nil {
		t.Fatalf("serveStdioClaimWithOptions: %v\nstderr: %s", err, stderr.String())
	}

	result := decodeStdioResult(t, &stdout)
	if result.State != sdkcollector.ResultComplete {
		t.Fatalf("state = %q, want complete", result.State)
	}
	if result.Telemetry == nil {
		t.Fatal("Result.Telemetry = nil, want live eshu_dp_media_transcript_* telemetry")
	}

	counterNames := map[string]bool{}
	for _, c := range result.Telemetry.Counters {
		counterNames[c.Name] = true
		if !strings.HasPrefix(c.Name, "eshu_dp_media_transcript_") {
			t.Errorf("counter %q does not match manifest metricsPrefix eshu_dp_media_transcript_", c.Name)
		}
	}
	for _, want := range []string{
		"eshu_dp_media_transcript_claims_total",
		"eshu_dp_media_transcript_engine_runs_total",
		"eshu_dp_media_transcript_engine_segments_total",
		"eshu_dp_media_transcript_extractions_total",
		"eshu_dp_media_transcript_redacted_segments_total",
	} {
		if !counterNames[want] {
			t.Errorf("missing counter %q in Result.Telemetry.Counters: %+v", want, result.Telemetry.Counters)
		}
	}

	// Trap 3: verify explicit seconds bucket boundaries on all histograms.
	histByName := map[string]sdkcollector.HistogramDelta{}
	for _, h := range result.Telemetry.Histograms {
		histByName[h.Name] = h
		if !strings.HasPrefix(h.Name, "eshu_dp_media_transcript_") {
			t.Errorf("histogram %q does not match manifest metricsPrefix", h.Name)
		}
		if h.Unit != "s" {
			t.Errorf("histogram %q unit = %q, want s", h.Name, h.Unit)
		}
		if slices.Equal(h.Bounds, []float64{0, 5, 10, 25, 50, 75, 100, 250, 500, 750, 1000, 2500, 5000, 7500, 10000}) {
			t.Errorf("histogram %q uses OTEL default ms buckets %v", h.Name, h.Bounds)
		}
	}
	if h, ok := histByName["eshu_dp_media_transcript_claim_duration_seconds"]; !ok || !slices.Equal(h.Bounds, mediaTranscriptClaimBuckets) {
		t.Fatalf("claim duration histogram = %+v, want explicit bounds %v", h, mediaTranscriptClaimBuckets)
	}
	if h, ok := histByName["eshu_dp_media_transcript_engine_duration_seconds"]; !ok || h.Count != 1 {
		t.Fatalf("engine duration histogram = %+v, want count=1 with explicit seconds bounds", h)
	}

	// Trap 5: verify post-shutdown bracketed spans parented to host W3C trace.
	ended := recorder.Ended()
	for _, spanName := range []string{
		spanMediaTranscriptClaim,
		whispercpp.SpanMediaTranscriptExtract,
		whispercpp.SpanMediaTranscriptEngineRun,
	} {
		sp, ok := findSpanByName(ended, spanName)
		if !ok {
			t.Fatalf("missing ended span %q; got %d spans", spanName, len(ended))
		}
		if sp.SpanContext().TraceID().String() != wantTraceID {
			t.Errorf("span %q trace_id = %s, want %s", spanName, sp.SpanContext().TraceID(), wantTraceID)
		}
		if sp.Status().Code == codes.Error {
			t.Errorf("happy-path span %q has unexpected codes.Error", spanName)
		}
	}
	claimSpan, _ := findSpanByName(ended, spanMediaTranscriptClaim)
	if claimSpan.Parent().SpanID().String() != wantParentSpanID {
		t.Fatalf("claim span parent = %s, want host parent %s", claimSpan.Parent().SpanID(), wantParentSpanID)
	}

	// Canonical JSON logs on stderr with trace_id and zero raw dir path / secrets.
	logEntries := assertValidJSONLines(t, stderr.String())
	if len(logEntries) == 0 {
		t.Fatal("expected canonical JSON logs on stderr, got none")
	}
	wantClaimSpanID := claimSpan.SpanContext().SpanID().String()
	sawTraceID := false
	sawScannedWithTrace := false
	for _, entry := range logEntries {
		if entry["trace_id"] == wantTraceID {
			sawTraceID = true
		}
		if entry["message"] == "media import artifacts scanned" {
			if entry["trace_id"] == wantTraceID && entry["span_id"] == wantClaimSpanID {
				sawScannedWithTrace = true
			} else {
				t.Errorf("artifacts scanned log missing active claim trace/span: got trace_id=%v span_id=%v, want trace_id=%s span_id=%s",
					entry["trace_id"], entry["span_id"], wantTraceID, wantClaimSpanID)
			}
		}
	}
	if !sawTraceID {
		t.Fatalf("stderr canonical logs missing host trace_id %s:\n%s", wantTraceID, stderr.String())
	}
	if !sawScannedWithTrace {
		t.Fatalf("stderr canonical logs missing trace-correlated 'media import artifacts scanned' entry:\n%s", stderr.String())
	}
	for _, canary := range []string{"CANARY_DIR_SEGMENT_77", "hunter2-secret-value"} {
		if strings.Contains(stderr.String(), canary) {
			t.Fatalf("stderr leaked canary %q:\n%s", canary, stderr.String())
		}
		if strings.Contains(stdout.String(), canary) {
			t.Fatalf("stdout leaked canary %q", canary)
		}
	}
}

// TestStdioTelemetryEnvTraceparentFallback proves TRACEPARENT/TRACESTATE
// environment variables parent spans and logs when req.TraceContext is absent.
func TestStdioTelemetryEnvTraceparentFallback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	grantHome := t.TempDir()
	recordMediaGrants(t, grantHome)

	const wantTraceID = "11111111111111111111111111111111"
	const wantParentSpanID = "2222222222222222"
	env := grantedEnv(dir, grantHome)
	env["TRACEPARENT"] = "00-" + wantTraceID + "-" + wantParentSpanID + "-01"
	env["TRACESTATE"] = "eshu=env"

	recorder := tracetest.NewSpanRecorder()
	var stdout, stderr bytes.Buffer
	err := serveStdioClaimWithOptions(
		context.Background(),
		bytes.NewReader(stdioClaimRequest(t, nil)),
		&stdout,
		testGetenv(env),
		stubSource(&stubTranscriptEngine{}),
		stdioRuntimeOptions{
			logWriter:              &stderr,
			disableGlobalProviders: true,
			spanProcessor:          recorder,
		},
	)
	if err != nil {
		t.Fatalf("serveStdioClaimWithOptions: %v", err)
	}
	claimSpan, ok := findSpanByName(recorder.Ended(), spanMediaTranscriptClaim)
	if !ok {
		t.Fatal("missing claim span")
	}
	if claimSpan.SpanContext().TraceID().String() != wantTraceID {
		t.Fatalf("trace_id = %s, want %s", claimSpan.SpanContext().TraceID(), wantTraceID)
	}
	if claimSpan.Parent().SpanID().String() != wantParentSpanID {
		t.Fatalf("parent span_id = %s, want %s", claimSpan.Parent().SpanID(), wantParentSpanID)
	}
	assertValidJSONLines(t, stderr.String())
}

// TestStdioPostTelemetryByteCapDropsTelemetryPreservesFacts proves Trap 1:
// when attaching Result.Telemetry pushes encoded JSON over MaxResultBytes,
// Result.Telemetry is dropped with a bounded canonical stderr WARN so facts
// survive intact within budget.
func TestStdioPostTelemetryByteCapDropsTelemetryPreservesFacts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeArtifact(t, dir, "standup.wav", encodeWAV(t))
	grantHome := t.TempDir()
	recordMediaGrants(t, grantHome)

	// Measure exact sizes with and without telemetry.
	var baselineOut bytes.Buffer
	err := serveStdioClaimWithOptions(
		context.Background(),
		bytes.NewReader(stdioClaimRequest(t, nil)),
		&baselineOut,
		testGetenv(grantedEnv(dir, grantHome)),
		stubSource(&stubTranscriptEngine{result: benignResult()}),
		stdioRuntimeOptions{logWriter: &bytes.Buffer{}, disableGlobalProviders: true},
	)
	if err != nil {
		t.Fatalf("baseline claim: %v", err)
	}
	fullResult := decodeStdioResult(t, &baselineOut)
	if fullResult.Telemetry == nil {
		t.Fatal("baseline claim must include Result.Telemetry")
	}
	withTelLen := int64(baselineOut.Len())
	stripped := fullResult
	stripped.Telemetry = nil
	withoutTelBytes, err := encodeResultBytes(stripped)
	if err != nil {
		t.Fatalf("encode stripped result: %v", err)
	}
	withoutTelLen := int64(len(withoutTelBytes))
	if withTelLen <= withoutTelLen {
		t.Fatalf("expected telemetry to increase size: with=%d without=%d", withTelLen, withoutTelLen)
	}

	// Pick a cap that fits facts without telemetry, but rejects with telemetry.
	tightBudget := withoutTelLen + (withTelLen-withoutTelLen)/2
	if tightBudget >= withTelLen {
		tightBudget = withoutTelLen
	}

	var stdout, stderr bytes.Buffer
	err = serveStdioClaimWithOptions(
		context.Background(),
		bytes.NewReader(stdioClaimRequest(t, nil)),
		&stdout,
		testGetenv(grantedEnv(dir, grantHome)),
		stubSource(&stubTranscriptEngine{result: benignResult()}),
		stdioRuntimeOptions{
			logWriter:              &stderr,
			maxResultBytes:         tightBudget,
			disableGlobalProviders: true,
		},
	)
	if err != nil {
		t.Fatalf("serveStdioClaimWithOptions under tight budget: %v", err)
	}
	if int64(stdout.Len()) > tightBudget {
		t.Fatalf("stdout len = %d exceeds tight budget %d", stdout.Len(), tightBudget)
	}
	got := decodeStdioResult(t, &stdout)
	if got.Telemetry != nil {
		t.Fatalf("Result.Telemetry = %+v, want nil after dropping for budget", got.Telemetry)
	}
	if len(got.Facts) != len(fullResult.Facts) || len(got.Facts) == 0 {
		t.Fatalf("facts = %d, want all %d facts preserved", len(got.Facts), len(fullResult.Facts))
	}
	entries := assertValidJSONLines(t, stderr.String())
	sawWarn := false
	for _, entry := range entries {
		if entry["severity_text"] == "WARN" && entry["reason"] == "telemetry_dropped_over_budget" {
			sawWarn = true
		}
	}
	if !sawWarn {
		t.Fatalf("stderr missing canonical WARN for telemetry_dropped_over_budget:\n%s", stderr.String())
	}

	// Verify budget smaller than facts-only fails closed with zero stdout bytes.
	var tinyOut, tinyErr bytes.Buffer
	err = serveStdioClaimWithOptions(
		context.Background(),
		bytes.NewReader(stdioClaimRequest(t, nil)),
		&tinyOut,
		testGetenv(grantedEnv(dir, grantHome)),
		stubSource(&stubTranscriptEngine{result: benignResult()}),
		stdioRuntimeOptions{
			logWriter:              &tinyErr,
			maxResultBytes:         64,
			disableGlobalProviders: true,
		},
	)
	if err == nil {
		t.Fatal("over-budget facts-only result: got nil error, want failure")
	}
	if tinyOut.Len() != 0 {
		t.Fatalf("over-budget failure wrote %d stdout bytes, want 0", tinyOut.Len())
	}
}
