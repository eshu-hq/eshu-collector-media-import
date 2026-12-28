# componentgrant

Read-only mirror of core `internal/component` grant semantics at
extraction; core remains authority.

## What it owns

- `LiveGrants(home)`: reads `<home>/registry.json` (`home =
  $ESHU_COMPONENT_HOME`), decodes `{"grants":[...]}` ignoring unknown
  top-level fields, never writes. Blank home, missing/unreadable file, or
  corrupt JSON yields zero grants (deny).
- `Manifest.ValidateWithGrants`: identity, runtime, artifact digest gate
  (`@sha256:<64 hex>`), and fact-family checks. The governed-kind set is
  closed to `documentation_document` (1.0.0) and
  `documentation_section` (1.1.0); any other kind is denied.
- `EvaluateEmission`: per-envelope recheck — not revoked, strictly before
  `expires_at` (zero/equality expired), byte-equal producer, normalized
  semver match, scope in manifest `collectorKinds`, exact kind and schema
  version membership, union across grants.

`payloadSchemaRef` is checked for canonical identifier shape only; the
fixture-pack allowlist verdict stays with core.

## Verification

`go test ./internal/componentgrant -count=1`
