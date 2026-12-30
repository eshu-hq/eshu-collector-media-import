// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
)

// TestDocumentationGrantContract pins consumer-side fail-closed behavior for
// componentgrant.EvaluateEmission and componentgrant.ReadGrants against
// componentgrant.DocumentationGovernedKinds.
func TestDocumentationGrantContract(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	governed := componentgrant.DocumentationGovernedKinds()
	liveGrant := func(kind, version string) componentgrant.ProducerGrant {
		return componentgrant.ProducerGrant{
			ProducerID:     mediaComponentID,
			Version:        "0.1.0",
			Kind:           kind,
			SchemaVersions: []string{version},
			Scope:          "documentation",
			ExpiresAt:      now.Add(time.Hour),
		}
	}

	corruptHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptHome, "registry.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write corrupt registry.json: %v", err)
	}

	cases := []struct {
		name          string
		grants        []componentgrant.ProducerGrant
		kind          string
		schemaVersion string
		scopes        []string
		wantAllowed   bool
		wantGoverned  bool
	}{
		{
			name:          "granted document",
			grants:        []componentgrant.ProducerGrant{liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   true,
			wantGoverned:  true,
		},
		{
			name:          "granted section",
			grants:        []componentgrant.ProducerGrant{liveGrant(docfacts.SectionFactKind, docfacts.SectionFactSchemaVersion)},
			kind:          docfacts.SectionFactKind,
			schemaVersion: docfacts.SectionFactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   true,
			wantGoverned:  true,
		},
		{
			name: "revoked grant denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.Revoked = true
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name: "expired grant denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.ExpiresAt = now.Add(-time.Second)
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name: "expiry boundary now == expires_at denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.ExpiresAt = now
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name: "scope mismatch denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.Scope = "repository"
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name:          "wrong schema version denied",
			grants:        []componentgrant.ProducerGrant{liveGrant(docfacts.SectionFactKind, "1.0.0")},
			kind:          docfacts.SectionFactKind,
			schemaVersion: "1.0.0",
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name:          "non-governed kind denied",
			grants:        []componentgrant.ProducerGrant{liveGrant("other_fact", "1.0.0")},
			kind:          "other_fact",
			schemaVersion: "1.0.0",
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  false,
		},
		{
			name:          "nil grants denied",
			grants:        nil,
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name:          "unreadable grant home denied",
			grants:        componentgrant.ReadGrants(corruptHome),
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			allowed, isGoverned := componentgrant.EvaluateEmission(
				tc.grants,
				governed,
				mediaComponentID,
				"0.1.0",
				tc.kind,
				tc.schemaVersion,
				tc.scopes,
				now,
			)
			if allowed != tc.wantAllowed || isGoverned != tc.wantGoverned {
				t.Fatalf("EvaluateEmission = (%v, %v), want (%v, %v)", allowed, isGoverned, tc.wantAllowed, tc.wantGoverned)
			}
		})
	}
}
