# [AG-4] guard-web 세션 실시간 작업 상태(WORKING/IDLE) 추적 및 표시 기능 기획·설계서

- **Jira 티켓**: `AG-4` (`https://joincdream.atlassian.net/browse/AG-4`)
- **작성일**: 2026-12-05
- **선행 참조 문서**:
  - [16_ag1_reactive_wakeup_plan.md](./16_ag1_reactive_wakeup_plan.md) (PTY Push 자동 기상)
  - [16_web_control_tower_backend_design.md](../16_web_control_tower_backend_design.md)
  - [17_web_control_tower_frontend_design.md](../17_web_control_tower_frontend_design.md)
- **목적**: 각 Agent 세션(`PLAN`/`DEV`/`TEST`/`REVIEW`)의 실시간 실행 상태(`WORKING` / `IDLE`)와 현재 수행 중인 도구·경과 시간을 추적하고, `guard-web`에 SSE로 즉시 반영하여 운영자가 현재 작업 중인 세션과 유휴 세션을 한눈에 구분할 수 있게 한다.

---

## 1. 배경 및 문제 정의

### 1.1 현재 구조의 한계
- `internal/hub/session/model.go`의 `Session` 구조체는 프로세스 생존(`PID`), `UpdatedAt`, `PreToolUse` 이벤트 이력(`Events`)만 저장한다.
- `internal/adapters/web/internal/service/session_service.go`의 `deriveSessionState()`는 단순히 `now.Sub(lastActivity) <= 5분`이면 `ACTIVE`, 초과하면 `IDLE`로 추정한다.
- 이로 인해 다음과 같은 운영 가시성 문제가 발생한다:
  1. **유휴 전환 지연(최대 5분 오탐)**: 에이전트 턴이 완료되어 이미 입력 대기 상태(`IDLE`)로 돌아갔는데도 5분간 `ACTIVE`로 표시된다.
  2. **작업 착수 지연(도구 호출 전 공백)**: `guard-web`에서 핸드오프를 승인하여 PTY Push로 세션을 기상시킨 직후, 첫 `PreToolUse`가 발생하기 전 LLM 추론 구간에는 작업 중 여부가 드러나지 않는다.
  3. **현재 작업 맥락 부재**: 세션이 지금 어떤 도구(`run_command`, `edit_file` 등)를 수행 중인지, 얼마나 경과했는지 대시보드에서 즉시 파악할 수 없다.

### 1.2 해결 전략
- **명시적 상태 전이(Event-Driven Activity Tracking)**:
  - **작업 시작(`working`)**: `PreToolUse` 훅 진입, `PreInvocation` 훅 진입, 또는 `Coordinator.Approve()`의 PTY Push 기상 성공 직후 세션을 `working`으로 갱신한다.
  - **유휴 복귀(`idle`)**: Antigravity `Stop` 훅(`guard hook --event Stop`)을 `.agents/hooks.json`에 자동 등록하고, 턴 종료 시 즉시 `idle`로 복귀시킨다.
  - **안전 폴백(Read-time Safety Timeout)**: 비정상 종료나 `Stop` 훅 누락으로 `working` 상태가 고착되는 것을 방지하기 위해, 웹 서비스 파생 단계에서 `LastActivityAt` 기준 안전 타임아웃(`10분`) 초과 시 `idle`로 강등한다.
- **기존 HOTL 상태 계약과의 조화**:
  - 기존 `SessionState`(`WAIT | BLOCKED | ACTIVE | IDLE`)의 HOTL 우선순위(`WAIT > BLOCKED > ACTIVE > IDLE`)는 하위 호환을 유지하면서, `activity_state`(`"working" | "idle"`), `current_tool`, `last_activity_at` 필드를 `SessionView`에 명시적으로 노출한다.

### 1.3 사용자 변화 및 가치 (Before vs After)

#### 운영자 관점 화면·동작 변화

