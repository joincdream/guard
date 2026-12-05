# [AG-4] 세션 실시간 작업 상태(WORKING/IDLE) 추적·표시 설계 사전 리뷰

- **대상 설계서**: `doc/task/17_ag4_session_activity_tracking_plan.md`
- **핸드오프 티켓**: `hnd-20261205-c3b2e313` (`PLAN(a5fc4b75) -> REVIEW(2bd0afdd)`)
- **리뷰 일시**: 2026-12-05
- **판정**: **조건부 승인 (보완 권장 — High 2건, Medium 2건, Low 2건)**

---

## 1. 총평

전체 아키텍처(Event-Driven `PreToolUse` / `PreInvocation` / `PTY Push` → `working`, `Stop` 훅 → `idle`, 읽기 시점 10분 안전 타임아웃, 500ms SSE 지문 전파, 기존 HOTL 상태 계약 하위 호환)가 `guard`의 3-Layer 백엔드 및 Vue 3 프론트엔드 계약과 잘 정합됩니다.
특히 아래 사항은 현행 코드베이스와 정확히 일치함을 확인했습니다:

- `.agents/hooks.json`의 `Stop` 훅 플랫 배열 스키마(`[{type, command, timeout}]`)가 기존 `obsidian-chatlog` 블록과 동일합니다.
- `cmd/guard/main.go`의 `runHook()`이 이미 `--event` / `--event=` 플래그 파싱을 지원하므로 CLI 엔트리포인트 수정 없이 `guard hook --event Stop`을 받을 수 있습니다.
- `internal/hub/handoff/coordinator.go`의 `Approve()` 내부에서 `pushWakeupPrompt` 직후 `SetActivity`를 호출하면, `guard-web`의 `events.Notify()`가 즉시 `working (wakeup)` 상태를 브로드캐스트합니다.
- 프론트엔드 시맨틱 토큰(`bg-status-active`, `bg-status-idle`, `bg-status-blocked`, `bg-fg-muted`)과 `animate-pulse`는 `web/scripts/contract-check.mjs` 규칙을 위반하지 않습니다.

다만 Stage 0~2 구현 시 결함으로 이어질 수 있는 **6건의 설계 보완점**이 확인되어 아래와 같이 보고합니다.

---

## 2. 발견 사항 (심각도별)

### [High-1] `MergeWorkspaceHook` 기존 `hooks.json` 업그레이드 시 `PreToolUse` 중복 등록 위험 (`FR-04`)
- **근거 코드**: `internal/hub/setup/hooks_merge.go:110-138`, `241-247`
- **문제**:
  1. 현행 `MergeWorkspaceHook()`은 `hasGuardPreToolUseHook(root)`가 `true`이면 `StatusSkipped`로 반환하고, 통과하면 `guardMap["PreToolUse"]`에 무조건 `append(preList, standardGuardPreToolUseEntry())`를 수행합니다.
  2. `PreToolUse`만 있고 `Stop`이 없는 기존 워크스페이스를 업그레이드할 때, `PreToolUse`와 `Stop` 존재 여부를 각각 독립적으로 검사하지 않으면 **`PreToolUse` 엔트리가 중복 추가**됩니다.
  3. 현행 `isGuardHookCommand()`는 `guard hook` / `guard`만 매칭하므로 `guard hook --event Stop`을 인식하지 못합니다.
- **보완 제안**:
  - `hasGuardPreToolUseHook(root)`와 `hasGuardStopHook(root)`를 분리하여 **둘 다 존재할 때만** `StatusSkipped`를 반환하고, 병합 시에도 없는 훅만 각각 추가하도록 설계서에 명시하십시오.
  - `hasGuardStopHook()`은 `guard hook --event Stop` 및 `--event=Stop`(경로 접두사 `/guard hook ...` 포함)을 매칭하고, `guard.Stop`이 비배열이면 `ErrInvalidHooksJSON`을 반환하도록 명시하십시오.
  - `guard doctor`(`DOC-002`, `internal/hub/setup/doctor.go:122-173`)가 `PreToolUse`만 검사할지, `Stop` 누락 시 `WARN` + `--fix` 업그레이드를 지원할지 범위를 확정하십시오.

### [High-2] `ListSessions()`의 `ActivityState` 정규화 및 Stale Timeout 강등 시 `CurrentTool` 정리 누락 (`FR-05`)
- **근거 코드**: `internal/adapters/web/internal/storage/session_repo.go:104-129`, `internal/adapters/web/internal/service/session_service.go:68-80`, `internal/adapters/web/internal/service/event_broker.go:435-450`
- **문제**:
  - `storage/session_repo.go`는 디스크 JSON의 원시 `ActivityState`, `CurrentTool`을 그대로 `SessionView`로 매핑합니다.
  - 10분 안전 타임아웃(`workingStaleThreshold`)으로 `working → idle` 강등되거나 구버전 세션 JSON(`ActivityState == ""`)을 읽을 때, `ListSessions()`가 `deriveSessionState()` 내부에서만 `effectiveActivityState()`를 사용하고 `sess.ActivityState`와 `sess.CurrentTool`을 갱신하지 않으면:
    - API 응답의 `activity_state`가 여전히 `"working"` 또는 `""`(TS 계약 위반)으로 내려갑니다.
    - `current_tool`에 10분 전 stale 도구명이 잔류합니다.
