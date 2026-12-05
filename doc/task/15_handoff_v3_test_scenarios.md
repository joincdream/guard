# [15_handoff_v3_test_scenarios.md] Handoff 3-상태 단순화(Fire-and-Forget + 수동 스레드 Close) Stage 2 상세 테스트 시나리오

- **작성일**: 2026-12-05
- **관련 티켓**: `hnd-20261205-3f9c23e2` (root: `hnd-20261205-8c180b3b`)
- **참조 설계서**: [14_handoff_fire_and_forget_simplification_plan.md](./14_handoff_fire_and_forget_simplification_plan.md)
- **정본 계약**:
  - Go: `internal/hub/handoff/{model,contract}.go`, `internal/adapters/web/contract/{service,storage,schema/*}.go`
  - Frontend: `web/src/contract/{schema,api,store,components}.ts`
- **수정 허용 대상 (`Targets`)**:
  - `internal/hub/handoff/*_test.go`
  - `internal/adapters/web/**/*_test.go`
  - `internal/adapters/launcher/*_test.go`
  - `internal/adapters/hook/*_test.go`
  - `internal/adapters/tui/*_test.go`
  - `cmd/guard/*_test.go`
  - `test/e2e/*_test.go`
  - `web/src/**/*.test.ts`

---

## 0. 선행 작업: 기존 테스트 v3 계약 전환 및 컴파일·타입 복구

Stage 0 계약에서 제거된 v1/v2 상태 머신 메서드(`Cancel`, `Start`, `Ask`, `Resolve`, `Reply`, `ConsumeQueuedForMode`, `CreateChildAndWaitParent`, `ResolveAndWakeParent`, `ClaimQueuedForMode`, `askMessage`, `replyMessage`, `resolveMessage`, `cancelMessage`)와 폐기된 상태(`delivered`, `queued`, `in_progress`, `waiting_response`, `resolved`, `cancelled`, v1 `pending -> approved`)를 참조하는 기존 테스트를 최신 v3 계약 기준으로 정리한다.

| 영역 | 대상 파일 | 전환 작업 내용 |
| :--- | :--- | :--- |
| **Core Hub** | `internal/hub/handoff/v2_blackbox_test.go` | v2 질문/회신(`Ask`/`Reply`/`Resolve`) 및 `queued` 소비 테스트를 v3 3-상태·스레드 컨테이너·`Inbox`·`SyncSessionScope` 시나리오로 교체 |
| **Web Storage** | `internal/adapters/web/internal/storage/storage_test.go` | `Cancel`/`Resolve`/`Ask`/`Start` 호출 제거, v3 `CloseThread`/`ReopenThread`/`DeleteThread`/`DeleteMessage` 테스트로 대체 |
| **Web Service** | `internal/adapters/web/internal/service/service_test.go` | `mockHandoffRepo`에 `ListThreadStates`/`GetThreadState`/`CloseThread`/`ReopenThread`/`DeleteThread`/`DeleteMessage` 구현, `AskMessage`/`ReplyMessage` 테스트 제거 및 v3 서비스 테스트로 교체 |
| **Web API** | `internal/adapters/web/api_contract_test.go` | `coord.Start` 및 레거시 액션 엔드포인트 테스트 제거, v3 스레드·삭제 엔드포인트 테스트로 교체 |
| **TUI** | `internal/adapters/tui/tui_test.go`<br>`internal/adapters/tui/handoff_ux_blackbox_test.go` | `delivered`/`queued`/`approved` 기대값을 v3 `sent` 기준으로 갱신 |
| **E2E** | `test/e2e/web_api_test.go`<br>`test/e2e/handoff_*_test.go` | `delivered`→`sent` 갱신, 제거된 `ack` CLI 검증 제거, v1 JSON 큐(`pending -> approved`) 테스트를 v3 `Coordinator`/SQLite 계약 기준으로 전환 |
| **Frontend** | `web/src/App.test.ts` (17건)<br>`web/src/api/guardApi.test.ts` (8건)<br>`web/src/stores/stores.test.ts` (15건) | `OverviewResponse.closed_threads_count`, `ThreadSummary.thread_status`, `ThreadDetailResponse.thread_status` 반영, `ThreadBoxFilter` `'active'`→`'open'` 전환, 제거된 `ask/reply/resolve/cancelMessage` mock·단언을 v3 메서드로 교체 |

