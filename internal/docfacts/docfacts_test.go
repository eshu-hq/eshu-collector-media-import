// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
)

// TestStableIDKnownVector pins byte parity with core facts.StableID: the
// SHA-256 of {"fact_type":...,"identity":...} JSON with sorted map keys,
// computed via factschema/identity.StableID. The hex literals below are
// hardcoded so any drift in encoding, key order, or identity fields fails.
func TestStableIDKnownVector(t *testing.T) {
	t.Parallel()
	const wantDocument = "2bce7c3c81d83463003f0c078f3c6d7ca394a689a03979b2c0d710489c70c6b2"
	got := DocumentStableID(DocumentPayload{
		SourceID: "s", DocumentID: "d", ExternalID: "e", RevisionID: "r",
	})
	if got != wantDocument {
		t.Fatalf("DocumentStableID = %q, want %q", got, wantDocument)
	}
	again := DocumentStableID(DocumentPayload{
		SourceID: "s", DocumentID: "d", ExternalID: "e", RevisionID: "r",
	})
	if got != again {
		t.Fatalf("stable ID not deterministic: %q vs %q", got, again)
	}

	const wantSection = "04b20d14894a15085de0008447a5ff02a9801b7834ba4c2ccd29ec69ac3d6eea"
	gotSection := SectionStableID(SectionPayload{
		DocumentID: "doc:1", RevisionID: "r", SectionID: "transcript:1",
		OrdinalPath: []int{1},
	})
	if gotSection != wantSection {
		t.Fatalf("SectionStableID = %q, want %q", gotSection, wantSection)
	}

	// DocumentationMediaFact FactID as internal/media envelope() computes it:
	// StableID("DocumentationMediaFact", {fact_kind, stable_key, scope_id,
	// generation_id}) with stable_key = the document stable ID above.
	const wantFactID = "1747e3f2f20ad9fbce52915428eaff3c66eeb7416205bd5238ca415f8bd050ba"
	gotFactID := StableID("DocumentationMediaFact", map[string]any{
		"fact_kind":     DocumentFactKind,
		"stable_key":    wantDocument,
		"scope_id":      "sc",
		"generation_id": "g",
	})
	if gotFactID != wantFactID {
		t.Fatalf("DocumentationMediaFact FactID = %q, want %q", gotFactID, wantFactID)
	}
}

func TestEncodeAndSDKFact(t *testing.T) {
	t.Parallel()
	doc := DocumentPayload{
		SourceID: "s", DocumentID: "doc:1", ExternalID: "e", RevisionID: "r",
		Title: "T", SourceMetadata: map[string]string{"k": "v"},
	}
	encoded, err := EncodeDocument(doc)
	if err != nil {
		t.Fatalf("EncodeDocument: %v", err)
	}
	if encoded["document_id"] != "doc:1" {
		t.Fatalf("encoded = %v, want document_id doc:1", encoded)
	}
	section := SectionPayload{
		DocumentID: "doc:1", RevisionID: "r", SectionID: "transcript:1",
		OrdinalPath: []int{1}, Content: "hello",
	}
	encodedSection, err := EncodeSection(section)
	if err != nil {
		t.Fatalf("EncodeSection: %v", err)
	}
	if encodedSection["section_id"] != "transcript:1" {
		t.Fatalf("encoded section = %v", encodedSection)
	}
	observed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fact, err := SDKFactFromEnvelope(Envelope{
		FactKind: DocumentFactKind, SchemaVersion: FactSchemaVersion,
		StableFactKey:    "k",
		SourceConfidence: SourceConfidenceObserved,
		ObservedAt:       observed,
		Payload:          encoded,
		SourceRef: Ref{
			SourceSystem: "media_import", ScopeID: "sc",
			GenerationID: "g", FactKey: "k",
			SourceURI: "u", SourceRecordID: "rec",
		},
	})
	if err != nil {
		t.Fatalf("SDKFactFromEnvelope: %v", err)
	}
	if fact.Kind != DocumentFactKind ||
		fact.SourceConfidence != sdkcollector.SourceConfidenceObserved ||
		fact.SourceRef.URI != "u" || fact.SourceRef.RecordID != "rec" {
		t.Fatalf("fact = %+v", fact)
	}
	if _, err := SDKFactFromEnvelope(Envelope{
		SourceConfidence: "bogus",
	}); err == nil {
		t.Fatal("bogus confidence projected, want error")
	}
}
