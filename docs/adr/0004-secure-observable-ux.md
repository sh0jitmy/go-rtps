# ADR-0004: Secure-by-Default × High-Observability UX Architecture

**English** | [日本語](ja/0004-secure-observable-ux.md)

- **Status**: Accepted
- **Date**: 2026-11-29

## Context
In DDS/RTPS systems, enabling wire encryption blinds external packet sniffers and makes troubleshooting difficult, while naive logging or diagnostic dumps risk leaking PII, credentials, or sensitive telemetry payloads.

## Decision
Standardize a 5-layer **Secure-by-Default × High-Observability** design:
1. **Schema-Driven Auto-Redaction (`@sensitive`)**: `rtps-idl` generates `slog.LogValuer` and `json:"-"` tags so `@sensitive` fields are structurally prevented from appearing in plaintext logs or JSON output.
2. **In-Trust-Boundary Diagnostics**: Discovery, ACL, crypto, and RxO QoS failures emit typed `DiagnosticEvent` records with human-readable explanations and remediation hints.
3. **Audit Log Separation (`log_type="audit"`)**: Authentication/ACL denials, AEAD tamper checks, replay detections, and diagnostic accesses are emitted via `o11y.SanitizingHandler` with `log_type="audit"`.
4. **Fail-Closed Local-Only Diagnostic Plane**: `/metrics`, `/diag/snapshot`, and `/debug/pprof` (including Go 1.27 `goroutineleak`) refuse non-loopback binds (`127.0.0.1`/`::1` or `0600` UDS only).
5. **Pure Go DDS-Security**: AES-256-GCM (`SRTPS_PREFIX`/`SEC_BODY`/`SRTPS_POSTFIX`) + monotonic replay defense + X.509 & Go 1.27 `crypto/mldsa` (FIPS 204 ML-DSA-65).

## Consequences
- Operators can live-inspect encrypted nodes via `rtpsctl inspect --socket ...` and Prometheus/OTel metrics without exposing plaintext payloads or opening external management ports.