---

## 1. Core Handoff Hub 테스트 시나리오 (`internal/hub/handoff/`)

### 1.1 메시지 3-상태 전이 및 `ThreadID`/`ParentID` 귀속 규칙

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **HUB-ST-01** | 정상 3-상태 전이 | `Send` → `Approve` / `Send` → `Reject` | `pending_approval` → `sent` / `rejected` 전이 성공, 감사 이력(`History`) 기록 |
| **HUB-ST-02** | 종결 상태 재전이 거부 | `sent` 또는 `rejected` 메시지에 `Approve`/`Reject` 재호출 | `ErrInvalidTransition` 반환, 상태 불변 |
| **HUB-ST-03** | 오프라인 승인 즉시 `sent` | 활성 대상 세션이 없는 상태에서 `Approve` 호출 | 세션 유무와 무관하게 `Item.Status == StatusSent`, `ScopeLocked == false` |
| **HUB-TH-01** | 신규 스레드 생성 | `ThreadID == ""` && `ParentID == ""`로 `Send` | `RootID == ID`, `handoff_threads`에 `status = open`, `subject = Summary` 생성 |
| **HUB-TH-02** | `ThreadID` 우선 귀속 | 존재하는 `ThreadID`와 다른 `ParentID`를 동시 전달 | `ThreadID`의 스레드에 귀속(`RootID == ThreadID`) |
| **HUB-TH-03** | 존재하지 않는 `ThreadID` 거부 | DB에 없는 `ThreadID`로 `Send` | 암묵 스레드 생성 없이 `ErrNotFound` 반환 |
| **HUB-TH-04** | `ParentID` 하위 호환 귀속 | `ThreadID == ""`, 존재하는 `ParentID`만 전달 | 해당 `ParentID` 메시지의 `RootID`에 귀속; 미존재 `ParentID`는 `ErrNotFound` |

