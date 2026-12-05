# ADR-0004: Secure-by-Default × High-Observability UX アーキテクチャ

- **ステータス**: Accepted
- **日付**: 2026-11-29

## 背景 (Context)
DDS/RTPS において通信暗号化を有効にするとパケットキャプチャによる調査が困難になる一方、ログや診断出力にペイロードをそのまま出すと機密情報（認証トークン、位置情報、PII）が漏洩する。

## 決定 (Decision)
以下の 5 層で「セキュアを確保しながら観測性を高める」設計を標準化する：
1. **スキーマ駆動自動マスキング (`@sensitive`)**: コンパイラが `slog.LogValuer` と `json:"-"` を自動生成し、ログや診断出力での平文露出を構造的に防止。
2. **信頼境界内での診断イベント**: 暗号化・ACL・RxO QoS の失敗理由を型付き `DiagnosticEvent`（原因＋修正ヒント）として通知。
3. **監査ログ分離 (`log_type="audit"`)**: 認証/ACL 拒否・改ざん・リプレイ検知・診断ソケットアクセスを `o11y.SanitizingHandler` 経由で通常ログと分離出力。
4. **Fail-Closed ローカル限定診断プレーン**: `/metrics`, `/diag/snapshot`, `/debug/pprof`（Go 1.27 `goroutineleak` 含む）は `127.0.0.1`/`::1` または `0600` Unix Domain Socket に限定し、外部バインド指定時は起動エラーとする。
5. **DDS-Security 準拠暗号・量子耐性拡張**: AES-256-GCM (`SRTPS_PREFIX`/`SEC_BODY`/`SRTPS_POSTFIX`) + リプレイ防御 + X.509/Go 1.27 `crypto/mldsa` (FIPS 204)。

## 結果・影響 (Consequences)
- 暗号化通信中であっても `rtpsctl inspect --socket ...` と Prometheus/OTel 指標からノード状態・QoS 不一致・再送率・セキュリティイベントを安全に観測できる。
