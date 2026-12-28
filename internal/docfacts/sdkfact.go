// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"fmt"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
)

// SDKFactFromEnvelope projects one local envelope onto the collector SDK
// wire shape with exact parity with core factenvelope.SDKFactFromInternal.
// Host-owned fields (FactID, CollectorKind, FencingToken) are dropped. The
// returned fact shares the envelope payload map: treat it as read-only.
func SDKFactFromEnvelope(envelope Envelope) (sdkcollector.Fact, error) {
	confidence, err := sdkConfidence(envelope.SourceConfidence)
	if err != nil {
		return sdkcollector.Fact{}, err
	}
	return sdkcollector.Fact{
		Kind:             envelope.FactKind,
		SchemaVersion:    envelope.SchemaVersion,
		StableKey:        envelope.StableFactKey,
		SourceConfidence: confidence,
		ObservedAt:       envelope.ObservedAt.UTC(),
		Tombstone:        envelope.IsTombstone,
		SourceRef: sdkcollector.SourceRef{
			SourceSystem: envelope.SourceRef.SourceSystem,
			ScopeID:      envelope.SourceRef.ScopeID,
			GenerationID: envelope.SourceRef.GenerationID,
			FactKey:      envelope.SourceRef.FactKey,
			URI:          envelope.SourceRef.SourceURI,
			RecordID:     envelope.SourceRef.SourceRecordID,
		},
		Payload: envelope.Payload,
	}, nil
}

func sdkConfidence(value string) (sdkcollector.SourceConfidence, error) {
	switch value {
	case SourceConfidenceObserved:
		return sdkcollector.SourceConfidenceObserved, nil
	case SourceConfidenceReported:
		return sdkcollector.SourceConfidenceReported, nil
	case SourceConfidenceInferred:
		return sdkcollector.SourceConfidenceInferred, nil
	case SourceConfidenceDerived:
		return sdkcollector.SourceConfidenceDerived, nil
	default:
		return "", fmt.Errorf("source_confidence %q has no SDK wire value", value)
	}
}
