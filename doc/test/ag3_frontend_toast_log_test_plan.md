# [ag3_frontend_toast_log_test_plan.md] `[AG-3]` 백엔드·프론트엔드 계약 표준화 및 중앙 로그·토스트 시스템 테스트 계획서

- **작성일**: 2026-12-05
- **연관 핸드오프**: `hnd-20261205-47450774` (`root=hnd-20261205-65283457`)
- **참조 설계서**: [18_ag3_frontend_toast_log_system_plan.md](../task/18_ag3_frontend_toast_log_system_plan.md)
- **참조 리뷰서**: [ag3_frontend_toast_log_final_review.md](../review/ag3_frontend_toast_log_final_review.md)
- **참조 계약**:
  - Go: `internal/adapters/web/contract/schema/{common,thread,event}.go`, `internal/adapters/web/contract/{middleware,service}.go`
  - TS: `web/src/contract/{schema,api,logging,store,components}.ts`
- **테스트 대상 파일**:
  - **신규**: `internal/adapters/web/contract_sync_test.go`
  - **갱신/확장**: `internal/adapters/web/internal/storage/storage_test.go`, `internal/adapters/web/internal/middleware/middleware_test.go`, `internal/adapters/web/internal/service/service_test.go`, `internal/adapters/web/api_contract_test.go`, `web/src/api/guardApi.test.ts`, `web/src/api/sseClient.test.ts`
  - **신규 (Frontend)**: `web/src/logging/logger.test.ts`, `web/src/logging/errorMapper.test.ts`, `web/src/stores/useLogStore.test.ts`, `web/src/components/ag3_toast_log.test.ts`

---

## 1. 테스트 목적 및 단언 품질 원칙

### 1.1 목적
`[AG-3]` Phase 1~3 구현이 Go↔TS 계약 표준화(`ErrorCode`, `X-Request-Id`, `ApproveMessageResponse.pushed`/`push_reason`, SSE `system_log`)와 프론트엔드 중앙 로그 코어(`FrontendLogger`)·멀티 Sink(RingBuffer / Toast / Console)·UI(`ToastContainer`, `EventLogDrawer`, `AppShell`) 요구사항을 충족하는지 자동화 테스트로 검증한다.

### 1.2 단언 품질 원칙 (리뷰 회귀 방지)
1. **계약 파일 비침범**: `internal/adapters/web/contract_check_test.go`는 PLAN 소유 계약 파일이므로 수정하지 않고, Go↔TS 동기화 검증은 별도 파일(`internal/adapters/web/contract_sync_test.go`)에 작성한다.
2. **스코프 한정 단언**: UI 통합 테스트는 `ToastContainer`, `EventLogDrawer`, `AppShell` 등 컴포넌트/역할(`role`, `aria-label`) 단위로 DOM 스코프를 좁혀 검증한다.
3. **`request_id` 노출 기준 (리뷰 Low-2 반영)**: `request_id` 전용 배지 노출 검증은 `EventLogDrawer` DOM을 대상으로 수행한다.
4. **타이머·구독 누수 방지 검증 (리뷰 Medium-1 반영)**: `vi.useFakeTimers()` 및 타이머 개수(`vi.getTimerCount()`) 검증으로 `dismissToast`/`clearToasts`/`detach`/`attachToLogger` 재호출 시 잔여 `setTimeout` 누수가 없음을 확인한다.
5. **에러 회피·허수 단언 금지**: 예외를 삼키지 않고, 각 분기별 상태·필드 값·호출 횟수를 명시적으로 단언한다.

---

## 2. 기존 테스트 영향도 및 선행 복구

| 대상 파일 | 위치 | 상태 | 사유 및 조치 |
| :--- | :--- | :--- | :--- |
| `internal/adapters/web/internal/service/service_test.go` | `spyEventBroker` (L223~235) | **필수 갱신** | `EventBroker` 인터페이스에 `PublishSystemLog(schema.SystemLogEventData)` 추가됨 → 스파이 메서드 및 호출 기록 버퍼 추가 |
| `web/src/api/guardApi.test.ts` | `TC-FE-API-04` (L104~108) | **필수 갱신** | `ApproveMessageResponse`에 필수 필드 `pushed: boolean` 추가됨 → mock 객체에 `pushed: true` 추가 |

