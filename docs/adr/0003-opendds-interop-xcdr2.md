# ADR-0003: OpenDDS 最優先の相互運用方針（XCDR2/XCDR1 両対応と PID_DATA_REPRESENTATION 交渉）

- **ステータス**: Accepted
- **日付**: 2026-11-29

## 背景 (Context)
OpenDDS 3.20 以降の DataWriter は既定で **XCDR2**（最大 4 バイトアラインメント、`@appendable` に対する 4 バイト `DHEADER`）を送信し、DataReader は XCDR2 と XCDR1 の両方を受け入れる。XCDR1 のみの実装では OpenDDS のデフォルト設定と通信できない。

## 決定 (Decision)
1. `pkg/cdr` で XCDR1 (`CDR_LE`/`CDR_BE`, max align 8) と XCDR2 (`XCDR2_LE`/`XCDR2_BE`/`D_CDR2_*`, max align 4 + Delimited header) の双方を完全実装する。
2. `pkg/rtps/discovery` の SEDP で `PID_DATA_REPRESENTATION` (`0x0073`) を送受信し、Writer 既定 `[XCDR2]`・Reader 既定 `[XCDR2, XCDR1]` として OpenDDS と自動交渉する。
3. 不一致時は `DiagnosticEvent` (`DDS_INCOMPATIBLE_QOS`) として原因と修正案を即時通知する。

## 結果・影響 (Consequences)
- OpenDDS 3.20+ のデフォルト構成と追加設定なしで相互運用可能。レガシー XCDR1 ピアとも自動フォールバック交渉が可能。
