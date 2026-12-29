// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// TestStdioCancelSafeCollectAndShutdown proves Trap 2: both CollectTelemetry
// and Shutdown use context.WithoutCancel so a canceled caller context still
// harvests metrics and flushes ended spans cleanly.
func TestStdioCancelSafeCollectAndShutdown(t *testing.T) {
	t.Parallel()

	t.Run("canceled_before_collect_and_shutdown_still_relays_metrics", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeArtifact(t, dir, "standup.wav", encodeWAV(t))
		grantHome := t.TempDir()
		recordMediaGrants(t, grantHome)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		err := serveStdioClaimWithOptions(
			ctx,
			bytes.NewReader(stdioClaimRequest(t, nil)),
			&stdout,
			testGetenv(grantedEnv(dir, grantHome)),
			stubSource(&stubTranscriptEngine{result: benignResult()}),
			stdioRuntimeOptions{
				logWriter:              &stderr,
				disableGlobalProviders: true,
				spanProcessor:          recorder,
				afterDrain: func(context.Context) {
					cancel()
				},
			},
		)
		if err != nil {
			t.Fatalf("serveStdioClaimWithOptions: %v", err)
		}
		result := decodeStdioResult(t, &stdout)
		if result.Telemetry == nil || len(result.Telemetry.Counters) == 0 {
			t.Fatalf("Result.Telemetry = %+v, want harvested metrics despite canceled ctx", result.Telemetry)
		}
		if _, ok := findSpanByName(recorder.Ended(), spanMediaTranscriptClaim); !ok {
			t.Fatal("expected ended claim span flushed under canceled ctx")
		}
	})

	t.Run("canceled_during_drain_records_codes_error_and_flushes", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeArtifact(t, dir, "standup.wav", encodeWAV(t))
		grantHome := t.TempDir()
		recordMediaGrants(t, grantHome)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		err := serveStdioClaimWithOptions(
			ctx,
			bytes.NewReader(stdioClaimRequest(t, nil)),
			&stdout,
			testGetenv(grantedEnv(dir, grantHome)),
			stubSource(&stubTranscriptEngine{result: benignResult()}),
			stdioRuntimeOptions{
				logWriter:              &stderr,
				disableGlobalProviders: true,
				spanProcessor:          recorder,
			},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if stdout.Len() != 0 {
			t.Fatalf("canceled drain wrote %d stdout bytes, want 0", stdout.Len())
		}
		sp, ok := findSpanByName(recorder.Ended(), spanMediaTranscriptClaim)
		if !ok {
			t.Fatal("missing ended claim span on canceled drain")
		}
		if sp.Status().Code != codes.Error {
			t.Fatalf("span status = %v, want codes.Error", sp.Status().Code)
		}
		assertValidJSONLines(t, stderr.String())
	})
}

