---
ticket: AG-17
thread: hnd-20261219-6104c56d
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 0
gates: make review-web PASS · make test-frontend PASS (17/17 files)
date: 2026-12-19
tags: [guard, hotl-review, AG-17]
---

# [AG-17 Stage 2] HOTL 리뷰 리포트 (TEST 최종 검증 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 0)
> **게이트**: `make review-web` PASS (`go vet`, `lint-web` 0건, `contract-check-web`, `go test -race`, `contract-check-frontend`) · `make test-frontend` PASS · **범위 준수**: 일치 (`ag17_workflow_api_test.go`, `ag17_workflow_guard.test.ts`) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **Web API 10종 + 예외·보안 전량 검증**: `internal/adapters/web/ag17_workflow_api_test.go`에서 REST API 10종, HTTP 400/403(`Origin`)/404/409(`INVALID_TRANSITION`), 빈 `invalidated_by_types: []` 보존, `YAMLDrift`·롤백·감사 로그, 멀티 Vault(`X-Guard-Vault`) 격리 및 Read-Only Vault `.guard/state.db` 미생성(`AG-7`)을 블랙박스로 검증.
- **프론트엔드 UI + `P1` 2건 회귀 봉인**: `web/src/components/ag17_workflow_guard.test.ts`에서 `AppShell` 배지, `WorkflowGateStrip` 4상태, `MessageCard` `ESCALATION` 배지, `WorkflowGuardPane` 전체 탭, 그리고 1차 리뷰에서 적발한 `P1-1`(`null`→`['fix','task']` vs `[]` 보존) 및 `P1-2`(Vault 전환 시 `workflowStore` 초기화·재조회) 회귀 테스트를 빠짐없이 검증.
- **권고**: AG-17 Stage 2 최종 승인(`APPROVED`). `PLAN`으로 회신하여 `AG-17` 최종 완료 보고(`--to human`) 진행 가능.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 인수 조건 / 경계 케이스 | 통과 | Web API 10종, HTTP 오류 코드(400/403/404/409), 멀티 Vault 격리, Read-Only Vault, UI 전체 컴포넌트 및 `P1` 2건 회귀 모두 검증 |
| 테스트 신뢰성 / 안티패턴 | 통과 | 블랙박스(`package web_test`), `t.TempDir()`/`t.Setenv()`/`afterEach` 격리, 에러 무시·하드코딩·억지 통과 없음 |
| 기존 테스트 약화 / 회귀 | 통과 | 기존 테스트 파일 수정 0건, 백엔드 `-race` 및 프론트엔드 전체 스위트 전량 통과 |

## 4. 검증 게이트 요약
- `make review-web`: PASS (`go vet`, `lint-web` 0 issues, `contract-check-web`, `go test -race`, `contract-check-frontend`)
- `make test-frontend`: PASS (17 test files 전량 통과)

## 5. 다음 액션
- Stage 2 최종 승인(`APPROVED`) 결과를 `PLAN`으로 회신 (`guard handoff send --to plan --type review --thread hnd-20261219-6104c56d --ref doc/review/ag17_stage2_test_review.md`).
- `PLAN`에서 `AG-17` Stage 1 + Stage 2 최종 완료 보고서 작성 및 `--to human` 종료 승인 요청 진행.
