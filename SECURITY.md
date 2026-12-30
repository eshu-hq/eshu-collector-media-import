# Security Policy

## Supported Versions

Security fixes target the latest tagged release and `main`.

| Version | Supported |
| ------- | --------- |
| Latest  | Yes       |
| Older   | No        |

## Reporting a Vulnerability

Do not open a public GitHub issue for security problems.

1. Use [GitHub private vulnerability reporting](https://github.com/eshu-hq/eshu-collector-media-import/security/advisories/new) or follow the [organization security policy](https://github.com/eshu-hq/.github/blob/main/SECURITY.md).
2. Include impact, reproduction steps, affected components, and any suggested mitigation.

## Security Expectations for `eshu-collector-media-import`

- Transcription runs offline through a digest-pinned `whisper-cli` binary and
  a sha256-pinned model. `New` refuses to build an engine when either digest
  does not match. Audio is never sent to a hosted speech service.
- The engine does not sandbox itself. Operators must run the collector with
  no network (`--network none`), a read-only root filesystem, all
  capabilities dropped, `no-new-privileges`, a non-root user, and memory and
  PID caps. `scripts/verify-media-transcript-sandbox.sh` proves that profile.
- The `whisper-cli` child gets an empty environment, fixed arguments, and
  hard caps on input bytes, audio duration, wall time, and output bytes.
  Only WAV audio this package re-encodes ever reaches the child.
- Transcript segments that sound like a secret, and the segments around a
  spoken keyword, are withheld before any fact is emitted. Transcript text,
  engine stderr, file paths, and credentials never appear in logs, metric
  labels, or span attributes.
- Never commit credentials, tokens, private keys, or real recorded speech
  containing personal data to the repository or tests.
