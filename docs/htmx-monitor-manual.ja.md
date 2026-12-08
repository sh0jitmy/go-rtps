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

# `rtpsctl ui` — HTMX RTPS モニター 利用者マニュアル

[English](htmx-monitor-manual.md) | **日本語**

`rtpsctl ui` は、`rtpsctl` 単一バイナリに完全内包（`//go:embed` + `html/template` + HTMX）された **Read-Only・Air-gapped・Node.js/npm 不要** の RTPS / DDS 監視ダッシュボードです。ペイロード本体を露出せず、外部ポートも開かずに、RTPS 通信状況・OpenDDS 相互運用・QoS 不一致・セキュリティイベントをブラウザからリアルタイムに確認できます。

---

## 1. セキュリティ設計の保証

- **ループバック限定（Fail-Closed）**: UI サーバは `127.0.0.1`・`::1`・`localhost` のみバインドします。`0.0.0.0` や外部 IP を指定すると起動時にエラー終了します。
- **完全 Read-Only**: `GET` / `HEAD` 以外の HTTP メソッドはすべて `405 Method Not Allowed` で拒否されます。UI からのデータ送信・設定変更・ACL 変更は一切できません。
- **Zero-Payload & マスキング**: ユーザーペイロード本体、`@sensitive` フィールド、秘密鍵、生スタックトレースは一切 HTML に出力されません。
- **閉域（Air-gapped）対応**: `htmx.min.js` と CSS はバイナリ内に埋め込まれ、厳格な `Content-Security-Policy`（`default-src 'self'`）を付与します。外部 CDN への通信はゼロです。

---

## 2. 監視対象 `go-rtps` ノード側の準備

稼働中の `go-rtps` アプリを監視するには、`dds.NewParticipant` に `dds.WithDiagServer` を指定します：

```go
// パターン A: ローカルループバック TCP（ローカル開発・SSH トンネル向け）
dp, err := dds.NewParticipant(ctx,
    dds.Domain(0),
    dds.WithName("edge-sensor-01"),
    dds.WithDiagServer("127.0.0.1:9464", "", true),
)

// パターン B: 所有者限定 (0600) Unix Domain Socket（本番 Linux 環境向け推奨）
dp, err := dds.NewParticipant(ctx,
    dds.Domain(0),
    dds.WithName("edge-sensor-01"),
    dds.WithDiagServer("", "/run/go-rtps/edge-sensor-01.sock", false),
)
```

---

## 3. 起動モードとクイックスタート

まず `rtpsctl` をビルド（またはリリースバイナリを取得）します：

```bash
make build
```

### モード A: ローカル `go-rtps` ノード接続（Attach）
1 台または複数台（カンマ区切り）のノードを横断監視します。AES-256-GCM 暗号化通信中のノードでも信頼境界内から安全に状態を観測できます：

```bash
# 単一ループバック接続
./bin/rtpsctl ui --addr 127.0.0.1:9464

# 複数ノードを 1 画面に集約
./bin/rtpsctl ui --addr 127.0.0.1:9464,127.0.0.1:9465

# ローカル 0600 Unix Domain Socket 接続
./bin/rtpsctl ui --socket /run/go-rtps/node-a.sock,/run/go-rtps/node-b.sock
```

起動後、ブラウザで `http://127.0.0.1:8088` を開きます。

### モード B: パッシブ OpenDDS / ROS 2 ドメイン監視
相手ノードに診断ソケットがなくても、SPDP/SEDP をパッシブ受信して **OpenDDS**・**ROS 2**・**Fast DDS**・**Cyclone DDS**・`go-rtps` の参加ノードを一覧表示します：

```bash
# Domain 0 のマルチキャスト SPDP 監視
./bin/rtpsctl ui --passive --domain 0

# Unicast InitialPeers 指定（Docker / VPN / マルチキャスト不可環境向け）
./bin/rtpsctl ui --passive --domain 0 --peers 127.0.0.1:7410,10.0.0.12:7410
```

※ `--addr` も `--socket` も指定せずに `./bin/rtpsctl ui` を実行すると、自動的に Domain 0 のパッシブ監視モードで起動します。

### モード C: ハイブリッド監視（ローカル `go-rtps` + パッシブ OpenDDS）
ローカルノードの内部メトリクス／エラーと、ネットワーク上の OpenDDS ピアを 1 画面で同時に確認できます：

```bash
./bin/rtpsctl ui --addr 127.0.0.1:9464 --passive --domain 0
```

### モード D: オフライン単一 HTML スナップショット出力（SSG）
Web サーバを起動せず、障害報告チケットや監査証跡にそのまま添付できる単一 HTML（CSS インライン済み）を書き出します：

```bash
./bin/rtpsctl ui --socket /run/go-rtps/node-a.sock --export ./rtps-snapshot.html
```

---

## 4. CLI オプション一覧 (`rtpsctl ui`)

| オプション | デフォルト | 説明 |
| :--- | :--- | :--- |
| `--listen` | `127.0.0.1:8088` | HTMX UI サーバのリッスンアドレス（非ループバックは拒否） |
| `--addr` | `""` | 監視対象のループバック診断アドレス（カンマ区切り可） |
| `--socket` | `""` | 監視対象の `0600` Unix Domain Socket パス（カンマ区切り可） |
| `--passive` | `false` | パッシブ SPDP/SEDP 監視を有効化（`--addr`/`--socket` 未指定時は自動 ON） |
| `--domain` | `0` | パッシブ監視する DDS Domain ID |
| `--peers` | `""` | パッシブ監視用の Unicast InitialPeers（`host:port` カンマ区切り） |
| `--export` | `""` | 指定パスへオフライン単一 HTML スナップショット（SSG）を出力して終了 |

