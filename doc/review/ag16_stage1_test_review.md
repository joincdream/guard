---
ticket: AG-16
thread: hnd-20261220-cf7ad8c2
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: go test -race (handoff/setup/cmd) PASS
date: 2026-12-20
tags: [guard, hotl-review, AG-16]
---

# [AG-16 Stage 1] HOTL 리뷰 리포트 (TEST 최종 검증 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...` PASS · **범위 준수**: 일치 (`ag16_mode_semantics_test.go`, `ag16_doctor_semantics_test.go`, `ag16_semantics_cli_test.go`) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- **인수 조건 및 경계·보안 케이스 전량 검증**: 멀티바이트 한글 룬 기준 토큰 버짓 정밀 경계(80/81, 240/241, 32/33), 예약어·중복 키, `AG-17` 충돌 감지 정밀도(오탐 방지 포함), 프롬프트 인젝션(`</mode_semantics>`, `GUARD_HANDOFF_ENVELOPE:`, ANSI 제어문자) 이스케이프, DB `off` 우선·`YAMLDrift`·불변 롤백, Read-Only Vault(`.guard/state.db` 미생성), DB-only 커스텀 모드(`--to sec` → `Mode="sec"`), `guard doctor` DB 활성 충돌 경고까지 빠짐없이 검증함.
- **테스트 모범 사례 준수**: 블랙박스(`package handoff_test`, `package setup_test`), 환경 격리(`t.TempDir`/`t.Setenv`/`t.Cleanup`), 기존 테스트 파일 변경 0건, 억지 통과·에러 무시·하드코딩 없음.
- **권고**: AG-16 Stage 1 최종 승인(`APPROVED`). `PLAN`으로 회신하여 Stage 1 커밋 체크포인트 및 Stage 2(`guard-web`) 착수 진행 가능.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 인수 조건 / 경계 케이스 | 통과 | 토큰 버짓 정확 경계, 프롬프트 인젝션 방어, `AG-17` 충돌 정밀도, 커스텀 모드 `sec`, `doctor` DB 충돌, Read-Only Vault 전량 검증 |
| 테스트 신뢰성 / 안티패턴 | 통과 | 블랙박스, 환경 격리, `-race` 통과, 억지 통과·에러 무시 없음 |
| 기존 테스트 약화 / 회귀 | 통과 | 기존 `*_test.go` 수정 0건, 전체 패키지 `-race` 통과 |

## 4. 검증 게이트 요약
- `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...`: PASS (`handoff` 5.306s, `setup` 1.291s, `cmd/guard` 6.288s)

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: HOTL 중복 제거 문자열 단언 보강 여지 (비차단)
> - `TestAG16_Coordinator_HOTLDeduplicationAndDynamicCustomMode`에서 `<mode_semantics>`·`[SEMANTICS(sec):]` 주입은 검증하나, 기존 하드코딩 4모드 HOTL 문구(`자율 비선형 라우팅`)가 실제로 생략되었는지에 대한 부정 단언을 추가하면 회귀 방지력이 더 높아짐.
> - 관련 코드: [ag16_mode_semantics_test.go:520-544 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/internal/hub/handoff/ag16_mode_semantics_test.go:520)

> [!info]- P2-2: `ag16_semantics_cli_test.go` 미사용 `context` 정리 (비차단)
> - 파일 말미의 `_ = context.Background()`와 `context` import는 불필요하므로 추후 정리 가능.
> - 관련 코드: [ag16_semantics_cli_test.go:191 (IDE 열기)](vscode://file//mnt/data/mytask/kms/guard/cmd/guard/ag16_semantics_cli_test.go:191)

## 6. 다음 액션
- Stage 1 최종 승인(`APPROVED`) 결과를 `PLAN`으로 회신 (`guard handoff send --to plan --type review --thread hnd-20261220-cf7ad8c2 --ref doc/review/ag16_stage1_test_review.md`).
- `PLAN`에서 Stage 1 커밋 체크포인트 확인 및 Stage 2(`guard-web` 계약 동결) 진행.
