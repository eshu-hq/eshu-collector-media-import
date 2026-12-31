// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/conformance"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
	"github.com/eshu-hq/eshu-sdk/factschema/fixturepack"
	"gopkg.in/yaml.v3"

	docmedia "github.com/eshu-hq/eshu-collector-media-import/internal/media"
)

const (
	producerFixtureRelPath    = "testdata/conformance/producer-fixture.json"
	producerFixturePinRelPath = "testdata/conformance/producer-fixture.pin.json"
	conformanceModelDigest    = "sha256:a03779c86df3323075f5e796cb2ce5029f00ec8869eee3fdfb897afe36c6d002"
)

var fixedConformanceDeadline = time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC)

func loadConformanceManifest(t *testing.T) conformance.Manifest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.yaml"))
	if err != nil {
		t.Fatalf("read manifest.yaml: %v", err)
	}
	var manifest conformance.Manifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode conformance manifest: %v", err)
	}
	return manifest
}

func mediaCoreFactContext(manifest conformance.Manifest) *conformance.CoreFactContext {
	return &conformance.CoreFactContext{
		ComponentID:      manifest.Metadata.ID,
		ComponentVersion: manifest.Metadata.Version,
		Facts: []conformance.CoreFactAuthorization{
			{
				Kind: docfacts.DocumentFactKind,
				Emissions: []conformance.CoreFactEmission{
					{
						CollectorKind:  "documentation",
						SchemaVersions: []string{docfacts.FactSchemaVersion},
					},
				},
				ReducerPhases:    []string{"documentation_materialization"},
				PayloadSchemaRef: docfacts.DocumentFactKind,
			},
			{
				Kind: docfacts.SectionFactKind,
				Emissions: []conformance.CoreFactEmission{
					{
						CollectorKind:  "documentation",
						SchemaVersions: []string{docfacts.SectionFactSchemaVersion},
					},
				},
				ReducerPhases:    []string{"documentation_materialization"},
				PayloadSchemaRef: docfacts.SectionFactKind,
			},
		},
	}
}

func deterministicConformanceEngineResult() docmedia.EngineResult {
	return docmedia.EngineResult{
		EngineName:    whisperEngineName,
		EngineVersion: whisperEngineVersion,
		ModelName:     "ggml-base.en.bin",
		ModelDigest:   conformanceModelDigest,
		Language:      "en",
		Segments: []docmedia.Segment{
			{
				SegmentID:   "seg-0001",
				Text:        "Review the checkout worker health before the release window.",
				StartMillis: 0,
				EndMillis:   2200,
				Confidence:  0.94,
			},
			{
				SegmentID:   "seg-0002",
				Text:        "Keep deployment notes concise and verify rollback readiness.",
				StartMillis: 2200,
				EndMillis:   4400,
				Confidence:  0.91,
			},
			{
				SegmentID:   "seg-0003",
				Text:        "Contact ops.placeholder@example.test for follow-up.",
				StartMillis: 4400,
				EndMillis:   6600,
				Confidence:  0.89,
			},
		},
	}
}

func conformanceStdioRequest(t *testing.T, manifest conformance.Manifest) []byte {
	t.Helper()
	request := sdkStdioRequest{
		ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
		Contract:        manifest.Contract(),
		Claim: sdkcollector.Claim{
			ComponentID:   manifest.Metadata.ID,
			InstanceID:    "media-import-conformance-1",
			CollectorKind: "documentation",
			SourceSystem:  defaultSourceSystem,
			Scope: sdkcollector.Scope{
				ID:   "media-import-conformance-scope",
				Kind: "documentation_source",
			},
			SourceRunID:  "conformance-run-1",
			GenerationID: "conformance-generation-1",
			WorkItemID:   "conformance-work-1",
			FencingToken: "fence-1",
			Attempt:      1,
			Deadline:     fixedConformanceDeadline,
			ConfigHandle: "component-config:media-import",
		},
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal conformance stdio request: %v", err)
	}
	return raw
}

// collectConformanceResult drives the real --sdk-stdio path (config loader,
// embedded manifest + live producer grant checks, directory scan, WAV
// preflight, media.Extract redaction + envelope emission, post-drain grant
// recheck, SDK contract validation, and JSON serialization) with deterministic
// local WAV and stub-engine inputs and zero network calls.
func collectConformanceResult(t *testing.T, manifest conformance.Manifest) (sdkcollector.Result, error) {
	t.Helper()
	dir := t.TempDir()
	writeArtifact(t, dir, "standup-briefing.wav", encodeWAV(t))
	grantHome := t.TempDir()
	recordMediaGrants(t, grantHome)

	engine := &stubTranscriptEngine{result: deterministicConformanceEngineResult()}
	stdin := bytes.NewReader(conformanceStdioRequest(t, manifest))
	var stdout bytes.Buffer
	if err := serveStdioClaim(
		context.Background(),
		stdin,
		&stdout,
		testGetenv(grantedEnv(dir, grantHome)),
		stubSource(engine),
	); err != nil {
		return sdkcollector.Result{}, err
	}

	result := decodeStdioResult(t, &stdout)
	if result.Telemetry == nil {
		return sdkcollector.Result{}, errors.New("stdio result omitted in-process telemetry")
	}
	if err := result.Telemetry.Validate(); err != nil {
		return sdkcollector.Result{}, err
	}
	// Strip wall-clock claim duration telemetry before canonical fixture
	// comparison; telemetry validity is already asserted above.
	result.Telemetry = nil
	return result, nil
}

