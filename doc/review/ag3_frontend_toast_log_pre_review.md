# [AG-3] 백엔드·프론트엔드 계약 표준화 및 중앙 로그·토스트 설계 사전 리뷰

- **리뷰 대상**: `doc/task/18_ag3_frontend_toast_log_system_plan.md`
- **핸드오프 티켓**: `hnd-20261205-65283457` (`PLAN(ebf7cd6a) -> REVIEW(f2c68e7f)`)
- **리뷰 일자**: 2026-12-05
- **종합 판정**: **조건부 승인 (High 2건·Medium 3건 보완 후 Phase 0 착수 권고)**

---

## 1. 요약

전반적인 3-Layer 백엔드 확장 방향(Hub `ApproveResult` 비변경, 웹 어댑터 파생 `PushReason`, `X-Request-Id` 인젝션 검증, `httpClient` 로그 전용 + `App.vue` 토스트 분리, 순수 TS `FrontendLogger` + 3-Sink 구조)은 현재 `guard-web` 아키텍처 및 `PLAN↔DEV` 계약 경계와 잘 부합합니다.

다만 실제 코드베이스(`internal/adapters/web/contract/*`, `contract_check_test.go`, `web/src/contract/*`, `web/src/api/*`, `web/scripts/contract-check.mjs`)와 대조한 결과, **Phase 0 계약 확정 전에 반드시 보완해야 할 High 2건**과 **구현·운영 시 노이즈/누락을 유발할 Medium 3건, Low 2건**이 확인되었습니다.

---

## 2. 결함 및 보완 사항

### [High-1] 백엔드 `request_id` 미들웨어·컨텍스트 계약 누락 및 존재하지 않는 패키지 경로

- **계획서 위치**: 3절 Phase 0 (L295-299), Phase 1 (L305-306)
- **근거 코드**:
  - `internal/adapters/web/contract/middleware.go` (L12-16): `MiddlewareSet`은 현재 `Recover`, `Logging`, `OriginCheck`만 보유
  - `internal/adapters/web/contract_check_test.go` (L55-126): `TestWebInternalContractSurface`가 `internal/middleware`에서 `NewMiddlewareSet` 외 **모든 Exported 함수·타입·상수를 금지**
  - `internal/adapters/web/internal/api/router.go` (L37-46), `internal/adapters/web/internal/api/response.go` (L62-77)
  - `internal/adapters/web/internal/middleware/logging.go` (L81-92), `origin.go` (L26-32), `recover.go` (L35-41)
- **문제점**:
  1. Phase 1에 명시된 `internal/adapters/web/internal/httpapi/` 패키지는 존재하지 않습니다. 실제 계층은 `internal/adapters/web/internal/middleware/`와 `internal/adapters/web/internal/api/`입니다.
  2. `middleware` 패키지는 AST 계약 검사상 `RequestIDFromContext` 같은 함수를 export할 수 없습니다. 따라서 `middleware`가 주입한 `request_id`를 `api/response.go` 및 `service/*.go`에서 읽으려면 **컨텍스트 헬퍼(`WithRequestID`, `RequestIDFromContext`)가 반드시 PLAN 소유 `internal/adapters/web/contract/`에 정의**되어야 합니다.
  3. `contract.MiddlewareSet`에 `RequestID Middleware` 필드를 추가하고 `api/router.go`에서 최외곽(`RequestID -> Recover -> Logging -> OriginCheck`)으로 연결해야 합니다. 그렇지 않으면 `middleware/origin.go`(403)와 `middleware/recover.go`(500)가 호출하는 `writeJSONError` 응답에 `request_id`가 누락됩니다.
  4. `api/response.go`의 `writeError(w, status, code, msg)` 및 `writeDomainError(w, err)`는 현재 `ctx`/`*http.Request` 인자가 없으므로, 시그니처에 `ctx context.Context`(또는 `r *http.Request`)를 전달하는 변경이 Phase 1에 명시되어야 합니다.
- **권고 조치**:
  - Phase 0 대상 파일에 `internal/adapters/web/contract/middleware.go`를 추가하고, `MiddlewareSet.RequestID` 필드와 `WithRequestID(ctx, id)` / `RequestIDFromContext(ctx)` 헬퍼 계약을 정의하십시오.
  - Phase 1의 경로를 `internal/adapters/web/internal/middleware/` 및 `internal/adapters/web/internal/api/`로 정정하고, `middleware/logging.go`의 `writeJSONError`에도 `request_id` 주입을 포함하십시오.

---

### [High-2] TS `web/src/contract/api.ts` 확장 명세 누락 및 `NETWORK_ERROR` 코드 경계 모호성

- **계획서 위치**: 2.2절 (L226-286), 3절 Phase 0 (L299), Phase 3 (L324)
- **근거 코드**:
  - `web/src/contract/api.ts` (L26-30, L51-57)
  - `web/src/api/httpClient.ts` (L4-12, L14-37, L73-76)
