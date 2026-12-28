// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package componentgrant

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eshu-hq/eshu-collector-media-import/internal/docfacts"
)

// ProducerGrant is the core-issued authorization for a first-party producer
// to emit an approved core-owned fact kind. JSON tags match core exactly.
type ProducerGrant struct {
	ProducerID     string    `json:"producer_id"`
	Version        string    `json:"version"`
	Kind           string    `json:"kind"`
	SchemaVersions []string  `json:"schema_versions"`
	Scope          string    `json:"scope"`
	ExpiresAt      time.Time `json:"expires_at"`
	Revoked        bool      `json:"revoked"`
}

type registryGrants struct {
	Grants []ProducerGrant `json:"grants,omitempty"`
}

// LiveGrants reads producer grants from <home>/registry.json, read-only.
// Unknown top-level fields (such as components) are ignored. Every read
// failure — blank home, missing or unreadable file, corrupt JSON — yields
// zero grants so emission denies fail-closed; it never panics and never
// writes the registry.
func LiveGrants(home string) []ProducerGrant {
	cleaned := filepath.Clean(strings.TrimSpace(home))
	if cleaned == "" || cleaned == "." {
		return nil
	}
	// #nosec G304 -- home is the operator-provided ESHU_COMPONENT_HOME; the
	// file name is the fixed registry.json and the read is read-only.
	raw, err := os.ReadFile(filepath.Join(cleaned, "registry.json"))
	if err != nil {
		return nil
	}
	var state registryGrants
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil
	}
	return append([]ProducerGrant(nil), state.Grants...)
}

// normalizeSemver canonicalizes a version for identity comparison: trim
// surrounding whitespace and ensure a single leading v.
func normalizeSemver(version string) string {
	trimmed := strings.TrimSpace(version)
	if strings.HasPrefix(trimmed, "v") {
		return trimmed
	}
	return "v" + trimmed
}

// GovernedSchemaVersion returns the governed schema version for kind, or
// false when kind is outside the closed governed set.
func GovernedSchemaVersion(kind string) (string, bool) {
	switch strings.TrimSpace(kind) {
	case docfacts.DocumentFactKind:
		return docfacts.FactSchemaVersion, true
	case docfacts.SectionFactKind:
		return docfacts.SectionFactSchemaVersion, true
	default:
		return "", false
	}
}

// EvaluateEmission reports whether grants authorize one emitted fact.
// Only the two governed kinds can be authorized, only at their governed
// schema versions; any other kind or version fails closed
// (allowed=false, governed=true).
func EvaluateEmission(
	grants []ProducerGrant,
	producerID, version, kind, schemaVersion string,
	scopes []string,
	now time.Time,
) (allowed, governed bool) {
	trimmed := strings.TrimSpace(kind)
	governedVersion, ok := GovernedSchemaVersion(trimmed)
	if !ok || schemaVersion != governedVersion {
		return false, true
	}
	covered := grantedKinds(producerID, version, scopes, grants, now)
	for _, coveredVersion := range covered[trimmed] {
		if coveredVersion == schemaVersion {
			return true, true
		}
	}
	return false, true
}

// grantedKinds indexes live grants matching a manifest identity. A grant
// binds only when it is not revoked, now is strictly before ExpiresAt (zero
// time and equality are expired), ProducerID is byte-equal, normalized
// versions match, and Scope is one of the declared collector kinds.
func grantedKinds(
	producerID, version string,
	scopes []string,
	grants []ProducerGrant,
	now time.Time,
) map[string][]string {
	granted := make(map[string][]string)
	declared := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if strings.TrimSpace(scope) != "" {
			declared[scope] = true
		}
	}
	for _, grant := range grants {
		if grant.Revoked || !now.Before(grant.ExpiresAt) {
			continue
		}
		if grant.ProducerID != producerID ||
			normalizeSemver(grant.Version) != normalizeSemver(version) {
			continue
		}
		if !declared[grant.Scope] {
			continue
		}
		granted[grant.Kind] = append(granted[grant.Kind], grant.SchemaVersions...)
	}
	return granted
}
