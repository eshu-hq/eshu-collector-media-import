// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package componentgrant

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/eshu-hq/eshu-collector-media-import/internal/docfacts"
)

const (
	manifestAPIVersion = "eshu.dev/v1alpha1"
	manifestKind       = "ComponentPackage"

	// ComponentTypeCollector identifies a fact-emitting component.
	ComponentTypeCollector = "collector"
	// CollectorSDKProtocolV1Alpha1 is the first collector SDK protocol.
	CollectorSDKProtocolV1Alpha1 = "collector-sdk/v1alpha1"
	// CollectorSDKProtocolV1Alpha2 is the second collector SDK protocol.
	CollectorSDKProtocolV1Alpha2 = "collector-sdk/v1alpha2"
	// CollectorSDKProtocolV1Alpha3 is the third collector SDK protocol.
	CollectorSDKProtocolV1Alpha3 = "collector-sdk/v1alpha3"
	// CollectorSDKProtocolV1Alpha4 is the fourth collector SDK protocol.
	CollectorSDKProtocolV1Alpha4 = "collector-sdk/v1alpha4"
	// RuntimeAdapterOCI identifies a digest-pinned OCI artifact.
	RuntimeAdapterOCI = "oci"
	// RuntimeAdapterProcess identifies a local process adapter.
	RuntimeAdapterProcess = "process"
)

