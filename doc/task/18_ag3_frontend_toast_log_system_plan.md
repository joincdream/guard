# [AG-3] guard-web 백엔드·프론트엔드 계약 표준화 및 중앙 로그·토스트 시스템 구축 계획서

- **Jira 티켓**: `AG-3` (`https://joincdream.atlassian.net/browse/AG-3`)
- **작성일**: 2026-12-05
- **선행 참조 문서**:
  - [16_ag1_reactive_wakeup_plan.md](./16_ag1_reactive_wakeup_plan.md) (`ApproveResult.Pushed` 도입)
  - [17_ag4_session_activity_tracking_plan.md](./17_ag4_session_activity_tracking_plan.md) (실시간 세션 활동 상태)
- **계약 방식**: 단일 코드베이스(`embed` 배포) 특성을 유지하여 별도 OpenAPI 코드젠 없이 **Go 계약(`internal/adapters/web/contract/schema/*.go`) ↔ TS 계약(`web/src/contract/*.ts`) 1:1 정본 미러링 + 자동 동기화 검증 테스트**로 표준화한다.
- **목적**:
  1. 백엔드·프론트엔드 간 **에러 코드 Enum, 요청 추적 ID(`request_id`), 승인 Push 진단(`pushed`/`push_reason`), SSE 시스템 로그(`system_log`)** 계약을 표준화한다.
  2. 프론트엔드 전반(HTTP/SSE/Store/UI)을 관통하는 **중앙 로그 코어(`FrontendLogger`) + 멀티 Sink(RingBuffer / Toast / Console)** 아키텍처를 구축한다.

---

## 1. 아키텍처 개요

### 1.1 종단간 로그·진단 데이터 흐름

```mermaid
flowchart LR
    subgraph Backend["guard-web Backend (Go)"]
        ReqID["X-Request-Id Middleware"]
        ErrStd["Standard ErrorResponse (code, message, request_id, details)"]
        ApproveAPI["POST /api/messages/:id/approve (pushed, push_reason)"]
        Broker["EventBroker -> SSE system_log"]
    end

    subgraph Core["Central Frontend Log Core (Pure TS: web/src/logging/)"]
        Mapper["errorMapper.ts (ErrorCode Enum -> Message/Level/Toast Policy)"]
        Logger["FrontendLogger (표준 LogEntry 생성 · Sink 팬아웃 · 예외 격리)"]
    end

    subgraph Sinks["출력 루트 (Sinks)"]
        RingSink["RingBuffer Sink (최대 200건 + unreadAlertCount)"]
        ToastSink["Toast Sink (정책 필터 + 최대 4건 + 타이머 + dedupe)"]
        ConsoleSink["Console Sink (개발 환경 console.* 출력)"]
    end

    subgraph UI["guard-web UI (Vue 3 + Pinia)"]
        LogStore["useLogStore"]
        TopBar["AppShell.vue (로그 토글 + 미확인 경고/오류 배지)"]
        ToastUI["ToastContainer.vue (우측 하단 비차단 스택)"]
        LogDrawer["EventLogDrawer.vue (레벨/카테고리 필터 + 초기화 + request_id 표시)"]
    end

    ReqID --> ErrStd
    ErrStd -->|"httpClient.ts"| Mapper
    Mapper --> Logger
    ApproveAPI -->|"App.vue"| Logger
    Broker -->|"sseClient.ts / useEventSync.ts"| Logger

    Logger --> RingSink
    Logger --> ToastSink
    Logger --> ConsoleSink

    RingSink --> LogStore
    ToastSink --> LogStore
    LogStore --> TopBar
    LogStore --> ToastUI
    LogStore --> LogDrawer
```

---

## 2. 표준화 계약 명세 (PLAN 소유 — DEV 수정 금지)

### 2.1 Go 백엔드 계약 (`internal/adapters/web/contract/schema/`)