---

## 3. 상세 테스트 시나리오

### 3.1 Go ↔ TS 계약 동기화 테스트 (`internal/adapters/web/contract_sync_test.go`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-SYNC-01** | 계약 동기화 | `schema.AllErrorCodes()`와 `web/src/contract/schema.ts`의 `ERROR_CODES` 배열 존재 | TS 파일에서 `ERROR_CODES` 리터럴 목록을 파싱해 Go `AllErrorCodes()`와 비교 | 원소 개수, 순서, 각 문자열 값이 1:1 완전 일치 (중복/누락/불일치 0건) |
| **TC-SYNC-02** | 계약 동기화 | `schema.AllSSEEventTypes()`와 `web/src/contract/schema.ts`의 `SSE_EVENT_TYPES` 배열 존재 | TS 파일에서 `SSE_EVENT_TYPES` 리터럴 목록을 파싱해 Go `AllSSEEventTypes()`와 비교 | 원소 개수, 순서, 각 문자열 값이 1:1 완전 일치 (`snapshot`, `handoffs_updated`, `approval_required`, `sessions_updated`, `system_log`) |

---

### 3.2 백엔드 미들웨어·API·서비스 단위/통합 테스트

#### A. 스토리지 (`internal/adapters/web/internal/storage/storage_test.go`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-BE-ST-01** | 정상/분기 (`derivePushReason` 4분기 실구현) | `storage.NewHandoffRepo`에 가짜 `handoff.Coordinator` 주입 (`Approve` 결과를 4가지 조합으로 반환) | 1. `Pushed=true, Buffered=false, SessionID="s1"`<br>2. `Pushed=false, Buffered=true, SessionID=""`<br>3. `Pushed=false, Buffered=false, SessionID=""`<br>4. `Pushed=false, Buffered=false, SessionID="s1"` | 1. `Pushed==true, PushReason==""`<br>2. `Pushed==false, Buffered==true, PushReason=="offline_buffered"`<br>3. `Pushed==false, Buffered==false, PushReason=="no_active_session"`<br>4. `Pushed==false, Buffered==false, PushReason=="socket_unavailable_or_failed"` |

#### B. 미들웨어 (`internal/adapters/web/internal/middleware/middleware_test.go`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-BE-MW-01** | 정상 (`X-Request-Id` 채택) | `mw.RequestID`로 핸들러 래핑 | 유효한 헤더 `X-Request-Id: client.req_01-abc`로 요청 전송 | - 응답 헤더 `X-Request-Id`가 `client.req_01-abc`와 일치<br>- 핸들러 내부 `contract.RequestIDFromContext(r.Context())`가 동일 값 반환 |
| **TC-BE-MW-02** | 보안/엣지 (`X-Request-Id` 생성·인젝션 차단) | `mw.RequestID`로 핸들러 래핑 | 1. 헤더 미전송<br>2. 공백/개행/특수문자 포함(`bad\r\nid`, `bad id`, `../etc`)<br>3. 65자 초과 문자열 전송 | 모든 케이스에서 원본 값을 폐기하고 `^req-[0-9a-f]{16}$` 패턴의 신규 ID 생성 → 응답 헤더와 컨텍스트 값 일치 |
| **TC-BE-MW-03** | 통합 (체인 에러 일관성) | `RequestID -> Recover -> Logging -> OriginCheck` 체인 구성 | 1. 외부 `Origin`으로 `POST` 요청 (403)<br>2. 내부 `panic("boom")` 핸들러 호출 (500) | 1. 403 `FORBIDDEN_ORIGIN` 본문 `error.request_id`와 응답 헤더 `X-Request-Id` 비어있지 않고 완전 일치<br>2. 500 `INTERNAL_ERROR` 본문 `error.request_id`와 응답 헤더 `X-Request-Id` 완전 일치, 패닉 원문 미노출 |

