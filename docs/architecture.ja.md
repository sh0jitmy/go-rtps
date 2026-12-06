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

[English](architecture.md) | **日本語**

本書は、Go 1.27 ターゲットの Pure Go DDS / RTPS プロトコル実装および OMG IDL 4.2 / ROS 2 `.msg` コンパイラ（`go-rtps`）のシステムアーキテクチャを詳述します。

---

## 1. 全体アーキテクチャ（案 B：Pure Library & CLI）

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

## 2. コアサブシステム設計

### 2.1 XCDR1 & XCDR2 コーデック (`pkg/cdr`)
- **OpenDDS 3.20+ 優先相互運用**: XCDR1（最大 8 バイトアラインメント）および XCDR2（最大 4 バイトアラインメント、`@appendable` 向け 4 バイト `DHEADER`）を双方サポート。
- **防御的境界チェック (`cdr.Limits`)**: 文字列長・シーケンス長・ネスト深度・総ペイロード長をメモリ確保前に厳格検証し、OOM / DoS 攻撃を防止。
- **キーハッシュ**: OMG RTPS §9.6.3.8 準拠の `ComputeKeyHash`（16 バイト以下はゼロパディング、超過時は MD5）。

### 2.2 統一 IDL 4.2 + ROS 2 `.msg` コンパイラ (`pkg/idl`, `cmd/rtps-idl`)
- **マルチフロントエンド**: OMG IDL 4.2 + OpenDDS `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY` (`pkg/idl/idl4`) と ROS 2 `.msg` (`pkg/idl/rosmsg`) を共通 IR (`pkg/idl/ast`) へ正規化。
- **ROS 2 型名互換**: `.msg` 定義を既定で `pkg::msg::dds_::Type_` へマッピング。
- **セキュリティ＆互換リント (`pkg/idl/sem`)**:
  - `IDL-SEC001`: 上限なし `string` / `sequence` による DoS リスク警告
  - `IDL-SEC002`: `token`/`password`/`secret` 等を含むフィールドの `@sensitive` 漏れ警告
  - `IDL-INTEROP001`: OpenDDS XCDR2 向け `@final`/`@appendable`/`@mutable` 明示推奨
- **Go 1.27 コード生成 (`pkg/idl/codegen`)**: ゼロリフレクション `MarshalCDR`/`UnmarshalCDR`、`KeyHash()`、および `@sensitive` フィールドを自動マスクする `slog.LogValuer` を生成。

### 2.3 RTPS 2.3/2.4 ワイヤ層・Behavior・Discovery (`pkg/rtps/...`)
- [Klapeyron/rtps-rs](https://github.com/Klapeyron/rtps-rs) の仕様準拠構造（`structure` / `messages` / `behavior` / `discovery`）を継承しつつ、以下を完全実装：
  - 全 13 種標準サブメッセージ + DDS-Security 5 種 (`SEC_*`, `SRTPS_*`) と `Receiver` 状態機械
  - `StatefulWriter`/`StatefulReader` による Reliable `HEARTBEAT` / `ACKNACK` / `GAP` 再送、および MTU 超過時の `DATA_FRAG` 分割再構成
  - SPDP / SEDP 自動発見、`PID_DATA_REPRESENTATION` 交渉、および原因・修正ヒント付き RxO QoS 不一致診断

### 2.4 セキュア × 高観測性アーキテクチャ (`pkg/security`, `pkg/o11y`)
- **DDS-Security (`pkg/security`)**: AES-256-GCM による全体メッセージ保護（`SRTPS_PREFIX` / `SEC_BODY` / `SRTPS_POSTFIX`）、送信元 `GuidPrefix` ごとの単調増加リプレイ防御、Fail-Closed Domain/Topic ACL、X.509 相互認証、および Go 1.27 標準 `crypto/mldsa` (FIPS 204 ML-DSA-65) 署名。
- **セキュア観測性 (`pkg/o11y`)**:
  - `SanitizingHandler`: 機密属性自動マスク + OTel `trace_id`/`span_id` 注入 + `log_type="audit"` 監査ログ分離
  - OTel / Prometheus 低カーディナリティメトリクス（p95/p99 遅延ヒストグラム、再送、パケット破棄、セキュリティイベント、QoS 不一致）
  - **Fail-Closed ローカル限定診断サーバ**: `/metrics`, `/diag/snapshot`, `/debug/pprof`（Go 1.27 `goroutineleak` 含む）は `127.0.0.1`/`::1` または `0600` Unix Domain Socket に限定。

---

## 3. ADR 一覧
- [ADR-0001: Pure Library & CLI 構成（案 B）と Go 1.27 採用](adr/0001-go-rtps-plan-b-go127.md)
- [ADR-0002: OMG IDL 4.2 + OpenDDS Pragma + ROS 2 `.msg` の統一 IR コンパイラ](adr/0002-unified-idl-rosmsg-compiler.md)
- [ADR-0003: OpenDDS 最優先の相互運用方針（XCDR2/XCDR1 両対応）](adr/0003-opendds-interop-xcdr2.md)
- [ADR-0004: Secure-by-Default × High-Observability UX アーキテクチャ](adr/0004-secure-observable-ux.md)
