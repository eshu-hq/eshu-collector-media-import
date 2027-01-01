// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
	"gopkg.in/yaml.v3"
)

// seedImagePattern is the only artifact image shape the manifest may pin:
// this component's seed repository addressed by a full sha256 content digest.
// The digest value itself is whatever the release pipeline published, so the
// test checks shape, not bytes.
var seedImagePattern = regexp.MustCompile(`^` + regexp.QuoteMeta(mediaSeedImageRepo) + `@sha256:([0-9a-f]{64})$`)

// zeroDigest is the all-zero placeholder a pin fill must never leave behind.
var zeroDigest = strings.Repeat("0", 64)

// loadSeedManifest decodes the authored component manifest without
// producer-grant context: documentation_document and documentation_section
// are core-owned, so grant admission happens in the host registry flow, not
// in this structural contract test.
func loadSeedManifest(t *testing.T) componentgrant.Manifest {
	t.Helper()
	raw, err := os.ReadFile("../../manifest.yaml")
	if err != nil {
		t.Fatalf("read manifest.yaml: %v", err)
	}
	var manifest componentgrant.Manifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode manifest.yaml: %v", err)
	}
	return manifest
}

// TestSeedManifestIdentity proves the authored manifest carries the pinned
// seed identity: the media-import component id and display name at version
// 0.1.0 serving the documentation collector kind.
func TestSeedManifestIdentity(t *testing.T) {
	t.Parallel()

	manifest := loadSeedManifest(t)
	if manifest.APIVersion != "eshu.dev/v1alpha1" {
		t.Fatalf("apiVersion = %q, want eshu.dev/v1alpha1", manifest.APIVersion)
	}
	if manifest.Kind != "ComponentPackage" {
		t.Fatalf("kind = %q, want ComponentPackage", manifest.Kind)
	}
	if manifest.Metadata.ID != "dev.eshu.collector.media-import" {
		t.Fatalf("metadata.id = %q, want dev.eshu.collector.media-import", manifest.Metadata.ID)
	}
	if manifest.Metadata.ID != mediaComponentID {
		t.Fatalf("metadata.id = %q, want the seed identity %q", manifest.Metadata.ID, mediaComponentID)
	}
	if manifest.Spec.CompatibleCore != ">=0.1.1 <0.2.0" {
		t.Fatalf("compatibleCore = %q, want %q", manifest.Spec.CompatibleCore, ">=0.1.1 <0.2.0")
	}
	if manifest.Metadata.Name != "Media-import transcription collector" {
		t.Fatalf("metadata.name = %q, want Media-import transcription collector", manifest.Metadata.Name)
	}
	if manifest.Metadata.Version != "0.1.0" {
		t.Fatalf("metadata.version = %q, want 0.1.0", manifest.Metadata.Version)
	}
	if len(manifest.Spec.CollectorKinds) != 1 || manifest.Spec.CollectorKinds[0] != "documentation" {
		t.Fatalf("collectorKinds = %q, want exactly [documentation]", manifest.Spec.CollectorKinds)
	}
}

// TestSeedManifestRuntime proves the manifest declares the satellite wire
// contract the stdio adapter speaks: collector-sdk/v1alpha1 over a process
// adapter.
func TestSeedManifestRuntime(t *testing.T) {
	t.Parallel()

	manifest := loadSeedManifest(t)
	if manifest.Spec.Runtime.SDKProtocol != "collector-sdk/v1alpha1" {
		t.Fatalf("runtime.sdkProtocol = %q, want collector-sdk/v1alpha1", manifest.Spec.Runtime.SDKProtocol)
	}
	if manifest.Spec.Runtime.Adapter != "process" {
		t.Fatalf("runtime.adapter = %q, want process", manifest.Spec.Runtime.Adapter)
	}
}