var (
	identifierPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*[a-z0-9]$|^[a-z0-9]$`)
	artifactDigestPattern = regexp.MustCompile(`@sha256:[A-Fa-f0-9]{64}$`)
)

// Manifest is the top-level component package document.
type Manifest struct {
	APIVersion string   `yaml:"apiVersion" json:"apiVersion"`
	Kind       string   `yaml:"kind" json:"kind"`
	Metadata   Metadata `yaml:"metadata" json:"metadata"`
	Spec       Spec     `yaml:"spec" json:"spec"`
}

// Metadata identifies one component package.
type Metadata struct {
	ID        string `yaml:"id" json:"id"`
	Name      string `yaml:"name" json:"name"`
	Publisher string `yaml:"publisher" json:"publisher"`
	Version   string `yaml:"version" json:"version"`
}

// Spec declares runtime compatibility and component-owned surfaces.
type Spec struct {
	CompatibleCore    string            `yaml:"compatibleCore" json:"compatibleCore"`
	ComponentType     string            `yaml:"componentType" json:"componentType"`
	CollectorKinds    []string          `yaml:"collectorKinds" json:"collectorKinds"`
	Runtime           RuntimeContract   `yaml:"runtime" json:"runtime"`
	Artifacts         []Artifact        `yaml:"artifacts" json:"artifacts"`
	EmittedFacts      []FactFamily      `yaml:"emittedFacts" json:"emittedFacts"`
	ConsumerContracts ConsumerContracts `yaml:"consumerContracts" json:"consumerContracts"`
	Telemetry         Telemetry         `yaml:"telemetry" json:"telemetry"`
}

// RuntimeContract declares the SDK protocol and host adapter.
type RuntimeContract struct {
	SDKProtocol string `yaml:"sdkProtocol" json:"sdkProtocol"`
	Adapter     string `yaml:"adapter" json:"adapter"`
}

// Artifact points at one runnable component artifact.
type Artifact struct {
	Platform string `yaml:"platform" json:"platform"`
	Image    string `yaml:"image" json:"image"`
}

// FactFamily declares one emitted fact kind and its schema versions.
type FactFamily struct {
	Kind             string   `yaml:"kind" json:"kind"`
	PayloadSchemaRef string   `yaml:"payloadSchemaRef,omitempty" json:"payloadSchemaRef,omitempty"`
	SchemaVersions   []string `yaml:"schemaVersions" json:"schemaVersions"`
	SourceConfidence []string `yaml:"sourceConfidence" json:"sourceConfidence"`
}

// ConsumerContracts declares downstream runtime contracts.
type ConsumerContracts struct {
	Reducer ReducerContract `yaml:"reducer" json:"reducer"`
}

// ReducerContract declares reducer phases expected by a component.
type ReducerContract struct {
	Phases []string `yaml:"phases" json:"phases"`
}

// Telemetry declares component-owned telemetry surfaces.
type Telemetry struct {
	MetricsPrefix string `yaml:"metricsPrefix" json:"metricsPrefix"`
}

// ValidateWithGrants validates the manifest honoring live producer grants.
func (m Manifest) ValidateWithGrants(grants []ProducerGrant) error {
	return m.ValidateWithGrantsAt(grants, time.Now().UTC())
}

// ValidateWithGrantsAt validates the manifest at one grant snapshot instant.
func (m Manifest) ValidateWithGrantsAt(grants []ProducerGrant, now time.Time) error {
	if err := m.validateIdentity(); err != nil {
		return err
	}
	return m.validateFactFamilies(grants, now)
}

func (m Manifest) validateIdentity() error {
	if strings.TrimSpace(m.APIVersion) != manifestAPIVersion {
		return fmt.Errorf("apiVersion must be %q", manifestAPIVersion)
	}
	if strings.TrimSpace(m.Kind) != manifestKind {
		return fmt.Errorf("kind must be %q", manifestKind)
	}
	if err := validateIdentifier("metadata.id", m.Metadata.ID); err != nil {
		return err
	}
	if strings.TrimSpace(m.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if err := validateIdentifier("metadata.publisher", m.Metadata.Publisher); err != nil {
		return err
	}
	if err := validateSemverVersion("metadata.version", m.Metadata.Version); err != nil {
		return err
	}
	if strings.TrimSpace(m.Spec.CompatibleCore) == "" {
		return fmt.Errorf("spec.compatibleCore is required")
	}
	if strings.TrimSpace(m.Spec.ComponentType) != ComponentTypeCollector {
		return fmt.Errorf("spec.componentType must be %q", ComponentTypeCollector)
	}
	if len(m.Spec.CollectorKinds) == 0 {
		return fmt.Errorf("spec.collectorKinds must include at least one collector kind")
	}
	for _, kind := range m.Spec.CollectorKinds {
		if err := validateIdentifier("collector kind", kind); err != nil {
			return err
		}
	}
	if err := m.Spec.Runtime.Validate(); err != nil {
		return err
	}
	if len(m.Spec.Artifacts) == 0 {
		return fmt.Errorf("spec.artifacts must include at least one artifact")
	}
	for _, artifact := range m.Spec.Artifacts {
		if err := artifact.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (m Manifest) validateFactFamilies(grants []ProducerGrant, now time.Time) error {
	granted := grantedKinds(
		m.Metadata.ID, m.Metadata.Version, m.Spec.CollectorKinds, grants, now,
	)
	for _, fact := range m.Spec.EmittedFacts {
		if err := fact.validate(m.Metadata.ID, granted); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks the runtime SDK protocol and host adapter declaration.
func (r RuntimeContract) Validate() error {
	switch strings.TrimSpace(r.SDKProtocol) {
	case "":
		return fmt.Errorf("spec.runtime.sdkProtocol is required")
	case CollectorSDKProtocolV1Alpha1, CollectorSDKProtocolV1Alpha2,
		CollectorSDKProtocolV1Alpha3, CollectorSDKProtocolV1Alpha4:
	default:
		return fmt.Errorf("spec.runtime.sdkProtocol %q is unsupported", r.SDKProtocol)
	}
	switch strings.TrimSpace(r.Adapter) {
	case "":
		return fmt.Errorf("spec.runtime.adapter is required")
	case RuntimeAdapterOCI, RuntimeAdapterProcess:
		return nil
	default:
		return fmt.Errorf("spec.runtime.adapter %q is unsupported", r.Adapter)
	}
}

// Validate checks artifact fields: platform and image non-empty after trim,
// image digest-pinned with @sha256:<64 hex>.
func (a Artifact) Validate() error {
	if strings.TrimSpace(a.Platform) == "" {
		return fmt.Errorf("artifact platform is required")
	}
	if strings.TrimSpace(a.Image) == "" {
		return fmt.Errorf("artifact image is required")
	}
	if strings.Count(a.Image, "@") != 1 || strings.ContainsAny(a.Image, " \t\r\n") {
		return fmt.Errorf(
			"artifact image must be digest pinned with sha256 and 64 hex characters",
		)
	}
	if repo, _, _ := strings.Cut(a.Image, "@"); strings.TrimSpace(repo) == "" {
		return fmt.Errorf(
			"artifact image must be digest pinned with sha256 and 64 hex characters",
		)
	}
	if !artifactDigestPattern.MatchString(a.Image) {
		return fmt.Errorf(
			"artifact image must be digest pinned with sha256 and 64 hex characters",
		)
	}
	return nil
}

func (f FactFamily) validate(producerID string, granted map[string][]string) error {
	if err := validateIdentifier("fact kind", f.Kind); err != nil {
		return err
	}
	if err := validateGovernedKind(producerID, f.Kind, granted[f.Kind], f.SchemaVersions); err != nil {
		return err
	}
	if err := validatePayloadSchemaRef(f.PayloadSchemaRef); err != nil {
		return fmt.Errorf("fact kind %q payloadSchemaRef: %w", f.Kind, err)
	}
	if len(f.SchemaVersions) == 0 {
		return fmt.Errorf("fact kind %q must declare at least one schema version", f.Kind)
	}
	for _, version := range f.SchemaVersions {
		if strings.TrimSpace(version) == "" {
			return fmt.Errorf("fact kind %q has an empty schema version", f.Kind)
		}
	}
	if len(f.SourceConfidence) == 0 {
		return fmt.Errorf(
			"fact kind %q must declare at least one sourceConfidence value", f.Kind,
		)
	}
	for _, confidence := range f.SourceConfidence {
		trimmed := strings.TrimSpace(confidence)
		if trimmed == "" {
			return fmt.Errorf("fact kind %q has an empty sourceConfidence value", f.Kind)
		}
		if confidence != trimmed {
			return fmt.Errorf(
				"fact kind %q has non-canonical sourceConfidence value %q",
				f.Kind, confidence,
			)
		}
		if err := validateSourceConfidence(confidence); err != nil {
			return fmt.Errorf("fact kind %q sourceConfidence: %w", f.Kind, err)
		}
		if confidence == docfacts.SourceConfidenceUnknown {
			return fmt.Errorf(
				"fact kind %q sourceConfidence must not declare unknown for new component output",
				f.Kind,
			)
		}
	}
	return nil
}

// validateGovernedKind enforces the closed governed set: only the two
// documentation kinds may be claimed, only at their governed schema
// versions, and only when a live grant covers every declared version.
func validateGovernedKind(
	producerID, kind string, covered, declared []string,
) error {
	trimmed := strings.TrimSpace(kind)
	if kind != trimmed {
		return fmt.Errorf(
			"fact kind %q must be canonical without surrounding whitespace", kind,
		)
	}
	governed, ok := GovernedSchemaVersion(trimmed)
	if !ok {
		return fmt.Errorf(
			"fact kind %q is outside the media-import governed set (producer %q)",
			trimmed, producerID,
		)
	}
	if len(declared) == 0 {
		return fmt.Errorf(
			"fact kind %q is core-owned by Eshu and cannot be claimed by optional components (producer %q)",
			trimmed, producerID,
		)
	}
	for _, version := range declared {
		if version != governed {
			return fmt.Errorf(
				"fact kind %q schema version %q is not the governed version %q (producer %q)",
				trimmed, version, governed, producerID,
			)
		}
		if !slices.Contains(covered, version) {
			return fmt.Errorf(
				"fact kind %q is core-owned by Eshu and cannot be claimed by optional components (producer %q)",
				trimmed, producerID,
			)
		}
	}
	return nil
}

func validatePayloadSchemaRef(ref string) error {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return nil
	}
	if ref != trimmed {
		return fmt.Errorf("%q must be canonical without surrounding whitespace", ref)
	}
	return validateIdentifier("payloadSchemaRef", trimmed)
}

func validateSourceConfidence(value string) error {
	switch value {
	case docfacts.SourceConfidenceObserved,
		docfacts.SourceConfidenceReported,
		docfacts.SourceConfidenceInferred,
		docfacts.SourceConfidenceDerived,
		docfacts.SourceConfidenceUnknown:
		return nil
	default:
		return fmt.Errorf("source_confidence %q is unsupported", value)
	}
}

func validateIdentifier(field, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s is required", field)
	}
	if value != trimmed {
		return fmt.Errorf(
			"%s %q must be canonical without surrounding whitespace", field, value,
		)
	}
	if !identifierPattern.MatchString(value) {
		return fmt.Errorf(
			"%s %q must use lowercase letters, numbers, dots, underscores, or hyphens",
			field, value,
		)
	}
	return nil
}

func validateSemverVersion(field, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s is required", field)
	}
	if !semver.IsValid(normalizeSemver(trimmed)) {
		return fmt.Errorf("%s %q must be semantic version", field, value)
	}
	return nil
}
