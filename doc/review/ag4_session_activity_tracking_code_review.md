# [AG-4] 세션 실시간 작업 상태(WORKING/IDLE) 백엔드/프론트엔드 구현 코드 리뷰

- **대상 설계서**: `doc/task/17_ag4_session_activity_tracking_plan.md`
- **선행 리뷰**: `doc/review/ag4_session_activity_tracking_pre_review.md`
- **핸드오프 티켓**: `hnd-20261205-795c239b` (`DEV(cd41191b) -> REVIEW(2bd0afdd)`)
- **리뷰 일시**: 2026-12-05
- **판정**: **PASS (승인 — Critical/High/Medium 결함 0건, Stage 3 TEST 진행 가능)**

---

## 1. 결정론적 검증 결과

| 게이트 | 결과 | 비고 |
| :--- | :--- | :--- |
| `make review-web` | **PASS** | `lint-web` 0 issues, `contract-check-web` 통과, `go test -race` 통과, `contract-check-frontend` 20 Vue 파일 / 66 PLAN 심볼 통과 |
| `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint .` 오류 0건 |
| `make test-frontend` | **PASS** | 4개 테스트 파일, 37/37 통과 |
| `go test -race ./...` | **PASS** | 전체 Go 패키지 및 E2E 통과 |
| `fmt-check` / `go vet ./...` | **PASS** | (`make gate-fast` 내 전역 `golangci-lint ./...`는 기존 레포 누적 646건으로 실패하며, 이번 웹 변경 `lint-web`는 0 issues) |

---

## 2. 의미론적 코드 리뷰 (설계서 및 사전 리뷰 대조)

사전 리뷰에서 제기된 High 2건 / Medium 2건 / Low 2건이 모두 누락 없이 정확하게 구현되었음을 확인했습니다:

1. **세션 도메인 및 원자적 갱신 (`internal/hub/session/model.go`, `manager.go`)**
   - `LastActivityAt`에 `omitzero` 태그 적용, `Create()`에서 기본 `ActivityIdle` 초기화.
   - `AppendEvent()`가 기존 `withSessionLock` 임계 구역 내부에서 중복 `ToolCallID` 멱등 분기 이후에만 `ActivityWorking` / `CurrentTool` / `LastActivityAt`을 갱신.
   - `SetActivity()`가 `withSessionLock` 하에 원자적으로 상태를 갱신하며 `ActivityIdle` 전환 시 `CurrentTool`을 빈 문자열로 초기화.
2. **Hook 어댑터 (`internal/adapters/hook/handler.go`)**
   - `Stop` 이벤트(`handleStop`)가 stdin 파싱 오류·세션 미존재·저장 오류 시에도 항상 Fail-Open(`{"decision":"allow"}`)으로 응답하며, `effectiveWorkspace`가 비어도 추적 세션이 있으면 `ActivityIdle`로 전환.
   - `handleHandoffInjection`에서 `PreInvocation`일 때만 `.guard/state.db` 존재 확인 이전에 `ActivityWorking`으로 갱신(`SessionStart` 제외).
3. **PTY Push 기상 연동 (`internal/hub/handoff/coordinator.go`)**
   - `Approve()`에서 `pushWakeupPrompt` 성공(`pushed == true`) 시 nil 가드 하에 best-effort로 `SetActivity(targetSess.ID, session.ActivityWorking, "wakeup")` 호출.
4. **`Stop` 훅 병합 및 진단 (`internal/hub/setup/hooks_merge.go`, `doctor.go`, `.agents/hooks.json`)**
   - `hasGuardPreToolUseHook`과 `hasGuardStopHook`을 독립 판별해 둘 다 존재할 때만 `StatusSkipped` 반환, 누락된 훅만 선택적으로 추가해 기존 `PreToolUse` 중복 등록 방지.
   - `blockHasGuardStopHook`이 플랫 배열 및 중첩 `hooks` 배열 모두 안전하게 파싱하며, `guard.Stop`이 비배열이면 `ErrInvalidHooksJSON` 반환.
   - `doctor.go`(`DOC-002`)가 `Stop` 훅 누락 시 `SeverityWarn`을 보고하고 `--fix` 시 `MergeWorkspaceHook`으로 업그레이드.
