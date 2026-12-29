# textutil

Small, dependency-free text helpers shared across internal packages of
`eshu-collector-media-import`.

## Ownership boundary

This package holds pure string helpers that need no domain knowledge of
media extraction, fact encoding, or grants. Keep it minimal; domain-specific
sanitization and redaction belong in `internal/media`.

## Exported surface

- `FirstNonEmpty(values ...string) string` — returns the trimmed text of
  the first non-blank string, or `""` when every input is blank.

## Dependencies

Go standard library (`strings`) only.
