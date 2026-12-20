---
ticket: AG-16
thread: hnd-20261220-cf7ad8c2
review_target: dev
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: make review-web PASS · make lint-frontend PASS · make test-frontend PASS (139/139)
date: 2026-12-20
tags: [guard, hotl-review, AG-16]
---

# [AG-16 Stage 2] HOTL 리뷰 리포트 (DEV 구현 · TEST 선행 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: `make review-web` PASS (`go vet`, `lint-web` 0건, `contract-check-web`, `go test -race`, `contract-check-frontend` 28 Vue 파일 · 166 계약 심볼) · `make lint-frontend` PASS · `make test-frontend` PASS (17파일 139/139) · **범위 준수**: 일치 (Stage 2 Targets 13건) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **스펙·계약 정합**: `guard-web` 모드 시맨틱 REST API 9종, `ResolveKnownModes` 3개 저장소(`semantics`/`workflow`/`trust_policy`) 통합, `AG-17` 충돌 경고 배지, 프롬프트 미리보기, 불변 이력·롤백, 디자인 토큰·계약 검사가 설계서(v1.2)와 이탈 없이 구현됨.
- **보안·격리·리소스 무결성**: `X-Guard-Vault` 격리, Read-Only Vault `.guard/state.db` 미생성(`hasStateDB`), Vault 전환 시 `semanticsStore.clear()` 및 재조회, `defer cleanup()` 핸들 해제 모두 정상 확인.
- **권고**: 실질적 결함(`P0`/`P1`) 없음. 요청자인 `DEV`로 승인(`APPROVED`) 회신하여 `TEST` 단계(`ag16_semantics_api_test.go`, `ag16_mode_semantics.test.ts`) 진행.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 통과 | `contract-check-web`, `contract-check-frontend` (28 Vue 파일, 166 계약 심볼) 통과 |
| 보안 / 격리 / 정책 | 통과 | `X-Guard-Vault` 격리, Read-Only Vault DB 미생성(`AG-7`), 프론트엔드 Vault 전환 시 `semanticsStore` 초기화·재조회 확인 |
| 동시성 / 리소스 | 통과 | Go `-race` 통과, `semanticsRepo` `defer cleanup()` 누수 없음 |
| 스펙 범위 준수 | 통과 | 설계서 범위 외 임의 기능 추가·과잉 엔지니어링 없음 |

## 4. 검증 게이트 요약
- `make review-web`: PASS (`go vet`, `lint-web` 0 issues, `contract-check-web`, `go test -race`, `contract-check-frontend`)
- `make lint-frontend`: PASS (`vue-tsc --noEmit` + `eslint`)
- `make test-frontend`: PASS (17 test files, 139/139 tests)

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: `WorkflowGuardPane` 변경 시 `semanticsStore.fetchSemantics()` 역방향 재조회 여지 (비차단)
> - 시맨틱 변경 시에는 `syncAfterSemanticsChange()`가 `workflowStore.fetchWorkflow()`를 갱신하나, 반대로 같은 화면에서 `WorkflowGuardPane` 정책을 변경(저장/프리셋/롤백/복원/불러오기)할 때 `semanticsStore.fetchSemantics()`를 호출하면 `ModeSemanticsPane`의 `workflow_conflicts` 배지도 즉시 동기화됨.
> - 관련 코드: [App.vue:599-684 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/web/src/App.vue:599)

> [!info]- P2-2: `ModeSemanticsPane.vue` `handleSave`의 `hasLocalEdits` 조기 초기화 (비차단)
> - `handleSave()`가 emit 직후 `hasLocalEdits.value = false`로 설정하므로 백엔드 검증 오류로 저장이 실패했을 때 재시도하려면 입력을 다시 수정해야 함. 저장 성공 시 `props.semantics.effective.modes` watch가 이미 초기화하므로 `handleSave()`의 조기 리셋을 제거하면 오류 복구 UX가 개선됨.
> - 관련 코드: [ModeSemanticsPane.vue:218-226 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/web/src/components/policy/ModeSemanticsPane.vue:218)

## 6. 다음 액션
- 요청자인 `DEV`로 Stage 2 구현 코드 리뷰 승인(`APPROVED`) 회신 (`guard handoff send --to dev --type review --thread hnd-20261220-cf7ad8c2 --ref doc/review/ag16_stage2_dev_review.md`).
- `DEV`에서 `TEST` 모드로 Stage 2 검증 요청(`--to test --type verify`) 진행.
