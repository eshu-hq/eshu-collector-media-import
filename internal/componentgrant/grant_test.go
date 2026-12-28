// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package componentgrant

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var testNow = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func liveGrant() ProducerGrant {
	return ProducerGrant{
		ProducerID:     "dev.eshu.collector.media_import",
		Version:        "0.1.0",
		Kind:           "documentation_document",
		SchemaVersions: []string{"1.0.0"},
		Scope:          "documentation",
		ExpiresAt:      testNow.Add(time.Hour),
	}
}

func TestEvaluateEmissionMatrix(t *testing.T) {
	t.Parallel()
	producer := "dev.eshu.collector.media_import"
	scopes := []string{"documentation"}
	cases := []struct {
		name    string
		mutate  func(*ProducerGrant)
		version string
		kind    string
		schema  string
		want    bool
	}{
		{name: "live grant allows", version: "0.1.0", kind: "documentation_document", schema: "1.0.0", want: true},
		{name: "revoked denies", mutate: func(g *ProducerGrant) { g.Revoked = true }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "expired denies", mutate: func(g *ProducerGrant) { g.ExpiresAt = testNow.Add(-time.Hour) }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "zero time denies", mutate: func(g *ProducerGrant) { g.ExpiresAt = time.Time{} }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "boundary equality denies", mutate: func(g *ProducerGrant) { g.ExpiresAt = testNow }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "v prefix on grant", mutate: func(g *ProducerGrant) { g.Version = "v0.1.0" }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0", want: true},
		{name: "v prefix on manifest", version: "v0.1.0", kind: "documentation_document", schema: "1.0.0", want: true},
		{name: "wrong producer denies", mutate: func(g *ProducerGrant) { g.ProducerID = "dev.other" }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "wrong version denies", version: "0.2.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "wrong scope denies", mutate: func(g *ProducerGrant) { g.Scope = "git" }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "empty scope denies", mutate: func(g *ProducerGrant) { g.Scope = "" }, version: "0.1.0", kind: "documentation_document", schema: "1.0.0"},
		{name: "wrong kind denies", version: "0.1.0", kind: "documentation_section", schema: "1.1.0"},
		{name: "wrong schema denies", version: "0.1.0", kind: "documentation_document", schema: "9.9.9"},
		{name: "ungoverned kind denies", version: "0.1.0", kind: "dev.example.thing", schema: "1.0.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			grant := liveGrant()
			if tc.mutate != nil {
				tc.mutate(&grant)
			}
			allowed, _ := EvaluateEmission(
				[]ProducerGrant{grant}, producer, tc.version,
				tc.kind, tc.schema, scopes, testNow,
			)
			if allowed != tc.want {
				t.Fatalf("allowed = %v, want %v", allowed, tc.want)
			}
		})
	}
}

// TestGovernedVersionDeniesNonGovernedSchemaEvenWhenGrantCoversIt proves a
// live grant covering a non-governed schema version ("9.9.9") cannot
// authorize emission or manifest validation: the governed version gate in
// EvaluateEmission and validateGovernedKind denies before grant coverage.
func TestGovernedVersionDeniesNonGovernedSchemaEvenWhenGrantCoversIt(t *testing.T) {
	t.Parallel()
	grant := liveGrant()
	grant.SchemaVersions = []string{"9.9.9"}
	grants := []ProducerGrant{grant}
	allowed, governed := EvaluateEmission(
		grants, "dev.eshu.collector.media_import", "0.1.0",
		"documentation_document", "9.9.9", []string{"documentation"}, testNow,
	)
	if allowed || !governed {
		t.Fatalf("EvaluateEmission(9.9.9 with covering grant) = (%v,%v), want (false,true)", allowed, governed)
	}
	manifest := validManifest()
	manifest.Spec.EmittedFacts[0].SchemaVersions = []string{"9.9.9"}
	// Section grant also present so only the 9.9.9 document family can fail.
	grants = append(grants, ProducerGrant{
		ProducerID:     "dev.eshu.collector.media_import",
		Version:        "0.1.0",
		Kind:           "documentation_section",
		SchemaVersions: []string{"1.1.0"},
		Scope:          "documentation",
		ExpiresAt:      testNow.Add(time.Hour),
	})
	if err := manifest.ValidateWithGrantsAt(grants, testNow); err == nil {
		t.Fatal("ValidateWithGrantsAt(9.9.9 with covering grant) succeeded, want denial")
	}
}

func writeRegistry(t *testing.T, home, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, "registry.json"), []byte(body), 0o600); err != nil {
		t.Fatalf("write registry: %v", err)
	}
}

func TestLiveGrantsFailClosed(t *testing.T) {
	t.Parallel()
	for _, home := range []string{"", ".", "   "} {
		if got := LiveGrants(home); len(got) != 0 {
			t.Fatalf("LiveGrants(%q) = %d grants, want 0", home, len(got))
		}
	}
	// Missing file denies.
	if got := LiveGrants(t.TempDir()); len(got) != 0 {
		t.Fatalf("missing registry = %d grants, want 0", len(got))
	}
	// Corrupt JSON denies.
	home := t.TempDir()
	writeRegistry(t, home, "{not json")
	if got := LiveGrants(home); len(got) != 0 {
		t.Fatalf("corrupt registry = %d grants, want 0", len(got))
	}
}

