## 📝 概要 / Summary
<!-- このPRの目的や変更内容について簡潔に記述してください。 -->


## 🔗 関連する Issue / Related Issues
- #<!-- Issue番号を記載してください -->

## 📦 変更カテゴリ / Change Category
<!-- 該当するカテゴリにチェックを入れてください。 -->
- [ ] CDR / XCDR1 / XCDR2 コーデック (`pkg/cdr`)
- [ ] IDL 4.2 / ROS 2 `.msg` コンパイラ (`pkg/idl`, `cmd/rtps-idl`)
- [ ] RTPS 2.3/2.4 ワイヤ / Behavior / Transport / Discovery (`pkg/rtps`)
- [ ] Go 1.27 高レベル DDS API & QoS (`pkg/dds`)
- [ ] セキュリティ (`pkg/security`: AES-256-GCM / リプレイ防御 / ACL / X.509 / ML-DSA)
- [ ] セキュア可観測性 (`pkg/o11y`: slog サニタイザ / 監査ログ / OTel / ローカル診断)
- [ ] 運用・診断 CLI (`cmd/rtpsctl`)
- [ ] OpenDDS 相互運用テスト (`test/interop/opendds`)
- [ ] CI / CD (GitHub Actions / GoReleaser / tagpr)
- [ ] AI スキル (`.claude/skills`, `.agents/skills`)
- [ ] ドキュメント / ADR / テンプレート
- [ ] その他

## 🛠️ 変更内容 / Changes
<!-- どのような変更を加えたかを箇条書きで記載してください。 -->
-

## 🧪 検証チェックリスト / Verification Checklist
<!-- 実施した検証にチェックを入れてください。 -->
- [ ] `make lint` が 0 issues で成功することを確認した
- [ ] `make test` が `-race`・`goleak`・`pkg/...` カバレッジ 80% 以上で PASS することを確認した
- [ ] `make e2e-report` で E2E テスト全件 PASS および GitHub Pages 用 HTML レポート生成を確認した
- [ ] `make fuzz` でパニック・クラッシュがないことを確認した
- [ ] `make vulncheck` で影響する脆弱性が 0 件であることを確認した
- [ ] `make build` で `bin/rtps-idl` および `bin/rtpsctl` がビルドできることを確認した
- [ ] `make interop-opendds` で OpenDDS 互換スキーマ・XCDR2/XCDR1 交渉テストが PASS することを確認した
- [ ] `make license-check` で全 Go ファイルのライセンスヘッダーが適切であることを確認した
- [ ] `make self-eval` で `REQUIREMENTS.md` の適合率が 100% であることを確認した
- [ ] AI スキル・ワークフロー変更時: `make check` および `make workflow-check` を確認した

## 🚨 注意事項・懸念点 / Notes & Concerns
<!-- 破壊的変更、OpenDDS 相互運用への影響、セキュリティ・観測性への影響があれば記述してください。 -->
-
