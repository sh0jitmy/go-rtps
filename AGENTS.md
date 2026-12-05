# AGENTS.md - Antigravity Agent Guidelines for `go-rtps`

This document provides behavioral constraints, architectural conventions, and execution workflows for AI coding agents working in `go-rtps`.

## Repository Overview

`go-rtps` is a Pure Go 1.27 (`CGO_ENABLED=0`) OMG DDSI-RTPS 2.3/2.4 protocol library and unified OMG IDL 4.2 / OpenDDS `#pragma` / ROS 2 `.msg` compiler with OpenDDS interoperability and Secure-by-Default × High-Observability UX:
1. **XCDR1 & XCDR2 Codec (`pkg/cdr`)**: Defensive bounds-checked CDR serialization supporting XCDR1 (8-byte align) and XCDR2 (4-byte align + `@appendable` DHEADER).
2. **Unified IDL / ROS `.msg` Compiler (`pkg/idl`, `cmd/rtps-idl`)**: Parses IDL 4.2, OpenDDS pragmas, and ROS 2 `.msg` into a shared AST, performs security/interop linting (`IDL-SEC001`, `IDL-SEC002`, `IDL-INTEROP001`), and emits zero-reflection Go 1.27 codecs with `@sensitive` `slog.LogValuer` redaction.
3. **RTPS 2.3/2.4 Wire, Behavior, Transport & Discovery (`pkg/rtps/...`)**: Standard + DDS-Security submessages, `Receiver` state machine, Reliable `HEARTBEAT`/`ACKNACK`/`GAP` retransmission, `DATA_FRAG` reassembly, `UDPv4` (with CIDR allowlist) / `MemoryTransport`, SPDP/SEDP discovery, and OpenDDS `PID_DATA_REPRESENTATION` negotiation.
4. **DDS-Security & Secure Observability (`pkg/security`, `pkg/o11y`)**: AES-256-GCM message protection with replay defense, Fail-Closed ACL, X.509 + Go 1.27 `crypto/mldsa` signing, `slog` sanitizer with `log_type="audit"` separation, low-cardinality OTel/Prometheus metrics, and Fail-Closed loopback/0600 UDS diagnostic plane.
5. **Go 1.27 DDS API & CLI (`pkg/dds`, `cmd/rtpsctl`)**: Generic Methods (`dp.Publish[T]`, `dp.Subscribe[T]`), `iter.Seq2` sample iteration, and `rtpsctl` diagnostics.

---

## Agent Behavioral Rules

1. **License Header Integrity**: Every `.go` file must contain the standard Apache-2.0 and Author header (`make license-check`).
2. **SSOT Principle**: Go version is unified in `go.mod` (`go 1.27.4`); GitHub Actions workflows must use `go-version-file: 'go.mod'`. Version metadata lives in `internal/version/version.go`.
3. **Zero-Lint & Parallel-Test Governance**: `make lint` (`golangci-lint run ./...`) must pass with 0 issues; all unit tests use `t.Parallel()` and `goleak` verifies zero goroutine leaks.
4. **Security & Redaction Invariants**: Never bind diagnostic/metrics/pprof endpoints outside loopback or `0600` UDS; never log unredacted `@sensitive` fields or raw secrets.
5. **Requirements Compliance**: Run `make self-eval` and maintain 100% compliance in `REQUIREMENTS.md`.