### 1.2 `Inbox` 필터링 및 `Scope Lock` 불변식

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **HUB-IB-01** | 최신 `sent` 수신자 기준 필터링 | 스레드 A: `PLAN→DEV(sent)` 후 `DEV→TEST(sent)` | `Inbox("dev")`에는 미노출(자동 정리), `Inbox("test")`에만 최신 `DEV→TEST` 메시지 노출 |
| **HUB-IB-02** | `pending_approval`/`rejected` 제외 | 스레드 A: `PLAN→DEV(sent)` 뒤 `DEV→TEST(pending_approval)` 또는 `rejected` 존재 | `Inbox("dev")`에 여전히 `PLAN→DEV(sent)` 노출, `Inbox("test")`에는 미노출 |
| **HUB-IB-03** | `closed` 스레드 인박스 제외 | `PLAN→DEV(sent)` 스레드를 `CloseThread` 처리 | `Inbox("dev")` 및 `Inbox("all")`에서 제외 |
| **HUB-IB-04** | `to_mode == "all"` 브로드캐스트 | 최신 `sent` 메시지가 `to.mode == "all"` | 임의 모드(`dev`, `test` 등)의 `Inbox`에 노출 |
| **HUB-SC-01** | 온라인 승인 즉시 Scope Lock 바인딩 | 활성 `DEV` 세션 존재 시 `targets` 포함 `task` 승인 | `ApproveResult.ScopeLocked == true`, 세션의 `AllowedWritePaths`에 `targets` 바인딩 |
| **HUB-SC-02** | 오프라인 승인 후 부트스트랩 바인딩 (`SyncSessionScope`) | `DEV` 세션 오프라인 상태에서 `targets` 포함 메시지 2건 승인 후, 신규 `DEV` 세션 등록 및 `SyncSessionScope(ctx, "dev", sessID)` 호출 | `open` 스레드 중 최신 `sent`가 `dev`이고 `ShouldApplyScopeLock == true`인 메시지들의 `targets` 합집합이 세션에 바인딩됨 |
| **HUB-SC-03** | 후속 `send` 미승인 시 Lock 유지 | `DEV`가 Scope Locked 상태에서 `DEV→TEST` `send` 발행(`pending_approval`) | 승인 전에는 `DEV` 세션의 `AllowedWritePaths`가 조기 해제되지 않음 |
| **HUB-SC-04** | 후속 `send` 승인 시 이전 모드 Lock 해제 | `DEV→TEST` 메시지가 승인(`sent`)됨 | 최신 `sent` 수신자가 `TEST`로 이동함에 따라 `DEV` 세션의 Scope Lock 재계산·해제 |
| **HUB-SC-05** | 스레드 `Close` 시 Scope Lock 해제 | `DEV`에 바인딩된 스레드를 `CloseThread` 호출 | 해당 스레드의 `targets`가 제외되어 `DEV` 세션 Scope Lock 해제 |
| **HUB-SC-06** | 스레드 `Reopen` 시 Scope Lock 재바인딩 | `Close`로 Lock이 해제된 스레드(최신 `sent`가 `DEV`이고 `targets` 보유)에 `ReopenThread` 호출 | 활성 `DEV` 세션의 `AllowedWritePaths`에 해당 스레드의 `targets`가 즉시 복원·바인딩됨 |
| **HUB-SC-07** | 멀티 스레드 Scope Lock 조기 해제 방지 | 스레드 A(`targets: [a.go]`)와 스레드 B(`targets: [b.go]`)가 동시에 `DEV`에 배정된 상태에서 A만 `CloseThread` 또는 `DEV→TEST` 후속 `send` 승인(`sent`) | `DEV` 세션에서 `a.go`만 제외되고 `b.go` Lock은 그대로 유지됨 |

### 1.3 수동 `Close`/`Reopen`, 삭제 및 레거시 DB 호환

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **HUB-CL-01** | `Close` / `Reopen` 수동 토글 | `open` 스레드 `CloseThread` → `ReopenThread` | `status`가 `closed`(`closed_by`, `closed_at` 기록) → `open`으로 정상 토글 |
| **HUB-CL-02** | `Close` 시 잔여 `pending_approval` 보존 | `pending_approval` 메시지가 남은 스레드에 `CloseThread` 호출 | 스레드만 `closed`로 변경, 메시지는 `rejected`로 자동 변경되지 않고 `pending_approval` 유지 |
| **HUB-CL-03** | `closed` 스레드에 후속 `send` 시 자동 재오픈 미발생 | `closed` 스레드에 `Send(ThreadID: rootID)` 호출 | 메시지는 `pending_approval`로 생성되나 스레드 상태는 `closed` 그대로 유지 |
| **HUB-DL-01** | 스레드 단위 삭제 (`DeleteThread`) | 메시지 2건 + 보드 파일 + Scope Lock이 있는 스레드 삭제 | `handoff_transitions`, `handoff_tickets`, `handoff_threads` 행 및 `.guard/board/<root_id>.md` 삭제, 관련 세션 Scope Lock 재계산·해제 |
| **HUB-DL-02** | 개별 메시지 삭제 — 잔여 메시지 존재 | 메시지 2건인 스레드에서 1건 `DeleteMessage` | 해당 메시지·전이 행만 삭제, `deletedRootID == rootID` 반환, `GetThreadState(rootID)` 정상 존재 및 보드 파일 유지, Scope Lock 재계산 |
| **HUB-DL-03** | 개별 메시지 삭제 — 마지막 메시지 삭제 | 메시지 1건뿐인 스레드에서 `DeleteMessage` | `deletedRootID == rootID` 반환, `GetThreadState(rootID)` `ErrNotFound` 및 보드 파일(`.guard/board/<root_id>.md`) 동시 삭제, Scope Lock 해제 |
| **HUB-DL-04** | Path Traversal 및 비정상 ID 거부 | `CloseThread`, `ReopenThread`, `DeleteThread`, `DeleteMessage`, `BoardWriter.Delete`에 `../evil` 등 비정상 ID 전달 | 모두 `ErrInvalidItem` 반환, 워크스페이스 외부 및 정상 보드 파일 미삭제 |
| **HUB-LG-01** | 레거시 DB 상태 Read-time 정규화 | SQLite에 직접 `pending`, `approved`, `queued`, `delivered`, `in_progress`, `waiting_response`, `resolved`, `cancelled`, `acked` 행 삽입 후 조회 | `pending`→`pending_approval`, 나머지 8종→`sent`로 정규화 반환 |
| **HUB-LG-02** | `handoff_threads` 누락 레거시 스레드 판정 | `handoff_threads` 행 없이 ① 모든 티켓이 terminal(`resolved`/`cancelled`/`rejected`/`acked`)인 스레드, ② 비종결 티켓이 포함된 스레드 조회 | ① `status == closed`, ② `status == open`, `subject`는 최초 메시지 `summary` 폴백 |

