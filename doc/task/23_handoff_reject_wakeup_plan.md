# 핸드오프 반려(Reject) 시 발신 세션 실시간 Wakeup Push 개발 계획

- **작성일**: 2026-12-16
- **작성 모드**: `PLAN`
- **상태**: 완료 (`DEV` → `TEST` → `REVIEW` `FINAL APPROVED`, 결함 0건)

---

## 1. 배경 및 목표

### 1.1 문제 현황
현재 Guard의 핸드오프 프로토콜(v3 Fire-and-Forget 3-state)에서는 승인(`Approve`)과 반려(`Reject`)의 에이전트 알림 경로가 비대칭적이다.

- **승인 (`Approve`)**: [coordinator.go](../../internal/hub/handoff/coordinator.go)에서 수신 대상(`it.To`) 세션을 탐색해 인박스 기록(`deliverToInbox`) 후 [pusher.go](../../internal/hub/handoff/pusher.go)의 `pushWakeupPrompt`로 대상 세션의 PTY 제어 소켓에 프롬프트를 즉시 전달한다.
- **반려 (`Reject`)**: DB 상태를 `rejected`로 전이하고 마크다운 보드에 `REJECTED` 로그만 남긴 뒤 종료한다. 원래 핸드오프를 보낸 발신 세션(`it.From`)에 아무런 알림이 전달되지 않아, 운영자가 수동으로 발신 에이전트에게 반려 확인을 요청해야 한다.
- **CLI 조회 (`guard handoff show`)**: `ApproveComment`는 출력하지만 `RejectReason`은 상단 요약 필드에 별도로 표시되지 않는다.

### 1.2 목표 (Goals)
1. 운영자가 CLI, TUI, 또는 Web UI에서 핸드오프를 반려(`Reject`)하면, **원래 핸드오프를 발송한 발신 세션(`it.From`)**에 반려 사실과 사유(`RejectReason`)를 PTY Wakeup Push로 즉시 전달한다.
2. Push 성공/실패/활성 세션 부재 여부를 `RejectResult` / `RejectMessageResponse`로 반환하여 CLI 출력과 Web UI 토스트·시스템 로그에서 `Approve`와 동일한 수준의 운영자 피드백을 제공한다.
3. `guard handoff show <id>` 출력에 `Reject: <reason>` 항목을 추가하여, 깨어난 발신 에이전트가 즉시 반려 사유를 확인할 수 있게 한다.
4. 발신 세션이 오프라인이거나 소켓 연결에 실패하더라도 반려 트랜잭션(DB 상태 전이 + 보드 기록) 자체는 실패하지 않는 **Best-Effort, Non-Blocking** 원칙을 유지한다.

### 1.3 제외 범위 (Out of Scope)
- 반려 티켓을 발신 세션의 `.inbox` 파일이나 `guard handoff inbox` 대기열에 적재하는 기능 (`Inbox`는 `status = sent` 수신 티켓 전용이라는 v3 3-state 불변식 유지)
- 반려 시 오프라인 버퍼링(세션 재시작 시 지연 재전달) 기능
- 반려 전용 사용자 커스텀 템플릿(`reject.*.md.tmpl`) 지원 및 `TemplateRenderer` 인터페이스 확장 (추후 필요 시 별도 태스크로 분리)

---

## 2. End-to-End 데이터 흐름

```mermaid
sequenceDiagram
    actor Human as 운영자 (CLI / TUI / Web UI)
    participant Adapter as CLI / Web API (thread_handler)
    participant Service as Web ThreadService / HandoffRepo
    participant Coord as handoff.Coordinator
    participant Store as SQLite Store & Board
    participant Sess as Session Manager (it.From)
    participant PTY as Sender PTY Control Socket

    Human->>Adapter: 반려 요청 (id, reason)
    Adapter->>Service: RejectMessage(ctx, id, {reason})
    Service->>Coord: Reject(ctx, id, reason, actor)
    Coord->>Store: Transition(pending_approval -> rejected)<br/>item.RejectReason = reason
    Coord->>Store: BoardWriter.Append(REJECTED + reason)
    Coord->>Sess: 발신 세션 탐색 (From.SessionID 우선, 동일 워크스페이스 검증,<br/>비활성/부재 시 From.Mode 활성 세션 폴백)
    alt 살아있는 발신 세션 & 유효 소켓 존재
        Coord->>PTY: pushRejectPrompt (제어문자 sanitize + 사유 포함)
        PTY-->>Coord: ok: true
        Coord->>Sess: SetActivity(senderSess.ID, working, "wakeup")
    else 세션 없음 / 소켓 실패 (Best-Effort)
        Coord-->>Coord: pushed = false (반려 자체는 성공 유지)
    end
    Coord-->>Service: RejectResult {Item, SessionID, Pushed}
    opt !Pushed (Web)
        Service->>Service: PublishSystemLog(info, "반려 완료 (실시간 Push 미전달)")
    end
    Service-->>Adapter: RejectMessageResponse {message, session_id, pushed, push_reason}
    Adapter-->>Human: 반려 완료 + 발신 세션 Push 결과 표시
```

