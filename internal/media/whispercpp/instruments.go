// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package whispercpp

import (
	"fmt"

	"github.com/eshu-hq/eshu-sdk/runtimecontract/telemetrycontract"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Span and dimension names mirror core telemetry at extraction so dashboards
// keep working; values come from the SDK telemetry contract.
const (
	SpanMediaTranscriptEngineRun = telemetrycontract.SpanMediaTranscriptEngineRun
	SpanMediaTranscriptExtract   = telemetrycontract.SpanMediaTranscriptExtract

	MetricDimensionOutcome = telemetrycontract.MetricDimensionOutcome
	MetricDimensionKind    = telemetrycontract.MetricDimensionKind
	MetricDimensionStatus  = telemetrycontract.MetricDimensionStatus

	LogKeyFailureClass = telemetrycontract.LogKeyFailureClass

	PhaseParsing = telemetrycontract.PhaseParsing
)

// EventAttr returns an event_name attribute for structured logging.
var EventAttr = telemetrycontract.EventAttr

// PhaseAttr returns a pipeline_phase attribute for structured logging.
var PhaseAttr = telemetrycontract.PhaseAttr

// FailureClassAttr returns a failure_class attribute for structured logging.
var FailureClassAttr = telemetrycontract.FailureClassAttr

// AttrOutcome returns an outcome attribute for metric recording.
func AttrOutcome(v string) attribute.KeyValue {
	return attribute.String(MetricDimensionOutcome, v)
}

// Instruments holds the media-transcript OTEL instruments. Metric names and
// descriptions match core instruments_media_transcript.go exactly.
type Instruments struct {
	MediaTranscriptEngineRuns       metric.Int64Counter
	MediaTranscriptEngineDuration   metric.Float64Histogram
	MediaTranscriptEngineSegments   metric.Int64Counter
	MediaTranscriptExtractions      metric.Int64Counter
	MediaTranscriptRedactedSegments metric.Int64Counter
}

var mediaTranscriptEngineBuckets = []float64{
	0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600, 1200,
}

// NewInstruments registers the media-transcript instruments on meter.
func NewInstruments(meter metric.Meter) (*Instruments, error) {
	inst := &Instruments{}
	var err error
	inst.MediaTranscriptEngineRuns, err = meter.Int64Counter(
		"eshu_dp_media_transcript_engine_runs_total",
		metric.WithDescription("Local media transcript engine runs by closed outcome: completed, no_speech, timeout, canceled, resource_limit_exceeded, unsupported_format, malformed_media, malformed_output, or engine_failed"),
	)
	if err != nil {
		return nil, fmt.Errorf("register MediaTranscriptEngineRuns counter: %w", err)
	}
	inst.MediaTranscriptEngineDuration, err = meter.Float64Histogram(
		"eshu_dp_media_transcript_engine_duration_seconds",
		metric.WithDescription("Wall-clock seconds for one local media transcript engine run, from input validation through output parsing, by closed outcome"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(mediaTranscriptEngineBuckets...),
	)
	if err != nil {
		return nil, fmt.Errorf("register MediaTranscriptEngineDuration histogram: %w", err)
	}
	inst.MediaTranscriptEngineSegments, err = meter.Int64Counter(
		"eshu_dp_media_transcript_engine_segments_total",
		metric.WithDescription("Transcript segments returned by a local media transcript engine, by closed kind: kept or non_speech_dropped"),
	)
	if err != nil {
		return nil, fmt.Errorf("register MediaTranscriptEngineSegments counter: %w", err)
	}
	inst.MediaTranscriptExtractions, err = meter.Int64Counter(
		"eshu_dp_media_transcript_extractions_total",
		metric.WithDescription("Media transcript extractions by closed transcript_status (completed, no_text, no_speech, skipped, failed), counted by the caller"),
	)
	if err != nil {
		return nil, fmt.Errorf("register MediaTranscriptExtractions counter: %w", err)
	}
	inst.MediaTranscriptRedactedSegments, err = meter.Int64Counter(
		"eshu_dp_media_transcript_redacted_segments_total",
		metric.WithDescription("Transcript segments whose text was redacted before documentation facts were built"),
	)
	if err != nil {
		return nil, fmt.Errorf("register MediaTranscriptRedactedSegments counter: %w", err)
	}
	return inst, nil
}
