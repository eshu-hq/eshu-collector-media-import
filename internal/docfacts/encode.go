// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"reflect"

	"github.com/eshu-hq/eshu-sdk/factschema"
	documentationv1 "github.com/eshu-hq/eshu-sdk/factschema/documentation/v1"
)

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func boolPtr(value bool) *bool {
	if !value {
		return nil
	}
	return &value
}

// EncodeDocument maps the document payload through the SDK factschema
// encoder used for emitted fact payloads.
func EncodeDocument(payload DocumentPayload) (map[string]any, error) {
	encoded, err := factschema.EncodeDocumentationDocument(documentationv1.Document{
		DocumentID:        payload.DocumentID,
		SourceID:          stringPtr(payload.SourceID),
		ExternalID:        stringPtr(payload.ExternalID),
		RevisionID:        stringPtr(payload.RevisionID),
		CanonicalURI:      stringPtr(payload.CanonicalURI),
		Title:             stringPtr(payload.Title),
		ParentDocumentID:  stringPtr(payload.ParentDocumentID),
		DocumentType:      stringPtr(payload.DocumentType),
		Format:            stringPtr(payload.Format),
		Language:          stringPtr(payload.Language),
		Labels:            payload.Labels,
		OwnerRefs:         encodeOwnerRefs(payload.OwnerRefs),
		ACLSummary:        encodeACLSummary(payload.ACLSummary),
		SourceMetadata:    payload.SourceMetadata,
		ContentHash:       stringPtr(payload.ContentHash),
		DocumentCreatedAt: stringPtr(payload.DocumentCreatedAt),
		DocumentUpdatedAt: stringPtr(payload.DocumentUpdatedAt),
	})
	return jsonShapePayload(encoded, err)
}

// EncodeSection maps the section payload through the SDK factschema encoder.
func EncodeSection(payload SectionPayload) (map[string]any, error) {
	encoded, err := factschema.EncodeDocumentationSection(documentationv1.Section{
		DocumentID:       payload.DocumentID,
		RevisionID:       payload.RevisionID,
		SectionID:        payload.SectionID,
		ParentSectionID:  stringPtr(payload.ParentSectionID),
		SectionAnchor:    stringPtr(payload.SectionAnchor),
		HeadingText:      stringPtr(payload.HeadingText),
		OrdinalPath:      payload.OrdinalPath,
		Content:          stringPtr(payload.Content),
		ContentFormat:    stringPtr(payload.ContentFormat),
		TextHash:         stringPtr(payload.TextHash),
		ExcerptHash:      stringPtr(payload.ExcerptHash),
		SourceStartRef:   stringPtr(payload.SourceStartRef),
		SourceEndRef:     stringPtr(payload.SourceEndRef),
		SourceMetadata:   payload.SourceMetadata,
		ContainsWarnings: boolPtr(payload.ContainsWarnings),
	})
	return jsonShapePayload(encoded, err)
}

func encodeOwnerRefs(values []OwnerRef) []documentationv1.OwnerRef {
	if values == nil {
		return nil
	}
	out := make([]documentationv1.OwnerRef, 0, len(values))
	for _, value := range values {
		out = append(out, documentationv1.OwnerRef{
			Kind:        stringPtr(value.Kind),
			ID:          stringPtr(value.ID),
			DisplayName: stringPtr(value.DisplayName),
			SourceURI:   stringPtr(value.SourceURI),
		})
	}
	return out
}

func encodeACLSummary(value *ACLSummary) *documentationv1.ACLSummary {
	if value == nil {
		return nil
	}
	return &documentationv1.ACLSummary{
		Visibility:     stringPtr(value.Visibility),
		ReaderGroups:   value.ReaderGroups,
		WriterGroups:   value.WriterGroups,
		ReaderUsers:    value.ReaderUsers,
		WriterUsers:    value.WriterUsers,
		HasInherited:   boolPtr(value.HasInherited),
		IsPartial:      boolPtr(value.IsPartial),
		SourceACLState: stringPtr(value.SourceACLState),
		PartialReason:  stringPtr(value.PartialReason),
	}
}

func jsonShapePayload(payload map[string]any, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return jsonShapeMap(payload), nil
}

func jsonShapeMap(payload map[string]any) map[string]any {
	out := make(map[string]any, len(payload))
	for key, value := range payload {
		out[key] = normalizeJSONShapeValue(value)
	}
	return out
}

func normalizeJSONShapeValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return jsonShapeMap(typed)
	case map[string]string:
		out := make(map[string]any, len(typed))
		for key, value := range typed {
			out[key] = value
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, value := range typed {
			out = append(out, normalizeJSONShapeValue(value))
		}
		return out
	case []string:
		out := make([]any, 0, len(typed))
		for _, value := range typed {
			out = append(out, value)
		}
		return out
	case []int:
		out := make([]any, 0, len(typed))
		for _, value := range typed {
			out = append(out, float64(value))
		}
		return out
	case int:
		return float64(typed)
	case int8:
		return float64(typed)
	case int16:
		return float64(typed)
	case int32:
		return float64(typed)
	case int64:
		return float64(typed)
	case uint:
		return float64(typed)
	case uint8:
		return float64(typed)
	case uint16:
		return float64(typed)
	case uint32:
		return float64(typed)
	case uint64:
		return float64(typed)
	}
	if value == nil {
		return nil
	}
	reflected := reflect.ValueOf(value)
	if reflected.Kind() != reflect.Slice {
		return value
	}
	out := make([]any, 0, reflected.Len())
	for i := 0; i < reflected.Len(); i++ {
		out = append(out, normalizeJSONShapeValue(reflected.Index(i).Interface()))
	}
	return out
}