- **보완 제안**:
  - `ListSessions()` 루프에서 명시적으로 다음을 수행하도록 FR-05에 추가하십시오:
    - `eff := effectiveActivityState(sess, now)`
    - `sess.ActivityState = eff`
    - `if eff != schema.ActivityStateWorking { sess.CurrentTool = "" }`
  - `event_broker.go`의 `snapshotSessionFingerprints()`와 `diffAndBroadcastSessions()`(`WorkingSessionIDs` 수집)도 동일한 정규화된 `(eff, effectiveTool)`을 사용하도록 명시하십시오.

### [Medium-1] `hook.Handler`의 `PreInvocation` vs `SessionStart` 분기 및 조기 반환 순서 (`FR-02`)
- **근거 코드**: `internal/adapters/hook/handler.go:49-86`
- **문제**:
  - `SessionStart`와 `PreInvocation`이 동일한 `handleHandoffInjection(ev, r)`를 공유하며, 84행에서 `.guard/state.db` 미존재 시 즉시 반환합니다.
- **보완 제안**:
  - `SetActivity(sessionID, session.ActivityWorking, "")`는 반드시 `strings.EqualFold(event, "PreInvocation")`일 때만 호출(`SessionStart`는 유휴 유지)하고, `.guard/state.db` 존재 확인(84행) **이전**에 실행되도록 명시하십시오.
  - `Stop` 이벤트 핸들러는 `effectiveWorkspace`가 비어 있더라도 `hasSession && sessionID != ""`이면 `SetActivity(sessionID, session.ActivityIdle, "")`를 호출하도록 명시하십시오(세션 파일은 `~/.guard/sessions/` 전역 경로).

### [Medium-2] `ThreadListPane.vue` SessionStrip의 HOTL 상태(`WAIT`/`BLOCKED`)와 `WORKING`/`IDLE` 표시 충돌 (`FR-06`)
- **근거 코드**: `web/src/components/thread/ThreadListPane.vue:43-59`, `web/src/components/layout/SidebarPane.vue:122-131`
- **문제**:
  - 현행 `ThreadListPane.vue`는 각 세션 칩에 상태 점(`isSessionBlocked ? bg-status-blocked : bg-status-active`)과 `{{ sess.state }}` (`WAIT`/`BLOCKED`/`ACTIVE`/`IDLE`)를 표시합니다.
  - FR-06은 `ThreadListPane.vue`에 `WORKING(도구·경과시간)` vs `IDLE`만 기술하고 있어, `BLOCKED`/`WAIT` HOTL 상태가 가려지거나 차단 세션의 점 색상이 `bg-status-active animate-pulse`로 덮일 수 있습니다.
- **보완 제안**:
  - `ThreadListPane.vue` 상태 점 우선순위도 `SidebarPane.vue`와 동일하게 **`blocked(bg-status-blocked) > working(bg-status-active animate-pulse) > idle(bg-status-idle)`**로 통일하십시오.
  - `sess.state`가 `WAIT` 또는 `BLOCKED`일 때 `WORKING`/`IDLE` 옆에 HOTL 배지·라벨을 병기할지 우선 표시할지 UI 규칙을 한 줄로 확정하십시오.

### [Low-1] `Session.LastActivityAt` JSON 직렬화 태그 (`Section 4.1`)
- **근거 코드**: `go.mod` (`go 1.27.1`), `internal/hub/session/model.go`
- **내용**: `time.Time`의 `omitempty`는 zero-value(`0001-01-01T00:00:00Z`)를 생략하지 않습니다. Go 1.27 환경이므로 `json:"lastActivityAt,omitzero"` 사용을 권장하며, `storage/session_repo.go`의 `toSchemaSessionView()`에서도 `!sess.LastActivityAt.IsZero()` 확인 후 `*time.Time` 포인터로 매핑해야 합니다.

### [Low-2] `PreInvocation` 훅의 `.agents/hooks.json` 자동 등록 제외 의도 명시 (`FR-02` vs `Section 4.4`)
- **내용**: FR-02에는 `PreInvocation` 처리가 포함되나 Section 4.4 표준 블록에는 `PreToolUse`와 `Stop`만 등록됩니다. 지연/SQLite 오버헤드 방지를 위해 `PreInvocation`은 자동 등록에서 제외하고 수동 등록 시에만 지원하는 의도라면 설계서에 1줄 명시해 두면 Stage 1/3 혼선을 방지할 수 있습니다.

---

## 3. 결론 및 다음 조치

- 위 **High 2건 / Medium 2건**을 `doc/task/17_ag4_session_activity_tracking_plan.md`에 반영한 뒤 **Stage 0(PLAN 계약 반영) → Stage 1~2(DEV 구현)**로 진행하시면 안전합니다.
