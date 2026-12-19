---
ticket: AG-17
thread: hnd-20261219-6104c56d
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: go test -race (handoff/setup/cmd) PASS · AG-17 16/16 PASS
date: 2026-12-19
tags: [guard, hotl-review, AG-17]
---

# [AG-17 Stage 1] HOTL 리뷰 리포트 (TEST 최종 검증 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...` PASS · **범위 준수**: 일치 (`ag17_workflow_guard_test.go`, `ag17_workflow_cli_test.go`) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **인수 조건 및 경계 케이스 충족**: 설계서(v2.2)의 보안·신뢰성 불변식 12건 전 항목을 블랙박스 단위·통합·CLI E2E·동시성(`-race`) 테스트로 검증했으며, 실제로 빈 `InvalidatedByTypes ([]string{})` 직렬화 유실 결함을 적발·수정 후 회귀 테스트까지 봉인함.
- **테스트 품질 준수**: 기존 테스트 삭제·약화 0건, `t.TempDir()`·`t.Setenv()` 환경 격리, 결정적 타임스탬프, table-driven subtest, `errors.Is`·정확한 `ViolationCode` 단언 등 테스트 모범 사례를 충실히 준수했으며 억지 통과용 하드코딩·임의 값 없음.
- **권고**: Stage 1 최종 승인(`APPROVED`). `PLAN`으로 회신하여 Stage 1 커밋 체크포인트 및 Stage 2(`guard-web`) 착수 진행 가능.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 인수 조건 / 경계 케이스 | 통과 | 정상·예외·적대적 케이스(SessionID 스푸핑, 교차 워크스페이스, 손상 YAML, `ListThread` 오류, 멀티 스테이지 `task` 무효화, 비코드 스레드, Read-Only Vault) 전량 검증 |
| 테스트 신뢰성 / 안티패턴 | 통과 | 블랙박스(`package handoff_test`), 환경 격리, `-race` 무결성 통과, 억지 통과·하드코딩 없음 |
| 기존 테스트 약화 / 회귀 | 통과 | 기존 `*_test.go` 변경 0건, 전체 대상 패키지 `-race` 통과 |

## 4. 검증 게이트 요약
- `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...`: PASS (`handoff` 4.981s, `setup` 1.226s, `cmd/guard` 5.253s)
- `go test -v -race -run "TestAG17_" ./internal/hub/handoff/... ./cmd/guard/...`: 16/16 테스트 그룹(하위 subtest 포함 전량) PASS

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 동시성 테스트 고루틴 내부 읽기 에러 무시 (비차단)
> - `TestAG17_ConcurrentWorkflowOperations_RaceFree`의 읽기 고루틴에서 `client.GetEffective(ctx)`·`client.ListAudits(...)` 반환 에러를 `_`로 무시함. `errCh`나 `atomic` 카운터로 수집해 `wg.Wait()` 후 검증하면 동시성 읽기 실패까지 감지 가능.
> - 관련 코드: [ag17_workflow_guard_test.go:1132-1135 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/internal/hub/handoff/ag17_workflow_guard_test.go:1132)

> [!info]- P2-2: `guard doctor` 손상 정책 테스트의 종료 코드 단언 보강 여지 (비차단)
> - `TestAG17_CLI_DoctorDetectsCorruptWorkflowPolicy`에서 `if err == nil && !strings.Contains(...)`는 `workflow` 문자열만 포함되면 `err == nil`이어도 통과함. 오류 심각도(`SeverityError`) 시 비정상 종료 코드를 별도로 단언하면 더 엄격함.
> - 관련 코드: [ag17_workflow_cli_test.go:373-378 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/cmd/guard/ag17_workflow_cli_test.go:373)

> [!note]- 세부 검증 실행 로그
> - `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...`: exit 0
> - `go test -v -race -run "TestAG17_" ./internal/hub/handoff/... ./cmd/guard/...`: exit 0 (`handoff` 13개, `cmd/guard` 3개 전량 PASS)

## 6. 다음 액션
- Stage 1 최종 승인(`APPROVED`) 결과를 `PLAN`으로 회신 (`guard handoff send --to plan --type review --thread hnd-20261219-6104c56d --ref doc/review/ag17_stage1_test_review.md`).
- `PLAN`에서 Stage 1 커밋 체크포인트 확인 및 Stage 2(`guard-web` 계약 동결) 진행.
