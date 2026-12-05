# [web_control_tower_frontend_test_scenarios.md] Guard 웹 대시보드(`guard-web`) Frontend QA 블랙박스 테스트 시나리오 명세서

- **작성일**: 2026-12-02
- **대상 티켓**: `hnd-20261202-f3e55018` (`PLAN(f103a4b3)` → `TEST(d6f3fb43)`)
- **기준 설계서 및 계약**:
  - [17_web_control_tower_frontend_design.md](../17_web_control_tower_frontend_design.md) (2절 SoC 4계층, 3절 계약, 4절 화면·UX, 6절 품질 게이트)
  - [web_control_tower_dev_plan.md](./web_control_tower_dev_plan.md) (Stage 4 / Step 4.4)
  - [schema.ts](../../web/src/contract/schema.ts), [api.ts](../../web/src/contract/api.ts), [store.ts](../../web/src/contract/store.ts)
- **구현 대상 테스트 파일 (`Targets: web/src/**/*.test.ts`)**:
  - REST API 단위 테스트: `web/src/api/guardApi.test.ts`
  - SSE 스트림 단위 테스트: `web/src/api/sseClient.test.ts`
  - Pinia 스토어 단위 테스트: `web/src/stores/stores.test.ts`
  - UI 통합 블랙박스 테스트: `web/src/App.test.ts`

---

## 1. QA 테스트 원칙 (Strict QA Rules)

1. **순수 블랙박스 검증**: 구현 파일(`web/src/api/*.ts`, `web/src/stores/*.ts`, `web/src/components/**/*.vue`, `web/src/App.vue`)을 열람하지 않고, 오직 설계서와 `web/src/contract/{schema,api,store}.ts` 및 Handoff에 명시된 공개 진입점만 사용해 테스트한다.
2. **엄격한 타입·린트 준수**: 모든 테스트 파일은 `make lint-frontend`(`vue-tsc --noEmit` + `eslint`)를 에러 0건으로 통과해야 하며, `any` 타입 사용 및 레이어 금지 import를 배제한다.
3. **완전 격리 및 결정적 실행**: 네트워크(`fetch`, `EventSource`), 타이머(`vi.useFakeTimers()`), 브라우저 전역(`Notification`)을 테스트별로 격리 모킹하고, 각 테스트 종료 시 `resetStoreDependencies()` 및 타이머 복원을 보장한다.
4. **결함 탐지 우선**: 테스트 실패(FAIL) 시 기대값을 임의 완화하지 않고, 재현 조건과 실패 로그를 투명하게 보고한 뒤 `DEV`로 `fix` Handoff를 발행한다.

---

## 2. 영역별 테스트 시나리오

### 2.1 REST API 클라이언트 (`TC-FE-API`, `web/src/api/guardApi.test.ts`)

공개 진입점: `createGuardApi({ baseUrl?, fetchImpl? })`