1. **`common.go` — `ErrorCode` Enum 및 `ErrorDetail` 확장**
```go
const RequestIDHeader = "X-Request-Id"

// AllErrorCodes returns the canonical list of machine-readable API error codes
// used for Go <-> TS contract synchronization tests.
func AllErrorCodes() []ErrorCode {
	return []ErrorCode{
		ErrCodeInvalidInput,
		ErrCodeForbiddenOrigin,
		ErrCodePathOutsideWorkspace,
		ErrCodeNotFound,
		ErrCodeInvalidTransition,
		ErrCodeFileTooLarge,
		ErrCodeInternal,
	}
}

type ErrorDetail struct {
	Code      ErrorCode      `json:"code"`
	Message   string         `json:"message"`
	RequestID string         `json:"request_id,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
}
```

2. **`thread.go` — `ApproveMessageResponse` 확장**
```go
type ApproveMessageResponse struct {
	Message     Message `json:"message"`
	SessionID   string  `json:"session_id,omitempty"`
	ScopeLocked bool    `json:"scope_locked"`
	Buffered    bool    `json:"buffered"`
	Pushed      bool    `json:"pushed"`
	PushReason  string  `json:"push_reason,omitempty"`
}
```

3. **`event.go` — SSE `system_log` 이벤트 계약 및 `AllSSEEventTypes()` 추가**
```go
const (
	SSEEventSnapshot         SSEEventType = "snapshot"
	SSEEventHandoffsUpdated  SSEEventType = "handoffs_updated"
	SSEEventApprovalRequired SSEEventType = "approval_required"
	SSEEventSessionsUpdated  SSEEventType = "sessions_updated"
	SSEEventSystemLog        SSEEventType = "system_log"
)

// AllSSEEventTypes returns the canonical list of SSE event types
// used for Go <-> TS contract synchronization tests.
func AllSSEEventTypes() []SSEEventType {
	return []SSEEventType{
		SSEEventSnapshot,
		SSEEventHandoffsUpdated,
		SSEEventApprovalRequired,
		SSEEventSessionsUpdated,
		SSEEventSystemLog,
	}
}

type SystemLogLevel string

const (
	SystemLogDebug   SystemLogLevel = "debug"
	SystemLogInfo    SystemLogLevel = "info"
	SystemLogWarning SystemLogLevel = "warning"
	SystemLogError   SystemLogLevel = "error"
)

type SystemLogCategory string

const (
	SystemLogCategoryHandoff SystemLogCategory = "handoff"
	SystemLogCategorySession SystemLogCategory = "session"
	SystemLogCategorySSE     SystemLogCategory = "sse"
	SystemLogCategorySystem  SystemLogCategory = "system"
)

