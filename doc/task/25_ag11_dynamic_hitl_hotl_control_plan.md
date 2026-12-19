# AG-11: HITL↔HOTL 동적 제어 기능 개발 계획

- **Jira 이슈**: `AG-11`
- **작성일**: 2026-12-19
- **작성 모드**: `PLAN`
- **상태**: 완료 (Phase 1~4 최종 승인 · 사용자 종료 승인 대기)

---

## 1. 배경 및 목표

### 1.1 목표 (Goals)
운영자가 `guard-web` 단일 창구에서 서버·에이전트 재시작 없이 다음 3가지 런타임 통제권을 실시간으로 조절할 수 있도록 한다.

1. **핸드오프 자동 승인 동적 스위치 (HITL ↔ HOTL)**: 현재 Vault의 경로별(예: `dev → test`, `test → dev`, `dev → review`, `plan → dev`) 자동 승인 정책을 실시간 조회·토글하고, 전체 경로를 수동 승인으로 잠그는 **Strict HITL** 퀵 스위치를 제공한다.
2. **활성 세션 모드 · Scope Lock 실시간 조정**: 실행 중인 세션의 모드(`UpdateMode`)와 허용 쓰기 경로(`UpdateScope` / `AllowedWritePaths`)를 `guard-web`에서 즉시 수정하고, `PreToolUse` 훅에서 실시간으로 강제한다.
3. **세션 긴급 일시정지 (`Pause` / `Resume`)**: 이상 징후 발생 시 원클릭으로 세션의 다음 모든 `PreToolUse` 도구 호출을 즉시 차단하고, 재개 시 정상 복구(선택적 PTY 재개 안내 Push 포함)한다.
4. **HOTL 자율 추론 라우팅 · 사용자 에스컬레이션(`--to human`) · 안전장치**:
   - 자동 승인(HOTL)으로 전달된 티켓에 한해 Wakeup 프롬프트 및 Envelope에 **스레드 보드 맥락 기반 비선형 자율 라우팅 지시**를 자동 삽입한다(고정 선형 종료 가정 제거, `AvailableModes` 범위 내 자율 위임/회신).
   - 최종 완료 보고 또는 설계 트레이드오프·외부 Blocker로 사람 판단이 필요한 경우 예약 타겟 **`--to human`**으로 명시적 핸드오프를 발행해 `guard-web` 승인 대기함으로 직행시킨다.
   - 동일 스레드 내 연속 자동 승인 횟수 상한(`MaxAutoHops`, 기본 6회) 초과 시 자동으로 `pending_approval`로 전환하는 Circuit Breaker로 무한 왕복을 방지한다.

### 1.2 사용자 가치 (User Value)
- **인지부하 최소화 (Exception-Only 개입)**: 단순·반복 구간(`DEV → TEST → REVIEW` 등)은 자동 승인(HOTL)과 자율 완결 지시로 에이전트가 사용자에게 묻지 않고 끝까지 완주하므로, 사용자는 최종 리뷰/계획 보고서 확인과 실제 Blocker 판단에만 집중할 수 있다.
- **실시간 리스크 통제 (HITL ↔ HOTL 즉시 전환)**: DENY 급증이나 민감한 리팩토링 구간을 발견하면 서버·세션 재시작 없이 1클릭으로 `Strict HITL`(전체 수동 승인)로 전환하거나, 특정 세션을 즉시 `Pause`해 원치 않는 변경을 차단할 수 있다.
- **작업 흐름 무중단 권한 조정**: 세션을 종료하고 다시 띄울 필요 없이 실행 중인 세션의 모드와 쓰기 허용 범위(Scope Lock)를 즉시 조이거나 해제해 작업 연속성을 유지한다.

