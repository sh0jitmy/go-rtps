# Security Policy (`go-rtps`)

## Supported Versions

| Version | Supported |
| ------- | --------- |
| `main` / `v0.x` | :white_check_mark: |

## Security Design Principles

`go-rtps` enforces the following security invariants by default:

1. **Defensive Wire & Schema Parsing**: Strict upper bounds (`cdr.Limits`, `messages.MaxMessageSize`, `messages.MaxSubmessagesPerPacket`, `structure.MaxBitmapBits`, `behavior.MaxReassemblySampleBytes`) with continuous Go fuzzing (`make fuzz`).
2. **DDS-Security Primitives (`pkg/security`)**: Pure Go AES-256-GCM whole-message protection (`SRTPS_PREFIX`/`SEC_BODY`/`SRTPS_POSTFIX`) with monotonic per-peer replay defense, Fail-Closed Domain/Topic ACLs, X.509 certificate verification, and Go 1.27 FIPS 204 `crypto/mldsa` post-quantum signing.
3. **Zero-Leak Observability (`pkg/o11y`)**: Schema-level `@sensitive` auto-redaction (`slog.LogValuer` + `json:"-"`), `o11y.SanitizingHandler`, `log_type="audit"` log separation, and Fail-Closed local-only diagnostic endpoints (`127.0.0.1`/`::1` or `0600` Unix Domain Socket).

## Reporting a Vulnerability

If you discover a security vulnerability (such as a wire parser crash/DoS, cryptographic flaw, ACL bypass, or `@sensitive` data leak):

1. **Do NOT open a public GitHub issue.**
2. Report the issue privately via GitHub Security Advisories (`Security` -> `Advisories` -> `Report a vulnerability`) on `https://github.com/sh0jitmy/go-rtps`.
3. Include a minimal reproduction (e.g. crafted RTPS packet bytes, `.idl`/`.msg` snippet, or Go test case) and affected commit/version.
4. We aim to acknowledge reports within 72 hours and provide a coordinated remediation timeline.
