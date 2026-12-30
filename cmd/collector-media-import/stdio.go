// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	sdkotel "github.com/eshu-hq/eshu-sdk/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/eshu-hq/eshu-collector-media-import/internal/media/whispercpp"
)

const (
	// maxStdioRequestBytes caps one host claim envelope on stdin. The host
	// request is a bounded claim document; anything past the cap fails
	// closed instead of allocating unbounded input.
	maxStdioRequestBytes = 4 << 20

	// sdkStdioFlag selects the satellite claim adapter: one host claim on
	// stdin drains to one SDK result on stdout, as the satellite claim mode.
	sdkStdioFlag = "--sdk-stdio"
	// grantDeniedFailureClass is the bounded failure class a terminal
	// denial ack carries. The host records it on the claim, so a
	// deterministic denial terminal-fails instead of burning the attempt
	// budget on retries that can never succeed.
	grantDeniedFailureClass = "grant_denied"
	// componentHomeEnv is the registry home the activation reconcile
	// populates with live producer grants before install. It is owned by
	// the component registry contract; this caller only reads it.
	componentHomeEnv = "ESHU_COMPONENT_HOME"
)

// sdkStdioRequest mirrors extensionhost.Request JSON shape: one host claim
// envelope on stdin. Continuation is opaque; this satellite never paginates.
type sdkStdioRequest struct {
	ProtocolVersion string                     `json:"protocol_version"`
	Claim           sdkcollector.Claim         `json:"claim"`
	Contract        sdkcollector.Contract      `json:"contract"`
	Config          map[string]any             `json:"config,omitempty"`
	Continuation    json.RawMessage            `json:"continuation,omitempty"`
	TraceContext    *sdkcollector.TraceContext `json:"trace_context,omitempty"`
}

// isSDKStdio reports whether the invocation selects the satellite claim
// adapter.
func isSDKStdio(args []string) bool {
	for _, arg := range args {
		if arg == sdkStdioFlag {
			return true
		}
	}
	return false
}

// runSDKStdio serves one host claim with the production source opener: the
// pinned whisper.cpp backend is verified at drain start (binary and model
// digests plus the engine version) and the activation artifact directory is
// drained through the existing source. The satellite opens no database: the
// drained envelopes commit into the SDK result for the host's durable
// commit after this adapter's grant checks pass.
func runSDKStdio(ctx context.Context, stdin io.Reader, stdout io.Writer) error {
	return serveStdioClaimWithOptions(ctx, stdin, stdout, os.Getenv, openProductionSource, stdioRuntimeOptions{
		logWriter: os.Stderr,
	})
}

// runSDKStdioCommand serves one host claim on stdio. Only the bare
// --sdk-stdio flag is admitted: any other argument is a miswired adapter
// invocation and fails closed instead of serving under surprising flags.
func runSDKStdioCommand(ctx context.Context, args []string) error {
	silenceOTELGlobals()
	if ctx == nil {
		ctx = context.Background()
	}
	for _, arg := range args {
		if arg != sdkStdioFlag {
			fallbackStdioLogger(os.Stderr).WarnContext(ctx, "sdk-stdio arguments rejected",
				slog.String("reason", closedClaimFailureReason(claimReasonRequestInvalid)),
			)
			return errors.New("collector --sdk-stdio takes no other arguments")
		}
	}
	return runSDKStdio(ctx, os.Stdin, os.Stdout)
}

// openProductionSource verifies the pinned backend and opens the activation
// artifact directory, without any database handle.
func openProductionSource(ctx context.Context, cfg Config, tel stdioTelemetry) (Source, error) {
	engine, err := buildEngine(ctx, cfg.Whisper, tel.tracer, tel.instruments, tel.logger)
	if err != nil {
		return nil, err
	}
	return newDirSource(ctx, cfg.ArtifactDir, sourceOptions{
		engine:        engine,
		sourceSystem:  cfg.SourceSystem,
		scopePrefix:   cfg.ScopePrefix,
		maxInputBytes: cfg.MaxInputBytes,
		maxArtifacts:  cfg.MaxArtifacts,
	}, tel.logger)
}

// openStdioSource builds the claim's drain source from validated startup
// configuration. Production verifies the pinned whisper.cpp backend (binary
// and model digests plus the engine version) and opens the activation
// artifact directory; tests inject the stub transcript engine over the same
// source seam.
type openStdioSource func(context.Context, Config, stdioTelemetry) (Source, error)

// serveStdioClaim serves one host claim from stdin and writes one SDK
// result to stdout using isolated OTEL providers suitable for parallel tests.
func serveStdioClaim(
	ctx context.Context,
	stdin io.Reader,
	stdout io.Writer,
	getenv func(string) string,
	openSource openStdioSource,
) error {
	return serveStdioClaimWithOptions(ctx, stdin, stdout, getenv, openSource, stdioRuntimeOptions{
		logWriter:              io.Discard,
		disableGlobalProviders: true,
	})
}