### 1.3 설계 결정 및 제외 범위 (Out of Scope)
- **오버라이드 저장 방식**: `guard-policy.yaml` 원본 파일을 직접 수정(Git working tree 오염)하지 않고, Vault별 런타임 오버라이드 파일(`<workspace>/.guard/trust-override.json`)을 사용한다. `guard handoff send` CLI와 `guard-web` 양쪽이 동일한 로더로 `guard-policy.yaml` 기본값 위에 오버라이드를 합성하므로 프로세스 간 즉시 동기화되며, 필요 시 1클릭으로 YAML 기본값으로 초기화할 수 있다.
- **OS 시그널 동결 제외**: `SIGSTOP`/`SIGCONT`로 자식 프로세스를 강제 동결하지 않는다(LLM 스트리밍 타임아웃 유발). 모든 일시정지 통제는 `PreToolUse` 훅 차단으로 일관 처리한다.
- **셸 명령 쓰기 파싱 확장 제외**: Scope Lock은 파일 쓰기 도구(`TargetPath`가 존재하는 `write_file`, `edit_file` 등)에 강제한다. `python3 -c`·리다이렉션 등 임의 셸 명령 내부 파일 쓰기 정적 파싱은 범위 밖이며 기존 `guard-policy.yaml`의 `command` 규칙 영역으로 유지한다.
- **`guard top` TUI 제외**: AG-11 런타임 제어 UI는 `guard-web` 전용이며 `guard top` TUI에는 추가하지 않는다.
- **AG-14 프리셋과의 관계**: AG-14 경로별 승인 지시어 프리셋(`auto_apply`)은 운영자 수동 승인 UX 전용이며, HOTL 자동 승인(`system(auto-approve)`)에는 개입하지 않는다.

---

## 2. End-to-End 데이터 흐름

```mermaid
sequenceDiagram
    actor Human as 운영자 (guard-web)
    participant WebAPI as guard-web API / Service
    participant Store as .guard/trust-override.json<br/>~/.guard/sessions/<id>.json
    participant CLI as guard handoff send (CLI)
    participant Hook as guard hook (PreToolUse)
    participant PTY as agy PTY Control Socket

    rect rgb(245, 248, 255)
        Note over Human,CLI: 1. HITL ↔ HOTL 동적 전환
        Human->>WebAPI: PUT /api/trust-policy (경로별 규칙 / Strict HITL)
        WebAPI->>Store: Atomic Save (.guard/trust-override.json)
        CLI->>Store: LoadEffectiveTrustPolicy(workspace)
        CLI-->>CLI: Strict HITL=true → pending_approval 강제<br/>규칙 일치 → 자동 승인(HOTL)
    end

    rect rgb(245, 255, 248)
        Note over Human,Hook: 2. 세션 모드 · Scope Lock 실시간 조정
        Human->>WebAPI: PATCH /api/sessions/{id}/mode | /scope
        WebAPI->>Store: session.Manager.UpdateMode / UpdateScope
        Hook->>Store: session.Manager.Get(sessionID)
        Hook-->>Hook: 갱신된 Mode + AllowedWritePaths 즉시 평가·강제
    end

    rect rgb(255, 248, 245)
        Note over Human,PTY: 3. 세션 긴급 일시정지 (Pause / Resume)
        Human->>WebAPI: POST /api/sessions/{id}/pause
        WebAPI->>Store: session.Manager.SetPaused(id, true, reason)
        Hook->>Store: session.Manager.Get(sessionID)
        Hook-->>Hook: Paused == true → 즉시 deny ("session-paused")
        Human->>WebAPI: POST /api/sessions/{id}/resume (notify=true)
        WebAPI->>Store: session.Manager.SetPaused(id, false, "")
        opt notify == true & 소켓 활성
            WebAPI->>PTY: 재개 안내 프롬프트 Push (Best-Effort)
        end
    end
```

---

## 3. 계층별 상세 설계 및 계약 (Contract-First)

> **PLAN 소유 계약 파일**: 아래 명시된 `model.go`, `contract.go`, `internal/adapters/web/contract/**`, `web/src/contract/**`는 Phase 1(PLAN)에서 먼저 동결(Freeze)한 뒤 DEV에 위임한다.

### 3.1 Core · Session Hub · Hook (`internal/core/`, `internal/hub/session/`, `internal/adapters/hook/`)

#### 1) Session 모델 (`internal/hub/session/model.go` — PLAN 소유)
`Session` 구조체에 일시정지 상태 필드를 추가한다.

```go
type Session struct {
	// ... 기존 필드 ...
	ManualScopeLock bool      `json:"manualScopeLock,omitempty"` // true when operator explicitly set/locked AllowedWritePaths via guard-web
	Paused          bool      `json:"paused,omitempty"`
	PauseReason     string    `json:"pauseReason,omitempty"`
	PausedAt        time.Time `json:"pausedAt,omitzero"`
}
```