- **문제점**:
  1. Phase 0 대상 파일에 `web/src/contract/api.ts`가 포함되어 있으나, 2.2절 본문에 구체적인 인터페이스 변경 명세가 빠져 있습니다:
     - `ApiErrorShape`에 `readonly requestId?: string; readonly details?: Record<string, unknown>;` 추가 필요
     - `EventStreamHandlers`에 `onSystemLog?: (data: SystemLogEventData) => void;` 추가 필요
  2. 현재 `httpClient.ts`(L73-76)는 네트워크 단절(`fetch` 예외) 시 `new ApiError(0, 'INTERNAL_ERROR', msg)`를 던지며, `isApiError`는 `KNOWN_ERROR_CODES`(`ErrorCode` 7종)만 허용합니다. 반면 계획서 `logging.ts`(L240)와 Phase 2 `errorMapper.ts`(L317)는 `'NETWORK_ERROR'`를 별도 코드로 다룹니다. `ApiErrorShape.code`를 `ErrorCode`로 유지하고 `errorMapper.ts`가 `err.status === 0`일 때 `'NETWORK_ERROR'`로 매핑할지, 아니면 `ApiErrorShape.code` 자체를 `ErrorCode | 'NETWORK_ERROR'`로 확장할지 Phase 0에서 확정해야 합니다.
- **권고 조치**:
  - 2.2절에 `web/src/contract/api.ts` 변경 스펙(`ApiErrorShape`, `EventStreamHandlers`)을 명시하십시오.
  - `ApiErrorShape.code`는 백엔드 `ErrorCode`와 1:1 정합을 유지하되, `status === 0`인 `ApiError`(또는 `errorMapper.ts` 내부 판별)에서 `'NETWORK_ERROR'`로 분류하는 규약을 명문화하십시오.

---

### [Medium-1] `EventLogDrawer` 카테고리 필터 목록 내부 불일치 (`backend` 누락)

- **계획서 위치**: 2.1.1절 5항 (L168), 2.2절 (L231) vs 4절 최종 완료 기준 (L359)
- **문제점**:
  - 2.1.1절과 2.2절에서는 `LogCategory`를 `'action' | 'api' | 'sse' | 'backend' | 'system'` 5종으로 정의했으나, 4절 완료 기준(L359)에는 `카테고리(all/action/api/sse/system)`로 `backend`가 누락되어 있습니다.
- **권고 조치**:
  - 4절 완료 기준을 `all/action/api/sse/backend/system`으로 일치시키십시오.

---

### [Medium-2] 백엔드 `PublishSystemLog` 3개 호출 지점의 스팸·중복 발행 위험

- **계획서 위치**: 2.1.1절 4항 (L161-165), 3절 Phase 3 (L327)
- **근거 코드**:
  - `internal/adapters/web/internal/service/event_broker.go` (L18: `defaultBrokerPollInterval = 500ms`)
  - `internal/adapters/web/internal/service/session_service.go` (L88-120: `GetSessionPolicy`는 읽기 핸들러)
  - `web/src/stores/useEventSync.ts` (L50-52: `sessions_updated`마다 `selectSession` 재호출)
- **문제점**:
  1. `event_broker.go`는 500ms마다 폴링하므로, 일시적 DB/파일 오류 시 상태 전이(edge-triggered)나 쿨다운 없이 `PublishSystemLog`를 호출하면 초당 2건씩 `warning` 이벤트가 폭주해 프론트엔드 링버퍼(200건)와 토스트를 오염시킵니다.
  2. `session_service.go`의 `GetSessionPolicy`는 `GET` 조회 경로이며 SSE `sessions_updated` 이벤트로도 반복 호출됩니다. 여기서 매번 `PublishSystemLog`를 브로드캐스트하면 **정책 경고가 있는 워크스페이스에서 모든 탭에 경고가 반복 발행**됩니다.
  3. `thread_service.go`의 `ApproveMessage`에서 `!Pushed && !Buffered` 시 백엔드 `system_log`(`info`, `handoff`)를 발행하고, 동시에 `App.vue`도 `ApproveMessageResponse`의 `pushed=false`를 받아 `info` 로그+토스트를 발행합니다. 의도된 이중 기록(액션 로그 vs 백엔드 진단 로그)이라면 SSE `system_log`의 `info` 레벨은 토스트 비표시(`toast: false` 또는 기본 정책 유지)임을 명시해 중복 토스트를 방지해야 합니다.
- **권고 조치**:
  - `event_broker.go`: 연속 동일 폴링 오류 억제(상태 변화 시 1회 발행 또는 최소 30s 쿨다운) 규칙 추가.
  - `session_service.go`: `(workspace, warnings digest)` 기준 중복 억제(세션/워크스페이스당 변경 시 1회) 적용.
  - `useEventSync.ts`: `system_log` 수신 시 `level`에 따른 기본 토스트 정책(`warning`/`error`만 토스트, `info`/`debug`는 로그 전용)을 그대로 적용하여 `ApproveMessage` `info` 토스트 중복을 방지함을 명시.

