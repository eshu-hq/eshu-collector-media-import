// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

// Package componentgrant mirrors eshu internal/component grant semantics at
// extraction, read-only; core remains authority.
//
// The package reads core-issued producer grants from the component registry
// home without ever writing registry state, validates the embedded component
// manifest against live grants, and re-checks every drained envelope before
// it is acked. The governed-kind set is closed to the two documentation
// kinds this satellite emits (documentation_document 1.0.0 and
// documentation_section 1.1.0); any other emittedFacts kind is denied.
//
// Payload schema refs: core validates payloadSchemaRef against the
// factschema fixture-pack allowlist (fixturepack.SchemaFor). This satellite
// enforces only the canonical identifier shape and leaves the allowlist
// verdict to core, which remains authority on install and activation.
package componentgrant