#### 2) Session Manager (`internal/hub/session/manager.go` — DEV 구현)
- `SetPaused(id string, paused bool, reason string) (*Session, error)` 추가 (exclusive flock + atomic Save):
  - `paused == true`: `sess.Paused = true`, `sess.PauseReason = strings.TrimSpace(reason)`, `sess.PausedAt = time.Now()`
  - `paused == false`: `sess.Paused = false`, `sess.PauseReason = ""`, `sess.PausedAt = time.Time{}`
- `SetManualScope(id string, paths []string) (*Session, error)` 추가:
  - 비어있지 않은 `paths` 설정 시 `sess.AllowedWritePaths = cleaned`, `sess.ManualScopeLock = true`.
  - 빈 `paths` 전달 시 `sess.AllowedWritePaths = nil`, `sess.ManualScopeLock = false` (수동 잠금 해제).
  - 기존 `SyncSessionScope` / `reconcileWorkspaceScopes`는 `sess.ManualScopeLock == true`인 세션의 `AllowedWritePaths`를 덮어쓰거나 초기화하지 않는다.
- `AppendEvent`: `ev.RuleName == "session-paused"`인 경우 `ViolationCount`를 증가시키지 않으며, 직전 이벤트도 `session-paused`이면 중복 적재 대신 타임스탬프만 갱신해 최근 작업 로그(`MaxEvents=50`) 유실을 방지한다.

#### 3) Core 평가기 Scope Lock 지원 (`internal/core/evaluator.go` — DEV 구현)
- `EvalRequest`에 `AllowedWritePaths []string` 필드를 추가한다.
- `EvaluateRequest`에서 파일 쓰기 도구(`TargetPath != ""`인 쓰기 규칙 대상)이고 `len(req.AllowedWritePaths) > 0`인 경우(`ALL` 모드 포함 일관 강제):
  - `TargetPath`가 `AllowedWritePaths` 패턴 중 하나와 일치하지 않으면 `Decision{Allowed: false, RuleName: "session-scope-lock", Reason: ...}`을 반환한다.

#### 4) PreToolUse 훅 어댑터 (`internal/adapters/hook/handler.go` — DEV 구현)
- 세션 조회 후 **정책 평가 최상단**에서 `sess.Paused`를 검사한다:
  - `sess.Paused == true`이면 `AppendEvent(..., RuleName: "session-paused", Decision: "deny")` 기록 후 즉시 `{"decision":"deny","reason":"[GUARD PAUSED] ... 재시도·우회하지 말고 즉시 현재 턴을 종료하고 운영자의 재개 안내를 대기하세요."}` 반환.
- 정상 상태일 때 `core.EvalRequest`에 `AllowedWritePaths: sess.AllowedWritePaths`를 전달해 실시간 Scope Lock을 강제한다.

---

### 3.2 Handoff TrustPolicy 동적 오버라이드 (`internal/hub/handoff/`, `cmd/guard/`)

#### 1) 도메인 모델 (`internal/hub/handoff/model.go` — PLAN 소유)
```go
// TrustOverride stores workspace-scoped runtime overrides for handoff TrustPolicy
// persisted under <workspace>/.guard/trust-override.json.
type TrustOverride struct {
	StrictHITL               bool              `json:"strict_hitl"`
	DefaultApproval          string            `json:"default_approval,omitempty"` // "" | "manual" | "auto"
	AutoApproveRules         []AutoApproveRule `json:"auto_approve_rules"`
	RequireManualIfScopeLock *bool             `json:"require_manual_if_scope_lock,omitempty"`
	MaxAutoHops              int               `json:"max_auto_hops,omitempty"` // 0 -> default (6)
	UpdatedAt                time.Time         `json:"updated_at"`
	UpdatedBy                string            `json:"updated_by,omitempty"`
}
```
> `AutoApproveRule`에 `json:"from,omitempty"`, `json:"to,omitempty"`, `json:"type,omitempty"` 태그를 함께 추가한다.
> `TrustPolicy`에 `MaxAutoHops int` (`yaml:"max_auto_hops,omitempty"`)를 추가하고, 예약 타겟 상수 `ModeHuman = "human"`을 정의한다.
> `EnvelopeTemplateData` 및 `WakeupTemplateData`에 `AutoApproved bool`, `AvailableModes []string` 필드를 추가한다(별도 DB 컬럼 추가 없이 기존 `HandoffItem.History`의 `Actor == "system(auto-approve)"`로 오프라인 버퍼링·재렌더링 시에도 자동 승인 여부를 일관 판별).

