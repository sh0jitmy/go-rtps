<!--
Copyright 2026 [Copyright Holder]

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

Author: [YOUR_NAME]
-->

# `go-rtps` System Architecture & Technical Specifications

**English** | [日本語](architecture.ja.md)

This document describes the system architecture, package boundaries, protocol layers, and security/observability design of `go-rtps` — a Pure Go 1.27 OMG DDSI-RTPS 2.3/2.4 library and unified OMG IDL 4.2 / ROS 2 `.msg` compiler.

---

## 1. Overall Architecture (Pure Library & CLI)

```mermaid
flowchart TD
    CLI["CLI Tools\ncmd/rtps-idl & cmd/rtpsctl"]
    DDS["High-Level DDS API (Go 1.27 Generic Methods)\npkg/dds + pkg/dds/qos"]
    IDL["Unified Schema Compiler\npkg/idl (idl4 / rosmsg / ast / sem / codegen)"]

    subgraph RTPS["OMG DDSI-RTPS 2.3/2.4 Core (pkg/rtps)"]
        DISC["discovery\nSPDP / SEDP / OpenDDS XCDR2 Negotiation / RxO"]
        BEH["behavior\nStateful & Stateless Writer/Reader, Heartbeat/AckNack/Gap, DATA_FRAG"]
        MSG["messages\nRTPS Header, 13 Standard + 5 DDS-Security Submessages, Receiver"]
        STR["structure\nGUID (Go 1.27 uuid), EntityID, SeqNumSet, Locator, HistoryCache"]
        TR["transport\nUDPv4 (Multicast/Unicast/CIDR Allowlist) & MemoryTransport"]
    end

    CDR["XCDR1 & XCDR2 Codec\npkg/cdr (DoS Bounds Protection)"]
    SEC["DDS-Security\npkg/security (AES-256-GCM / Replay / ACL / X.509 + Go 1.27 ML-DSA)"]
    O11Y["Secure Observability\npkg/o11y (slog Sanitizer / Audit Split / OTel Metrics / Loopback-UDS Diag)"]

    CLI --> DDS
    CLI --> IDL
    CLI --> O11Y
    DDS --> DISC
    DDS --> BEH
    DDS --> SEC
    DDS --> O11Y
    DISC --> BEH
    DISC --> MSG
    BEH --> TR
    BEH --> MSG
    BEH --> STR
    MSG --> STR
    MSG --> CDR
    STR --> CDR
    SEC --> MSG
    SEC --> STR
```

---

## 2. Core Subsystems

### 2.1 XCDR1 & XCDR2 Codec (`pkg/cdr`)
- **OpenDDS 3.20+ First Interoperability**: Supports both XCDR1 (max 8-byte alignment) and XCDR2 (max 4-byte alignment + 4-byte `DHEADER` for `@appendable` structs).
- **Defensive Bounds Checking (`cdr.Limits`)**: Validates string lengths, sequence lengths, nesting depth, and total payload size prior to memory allocation to prevent OOM and amplification attacks.
- **RTPS Key Hashing**: Implements OMG RTPS §9.6.3.8 `ComputeKeyHash` (zero-padded for keys <= 16 bytes, MD5 for longer keys).

### 2.2 Unified OMG IDL 4.2 + ROS 2 `.msg` Compiler (`pkg/idl`, `cmd/rtps-idl`)
- **Dual Frontends, Single IR**: Normalizes OMG IDL 4.2 (including OpenDDS `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY`) via `pkg/idl/idl4` and ROS 2 `.msg` via `pkg/idl/rosmsg` into a shared `pkg/idl/ast` IR.
- **ROS 2 DDS Type Naming**: Maps `.msg` schemas to `pkg::msg::dds_::Type_` by default for seamless ROS 2 / OpenDDS compatibility.
- **Security & Interop Linter (`pkg/idl/sem`)**:
  - `IDL-SEC001`: Warns on unbounded `string` or `sequence<T>` DoS surfaces.
  - `IDL-SEC002`: Warns when fields with sensitive names (`token`, `password`, `secret`, etc.) omit `@sensitive`.
  - `IDL-INTEROP001`: Advises explicit `@final`/`@appendable`/`@mutable` on `@topic` structs for deterministic OpenDDS XCDR2 interop.
- **Go 1.27 Code Generation (`pkg/idl/codegen`)**: Emits zero-reflection `MarshalCDR`/`UnmarshalCDR`, `KeyHash()`, and `@sensitive`-redacting `slog.LogValuer` implementations.

### 2.3 RTPS 2.3/2.4 Wire, Behavior, Transport & Discovery (`pkg/rtps/...`)
- Inherits the clean specification-aligned module layout of [Klapeyron/rtps-rs](https://github.com/Klapeyron/rtps-rs) (`structure` / `messages` / `behavior` / `discovery`) while completing the full runtime stack:
  - All 13 standard RTPS submessages + 5 DDS-Security submessages (`SEC_*`, `SRTPS_*`) and the RTPS §8.3.4 `Receiver` state machine.
  - `StatefulWriter` / `StatefulReader` with Reliable `HEARTBEAT`/`ACKNACK`/`GAP` retransmission, strict in-order delivery buffering, and automatic `DATA_FRAG` fragmentation/reassembly.
  - SPDP/SEDP automatic discovery, OpenDDS `PID_DATA_REPRESENTATION` negotiation, and explainable RxO QoS mismatch diagnostics.

### 2.4 Secure-by-Default × High-Observability (`pkg/security`, `pkg/o11y`)
- **DDS-Security (`pkg/security`)**: Whole-RTPS-message AES-256-GCM encryption (`SRTPS_PREFIX`/`SEC_BODY`/`SRTPS_POSTFIX`), per-peer monotonic replay defense, Fail-Closed Domain/Topic ACLs, X.509 peer certificate verification, and Go 1.27 FIPS 204 `crypto/mldsa` (ML-DSA-65) signing.
- **Secure Observability (`pkg/o11y`)**:
  - `SanitizingHandler`: Automatic redaction of sensitive log keys + OTel `trace_id`/`span_id` correlation + `log_type="audit"` log separation.
  - Low-cardinality OTel/Prometheus metrics (p95/p99 latency histograms, retransmissions, dropped packets, security outcomes, QoS mismatches).
  - **Fail-Closed Local Diagnostic Plane**: `/metrics`, `/diag/snapshot`, and `/debug/pprof` (including Go 1.27 `goroutineleak`) strictly require `127.0.0.1`/`::1` or a `0600` Unix Domain Socket.

---

## 3. Architecture Decision Records (ADRs)
- [ADR-0001: Pure Library & CLI Layout (Plan B) and Go 1.27 Adoption](adr/0001-go-rtps-plan-b-go127.md)
- [ADR-0002: Unified OMG IDL 4.2 + OpenDDS Pragma + ROS 2 `.msg` IR Compiler](adr/0002-unified-idl-rosmsg-compiler.md)
- [ADR-0003: OpenDDS-First Interoperability (XCDR2/XCDR1 & PID_DATA_REPRESENTATION)](adr/0003-opendds-interop-xcdr2.md)
- [ADR-0004: Secure-by-Default × High-Observability UX Architecture](adr/0004-secure-observable-ux.md)
