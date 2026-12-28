// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"time"

	"github.com/eshu-hq/eshu-sdk/factschema/identity"
)

const (
	// DocumentFactKind identifies one documentation document.
	DocumentFactKind = "documentation_document"
	// SectionFactKind identifies one section in a document revision.
	SectionFactKind = "documentation_section"
	// FactSchemaVersion is the documentation document schema version.
	FactSchemaVersion = "1.0.0"
	// SectionFactSchemaVersion is the documentation section schema version.
	SectionFactSchemaVersion = "1.1.0"
)

const (
	// SourceConfidenceObserved marks facts read directly from a source artifact.
	SourceConfidenceObserved = "observed"
	// SourceConfidenceReported marks facts returned by an external system.
	SourceConfidenceReported = "reported"
	// SourceConfidenceInferred marks facts concluded by correlating evidence.
	SourceConfidenceInferred = "inferred"
	// SourceConfidenceDerived marks facts materialized from existing facts.
	SourceConfidenceDerived = "derived"
	// SourceConfidenceUnknown marks legacy or system fallback facts.
	SourceConfidenceUnknown = "unknown"
)

// StableID returns a deterministic identifier for one fact-adjacent payload.
// It delegates to the SDK identity implementation, which is byte-for-byte
// identical to core facts.StableID (unsalted SHA-256 of the JSON record).
func StableID(factType string, identityMap map[string]any) string {
	return identity.StableID(factType, identityMap)
}

// Ref identifies the source-local record that produced one fact.
type Ref struct {
	SourceSystem   string
	ScopeID        string
	GenerationID   string
	FactKey        string
	SourceURI      string
	SourceRecordID string
}

// Envelope is the satellite-local durable representation of a fact envelope.
type Envelope struct {
	FactID           string
	ScopeID          string
	GenerationID     string
	FactKind         string
	StableFactKey    string
	SchemaVersion    string
	CollectorKind    string
	FencingToken     int64
	SourceConfidence string
	ObservedAt       time.Time
	Payload          map[string]any
	IsTombstone      bool
	SourceRef        Ref
}

// OwnerRef identifies an owner reference reported by a documentation source.
type OwnerRef struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	SourceURI   string `json:"source_uri,omitempty"`
}

// ACLSummary records bounded access metadata reported by a source.
type ACLSummary struct {
	Visibility     string   `json:"visibility"`
	ReaderGroups   []string `json:"reader_groups,omitempty"`
	WriterGroups   []string `json:"writer_groups,omitempty"`
	ReaderUsers    []string `json:"reader_users,omitempty"`
	WriterUsers    []string `json:"writer_users,omitempty"`
	HasInherited   bool     `json:"has_inherited,omitempty"`
	IsPartial      bool     `json:"is_partial,omitempty"`
	SourceACLState string   `json:"source_acl_state,omitempty"`
	PartialReason  string   `json:"partial_reason,omitempty"`
}

// DocumentPayload describes one source-neutral documentation document revision.
type DocumentPayload struct {
	SourceID          string            `json:"source_id"`
	DocumentID        string            `json:"document_id"`
	ExternalID        string            `json:"external_id"`
	RevisionID        string            `json:"revision_id"`
	CanonicalURI      string            `json:"canonical_uri,omitempty"`
	Title             string            `json:"title,omitempty"`
	ParentDocumentID  string            `json:"parent_document_id,omitempty"`
	DocumentType      string            `json:"document_type,omitempty"`
	Format            string            `json:"format,omitempty"`
	Language          string            `json:"language,omitempty"`
	Labels            []string          `json:"labels,omitempty"`
	OwnerRefs         []OwnerRef        `json:"owner_refs,omitempty"`
	ACLSummary        *ACLSummary       `json:"acl_summary,omitempty"`
	SourceMetadata    map[string]string `json:"source_metadata,omitempty"`
	ContentHash       string            `json:"content_hash,omitempty"`
	DocumentCreatedAt string            `json:"document_created_at,omitempty"`
	DocumentUpdatedAt string            `json:"document_updated_at,omitempty"`
}

// SectionPayload describes one bounded section in a document revision.
type SectionPayload struct {
	DocumentID       string            `json:"document_id"`
	RevisionID       string            `json:"revision_id"`
	SectionID        string            `json:"section_id"`
	ParentSectionID  string            `json:"parent_section_id,omitempty"`
	SectionAnchor    string            `json:"section_anchor,omitempty"`
	HeadingText      string            `json:"heading_text,omitempty"`
	OrdinalPath      []int             `json:"ordinal_path,omitempty"`
	Content          string            `json:"content,omitempty"`
	ContentFormat    string            `json:"content_format,omitempty"`
	TextHash         string            `json:"text_hash,omitempty"`
	ExcerptHash      string            `json:"excerpt_hash,omitempty"`
	SourceStartRef   string            `json:"source_start_ref,omitempty"`
	SourceEndRef     string            `json:"source_end_ref,omitempty"`
	SourceMetadata   map[string]string `json:"source_metadata,omitempty"`
	ContainsWarnings bool              `json:"contains_warnings,omitempty"`
}

// DocumentStableID returns a stable ID for a documentation document revision.
func DocumentStableID(payload DocumentPayload) string {
	return StableID(DocumentFactKind, map[string]any{
		"source_id":   payload.SourceID,
		"document_id": payload.DocumentID,
		"external_id": payload.ExternalID,
		"revision_id": payload.RevisionID,
	})
}

// SectionStableID returns a stable ID for a documentation section revision.
func SectionStableID(payload SectionPayload) string {
	return StableID(SectionFactKind, map[string]any{
		"document_id":    payload.DocumentID,
		"revision_id":    payload.RevisionID,
		"section_id":     payload.SectionID,
		"section_anchor": payload.SectionAnchor,
		"ordinal_path":   payload.OrdinalPath,
		"text_hash":      payload.TextHash,
		"excerpt_hash":   payload.ExcerptHash,
	})
}