#### 2) 오버라이드 저장소 · `--to human` 라우팅 · 자율 완결 지시 · Circuit Breaker (`internal/hub/handoff/` — DEV 구현)
- `rules.go`:
  - `ModeHuman = "human"`을 공식 예약 타겟으로 인식(`human`, `user` 입력 → `"human"` 정규화).
  - `cmd/guard/handoff.go` 도움말에 `--to human` 및 기존 `reply` 타입을 정식 안내.
- `trust_override.go`:
  - 파일 경로: `<workspace>/.guard/trust-override.json` (exclusive flock + temp file atomic rename).
  - `LoadTrustOverride(workspaceRoot string) (*TrustOverride, error)` (미존재 시 `nil, nil`)
  - `SaveTrustOverride(workspaceRoot string, ov TrustOverride) (TrustOverride, error)`
  - `DeleteTrustOverride(workspaceRoot string) error`
  - `ResolveEffectiveTrustPolicy(base TrustPolicy, ov *TrustOverride) TrustPolicy`:
    - `ov == nil` → `base` 반환.
    - `ov.StrictHITL == true` → `DefaultApproval: "manual"`, `AutoApproveRules: nil`, `RequireManualIfScopeLock: true` 강제.
    - `ov.StrictHITL == false` → `ov`의 `DefaultApproval`, `AutoApproveRules`, `RequireManualIfScopeLock`, `MaxAutoHops`를 `base` 위에 적용.
- `coordinator.go` & `cmd/guard/handoff.go`:
  - **HOTL 강제 우회 (`--to human`)**: `To.Mode == ModeHuman` 티켓은 `StrictHITL`/`AutoApproveRules`/`DefaultApproval` 설정과 무관하게 **무조건 `pending_approval`**로 고정한다.
  - **Per-Thread Circuit Breaker**: `Send()`에서 자동 승인 후보일 때 동일 스레드(`rootID`)의 기존 티켓 목록을 조회해 마지막 수동 승인 이후 연속 자동 승인(`Actor == "system(auto-approve)"`) 횟수가 `MaxAutoHops`(기본 6회) 이상이면 자동 승인을 중단하고 `pending_approval`로 고정하며, 전이 메모에 `"auto-approve hop limit reached"`를 기록한다.
  - **운영자 `--to human` 티켓 승인(`Approve`) 처리**:
    - `ApproveComment`가 **비어있지 않은 경우**(운영자 의사결정/회신 지시): 존재하지 않는 `human` 세션 대신 `resolveSenderSession(it.From)`으로 발신 세션에 인박스 전달 및 PTY Wakeup Push를 수행해 발신 에이전트가 운영자 결정을 받고 즉시 작업을 재개하게 한다.
    - `ApproveComment`가 **비어있는 경우**(최종 완료 보고 단순 확인): 불필요한 에이전트 재깨움 없이 확인 완료(`sent`, `pushed: false`, `push_reason: "human_ack_only"`)로 처리한다.
  - `c.workspaceRoot`가 설정된 경우 매 `Send()` 시 `LoadTrustOverride(c.workspaceRoot)`를 읽어 `ResolveEffectiveTrustPolicy(c.trust, ov)`로 평가하고, 자동 승인 시 `StatusTransition.Note`에 출처(`auto-approved via runtime override` / `auto-approved via policy`)를 기록한다.
  - `Approve()`에서 대상 세션이 `Paused == true`이면 인박스 적재만 수행하고 **PTY Wakeup Push를 보류**한다(`pushed: false`, `push_reason: "session_paused"`).
  - `Approve()`에서 `actor == "system(auto-approve)"`인 경우 `AutoApproved: true`와 현재 Vault의 `knownModes`를 `EnvelopeTemplateData` / `WakeupTemplateData`에 전달한다.
