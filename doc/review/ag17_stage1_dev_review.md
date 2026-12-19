---
ticket: AG-17
thread: hnd-20261219-6104c56d
review_target: dev
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: go vet PASS · go test -race (handoff/setup/cmd) PASS
date: 2026-12-19
tags: [guard, hotl-review, AG-17]
---

# [AG-17 Stage 1] HOTL 리뷰 리포트 (DEV 구현 · TEST 선행 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: `go vet ./...` PASS · `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...` PASS · **범위 준수**: 일치 (Stage 1 Targets 16건) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **스펙·계약 정합**: `doc/task/26_ag17_workflow_guard_plan.md` (v2.2) 및 `internal/hub/handoff/{model,contract}.go` 계약을 이탈 없이 구현했으며, `workflow.go`·`cmd/guard/workflow.go` 모두 `gocyclo`/`gocognit`/`gosec`/`staticcheck` 위반 0건.
- **핵심 불변식 검증**: Fail-Closed 정책 로드·관문 조회, 차단 시 티켓·보드 Zero Side-Effect, HOTL 오버라이드 격리, Read-Only CLI 조회 시 `.guard/state.db` 미생성(`AG-7`), 비코드 스레드 `when_participated` 및 `fix`/`task` 관문 무효화, `guard-policy.yaml`·규칙 문서 동기화 모두 설계서와 일치.
- **권고**: 실질적 결함(`P0`/`P1`) 없음. `TEST` 단계(`ag17_workflow_guard_test.go`, `ag17_workflow_cli_test.go`) 진행 승인.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 통과 | `WorkflowStore`·`WorkflowClient` 및 SQLite 3테이블(`CREATE TABLE IF NOT EXISTS`) 무중단 호환, 기존 DDL 변경 없음 |
| 보안 / 격리 / 정책 | 통과 | Fail-Closed, HOTL 격리, Zero Side-Effect, Read-Only Vault 보호, SessionID 모드 해석 구현 확인 |
| 동시성 / 리소스 | 통과 | SQLite `MaxOpenConns(1)` + WAL + 단일 트랜잭션 버전 발급, CLI `defer cleanup()`으로 핸들 누수 없음 |
| 스펙 범위 준수 | 통과 | 설계서 범위 외 임의 기능 추가·과잉 엔지니어링 없음 (`guard workflow reset`은 계약 `ResetToYAML`의 얇은 래퍼) |

## 4. 검증 게이트 요약
- `go vet ./...`: PASS
- `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...`: PASS (기존 테스트 전량 통과)
- `golangci-lint` (Stage 1 신규 파일 `workflow.go`, `cmd/guard/workflow.go`): `gocyclo`/`gocognit`/`gosec`/`revive`/`staticcheck` 0건

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: `resolveEffectiveNodeMode`와 `resolveTargetSession` 간 `SessionID` 우선순위 정합 (비차단)
> - `resolveEffectiveNodeMode`는 `n.Mode`가 비어 있을 때만 `n.SessionID`를 조회하는 반면, 실제 전달(`resolveTargetSession`)은 `to.SessionID`를 우선 해석함. CLI(`parseTargetNode`)는 둘 중 하나만 설정하므로 현 경로에서는 안전하나, Go API 직접 호출 시 `Mode`와 다른 모드의 `SessionID`가 동시 전달되는 경우를 대비해 `SessionID` 우선 해석 또는 일치 검증을 고려할 수 있음.
> - 관련 코드: [coordinator.go:1144-1157 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/internal/hub/handoff/coordinator.go:1144)

> [!info]- P2-2: 미사용 비공개 함수 `pushWakeupPrompt` 잔존 (비차단)
> - `coordinator.go`가 `pushWakeupPromptWithContext`를 직접 호출하도록 전환되면서 기존 `pushWakeupPrompt`가 미사용 상태로 남아 `golangci-lint`(`unused`) 경고가 발생함. 추후 정리 시 제거 권장.
> - 관련 코드: [pusher.go:37-46 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/internal/hub/handoff/pusher.go:37)

> [!note]- 세부 검증 실행 로그
> - `go vet ./...`: exit 0
> - `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...`: `ok guard/internal/hub/handoff 4.439s`, `ok guard/internal/hub/setup 1.222s`, `ok guard/cmd/guard 3.407s`

## 6. 다음 액션
- 요청자인 `DEV`로 Stage 1 구현 코드 리뷰 승인(`APPROVED`) 회신 (`guard handoff send --to dev --type review --thread hnd-20261219-6104c56d --ref doc/review/ag17_stage1_dev_review.md`).
- `DEV`에서 `TEST` 모드로 Stage 1 검증 요청(`--to test --type verify`) 진행.
