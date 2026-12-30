// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
	"github.com/eshu-hq/eshu-sdk/runtimecontract/scope"
	"gopkg.in/yaml.v3"
)

// loadMediaSDKManifest decodes the embedded component manifest without grant
// context: grant admission runs separately so a denial acks terminal
// instead of failing the process.
func loadMediaSDKManifest() (componentgrant.Manifest, error) {
	var manifest componentgrant.Manifest
	if err := yaml.Unmarshal(embeddedManifest, &manifest); err != nil {
		return componentgrant.Manifest{}, fmt.Errorf("sdk-stdio decodes the embedded manifest: %w", err)
	}
	return manifest, nil
}

// sdkContractForManifest builds the SDK validation contract from the
// embedded manifest, mirroring the host's admission contract: the protocol
// the manifest declares and exactly the fact families it emits.
func sdkContractForManifest(manifest componentgrant.Manifest) (sdkcollector.Contract, error) {
	contract := sdkcollector.Contract{
		ProtocolVersion: manifest.Spec.Runtime.SDKProtocol,
		Facts:           make([]sdkcollector.FactDeclaration, 0, len(manifest.Spec.EmittedFacts)),
	}
	for _, family := range manifest.Spec.EmittedFacts {
		declaration := sdkcollector.FactDeclaration{
			Kind:             family.Kind,
			SchemaVersions:   append([]string(nil), family.SchemaVersions...),
			SourceConfidence: make([]sdkcollector.SourceConfidence, 0, len(family.SourceConfidence)),
		}
		for _, confidence := range family.SourceConfidence {
			declaration.SourceConfidence = append(declaration.SourceConfidence, sdkcollector.SourceConfidence(confidence))
		}
		contract.Facts = append(contract.Facts, declaration)
	}
	if len(contract.Facts) == 0 {
		return sdkcollector.Contract{}, fmt.Errorf("sdk-stdio manifest %q declares no emitted fact families", manifest.Metadata.ID)
	}
	return contract, nil
}

// liveProducerGrants reads the activation's producer grants from the
// component registry home. An empty home or an unreadable set yields no
// grants, which denies core-owned emission fail-closed exactly like the
// host's emission recheck.
func liveProducerGrants(home string) []componentgrant.ProducerGrant {
	return componentgrant.ReadGrants(home)
}

// decodeStdioRequest reads exactly one host claim envelope. A foreign
// protocol version or an unnamed generation fails closed without echoing raw
// untrusted request values.
func decodeStdioRequest(stdin io.Reader) (sdkStdioRequest, error) {
	raw, err := io.ReadAll(io.LimitReader(stdin, maxStdioRequestBytes+1))
	if err != nil {
		return sdkStdioRequest{}, errors.New("read host request failed")
	}
	if len(raw) > maxStdioRequestBytes {
		return sdkStdioRequest{}, fmt.Errorf("host request exceeds %d bytes", maxStdioRequestBytes)
	}
	var request sdkStdioRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&request); err != nil {
		return sdkStdioRequest{}, errors.New("decode host request: malformed JSON")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return sdkStdioRequest{}, errors.New("decode host request: trailing JSON value")
		}
		return sdkStdioRequest{}, errors.New("decode host request trailer: malformed JSON")
	}
	if strings.TrimSpace(request.ProtocolVersion) != sdkcollector.ProtocolVersionV1Alpha1 {
		return sdkStdioRequest{}, errors.New("unsupported protocol_version")
	}
	if strings.TrimSpace(request.Claim.GenerationID) == "" {
		return sdkStdioRequest{}, errors.New("host claim names no generation")
	}
	if request.TraceContext != nil {
		if err := request.TraceContext.Validate(); err != nil {
			return sdkStdioRequest{}, errors.New("host request trace_context is invalid")
		}
	}
	return request, nil
}

// captureCommitter is the satellite's commit sink: drainOnce commits every
// drained generation into memory, and serveStdioClaim projects the captured
// envelopes onto the SDK wire shape for the host's grant-checked commit.
// It implements Committer.
type captureCommitter struct {
	scopes []scope.IngestionScope
	gens   []scope.ScopeGeneration
	facts  [][]docfacts.Envelope
}

// compile-time proof that the capture sink satisfies the shared commit
// boundary drainOnce commits through.
var _ Committer = (*captureCommitter)(nil)

// CommitScopeGeneration drains the fact stream into memory without a store.
func (c *captureCommitter) CommitScopeGeneration(
	_ context.Context,
	scopeValue scope.IngestionScope,
	generation scope.ScopeGeneration,
	ch <-chan docfacts.Envelope,
) error {
	var envelopes []docfacts.Envelope
	for envelope := range ch {
		envelopes = append(envelopes, envelope)
	}
	c.scopes = append(c.scopes, scopeValue)
	c.gens = append(c.gens, generation)
	c.facts = append(c.facts, envelopes)
	return nil
}

// ackResult projects every captured envelope onto the SDK wire shape and
// builds the claim ack: the claim echoed verbatim, the claimed generation,
// the drained facts in drain order, and one complete status row counting
// them. An empty drain acks unchanged with zero docfacts.
func ackResult(
	request sdkStdioRequest,
	capture *captureCommitter,
	generations int,
) (sdkcollector.Result, error) {
	var wire []sdkcollector.Fact
	for _, envelopes := range capture.facts {
		for _, envelope := range envelopes {
			fact, err := sdkFactFromEnvelope(envelope)
			if err != nil {
				return sdkcollector.Result{}, fmt.Errorf("project envelope onto SDK shape: %w", err)
			}
			// Name the claim the host commits under: the host
			// persists satellite results under the claimed work
			// item's source system, scope, and generation, and the
			// SDK contract requires the refs to match. The drain's
			// content-derived identity survives in the stable
			// key and payload, so re-runs stay idempotent.
			fact.SourceRef.SourceSystem = request.Claim.SourceSystem
			fact.SourceRef.ScopeID = request.Claim.Scope.ID
			fact.SourceRef.GenerationID = request.Claim.GenerationID
			wire = append(wire, fact)
		}
	}
	state := sdkcollector.ResultComplete
	if generations == 0 {
		state = sdkcollector.ResultUnchanged
	}
	return sdkcollector.Result{
		ProtocolVersion: request.ProtocolVersion,
		State:           state,
		Claim:           request.Claim,
		Generation: sdkcollector.Generation{
			ID:         request.Claim.GenerationID,
			ObservedAt: time.Now().UTC(),
		},
		Facts: wire,
		Statuses: []sdkcollector.Status{{
			Class:     sdkcollector.StatusComplete,
			FactCount: len(wire),
		}},
	}, nil
}

// sdkFactFromEnvelope projects one documentation envelope onto the collector
// SDK wire shape. Host-owned fields (FactID, CollectorKind, FencingToken) are
// dropped. The returned fact shares the envelope payload map.
func sdkFactFromEnvelope(envelope docfacts.Envelope) (sdkcollector.Fact, error) {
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

func sdkConfidence(value docfacts.SourceConfidence) (sdkcollector.SourceConfidence, error) {
	switch value {
	case docfacts.SourceConfidenceObserved:
		return sdkcollector.SourceConfidenceObserved, nil
	case docfacts.SourceConfidenceReported:
		return sdkcollector.SourceConfidenceReported, nil
	case docfacts.SourceConfidenceInferred:
		return sdkcollector.SourceConfidenceInferred, nil
	case docfacts.SourceConfidenceDerived:
		return sdkcollector.SourceConfidenceDerived, nil
	default:
		return "", fmt.Errorf("source_confidence %q has no SDK wire value", value)
	}
}
