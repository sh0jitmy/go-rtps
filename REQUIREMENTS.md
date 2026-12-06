# プロジェクト要件および自己評価チェックリスト (`go-rtps`)

[English](REQUIREMENTS.en.md) | **日本語**

本プロジェクトで実装した成果物が、確定した PRD・アーキテクチャ・品質ガバナンス要件をすべて満たしているかを自己評価するためのチェックリストです。

## 📋 要件チェックリスト

### 1. プロジェクト構成・Go 1.27 基盤（案 B）
- [x] **R-1.1 モジュール & Go 1.27.4 SSOT**: `go.mod` が `github.com/shjtmy/go-rtps` および `go 1.27.4` に統一され、CI が `go-version-file: 'go.mod'` を参照していること。
- [x] **R-1.2 Pure Library & CLI 構成（案 B）**: Web/DB テンプレート残骸を撤去し、`pkg/` + `cmd/rtps-idl` + `cmd/rtpsctl` の最小依存構成（`CGO_ENABLED=0`）となっていること。
- [x] **R-1.3 Go 1.27 言語機能の活用**: Generic Methods (`dp.Topic[T]`, `dp.Publish[T]`, `dp.Subscribe[T]`), Promoted Fields QoS, 標準 `uuid`, 標準 `crypto/mldsa` を活用していること。

### 2. IDL 4.2 + OpenDDS Pragma + ROS 2 `.msg` コンパイラ
- [x] **R-2.1 OMG IDL 4.2 & OpenDDS Pragma 解析**: `module`, `struct`, `enum`, `typedef`, `const`, `sequence`, `array`, `@topic`, `@key`, `@optional`, `@id`, `@appendable`, `@sensitive`, `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY` を解析できること。
- [x] **R-2.2 ROS 2 `.msg` 互換解析**: `.msg` 構文（`string<=N`, `T[N]`, `T[]`, `T[<=N]`, 定数, `# @key`, `# @sensitive`）および `pkg::msg::dds_::Type_` 型名マッピングをサポートすること。
- [x] **R-2.3 セキュリティ・互換リント & コード生成**: `IDL-SEC001`（unbounded DoS 警告）、`IDL-SEC002`（機密語彙 `@sensitive` 漏れ警告）、`IDL-INTEROP001`、および XCDR1/XCDR2 ゼロリフレクションコーデック・`KeyHash()`・`slog.LogValuer` 自動マスクを生成できること。

### 3. RTPS 2.3/2.4 プロトコル & OpenDDS 相互運用
- [x] **R-3.1 XCDR1 & XCDR2 コーデック**: XCDR1（8B align）と XCDR2（4B align + Delimited `DHEADER`）の双方向シリアライズおよび `cdr.Limits` による DoS 防御が実装されていること。
- [x] **R-3.2 RTPS ワイヤ & サブメッセージ**: Header、全標準サブメッセージ、`SEC_*`/`SRTPS_*`、`Receiver` 状態機械が LE/BE 往復テストおよび Fuzz テストをパスすること。
- [x] **R-3.3 Behavior 層 & Reliable 再送**: `Writer`/`Reader` による `HEARTBEAT`/`ACKNACK`/`GAP` 再送制御および `DATA_FRAG` 分割再構成が動作すること。
- [x] **R-3.4 SPDP / SEDP & OpenDDS 交渉**: SPDP/SEDP 自動発見、`PID_DATA_REPRESENTATION` (XCDR2/XCDR1) 交渉、および原因・修正ヒント付き RxO QoS 不一致診断が動作すること。
- [x] **R-3.5 OpenDDS 相互運用テストスイート**: `test/interop/opendds/` に `.idl` / `.msg` / `rtps.ini` と自動検証テストが整備されていること。

### 4. セキュア × 高観測性 UX & CLI
- [x] **R-4.1 DDS-Security 暗号・認証・ACL**: AES-256-GCM 全体保護（`SRTPS_*`）、単調リプレイ防御、Fail-Closed Domain/Topic ACL、X.509 + ML-DSA-65 署名が実装・検証されていること。
- [x] **R-4.2 セキュアロギング & 監査ログ分離**: `o11y.SanitizingHandler` による機密自動マスク、OTel トレース相関、および `log_type="audit"` 監査ログ分離が実装されていること。
- [x] **R-4.3 OTel / Prometheus & ローカル限定診断プレーン**: 低カーディナリティメトリクス（PromQL コメント付き）と Fail-Closed なループバック/0600 UDS 診断サーバが実装されていること。
- [x] **R-4.4 `rtps-idl` & `rtpsctl` CLI**: `idl gen/check`, `doctor`, `inspect`, `discover`, `version` がビルドおよび単体テストをパスすること。

### 5. 品質・テスト・リリースガバナンス
- [x] **R-5.1 並行安全性 & リークゼロ**: `-race` テスト全件パス、core package (`pkg/...`) カバレッジ 80% 以上、`goleak` による goroutine リーク 0 が保証されていること。
- [x] **R-5.2 静的解析・ライセンス・リリース検証**: `make lint` エラー 0、`make license-check` パス、`make fuzz` パス、`make build` パス、`make release-check` パス、および ADR-0001〜0004 が記録されていること。
- [x] **R-5.3 E2E テスト & リリース時 GitHub Pages 自動レポート公開**: `test/e2e/` による実バイナリ・暗号化 UDPv4・診断 UDS の E2E テストが実装され、`make e2e-report` およびリリースワークフロー (`.github/workflows/deploy.yml`) により機密サニタイズ済み HTML レポートと履歴 (`history.json`) が GitHub Pages へ自動デプロイされること。

---

## 📈 自己評価結果

- **合計要件数**: 17
- **達成要件数**: 18 / 18
- **適合率 (達成数/18)**: 100.00 %