// TestStdioFailurePathsRecordSpanError proves Trap 5 on non-cancel failures:
// source open errors and grant denials record codes.Error on the ended span.
func TestStdioFailurePathsRecordSpanError(t *testing.T) {
	t.Parallel()

	t.Run("source_open_failure", func(t *testing.T) {
		t.Parallel()

		missing := filepath.Join(t.TempDir(), "missing-dir")
		grantHome := t.TempDir()
		recordMediaGrants(t, grantHome)

		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		err := serveStdioClaimWithOptions(
			context.Background(),
			bytes.NewReader(stdioClaimRequest(t, nil)),
			&stdout,
			testGetenv(grantedEnv(missing, grantHome)),
			stubSource(&stubTranscriptEngine{}),
			stdioRuntimeOptions{
				logWriter:              &stderr,
				disableGlobalProviders: true,
				spanProcessor:          recorder,
			},
		)
		if err == nil {
			t.Fatal("expected error for missing artifact dir")
		}
		sp, ok := findSpanByName(recorder.Ended(), spanMediaTranscriptClaim)
		if !ok {
			t.Fatal("missing ended claim span")
		}
		if sp.Status().Code != codes.Error {
			t.Fatalf("span status = %v, want codes.Error", sp.Status().Code)
		}
	})

	t.Run("grant_denied", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeArtifact(t, dir, "standup.wav", encodeWAV(t))

		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		err := serveStdioClaimWithOptions(
			context.Background(),
			bytes.NewReader(stdioClaimRequest(t, nil)),
			&stdout,
			testGetenv(grantedEnv(dir, t.TempDir())),
			stubSource(&stubTranscriptEngine{result: benignResult()}),
			stdioRuntimeOptions{
				logWriter:              &stderr,
				disableGlobalProviders: true,
				spanProcessor:          recorder,
			},
		)
		if err != nil {
			t.Fatalf("grant denied should ack terminal, got error: %v", err)
		}
		res := decodeStdioResult(t, &stdout)
		if res.State != sdkcollector.ResultTerminal || res.Telemetry == nil {
			t.Fatalf("grant denied result state=%q telemetry=%v", res.State, res.Telemetry)
		}
		sp, ok := findSpanByName(recorder.Ended(), spanMediaTranscriptClaim)
		if !ok {
			t.Fatal("missing ended claim span on grant denial")
		}
		if sp.Status().Code != codes.Error {
			t.Fatalf("grant denied span status = %v, want codes.Error", sp.Status().Code)
		}
		assertValidJSONLines(t, stderr.String())
	})
}