---

### [Medium-3] 프론트엔드 `FrontendLogger` 부트스트랩 및 DI 배선 순서 미명시

- **계획서 위치**: 2.2절 `StoreDependencies` (L283), 3절 Phase 2-3 (L318, L324)
- **근거 코드**:
  - `web/src/main.ts` (L9-16): Pinia 설치 전에 `setStoreDependencies({ api: createGuardApi(), events: createEventStreamClient() })` 호출
- **문제점**:
  - `createGuardApi()` 내부에서 `createHttpClient()`를 생성하므로, `httpClient`와 `StoreDependencies`가 **동일한 `FrontendLogger` 싱글톤 인스턴스**를 공유하도록 `main.ts`에서 주입하는 순서가 명시되어 있지 않습니다.
  - 또한 `useLogStore().attachToLogger(logger)`가 초기 `fetchOverview()`/`fetchThreads()` 실행 전에 호출되지 않으면 앱 부팅 직후의 API 에러 로그가 링버퍼에 기록되지 않으며, 테스트/HMR 환경에서 `attachToLogger` 재호출 시 기존 Sink 중복 등록 방지(멱등성/해제) 규약도 필요합니다.
- **권고 조치**:
  - Phase 2~3에 `main.ts` 배선 순서(`logger = createFrontendLogger()` → 개발환경 `consoleSink` 등록 → `createGuardApi({ logger })` → `setStoreDependencies({ api, events, logger })` → Pinia 등록 직후 `useLogStore().attachToLogger(logger)`)와 `attachToLogger`의 기존 구독 해제(멱등성) 조건을 추가하십시오.

---

### [Low-1] Phase 0 완료 게이트 명령어(`contract_lock` 빌드 태그) 및 `SSE_EVENT_TYPES` 대칭화

- **계획서 위치**: 3절 Phase 0 (L300), Phase 4 (L336)
- **근거 코드**:
  - `internal/adapters/web/contract_check_test.go` (L1: `//go:build contract_lock`)
- **문제점**:
  - `go test ./internal/adapters/web`는 `contract_lock` 태그가 빠져 `contract_check_test.go`를 실행하지 않습니다.
  - Phase 4의 Go↔TS 동기화 테스트에서 `AllErrorCodes()`와 대칭으로 `AllSSEEventTypes()` + `web/src/contract/schema.ts`의 `SSE_EVENT_TYPES as const`를 두면 AST/정규식 파싱 없이 안정적으로 1:1 검증이 가능합니다.
- **권고 조치**:
  - Phase 0 완료 게이트를 `make contract-check-web`, `make contract-check-frontend`로 수정하십시오.
  - `schema/event.go`에 `AllSSEEventTypes()`와 `schema.ts`에 `SSE_EVENT_TYPES` 상수 추가를 권장합니다.

---

### [Low-2] 프론트엔드 디자인 토큰 검사기(`contract-check.mjs`) 제약 사항 사전 명시

- **계획서 위치**: 3절 Phase 3 (L329), 2.2절 (L285)
- **근거 코드**:
  - `web/scripts/contract-check.mjs` (L111-113, L138-160)
  - `web/src/styles/tokens.css` (L36-60)
  - `web/src/components/layout/AppShell.vue` (L8-16)
- **권고 조치**:
  - `ToastContainer.vue`, `EventLogDrawer.vue` 구현 시 `w-[360px]`, `z-[60]` 등 임의 대괄호(`[...]`) 유틸리티가 `contract-check.mjs`에 의해 차단되므로 Tailwind 표준 유틸리티(`w-96`, `max-w-sm`, `z-50` 등) 또는 `tokens.css` 시맨틱 토큰(`status-active`/`wait`/`blocked`/`info`/`idle`)만 사용하도록 Phase 3에 명시하십시오.
  - `components.ts`에 `AppShellProps`/`AppShellEmits`를 추가할 경우 `AppShell.vue`도 인라인 타입 대신 계약 타입을 import하도록 통일하십시오.

---

## 3. 잘 설계된 항목 (유지 권고)

- **Hub 계약 보호**: `internal/hub/handoff/model.go`의 `ApproveResult`를 수정하지 않고 웹 어댑터(`handoff_repo.go`)에서 `PushReason`을 결정론적으로 파생하는 경계 설계가 깔끔합니다.
- **중복 토스트 원천 차단**: `httpClient.ts`는 `toast: false` 로그 전용으로만 기록하고 사용자 대면 토스트는 `App.vue` + `dedupeKey: api:${requestId}`로 일원화한 설계가 우수합니다.
- **보안 경계**: `X-Request-Id`의 `^[A-Za-z0-9._-]{1,64}$` 정규식 검증 및 `Details`/`Meta` 화이트리스트 제한은 로그/헤더 인젝션과 민감정보 노출을 효과적으로 차단합니다.
