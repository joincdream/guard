---
ticket: AG-22
thread: hnd-20261223-fa42bd7f
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: 6/6 PASS (vet · lint-web · contract-check-web · lint-frontend · contract-check-frontend · Go -race + Vitest 225/225)
date: 2026-12-23
tags: [guard, hotl-review, AG-22, deny-demotion]
---

# [AG-22] HOTL 리뷰 리포트 — DENY 정책 차단 경보 강등 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: 6/6 PASS (`go vet`, `gofmt`, `lint-web`, `contract-check-web`, `lint-frontend`, `contract-check-frontend`, Go `-race` + Vitest 25/25 · 225/225) · **범위 준수**: Targets 6/6 일치 · Zero Contract Change · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/31_ag22_deny_demotion_plan.md` 설계대로 `DENY` 정책 차단이 파이프라인 `blocked` / 스레드 `AttentionBlocked` / 상시 화면 빨간 노이즈로 승격되지 않고, 저채도 감사 정보(`정책 차단 N건`)로 강등되었음을 확인했습니다.
- 운영자 중점 감사 결과, **예외·경계 케이스**(단건·10연속 DENY + `SessionStateBlocked`, `paused`/승인 대기/일시정지 결합, 빈 `Events`, 혼합 ALLOW/DENY 최신 규칙 추출, 타 스레드 전환 세션 `unobserved`, 종료 세션 `sender_violations` 잔존, 에스컬레이션·미해소 반려·관문 무효화 진짜 경보 보존, 세션 감사 화면 3종 보존)가 전 계층에서 충분히 검증되었습니다.
- 테스트를 억지로 성공시키기 위한 우회 코드나 행동 검증 약화는 없으며, 기존 7개 테스트 파일의 수정은 모두 구 `DENY → BLOCKED`/빨간 배지 단언을 `AG-22` 스펙에 맞게 정합화한 정당한 변경입니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경 없음 | Zero Contract Change — 기존 `DenyCount`·`TotalDenyCount`·`SenderViolations`·`RuleName` 감사 필드 100% 보존 |
| 보안 / 격리 / 정책 | 통과 | 정책 차단 강제 동작 및 감사 화면(`SessionListPane`·`SessionDetailPane`·`SessionEventAccordion`) 100% 보존, 진짜 `blocked`(에스컬레이션·미해소 반려)·관문 무효화 경보 무결함, 디자인 토큰 위반 0건 |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴·하드코딩 없음, 기존 테스트 7개 파일의 구 스펙 단언만 정합화하고 핵심 행동 검증(세션 점프·그룹 정렬·차단 경보) 유지 |

## 4. 검증 게이트 요약
`go vet ./...` PASS · `gofmt` 0건 · `make lint-web` 0 issues · `make contract-check-web` PASS · `make lint-frontend` (`vue-tsc` + `eslint`) PASS · `make contract-check-frontend` (34 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · `go test -race ./internal/adapters/web/internal/...` PASS · Vitest **25/25 파일, 225/225 테스트** PASS

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 커밋 시 `internal/adapters/web/dist/assets/index-CsoVkxFM.js` 강제 스테이징 주의 (비차단)
> - `internal/adapters/web/dist/index.html`과 신규 번들 `index-CsoVkxFM.js`가 최신 소스(`16:26:31`) 이후(`16:26:44`) 정상 빌드되었으나, `.gitignore`의 `dist/` 규칙으로 인해 신규 해시 JS 파일은 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 `index-WYyo4moG.js` 삭제와 함께 `git add -f internal/adapters/web/dist/assets/index-CsoVkxFM.js`를 포함해야 `go:embed dist` 정합성이 유지됩니다.
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `go vet ./...` & `gofmt -l <변경 Go 파일 4건>`: **PASS** (출력 0건)
> - `make lint-web`: **PASS** (`0 issues.`)
> - `make contract-check-web`: **PASS**
> - `make lint-frontend`: **PASS** (`vue-tsc --noEmit` + `eslint .` 0 오류)
> - `make contract-check-frontend`: **PASS** (`34 Vue files, 189 PLAN contract symbols verified`)
> - `go test -race ./internal/adapters/web/internal/...`: **PASS** (`middleware`, `service`, `storage` 전량 `ok`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`25 passed (25)`, `225 passed (225)`)
> - 잔존 빨간 DENY 누수 정적 스캔 (`web/src/components/thread/`, `web/src/components/layout/`): `DecisionSummaryCard.vue`·`StageInspector.vue` 저채도 감사 링크 외 누수 0건(`VaultSwitcher.vue`·`AppShell.vue` 워크플로우 가드 배지는 설계서 범위 외 보존 대상 확인).

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