#### C. 서비스 (`internal/adapters/web/internal/service/service_test.go`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-BE-SV-01** | 정상/분기 (`ApproveMessage` Push 진단 로그) | `mockHandoffRepo.Approve` 결과를 4가지 조합으로 설정, `spyEventBroker` 주입 | 1. `Pushed=true, Buffered=false, SessionID="s1"`<br>2. `Pushed=false, Buffered=true, SessionID=""`<br>3. `Pushed=false, Buffered=false, SessionID=""`<br>4. `Pushed=false, Buffered=false, SessionID="s1"` | 1. `PushReason==""`, `PublishSystemLog` 미호출<br>2. `PushReason=="offline_buffered"`, `PublishSystemLog` 미호출<br>3. `PushReason=="no_active_session"`, `PublishSystemLog(level=info, category=handoff)` 1회 호출 (`meta.push_reason`, `meta.message_id` 포함)<br>4. `PushReason=="socket_unavailable_or_failed"`, `PublishSystemLog(level=info, category=handoff)` 1회 호출 (`meta.session_id=="s1"` 포함) |
| **TC-BE-SV-02** | 정상/엣지 (`EventBroker.PublishSystemLog` 기본값·논블로킹) | `NewEventBroker` 생성 후 `Subscribe()` 등록 | 1. `Level`/`Category` 빈 값과 `Timestamp` 제로값으로 `PublishSystemLog` 호출<br>2. 구독자가 읽지 않는 상태에서 20건 연속 `PublishSystemLog` 호출 (버퍼 16건 초과) | 1. `Type == "system_log"` 수신, 기본값 `Level=="info"`, `Category=="system"`, `Timestamp` 자동 보정 확인<br>2. 버퍼 포화 시 블로킹/데드락 없이 즉시 반환하며 초과분 안전 드롭 |
| **TC-BE-SV-03** | 스팸 억제 (`EventBroker` 폴링 오류 쿨다운) | `mockHandoffRepo`가 에러를 반환하도록 설정, 짧은 `PollInterval`로 `EventBroker.Start` 실행 | 1. 동일 오류 연속 폴링(3회 이상) 관찰<br>2. 에러 해제 후 정상 폴링 1회 이상 경과<br>3. 다시 동일 오류 주입 | 1. 30초 쿨다운 내 `system_log(warning, sse)` **1회만** 발행<br>2. 정상 복구 시 오류 상태 초기화<br>3. 재장애 시 `system_log(warning, sse)` 다시 1회 발행 |
| **TC-BE-SV-04** | 중복 억제/전이 (`SessionService.GetSessionPolicy`) | `mockPolicyRepo`가 경고 목록 반환, `spyEventBroker` 주입 | 1. `["warn-b", "warn-a"]`로 2회 연속 호출<br>2. 순서만 바꾼 `["warn-a", "warn-b"]`로 3차 호출<br>3. `["warn-a", "warn-b", "warn-c"]`로 4차 호출<br>4. `[]`(경고 해소)로 5차 호출 후 다시 `["warn-a", "warn-b", "warn-c"]`로 6차 호출 | 1. 1차에서만 `PublishSystemLog(warning, session)` 1회 발행, 2차 미발행<br>2. 정렬 다이제스트 동일하므로 3차 미발행<br>3. 경고 집합 변경으로 4차 1회 추가 발행 (누적 2회)<br>4. 5차 해소 시 상태 삭제, 6차 재발생 시 1회 추가 발행 (누적 3회) |

#### D. HTTP API 계약 통합 (`internal/adapters/web/api_contract_test.go`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-BE-API-01** | 정상/예외 (API `request_id` 전파) | `newAPITestEnv(t)` 서버 기동 | 1. 존재하지 않는 스레드 `GET /api/threads/nonexistent` (커스텀 `X-Request-Id` 포함)<br>2. 헤더 없이 잘못된 JSON `POST /api/messages` | 1. 404 `NOT_FOUND`, 응답 헤더 `X-Request-Id`와 `error.request_id` 모두 전달한 ID와 일치<br>2. 400 `INVALID_INPUT`, 응답 헤더 `X-Request-Id`와 `error.request_id` 모두 `req-<16hex>` 형식으로 일치 |
| **TC-BE-API-02** | 정상 (`Approve` 응답 스키마) | `pending_approval` 메시지 1건 생성 | `POST /api/messages/{id}/approve` 호출 후 엄격 디코딩(`DisallowUnknownFields`) | 200 OK, `ApproveMessageResponse`에 `pushed: false` 및 결정론적 `push_reason`(`"offline_buffered"` 또는 `"no_active_session"`) 포함 |
| **TC-BE-API-03** | 정상 (SSE `system_log` 수신) | `GET /api/events` SSE 스트림 연결 후 초기 `snapshot` 수신 대기 | 경고 포함 정책 세션의 `GET /api/sessions/{id}/policy` 또는 `!Pushed && !Buffered` 승인 트리거 | SSE 스트림에서 `event: system_log` 프레임 수신, JSON 데이터가 `schema.SystemLogEventData`로 엄격 디코딩 성공 |