- 내장 템플릿 (`templates/wakeup.default.md.tmpl`, `templates/envelope.default.md.tmpl`):
  - `{{ if .AutoApproved }}` 분기로 **스레드 보드 맥락 기반 비선형 자율 라우팅 지시**를 조건부 삽입한다(수동 승인 티켓은 기존 동작 그대로 유지).
  - 지시 내용:
    - 사용자에게 확인 질문을 하지 말고 작업을 완료할 것.
    - **자율 비선형 라우팅**: 스레드 보드(`@.guard/board/<root-id>.md`)의 요청 목적·직전 발신자(`From`)·미완료 검증 단계와 현재 워크스페이스 `AvailableModes`를 근거로 다음 대상(`plan`/`dev`/`test`/`review`) 및 타입(`task`/`verify`/`fix`/`review`/`reply`)을 스스로 판단해 `guard handoff send` 발행(특정 모드를 고정 종료점으로 가정하지 않으며, 중간 리뷰/질의 통과 시 요청자에게 `--type reply` 회신).
    - **계약 경계 협력**: `DEV`/`TEST` 작업 중 `PLAN` 소유 계약 변경이 필요하면 `--to plan --type review`로 요청하고, `PLAN`은 설계 의도 내 보완이면 계약 수정 후 `--to dev --type task`로 재위임.
    - **종료 및 에스컬레이션 (`--to human`)**: 요구된 구현·검증·리뷰가 모두 완료되었거나, 비즈니스 목표·설계 트레이드오프·외부 Blocker로 사람 판단이 필요한 경우 **`guard handoff send --to human --type review --thread <root-id> ...`**을 발행해 운영자 확인 대기.

---

### 3.3 Web 백엔드 계약 및 구현 (`internal/adapters/web/`)

#### 1) HTTP API 엔드포인트

| Method & Path | 설명 | 요청 / 응답 DTO |
| :--- | :--- | :--- |
| `GET /api/trust-policy` | 현재 Vault의 유효 TrustPolicy + 기본값 + 오버라이드 상태 조회 | `-` → `TrustPolicyResponse` |
| `PUT /api/trust-policy` | 경로별 자동 승인 규칙 및 Strict HITL 상태 저장 | `UpdateTrustPolicyRequest` → `TrustPolicyResponse` |
| `DELETE /api/trust-policy/override` | 런타임 오버라이드 삭제(`guard-policy.yaml` 기본값 복귀) | `-` → `TrustPolicyResponse` |
| `PATCH /api/sessions/{id}/mode` | 활성 세션 모드 실시간 변경 | `UpdateSessionModeRequest` → `SessionView` |
| `PATCH /api/sessions/{id}/scope` | 활성 세션 `AllowedWritePaths` 실시간 변경 | `UpdateSessionScopeRequest` → `SessionView` |
| `POST /api/sessions/{id}/pause` | 활성 세션 긴급 일시정지 | `PauseSessionRequest` → `SessionView` |
| `POST /api/sessions/{id}/resume` | 일시정지 해제 (선택적 PTY 재개 Push) | `ResumeSessionRequest` → `ResumeSessionResponse` |

#### 2) Schema 계약 (`internal/adapters/web/contract/schema/` — PLAN 소유)
- `session.go`:
  - `SessionState`에 `SessionStatePaused SessionState = "PAUSED"` 추가 (`deriveSessionState` 최우선 적용, `countTrailingDenies`에서 `session-paused` 제외하여 `BLOCKED` 오탐 방지).
  - `SessionView`에 `ManualScopeLock bool`, `Paused bool`, `PauseReason string`, `PausedAt *time.Time` 추가.
  - `UpdateSessionModeRequest { Mode string }` (`Validate()`: 비어있지 않음)
  - `UpdateSessionScopeRequest { AllowedWritePaths []string }` (`Validate()`: 각 경로에 `..` 탈출 금지, 최대 개수/길이 제한)
  - `PauseSessionRequest { Reason string }` (`Validate()`: 최대 300자)
  - `ResumeSessionRequest { Notify bool }`
  - `ResumeSessionResponse { Session SessionView, Pushed bool, PushReason string }`