| TC-ID | 대상 메서드 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-FE-API-01` | `getOverview` | 정상 | 기본 `baseUrl`로 호출 | `GET /api/overview` 호출, 응답 `OverviewResponse` 반환 |
| `TC-FE-API-02` | `listThreads` | 정상(쿼리) | (a) 필터 미전달, (b) `{ box: 'pending_approval', to_mode: 'dev', session_id: 'dev-1' }` 전달 | (a) `GET /api/threads`, (b) `box=pending_approval`, `to_mode=dev`, `session_id=dev-1` 쿼리 파라미터 정확히 직렬화 |
| `TC-FE-API-03` | `getThread` | 정상 | `getThread('hnd-20261202-001')` 호출 | `GET /api/threads/hnd-20261202-001` 호출, `ThreadDetailResponse` 반환 |
| `TC-FE-API-04` | 쓰기 6종 (`send`/`ask`/`reply`/`approve`/`reject`/`cancel`) | 정상 | 6개 메서드를 각각 유효 페이로드로 호출 | 각각 `POST /api/messages`, `/api/messages/{id}/ask`, `/reply`, `/approve`, `/reject`, `/cancel` 호출, JSON 바디 및 `Content-Type: application/json` 헤더 일치, 응답 DTO 반환 |
| `TC-FE-API-05` | 세션·파일 4종 (`listSessions`/`getSessionPolicy`/`resetViolations`/`readFile`) | 정상 | 4개 메서드 호출(`readFile('doc/a b.md')` 포함) | `GET /api/sessions`, `GET /api/sessions/{id}/policy`, `POST /api/sessions/{id}/reset`, `GET /api/files?path=doc%2Fa%20b.md` 호출 및 응답 반환 |
| `TC-FE-API-06` | 에러 변환 (`ErrorResponse → ApiError`) | 예외 전수 | HTTP `400`(`INVALID_INPUT`), `403`(`FORBIDDEN_ORIGIN`), `404`(`NOT_FOUND`), `409`(`INVALID_TRANSITION`), `413`(`FILE_TOO_LARGE`), `500`(`INTERNAL_ERROR`) JSON 응답 및 비-JSON `502` 응답 | `Error` 인스턴스 reject, `status`·`code`·`message`가 `ApiErrorShape` 계약과 일치(비-JSON 시 `INTERNAL_ERROR` 안전 폴백) |
| `TC-FE-API-07` | `baseUrl` 커스텀 | 정상 | `createGuardApi({ baseUrl: 'http://127.0.0.1:18787', fetchImpl })`로 호출 | 요청 URL에 커스텀 `baseUrl` 프리픽스 반영 |

---

### 2.2 SSE 스트림 클라이언트 (`TC-FE-SSE`, `web/src/api/sseClient.test.ts`)

공개 진입점: `createEventStreamClient({ url?, eventSourceFactory?, backoffMs? })`

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-FE-SSE-01` | 정상(4종 이벤트) | `connect(handlers)` 후 `open` 및 `snapshot`, `handoffs_updated`, `approval_required`, `sessions_updated` 이벤트 순차 발행 | `onStateChange`가 `connecting` → `connected` 전이, 4개 핸들러가 파싱된 각 페이로드 객체와 함께 정확히 호출됨 |
| `TC-FE-SSE-02` | 예외(깨진 JSON) | `handoffs_updated` 이벤트에 잘못된 JSON(`"{broken"`) 전달 | 미처리 예외 없이 무시되고 후속 정상 이벤트는 계속 수신됨 |
| `TC-FE-SSE-03` | 재연결(지수 백오프) | `vi.useFakeTimers()` 환경에서 `backoffMs: [1000, 2000, 4000]`(또는 기본 지수 백오프) 설정 후 연속 `onerror` 발생 | `onStateChange('reconnecting')` 호출, 1차(1s)·2차(2s)·3차(4s) 지연 후 `eventSourceFactory` 재호출, 기존 인스턴스 `close()` 호출 |
| `TC-FE-SSE-04` | 백오프 초기화 | 재연결 후 `open` 성공 → 다시 `onerror` 발생 | 백오프 지연이 초기값(1s)으로 리셋되어 재연결 |
| `TC-FE-SSE-05` | 종료 정리 (`disconnect`) | `onerror`로 재연결 타이머가 예약된 상태에서 `disconnect()` 호출 후 타이머 진행 | 현재 `EventSource.close()` 호출, `onStateChange('disconnected')` 호출, 예약 타이머 취소되어 추가 재연결 0건 |

---

### 2.3 Pinia 스토어 레이어 (`TC-FE-STR`, `web/src/stores/stores.test.ts`)

공개 진입점: `setStoreDependencies`, `resetStoreDependencies`, `useThreadStore`, `useSessionStore`, `useFileStore`, `useEventSync`