### 1.4 `Watcher` v3 `sent` 감지 (Reactive Wakeup)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **HUB-WT-01** | `sent` 메시지 감지 및 작업 지시서 반환 | `Watch` 대기 중 대상 모드로 `Approve`(`sent`) 발생 | 감지 즉시 해당 `HandoffItem`(`Summary`, `References`, `Targets`, `Payload`) 및 렌더링된 출력 반환 |
| **HUB-WT-02** | 중복 기상 방지 (동일 인스턴스 재호출) | 동일 `Watcher` 인스턴스로 첫 번째 `sent` 메시지 M1을 수신한 뒤 `Watch` 재호출 | 이미 소비한 M1으로 재기상하지 않고 대기하다가 신규 `sent` 메시지 M2 도착 시 M2만 반환 (M2 미도착 시 `ErrWatchTimeout`) |
| **HUB-WT-03** | `pending_approval`·`closed` 스레드 무시 | 미승인 메시지 생성 또는 `closed` 스레드 존재 상태에서 `Watch` | 타임아웃까지 기상하지 않고 `ErrWatchTimeout` 반환 |

---

## 2. Web Control Tower 백엔드 테스트 시나리오 (`internal/adapters/web/`)

### 2.1 Storage 레이어 (`internal/adapters/web/internal/storage/storage_test.go`)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **BE-ST-01** | `CloseThread` / `ReopenThread` 위임 | 유효한 `rootID`로 `CloseThread` → `ReopenThread` | `schema.ThreadStateResponse`의 `status`가 `closed` → `open` 반환 |
| **BE-ST-02** | `DeleteThread` / `DeleteMessage` 위임 | 존재하는 스레드/메시지(잔여 메시지 유/무) 삭제 및 미존재 ID 삭제 | `DeleteMessage`는 잔여 메시지 유무와 무관하게 삭제된 메시지의 `rootID`를 반환(마지막 메시지 삭제 시 `GetThreadState` 미존재로 구분), 미존재 ID는 `contract.ErrNotFound` 매핑 |
| **BE-ST-03** | `ListThreadStates` / `GetThreadState` | 복수 스레드(open/closed) 존재 시 조회 | `root_id`별 `ThreadStateResponse` 맵 및 단건 정확히 반환 |