- `trust_policy.go` (신규):
  - `AutoApproveRuleView { From string, To string, Type string }`
  - `TrustPolicySnapshot { DefaultApproval string, AutoApproveRules []AutoApproveRuleView, RequireManualIfScopeLock bool, MaxAutoHops int }`
  - `TrustPolicyResponse { WorkspaceRoot string, StrictHITL bool, HasOverride bool, Effective TrustPolicySnapshot, Base TrustPolicySnapshot, AvailableModes []string, UpdatedAt *time.Time }`
  - `UpdateTrustPolicyRequest { StrictHITL bool, DefaultApproval string, AutoApproveRules []AutoApproveRuleView, RequireManualIfScopeLock bool, MaxAutoHops int }` (`Validate()`: `DefaultApproval`은 `""|"manual"|"auto"`, 규칙 `From`/`To` 유효성 검증, `MaxAutoHops >= 0`)

#### 3) Storage & Service 계약 (`internal/adapters/web/contract/` — PLAN 소유)
- `storage.go`:
  - `SessionRepo`에 추가:
    - `UpdateMode(ctx context.Context, id, mode string) (schema.SessionView, error)`
    - `UpdateScope(ctx context.Context, id string, paths []string) (schema.SessionView, error)`
    - `SetPaused(ctx context.Context, id string, paused bool, reason string) (schema.SessionView, error)`
    - `PushResumePrompt(ctx context.Context, id string) (pushed bool, pushReason string)`
  - `TrustPolicyRepo` 인터페이스 신규 추가 + `VaultRepos`에 `TrustPolicy TrustPolicyRepo` 필드 추가:
    - `Get(ctx context.Context) (schema.TrustPolicyResponse, error)`
    - `Update(ctx context.Context, req schema.UpdateTrustPolicyRequest, actor string) (schema.TrustPolicyResponse, error)`
    - `ResetOverride(ctx context.Context) (schema.TrustPolicyResponse, error)`
- `service.go`:
  - `SessionService`에 `UpdateMode`, `UpdateScope`, `PauseSession`, `ResumeSession` 추가.
  - `TrustPolicyService` 인터페이스 추가 (`GetTrustPolicy`, `UpdateTrustPolicy`, `ResetTrustPolicyOverride`) 및 `VaultRuntime`에 `TrustPolicy() TrustPolicyService` 노출.

#### 4) 백엔드 구현 포인트 (`internal/adapters/web/internal/` — DEV 구현)
- **워크스페이스 격리**: `SessionRepo`의 `UpdateMode`/`UpdateScope`/`SetPaused`/`PushResumePrompt`는 모두 대상 세션이 현재 Vault의 `workspaceRoot` 소속(`session.SameWorkspace`)인지 검증하고, 불일치 시 `contract.ErrNotFound`를 반환한다.
- **모드 검증 및 재동기화**: `SessionService.UpdateMode`는 요청된 모드가 현재 워크스페이스 정책에 정의된 모드(`core.HasMode`)인지 검증하고, 변경 후 `ManualScopeLock == false`인 경우 새 모드 기준으로 `SyncSessionScope`를 재동기화하며 `PreInvocation` 또는 선택적 안내로 에이전트가 변경된 모드를 인지할 수 있게 한다.
- **SSE 브로드캐스트**: 세션 모드/Scope/Pause/Resume 변경 시 `events.Notify()` 및 `PublishSystemLog`를 호출해 UI에 즉시 반영한다.

---

### 3.4 Web 프론트엔드 계약 및 UI (`web/src/`)

#### 1) 프론트엔드 계약 (`web/src/contract/` — PLAN 소유)
- `schema.ts`: 백엔드 신규 DTO(`AutoApproveRuleView`, `TrustPolicySnapshot`, `TrustPolicyResponse`, `UpdateTrustPolicyRequest`, `UpdateSessionModeRequest`, `UpdateSessionScopeRequest`, `PauseSessionRequest`, `ResumeSessionRequest`, `ResumeSessionResponse`), `SessionState`에 `'PAUSED'` 리터럴, `SessionView`의 `manual_scope_lock`, `paused`, `pause_reason`, `paused_at` 1:1 미러링.
- `api.ts`: `ApiClient`에 `getTrustPolicy`, `updateTrustPolicy`, `resetTrustPolicyOverride`, `updateSessionMode`, `updateSessionScope`, `pauseSession`, `resumeSession` 추가.
- `store.ts`:
  - `PolicyStoreContract`에 `trustPolicy: TrustPolicyResponse | null`, `fetchTrustPolicy()`, `updateTrustPolicy(req)`, `resetTrustPolicyOverride()` 추가.
  - `SessionStoreContract`에 `updateMode(sessionId, mode)`, `updateScope(sessionId, paths)`, `pauseSession(sessionId, reason?)`, `resumeSession(sessionId, notify?)` 추가.