---

## 3. 계층별 상세 설계 및 계약 (Contract-First)

> **PLAN 소유 계약 파일**: 아래 명시된 `model.go`, `contract.go`, `internal/adapters/web/contract/**`, `web/src/contract/**`는 PLAN 단계에서 먼저 동결(Freeze)한 뒤 DEV에 핸드오프한다.

### 3.1 Handoff 도메인 및 허브 (`internal/hub/handoff/`)

#### 1) 도메인 모델 (`internal/hub/handoff/model.go` — PLAN 소유)
`ApproveResult`와 대칭되는 `RejectResult`를 추가한다.

```go
// RejectResult describes the outcome of Coordinator.Reject including sender wakeup push status.
type RejectResult struct {
	Item      HandoffItem
	SessionID string // resolved sender session ID (if any)
	Pushed    bool   // true when rejection wakeup prompt was pushed to sender session PTY socket
}
```

#### 2) 코디네이터 계약 (`internal/hub/handoff/contract.go` — PLAN 소유)
`Coordinator.Reject` 반환 시그니처를 변경한다.

```go
type Coordinator interface {
	Send(ctx context.Context, req SendRequest) (HandoffItem, error)
	Approve(ctx context.Context, id, comment, actor string) (ApproveResult, error)
	Reject(ctx context.Context, id, reason, actor string) (RejectResult, error)
	// ...
}
```

#### 3) 발신 세션 탐색 및 Push 연동 (`internal/hub/handoff/coordinator.go` — DEV 구현)
`Reject()`에서 DB 전이 및 보드 기록이 완료된 직후 아래 순서로 발신 세션에 알림을 시도한다.

1. **발신 세션 탐색 (`resolveSenderSession`)**:
   - `c.sessMgr == nil`이면 탐색 생략 (`senderSess = nil`, `senderSessionID = ""`).
   - `it.From.SessionID != ""`인 경우 `c.sessMgr.Get(it.From.SessionID)` 호출:
     - 세션이 존재하고 `c.workspaceRoot != ""`일 때 `session.SameWorkspace(sess.Workspace, c.workspaceRoot)`가 `false`이면 **Cross-Workspace 격리 위반 방지**를 위해 `crossWorkspaceSender = true`로 마킹하고 Push 및 폴백을 모두 중단한다.
     - 동일 워크스페이스이며 프로세스가 살아있으면(`sess.PID > 0 && session.IsProcessAlive(sess.PID)`) 해당 세션을 선택한다.
   - 위에서 살아있는 세션을 찾지 못했고(`senderSess == nil && !crossWorkspaceSender`), `fromMode := strings.ToLower(strings.TrimSpace(it.From.Mode))`가 비어있지 않고 `ModeAll` / `"user"`가 아닌 경우:
     - `c.sessMgr.FindActiveByMode(fromMode, c.workspaceRoot)`로 동일 워크스페이스의 활성 발신 모드 세션을 폴백 탐색한다. (에러가 발생해도 Best-Effort로 무시하고 `senderSess = nil` 처리)
2. **Best-Effort PTY Push**:
   - `pushed := pushRejectPrompt(ctx, c.sessMgr, senderSess, *updated)`
   - `pushed && c.sessMgr != nil && senderSess != nil`이면 `_, _ = c.sessMgr.SetActivity(senderSess.ID, session.ActivityWorking, "wakeup")` 호출.
3. **반환**:
   - `RejectResult{Item: *updated, SessionID: senderSessionID, Pushed: pushed}` 반환.

#### 4) 반려 Wakeup 프롬프트 빌더 및 Push (`internal/hub/handoff/pusher.go` — DEV 구현)
기존 `resolveLiveControlSocket`, `marshalPromptPayload`, `sendPromptOverSocket` 헬퍼를 재사용한다.

```go
func pushRejectPrompt(
	ctx context.Context,
	sessMgr *session.Manager,
	senderSess *session.Session,
	item HandoffItem,
) bool
```

- `buildRejectPrompt(item HandoffItem) string`:
  - `Summary`는 `sanitizeTerminalPrompt` 처리.
  - `RejectReason`이 비어있지 않으면 `sanitizeDirectiveInline` + `truncateRunes(..., 200)` 적용 후 `[REJECT REASON: "..."]` 절 추가.
  - 출력 포맷:
    ```text
    [GUARD HANDOFF REJECTED <id> | Thread: <rootID>] <FromLabel> -> <ToLabel>: <Summary>. [REJECT REASON: "<reason>"] `guard handoff show <id>`를 확인하고 반려 사유를 반영해 보완 후 다시 진행하세요.
    ```
  - 최종 문자열 전체에 `sanitizeTerminalPrompt`를 적용해 터미널 제어 시퀀스 인젝션을 차단한다.