func TestLiveGrantsCoreFixture(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	// Literal core-written shape: components field present, grants nested.
	writeRegistry(t, home, `{
  "components": [
    {"id": "dev.eshu.collector.media_import", "name": "x", "publisher": "eshu-hq",
     "version": "0.1.0", "manifest_path": "p", "manifest_digest": "d",
     "verified": true, "trust_mode": "local", "installed_at": "2026-01-01T00:00:00Z"}
  ],
  "grants": [
    {"producer_id": "dev.eshu.collector.media_import", "version": "0.1.0",
     "kind": "documentation_document", "schema_versions": ["1.0.0"],
     "scope": "documentation", "expires_at": "2027-01-01T00:00:00Z", "revoked": false}
  ]
}`)
	grants := LiveGrants(home)
	if len(grants) != 1 || grants[0].Kind != "documentation_document" {
		t.Fatalf("grants = %+v, want one document grant", grants)
	}
	allowed, governed := EvaluateEmission(grants,
		"dev.eshu.collector.media_import", "0.1.0",
		"documentation_document", "1.0.0", []string{"documentation"}, testNow)
	if !allowed || !governed {
		t.Fatalf("EvaluateEmission = (%v,%v), want (true,true)", allowed, governed)
	}
}

func TestValidateWithGrantsClosedSet(t *testing.T) {
	t.Parallel()
	manifest := validManifest()
	grants := []ProducerGrant{liveGrant(), {
		ProducerID:     "dev.eshu.collector.media_import",
		Version:        "0.1.0",
		Kind:           "documentation_section",
		SchemaVersions: []string{"1.1.0"},
		Scope:          "documentation",
		ExpiresAt:      testNow.Add(time.Hour),
	}}
	if err := manifest.ValidateWithGrantsAt(grants, testNow); err != nil {
		t.Fatalf("valid manifest: %v", err)
	}
	// No grants denies.
	if err := manifest.ValidateWithGrantsAt(nil, testNow); err == nil {
		t.Fatal("grant-less manifest validated, want denial")
	}
	// Ungoverned kind denies even with grants.
	bad := validManifest()
	bad.Spec.EmittedFacts = append(bad.Spec.EmittedFacts, FactFamily{
		Kind:             "dev.example.thing",
		SchemaVersions:   []string{"1.0.0"},
		SourceConfidence: []string{"observed"},
	})
	if err := bad.ValidateWithGrantsAt(grants, testNow); err == nil {
		t.Fatal("ungoverned kind validated, want denial")
	}
	// Bad artifact denies.
	badArt := validManifest()
	badArt.Spec.Artifacts[0].Image = "ghcr.io/x/y:latest"
	if err := badArt.ValidateWithGrantsAt(grants, testNow); err == nil {
		t.Fatal("non-digest artifact validated, want denial")
	}
}

func TestArtifactValidateRejectsMultiAtAndEmptyRepo(t *testing.T) {
	t.Parallel()
	const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, image := range []string{
		"ghcr.io/eshu-hq/eshu-collector-media-import@evil.registry/attacker/img@sha256:" + hex64,
		"@sha256:" + hex64,
		"ghcr.io/eshu-hq/eshu-collector-media-import @sha256:" + hex64,
	} {
		artifact := Artifact{Platform: "linux/amd64", Image: image}
		if err := artifact.Validate(); err == nil {
			t.Fatalf("Artifact.Validate(%q) succeeded, want denial", image)
		}
		manifest := validManifest()
		manifest.Spec.Artifacts[0].Image = image
		grants := []ProducerGrant{liveGrant(), {
			ProducerID:     "dev.eshu.collector.media_import",
			Version:        "0.1.0",
			Kind:           "documentation_section",
			SchemaVersions: []string{"1.1.0"},
			Scope:          "documentation",
			ExpiresAt:      testNow.Add(time.Hour),
		}}
		if err := manifest.ValidateWithGrantsAt(grants, testNow); err == nil {
			t.Fatalf("ValidateWithGrantsAt with artifact %q succeeded, want denial", image)
		}
	}
}

func validManifest() Manifest {
	const img = "ghcr.io/eshu-hq/eshu-collector-media-import@sha256:bae515ec1b7543696a1641eccbfa7c5e6c73220702573c54690f771eee455ce4"
	return Manifest{
		APIVersion: "eshu.dev/v1alpha1",
		Kind:       "ComponentPackage",
		Metadata: Metadata{
			ID: "dev.eshu.collector.media_import", Name: "Media",
			Publisher: "eshu-hq", Version: "0.1.0",
		},
		Spec: Spec{
			CompatibleCore: ">=0.0.5 <0.2.0",
			ComponentType:  "collector",
			CollectorKinds: []string{"documentation"},
			Runtime: RuntimeContract{
				SDKProtocol: "collector-sdk/v1alpha1", Adapter: "process",
			},
			Artifacts: []Artifact{{Platform: "linux/amd64", Image: img}},
			EmittedFacts: []FactFamily{
				{Kind: "documentation_document", SchemaVersions: []string{"1.0.0"}, SourceConfidence: []string{"observed"}},
				{Kind: "documentation_section", SchemaVersions: []string{"1.1.0"}, SourceConfidence: []string{"observed"}},
			},
		},
	}
}