---

### 3.3 프론트엔드 중앙 로거·에러 매퍼·스토어 단위 테스트

#### A. `web/src/logging/logger.test.ts`

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-LOG-01** | 정상 (표준 `LogEntry` 생성) | `createFrontendLogger()` 생성 | `log()` 및 단축 메서드(`debug`, `info`, `success`, `warn`, `error`) 호출 | 각 반환 `LogEntry`에 고유 `id`, ISO `timestamp`, 요청한 `level`/`category`/`title`/`code`/`requestId`/`meta`/`toast`/`dedupeKey`/`durationMs` 정확히 설정 |
| **TC-FE-LOG-02** | 정상 (멀티 Sink 팬아웃·구독 해제) | 2개 Sink(`sinkA`, `sinkB`) 등록 | 1. 로그 1건 발행<br>2. `sinkA` 해제 함수 호출 후 로그 1건 추가 발행 | 1. 두 Sink 모두 동일 `LogEntry` 1회 수신<br>2. 해제 후 `sinkB`만 2번째 로그 수신, `sinkA` 미수신 |
| **TC-FE-LOG-03** | 예외 (Sink 예외 격리) | 1번째 Sink가 `throw new Error('sink fail')`, 2번째 Sink는 정상 기록 | `logger.error('api', '요청 실패')` 호출 | 호출자 측으로 예외가 전파되지 않으며, 2번째 정상 Sink는 해당 `LogEntry`를 정상 수신 |
| **TC-FE-LOG-04** | 정리 (`dispose`) | `dispose` 스파이가 있는 Sink 2개 등록 | `logger.dispose()` 호출 후 추가 `logger.info(...)` 호출 | 등록된 모든 Sink의 `dispose()` 1회 호출, 이후 발행 로그는 어떤 Sink에도 전달되지 않음 |

#### B. `web/src/logging/errorMapper.test.ts`

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-MAP-01** | 정상 (표준 `ErrorCode` 7종 매핑) | `ERROR_CODES` 7종 각각으로 `ApiError` 생성 | 각 `ApiError`를 `mapErrorToLog()`에 전달 | 7종 모두 매핑된 `code`가 원본 `ErrorCode`와 일치하고, 비어있지 않은 사용자 대면 `title`, 적절한 `level`, `requestId`/`details`가 보존됨 |
| **TC-FE-MAP-02** | 엣지 (`NETWORK_ERROR` 분류) | `ApiError({ status: 0, code: 'INTERNAL_ERROR', message: 'Failed to fetch' })` 생성 | `mapErrorToLog()` 호출 | `code === 'NETWORK_ERROR'`, `level === 'error'`, 네트워크 연결 오류 안내 메시지 반환 |
| **TC-FE-MAP-03** | 예외 (`UNKNOWN_ERROR` 폴백) | 일반 `new Error('boom')`, 문자열 `'oops'`, `null` 입력 | 각각 `mapErrorToLog()` 호출 | 모두 `code === 'UNKNOWN_ERROR'`, `level === 'error'`, 안전하게 직렬화된 `title`/`detail` 반환 |