---

### 3.2 CLI 및 TUI 어댑터 (`cmd/guard/`, `internal/adapters/tui/`)

1. **`cmd/guard/handoff.go` (DEV 구현)**:
   - `runHandoffReject`: `res, err := coord.Reject(...)` 수신 후 출력 보강:
     - `res.Pushed`: `Handoff rejected: <id> -> notified session <shortID> [Pushed]`
     - `!res.Pushed && res.SessionID != ""`: `Handoff rejected: <id> (sender session <shortID> push unavailable)`
     - `res.SessionID == ""`: `Handoff rejected: <id>` (기존 출력 호환 유지)
   - `runHandoffShow`: `it.RejectReason != ""`일 때 `Reject:  %s\n` 출력 추가 (`Approve:` 출력과 대칭).
2. **`internal/adapters/tui/update.go` (DEV 구현)**:
   - `rejectActiveHandoff()`에서 `_, err = m.coord.Reject(...)` 시그니처 호환 확인 및 유지.

---

### 3.3 Web 백엔드 (`internal/adapters/web/`)

#### 1) Web API 계약 (`internal/adapters/web/contract/` — PLAN 소유)
- `contract/schema/thread.go`:
  ```go
  // RejectMessageResponse is the response for POST /api/messages/{id}/reject.
  type RejectMessageResponse struct {
  	Message    Message `json:"message"`
  	SessionID  string  `json:"session_id,omitempty"`
  	Pushed     bool    `json:"pushed"`
  	PushReason string  `json:"push_reason,omitempty"`
  }
  ```
- `contract/storage.go`:
  - `Reject(ctx context.Context, id, reason, actor string) (schema.RejectMessageResponse, error)`
- `contract/service.go`:
  - `RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.RejectMessageResponse, error)`

#### 2) Web 백엔드 구현 (`internal/adapters/web/` — DEV 구현)
- `server.go`: `lazyCoordinator.Reject` 반환 타입을 `(handoff.RejectResult, error)`로 변경.
- `internal/storage/handoff_repo.go`:
  - `Reject()`에서 `handoff.RejectResult` → `schema.RejectMessageResponse` 매핑.
  - `deriveRejectPushReason(res handoff.RejectResult) string`:
    - `res.Pushed` → `""`
    - `strings.TrimSpace(res.SessionID) == ""` → `"no_active_session"`
    - 그 외 → `"socket_unavailable_or_failed"`
- `internal/service/thread_service.go`:
  - `RejectMessage()`에서 `s.notify()` 후 `!res.Pushed && s.events != nil`이면 `SystemLogInfo` 이벤트 발행 (`Title: "반려 완료 (실시간 Push 미전달)"`, `ApproveMessage`와 동일 패턴).
- `internal/api/thread_handler.go`:
  - `handleRejectMessage`는 반환값 `resp`를 그대로 JSON 직렬화하므로 타입 추론으로 자동 반영 (필요 시 확인).

---

### 3.4 Web 프론트엔드 (`web/src/`)

#### 1) 프론트엔드 계약 (`web/src/contract/` — PLAN 소유)
- `web/src/contract/schema.ts`:
  ```ts
  export interface RejectMessageResponse {
    message: Message;
    session_id?: string;
    pushed: boolean;
    push_reason?: string;
  }
  ```
- `web/src/contract/api.ts`:
  - `rejectMessage(id: string, req: RejectMessageRequest): Promise<RejectMessageResponse>;`
- `web/src/contract/store.ts`:
  - `rejectMessage(id: string, req: RejectMessageRequest): Promise<RejectMessageResponse>;`

#### 2) 프론트엔드 구현 (`web/src/` — DEV 구현)
- `web/src/api/guardApi.ts`: `http.post<RejectMessageResponse>(...)` 반환.
- `web/src/stores/useThreadStore.ts`: `runAction(id, () => api.rejectMessage(id, req), (res) => res.message.root_id)`.
- `web/src/App.vue`: `handleSubmitReject`에서 `res.pushed` 여부에 따라 토스트 분기 (`handleApprove`와 동일 UX):
  - `res.pushed === true`: `logger?.success('action', '반려 및 발신 세션 Push 전달 완료', ...)`
  - `res.pushed === false`: `logger?.info('action', '반려 완료 (발신 세션 Push 미전달)', ...)`

---

