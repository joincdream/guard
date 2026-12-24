---
ticket: AG-20
thread: hnd-20261224-e2b9eb14
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: 6/6 PASS (vet · gofmt · lint-web · contract-check-web · lint-frontend · contract-check-frontend · Go -race + Vitest 30/30 · 273/273)
date: 2026-12-24
tags: [guard, hotl-review, AG-20]
---

# [AG-20] HOTL 리뷰 리포트 — 종료 스레드·승인 대기 정합성 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: 6/6 PASS (`go vet`, `gofmt`, `lint-web`, `contract-check-web`, `lint-frontend`, `contract-check-frontend`, Go `-race` + Vitest 30/30 · 273/273) · **범위 준수**: Targets 일치 · Zero Contract Change · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/35_ag20_closed_thread_pending_consistency_plan.md`의 3대 불변식(닫힌 스레드 승인 대기 제외, `CloseThread` 시 `HUMAN` 대상만 PTY Push 없이 자동 확인·에이전트 대상 보존, 닫힌 스레드에 유효한 `Send` 시 자동 재개)과 `ThreadDetailPane.vue` 방어 배너가 일관되게 구현되었습니다.
- 운영자 중점 감사 결과, **예외·경계 케이스**(대소문자 `HUMAN`/`--escalate`·기 `rejected`·에이전트 티켓 혼재, 빈 `actor`·중복 종료 멱등성, 검증 실패·Workflow Guard 차단 시 `closed` 유지, `--parent` 별칭, HOTL `auto` 재오픈 시 Scope Lock 적용 순서, 동시 `Send`/`Close`/`Reopen` `-race`, 레거시 DB 닫힌 상태·빈 `RootID`, `SessionService` `WAIT` 해소, `EventBroker` `approval_required` 차단 및 `handoffs_updated`/`sessions_updated` 전파, Multi-Vault E2E, 레거시 `pending` 배너)가 전 계층에서 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 행동 검증 약화는 없으며, 기존 테스트 2건(`v3_blackbox_test.go` `HUB-CL-03`, `service_test.go` `BE-SV-02`) 수정은 `AG-20`에서 명시적으로 개정된 불변식 1·3에 맞춘 정당한 스펙 정합화입니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경 없음 | Zero Contract Change — 기존 Go/TS 계약 및 SQLite 스키마 무변경, 기존 DB 레거시 닫힌 스레드도 마이그레이션 없이 즉시 정리 |
| 보안 / 격리 / 정책 | 통과 | `CloseThread`는 `IsHumanTarget`만 `sent` 전환하며 에이전트 대상 `pending_approval` 임의 승인·PTY Push 없음, 검증/Workflow Guard 차단 시 `closed` 유지, 디자인 토큰 위반 0건 (38 Vue 파일 검증) |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴 없음, `HUB-CL-02`(에이전트 티켓 유지) 등 핵심 불변식 보존, 신규 4개 테스트 파일이 동시성(`-race`)·순서 버그·Multi-Vault E2E 직접 검증 |

## 4. 검증 게이트 요약
`go vet ./...` PASS · `gofmt` 0건 · `make lint-web` 0 issues · `make contract-check-web` PASS · `make lint-frontend` (`vue-tsc` + `eslint`) PASS · `make contract-check-frontend` (38 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · `go test -race` (`handoff`, `web/internal/...`, `web` AG-20 E2E) PASS · Vitest **30/30 파일, 273/273 테스트** PASS

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: `CloseThread` 루프 중 `Transition` 오류 시 `reconcileWorkspaceScopes` 미호출 (비차단)
> - `CloseThread`에서 `SetThreadStatus(ThreadClosed)` 직후 `HUMAN` 티켓 전환 루프 중 동시 승인 등으로 `Transition` 오류가 발생하면 조기 반환되어 `reconcileWorkspaceScopes`가 생략될 수 있습니다. 단, `CloseThread` 재호출이 멱등하게 동작해 즉시 복구됩니다.
> - 관련 코드: [coordinator.go:674-692 (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/hub/handoff/coordinator.go:674)

> [!info]- P2-2: 커밋 시 `internal/adapters/web/dist/assets/` 신규 번들 강제 스테이징 주의 (비차단)
> - `internal/adapters/web/dist/index.html`(`14:34:01`)이 최종 소스(`14:33:34`) 이후 정상 동기화되었으나, `.gitignore`의 `dist/` 규칙으로 신규 해시 에셋이 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 에셋 삭제분과 함께 `git add -f internal/adapters/web/dist/assets/`를 포함해야 `go:embed dist` 정합성이 유지됩니다.
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `go vet ./...` & `gofmt -l <AG-20 Go 파일 10건>`: **PASS** (출력 0건)
> - `make lint-web` (`0 issues.`) & `make contract-check-web`: **PASS**
> - `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) & `make contract-check-frontend` (`38 Vue files, 189 PLAN contract symbols verified`): **PASS**
> - `go test -race ./internal/hub/handoff -run 'TestAG20|TestV3'`: **PASS**
> - `go test -race ./internal/adapters/web/internal/...`: **PASS** (`middleware`, `service`, `storage` 전량 `ok`)
> - `go test -race -v -count=1 ./internal/adapters/web -run 'TestAG20'`: **PASS** (`TestAG20_MultiVaultAndAPI_ClosedThreadPendingConsistency`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`30 passed (30)`, `273 passed (273)`)

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