| TC-ID | 대상 스토어 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-FE-STR-01` | `useThreadStore` | 정상(조회·필터) | `fetchOverview`, `fetchThreads`, `setBoxFilter('pending_approval')`, `setToModeFilter('dev')`, `selectThread(rootId)`, `clearSelection()` 순차 실행 | 각 상태(`overview`, `threads`, `boxFilter`, `toModeFilter`, `selectedRootId`, `selectedThread`) 정확 갱신 및 `listThreads`에 필터 인자 전달 |
| `TC-FE-STR-02` | `useThreadStore` | 정상(6개 액션) | `sendMessage`, `askMessage`, `replyMessage`, `approveMessage`, `rejectMessage`, `cancelMessage` 각각 실행 | 대응 `ApiClient` 메서드 호출, 실행 중 `actionPendingId` 설정 후 완료 시 `null` 복원, 성공 후 목록/개요 갱신 |
| `TC-FE-STR-03` | `useThreadStore` | 예외(`409` 재동기화) | `selectThread('root-1')` 상태에서 `approveMessage('msg-1')`이 `409 INVALID_TRANSITION` 에러로 reject | `error` 상태에 안내 메시지 기록되고, 최신 상태 복구를 위해 `getThread('root-1')` 및 `fetchThreads`/`fetchOverview` 재동기화 호출 |
| `TC-FE-STR-04` | `useSessionStore` | 정상 | `fetchSessions()`, `selectSession('dev-1')`, `resetViolations('dev-1')`, `clearSelection()` 실행 | `sessions`, `selectedSessionId`, `selectedPolicy` 갱신, `resetViolations` 호출 후 세션 목록 재조회 |
| `TC-FE-STR-05` | `useFileStore` | 정상+예외 | (a) `openFile('doc/a.md')` 성공 → `close()`, (b) `openFile('../secret')` 실패(`403 PATH_OUTSIDE_WORKSPACE`) | (a) `isOpen=true`, `currentPath`, `file` 설정 후 `close()` 시 초기화, (b) `error` 메시지 기록 및 크래시 없음 |
| `TC-FE-STR-06` | `useEventSync` | 실시간 동기화+알림 | `start()` 후 (a) `snapshot`, (b) `handoffs_updated`(현재 열린 `selectedRootId` 포함 vs 미포함), (c) `sessions_updated`, (d) `approval_required`(`Notification.permission === 'granted'` vs `Notification` 미정의 환경), (e) `stop()` | (a) `connectionState === 'connected'`, (b) `overview`/`threads` 재조회 및 `selectedRootId` 포함 시에만 `getThread` 재조회, (c) `sessions`/`overview` 재조회, (d) `granted` 시 알림 생성·미지원 시 예외 없음, (e) `disconnect()` 호출 |

---

### 2.4 UI 통합 블랙박스 (`TC-FE-UI`, `web/src/App.test.ts`)

공개 진입점: `setStoreDependencies({ api, events })` + `mount(App, { global: { plugins: [createPinia()] } })`

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-FE-UI-01` | 정상(초기 3단 렌더링) | Mock `overview`, `threads`, `sessions` 주입 후 `App` 마운트 | 상단 워크스페이스 경로·승인 대기 수, 좌측 메일함·활성 세션 목록, 중앙 스레드 제목이 렌더링되고 초기 API 3종 및 `events.connect()` 호출 |
| `TC-FE-UI-02` | 정상(메일함 필터) | 좌측 `승인 대기` 필터 버튼 클릭 | `api.listThreads({ box: 'pending_approval', ... })` 호출 및 필터링된 스레드 목록 렌더링 |
| `TC-FE-UI-03` | 정상(스레드 선택·승인) | 중앙 스레드 항목 클릭 → 우측 상세에서 메시지·`Targets` 확인 → `승인` 버튼 클릭 | `api.getThread(rootId)` 호출 및 상세 표시, `승인` 클릭 시 `api.approveMessage(msgId)` 호출 |
| `TC-FE-UI-04` | 정상+검증(반려 모달) | 우측 상세에서 `반려` 버튼 클릭 → 모달 오픈 → 사유 입력 후 제출 | 반려 모달 표시, 사유 입력 후 제출 시 `api.rejectMessage(msgId, { reason })` 호출 |
| `TC-FE-UI-05` | 정상(세션 선택·위반 초기화) | 좌측 활성 세션 항목 클릭 → 정책/이벤트 표시 확인 → `위반 초기화` 버튼 클릭 | `api.getSessionPolicy(sessionId)` 호출 및 세션 상세 표시, `위반 초기화` 클릭 시 `api.resetViolations(sessionId)` 호출 |
| `TC-FE-UI-06` | 보안(파일 프리뷰·XSS 살균) | 메시지 `References` 항목(`doc/spec.md`) 클릭, Mock `readFile`이 `# Title\n<script>window.__xss=1</script><img src=x onerror="window.__xss=2">` 반환 | `api.readFile('doc/spec.md')` 호출, 드로어에 `Title` 렌더링, DOM 내 `<script>` 태그 및 `onerror` 속성 0건(`dompurify` 살균 확인) |

---

## 3. 검증 완료 기준 (Exit Criteria)

1. 위 4개 영역 **24개 시나리오**를 `web/src/api/guardApi.test.ts`, `web/src/api/sseClient.test.ts`, `web/src/stores/stores.test.ts`, `web/src/App.test.ts`에 구현한다.
2. `make lint-frontend` (`0 errors`) 및 `make test-frontend` 전수 PASS를 확인한다.
3. 결함 발견 시 테스트를 임의 수정하지 않고 실패 로그와 함께 투명 보고 후 `DEV`로 `fix` Handoff를 발행한다.
