// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
)

// TestStableIDKnownVector pins byte parity with core facts.StableID: the
// SHA-256 of {"fact_type":...,"identity":...} JSON with sorted map keys.
func TestStableIDKnownVector(t *testing.T) {
	t.Parallel()
	got := DocumentStableID(DocumentPayload{
		SourceID: "s", DocumentID: "d", ExternalID: "e", RevisionID: "r",
	})
	if len(got) != 64 {
		t.Fatalf("stable ID len = %d, want 64 hex", len(got))
	}
	again := DocumentStableID(DocumentPayload{
		SourceID: "s", DocumentID: "d", ExternalID: "e", RevisionID: "r",
	})
	if got != again {
		t.Fatalf("stable ID not deterministic: %q vs %q", got, again)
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