#### C. `web/src/stores/useLogStore.test.ts`

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-LST-01** | 상한 (RingBuffer 200건) | Pinia 활성화, `useLogStore().attachToLogger(logger)` | 205건의 `info` 로그 연속 발행 | `store.logs.length === 200`, 가장 오래된 5건이 밀려나고 최신 200건 유지 |
| **TC-FE-LST-02** | 정책/상한 (Toast 라우팅·최대 4건·퇴출 타이머 정리) | `attachToLogger(logger)` + `vi.useFakeTimers()` | 1. `debug`/`info` 기본 발행(toast 미지정)<br>2. `info` + `toast: true`, `error` + `toast: false` 발행<br>3. `warning`/`error` 5건 연속 발행 (1건 퇴출 발생) | 1. 토스트 0건<br>2. `info(toast: true)`만 토스트 1건, `error(toast: false)`는 로그만 적재<br>3. `store.toasts.length === 4` 상한 유지 및 퇴출된 토스트 타이머 즉시 정리(`vi.getTimerCount() === 4`) |
| **TC-FE-LST-03** | 중복 방지 (`dedupeKey`) | `attachToLogger(logger)` + `vi.useFakeTimers()` | 동일 `dedupeKey: 'api:req-1'`로 2회 발행(2번째는 3초 경과 후 제목 변경) | 토스트 개수는 1건 유지, 최신 제목으로 갱신, 타이머가 리셋되어 최초 만료 시점에 조기 소멸되지 않음 |
| **TC-FE-LST-04** | 메모리/타이머 누수 방지 (Medium-1) | `attachToLogger(logger)` + `vi.useFakeTimers()` | 1. 자동 만료(`durationMs: 4000`) 및 수동(`durationMs: 0`) 토스트 검증<br>2. 활성 토스트 상태에서 `dismissToast(id)` / `clearToasts()` / `detach()` 각각 호출 후 `vi.getTimerCount()` 확인 | 1. 4초 경과 시 자동 만료, `durationMs: 0`은 유지<br>2. `dismissToast`, `clearToasts`, `detach()` 호출 즉시 활성 타이머 정리(`vi.getTimerCount() === 0`) |
| **TC-FE-LST-05** | 멱등성 (`attachToLogger` 재호출) | `store.attachToLogger(logger)` 2회 연속 호출 | 로그 1건 발행 | 이전 구독이 자동 해제되어 `store.logs.length === 1` (중복 적재 없음) |
| **TC-FE-LST-06** | 필터·배지 (`unreadAlertCount` 닫힘/열림) | `attachToLogger(logger)` | 1. 드로어 닫힘 상태에서 `info`, `warning`, `error` 발행 후 `unreadAlertCount` 확인<br>2. `setLevelFilter('error')`, `setCategoryFilter('api')` 적용<br>3. `openDrawer()` 호출 후 드로어 **열린 상태**에서 `warning`/`error` 추가 발행<br>4. `clearLogs()` 호출 | 1. `unreadAlertCount === 2` (`warning`+`error`만 카운트)<br>2. `filteredLogs`가 필터 교집합만 반환<br>3. 드로어 오픈 시 `unreadAlertCount === 0`, 열린 상태에서 추가 경고/오류 수신해도 `unreadAlertCount === 0` 유지<br>4. `logs` 및 `filteredLogs` 모두 빈 배열 |

#### D. HTTP/SSE 클라이언트 예외 처리 (`web/src/api/guardApi.test.ts`, `web/src/api/sseClient.test.ts`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-API-05** | 예외 (`httpClient` 비정상 응답 3종) | `createGuardApi({ fetchImpl, logger })` + 스파이 Sink 등록 | 1. 502 비JSON 응답 + `X-Request-Id: req-502-hdr` 헤더<br>2. `200 OK` + 깨진 JSON 본문(`"{broken"`)<br>3. `fetch` reject(네트워크 단절) | 1. `ApiError.requestId === 'req-502-hdr'` 폴백 및 `category: 'api', toast: false` 로깅<br>2. `ApiError` (`invalid JSON response`) 및 `category: 'api', toast: false` 로깅<br>3. `ApiError(status: 0, code: 'INTERNAL_ERROR')` 및 `category: 'api', toast: false, code: 'NETWORK_ERROR'` 로깅 |
| **TC-FE-SSE-05** | 예외 (`sseClient` 깨진 `system_log` 프레임 무시) | `createEventStreamClient` + `onSystemLog` 스파이 등록 | 1. 빈 `data` (`""`)의 `system_log` 이벤트 수신<br>2. 깨진 JSON (`"{bad"`)의 `system_log` 이벤트 수신<br>3. 정상 `system_log` JSON 수신 | 1~2. 예외 없이 무시(`onSystemLog` 미호출)<br>3. 정상 프레임은 `onSystemLog` 1회 호출 |

---