| 상황 | 현재 (`guard-web` 현행) | 변경 후 (`AG-4` 적용) |
| :--- | :--- | :--- |
| **세션이 켜져만 있을 때** | 프로세스 생성 직후 `UpdatedAt` 기준 5분간 `ACTIVE`(초록 점)로 표시되어 유휴 여부 구분 불가 | 초기 상태부터 **`IDLE`**(회색 정적 점)로 명확히 표시 |
| **핸드오프 승인(PTY Push) 직후** | 첫 도구 호출 전까지 UI 변화가 없어 기상 여부를 터미널에서 직접 확인해야 함 | PTY Push 성공 즉시 **`WORKING (wakeup · 0s)`** + 펄스 점으로 전환되어 웹에서 기상 확인 |
| **에이전트 작업 수행 중** | `ACTIVE` 텍스트만 노출되어 현재 작업 내용·정체 여부 파악 불가 | SessionStrip 및 세션 상세에 **`WORKING` · 현재 도구명(`run_command` 등) · 경과 시간(`14s`, `2m`)** 실시간 표시 |
| **에이전트 턴 완료 시** | 마지막 도구 호출 후 **최대 5분간 `ACTIVE` 유지** (완료 오판) | `Stop` 훅 수신 시 500ms SSE 주기로 **즉시 `IDLE` 복귀** |
| **좌측 사이드바 라벨** | 세션이 켜져 있기만 하면 초록 점으로 표시되어 작업 중/대기 중 구분 불가 | **차단(빨강) > 작업 중(초록 펄스) > 유휴(회색) > 미실행(어두운 회색)** 4단계 구분 |

#### 기능적 가치 (Functional Value)
- **추정(Heuristic)에서 사실(Event-Driven) 기반 관측으로 전환**: 5분 시간 추정 대신 런타임 실제 생명주기 이벤트(`PreInvocation`/`PreToolUse`/`PTY Push` → `working`, `Stop` → `idle`)로 상태를 정확히 판별한다.
- **AG-1(자동 기상)과의 폐루프(Closed-Loop) 완성**: `승인 → WORKING(wakeup) → WORKING(tool) → IDLE` 전체 실행 흐름이 웹 대시보드 안에서 닫힌 피드백 루프로 연결된다.
- **행(Hang) 및 정체(Stall) 조기 감지**: 현재 도구명과 경과 시간을 함께 노출해 특정 명령·도구에서 장시간 멈춘 세션을 즉시 인지한다.
- **Zero-Config 유지**: `guard init` 및 `guard <mode> agy` 실행 시 `.agents/hooks.json`에 `Stop` 훅이 자동 병합되어 수동 설정이 불필요하다.

#### 사용자 경험적 가치 (UX Value)
- **터미널 창 전환(Context Switching) 비용 감소**: 여러 모드(`PLAN`/`DEV`/`TEST`/`REVIEW`) 터미널을 오가며 진행 여부를 확인하지 않고 `guard-web` 한 화면에서 전체 파이프라인 실행 리듬을 파악한다.
- **즉각적인 시각적 스캔**: 좌측 사이드바의 펄스 애니메이션만으로 현재 활성 작업 모드를 1초 만에 인지하고, 상단 SessionStrip에서 실행 도구와 경과 시간을 바로 확인한다.
- **개입 타이밍 판단 명확화**: `WORKING → IDLE` 전환 후 새 핸드오프가 발행되지 않으면 에이전트가 질문/중단 상태로 사용자 입력을 대기 중임을 즉시 판단하고 개입할 수 있다.

---

## 2. 아키텍처 및 상태 전이 설계

### 2.1 High-Level 데이터 흐름

```mermaid
flowchart LR
    subgraph Agent["Agent Runtime (agy)"]
        PreInv["PreInvocation Hook"]
        PreTool["PreToolUse Hook"]
        StopHook["Stop Hook"]
    end

    subgraph GuardCLI["Guard CLI & Hub"]
        HookAdapter["hook.Handler - HandleEvent"]
        Coord["handoff.Coordinator - Approve + PTY Push"]
        SessMgr["session.Manager - ~/.guard/sessions/*.json"]
    end

    subgraph GuardWeb["guard-web Backend & Frontend"]
        SessRepo["storage.SessionRepo"]
        Broker["service.EventBroker - 500ms Diff Poller"]
        SessSvc["service.SessionService"]
        SSE["GET /api/events - sessions_updated"]
        UI["Vue 3 UI - Sidebar / SessionStrip / SessionDetail"]
    end

    PreInv -->|"guard hook --event PreInvocation"| HookAdapter
    PreTool -->|"guard hook"| HookAdapter
    StopHook -->|"guard hook --event Stop"| HookAdapter

    HookAdapter -->|"AppendEvent / SetActivity"| SessMgr
    Coord -->|"pushed==true -> SetActivity(working, wakeup)"| SessMgr

    SessMgr --> SessRepo
    SessRepo --> Broker
    SessRepo --> SessSvc
    Broker -->|"fingerprint diff"| SSE
    SSE -->|"fetchSessions()"| UI
    SessSvc -->|"GET /api/sessions"| UI
```