// serveStdioClaimWithOptions serves one host claim from stdin and writes one
// SDK result to stdout. It bootstraps canonical OTEL telemetry, drains the
// activation artifact dir through drainOnce, enforces live producer grants,
// relays in-process metric deltas into Result.Telemetry within the stdout byte
// budget, and flushes telemetry on a cancel-safe context.
func serveStdioClaimWithOptions(
	ctx context.Context,
	stdin io.Reader,
	stdout io.Writer,
	getenv func(string) string,
	openSource openStdioSource,
	opts stdioRuntimeOptions,
) error {
	silenceOTELGlobals()
	if ctx == nil {
		ctx = context.Background()
	}
	logWriter := opts.logWriter
	if logWriter == nil {
		logWriter = os.Stderr
	}
	request, err := decodeStdioRequest(stdin)
	if err != nil {
		fallbackStdioLogger(logWriter).WarnContext(ctx, "sdk-stdio request rejected",
			slog.String("reason", closedClaimFailureReason(claimReasonRequestInvalid)),
		)
		return err
	}
	tracedCtx, rt, claimInst, err := bootstrapStdioTelemetry(ctx, request, getenv, opts)
	if err != nil {
		return err
	}
	defer shutdownTelemetrySafe(tracedCtx, rt)

	claimStart := time.Now()
	claimCtx, claimSpan := rt.Tracer("").Start(tracedCtx, spanMediaTranscriptClaim, trace.WithAttributes(
		attribute.String("media.transcript.component", mediaComponentID),
	))
	outcome := claimOutcomeFailed
	failureReason := claimReasonOther
	var genCount, factCount int
	defer func() {
		safeOutcome := closedClaimOutcome(outcome)
		claimSpan.SetAttributes(
			attribute.String("media.transcript.claim_outcome", safeOutcome),
			attribute.Int("media.transcript.generations", genCount),
			attribute.Int("media.transcript.facts", factCount),
		)
		if safeOutcome == claimOutcomeFailed || safeOutcome == claimOutcomeGrantDenied {
			safeReason := closedClaimFailureReason(failureReason)
			claimSpan.SetAttributes(attribute.String("media.transcript.failure_reason", safeReason))
			claimSpan.SetStatus(codes.Error, safeReason)
		}
		claimSpan.End()
	}()

	cfg, err := loadMediaImportConfig(getenv)
	if err != nil {
		failureReason = claimReasonConfigInvalid
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio configuration rejected",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return err
	}
	if !cfg.Enabled {
		failureReason = claimReasonDisabled
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio collector disabled",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return fmt.Errorf("media import satellite is disabled without %s=true", envEnabled)
	}
	manifest, err := loadMediaSDKManifest()
	if err != nil {
		failureReason = claimReasonManifestInvalid
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio manifest invalid",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("sdk-stdio decodes embedded manifest failed")
	}
	contract, err := sdkContractForManifest(manifest)
	if err != nil {
		failureReason = claimReasonManifestInvalid
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio manifest contract invalid",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("sdk-stdio manifest contract invalid")
	}
	validator := sdkcollector.NewValidator(contract)
	grantHome := ""
	if getenv != nil {
		grantHome = strings.TrimSpace(getenv(componentHomeEnv))
	}
	grants := liveProducerGrants(grantHome)
	governed := componentgrant.DocumentationGovernedKinds()
	now := time.Now().UTC()
	if err := manifest.ValidateWithGrantsAt(grants, governed, now); err != nil {
		outcome = claimOutcomeGrantDenied
		failureReason = claimReasonGrantDenied
		claimInst.record(context.WithoutCancel(claimCtx), outcome, time.Since(claimStart))
		return denyStdioClaim(claimCtx, stdout, validator, request, rt, grantDenyActivation, opts.maxResultBytes)
	}
	whisperInst, err := whispercpp.NewInstruments(rt.Meter(""))
	if err != nil {
		failureReason = claimReasonInstrumentsFailed
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio whisper instruments initialization failed",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("initialize whisper telemetry instruments failed")
	}
	src, err := openSource(claimCtx, cfg, stdioTelemetry{
		meter:       rt.Meter(""),
		tracer:      rt.Tracer(""),
		instruments: whisperInst,
		logger:      rt.Logger,
	})
	if err != nil {
		failureReason = claimReasonSourceOpenFailed
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio source open failed",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("open media import source failed")
	}
	capture := &captureCommitter{}
	generations, _, err := drainOnce(claimCtx, src, capture, rt.Logger)
	if err != nil {
		failureReason = classifyDrainFailureReason(err)
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio drain failed",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		if errors.Is(err, context.Canceled) {
			return fmt.Errorf("media import drain canceled: %w", context.Canceled)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("media import drain timed out: %w", context.DeadlineExceeded)
		}
		return errors.New("media import drain failed")
	}
	if opts.afterDrain != nil {
		opts.afterDrain(claimCtx)
	}
	for _, envelopes := range capture.facts {
		for _, envelope := range envelopes {
			allowed, _ := componentgrant.EvaluateEmission(
				grants,
				governed,
				manifest.Metadata.ID,
				manifest.Metadata.Version,
				envelope.FactKind,
				envelope.SchemaVersion,
				manifest.Spec.CollectorKinds,
				now,
			)
			if !allowed {
				outcome = claimOutcomeGrantDenied
				failureReason = claimReasonGrantDenied
				claimInst.record(context.WithoutCancel(claimCtx), outcome, time.Since(claimStart))
				return denyStdioClaim(claimCtx, stdout, validator, request, rt, grantDenyEmission, opts.maxResultBytes)
			}
		}
	}
	result, err := ackResult(request, capture, generations)
	if err != nil {
		failureReason = claimReasonResultInvalid
		claimInst.record(context.WithoutCancel(claimCtx), claimOutcomeFailed, time.Since(claimStart))
		rt.Logger.WarnContext(claimCtx, "sdk-stdio result projection failed",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("project claim result failed")
	}
	genCount = generations
	factCount = len(result.Facts)
	if generations == 0 {
		outcome = claimOutcomeUnchanged
	} else {
		outcome = claimOutcomeCompleted
	}
	claimInst.record(context.WithoutCancel(claimCtx), outcome, time.Since(claimStart))
	result.Telemetry = collectTelemetrySafe(claimCtx, rt)

	staged, err := stageStdioResultWithinBudget(context.WithoutCancel(claimCtx), &result, opts.maxResultBytes, rt.Logger)
	if err != nil {
		outcome = claimOutcomeFailed
		failureReason = claimReasonResultOverBudget
		rt.Logger.WarnContext(context.WithoutCancel(claimCtx), "sdk-stdio result exceeds byte budget",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return err
	}
	if _, err := validator.ValidateResult(result); err != nil {
		outcome = claimOutcomeFailed
		failureReason = claimReasonResultInvalid
		rt.Logger.WarnContext(context.WithoutCancel(claimCtx), "sdk-stdio result validation failed",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("validate claim result against SDK contract failed")
	}
	if _, err := stdout.Write(staged); err != nil {
		outcome = claimOutcomeFailed
		failureReason = claimReasonEncodeFailed
		rt.Logger.WarnContext(context.WithoutCancel(claimCtx), "sdk-stdio result write failed",
			slog.String("reason", closedClaimFailureReason(failureReason)),
		)
		return errors.New("write claim result failed")
	}
	return nil
}

// denyStdioClaim acks a deterministic grant denial as a terminal result with
// zero docfacts. The bounded reason is logged for the operator; the ack itself
// carries only the bounded failure class, so no grant material or payload ever
// reaches the wire.
func denyStdioClaim(
	ctx context.Context,
	stdout io.Writer,
	validator sdkcollector.Validator,
	request sdkStdioRequest,
	rt *sdkotel.CollectorRuntime,
	reason string,
	maxResultBytes int64,
) error {
	if rt != nil && rt.Logger != nil {
		rt.Logger.WarnContext(ctx, "sdk-stdio grant denied",
			slog.String("reason", closedGrantDenyReason(reason)),
			slog.String(whispercpp.LogKeyFailureClass, grantDeniedFailureClass),
		)
	}
	result := sdkcollector.Result{
		ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
		State:           sdkcollector.ResultTerminal,
		Claim:           request.Claim,
		Generation: sdkcollector.Generation{
			ID:         request.Claim.GenerationID,
			ObservedAt: time.Now().UTC(),
		},
		Statuses:  []sdkcollector.Status{{Class: sdkcollector.StatusFailure, FailureClass: grantDeniedFailureClass}},
		Telemetry: collectTelemetrySafe(ctx, rt),
	}
	var logger *slog.Logger
	if rt != nil {
		logger = rt.Logger
	}
	staged, err := stageStdioResultWithinBudget(context.WithoutCancel(ctx), &result, maxResultBytes, logger)
	if err != nil {
		if logger != nil {
			logger.WarnContext(context.WithoutCancel(ctx), "sdk-stdio denial result exceeds byte budget",
				slog.String("reason", closedClaimFailureReason(claimReasonResultOverBudget)),
			)
		}
		return err
	}
	if _, err := validator.ValidateResult(result); err != nil {
		if logger != nil {
			logger.WarnContext(context.WithoutCancel(ctx), "sdk-stdio denial result validation failed",
				slog.String("reason", closedClaimFailureReason(claimReasonResultInvalid)),
			)
		}
		return errors.New("sdk-stdio denial fails SDK validation")
	}
	if _, err := stdout.Write(staged); err != nil {
		if logger != nil {
			logger.WarnContext(context.WithoutCancel(ctx), "sdk-stdio denial result write failed",
				slog.String("reason", closedClaimFailureReason(claimReasonEncodeFailed)),
			)
		}
		return errors.New("write denial claim result failed")
	}
	return nil
}
