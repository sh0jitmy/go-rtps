# ADR-0001: Pure Library & CLI 構成（案 B）と Go 1.27 採用

- **ステータス**: Accepted
- **日付**: 2026-11-29

## 背景 (Context)
`go-rtps` は Go 1.27 で OMG DDSI-RTPS 2.3/2.4 プロトコルおよび IDL/ROS `.msg` コンパイラを提供することを目的に新規構築された。初期テンプレート由来の Web UI (Gin/HTMX)・SQLite/ent・OpenAPI CRUD 資産は、DDS/RTPS ライブラリ利用者にとって不要な依存膨張となる。

## 選択肢 (Alternatives)
1. **案 A**: HTMX ダッシュボード・OTel・CI を残し RTPS Inspector UI として統合
2. **案 B**: Web/DB ボイラープレートを撤去し、Pure Go ライブラリ (`pkg/...`) + CLI (`cmd/rtps-idl`, `cmd/rtpsctl`) の最小依存構成にする
3. **案 C**: テンプレートを並列維持する

## 決定 (Decision)
**案 B** を採用し、Go バージョンを `go 1.27.4`、モジュールパスを `github.com/shjtmy/go-rtps` とする。Go 1.27 の **Generic Methods**（`dp.Publish[T]`, `dp.Subscribe[T]`）、**Promoted Field Struct Literals**（`pkg/dds/qos`）、標準 **`uuid`**（`GuidPrefix` 生成）、**`crypto/mldsa`**（ポスト量子署名）を全面的に活用する。

## 結果・影響 (Consequences)
- `CGO_ENABLED=0` の純粋な Go ライブラリ・単一バイナリ CLI として配布可能。
- `gin` / `ent` / `pgx` / `sqlite` 等の不要依存を排除し、ビルド速度とサプライチェーン安全性を向上。
