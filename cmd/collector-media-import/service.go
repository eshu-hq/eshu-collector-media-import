// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/eshu-hq/eshu-collector-media-import/internal/media/whispercpp"
	"go.opentelemetry.io/otel/trace"
)

// buildEngine verifies the pinned whisper.cpp installation and returns the
// backend. Provider signals are attached before verification so the Extract
// wrapper emits extraction telemetry on this path. Any mismatch is a startup
// error, never a fallback to another engine: there is no default engine and
// no fixture fallback on this path.
func buildEngine(
	ctx context.Context,
	cfg whispercpp.Config,
	tracer trace.Tracer,
	instruments *whispercpp.Instruments,
	logger *slog.Logger,
) (*whispercpp.Engine, error) {
	cfg.Tracer = tracer
	cfg.Instruments = instruments
	cfg.Logger = logger
	engine, err := whispercpp.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("verify pinned whisper.cpp backend: %w", err)
	}
	if logger != nil {
		logger.InfoContext(ctx, "media import engine verified",
			"engine_version", cfg.EngineVersion,
		)
	}
	return engine, nil
}
