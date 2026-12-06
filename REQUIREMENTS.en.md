# Project Requirements & Self-Evaluation Checklist (`go-rtps`)

**English** | [日本語 (Self-Eval Source)](REQUIREMENTS.md)

This checklist tracks all functional, interoperability, security, observability, and quality governance requirements for `go-rtps`.

## Requirements Checklist

### 1. Project Layout & Go 1.27 Foundation (Plan B)
- [x] **R-1.1 Module & Go 1.27.4 SSOT**: `go.mod` targets `github.com/shjtmy/go-rtps` and `go 1.27.4`, with GitHub Actions referencing `go-version-file: 'go.mod'`.
- [x] **R-1.2 Pure Library & CLI Layout (Plan B)**: Template Web/DB boilerplate removed; minimal-dependency `CGO_ENABLED=0` structure (`pkg/`, `cmd/rtps-idl`, `cmd/rtpsctl`).
- [x] **R-1.3 Go 1.27 Language & Stdlib Adoption**: Generic Methods (`dp.Topic[T]`, `dp.Publish[T]`, `dp.Subscribe[T]`), Promoted-Field QoS struct literals, stdlib `uuid`, and stdlib `crypto/mldsa`.

### 2. Unified IDL 4.2 + OpenDDS Pragma + ROS 2 `.msg` Compiler
- [x] **R-2.1 OMG IDL 4.2 & OpenDDS Pragma Parsing**: Supports `module`, `struct`, `enum`, `typedef`, `const`, `sequence`, `array`, `@topic`, `@key`, `@optional`, `@id`, `@appendable`, `@sensitive`, and `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY`.
- [x] **R-2.2 ROS 2 `.msg` Compatibility**: Parses `.msg` syntax (`string<=N`, `T[N]`, `T[]`, `T[<=N]`, constants, `# @key`, `# @sensitive`) and maps types to `pkg::msg::dds_::Type_`.
- [x] **R-2.3 Security/Interop Linting & Codegen**: Emits `IDL-SEC001`, `IDL-SEC002`, `IDL-INTEROP001`, zero-reflection XCDR1/XCDR2 codecs, `KeyHash()`, and `@sensitive`-redacting `slog.LogValuer`.

### 3. RTPS 2.3/2.4 Protocol & OpenDDS Interoperability
- [x] **R-3.1 XCDR1 & XCDR2 Codec**: Bidirectional XCDR1 (8B align) and XCDR2 (4B align + `DHEADER`) with `cdr.Limits` DoS protection.
- [x] **R-3.2 RTPS Wire & Submessages**: Header, all 13 standard submessages + 5 DDS-Security submessages, and `Receiver` state machine verified with LE/BE round-trip and fuzz tests.
- [x] **R-3.3 Behavior & Reliable Delivery**: `Writer`/`Reader` Reliable `HEARTBEAT`/`ACKNACK`/`GAP` retransmission, strict in-order delivery, and `DATA_FRAG` reassembly.
- [x] **R-3.4 SPDP / SEDP & OpenDDS Negotiation**: Automatic discovery, `PID_DATA_REPRESENTATION` (XCDR2/XCDR1) negotiation, and explainable RxO QoS mismatch diagnostics.
- [x] **R-3.5 OpenDDS Interoperability Suite**: `.idl`, `.msg`, `rtps.ini`, and automated verification tests in `test/interop/opendds/`.

### 4. Secure × High-Observability UX & CLI
- [x] **R-4.1 DDS-Security Crypto, Auth & ACL**: AES-256-GCM (`SRTPS_*`), monotonic replay defense, Fail-Closed Domain/Topic ACLs, and X.509 + ML-DSA-65 signing.
- [x] **R-4.2 Secure Logging & Audit Separation**: `o11y.SanitizingHandler`, OTel trace correlation, and `log_type="audit"` separation.
- [x] **R-4.3 OTel / Prometheus & Local-Only Diag Plane**: Low-cardinality metrics and Fail-Closed loopback / `0600` UDS diagnostic server.
- [x] **R-4.4 `rtps-idl` & `rtpsctl` CLIs**: `idl gen/check`, `doctor`, `inspect`, `discover`, and `version` built and unit-tested.

### 5. Quality, E2E & Release Governance
- [x] **R-5.1 Concurrency Safety & Zero Leaks**: `-race` passing, `pkg/...` coverage >= 80%, and zero goroutine leaks (`goleak`).
- [x] **R-5.2 Static Analysis, License & Release Checks**: `make lint` 0 issues, `make license-check`, `make fuzz`, `make vulncheck`, `make build`, and ADR-0001..0004.
- [x] **R-5.3 E2E Suite & GitHub Pages Report**: `test/e2e/` real-binary & encrypted UDPv4 E2E suite plus automated GitHub Pages E2E HTML report publishing on `main` and releases.

---

## Compliance Summary
- **Total Requirements**: 18
- **Achieved**: 18 / 18 (**100.00%**)
