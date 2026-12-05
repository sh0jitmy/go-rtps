# CLAUDE.md

## プロジェクトの概要

`go-rtps` は、**Go 1.27 (`CGO_ENABLED=0`)** による Pure Go の **OMG DDSI-RTPS 2.3/2.4** プロトコル実装および **OMG IDL 4.2 / OpenDDS `#pragma` / ROS 2 `.msg`** 統一コンパイラです。
**OpenDDS 相互運用最優先** と **Secure-by-Default × High-Observability UX** を中核とし、品質・設計・セキュリティ・可観測性を担保するカスタムスキル（`.claude/skills/`・`.agents/skills/`）を同梱しています。

## AIエージェント（Claude Code）への指示

> [!IMPORTANT]
> - **スキルの厳格な適用**: コード実装・設計・レビュー時は `.claude/skills/`（`golang-design`, `golang-implementation`, `golang-lint-governance`, `golang-observability`, `golang-e2e-testing`, `network-design`, `documentation-governance` 等）に準拠してください。
> - **言語の統一**: コミットメッセージと PR タイトルは**英語**（Conventional Commits）、PR 本文・Issue・レビューコメント・ADR は**完全な日本語**で記述してください。
> - **セキュリティ & 観測性不変条件**: 診断/メトリクス/pprof エンドポイントは必ずループバックまたは `0600` UDS に限定し、`@sensitive` フィールドや機密属性を絶対に平文ログ出力しないでください。
> - **ライセンスヘッダーの維持**: 全 Go ファイルに Apache-2.0 ヘッダーを付与し、`make license-check` をパスさせてください。

## 開発・検証コマンド一覧

### Go 開発・テスト・セキュリティ検証
- **フォーマット**: `make fmt`
- **静的解析 (`golangci-lint`)**: `make lint`（0 issues 必須）
- **脆弱性診断 (`govulncheck`)**: `make vulncheck`
- **単体・結合テスト (`-race` / `goleak` / `pkg/...` カバレッジ >= 80%)**: `make test`
- **ファジング (`cdr` / `messages` / `idl4` / `rosmsg`)**: `make fuzz`
- **バイナリビルド (`bin/rtps-idl`, `bin/rtpsctl`)**: `make build`
- **OpenDDS 相互運用テスト**: `make interop-opendds`

### ガバナンス・スキル管理
- **ライセンスヘッダー検証**: `make license-check`
- **要件自己評価 (`REQUIREMENTS.md` 100% 維持)**: `make self-eval`
- **カスタムスキル検証**: `make check`
- **ワークフロー構文検証**: `make workflow-check`
