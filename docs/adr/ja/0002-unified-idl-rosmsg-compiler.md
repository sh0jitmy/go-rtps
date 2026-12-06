# ADR-0002: OMG IDL 4.2 + OpenDDS Pragma + ROS 2 `.msg` の統一 IR コンパイラ

- **ステータス**: Accepted
- **日付**: 2026-11-29

## 背景 (Context)
OpenDDS 利用者は OMG IDL 4.2（`@topic`, `@key`, `@appendable`, `@OpenDDS::data_representation`）およびレガシー `#pragma DCPS_DATA_TYPE` / `DCPS_DATA_KEY` を使用し、ロボティクス利用者は ROS 2 `.msg` ファイルを使用する。

## 決定 (Decision)
`pkg/idl/idl4` と `pkg/idl/rosmsg` の 2 つのフロントエンドパーサを共通中間表現 `pkg/idl/ast` へ正規化し、`pkg/idl/sem`（型解決・OpenDDS pragma 適用・セキュリティ/DoS リント）および `pkg/idl/codegen`（ゼロリフレクション XCDR1/XCDR2 コーデック + `KeyHash()` + `@sensitive` マスク付き `slog.LogValuer`）を共有する。

## 結果・影響 (Consequences)
- `.idl` と `.msg` の両方で同一の高信頼なコード生成とセキュリティリント (`IDL-SEC001`, `IDL-SEC002`) を享受できる。
- ROS 2 `.msg` は既定で `pkg::msg::dds_::Type_` の DDS 型名へマッピングされ、OpenDDS / ROS 2 とそのまま相互運用可能。
