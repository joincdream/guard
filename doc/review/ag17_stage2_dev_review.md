---
ticket: AG-17
thread: hnd-20261219-6104c56d
review_target: dev
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: make review-web PASS · make contract-check-frontend PASS · make lint-frontend PASS · make test-frontend PASS
date: 2026-12-19
tags: [guard, hotl-review, AG-17]
---

# [AG-17 Stage 2] HOTL 리뷰 리포트 (DEV 재리뷰 · TEST 선행)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: `make review-web` PASS · `make contract-check-frontend` PASS · `make lint-frontend` PASS · `make test-frontend` PASS · **범위 준수**: 일치 (Stage 2 Targets 19건) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **1차 리뷰 `P1` 2건 전량 해소**: ① `WorkflowGuardPane.vue` `clonePolicy`에서 `invalidated_by_types` 미지정(`null`) 시 `['fix', 'task']` 기본값 의미를 보존하고 명시적 `[]`만 빈 배열로 유지하도록 수정, ② `App.vue` Vault 전환(`resetVaultScopedUiState`·`handleSelectVault`·`activeVaultId` watch) 시 `workflowStore` 전체 상태 초기화 및 재조회 반영.
- **결정론적 게이트 전량 통과**: Go 백엔드(`go vet`, `lint-web`, `contract-check-web`, `go test -race`) 및 프론트엔드(`vue-tsc`, `contract-check-frontend`, `eslint`, `vitest`) 모두 0건 오류 통과.
- **권고**: Stage 2 구현 코드 리뷰 승인(`APPROVED`). 요청자인 `DEV`로 회신하여 `TEST` 단계(`ag17_workflow_api_test.go`, `ag17_workflow_guard.test.ts`) 진행.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 통과 | `contract-check-web`, `contract-check-frontend` (27 Vue 파일, 147 계약 심볼) 통과 |
| 보안 / 격리 / 정책 | 통과 | 백엔드 `X-Guard-Vault`·Read-Only Vault 보호 및 프론트엔드 Vault 전환 시 `workflowStore` 완전 초기화·재조회 확인 |
| 데이터 무결성 | 통과 | `invalidated_by_types` `null`(기본 `fix,task`) vs `[]`(무효화 없음) 구분 보존 확인 |
| 동시성 / 리소스 | 통과 | Go `-race` 통과, `workflowRepo` `defer cleanup()` 누수 없음 |

## 4. 검증 게이트 요약
- `make review-web`: PASS (`go vet`, `lint-web` 0 issues, `contract-check-web`, `go test -race`, `contract-check-frontend`)
- `make lint-frontend` / `make test-frontend`: PASS

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: `thread_service.go`의 `Overview`·`evaluateWorkflowGates` 오류 로깅 보강 여지 (비차단)
> - 관련 코드: [thread_service.go:114-119 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/internal/adapters/web/internal/service/thread_service.go:114)

> [!info]- P2-2: `useEventSync.ts`의 `onHandoffsUpdated` 조건부 `fetchAudits()` 최적화 여지 (비차단)
> - 관련 코드: [useEventSync.ts:53-57 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/web/src/stores/useEventSync.ts:53)

## 6. 다음 액션
- 요청자인 `DEV`로 Stage 2 구현 코드 리뷰 승인(`APPROVED`) 회신 (`guard handoff send --to dev --type review --thread hnd-20261219-6104c56d --ref doc/review/ag17_stage2_dev_review.md`).
- `DEV`에서 `TEST` 모드로 Stage 2 검증 요청(`--to test --type verify`) 진행.
