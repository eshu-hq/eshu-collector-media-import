// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
)

func buildCollectorBinary(t *testing.T) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "collector-media-import")
	cmd := exec.Command("go", "build", "-o", binPath, ".") // #nosec G204 -- fixed go build invocation for test binary in t.TempDir.
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build collector binary: %v\n%s", err, string(out))
	}
	return binPath
}

func closedLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral loopback port: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("close ephemeral loopback listener: %v", err)
	}
	return addr
}

func minimalSubprocessEnv(extra map[string]string) []string {
	env := []string{}
	if p := os.Getenv("PATH"); p != "" {
		env = append(env, "PATH="+p)
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

// TestSDKStdioSubprocessFailureStderrStrictlyCanonicalJSON runs the compiled
// collector-media-import binary in --sdk-stdio mode across failure paths and
// proves that real process stderr emits strictly canonical JSON lines with
// zero trailing plain-text error lines and zero secret/canary leaks.
func TestSDKStdioSubprocessFailureStderrStrictlyCanonicalJSON(t *testing.T) {
	t.Parallel()

	binPath := buildCollectorBinary(t)
	refusedAddr := closedLoopbackAddr(t)

	const wantTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	const wantParentSpanID = "00f067aa0ba902b7"

	cases := []struct {
		name         string
		args         []string
		stdin        []byte
		env          map[string]string
		canaries     []string
		wantTraceID  string
		wantSeverity string
	}{
		{
			name: "disabled_satellite",
			args: []string{sdkStdioFlag},
			stdin: stdioClaimRequest(t, func(r *sdkStdioRequest) {
				r.TraceContext = &sdkcollector.TraceContext{
					Traceparent: "00-" + wantTraceID + "-" + wantParentSpanID + "-01",
				}
			}),
			env: map[string]string{
				envEnabled: "false",
			},
			wantTraceID:  wantTraceID,
			wantSeverity: "WARN",
		},
		{
			name: "unsupported_protocol_version",
			args: []string{sdkStdioFlag},
			stdin: stdioClaimRequest(t, func(r *sdkStdioRequest) {
				r.ProtocolVersion = "CANARY_SUBPROC_PROTO_99z"
			}),
			env: map[string]string{
				envEnabled: "false",
			},
			canaries:     []string{"CANARY_SUBPROC_PROTO_99z"},
			wantSeverity: "WARN",
		},
		{
			name:  "invalid_otlp_endpoint_with_userinfo",
			args:  []string{sdkStdioFlag},
			stdin: stdioClaimRequest(t, nil),
			env: map[string]string{
				envEnabled:                    "false",
				"OTEL_EXPORTER_OTLP_ENDPOINT": "https://user:CANARY_SUBPROC_OTLP_SECRET_1@127.0.0.1:badport",
			},
			canaries:     []string{"CANARY_SUBPROC_OTLP_SECRET_1"},
			wantSeverity: "WARN",
		},
		{
			name:  "invalid_otlp_protocol",
			args:  []string{sdkStdioFlag},
			stdin: stdioClaimRequest(t, nil),
			env: map[string]string{
				envEnabled:                    "false",
				"OTEL_EXPORTER_OTLP_ENDPOINT": "127.0.0.1:4317",
				"OTEL_EXPORTER_OTLP_PROTOCOL": "CANARY_SUBPROC_OTLP_PROTO_BAD",
			},
			canaries:     []string{"CANARY_SUBPROC_OTLP_PROTO_BAD"},
			wantSeverity: "WARN",
		},
		{
			name: "refused_otlp_http_endpoint",
			args: []string{sdkStdioFlag},
			stdin: stdioClaimRequest(t, func(r *sdkStdioRequest) {
				r.TraceContext = &sdkcollector.TraceContext{
					Traceparent: "00-" + wantTraceID + "-" + wantParentSpanID + "-01",
				}
			}),
			env: map[string]string{
				envEnabled:                    "false",
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://user:CANARY_SUBPROC_REFUSED_HTTP@" + refusedAddr + "/v1/traces?token=CANARY_SUBPROC_REFUSED_HTTP",
				"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
			},
			canaries:     []string{"CANARY_SUBPROC_REFUSED_HTTP"},
			wantTraceID:  wantTraceID,
			wantSeverity: "WARN",
		},
		{
			name: "refused_otlp_grpc_endpoint",
			args: []string{sdkStdioFlag},
			stdin: stdioClaimRequest(t, func(r *sdkStdioRequest) {
				r.TraceContext = &sdkcollector.TraceContext{
					Traceparent: "00-" + wantTraceID + "-" + wantParentSpanID + "-01",
				}
			}),
			env: map[string]string{
				envEnabled:                    "false",
				"OTEL_EXPORTER_OTLP_ENDPOINT": refusedAddr,
				"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc",
				"OTEL_EXPORTER_OTLP_INSECURE": "true",
			},
			wantTraceID:  wantTraceID,
			wantSeverity: "WARN",
		},
		{
			name:         "extra_arguments_rejected",
			args:         []string{sdkStdioFlag, "--canary-extra-flag-77"},
			stdin:        stdioClaimRequest(t, nil),
			env:          map[string]string{envEnabled: "false"},
			canaries:     []string{"--canary-extra-flag-77"},
			wantSeverity: "WARN",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			cmd := exec.CommandContext(ctx, binPath, tc.args...) // #nosec G204 -- binPath built by this test in t.TempDir.
			cmd.Stdin = bytes.NewReader(tc.stdin)
			cmd.Env = minimalSubprocessEnv(tc.env)

			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			err := cmd.Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
				t.Fatalf("process exit = %v, want nonzero exit code\nstdout: %s\nstderr: %s",
					err, stdout.String(), stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("failed --sdk-stdio process wrote %d stdout bytes, want 0:\n%s",
					stdout.Len(), stdout.String())
			}

			rawStderr := stderr.String()
			if strings.TrimSpace(rawStderr) == "" {
				t.Fatal("failed --sdk-stdio process wrote empty stderr, want canonical JSON log line")
			}
			entries := assertValidJSONLines(t, rawStderr)
			if len(entries) == 0 {
				t.Fatalf("expected >= 1 canonical JSON line on stderr, got 0:\n%s", rawStderr)
			}

			sawSeverity := false
			sawTraceID := false
			for i, entry := range entries {
				if entry["service_name"] != collectorServiceName {
					t.Errorf("stderr line %d missing canonical service_name=%q: %+v",
						i, collectorServiceName, entry)
				}
				if entry["component"] != collectorComponentName {
					t.Errorf("stderr line %d missing canonical component=%q: %+v",
						i, collectorComponentName, entry)
				}
				if entry["severity_text"] == tc.wantSeverity {
					sawSeverity = true
				}
				if tc.wantTraceID != "" && entry["trace_id"] == tc.wantTraceID {
					if spanID, _ := entry["span_id"].(string); spanID != "" {
						sawTraceID = true
					}
				}
			}
			if !sawSeverity {
				t.Fatalf("stderr missing severity_text=%q:\n%s", tc.wantSeverity, rawStderr)
			}
			if tc.wantTraceID != "" && !sawTraceID {
				t.Fatalf("stderr missing trace_id=%s with span_id:\n%s", tc.wantTraceID, rawStderr)
			}
			for _, canary := range tc.canaries {
				if strings.Contains(rawStderr, canary) {
					t.Fatalf("stderr leaked canary %q:\n%s", canary, rawStderr)
				}
				if strings.Contains(stdout.String(), canary) {
					t.Fatalf("stdout leaked canary %q:\n%s", canary, stdout.String())
				}
			}
		})
	}
}
