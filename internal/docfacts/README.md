# docfacts

Satellite-local documentation fact shapes for the media-import collector.

## What it owns

- Typed `DocumentPayload`/`SectionPayload` mirroring the documentation fact
  payloads in Eshu core's fact-kind registry as of extraction.
- `DocumentStableID`/`SectionStableID` over
  `factschema/identity.StableID` (byte-for-byte identical to core
  `facts.StableID`).
- `EncodeDocument`/`EncodeSection` through the SDK `factschema` encoders
  plus JSON-shape normalization (integers widen to float64).
- `Envelope`/`Ref` and `SDKFactFromEnvelope`, the exact projection of core
  `factenvelope.SDKFactFromInternal`.

Core remains authority; this package exists so the satellite builds
without importing `github.com/eshu-hq/eshu`.

## Verification

`go test ./internal/docfacts -count=1`