### 2.2 세션 Activity 상태 머신

```mermaid
stateDiagram-v2
    [*] --> idle: Session Created (launcher.Run)
    idle --> working: PreToolUse (CurrentTool = tool)
    idle --> working: PreInvocation (CurrentTool = "")
    idle --> working: PTY Push Wakeup (CurrentTool = "wakeup")
    working --> working: PreToolUse (CurrentTool & LastActivityAt 갱신)
    working --> idle: Stop Hook (CurrentTool = "")
    working --> idle: Read-time Safety Timeout (> 10m 무응답)
    idle --> [*]: Process Exit / Stale GC
    working --> [*]: Process Exit / Stale GC
```

---

## 3. 기능 요구사항 (Functional Requirements)

| ID | 구분 | 요구사항 |
| :--- | :--- | :--- |
| **FR-01** | **세션 Activity 도메인 모델 및 원자적 갱신** | `internal/hub/session/model.go`의 `Session`에 `ActivityState`(`"working"` \| `"idle"`), `CurrentTool`, `LastActivityAt` 필드를 추가한다.<br>- `Manager.Create()`: `ActivityState`가 비어 있으면 `"idle"`로 초기화한다.<br>- `Manager.AppendEvent()`: 기존 `flock` 임계 구역 안에서 이벤트 기록과 동시에 `ActivityState = ActivityWorking`, `CurrentTool = ev.Tool`, `LastActivityAt = ev.Timestamp`를 원자적으로 갱신한다(추가 파일 I/O 없음).<br>- `Manager.SetActivity(id, state, currentTool)`: 배타적 `flock` 하에 `ActivityState`, `CurrentTool`, `LastActivityAt`, `UpdatedAt`을 원자적으로 갱신한다. `state == ActivityIdle`이면 `CurrentTool`을 빈 문자열로 초기화한다. |
| **FR-02** | **Hook 어댑터 `Stop` / `PreInvocation` 연동** | `internal/adapters/hook/handler.go`의 `HandleEvent(event, r)`를 확장한다.<br>- `Stop` 이벤트(`guard hook --event Stop`): stdin JSON에서 세션을 식별(`resolveSessionAndMode`)하여 `effectiveWorkspace`가 비어 있더라도 `hasSession && sessionID != ""`이면 `sessionMgr.SetActivity(sessionID, session.ActivityIdle, "")`를 호출하고 항상 fail-open(`{"decision":"allow"}`)으로 응답한다(세션 파일은 `~/.guard/sessions/` 전역 경로).<br>- `PreInvocation` 이벤트: `strings.EqualFold(event, "PreInvocation")`인 경우에만(`SessionStart`는 `idle` 유지) `.guard/state.db` 존재 확인 **이전**에 `sessionMgr.SetActivity(sessionID, session.ActivityWorking, "")`를 호출한 뒤 기존 핸드오프 인젝션 처리를 수행한다. (참고: 매 턴 SQLite/훅 오버헤드를 피하기 위해 `PreInvocation`은 `.agents/hooks.json` 자동 등록에서 의도적으로 제외하며 수동 등록 시에만 동작한다.)<br>- `PreToolUse` 이벤트: 기존 `AppendEvent` 호출로 `working` + `CurrentTool`이 자동 갱신된다. |
| **FR-03** | **PTY Push 기상 직후 즉시 `working` 반영** | `internal/hub/handoff/coordinator.go`의 `Approve()`에서 `pushWakeupPrompt(...)`가 `true`를 반환하면 `c.sessMgr.SetActivity(targetSess.ID, session.ActivityWorking, "wakeup")`를 best-effort로 호출한다. 갱신 실패 시에도 `Approve()`는 실패하지 않는다. |
| **FR-04** | **`Stop` 훅 자동 등록 및 기존 워크스페이스 병합** | `internal/hub/setup/hooks_merge.go`의 `MergeWorkspaceHook()` 및 `launcher.EnsureWorkspaceHook()`가 `.agents/hooks.json`의 `guard` 블록에 `PreToolUse`와 함께 `Stop`(`command: "guard hook --event Stop"`, `timeout: 5`)을 자동 등록한다.<br>- `hasGuardPreToolUseHook(root)`와 `hasGuardStopHook(root)`를 독립적으로 검사하여 **둘 다 존재할 때만** `StatusSkipped`를 반환한다. 병합 시에도 누락된 훅만 각각 추가하여 기존 `PreToolUse` 엔트리가 중복 등록되지 않도록 보장한다.<br>- `hasGuardStopHook()`은 `guard hook --event Stop` 및 `guard hook --event=Stop`(경로 접두사 `/guard hook ...` 포함)을 매칭하며, `guard.Stop`이 JSON 배열이 아닌 경우 `ErrInvalidHooksJSON`을 반환한다.<br>- 타 최상위 키(`obsidian-chatlog` 등)는 100% 보존하며, `guard init`·`guard <mode> agy` 런처 부트스트랩 모두 동일 경로를 사용한다. `guard doctor`(`DOC-002`)는 기존 `InspectWorkspaceHook`의 `PreToolUse` 검사를 하위 호환으로 유지하고, `Stop` 훅 누락 시 `WARN` 출력 및 `--fix` 시 `MergeWorkspaceHook`으로 자동 업그레이드를 지원한다. |
| **FR-05** | **Web 백엔드 상태 파생 및 SSE 실시간 브로드캐스트** | `internal/adapters/web/`에서 `SessionView`에 `activity_state`, `current_tool`, `last_activity_at`을 노출하고 `SessionsUpdatedEventData`에 `working_session_ids`를 추가한다.<br>- `effectiveActivityState(sess, now)`: `ActivityState == "working"`이고 `LastActivityAt`(또는 `UpdatedAt`) 경과가 `workingStaleThreshold(10분)` 이내이면 `"working"`, 그 외에는 `"idle"`을 반환한다. 구버전 세션 JSON(`ActivityState == ""`)은 기존 5분 휴리스틱으로 하위 호환한다.<br>- `ListSessions()` 정규화: 응답 반환 전 각 `SessionView`에 대해 `eff := effectiveActivityState(sess, now)`, `sess.ActivityState = eff`, `if eff != schema.ActivityStateWorking { sess.CurrentTool = "" }`를 명시적으로 적용하여 API 응답에 빈 문자열(`""`)이나 stale 도구명이 남지 않도록 한다.<br>- `deriveSessionState()`: `WAIT` > `BLOCKED` > `ACTIVE`(effective `working`) > `IDLE`(effective `idle`) 순으로 파생한다.<br>- `eventBroker`: `snapshotSessionFingerprints()`와 `diffAndBroadcastSessions()`(`WorkingSessionIDs` 수집) 모두 동일한 정규화된 `(eff, effectiveTool)`을 사용하며, 지문에 `eff`, `effectiveTool`, `LastActivityAt`을 포함해 `Stop` 훅처럼 이벤트 개수(`len(Events)`)가 변하지 않는 전이에서도 500ms 폴링 주기에 즉시 `sessions_updated` SSE를 발행한다. |
| **FR-06** | **Web 프론트엔드 실시간 표시 및 디자인 토큰 준수** | `web/src/`에서 `WORKING` vs `IDLE`을 즉각 구분할 수 있게 표시한다.<br>- **`StatusBadge.vue`**: `'working'` 레이블을 `'active'` 톤(`bg-status-active-bg text-status-active border-status-active-border`)으로 매핑한다.<br>- **`SidebarPane.vue`**: 라벨(`PLAN`/`DEV`/`TEST`/`REVIEW`) 상태 점 우선순위를 `세션 없음(bg-fg-muted)` / `차단됨(bg-status-blocked)` / `작업 중(bg-status-active animate-pulse)` / `유휴(bg-status-idle)`로 구분한다.<br>- **`ThreadListPane.vue` (SessionStrip)**: 상태 점 우선순위를 `SidebarPane.vue`와 동일하게 **`blocked(bg-status-blocked) > working(bg-status-active animate-pulse) > idle(bg-status-idle)`**로 통일한다. `sess.state`가 `WAIT` 또는 `BLOCKED`이면 HOTL 상태 라벨(`WAIT`/`BLOCKED`)을 활동 상태(`WORKING`+도구·경과시간 / `IDLE`) 옆에 병기하고, 그 외(`ACTIVE`/`IDLE`)에는 `WORKING`(현재 도구명 + 실시간 경과 시간, 예: `12s`, `2m`) 또는 `IDLE`을 직접 표시한다. 경과 시간은 1초~5초 주기 반응형 타이머로 갱신하며 `onBeforeUnmount`에서 반드시 정리한다.<br>- **`SessionDetailPane.vue`**: 세션 헤더에 HOTL `state` 배지와 함께 실시간 작업 상태(`WORKING` + `current_tool` + 경과 시간 vs `IDLE` + 마지막 활동 시각)를 표시한다.<br>- 모든 컴포넌트는 `web/src/styles/tokens.css`의 시맨틱 토큰만 사용하며 `make contract-check-frontend`를 통과해야 한다. |

