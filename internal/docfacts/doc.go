// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

// Package docfacts owns the satellite-local documentation fact shapes:
// typed document/section payloads, stable IDs, payload encoding through the
// SDK factschema encoders, and projection onto the collector SDK wire shape.
// It mirrors Eshu core's documentation fact payloads and fact envelope
// projection as of extraction, so emitted facts stay byte-identical; core
// remains authority.
package docfacts