func manifestEmittedFactKinds(manifest conformance.Manifest) []string {
	kinds := make([]string, 0, len(manifest.Spec.EmittedFacts))
	for _, family := range manifest.Spec.EmittedFacts {
		kinds = append(kinds, family.Kind)
	}
	sort.Strings(kinds)
	return kinds
}

// TestProducerFixtureConformance proves the real media-import --sdk-stdio
// collector path satisfies the manifest contract, core documentation JSON
// Schemas from fixturepack, share-safety/leak rules, cross-run determinism,
// and the committed producer fixture and SHA-256 pin without any update flag.
func TestProducerFixtureConformance(t *testing.T) {
	t.Parallel()

	manifest := loadConformanceManifest(t)
	contract := manifest.Contract()
	schemas := fixturepack.Schemas()
	reserved := []string{docfacts.DocumentFactKind, docfacts.SectionFactKind}
	coreFacts := mediaCoreFactContext(manifest)

	fixturePath := filepath.Join("..", "..", filepath.FromSlash(producerFixtureRelPath))
	pinPath := filepath.Join("..", "..", filepath.FromSlash(producerFixturePinRelPath))

	committedJSON, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read committed fixture %s: %v", producerFixtureRelPath, err)
	}
	pinRaw, err := os.ReadFile(pinPath)
	if err != nil {
		t.Fatalf("read committed pin %s: %v", producerFixturePinRelPath, err)
	}
	var pin conformance.ProducerFixturePin
	if err := json.Unmarshal(pinRaw, &pin); err != nil {
		t.Fatalf("decode committed pin %s: %v", producerFixturePinRelPath, err)
	}

	var firstCollected sdkcollector.Result
	collectedOnce := false
	artifact, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
		ProducerFixtureOptions: conformance.ProducerFixtureOptions{
			PayloadSchemas:          schemas,
			Contract:                &contract,
			Manifest:                &manifest,
			CoreFacts:               coreFacts,
			ReservedFactKinds:       reserved,
			EnforcePlaceholderHosts: true,
		},
		Collect: func() (sdkcollector.Result, error) {
			res, collectErr := collectConformanceResult(t, manifest)
			if collectErr == nil && !collectedOnce {
				firstCollected = res
				collectedOnce = true
			}
			return res, collectErr
		},
		CommittedJSON:   committedJSON,
		CommittedSHA256: pin.SHA256,
	})
	if err != nil {
		t.Fatalf("producer fixture conformance failed: %v", err)
	}

	if _, err := sdkcollector.NewValidator(contract).ValidateResult(firstCollected); err != nil {
		t.Fatalf("direct SDK validator failed: %v", err)
	}
	if err := conformance.ValidatePayloadSchemas(schemas, firstCollected); err != nil {
		t.Fatalf("direct payload schema validation failed: %v", err)
	}

	wantKinds := manifestEmittedFactKinds(manifest)
	if !reflect.DeepEqual(artifact.FactKinds, wantKinds) {
		t.Fatalf("emitted fact kinds = %v, want manifest kinds %v", artifact.FactKinds, wantKinds)
	}
	wantPin := artifact.Pin(producerFixtureRelPath)
	if !reflect.DeepEqual(pin, wantPin) {
		t.Fatalf("committed pin = %+v, want %+v", pin, wantPin)
	}
	if pin.SchemaVersion != conformance.ProducerFixturePinSchemaVersion {
		t.Fatalf("pin schema_version = %q, want %q", pin.SchemaVersion, conformance.ProducerFixturePinSchemaVersion)
	}
	if bytes.Contains(artifact.CanonicalJSON, []byte("ops.placeholder@example.test")) {
		t.Fatal("canonical fixture leaked redacted email address")
	}

	t.Run("rejects_leaks_and_nondeterminism", func(t *testing.T) {
		t.Parallel()
		baseOpts := conformance.ProducerFixtureOptions{
			PayloadSchemas:          schemas,
			Contract:                &contract,
			Manifest:                &manifest,
			CoreFacts:               coreFacts,
			ReservedFactKinds:       reserved,
			EnforcePlaceholderHosts: true,
		}
		// Loopback URL leak in payload must fail closed.
		loopbackRes := firstCollected
		loopbackFacts := append([]sdkcollector.Fact(nil), firstCollected.Facts...)
		badPayload := maps.Clone(loopbackFacts[0].Payload)
		badPayload["title"] = "http://127.0.0.1:8080/internal"
		loopbackFacts[0].Payload = badPayload
		loopbackRes.Facts = loopbackFacts
		if _, err := conformance.RecordProducerFixture(loopbackRes, baseOpts); err == nil {
			t.Fatal("expected loopback URL leak to be rejected")
		}

		// Non-deterministic repeated Collect must fail closed.
		call := 0
		if _, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
			ProducerFixtureOptions: baseOpts,
			Collect: func() (sdkcollector.Result, error) {
				call++
				res, collectErr := collectConformanceResult(t, manifest)
				if collectErr != nil {
					return res, collectErr
				}
				if call == 2 {
					res.Claim.SourceRunID = "drifted-run-2"
				}
				return res, nil
			},
		}); err == nil {
			t.Fatal("expected non-deterministic Collect output to be rejected")
		}
	})
}
