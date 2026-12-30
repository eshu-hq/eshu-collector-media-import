// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package media

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
)

// TestStableIDKnownVector pins byte parity with core facts.StableID for
// DocumentStableID, SectionStableID, and the repo-local DocumentationMediaFact
// FactID emitted through Extract's production envelope path.
func TestStableIDKnownVector(t *testing.T) {
	t.Parallel()

	const wantDocument = "2bce7c3c81d83463003f0c078f3c6d7ca394a689a03979b2c0d710489c70c6b2"
	gotDoc := docfacts.DocumentStableID(docfacts.DocumentPayload{
		SourceID:   "s",
		DocumentID: "d",
		ExternalID: "e",
		RevisionID: "r",
	})
	if gotDoc != wantDocument {
		t.Fatalf("DocumentStableID = %q, want %q", gotDoc, wantDocument)
	}
	againDoc := docfacts.DocumentStableID(docfacts.DocumentPayload{
		SourceID:   "s",
		DocumentID: "d",
		ExternalID: "e",
		RevisionID: "r",
	})
	if gotDoc != againDoc {
		t.Fatalf("DocumentStableID not deterministic: %q vs %q", gotDoc, againDoc)
	}

	const wantSection = "04b20d14894a15085de0008447a5ff02a9801b7834ba4c2ccd29ec69ac3d6eea"
	gotSection := docfacts.SectionStableID(docfacts.SectionPayload{
		DocumentID:  "doc:1",
		RevisionID:  "r",
		SectionID:   "transcript:1",
		OrdinalPath: []int{1},
	})
	if gotSection != wantSection {
		t.Fatalf("SectionStableID = %q, want %q", gotSection, wantSection)
	}

	// Drive the repo-local DocumentationMediaFact FactID through Extract ->
	// buildDocument -> envelope so edits to internal/media/extract.go's local
	// identity map keys fail immediately.
	const wantFactID = "1747e3f2f20ad9fbce52915428eaff3c66eeb7416205bd5238ca415f8bd050ba"
	extracted, err := Extract(context.Background(), Request{
		ScopeID:      "sc",
		GenerationID: "g",
		SourceID:     "s",
		DocumentID:   "d",
		ExternalID:   "e",
		RevisionID:   "r",
		SourceName:   "vector.wav",
		ObservedAt:   time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
		Body:         encodeTestWAV(t, 1000),
		Engine:       &fakeTranscriptEngine{},
	})
	if err != nil {
		t.Fatalf("Extract(): %v", err)
	}
	if len(extracted.Envelopes) != 1 {
		t.Fatalf("Extract() emitted %d envelopes, want 1 document envelope", len(extracted.Envelopes))
	}
	docEnv := extracted.Envelopes[0]
	if docEnv.FactKind != docfacts.DocumentFactKind {
		t.Fatalf("envelope FactKind = %q, want %q", docEnv.FactKind, docfacts.DocumentFactKind)
	}
	if docEnv.StableFactKey != wantDocument {
		t.Fatalf("envelope StableFactKey = %q, want %q", docEnv.StableFactKey, wantDocument)
	}
	if docEnv.FactID != wantFactID {
		t.Fatalf("DocumentationMediaFact FactID = %q, want %q", docEnv.FactID, wantFactID)
	}

	encodedDoc, err := docfacts.EncodeDocument(docfacts.DocumentPayload{
		SourceID:       "s",
		DocumentID:     "doc:1",
		ExternalID:     "e",
		RevisionID:     "r",
		Title:          "T",
		SourceMetadata: map[string]string{"k": "v"},
	})
	if err != nil {
		t.Fatalf("EncodeDocument: %v", err)
	}
	if encodedDoc["document_id"] != "doc:1" {
		t.Fatalf("encoded document_id = %#v, want doc:1", encodedDoc["document_id"])
	}
	encodedSection, err := docfacts.EncodeSection(docfacts.SectionPayload{
		DocumentID:       "doc:1",
		RevisionID:       "r",
		SectionID:        "transcript:1",
		OrdinalPath:      []int{1},
		Content:          "hello",
		ContainsWarnings: true,
	})
	if err != nil {
		t.Fatalf("EncodeSection: %v", err)
	}
	if encodedSection["section_id"] != "transcript:1" {
		t.Fatalf("encoded section_id = %#v, want transcript:1", encodedSection["section_id"])
	}
	if !reflect.DeepEqual(encodedSection["ordinal_path"], []any{float64(1)}) {
		t.Fatalf("encoded ordinal_path = %#v, want []any{float64(1)}", encodedSection["ordinal_path"])
	}
	if encodedSection["contains_warnings"] != true {
		t.Fatalf("encoded contains_warnings = %#v, want true", encodedSection["contains_warnings"])
	}
}
