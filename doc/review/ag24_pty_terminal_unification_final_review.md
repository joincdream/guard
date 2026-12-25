---
ticket: AG-24
thread: hnd-20261225-b9d9ceec
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: Frontend 3/3 PASS (typecheck·eslint·contract-check·vitest 312/312) · Web Go vet/race PASS · dist synced
date: 2026-12-25
tags: [guard, hotl-review, AG-24]
---

# [AG-24] HOTL 최종 리뷰 리포트 (TEST)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: 프론트엔드 3/3 PASS (33/33 files, 312/312 tests) · Go web `vet`/`-race` PASS · `web/dist` ↔ `internal/adapters/web/dist` 동기화 확인 · **범위 준수**: 일치 (Go 파일 미수정) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- 설계서(`doc/task/38_pty_terminal_ux_unification_plan.md`)의 3대 정책(`1-A` 단일 xterm.js 렌더링, `2-1` AppShell 하단 Split Dock, `3-1` 직접 제어 단일 개입)과 DEF-1~6 수정, Stage 0 계약(`web/src/contract/components.ts`) 및 디자인 토큰 불변식이 모두 정합하게 구현되었습니다.
- 1차 리뷰([ag24_pty_terminal_unification_test_review.md](./ag24_pty_terminal_unification_test_review.md))에서 지적한 `ag24_pty_terminal_unification.test.ts`의 P1 4건(조건부 단언 제거, SSE 세션 소멸 상태 단언 보강, 컴팩트 바 3칩 상한 스코프 한정 + 0건 경계, `ResizeObserver` `fitToWeb` on/off 및 16,384/16,385B UTF-8 경계)이 전량 모범 사례에 맞게 보완되었습니다.
- 에러 무시, 테스트 억지 통과용 하드코딩·임의 값 사용, 레거시 테스트 부당 약화 없음이 확인되어 최종 승인(`PLAN` 회신)합니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 종료 보고 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경됨 (정상) | `web/src/contract/components.ts` Stage 0 계약 준수, 40 Vue 파일·202 심볼 통과, 백엔드·스토어 하위 호환 유지 |
| 보안 / 격리 / 정책 | 통과 | 관전 모드 기본 잠금(`open`/`sessionId`/`vaultId` 전환 시 초기화), XSS 이스케이프, DENY 강등 유지, 디자인 토큰 위반 0건 |
| 테스트 품질 / 경계 커버리지 | 통과 | P1 4건 전량 해소(무조건 단언, SSE 소멸 상태 검증, 컴팩트 바 스코프 3칩 + 0건 경계, `ResizeObserver` on/off, 16,384/16,385B·4바이트 이모지 UTF-8 청킹), 레거시 테스트 약화 없음 |

## 4. 검증 게이트 요약
`make contract-check-frontend` PASS (40 Vue files, 202 PLAN symbols) · `make lint-frontend` PASS (`vue-tsc` + `eslint` 0 errors/warnings) · `make test-frontend` PASS (33/33 files, 312/312 tests) · `go vet` / `go test -race` (`./internal/adapters/web/...`, `./cmd/guard-web/...`) PASS · `diff -rq web/dist internal/adapters/web/dist` 일치. *(사전 존재 AG-23 Go 부채로 `make lint-web` 70건·`make contract-check-web` 13건 실패는 AG-24 범위 외)*

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 이미 열린 세션의 사이드바 `[터미널]` 아이콘(`aria-pressed="true"`) 재클릭 시 무동작 (비차단)
> - 설계서 §2.1은 동일 세션 재클릭 시 포커스 또는 닫기 토글을 기술하지만, 현재 `App.vue`의 `handleOpenTerminal`은 동일 `sessionId` 재클릭 시 no-op입니다. 후속 UX 개선 시 사이드바 토글 닫기 또는 포커스 명시 구현을 권장합니다.
> - 관련 코드: [App.vue:120-127 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/web/src/App.vue:120)

> [!info]- P2-2: `make review-web`의 AG-23 Go 백엔드 사전 부채 (`lint-web` 70건, `contract-check-web` 13건) (비차단)
> - AG-24에서 수정된 Go 파일은 0건이며, 실패 항목은 모두 선행 AG-23 커밋(`edecf4b`)의 `session_handler.go`, `ag23_live_terminal_api_test.go`, `ag23_websocket_middleware_test.go`에서 발생한 사전 부채입니다. 별도 정리 티켓으로 해소 권장합니다.
> - 관련 코드: [session_handler.go:346 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/internal/adapters/web/internal/api/session_handler.go:346)

> [!note]- 1차 P1 4건 해소 확인 및 세부 검증 로그
> - **P1-1 해소**: [ag24_pty_terminal_unification.test.ts:1099-1112](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:1099) — `if (sessionDetailBtn)` 제거, `expect(sessionDetailBtn, ...).toBeDefined()` 무조건 단언 적용.
> - **P1-2 해소**: [ag24_pty_terminal_unification.test.ts:1116-1161](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:1116) — 사이드바 터미널 버튼 0건, 드로어 유지 및 폴백 ID(`dev-app-`), `세션 상세` 버튼 미노출 단언.
> - **P1-3 해소**: [ag24_pty_terminal_unification.test.ts:687-743](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:687) — `[aria-label="활성 세션 상태 바"]` 스코프 한정으로 `recent_4..6` 포함·`oldest_1..3` 제외 및 `events: []` 시 `최근 도구` 미노출 단언.
> - **P1-4 해소**: [ag24_pty_terminal_unification.test.ts:420-505](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:420), [L1195-L1228](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:1195) — `activeObserver.trigger()`로 `fitToWeb=false`(미전송) vs `fitToWeb=true`(전송) 경계 검증 및 테이블 드리븐 `16384B`(1프레임)·`16385B`(2프레임)·`'a'.repeat(16381) + '🚀'`(4바이트 경계 걸침) 검증.
> - `make contract-check-frontend` → PASS (`40 Vue files, 202 PLAN contract symbols verified`)
> - `make lint-frontend` → PASS (`vue-tsc --noEmit` + `eslint .` 0 errors)
> - `make test-frontend` → PASS (`33 passed (33)`, `312 passed (312)`, 8.50s)
> - `git status -s -- web/src/ internal/adapters/web/internal/ internal/adapters/web/contract/ cmd/` → AG-24 프론트엔드 범위 외 변경 없음 확인

## 6. 다음 액션
- `PLAN`으로 최종 승인 회신(`--to plan --type review --thread hnd-20261225-b9d9ceec --ref doc/review/ag24_pty_terminal_unification_final_review.md`) 발행. (`PLAN`이 최종 완료 보고서 작성 및 사용자 종료 승인 요청 수행)
