# [AG-4] 세션 실시간 작업 상태(WORKING/IDLE) 추적·표시 최종 리뷰 (Stage 4)

- **대상 설계서**: `doc/task/17_ag4_session_activity_tracking_plan.md`
- **선행 리뷰**:
  - `doc/review/ag4_session_activity_tracking_pre_review.md` (사전 설계 리뷰)
  - `doc/review/ag4_session_activity_tracking_code_review.md` (Stage 1~2 코드 리뷰 및 재리뷰)
- **핸드오프 티켓**: `hnd-20261205-7254a478` (`TEST(7809736e) -> REVIEW(2bd0afdd)`)
- **리뷰 일시**: 2026-12-05
- **최종 판정**: **PASS (최종 승인 — 완료 기준 전체 충족, 배포/병합 가능)**

---

## 1. 결정론적 검증 결과

| 게이트 | 결과 | 상세 |
| :--- | :--- | :--- |
| `make review-web` | **PASS** | `lint-web` 0 issues, `contract-check-web` 통과, `go test -race ./internal/adapters/web/...` 통과, `contract-check-frontend` 20 Vue 파일 / 66 PLAN 심볼 통과 |
| `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint .` 오류 0건 |
| `make test-frontend` | **PASS** | 5개 테스트 파일, **40/40 통과** (신규 `web/src/components/ag4_activity.test.ts` 3개 스위트 포함) |
| `go test -race ./...` | **PASS** | 전체 Go 패키지 및 E2E 통과 (신규 AG-4 단위·동시성·SSE 테스트 포함) |

---

## 2. Stage 3 테스트 커버리지 및 품질 검증

| 테스트 파일 | 검증 항목 | 평가 |
| :--- | :--- | :--- |
| `internal/hub/session/ag4_activity_test.go` | `Create` 기본 `idle`, `AppendEvent` 원자적 `working`+도구+시각 갱신, 중복 `ToolCallID` 멱등성, `SetActivity(idle)` 도구 초기화, 8워커×15반복 동시성(`-race`) 및 `.tmp` 누수 없음 | 충족 |
| `internal/adapters/hook/ag4_activity_test.go` | `Stop` 훅 `idle` 전환·빈 워크스페이스 처리·Fail-Open(미존재 세션/잘못된 JSON/nil 매니저), `.guard/state.db` 미존재 환경의 `PreInvocation`(`working`) vs `SessionStart`(`idle`), `PreToolUse` `working`+`CurrentTool` | 충족 |
| `internal/hub/setup/ag4_stop_hook_test.go` | 신규 `PreToolUse`+`Stop` 생성, `PreToolUse`만 있는 기존 파일의 비파괴 `Stop` 업그레이드(중복 없음 + `obsidian-chatlog` 보존), `--event=Stop`/절대경로 변형 인식, 비배열 `guard.Stop` `ErrInvalidHooksJSON` 보호, `doctor` `DOC-002` `WARN`/`--fix`/`OK` | 충족 |
| `internal/adapters/web/internal/service/service_test.go` | 10분 `workingStaleThreshold` 초과 시 `idle` 강등 + `CurrentTool == ""`, 구버전 JSON(`""`) 5분 폴백, HOTL `WAIT` 우선순위, `EventBroker`의 `working → idle` / `idle → working`(이벤트 수 불변) `sessions_updated` + `WorkingSessionIDs` 브로드캐스트 | 충족 |
| `web/src/components/ag4_activity.test.ts` | `SidebarPane` 4단계 점 우선순위, `ThreadListPane` SessionStrip 칩(`WORKING`+도구+실시간 경과 시간 갱신, `IDLE`, `WAIT`/`BLOCKED` 병기), `SessionDetailPane` 중복 `IDLE` 배지 회귀 검증(Low-1), `onBeforeUnmount` `clearInterval` 정리 검증 | 충족 |

---

## 3. 완료 기준 (Acceptance Criteria) 최종 점검

- [x] `PreToolUse` / `PTY Push` / `PreInvocation` 수행 동안 `guard-web` 해당 세션이 실시간 `WORKING`(현재 도구명 + 경과 시간 포함)으로 표시됨
- [x] `Stop` 훅 수신 또는 10분 안전 타임아웃 시 `guard-web`에서 즉시 `IDLE`로 자동 복귀함
- [x] `guard init` 및 `guard <mode> agy` 실행 시 `.agents/hooks.json`에 `PreToolUse`와 `Stop` 훅이 비파괴적으로 병합되며 기존 타 훅 키가 보존됨
- [x] `make review-web`, `make lint-frontend`, `make test-frontend`, `go test -race ./...` 모두 통과함

---

## 4. 결론

설계(Stage 0) → 구현(Stage 1~2) → 코드 리뷰 및 Low-1 반영 → 테스트(Stage 3) → 최종 리뷰(Stage 4) 전 단계가 결함 없이 완료되었습니다. 운영자 확인 후 스레드(`hnd-20261205-c3b2e313`)를 종료(`guard handoff close`)하시면 됩니다.