---

## 4. Contract 명세 (PLAN 소유 — DEV 수정 금지)

### 4.1 세션 도메인 계약 (`internal/hub/session/model.go`)

```go
// ActivityState represents the live execution state of an agent session.
type ActivityState string

const (
	ActivityIdle    ActivityState = "idle"
	ActivityWorking ActivityState = "working"
)

type Session struct {
	ID                  string        `json:"id"`
	Mode                string        `json:"mode"` // DEV, TEST, PLAN, ALL
	PID                 int           `json:"pid"`
	Workspace           string        `json:"workspace"`
	ControlSocketPath   string        `json:"controlSocketPath,omitempty"`
	ActivityState       ActivityState `json:"activityState,omitempty"`
	CurrentTool         string        `json:"currentTool,omitempty"`
	LastActivityAt      time.Time     `json:"lastActivityAt,omitzero"`
	AllowedWritePaths   []string      `json:"allowedWritePaths,omitempty"`
	ActiveHandoffID     string        `json:"activeHandoffId,omitempty"`
	DeliveredHandoffIDs []string      `json:"deliveredHandoffIds,omitempty"`
	CreatedAt           time.Time     `json:"createdAt"`
	UpdatedAt           time.Time     `json:"updatedAt"`
	ViolationCount      int           `json:"violationCount"`
	Events              []Event       `json:"events"`
}
```

