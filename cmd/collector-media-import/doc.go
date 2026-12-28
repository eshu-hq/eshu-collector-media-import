// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

// Command collector-media-import is the media-import transcription
// satellite. It serves only three modes:
//
//   - --version (also -version / version) prints the build version.
//   - seed --dest <dir> --image-ref <repo@sha256:…> materializes the seed
//     payload: the caller binary, the embedded manifest.yaml stamped with
//     the digest-pinned image, and the pinned whisper engine payload under
//     engine/ (bin/ + lib/ + models/), with every file's SHA-256 verified
//     during a streaming copy, plus pin-manifest.yaml and lib-path. Any
//     failure removes the destination so no partial payload survives.
//   - --sdk-stdio serves one host claim from stdin and writes one SDK
//     result to stdout: the claim's generation drains the activation
//     artifact dir through the pinned whisper.cpp backend, the drained
//     envelopes project onto the SDK wire shape when live producer grants
//     authorize every emitted kind, and the ack echoes the claim verbatim.
//     A grant denial acks terminal with grant_denied; any other failure
//     exits nonzero with no ack on stdout.
//
// Any other invocation exits nonzero with a usage error. The satellite
// opens no database and builds pure-Go (CGO_ENABLED=0).
package main
