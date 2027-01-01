// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package collectormediaimport

import (
	"bytes"
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestManifestMatchesEmbedded(t *testing.T) {
	t.Parallel()

	onDisk, err := os.ReadFile("manifest.yaml")
	if err != nil {
		t.Fatalf("read manifest.yaml: %v", err)
	}
	if !bytes.Equal(onDisk, EmbeddedManifest) {
		t.Fatal("embedded EmbeddedManifest differs from manifest.yaml on disk")
	}

	var doc struct {
		Metadata struct {
			ID      string `yaml:"id"`
			Version string `yaml:"version"`
		} `yaml:"metadata"`
		Spec struct {
			CollectorKinds []string `yaml:"collectorKinds"`
			EmittedFacts   []struct {
				Kind string `yaml:"kind"`
			} `yaml:"emittedFacts"`
		} `yaml:"spec"`
	}
	if err := yaml.Unmarshal(EmbeddedManifest, &doc); err != nil {
		t.Fatalf("unmarshal manifest.yaml: %v", err)
	}
	if doc.Metadata.ID != "dev.eshu.collector.media-import" {
		t.Fatalf("metadata.id = %q, want dev.eshu.collector.media-import", doc.Metadata.ID)
	}
	if doc.Metadata.Version != "0.1.0" {
		t.Fatalf("metadata.version = %q, want 0.1.0", doc.Metadata.Version)
	}
	if len(doc.Spec.EmittedFacts) != 2 {
		t.Fatalf("emittedFacts = %d, want 2", len(doc.Spec.EmittedFacts))
	}
}