### 4.2 Web 백엔드 DTO 및 SSE 계약 (`internal/adapters/web/contract/schema/`)

- **`session.go`**:
```go
// SessionActivityState represents the live hook-driven execution state of an agent session.
type SessionActivityState string

const (
	ActivityStateWorking SessionActivityState = "working"
	ActivityStateIdle    SessionActivityState = "idle"
)

type SessionView struct {
	ID                string               `json:"id"`
	Mode              string               `json:"mode"`
	State             SessionState         `json:"state"`
	ActivityState     SessionActivityState `json:"activity_state"`
	CurrentTool       string               `json:"current_tool,omitempty"`
	LastActivityAt    *time.Time           `json:"last_activity_at,omitempty"`
	PID               int                  `json:"pid"`
	Workspace         string               `json:"workspace"`
	ActiveHandoffID   string               `json:"active_handoff_id,omitempty"`
	ActiveTaskSummary string               `json:"active_task_summary,omitempty"`
	AllowedWritePaths []string             `json:"allowed_write_paths,omitempty"`
	ViolationCount    int                  `json:"violation_count"`
	CreatedAt         time.Time            `json:"created_at"`
	UpdatedAt         time.Time            `json:"updated_at"`
	Events            []SessionEvent       `json:"events"`
}
```

- **`event.go`**:
```go
type SessionsUpdatedEventData struct {
	ActiveSessions    int       `json:"active_sessions"`
	BlockedSessionIDs []string  `json:"blocked_session_ids"`
	WorkingSessionIDs []string  `json:"working_session_ids,omitempty"`
	Timestamp         time.Time `json:"timestamp"`
}
```