### 3.4 프론트엔드 UI 통합 테스트 (`web/src/components/ag3_toast_log.test.ts`)

| TC ID | 수용 기준 매핑 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-UI-AG3-01** | AC 2 (승인 3분기 토스트) | `logger` + `useLogStore().attachToLogger(logger)` + `App` 마운트, `pending_approval` 스레드 선택 | `approveMessage` 응답을 3가지로 각각 모킹 후 승인 버튼 클릭:<br>1. `{ pushed: true, buffered: false }`<br>2. `{ pushed: false, buffered: true, push_reason: 'offline_buffered' }`<br>3. `{ pushed: false, buffered: false, push_reason: 'no_active_session' }` | 1. `ToastContainer`에 `success` 토스트 표시<br>2. `warning` 토스트 표시<br>3. `info` 토스트 표시 및 `no_active_session` 사유 포함 |
| **TC-FE-UI-AG3-02** | AC 1 (API 에러 `request_id` 및 중복 토스트 차단) | `createGuardApi({ fetchImpl, logger })`로 실제 `httpClient` + `App` 연동, 404/500 에러(`error.request_id: 'req-deadbeef12345678'`) 반환 | 스레드 액션(예: `approve` 또는 `closeThread`) 실행 후 `ToastContainer` 및 `EventLogDrawer` 확인 | - `httpClient` 로그(`category: 'api', toast: false`)와 `App.vue` 액션 토스트(`dedupeKey: 'api:req-deadbeef12345678'`)가 분리되어 **토스트는 정확히 1건**만 표시<br>- `EventLogDrawer` 열람 시 `req-deadbeef12345678` 배지 노출 확인 (리뷰 Low-2 기준) |
| **TC-FE-UI-AG3-03** | AC 3 (SSE `system_log`·재연결 로깅) | `EventStreamClient.connect` 핸들러 캡처 후 `App` 마운트 | 1. `onSystemLog({ level: 'info', category: 'handoff', ... })` 호출<br>2. `onSystemLog({ level: 'warning', category: 'session', ... })` 호출<br>3. `onStateChange('reconnecting')` → `onStateChange('connected')` 호출 | 1. `info`는 토스트 미표시, 드로어 로그에만 `backend` 카테고리(`meta.backend_category: 'handoff'`)로 적재<br>2. `warning`은 토스트 표시 + 드로어 적재 + `unreadAlertCount` 증가<br>3. 연결 끊김/복구 이벤트가 `sse` 카테고리로 로깅 |
| **TC-FE-UI-AG3-04** | AC 5 (드로어 필터·초기화·`Escape` 닫기·접근성) | `warning`/`error`/`info` 로그가 적재된 상태로 `App` 마운트 (`<Teleport to="body">` 대응 `attachTo: document.body` + `afterEach` `unmount()`) | 1. `AppShell` 로그 토글 버튼(미확인 배지 확인) 클릭 → 드로어 열기<br>2. 레벨 필터(`error`), 카테고리 필터(`backend`) 버튼 클릭 및 `aria-pressed` 확인<br>3. 초기화 버튼 클릭<br>4. `Escape` 키 입력(`window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`)<br>5. `ToastContainer`의 `role="status"`/`role="alert"`/`aria-live` 속성 확인 | 1. 미확인 배지 표시 후 드로어 열림 시 0으로 초기화<br>2. 선택된 필터 버튼만 `aria-pressed="true"`, 조건 일치 로그만 렌더링 (리뷰 Low-1)<br>3. 초기화 시 로그 0건 빈 상태 표시<br>4. `Escape` 키 입력 시 `EventLogDrawer` 닫힘<br>5. 토스트 컨테이너 접근성 속성 준수 |

---

## 4. 완료 기준 (Exit Criteria)

1. 기존 테스트 mock 2건(`service_test.go`, `guardApi.test.ts`) 복구 완료.
2. 위 3.1~3.4절 모든 시나리오 구현 및 통과.
3. 검증 게이트 통과:
   - `go test -race ./internal/adapters/web/...`
   - `make test-frontend`
   - `make contract-check-web` / `make contract-check-frontend` (TEST 모드 허용 범위 내 확인)
   - `make gate-fast` (가능 여부 확인 후 불가 시 사유 보고)