// TestSeedManifestArtifactPinsDigestImage proves the manifest pins exactly
// one seed image per platform, each this component's repository at a full,
// non-zero sha256 content digest: the host launches these bytes and nothing
// else.
func TestSeedManifestArtifactPinsDigestImage(t *testing.T) {
	t.Parallel()

	manifest := loadSeedManifest(t)
	seen := map[string]int{"linux/amd64": 0, "linux/arm64": 0}
	if len(manifest.Spec.Artifacts) != len(seen) {
		t.Fatalf("artifacts = %d, want exactly %d pinned seed images", len(manifest.Spec.Artifacts), len(seen))
	}
	for _, artifact := range manifest.Spec.Artifacts {
		if err := artifact.Validate(); err != nil {
			t.Fatalf("artifact %q fails the digest gate: %v", artifact.Platform, err)
		}
		if _, ok := seen[artifact.Platform]; !ok {
			t.Fatalf("artifact platform %q is not a pinned seed platform", artifact.Platform)
		}
		seen[artifact.Platform]++
		match := seedImagePattern.FindStringSubmatch(artifact.Image)
		if match == nil {
			t.Fatalf("artifact image %q is not %s@sha256:<64 lowercase hex>", artifact.Image, mediaSeedImageRepo)
		}
		if match[1] == zeroDigest {
			t.Fatalf("artifact image %q carries the all-zero placeholder digest", artifact.Image)
		}
	}
	for platform, count := range seen {
		if count != 1 {
			t.Fatalf("artifact platform %q appears %d times, want exactly 1", platform, count)
		}
	}
}

// TestSeedManifestEmittedFacts proves the manifest declares exactly the
// transcript families the drain emits, at the schema versions the registry
// governs: documentation_document 1.0.0 plus documentation_section 1.1.0.
func TestSeedManifestEmittedFacts(t *testing.T) {
	t.Parallel()

	manifest := loadSeedManifest(t)
	type family struct {
		kind     string
		versions []string
	}
	want := []family{
		{kind: "documentation_document", versions: []string{"1.0.0"}},
		{kind: "documentation_section", versions: []string{"1.1.0"}},
	}
	if len(manifest.Spec.EmittedFacts) != len(want) {
		t.Fatalf("emittedFacts = %+v, want exactly %d families", manifest.Spec.EmittedFacts, len(want))
	}
	for i, w := range want {
		got := manifest.Spec.EmittedFacts[i]
		if got.Kind != w.kind {
			t.Fatalf("emittedFacts[%d].kind = %q, want %q", i, got.Kind, w.kind)
		}
		if got.PayloadSchemaRef != w.kind {
			t.Fatalf("emittedFacts[%d].payloadSchemaRef = %q, want the kind-keyed fixture-pack ref %q", i, got.PayloadSchemaRef, w.kind)
		}
		if len(got.SchemaVersions) != len(w.versions) {
			t.Fatalf("emittedFacts[%d].schemaVersions = %q, want %q", i, got.SchemaVersions, w.versions)
		}
		for j, version := range w.versions {
			if got.SchemaVersions[j] != version {
				t.Fatalf("emittedFacts[%d].schemaVersions = %q, want %q", i, got.SchemaVersions, w.versions)
			}
		}
		if len(got.SourceConfidence) == 0 {
			t.Fatalf("emittedFacts[%d] declares no sourceConfidence", i)
		}
		for _, confidence := range got.SourceConfidence {
			if confidence == string(docfacts.SourceConfidenceUnknown) {
				t.Fatalf("emittedFacts[%d] declares unknown confidence for new component output", i)
			}
		}
	}
	// The reducer contract is registry-derived and kind-global: both
	// documentation kinds carry ReducerDomain documentation_materialization,
	// so the phases name it. source_evidence_only would be a lie here.
	if phases := manifest.Spec.ConsumerContracts.Reducer.Phases; len(phases) != 1 || phases[0] != "documentation_materialization" {
		t.Fatalf("manifest reducer phases = %q, want [documentation_materialization]", phases)
	}
}