5. **Web 백엔드 상태 파생 및 SSE (`session_repo.go`, `session_service.go`, `event_broker.go`)**
   - `ListSessions()`가 `effectiveActivity(sess, now)`로 정규화한 `ActivityState`와 `CurrentTool`(유휴 강등 시 `""`)을 `SessionView`에 반영한 뒤 `deriveSessionState()` 수행.
   - `EventBroker`의 `snapshotSessionFingerprints()`와 `diffAndBroadcastSessions()`(`WorkingSessionIDs`)가 동일한 `effectiveActivity(sess, now)`를 사용하여 10분 타임아웃 강등 및 이벤트 수 불변 전이(`Stop`)에서도 즉시 `sessions_updated` SSE 발행.
6. **Web 프론트엔드 (`StatusBadge.vue`, `SidebarPane.vue`, `ThreadListPane.vue`, `SessionDetailPane.vue`, `format.ts`)**
   - `SidebarPane.vue` 및 `ThreadListPane.vue` 모두 `blocked > working(animate-pulse) > idle` 우선순위 통일.
   - `ThreadListPane.vue`에서 `WAIT`/`BLOCKED` HOTL 주의 상태가 `WORKING`/`IDLE`과 함께 보존됨.
   - 1초 `setInterval` 타이머가 `ThreadListPane.vue`, `SessionDetailPane.vue` 양쪽 모두 `onBeforeUnmount`에서 정리됨.
   - `tokens.css` 시맨틱 토큰 준수 (`contract-check-frontend` 통과).

---

## 3. 경미한 참고 사항 (Low — 비차단)

- **[Low-1] ~~`web/src/components/session/SessionDetailPane.vue:113-114`~~ (반영 완료 — `hnd-20261205-1afc25f0`)**: `hasHotlAttentionState` (`WAIT`/`BLOCKED`)일 때만 첫 `StatusBadge`를 표시하도록 수정되어 중복 `IDLE` 배지가 제거되었으며, `make review-web` 및 `make test-frontend`(37/37) 통과를 재확인했습니다.
- **[Low-2] `internal/hub/setup/doctor.go:181`**: `Stop` 훅 누락 경고 메시지가 `i18n.T(...)` 대신 영문 리터럴로 작성되어 있습니다. 추후 i18n 키(`cli.doctor.msg.doc002_missing_stop`)로 이관하면 다국어 일관성이 높아집니다(비차단).

---

## 4. Stage 3 (TEST) 중점 검증 요청

1. `session.Manager`: `SetActivity` / `AppendEvent` 동시성(`-race`), 중복 `ToolCallID` 멱등성, `idle` 전환 시 `CurrentTool` 초기화.
2. `hook.Handler`: `Stop` Fail-Open 및 `idle` 전환, `PreInvocation` vs `SessionStart` 분기(`.guard/state.db` 미존재 환경 포함).
3. `setup.MergeWorkspaceHook` & `doctor`: 신규 생성, `PreToolUse`만 있는 기존 파일의 비파괴 `Stop` 업그레이드(중복 없음 + 타 키 보존), `DOC-002` `WARN` / `--fix`.
4. `web/service`: `workingStaleThreshold(10분)` 강등 시 `ActivityState == "idle"` + `CurrentTool == ""` 확인, 구버전 세션 JSON(`activityState == ""`) 5분 폴백, `EventBroker`의 `working → idle`(이벤트 수 불변) SSE 브로드캐스트 및 `WorkingSessionIDs`.
5. 프론트엔드(`vitest`): `SidebarPane`, `ThreadListPane`, `SessionDetailPane`의 `WORKING`/`IDLE`/`BLOCKED`/`WAIT` 렌더링 및 타이머 정리.