---

## 5. 画面の見方・操作ガイド

1. **上部バー**:
   - セキュリティバッジ（`Read-Only • Loopback Only`）、監視モード表示、およびワンクリックでオフライン HTML を保存できる **Export Snapshot (HTML)** ボタンがあります。
2. **KPI サマリーバー**（2 秒自動更新）:
   - **Monitored Nodes**: 正常接続ターゲット数 / 全ターゲット数。
   - **Discovered Peers**: 発見済みのリモート RTPS Participant 数。
   - **Samples Pub / Sub**: 送信・受信サンプル総数。
   - **Retransmits**: Reliable `ACKNACK` による再送回数（1 以上で黄色強調）。
   - **QoS Mismatches**: RxO / XCDR 非互換イベント件数（1 以上で黄色強調）。
   - **Security Denies / Drops**: ACL 拒否・暗号検証失敗・リプレイ検知・不正パケット破棄件数（1 以上で赤色強調）。
3. **Topology & Endpoint Matching**（3 秒自動更新）:
   - **Peers テーブル**: リモート `GUID`、ベンダーバッジ（`OpenDDS`, `go-rtps`, `Fast DDS`, `Cyclone DDS`）、証明書 `Subject`、最終確認時刻。
   - **Local Endpoints テーブル**: ノード名、`Writer` / `Reader` 役割、Topic、DDS 型名、Reliability、およびマッチ済み相手数（1 以上は緑、0 は黄色）。
4. **Security & Target Health**（5 秒自動更新）:
   - 各監視ターゲットの疎通状態（`OK` / `UNREACHABLE`：内部接続エラー詳細は安全のためマスク表示）、暗号化・ACL 保護状態（`Protected` / `Plaintext`）、Domain ID を表示します。
5. **Live Error & Diagnostic Stream**（2 秒自動更新）:
   - **イベント種別プルダウン** と **フリーテキスト検索（Topic・Peer GUID・エラー内容）** でリアルタイムに絞り込めます。
   - エラーや不一致イベントには、修正方法を示す **Hint** がインライン表示されます。

---

## 6. 診断コード別トラブルシューティング一覧

| 診断コード | 重要度 | 意味と対処方法 |
| :--- | :--- | :--- |
| `DDS_INCOMPATIBLE_QOS` | 警告 | Writer/Reader 間の QoS が RxO 条件を満たしていません（例: `BestEffort` Writer vs `Reliable` Reader、または OpenDDS `XCDR2` vs `XCDR1`）。画面の **Hint** に従い `qos.Reliable()` や `qos.DataRepresentations(...)` を揃えてください。 |
| `DDS_SECURITY_ACCESS_DENIED` | エラー | Fail-Closed ACL により Publish または Subscribe が拒否されました。`(Subject, DomainID, Topic, Action)` に一致する `security.AccessRule` を設定してください。 |
| `DDS_SECURITY_CRYPTO_INVALID` | エラー | AES-256-GCM タグ検証失敗または鍵 ID 不一致です。通信ノード間の共有鍵と `CryptoTransform` 設定を確認してください。 |
| `DDS_SECURITY_REPLAY_DETECTED` | エラー | 重複または古い IV シーケンスカウンタを検知しました。ネットワーク上のパケット複製やリプレイ攻撃の有無を確認してください。 |
| `DDS_WIRE_MALFORMED_PACKET` | 警告 | RTPS パケット破損または CDR デコード失敗です。双方の `.idl`/`.msg` スキーマおよび XCDR 表現が一致しているか確認してください。 |
| `DDS_PEER_DISCOVERED` | 情報 | SPDP により新しいリモート Participant を発見しました。 |
| `DDS_ENDPOINT_MATCHED` | 情報 | ローカル Writer/Reader がリモート Endpoint と正常にマッチしました（交渉された `XCDR2_LE` / `CDR_LE` を表示）。 |

---

## 7. リモートサーバ（エッジ端末）からの安全な閲覧方法

`rtpsctl ui` はセキュリティ保護のため `0.0.0.0` バインドを意図的に禁止しています。リモートの Linux / エッジ端末を閲覧する場合は **SSH ポートフォワード** を使用してください：

```bash
# リモート（エッジ端末側）で起動
rtpsctl ui --socket /run/go-rtps/node.sock --listen 127.0.0.1:8088

# 手元 PC から SSH トンネルを張る
ssh -N -L 8088:127.0.0.1:8088 user@edge-host
```

その後、手元 PC のブラウザで `http://127.0.0.1:8088` にアクセスします。

---

## 8. HTTP エンドポイント一覧（運用・確認用）

| エンドポイント | メソッド | 説明 |
| :--- | :--- | :--- |
| `/` | `GET` | メイン HTMX ダッシュボード |
| `/healthz` | `GET` | ヘルスチェック（`{"status":"ok"}`） |
| `/ui/partials/kpi` | `GET` | KPI サマリー HTML パーシャル |
| `/ui/partials/topology` | `GET` | トポロジ・Endpoint 一覧 HTML パーシャル |
| `/ui/partials/security` | `GET` | ターゲット健全性・セキュリティ HTML パーシャル |
| `/ui/partials/diagnostics?code=&q=` | `GET` | フィルタ済み診断イベント HTML パーシャル |
| `/ui/export/snapshot.html` | `GET` | オフライン単一 HTML スナップショットのダウンロード |
| `/static/js/htmx.min.js`, `/static/css/monitor.css` | `GET` | バイナリ内包の静的アセット |