type SystemLogEventData struct {
	Level     SystemLogLevel    `json:"level"`
	Category  SystemLogCategory `json:"category"`
	Code      ErrorCode         `json:"code,omitempty"`
	Title     string            `json:"title"`
	Detail    string            `json:"detail,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
	Meta      map[string]any    `json:"meta,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}
```

4. **`internal/adapters/web/contract/middleware.go` — `MiddlewareSet.RequestID` 및 컨텍스트 헬퍼 계약 추가 (High-1 반영)**
```go
type MiddlewareSet struct {
	RequestID   Middleware
	Recover     Middleware
	Logging     Middleware
	OriginCheck Middleware
}

// WithRequestID attaches a validated request ID to ctx.
func WithRequestID(ctx context.Context, requestID string) context.Context

// RequestIDFromContext returns the request ID stored in ctx, or "" if absent.
func RequestIDFromContext(ctx context.Context) string
```
- `internal/middleware`는 `contract_check_test.go` AST 검사상 `NewMiddlewareSet` 외 exported 심볼이 금지되므로, `WithRequestID`/`RequestIDFromContext`는 반드시 PLAN 소유 `contract/middleware.go`에 둔다.
- `api/router.go`는 최외곽 순서 `RequestID -> Recover -> Logging -> OriginCheck`로 체이닝하여 403(`origin.go`)·500(`recover.go`)·API 에러(`api/response.go`) 모두에 `request_id`가 일관되게 주입되도록 한다.

5. **`internal/adapters/web/contract/service.go` — `EventBroker.PublishSystemLog` 추가**
```go
type EventBroker interface {
	Start(ctx context.Context)
	Subscribe() (<-chan schema.SSEEvent, func())
	Snapshot(ctx context.Context) schema.SnapshotEventData
	Notify()
	PublishSystemLog(data schema.SystemLogEventData)
}
```

### 2.1.1 설계 경계 및 불변 규칙 (보안·중복 방지·스팸 억제·데이터 출처)
1. **`ApproveMessageResponse.PushReason` 데이터 출처 (Hub 계약 비변경)**:
   - `internal/hub/handoff/model.go`의 `ApproveResult`는 AG-1 계약을 유지하고 수정하지 않는다.
   - 웹 어댑터(`handoff_repo.go`)에서 `ApproveResult` 상태 조합으로 결정론적 사유 코드를 파생한다:
     - `Pushed == true` → `""`
     - `Buffered == true` → `"offline_buffered"`
     - `SessionID == ""` → `"no_active_session"`
     - 그 외(`Pushed == false && SessionID != ""`) → `"socket_unavailable_or_failed"`
2. **에러 토스트 중복 발행 방지 규약 (`httpClient` vs `App.vue`)**:
   - `httpClient.ts`는 모든 HTTP 4xx/5xx 및 네트워크 실패를 `category: 'api'`, `level: 'error'`, **`toast: false`**(로그 전용, `code`/`requestId`/`details` 기록)로만 발행한다.
   - 사용자 대면 토스트(`toast: true`)는 `App.vue` 액션 핸들러(또는 백그라운드 초기 fetch 실패)가 `errorMapper.ts`를 통해 발행하며, `requestId`가 있으면 `dedupeKey: \`api:${requestId}\``를 지정해 동일 요청에 대한 중복 토스트를 원천 차단한다.
3. **`X-Request-Id` 검증 및 생성 규칙**:
   - 수신된 `X-Request-Id` 헤더는 `^[A-Za-z0-9._-]{1,64}$` 패턴을 만족할 때만 채택한다(헤더·로그 인젝션 차단).
   - 미수신이거나 패턴 불일치 시 `crypto/rand` 기반 `req-<16hex>` ID를 새로 생성해 `context.Context`와 응답 헤더 `X-Request-Id`에 설정한다.
4. **`PublishSystemLog` 실제 호출 지점, 스팸 억제(Medium-2) 및 민감정보 경계**:
   - 백엔드 3개 진단 지점에서 실제 호출하되, 스팸·중복 발행을 방지한다:
     - `event_broker.go`: 500ms 폴링 중 동일 오류 연속 발생 시 상태 전이(edge-triggered) 1회 발행 또는 최소 30초 쿨다운 적용 (`warning`, `sse`).
     - `thread_service.go`: `ApproveMessage`에서 `!Pushed && !Buffered` 폴백 발생 시 발행 (`info`, `handoff`). 프론트엔드 `useEventSync.ts`는 `system_log`의 `info`/`debug` 레벨을 토스트 비표시(기본 정책: `warning`/`error`만 토스트)로 처리하여 `App.vue`의 액션 토스트와 중복되지 않게 한다.
     - `session_service.go`: `GetSessionPolicy` 읽기 경로에서 `(workspace, warnings digest)` 기준 중복 억제(워크스페이스당 경고 집합이 변경된 최초 1회만 발행, `warning`, `session`).
   - `ErrorDetail.Details` 및 `SystemLogEventData.Meta`에는 스택트레이스·환경변수·자격증명 등 민감정보를 금지하고 화이트리스트 진단 키(`message_id`, `session_id`, `push_reason`, `warning_count` 등)만 직렬화한다.
5. **백엔드 `SystemLogCategory` ↔ 프론트엔드 `LogCategory` 매핑**:
   - 프론트엔드 `LogCategory`는 `'action' | 'api' | 'sse' | 'backend' | 'system'` 5종으로 정의한다.
   - `useEventSync.ts`는 SSE `system_log` 수신 시 `category: 'backend'`로 정규화해 중앙 로거에 전달하고, 백엔드 원본 카테고리는 `meta.backend_category`에 보존한다.

### 2.2 TypeScript 프론트엔드 계약 (`web/src/contract/`)

1. **`schema.ts` — Go 계약 1:1 미러링**
```ts
export const ERROR_CODES = [
  'INVALID_INPUT',
  'FORBIDDEN_ORIGIN',
  'PATH_OUTSIDE_WORKSPACE',
  'NOT_FOUND',
  'INVALID_TRANSITION',
  'FILE_TOO_LARGE',
  'INTERNAL_ERROR',
] as const;

export type ErrorCode = (typeof ERROR_CODES)[number];

export interface ErrorDetail {
  code: ErrorCode;
  message: string;
  request_id?: string;
  details?: Record<string, unknown>;
}

export interface ApproveMessageResponse {
  message: Message;
  session_id?: string;
  scope_locked: boolean;
  buffered: boolean;
  pushed: boolean;
  push_reason?: string;
}

export const SSE_EVENT_TYPES = [
  'snapshot',
  'handoffs_updated',
  'approval_required',
  'sessions_updated',
  'system_log',
] as const;

export type SSEEventType = (typeof SSE_EVENT_TYPES)[number];

export type SystemLogLevel = 'debug' | 'info' | 'warning' | 'error';

export type SystemLogCategory = 'handoff' | 'session' | 'sse' | 'system';

export interface SystemLogEventData {
  level: SystemLogLevel;
  category: SystemLogCategory;
  code?: ErrorCode;
  title: string;
  detail?: string;
  request_id?: string;
  meta?: Record<string, unknown>;
  timestamp: string;
}
```

2. **`api.ts` — `ApiErrorShape` 및 `EventStreamHandlers` 확장 (High-2 반영)**
```ts
export interface ApiErrorShape {
  readonly status: number;
  readonly code: ErrorCode;
  readonly message: string;
  readonly requestId?: string;
  readonly details?: Record<string, unknown>;
}

export interface EventStreamHandlers {
  onStateChange?: (state: SSEConnectionState) => void;
  onSnapshot?: (data: SnapshotEventData) => void;
  onHandoffsUpdated?: (data: HandoffsUpdatedEventData) => void;
  onApprovalRequired?: (data: ApprovalRequiredEventData) => void;
  onSessionsUpdated?: (data: SessionsUpdatedEventData) => void;
  onSystemLog?: (data: SystemLogEventData) => void;
}
```
- **`NETWORK_ERROR` 코드 경계 규약**: `ApiErrorShape.code`는 백엔드 `ErrorCode` 7종과 1:1 정합을 유지한다. `fetch` 예외 등 네트워크 단절 시 `httpClient.ts`는 기존대로 `status: 0, code: 'INTERNAL_ERROR'`의 `ApiError`를 던지며, `errorMapper.ts`가 `err.status === 0`을 판별해 로그 코드 `'NETWORK_ERROR'`로 분류한다.

3. **`logging.ts` (신설, PLAN 소유) — 프레임워크 비의존 중앙 로거 계약**
```ts
import type { ErrorCode } from './schema';

export type LogLevel = 'debug' | 'info' | 'success' | 'warning' | 'error';
export type LogCategory = 'action' | 'api' | 'sse' | 'backend' | 'system';
export type LogLevelFilter = 'all' | LogLevel;
export type LogCategoryFilter = 'all' | LogCategory;

export interface LogEventInput {
  level: LogLevel;
  category: LogCategory;
  title: string;
  detail?: string;
  code?: ErrorCode | 'NETWORK_ERROR' | 'UNKNOWN_ERROR';
  requestId?: string;
  meta?: Record<string, unknown>;
  /** true: 항상 토스트 출력, false: 로그 전용, undefined: Sink 기본 정책(warning/error 출력) */
  toast?: boolean;
  dedupeKey?: string;
  durationMs?: number;
}

export interface LogEntry {
  id: string;
  level: LogLevel;
  category: LogCategory;
  title: string;
  detail?: string;
  code?: ErrorCode | 'NETWORK_ERROR' | 'UNKNOWN_ERROR';
  requestId?: string;
  meta?: Record<string, unknown>;
  toast?: boolean;
  dedupeKey?: string;
  durationMs?: number;
  timestamp: string;
}

export interface LogSink {
  readonly name: string;
  handle(entry: LogEntry): void;
  dispose?(): void;
}

export interface FrontendLogger {
  log(input: LogEventInput): LogEntry;
  debug(category: LogCategory, title: string, opts?: Omit<LogEventInput, 'level' | 'category' | 'title'>): LogEntry;
  info(category: LogCategory, title: string, opts?: Omit<LogEventInput, 'level' | 'category' | 'title'>): LogEntry;
  success(category: LogCategory, title: string, opts?: Omit<LogEventInput, 'level' | 'category' | 'title'>): LogEntry;
  warn(category: LogCategory, title: string, opts?: Omit<LogEventInput, 'level' | 'category' | 'title'>): LogEntry;
  error(category: LogCategory, title: string, opts?: Omit<LogEventInput, 'level' | 'category' | 'title'>): LogEntry;
  addSink(sink: LogSink): () => void;
  dispose(): void;
}
```

4. **`store.ts` & `components.ts` 확장**
- `StoreDependencies`: `logger?: FrontendLogger` 추가.
- `LogStoreContract`: `logs`, `toasts`, `drawerOpen`, `levelFilter`, `categoryFilter`, `unreadAlertCount`, `filteredLogs`, `attachToLogger(logger)`(기존 구독 자동 해제 멱등성 보장), `dismissToast`, `clearToasts`, `clearLogs`, `setLevelFilter`, `setCategoryFilter`, `openDrawer`, `closeDrawer`, `toggleDrawer`.
- `ToastContainerProps/Emits`, `EventLogDrawerProps/Emits`, `AppShellProps/Emits`(`overview`, `connectionState`, `notificationPermission`, `logCount?`, `unreadAlertCount?`, `requestNotification`, `toggleLogDrawer`)를 `components.ts`에 정의하고 `AppShell.vue`도 계약 타입을 import해 사용한다.

---

## 3. 단계적 개발 계획 (Phase 0 → Phase 5)

각 단계는 이전 단계의 게이트를 통과한 뒤 다음 단계로 진행한다.

### Phase 0: Go ↔ TS 계약 표준화 (`PLAN` 모드)
- **목표**: 백엔드/프론트엔드 간 에러 Enum, `request_id` 미들웨어·컨텍스트 헬퍼, `pushed`/`push_reason`, SSE `system_log`, 중앙 로거/스토어/컴포넌트 계약을 단일 정본으로 확정한다.
- **대상 파일**:
  - `internal/adapters/web/contract/schema/common.go`, `thread.go`, `event.go`
  - `internal/adapters/web/contract/middleware.go` (`MiddlewareSet.RequestID`, `WithRequestID`, `RequestIDFromContext`)
  - `internal/adapters/web/contract/service.go` (`EventBroker.PublishSystemLog`)
  - `internal/adapters/web/contract_check_test.go` (컴파일 타임 계약 락 확인)
  - `web/src/contract/schema.ts`, `api.ts`, `logging.ts`(신설), `store.ts`, `components.ts`
- **완료 게이트**: `make contract-check-web`(Phase 1 구현 전 `EventBroker` 메서드 미구현 컴파일 확인 포함), `make contract-check-frontend`

### Phase 1: 백엔드 표준화 구현 (`DEV` 모드)
- **목표**: 모든 API·미들웨어 응답에 `X-Request-Id`와 표준 `ErrorDetail`을 보장하고, 승인 Push 결과 및 SSE `system_log`를 발행한다.
- **작업 내용**:
  1. `internal/adapters/web/internal/middleware/`: `RequestID` 미들웨어 구현(`^[A-Za-z0-9._-]{1,64}$` 검증 및 `req-<16hex>` 생성 → `contract.WithRequestID` 주입 → `X-Request-Id` 응답 헤더 설정). `middleware/logging.go`의 `writeJSONError`도 `contract.RequestIDFromContext(r.Context())`를 `ErrorDetail.RequestID`에 채워 `origin.go`(403)·`recover.go`(500) 응답까지 일관화한다.
  2. `internal/adapters/web/internal/api/router.go` & `response.go`: 최외곽 미들웨어 체인을 `RequestID -> Recover -> Logging -> OriginCheck` 순으로 연결하고, `writeError`/`writeDomainError`가 `ctx`/`*http.Request`에서 `contract.RequestIDFromContext`를 읽어 `ErrorDetail.RequestID`에 자동 주입한다.
  3. `internal/adapters/web/internal/storage/handoff_repo.go` & `service/thread_service.go`: `ApproveResult.Pushed` → `ApproveMessageResponse.Pushed` 및 결정론적 `PushReason` 매핑. `!Pushed && !Buffered` 시 `PublishSystemLog(info, handoff)` 발행.
  4. `internal/adapters/web/internal/service/event_broker.go` & `session_service.go`: `PublishSystemLog` 구현, 500ms 폴링 오류 시 edge-triggered/30s 쿨다운 억제 발행, `GetSessionPolicy` 경고 `(workspace, warnings digest)` 중복 억제 발행.
- **완료 게이트**: `make contract-check-web`, `make gate-fast`, `go build ./cmd/guard-web`

### Phase 2: 프론트엔드 중앙 로깅 코어 & Sink 구축 (`DEV` 모드)
- **목표**: 프레임워크 비의존 중앙 로거와 3개 출력 Sink, 표준 `ErrorCode` 매핑 테이블 및 부트스트랩 DI 배선을 구축한다.
- **작업 내용**:
  1. `web/src/logging/logger.ts`: `createFrontendLogger()` 구현(표준 `LogEntry` 생성, 멀티 Sink 팬아웃, Sink 예외 격리, `dispose`).
  2. `web/src/logging/sinks/consoleSink.ts`: 개발 환경 전용 콘솔 Sink 구현.
  3. `web/src/logging/sinks/toastPolicy.ts`: 토스트 라우팅 정책 및 레벨별 기본 지속시간(`info`/`success` 4s, `warning` 6s, `error` 8s, `0` 수동).
  4. `web/src/logging/errorMapper.ts`: 표준 `ErrorCode` 7종 + `status === 0` → `'NETWORK_ERROR'` + `'UNKNOWN_ERROR'` → 사용자 메시지·레벨·토스트 정책 매핑 테이블 구현.
  5. `web/src/stores/useLogStore.ts` & `registry.ts`: RingBuffer Sink(최대 200건 + `unreadAlertCount`) 및 Toast Sink(최대 4건, `dedupeKey` 갱신, `clearTimeout` 정리) 부착. `attachToLogger(logger)` 재호출 시 기존 Sink 구독을 해제하는 멱등성 보장.
  6. `web/src/main.ts` 부트스트랩 DI 배선 순서(Medium-3 반영):
     `logger = createFrontendLogger()` → (DEV 환경) `logger.addSink(createConsoleSink())` → `api = createGuardApi({ logger })` → `setStoreDependencies({ api, events, logger })` → `app.use(pinia)` 직후 `useLogStore().attachToLogger(logger)` → `app.mount('#app')` (초기 `fetchOverview`/`fetchThreads` 이전에 Sink 부착 보장).
- **완료 게이트**: `make lint-frontend`, `make contract-check-frontend`

### Phase 3: API/SSE/액션 연동 및 UI 컴포넌트 구현 (`DEV` 모드)
- **목표**: 모든 프론트엔드 계층의 이벤트를 중앙 로거로 연결하고, 토스트와 로그 드로어 UI를 완성한다.
- **작업 내용**:
  1. `web/src/api/httpClient.ts` & `guardApi.ts`: 선택적 `{ logger }` DI 수용. `ApiError`에 `code`, `requestId`(`ErrorDetail.request_id` 또는 `X-Request-Id` 헤더), `details` 보존 및 실패 시 `errorMapper` 경유 중앙 로거에 `category: 'api'`, `toast: false`로 발행.
  2. `web/src/api/sseClient.ts` & `web/src/stores/useEventSync.ts`: `system_log` 이벤트 수신 → `category: 'backend'`(`meta.backend_category` 보존)로 중앙 로거 전달(기본 토스트 정책 적용: `warning`/`error`만 토스트, `info`/`debug`는 로그 전용). SSE 연결 끊김/재연결/`approval_required` 로깅.
  3. `web/src/App.vue`:
     - `approve`: `pushed=true` → `success`, `buffered=true` → `warning`, `pushed=false` → `info`(`push_reason` 포함) 로깅.
     - `reject`, `send`, `closeThread`, `reopenThread`, `deleteThread`, `deleteMessage`, `resetViolations` 성공/실패(`dedupeKey: api:${requestId}`) 로깅.
  4. `web/src/components/ui/ToastContainer.vue`, `EventLogDrawer.vue`, `web/src/components/layout/AppShell.vue`:
     - `web/src/styles/tokens.css` 시맨틱 토큰(`status-active`/`wait`/`blocked`/`info`/`idle`) 및 Tailwind 표준 유틸리티(`w-96`, `max-w-sm`, `z-50` 등)만 사용 (`w-[...]`, `z-[...]` 등 임의 대괄호 값, `<style>` 블록, 인라인 `style=` 금지 — `contract-check.mjs` 준수).
     - `AppShell.vue`는 `AppShellProps`/`AppShellEmits` 계약 타입을 import해 사용.
  5. `make build-web-full`로 SPA 정적 번들 갱신.
- **완료 게이트**: `make lint-frontend`, `make contract-check-frontend`, `make build-web-full`

### Phase 4: 계약 동기화 및 단위/통합 테스트 (`TEST` 모드)
- **목표**: Go↔TS 계약 불일치를 자동 차단하고 백엔드·로거 코어·Sink·UI 통합 시나리오를 검증한다.
- **작업 내용**:
  1. **Go↔TS 계약 동기화 테스트**: `AllErrorCodes()`와 `web/src/contract/schema.ts`의 `ERROR_CODES`, `SSEEventType`이 1:1 일치하는지 검증.
  2. **Backend 테스트** (`internal/adapters/web/internal/service/service_test.go`, `httpapi` 테스트): `X-Request-Id` / `ErrorDetail.request_id` 주입, `ApproveMessage` `pushed`/`push_reason` 매핑, `PublishSystemLog` SSE 전달 검증.
  3. **Frontend Core/Store 테스트**: `logger.test.ts`(팬아웃/예외 격리), `errorMapper.test.ts`(전 `ErrorCode` 매핑), `useLogStore.test.ts`(200건 링 버퍼, 4건 토스트 상한, 타이머 정리, `dedupeKey`, 필터, `unreadAlertCount`).
  4. **Frontend UI 통합 테스트** (`web/src/components/ag3_toast_log.test.ts`): 승인 3분기 토스트, API 오류 `request_id` 노출, SSE `system_log`/재연결 알림, `EventLogDrawer` 열기/레벨·카테고리 필터/초기화.
- **완료 게이트**: `go test -race ./internal/adapters/web/...`, `make test-frontend`

### Phase 5: 최종 리뷰 및 품질 게이트 (`REVIEW` 모드)
- **목표**: 아키텍처·계약·보안·메모리 누수·접근성·디자인 토큰 최종 검증 및 리뷰 리포트 작성.
- **검토 항목**:
  - Go↔TS 계약 정합성 및 Shadow Contract 0건
  - `clearTimeout` / `unsubscribe` 누수 여부
  - `role="status"` / `role="alert"` / `aria-live` 접근성
  - `make review-web`, `make gate-fast` 전체 통과
- **산출물**: `doc/review/ag3_frontend_toast_log_final_review.md`

---

## 4. 최종 완료 기준 (Acceptance Criteria)

- [x] 모든 백엔드 API 에러 응답에 `code`, `message`, `request_id`(+ `X-Request-Id` 헤더)가 표준화되어 반환되고, Go↔TS `ErrorCode` Enum 일치 테스트가 통과한다.
- [x] `POST /api/messages/{id}/approve` 응답에 `pushed`(및 필요 시 `push_reason`)가 포함되고, `guard-web` 승인 시 상태별 토스트(`pushed: true` / `buffered: true` / `pushed: false`)가 표시된다.
- [x] SSE `system_log` 이벤트가 백엔드에서 프론트엔드 중앙 로거로 전달되어 `EventLogDrawer` 및 토스트 정책에 따라 출력된다.
- [x] `web/src/logging/logger.ts`가 프레임워크 비의존 순수 TS 코어로 동작하며 RingBuffer / Toast / Console 3개 Sink로 안전하게 팬아웃한다.
- [x] `EventLogDrawer`에서 레벨(`all`/`error`/`warning`/`success`/`info`/`debug`) 및 카테고리(`all`/`action`/`api`/`sse`/`backend`/`system`) 필터링, `request_id` 확인, 로그 초기화가 동작한다.
- [x] `make review-web`, `make test-frontend`, `make build-web-full`, `make gate-fast` 모두 통과한다.