### 4.3 Web 프론트엔드 계약 (`web/src/contract/schema.ts`)

```ts
export type SessionActivityState = 'working' | 'idle';

export interface SessionView {
  id: string;
  mode: string;
  state: SessionState;
  activity_state?: SessionActivityState;
  current_tool?: string;
  last_activity_at?: string;
  pid: number;
  workspace: string;
  active_handoff_id?: string;
  active_task_summary?: string;
  allowed_write_paths?: string[];
  violation_count: number;
  created_at: string;
  updated_at: string;
  events: SessionEvent[];
}

export interface SessionsUpdatedEventData {
  active_sessions: number;
  blocked_session_ids: string[];
  working_session_ids?: string[];
  timestamp: string;
}
```

### 4.4 `.agents/hooks.json` 표준 블록 스키마

> **참고**: `PreInvocation` 훅은 매 턴 SQLite/프로세스 기동 오버헤드를 방지하기 위해 자동 등록 대상에서 의도적으로 제외하며, 수동으로 `.agents/hooks.json`에 추가한 경우에만 `FR-02` 경로로 동작한다.

```json
{
  "guard": {
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [
          {
            "type": "command",
            "command": "guard hook"
          }
        ]
      }
    ],
    "Stop": [
      {
        "type": "command",
        "command": "guard hook --event Stop",
        "timeout": 5
      }
    ]
  }
}
```

---

## 5. 엣지 케이스 및 불변식

1. **중복 `ToolCallID` 재전송**: `AppendEvent()`에서 이미 기록된 `ToolCallID`로 멱등 무시될 때는 중복 이벤트를 추가하지 않되, `ActivityState`가 손상되지 않는다.
2. **`Stop` 훅 누락 / 프로세스 강제 종료**:
   - 프로세스가 종료되면 `session.Manager.CleanAndList()`(PID 생존 확인)가 세션을 GC한다.
   - 프로세스는 살아있지만 `Stop` 훅이 실행되지 못한 경우(예: `ESC` 취소 후 런타임 미호출), `session_service.go`의 `workingStaleThreshold(10분)`가 읽기 시점에 `idle`로 자동 강등한다.
3. **구버전 세션 JSON 하위 호환**: `activityState` 필드가 비어 있는 기존 세션 파일은 `effectiveActivityState`에서 기존 5분(`sessionIdleThreshold`) 규칙으로 폴백하여 호환성을 깨지 않는다.
4. **Hook Fail-Open 불변식**: `Stop` 훅 처리 중 세션 파일이 없거나 락/디스크 오류가 발생하더라도 절대 비정상 종료하지 않고 `{"decision":"allow"}`를 출력해 에이전트 런타임을 차단하지 않는다.
5. **프론트엔드 디자인 토큰 계약**: `animate-pulse` 등 Tailwind 표준 유틸리티와 `tokens.css`의 시맨틱 클래스(`bg-status-active`, `bg-status-idle`, `bg-status-blocked`, `bg-fg-muted`)만 사용하며 원시 색상, 인라인 `style=`, 임의 대괄호 값(`[...]`), `<style>` 블록을 금지한다.

---

## 6. 단계별 실행 계획 (Guard 모드별 역할 분담)

