# go-rtps — Pure Go 1.27 DDS / RTPS プロトコル & IDL / ROS `.msg` コンパイラ

[English](README.md) | **日本語**

`go-rtps` は、**Go 1.27** (`CGO_ENABLED=0`) で動作する Pure Go の **OMG DDSI-RTPS 2.3/2.4** プロトコル実装および **OMG IDL 4.2 / OpenDDS `#pragma` / ROS 2 `.msg`** 統一コンパイラです。
[Klapeyron/rtps-rs](https://github.com/Klapeyron/rtps-rs) の仕様忠実な層設計をベースに、**OpenDDS との相互運用最優先** と **「セキュアを確保しながら観測性を高める」UX 設計** を組み込んでいます。

---

## 主な特徴

1. **Go 1.27 ネイティブ API (`pkg/dds`)**:
   - **Generic Methods**: `dp.Publish[T](...)` / `dp.Subscribe[T](...)` / `dp.Topic[T](...)` による型安全で直感的なメソッド API。
   - **Go 標準イテレータ (`iter.Seq2`)**: `for sample, err := range reader.Samples(ctx)` で自然に購読。
   - **Promoted Field Struct Literals (`pkg/dds/qos`)**: フラットな QoS 設定初期化と関数オプションの両立。
   - **標準 `uuid` & `crypto/mldsa`**: 外部暗号ライブラリ・CGo なしで `GuidPrefix` 生成および FIPS 204 ポスト量子署名を実装。
2. **OMG IDL 4.2 + OpenDDS `#pragma` + ROS 2 `.msg` 統一コンパイラ (`cmd/rtps-idl`, `pkg/idl`)**:
   - XCDR1 (LE/BE) & XCDR2（`@appendable` `DHEADER`・4 バイトアラインメント）ゼロリフレクションコーデック生成。
   - `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY` および ROS 2 `pkg::msg::dds_::Type_` 命名規則に対応。
   - コンパイル時セキュリティリント（`IDL-SEC001`: unbounded 型 DoS 警告、`IDL-SEC002`: 機密フィールド `@sensitive` 漏れ警告）。
   - `@sensitive` 指定フィールドを自動マスクする `slog.LogValuer` と `json:"-"` を自動生成。
3. **OpenDDS 最優先の RTPS 2.3/2.4 相互運用 (`pkg/rtps/...`)**:
   - SPDP / SEDP 自動発見、`PID_DATA_REPRESENTATION` による XCDR2/XCDR1 自動交渉。
   - Stateful Reliable 再送 (`HEARTBEAT` / `ACKNACK` / `GAP`) と MTU 超過ペイロードの `DATA_FRAG` 自動分割・再構成。
   - QoS 不一致時に原因と修正案を返す構造化診断イベント (`DiagnosticEvent`)。
4. **Secure-by-Default × High-Observability (`pkg/security`, `pkg/o11y`, `cmd/rtpsctl`)**:
   - AES-256-GCM 全体メッセージ保護 (`SRTPS_PREFIX` / `SEC_BODY` / `SRTPS_POSTFIX`) + リプレイ防御 + Fail-Closed Domain/Topic ACL。
   - `log_type="audit"` 監査ログ分離 + 機密キー自動マスキング (`o11y.SanitizingHandler`)。
   - OTel / Prometheus 低カーディナリティメトリクス + Fail-Closed ローカル限定診断サーバ（`127.0.0.1` または `0600` Unix Domain Socket）。

---

## クイックスタート

### 1. スキーマから Go コードを生成（`.idl` または `.msg`）

```bash
make build
./bin/rtps-idl --in test/interop/opendds/telemetry.idl --out gen/telemetry_rtps.go --pkg gen
./bin/rtps-idl --in test/interop/opendds/Temperature.msg --ros-pkg sensor_msgs --out gen/temperature_rtps.go --pkg gen
```

### 2. Go 1.27 Generic Methods による Pub/Sub

```go
dp, err := dds.NewParticipant(ctx,
    dds.Domain(0),
    dds.WithName("edge-node-01"),
    dds.WithDiagServer("127.0.0.1:9464", "", true),
)
defer dp.Close()

writer, err := dp.Publish[*gen.Telemetry]("TelemetryTopic", qos.Reliable(), qos.TransientLocal())
reader, err := dp.Subscribe[*gen.Telemetry]("TelemetryTopic", qos.Reliable())

_ = writer.Write(ctx, &gen.Telemetry{SensorID: "s-01", TemperatureC: 24.5})
for sample, err := range reader.Samples(ctx) {
    if err != nil {
        break
    }
    // @sensitive フィールドは slog.LogValuer により自動で [REDACTED] 化される
    slog.InfoContext(ctx, "sample received", "data", sample.Data)
}
```

### 3. `rtpsctl` によるセキュア診断

```bash
./bin/rtpsctl doctor --domain 0
./bin/rtpsctl idl check test/interop/opendds/telemetry.idl
./bin/rtpsctl inspect --addr 127.0.0.1:9464
./bin/rtpsctl discover --domain 0 --duration 3s
./bin/rtpsctl ui --addr 127.0.0.1:9464 --passive --domain 0   # Read-Only HTMX モニター (127.0.0.1:8088)
./bin/rtpsctl ui --addr 127.0.0.1:9464 --export snapshot.html # オフライン単一 HTML (SSG) 出力
```

---

## 開発・検証コマンド

| コマンド | 説明 |
| :--- | :--- |
| `make test` | `-race` および `pkg/...` カバレッジ 80% 以上チェック付きテスト |
| `make e2e` | 実バイナリ (`rtps-idl`/`rtpsctl`)・暗号化 UDPv4・OpenDDS 相互運用の E2E テスト |
| `make e2e-report` | E2E/全テスト実行＋機密サニタイズ付き GitHub Pages 用 HTML レポート生成 (`test_reports/index.html`) |
| `make fuzz` | `pkg/cdr`, `pkg/rtps/messages`, `pkg/idl/idl4`, `pkg/idl/rosmsg` のファジング検証 |
| `make lint` | `golangci-lint`（v2）によるゼロ警告チェック |
| `make build` | `bin/rtps-idl` および `bin/rtpsctl` のビルド |
| `make interop-opendds` | OpenDDS スキーマ・XCDR2/XCDR1・ワイヤ相互運用テストの実行 |
| `make license-check` | 全 Go ファイルの Apache-2.0 ヘッダー検証 |
| `make release-check` | GoReleaser v2 設定検証 |
| `make self-eval` | `REQUIREMENTS.md` 自己評価スコア算出 |

---

## ドキュメント

- **HTMX RTPS モニター 利用者マニュアル (`rtpsctl ui`)**: [docs/htmx-monitor-manual.ja.md](docs/htmx-monitor-manual.ja.md) ([English](docs/htmx-monitor-manual.md))
- **アーキテクチャ設計書**: [docs/architecture.ja.md](docs/architecture.ja.md) ([English](docs/architecture.md))
- **ADR（意思決定記録）**: [docs/adr/ja/](docs/adr/ja/) ([English](docs/adr/))