// TestStdioCanaryZeroRawEchoOnStderrAndStdout proves Trap 6: hostile
// protocol_version, secret OTEL_EXPORTER_OTLP_ENDPOINT userinfo, hostile
// OTEL_EXPORTER_OTLP_PROTOCOL, and raw file paths NEVER appear on stderr,
// stdout, or returned error messages.
func TestStdioCanaryZeroRawEchoOnStderrAndStdout(t *testing.T) {
	t.Run("hostile_protocol_version", func(t *testing.T) {
		const canary = "CANARY_HOSTILE_PROTOCOL_99z"
		req := stdioClaimRequest(t, func(r *sdkStdioRequest) {
			r.ProtocolVersion = canary
		})
		var stdout, stderr bytes.Buffer
		err := serveStdioClaimWithOptions(
			context.Background(),
			bytes.NewReader(req),
			&stdout,
			testGetenv(stdioEnv(t.TempDir())),
			stubSource(&stubTranscriptEngine{}),
			stdioRuntimeOptions{logWriter: &stderr, disableGlobalProviders: true},
		)
		if err == nil {
			t.Fatal("expected unsupported protocol error")
		}
		for name, text := range map[string]string{"err": err.Error(), "stderr": stderr.String(), "stdout": stdout.String()} {
			if strings.Contains(text, canary) {
				t.Fatalf("%s echoed hostile protocol_version canary %q: %s", name, canary, text)
			}
		}
		assertValidJSONLines(t, stderr.String())
	})

	t.Run("secret_otlp_endpoint_userinfo_variants", func(t *testing.T) {
		cases := []struct {
			name     string
			endpoint string
			protocol string
			canary   string
			wantErr  bool
		}{
			{
				name:     "invalid_url_with_userinfo",
				endpoint: "https://user:CANARY_OTLP_SECRET_1@127.0.0.1:badport",
				canary:   "CANARY_OTLP_SECRET_1",
				wantErr:  true,
			},
			{
				name:     "empty_host_with_userinfo",
				endpoint: "https://user:CANARY_OTLP_SECRET_2@",
				canary:   "CANARY_OTLP_SECRET_2",
				wantErr:  true,
			},
			{
				name:     "bare_host_with_userinfo",
				endpoint: "user:CANARY_OTLP_SECRET_3@127.0.0.1:4317",
				canary:   "CANARY_OTLP_SECRET_3",
				wantErr:  true,
			},
			{
				name:     "valid_url_with_userinfo_unreachable",
				endpoint: "http://user:CANARY_OTLP_SECRET_4@127.0.0.1:1/v1/traces?api_key=CANARY_OTLP_SECRET_4",
				protocol: "http/protobuf",
				canary:   "CANARY_OTLP_SECRET_4",
				wantErr:  false,
			},
			{
				name:     "hostile_protocol",
				endpoint: "127.0.0.1:4317",
				protocol: "CANARY_OTLP_PROTO_5",
				canary:   "CANARY_OTLP_PROTO_5",
				wantErr:  true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", tc.endpoint)
				t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", tc.protocol)
				dir := t.TempDir()
				grantHome := t.TempDir()
				recordMediaGrants(t, grantHome)

				var stdout, stderr bytes.Buffer
				err := serveStdioClaimWithOptions(
					context.Background(),
					bytes.NewReader(stdioClaimRequest(t, nil)),
					&stdout,
					testGetenv(grantedEnv(dir, grantHome)),
					stubSource(&stubTranscriptEngine{}),
					stdioRuntimeOptions{
						logWriter:              &stderr,
						disableGlobalProviders: true,
						shutdownTimeout:        100 * time.Millisecond,
					},
				)
				if tc.wantErr && err == nil {
					t.Fatalf("case %s: got nil error, want bounded bootstrap error", tc.name)
				}
				if !tc.wantErr && err != nil {
					t.Fatalf("case %s: unexpected error: %v", tc.name, err)
				}
				errText := ""
				if err != nil {
					errText = err.Error()
				}
				for where, text := range map[string]string{"err": errText, "stderr": stderr.String(), "stdout": stdout.String()} {
					if strings.Contains(text, tc.canary) {
						t.Fatalf("case %s: %s leaked OTLP canary %q: %s", tc.name, where, tc.canary, text)
					}
				}
				assertValidJSONLines(t, stderr.String())
			})
		}
	})

	t.Run("raw_file_paths_never_echoed", func(t *testing.T) {
		const pathCanary = "CANARY_SECRET_RAW_PATH_88x"
		missingDir := filepath.Join(t.TempDir(), pathCanary, "nested")
		grantHome := t.TempDir()
		recordMediaGrants(t, grantHome)

		var stdout, stderr bytes.Buffer
		err := serveStdioClaimWithOptions(
			context.Background(),
			bytes.NewReader(stdioClaimRequest(t, nil)),
			&stdout,
			testGetenv(grantedEnv(missingDir, grantHome)),
			openProductionSource,
			stdioRuntimeOptions{logWriter: &stderr, disableGlobalProviders: true},
		)
		if err == nil {
			t.Fatal("expected error for missing binary/artifact dir")
		}
		for where, text := range map[string]string{"err": err.Error(), "stderr": stderr.String(), "stdout": stdout.String()} {
			if strings.Contains(text, pathCanary) {
				t.Fatalf("%s leaked raw file path canary %q: %s", where, pathCanary, text)
			}
		}
		assertValidJSONLines(t, stderr.String())
	})
}

// TestClosedSetAllowlistsClampUntrustedValues proves Trap 4: every allowlist
// helper clamps arbitrary paths, URLs, or PII to a closed default value.
func TestClosedSetAllowlistsClampUntrustedValues(t *testing.T) {
	t.Parallel()

	hostile := "/secret/path/alice@example.com?token=xyz"
	if got := closedClaimOutcome(hostile); got != claimOutcomeFailed {
		t.Fatalf("closedClaimOutcome(hostile) = %q, want %q", got, claimOutcomeFailed)
	}
	if got := closedClaimFailureReason(hostile); got != claimReasonOther {
		t.Fatalf("closedClaimFailureReason(hostile) = %q, want %q", got, claimReasonOther)
	}
	if got := closedGrantDenyReason(hostile); got != claimReasonGrantDenied {
		t.Fatalf("closedGrantDenyReason(hostile) = %q, want %q", got, claimReasonGrantDenied)
	}
}