#### 2) UI 컴포넌트 (`web/src/components/` — DEV 구현)
- 모든 스타일은 `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰만 사용한다(원시 색상·인라인 `style=`·`<style>` 블록 금지).
- **`AppShell.vue` / `SidebarPane.vue` (상시 가시성 · 긴급 제동)**:
  - 상단 바에 현재 Vault의 **HITL / HOTL 상태 배지**와 **`Strict HITL` 1클릭 긴급 전환 토글** 배치.
- **`PolicyCatalogPane.vue` (HITL ↔ HOTL 상세 제어 패널)**:
  - 상단에 **핸드오프 자동 승인 제어** 섹션 배치:
    - **Strict HITL (전체 수동 승인) 마스터 토글** + 현재 오버라이드 적용 여부 배지 + `YAML 기본값 복원` 버튼.
    - 현재 Vault의 `AvailableModes` 및 기존 `Base`/`Effective` 규칙(`type` 필터 보존) 기반으로 경로별 자동 승인 규칙을 동적 추가/토글/삭제.
    - `RequireManualIfScopeLock` 체크박스: 활성 시 `Targets`가 포함된 `→ dev` 경로가 수동 승인으로 유지됨을 인라인 경고 배지로 명시하여 UX 혼선 방지.
    - `Strict HITL` 활성화 시 하위 경로 스위치는 비활성(잠금) 표시.
- **`SessionDetailPane.vue` (세션 실시간 제어 바)**:
  - **Pause / Resume 버튼**: 실행 중이면 `일시정지(Pause)`(사유 입력 옵션), 일시정지 중이면 `재개(Resume)` + 재개 프롬프트 Push 체크박스.
  - **모드 전환 셀렉터**: 현재 워크스페이스 정책의 `AvailableModes` 드롭다운 + 적용 버튼.
  - **Scope Lock 편집기**: 현재 `allowed_write_paths` 칩 목록(수동 잠금 배지 및 "파일 쓰기/편집 도구 기준 적용" 안내 표시) + 경로 추가 입력 + 개별 삭제 / 전체 해제 버튼.
- **`SessionListPane.vue` · `SidebarPane.vue`**:
  - `session.state === 'PAUSED'`일 때 `PAUSED` 상태 배지 표시(`BLOCKED`와 시각적 분리).

---

## 4. 보안 불변식 및 엣지 케이스

| 항목 | 보장 규칙 |
| :--- | :--- |
| **Vault 격리 (AG-7)** | TrustPolicy 오버라이드는 `<workspace>/.guard/trust-override.json`에 저장되어 Vault 간 완전 격리되며, 세션 제어 API는 `SameWorkspace` 불일치 세션을 `404 NOT_FOUND`로 거부한다. |
| **Strict HITL 최우선** | `strict_hitl: true` 설정 시 어떤 `auto_approve_rules`나 `default_approval: "auto"`보다 우선하여 모든 핸드오프를 `pending_approval`로 고정한다. |
| **수동 Scope Lock 보호** | 운영자가 `guard-web`에서 설정한 `ManualScopeLock == true` 세션은 `reconcileWorkspaceScopes` / `SyncSessionScope`가 덮어쓰거나 초기화하지 않으며, `ALL` 모드를 포함한 파일 쓰기 도구에 일관 강제한다. |
| **Pause 우선 차단 및 Push 보류** | `PreToolUse`에서 `sess.Paused == true`는 `ALL`/`QA` 포함 최우선 차단하며(`SessionState = PAUSED`, `BLOCKED` 미오탐), 일시정지 세션 대상 핸드오프 승인 시 PTY Wakeup Push를 보류한다. |
| **Scope Lock 경로 안전성** | `..` 상위 경로 탈출 패턴은 입력 검증에서 거부(`400 INVALID_INPUT`)하며, 빈 배열(`[]`) 저장 시 Scope Lock을 해제한다. |
| **Resume Best-Effort Push** | `notify: true`로 Resume 시 소켓이 없거나 연결에 실패해도 일시정지 해제 자체는 성공(`paused: false`, `pushed: false`)한다. |
| **자율 완결 지시 격리** | 자율 완결 지시는 `AutoApproved == true`(HOTL) 티켓에만 주입되며, 수동 승인 티켓 및 `Strict HITL` 활성화 시에는 주입되지 않는다. |
| **`--to human` 강제 수동 승인** | `To.Mode == "human"` 티켓은 모든 HOTL 규칙을 우회해 항상 `pending_approval`로 고정되며, 운영자 `ApproveComment` 입력 시 발신 세션(`From`)으로 회신 전달하고 빈 코멘트 승인 시 에이전트를 재깨우지 않고 확인 완료 처리한다. |
| **Per-Thread Circuit Breaker** | 동일 스레드에서 마지막 수동 승인 이후 연속 자동 승인 횟수가 `MaxAutoHops`(기본 6회)에 도달하면 자동 승인을 중단하고 `pending_approval`로 전환한다. |

---

## 5. 실행 로드맵 (PLAN → DEV → TEST → REVIEW)

### Phase 1: PLAN (계약 동결)
- 수정 대상 (PLAN 소유):
  - `internal/hub/session/model.go`
  - `internal/hub/handoff/model.go`
  - `internal/adapters/web/contract/schema/session.go`, `trust_policy.go`
  - `internal/adapters/web/contract/storage.go`, `service.go`
  - `web/src/contract/schema.ts`, `api.ts`, `store.ts`, `components.ts`
- 완료 조건: 계약 파일 동결 후 `DEV` 모드로 구현 핸드오프 발행.

### Phase 2: DEV (백엔드 · 훅 · 프론트엔드 구현)
- 수정 대상:
  - `internal/core/evaluator.go`, `internal/hub/session/manager.go`, `internal/adapters/hook/handler.go`
  - `internal/hub/handoff/trust_override.go`, `coordinator.go`, `templates/wakeup.default.md.tmpl`, `templates/envelope.default.md.tmpl`, `cmd/guard/handoff.go`, `cmd/guard-web/main.go`
  - `internal/adapters/web/server.go`, `internal/storage/`, `internal/service/`, `internal/api/`
  - `web/src/api/guardApi.ts`, `web/src/stores/usePolicyStore.ts`, `useSessionStore.ts`, `web/src/components/policy/PolicyCatalogPane.vue`, `web/src/components/session/SessionDetailPane.vue`, `SessionListPane.vue`, `SidebarPane.vue`, `web/src/App.vue`
- 완료 조건: `make build`, `make build-web-full`, `make lint-web`, `make lint-frontend`, `make contract-check-frontend` 통과 후 `TEST`로 핸드오프.

### Phase 3: TEST (단위 · 통합 · 계약 테스트)
- 테스트 케이스:
  1. **TrustPolicy 동적 오버라이드 · `--to human` · 자율 라우팅 · Circuit Breaker (`internal/hub/handoff/`)**: Strict HITL 강제, 경로별 토글 즉시 반영, 오버라이드 삭제 시 YAML 기본값 복귀, Vault 간 격리, `--to human` 무조건 `pending_approval` 고정 및 `ApproveComment` 유무별 발신자 회신/확인 완료 분기, 자동 승인 티켓에만 비선형 자율 라우팅 지시 주입(수동 승인 시 미주입), `MaxAutoHops` 초과 시 `pending_approval` 전환.
  2. **Session Pause & Scope Lock (`internal/core/`, `internal/hub/session/`, `internal/adapters/hook/`)**: Pause 시 `ALL` 모드 포함 모든 도구 호출 즉시 `deny` + `ViolationCount` 미증가, Resume 후 정상 허용, `UpdateScope` 반영 후 허용 경로 외 write 차단.
  3. **Web API 계약 (`internal/adapters/web/`)**: 신규 7개 엔드포인트 정상/에러(400/404/타 워크스페이스 격리) 및 SSE 브로드캐스트 검증.
  4. **Frontend (`web/src/`)**: `PolicyCatalogPane` Strict HITL/경로 토글, `SessionDetailPane` Pause/Resume/모드/Scope Lock 제어 및 스토어 단위 테스트.
- 완료 조건: `go test -race ./...`, `make review-web`, `make test-frontend` 통과 후 `REVIEW`로 핸드오프.

### Phase 4: REVIEW
- 계약 정합성, 보안·격리 불변식, 회귀 검증 최종 승인.