| 단계 | 담당 모드 | 대상 파일 | 작업 내용 | 검증 게이트 |
| :--- | :--- | :--- | :--- | :--- |
| **Stage 0** | **PLAN** | `internal/hub/session/model.go`, `internal/adapters/web/contract/schema/session.go`, `internal/adapters/web/contract/schema/event.go`, `web/src/contract/schema.ts`, `doc/task/17_ag4_session_activity_tracking_plan.md` | 기획·설계 확정 및 Go/TS 공개 계약 필드 반영 (`ActivityState`, `CurrentTool`, `LastActivityAt`, `WorkingSessionIDs`) | `make gate-fast`, `make contract-check-frontend` |
| **Stage 1** | **DEV** | `internal/hub/session/manager.go`, `internal/adapters/hook/handler.go`, `internal/hub/setup/hooks_merge.go`, `internal/hub/handoff/coordinator.go`, `internal/adapters/web/internal/storage/session_repo.go`, `internal/adapters/web/internal/service/session_service.go`, `internal/adapters/web/internal/service/event_broker.go`, `.agents/hooks.json` | ① `session.Manager`: `Create` 초기화, `AppendEvent` 자동 `working` 갱신, `SetActivity` 추가<br>② `hook.Handler`: `Stop` / `PreInvocation` 이벤트 분기 및 `SetActivity` 연동<br>③ `setup.MergeWorkspaceHook`: `Stop` 훅 자동 등록 및 기존 `hooks.json` 비파괴 업그레이드 병합<br>④ `handoff.Coordinator`: PTY Push 성공 시 `SetActivity(working, "wakeup")`<br>⑤ `guard-web` 백엔드: `SessionRepo` 매핑, `effectiveActivityState` + `deriveSessionState`, `EventBroker` 지문 및 `WorkingSessionIDs` 브로드캐스트 | `make build`, `make gate-fast` |
| **Stage 2** | **DEV** | `web/src/components/ui/StatusBadge.vue`, `web/src/components/layout/SidebarPane.vue`, `web/src/components/thread/ThreadListPane.vue`, `web/src/components/session/SessionDetailPane.vue`, `web/src/utils/format.ts` | ① `StatusBadge` `'working'` 톤 매핑<br>② `SidebarPane` 라벨별 `working` 펄스 / `idle` / `blocked` 점 표시<br>③ `ThreadListPane` SessionStrip에 `WORKING`(도구명 + 실시간 경과 시간) vs `IDLE` 표시<br>④ `SessionDetailPane` 헤더에 실시간 작업 상태·도구·경과 시간 표시 | `make lint-frontend`, `make contract-check-frontend`, `make build-web-full` |
| **Stage 3** | **TEST** | `internal/hub/session/*_test.go`, `internal/adapters/hook/*_test.go`, `internal/hub/setup/*_test.go`, `internal/adapters/web/internal/service/service_test.go`, `web/src/**/*.spec.ts` | ① `SetActivity` / `AppendEvent` 동시성 및 원자성 단위 테스트<br>② `Stop` / `PreToolUse` / `PreInvocation` 훅 핸들러 테스트<br>③ `MergeWorkspaceHook` `Stop` 훅 신규 생성·기존 `PreToolUse`만 있는 파일 업그레이드 병합·타 키 보존 테스트<br>④ `EventBroker`가 `working → idle` 전환(이벤트 수 불변) 시 `sessions_updated` + `working_session_ids`를 즉시 브로드캐스트하는지 테스트 및 Stale Timeout(10분) 테스트<br>⑤ 프론트엔드 컴포넌트(`SidebarPane`, `ThreadListPane`, `SessionDetailPane`) `WORKING`/`IDLE` 렌더링 테스트 | `go test -race ./...`, `make review-web` |
| **Stage 4** | **REVIEW** | `doc/review/` | 훅 Fail-Open 안전성, 파일 락/동시성, SSE 지문 누락 여부, 프론트엔드 타이머 정리 및 디자인 토큰 계약 준수 최종 리뷰 | `make review-web`, `make gate-fast`, `go test -race ./...` |

---

## 7. 완료 기준 (Acceptance Criteria)

- [x] 에이전트가 도구 호출(`PreToolUse`) 또는 기상(`PTY Push`/`PreInvocation`)으로 작업을 수행하는 동안 `guard-web` 해당 세션이 실시간으로 `WORKING` 상태(현재 도구명 + 경과 시간 포함)로 표시된다.
- [x] 에이전트 턴이 종료(`Stop` 훅)되거나 유휴 상태가 되면 `guard-web`에서 즉시 `IDLE` 상태로 자동 복귀한다.
- [x] `guard init` 및 `guard <mode> agy` 실행 시 `.agents/hooks.json`에 `guard`의 `PreToolUse`와 `Stop` 훅이 안전하게 병합된다(기존 타 훅 키 보존).
- [x] `make review-web`, `make gate-fast`, `go test -race ./...` 모두 통과한다.