### 2.2 Service 레이어 (`internal/adapters/web/internal/service/service_test.go`)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **BE-SV-01** | `Overview` 카운트 집계 | `open` 2건(중 1건 `pending_approval`), `closed` 1건 | `active_threads_count == 2`, `closed_threads_count == 1`, `pending_approval_count == 1` |
| **BE-SV-02** | `ListThreads` 3단 메일함 필터링 및 경계 케이스 | ① `box = "open" \| "pending_approval" \| "closed"`<br>② `closed` 스레드에 `pending_approval` 메시지 잔존 시 각 `box` 조회<br>③ 빈 `box`, 레거시 `box="active"`, 잘못된 `box="invalid"`, `box`+`to_mode` 조합 | ① 각 메일함 조건 스레드만 `updated_at DESC` 반환(`thread_status` 포함)<br>② `closed`+`pending_approval` 스레드는 `box=pending_approval` 및 `box=closed`에 노출되고 `box=open`에서는 제외<br>③ 빈 `box` 및 `box="active"`는 `open`과 동일 동작, `box="invalid"`는 `contract.ErrInvalidInput` 반환, `box`+`to_mode` 교집합 필터링 |
| **BE-SV-03** | `GetThread` 메시지 `created_at DESC` 정렬 | 동일 스레드 내 시간순 3건의 메시지 존재 | `messages` 배열이 **최신 메시지 상단(`created_at DESC`)**으로 반환, `thread_status`/`closed_by`/`closed_at` 포함 |
| **BE-SV-04** | 스레드 `Close`/`Reopen`/`Delete` 및 메시지 `Delete` SSE 알림 | 성공 시 / repo 에러 반환 시 각각 호출 | 성공 시 `EventBroker.Notify()` 1회 호출, 실패 시 동일 에러 전파 및 `Notify()` 미호출 |
| **BE-SV-05** | `EventBroker` 스레드 상태 변경 diff 감지 | 메시지 목록 변경 없이 스레드 `status`만 `open → closed`로 변경 | `handoffs_updated` SSE 이벤트에 해당 `root_id`가 `updated_root_ids`로 브로드캐스트됨 |

### 2.3 API 통합·계약 레이어 (`internal/adapters/web/api_contract_test.go`)

| ID | 시나리오 | 요청 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **BE-API-01** | 스레드 닫기/다시 열기 | `POST /api/threads/{rootId}/close` → `POST /api/threads/{rootId}/reopen` | 각 `200 OK`, `status: "closed"` → `"open"` JSON 반환 |
| **BE-API-02** | 스레드 삭제 | `DELETE /api/threads/{rootId}` | `200 OK`, `DeleteResponse{deleted_id: rootId}`, 이후 `GET /api/threads/{rootId}` → `404` |
| **BE-API-03** | 개별 메시지 삭제 | `DELETE /api/messages/{id}` (다건 스레드 / 단건 스레드) | `200 OK`, 단건 스레드 마지막 메시지 삭제 시 스레드도 `404` 확인 |
| **BE-API-04** | 미존재 리소스 에러 매핑 | 미존재 `rootId`/`id`로 `close`, `reopen`, `DELETE` 요청 | `404 Not Found` (`code: "NOT_FOUND"`) |
| **BE-API-05** | `SendMessage` `thread_id` 미존재 거부 | `POST /api/messages`에 없는 `thread_id` 전달 | `404 Not Found` (`code: "NOT_FOUND"`) |
| **BE-API-06** | 레거시 엔드포인트 제거 확인 | `POST /api/messages/{id}/{ask,reply,resolve,cancel}` 호출 | `/api/` catch-all 라우터에 의해 `404 Not Found` + `code: "NOT_FOUND"` 반환 |
| **BE-API-07** | Path Traversal / 잘못된 `box` 입력 거부 | `POST /api/threads/..%2Fevil/close`, `DELETE /api/threads/..%2Fevil`, `GET /api/threads?box=invalid` 요청 | `400 Bad Request` (`code: "INVALID_INPUT"`) 반환 |

---

## 3. 어댑터(`launcher` · `hook` · `tui`) · CLI · E2E 테스트 시나리오