## 4. 불변식 및 엣지 케이스

| 항목 | 보장 규칙 |
| :--- | :--- |
| **Best-Effort Push** | 발신 세션 부재, 프로세스 종료, 소켓 다이얼/타임아웃(2s) 실패 시에도 `Reject()`는 에러를 반환하지 않으며 DB(`rejected`)와 보드(`REJECTED`) 상태는 유지된다. |
| **Cross-Workspace 격리 (AG-7)** | `From.SessionID`가 다른 워크스페이스 소속 세션인 경우 절대 Push하지 않으며 타 세션 폴백도 수행하지 않는다. |
| **발신 세션 재시작 복구** | `From.SessionID`가 동일 워크스페이스였으나 종료된 경우, 동일 워크스페이스의 `From.Mode` 활성 세션으로 폴백해 반려 알림을 전달한다. |
| **비에이전트 발신** | `From.SessionID == ""`이고 `From.Mode`가 비어있거나 `"user"` / `"all"`인 경우 폴백 탐색 없이 `Pushed: false`, `PushReason: "no_active_session"`을 반환한다. |
| **터미널 인젝션 방지** | `RejectReason`과 `Summary`의 ASCII 제어문자(`\r`, `\n`, `0x00-0x1f`, `0x7f`)를 공백 치환하고 `RejectReason`은 최대 200자로 트렁케이션한다. |
| **Inbox / Scope Lock 무영향** | 반려 티켓은 `StatusRejected`이므로 `Coordinator.Inbox` 목록과 `SyncSessionScope` 스코프 락에 영향을 주지 않는다. |

---

## 5. 실행 로드맵 (PLAN → DEV → TEST → REVIEW)

### Phase 1: PLAN (계약 동결)
- 수정 대상 (PLAN 소유):
  - `internal/hub/handoff/model.go` (`RejectResult`)
  - `internal/hub/handoff/contract.go` (`Coordinator.Reject`)
  - `internal/adapters/web/contract/schema/thread.go` (`RejectMessageResponse`)
  - `internal/adapters/web/contract/storage.go`, `service.go`
  - `web/src/contract/schema.ts`, `api.ts`, `store.ts`
- 완료 조건: 계약 파일 반영 후 `DEV` 모드로 구현 핸드오프 발행.

### Phase 2: DEV (구현 및 정적 검증)
- 수정 대상:
  - `internal/hub/handoff/coordinator.go`, `internal/hub/handoff/pusher.go`
  - `cmd/guard/handoff.go`, `internal/adapters/tui/update.go`
  - `internal/adapters/web/server.go`, `internal/storage/handoff_repo.go`, `internal/service/thread_service.go`
  - `web/src/api/guardApi.ts`, `web/src/stores/useThreadStore.ts`, `web/src/App.vue`
- 검증: `make gate-fast`, `make build-web-full`, `make contract-check-frontend` 통과 후 `TEST` 모드로 핸드오프 발행.

### Phase 3: TEST (단위·통합·계약 테스트)
- 테스트 케이스:
  1. **Hub 단위/블랙박스 (`internal/hub/handoff/`)**:
     - 살아있는 발신 세션(`From.SessionID`) PTY 소켓으로 반려 프롬프트(`GUARD HANDOFF REJECTED`, `RejectReason`) 정상 수신 및 `Pushed == true`, 세션 Activity `working` 전이 확인
     - `From.SessionID` 종료 시 동일 워크스페이스 `From.Mode` 활성 세션으로 폴백 Push 확인
     - `From.SessionID`가 타 워크스페이스 세션일 때 Push 차단 및 `Pushed == false` 확인
     - 발신 세션 없음/소켓 실패 시 `Reject()` 성공 및 `Pushed == false` 확인
     - `RejectReason`에 개행/ANSI 제어문자 포함 시 sanitize 및 200자 트렁케이션 확인
  2. **CLI (`cmd/guard/handoff_test.go`)**:
     - `guard handoff show <id>`에 `Reject: <reason>` 출력 확인
     - `guard handoff reject` 출력 및 JSON 응답 확인
  3. **Web Backend (`internal/adapters/web/api_contract_test.go`)**:
     - `POST /api/messages/{id}/reject` 응답이 `RejectMessageResponse` 스키마(`message`, `session_id`, `pushed`, `push_reason`) 준수 확인
     - Push 미전달 시 `system_log` SSE 이벤트 발행 확인
  4. **Web Frontend (`web/src/**/*.test.ts`)**:
     - `useThreadStore.rejectMessage`가 `RejectMessageResponse` 반환 및 스레드 갱신 확인
- 검증: `go test -race ./...`, `make review-web`.

### Phase 4: REVIEW
- 최종 코드/계약/회귀 리뷰 및 `make install` 안내.
