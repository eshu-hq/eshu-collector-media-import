// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package collectormediaimport

import _ "embed"

// EmbeddedManifest carries the authored component manifest inside the caller
// binary so the seed dispatch materializes exactly the manifest the binary
// was built with, without reading the source tree at seed time.
//
//go:embed manifest.yaml
var EmbeddedManifest []byte