| ID | 대상 파일 | 시나리오 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **LCH-01** | `internal/adapters/launcher/*_test.go` | 오프라인 승인 후 세션 부트스트랩 `SyncSessionScope` 바인딩 | `DEV` 세션 시작 전에 `targets` 포함 메시지가 `sent`로 승인된 상태에서 런처가 세션을 부트스트랩하면 `SyncSessionScope`가 실행되어 세션의 `AllowedWritePaths`에 `targets`가 자동 바인딩되고 초기 `Inbox` 알림이 기록됨 |
| **HOK-01** | `internal/adapters/hook/*_test.go` | `Inbox` 기반 최신 `sent` 주입 및 중복 방지 | 훅 핸들러가 `Inbox`에서 최신 `sent` 메시지를 조회해 에이전트에 주입하고, `deliveredSet`으로 동일 메시지 재주입을 방지하며, `closed` 스레드 메시지는 주입하지 않음 |
| **TUI-01** | `internal/adapters/tui/tui_test.go`<br>`handoff_ux_blackbox_test.go` | 승인 모달 `[Enter]` 승인 (온라인/오프라인) 및 `[x]` 반려 | 온라인·오프라인 모두 `sent`로 전이, 반려는 `rejected`로 전이, 비대기 티켓에 모달 미노출 |
| **E2E-01** | `test/e2e/web_api_test.go` | Web API 전체 흐름 (`send` → `approve(sent)` → `close` → `reopen` → `delete` + SIGTERM) | 승인 후 `status == "sent"`, `scope_locked == true`, 스레드 `close` 시 Scope Lock 해제 및 `reopen` 시 복원 확인 |
| **E2E-02** | `test/e2e/handoff_*_test.go` | v3 CLI (`send --thread`, `inbox`, `close`, `reopen`, `delete --thread/--message`) 및 레거시 서브커맨드(`ack`, `start`, `resolve`, `cancel`) 제거 | v3 명령 정상 동작 및 레거시 서브커맨드 실행 시 오류 반환 |
| **E2E-03** | `test/e2e/web_api_test.go` | `guard-web` 심볼릭 링크 워크스페이스 정규화 (`EvalSymlinks`) 회귀 검증 | 실제 경로로 등록된 활성 세션과 심볼릭 링크 경로로 기동한 `guard-web` 서버가 동일 워크스페이스로 매칭되어 승인 시 즉시 Scope Lock 및 `.inbox` Push 동작 |

---

## 4. 프론트엔드 테스트 시나리오 (`web/src/`)

### 4.1 API 클라이언트 (`web/src/api/guardApi.test.ts`)

| ID | 시나리오 | 입력 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **FE-API-01** | `closeThread` / `reopenThread` | `api.closeThread('hnd-1')`, `api.reopenThread('hnd-1')` | `POST /api/threads/hnd-1/close`, `POST /api/threads/hnd-1/reopen` 호출 및 `ThreadStateResponse` 반환 |
| **FE-API-02** | `deleteThread` / `deleteMessage` | `api.deleteThread('hnd-1')`, `api.deleteMessage('msg-1')` | `DELETE /api/threads/hnd-1`, `DELETE /api/messages/msg-1` 호출 및 `DeleteResponse` 반환 |
| **FE-API-03** | `listThreads` 3단 메일함 쿼리 | `api.listThreads({ box: 'open' | 'pending_approval' | 'closed' })` | 정확한 쿼리스트링(`?box=...`) 전송 |
| **FE-API-04** | 에러 응답 매핑 | `404 NOT_FOUND` 반환 | `ApiErrorShape` (`status: 404`, `code: 'NOT_FOUND'`)로 reject |

### 4.2 Pinia Store (`web/src/stores/stores.test.ts`)

| ID | 시나리오 | 입력 / 사전 조건 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **FE-ST-01** | 3단 메일함 필터 전환 | `setBoxFilter('open')`, `'pending_approval'`, `'closed'` | `boxFilter` 갱신 및 `api.listThreads({ box })` 재조회 |
| **FE-ST-02** | `closeThread` / `reopenThread` | 선택된 스레드 상태에서 호출 | API 호출, 진행 중 `actionPendingId === rootId` → 완료 후 `null`, 개요·목록·상세 재조회 |
| **FE-ST-03** | `deleteThread` | 선택된 스레드 삭제 | `api.deleteThread(rootId)` 호출, `selectedRootId`/`selectedThread` 초기화, 개요·목록 재조회 |
| **FE-ST-04** | `deleteMessage` (일반 / 마지막 메시지) | 메시지 삭제 후 `DeleteResponse` 반환 (마지막 메시지 삭제 후 `getThread`가 `404` reject 반환 포함) | `api.deleteMessage(id)` 호출, 개요·목록 재조회; 마지막 메시지 삭제 후 `getThread` `404` 시 `selectedRootId === null && selectedThread === null` 및 `store.error === null`(에러 배너 미노출) |
| **FE-ST-05** | 실패 시 에러 처리 | API reject 발생 | `store.error` 설정 및 `actionPendingId === null` 복구 |

### 4.3 UI 컴포넌트 & 앱 통합 (`web/src/App.test.ts`)

| ID | 시나리오 | 조건 / 사용자 액션 | 기대 결과 |
| :--- | :--- | :--- | :--- |
| **FE-UI-01** | 좌측 사이드바 3단 메일함 | 초기 렌더링 (`overview` 로드) | `받은 편지함 (Open)` · `승인 대기` · `종료됨 (Closed)` 3개 메일함 및 각 카운트(`active_threads_count`, `pending_approval_count`, `closed_threads_count`) 노출 |
| **FE-UI-02** | 발신/수신 모드명 단독 표기 및 폴백 | ① `from: { mode: 'review', session_id: 'a363ec6d' }`, `to: { mode: 'plan', session_id: '2f9511e3' }`<br>② `mode`가 비어 있고 `session_id: 'sess-99'`만 존재 | ① 목록·상세 모두 괄호 세션 ID 없이 **`REVIEW → PLAN`** 표기, `title` 툴팁으로 세션 ID 제공<br>② `mode` 누락 노드는 `session_id`(`sess-99`)로 폴백 표기 |
| **FE-UI-03** | 스레드 상단 툴바 상태 토글 | `thread_status === 'open'` vs `'closed'` 상세 진입 | `open` 시 `스레드 닫기` 버튼 클릭 → `closeThread` 호출; `closed` 시 `다시 열기` 버튼 클릭 → `reopenThread` 호출 |
| **FE-UI-04** | 스레드 삭제 확인 모달 | 상단 툴바 `삭제` 클릭 → 확인 모달 취소 / 확인 | 취소 시 `deleteThread` 미호출; 확인 시 `deleteThread(rootId)` 호출 및 목록 뷰 복귀 |
| **FE-UI-05** | 메시지 카드 액션 버튼 (3-상태) | `pending_approval`, `sent`, `rejected` 메시지 렌더링 | `pending_approval`: `승인`·`반려` + `삭제` 노출; `sent`/`rejected`: `승인`/`반려`/`완료`/`취소` 미노출, 개별 `삭제` 버튼만 노출 |
| **FE-UI-06** | 개별 메시지 삭제 확인 모달 (취소 / 확인) | 메시지 카드 우측 `삭제` 클릭 → 모달 취소 / 확인 각각 테스트 | 취소 시 `deleteMessage` 미호출 및 모달 닫힘; 확인 시 `deleteMessage(message.id)` 호출 및 모달 닫힘 |
| **FE-UI-07** | 메시지 타래 최신 상단 렌더링 | `messages` 배열(`created_at DESC`) 전달 | 최상단 카드가 최신 `pending_approval` 메시지로 렌더링되어 스크롤 없이 승인/반려 가능 |
| **FE-UI-08** | 레거시 상태값 표시 정규화 | `status: 'delivered'`, `'queued'`, `'in_progress'`, `'resolved'` 등 레거시 메시지 렌더링 | 표시 유틸이 모두 `전송됨 (SENT)` 배지로 매핑하고 `승인`/`반려` 액션 버튼 미노출 |

---

## 5. 최종 검증 게이트 (Stage 2 완료 기준)

```bash
go test -race ./...
make test-frontend
make gate-fast
make lint-frontend
make contract-check-frontend
make contract-check-web
```

모든 게이트 통과 후 Stage 3 `REVIEW`로 검증 완료 핸드오프를 발행한다.
