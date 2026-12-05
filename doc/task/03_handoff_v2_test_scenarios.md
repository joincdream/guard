# [handoff_v2_test_scenarios.md] Handoff v2 QA 블랙박스 테스트 시나리오 명세서

- **작성일**: 2026-11-29
- **대상 티켓**: `hnd-20261129-2350c870` (`DEV(0413fbff)` → `TEST`)
- **기준 설계서**:
  - [13_handoff_v2_ticket_design.md](../13_handoff_v2_ticket_design.md) (FR-1 ~ FR-10, 6.2 불변식, 7절 Go 계약)
  - [14_plan_dev_contract_boundary_design.md](../14_plan_dev_contract_boundary_design.md)
  - [handoff_v2_dev_plan.md](./handoff_v2_dev_plan.md)
- **구현 대상 테스트 파일**: `internal/hub/handoff/v2_blackbox_test.go` (`package handoff_test`)

---

## 1. QA 테스트 원칙 (Strict QA Rules)

1. **결함 탐지 최우선**: 테스트 통과가 목표가 아니라 설계서·계약·불변식 대비 결함(FAIL)을 최대한 찾아내는 것이 목표다.
2. **우회·왜곡 절대 금지**:
   - 테스트를 통과시키기 위한 임의 폴백, 에러 무시(`_ = err`), 완화 단언, 구현체에 맞춘 기대값 하향 조정(하드코딩)을 금지한다.
   - 모든 에러 검증은 `err != nil` 수준이 아니라 계약된 Sentinel Error(`errors.Is(err, handoff.Err...)`)로 엄격히 단언한다.
3. **블랙박스 경계 준수**: 외부 패키지(`package handoff_test`)로 작성하여 `model.go` / `contract.go`의 공개 계약만 호출한다.
4. **격리 및 동시성 검증**: 모든 테스트는 `t.TempDir()`로 DB·보드·세션을 완전 격리하며, 동시성 시나리오는 `go test -race` 통과를 필수 조건으로 한다.

---

## 2. 영역별 테스트 시나리오 (FR-1 ~ FR-10)

### 2.1 순수 함수 & 8단계 상태 머신 (`TC-V2-PURE`)

| TC-ID | 대상 함수 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-V2-PURE-01` | `ValidateStatusTransition` | 정상+예외 | 8종 상태의 **64개 `(from, to)` 전체 조합** 전수 검사 | 설계서 2.2/2.3절 허용 전이만 `nil`, 나머지 모든 전이(`queued→resolved`, `pending_approval→in_progress`, `pending_approval→resolved`, `waiting_response→resolved`, 종료 3종에서의 모든 출구, 자기 전이 `X→X`)는 `errors.Is(err, ErrInvalidTransition)` |
| `TC-V2-PURE-02` | `ValidateStatusTransition` | 엣지 | 빈 문자열 `""`, 미정의 상태 `"unknown"`, 대문자 `"QUEUED"` 전달 | 모두 `ErrInvalidTransition` 반환 |
| `TC-V2-PURE-03` | `NormalizeLegacyStatus` | 정상+엣지 | v1 상태(`pending`, `approved`×`hasAssignedSession` true/false, `acked`) + v2 8종 상태 + 미정의 문자열 | `pending→pending_approval`, `approved+false→queued`, `approved+true→delivered`, `acked→resolved`, v2 8종은 불변 유지 |
| `TC-V2-PURE-04` | `ShouldApplyScopeLock` | 정상+커스텀 | `task`/`fix` + non-empty `Targets` + 쓰기 모드(`DEV`, `ALL`, 커스텀 쓰기 모드 `DOCS`, 대소문자 혼용 `"dev"`, `"Docs"`) | `true` 반환 |
| `TC-V2-PURE-05` | `ShouldApplyScopeLock` | 예외+엣지 | (a) `verify`/`review`/`reply` + `Targets` + `DEV`, (b) `task` + `Targets=nil`/`[]string{}`/`[]string{"  "}`, (c) `fix` + `Targets` + 읽기 모드(`PLAN`, `TEST`, `writableModes` 미포함 커스텀 모드 `REVIEW`) | 모든 케이스 `false` 반환 |
| `TC-V2-PURE-06` | `FormatEnvelope` | 정상 | 5종 유형(`task`, `verify`, `fix`, `review`, `reply`)별 `HandoffDetails` 채워서 `scopeLocked=true/false` 렌더링 | `ID`, `Type`, `Status`, `BoardPath` 포인터(`@.guard/board/<root_id>.md`), 유형별 구조화 필드, 다음 액션 CLI 힌트 포함; `scopeLocked=true`일 때만 `Scope Locked` 표기 |
| `TC-V2-PURE-07` | `FormatEnvelope` | 예외 | 필수 필드 누락(`ID=""`, `Type=""`, `Summary=""`, `Summary="   "`) | `errors.Is(err, ErrInvalidItem)` 반환 |

---

### 2.2 SQLite WAL Store & 트랜잭션 원자성 (`TC-V2-STORE`)

| TC-ID | 관련 FR | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :---: | :--- | :--- |
| `TC-V2-STORE-01` | FR-1 | 정상 | `NewSQLiteStore` 생성 후 `Create` → `Get` 라운드트립 (`Details`, `References`, `Targets`, `Resolution`, `History`, `BoardPath`, `RootID`, `ParentID`, `WaitingForID` 전체 포함) | 모든 필드 무손실 일치, WAL 모드 활성화(`state.db-wal` 또는 `PRAGMA journal_mode=wal`) 확인 |
| `TC-V2-STORE-02` | FR-1 | 예외 | (a) 존재하지 않는 ID `Get`, (b) 동일 ID로 `Create` 중복 호출 | (a) `ErrNotFound`, (b) 에러 반환 및 기존 레코드 무훼손 |
| `TC-V2-STORE-03` | FR-1 | 정상+엣지 | `List(ListFilter)` 필터 조합(`Status`, `RootID`, `ParentID`, `ToMode`, `ToSessionID`, `OnlyActive=true`) 및 `ListThread(rootID)` | `OnlyActive=true` 시 `resolved`/`rejected`/`cancelled` 완전 제외; `ListThread`는 해당 `rootID` 스레드(루트+자식+손자)만 반환하고 타 스레드 혼입 0건 |
| `TC-V2-STORE-04` | FR-2/8 | 예외/롤백 | `Transition`에서 (a) 금지 전이 시도, (b) `mutate` 콜백이 에러 반환, (c) 존재하지 않는 ID | (a) `ErrInvalidTransition`, (b) 콜백 에러 반환 + **DB 상태 및 `handoff_transitions` 완전 롤백**, (c) `ErrNotFound` |
| `TC-V2-STORE-05` | FR-6 | 정상 | `CreateChildAndWaitParent`: `in_progress` 부모에 자식 티켓 생성 | 단일 트랜잭션으로 자식 생성 + 부모 `waiting_response`(`WaitingForID==child.ID`) + 부모/자식 양쪽 `History` 증가 |
| `TC-V2-STORE-06` | FR-6 | 예외/롤백 | `CreateChildAndWaitParent`: 부모가 `in_progress`가 아닌 7개 상태(`pending_approval`, `queued`, `delivered`, `waiting_response`, `resolved`, `rejected`, `cancelled`) 및 미존재 ID로 호출 | 7개 상태는 `ErrParentNotActive`, 미존재는 `ErrNotFound` 반환; **실패 시 자식 티켓이 DB에 절대 잔존하지 않음(원자적 롤백)** |
| `TC-V2-STORE-07` | FR-7 | 정상+엣지 | `ResolveAndWakeParent`: (a) `waiting_response` 부모(`WaitingForID==child.ID`)가 있는 자식 Resolve, (b) 부모가 없는 루트 티켓 Resolve, (c) 부모가 이미 `cancelled`이거나 `WaitingForID != child.ID`인 자식 Resolve | (a) 자식 `resolved` + `wokenParent != nil` & 부모 상태 `delivered`, (b) `wokenParent == nil`, (c) 자식은 `resolved`되되 **부모 상태 미변경(`wokenParent == nil`)** |
| `TC-V2-STORE-08` | FR-7 | 예외 | 이미 종료된 티켓(`resolved`/`rejected`/`cancelled`)에 `ResolveAndWakeParent` 재호출 | `ErrInvalidTransition` 반환 및 기존 `Resolution` 무변경 |
| `TC-V2-STORE-09` | FR-4 | 동시성/레이스 | 동일 모드의 `queued` 티켓 10건 생성 후 10개 고루틴이 서로 다른 `sessionID`로 동시에 `ClaimQueuedForMode` 호출 | 에러 0건(`SQLITE_BUSY` 없음), **10건 모두 정확히 1개 세션에만 중복 없이 배정**, 타 모드·`pending_approval` 티켓은 미클레임 |

---

### 2.3 Append-Only Markdown `BoardWriter` (`TC-V2-BOARD`)

| TC-ID | 관련 FR/불변식 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :---: | :--- | :--- |
| `TC-V2-BOARD-01` | 불변식 2 | 정상 | 동일 `rootID`에 3회 연속 `Append` 후 매 회차 파일 전체 바이트 스냅샷 비교 | N회차 파일 내용이 **(N-1)회차 바이트를 정확히 접두사(prefix)로 보존**(기존 내용 덮어쓰기/삭제 0바이트) |
| `TC-V2-BOARD-02` | 보안/경계 | 예외 | `BoardPath` 및 `Append`에 경로 탐색/불법 ID(`"../escape"`, `"/etc/passwd"`, `"a/b"`, `""`, `"   "`) 전달 | 에러(`ErrInvalidItem` 등) 반환 및 `boardDir` 외부에 파일 미생성 |
| `TC-V2-BOARD-03` | 불변식 2 | 동시성/레이스 | 20개 고루틴이 동일 `rootID` 보드에 고유 마커(`NOTE-00`~`NOTE-19`)를 동시 `Append` | 에러 0건, 최종 보드 파일에 20개 마커 모두 무손실 존재 |
| `TC-V2-BOARD-04` | 에러 계약 | 예외 | 읽기 전용 디렉토리(`0500`)를 `boardDir`로 지정 후 `Append` 호출 | `errors.Is(err, ErrBoardWriteFailed)` 반환 |

---

### 2.4 `Coordinator` 라이프사이클, Scope Lock & 예외 (`TC-V2-COORD`)

| TC-ID | 관련 FR | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :---: | :--- | :--- |
| `TC-V2-COORD-01` | FR-1 | 정상 | 루트 티켓 `Send` → 자식 티켓 `Send(ParentID=root.ID)` → 손자 티켓 `Send(ParentID=child.ID)` | 3건 모두 동일한 `RootID == root.ID` 및 동일 `BoardPath` 공유, 보드 파일에 3건 로그 순차 Append |
| `TC-V2-COORD-02` | FR-1 | 예외 | `Send`: (a) `Summary=""` / `"  "`, (b) 잘못된 `Type="invalid"`, (c) 미등록 `To.Mode="unknown"`, (d) 안전하지 않은 `To.SessionID="../evil"`, (e) 미존재 `ParentID="hnd-00000000-00000000"` | (a)~(d) `ErrInvalidItem`, (e) `ErrNotFound`; 실패 시 DB 및 보드 파일 모두 미생성 |
| `TC-V2-COORD-03` | FR-2 | 정상 | `Approve`: (a) 동일 워크스페이스 활성 `DEV` 세션 존재 + `TypeFix` + `Targets=["a.go"]`, (b) 활성 세션 없음(또는 타 워크스페이스/종료 PID 세션만 존재) | (a) `StatusDelivered`, `Buffered=false`, `ScopeLocked=true`, `.inbox` 파일 기록, `Session.AllowedWritePaths==["a.go"]`; (b) `StatusQueued`, `Buffered=true`, `ScopeLocked=false` |
| `TC-V2-COORD-04` | FR-2 | 예외 | `Approve`: `pending_approval` 외 상태(`queued`, `delivered`, `in_progress`, `resolved`, `rejected`, `cancelled`) 및 미존재 ID | 각각 `ErrInvalidTransition`, `ErrNotFound` |
| `TC-V2-COORD-05` | FR-4 | 정상+커스텀 | `knownModes`에 커스텀 모드(`"REVIEW"`, `"DOCS"`) 포함 후 해당 모드로 `queued` 티켓 생성 → `ConsumeQueuedForMode` 호출 | 커스텀 모드 `queued` 티켓 정상 `delivered` 전이, `To.SessionID` 바인딩, 인박스 기록 |
| `TC-V2-COORD-06` | FR-4 | 예외 | `ConsumeQueuedForMode`: (a) 미등록 모드 `"ghost"`, (b) 불법 `sessionID` (`""`, `"../bad"`) | (a) `ErrInvalidItem`, (b) `ErrInvalidSessionID` |
| `TC-V2-COORD-07` | FR-5 | 정상+멱등 | `Start`: `delivered → in_progress` 전이 및 `Session.ActiveHandoffID` 갱신 후, 동일 세션으로 `Start` 재호출 | 1차 `in_progress` 및 `ActiveHandoffID == id`; 2차 재호출 시 멱등(`in_progress` 유지, 에러 없음) |
| `TC-V2-COORD-08` | FR-5 | 예외 | `Start`: (a) `pending_approval`/`queued`/`resolved`/`rejected`/`cancelled` 상태에서 호출, (b) 티켓이 `sess-A`에 배정됐는데 `sess-B`로 `Start` 시도 | (a) `ErrInvalidTransition`, (b) 소유 세션 불일치 거부(에러 반환) 및 상태 미변경 |
| `TC-V2-COORD-09` | FR-6 | 정상+예외 | `Ask`: (a) `in_progress` 부모에 대해 질의 발행, (b) `delivered`(미착수)/`waiting_response`/`resolved` 부모에 대해 발행, (c) 빈 `Summary` 또는 미등록 `To.Mode`로 발행 | (a) 부모 `waiting_response`(`WaitingForID==child.ID`) + 자식 `TypeReview` + 루트 보드 Append; (b) `ErrParentNotActive` + 자식 미생성; (c) `ErrInvalidItem` + **부모 상태 `in_progress` 유지(롤백)** |
| `TC-V2-COORD-10` | FR-7 | 정상(핑퐁) | `PLAN→DEV(T1)` `Start` → `DEV→PLAN(T2)` `Ask` → `Approve(T2)` → `PLAN`이 `Resolve(T2)` | `T2`가 `resolved`되고 `T1`이 자동으로 `delivered` 복귀 + `DEV` 세션 `.inbox`에 `T2` 회신 Envelope 전달 + 루트 보드에 전체 라운드 기록 |
| `TC-V2-COORD-11` | FR-7 | 정상+엣지(Scope Lock 재계산) | 동일 `DEV` 세션에 Scope-Locked 티켓 2건(`T1: ["a.go"]`, `T2: ["b.go"]`) 동시 활성 상태에서 `T1`만 `Resolve` 후 이어서 `T2`도 `Resolve` | `T1` 종료 직후 `Session.AllowedWritePaths`가 **`["b.go"]`로 정확히 재계산**(`a.go` 제거, `b.go` 유지); `T2` 종료 후 빈 슬라이스로 완전 해제 |
| `TC-V2-COORD-12` | FR-7 | 정상(`Reply`+`ForwardTo`) | `Reply(ForwardTo=TEST, ForwardType=verify, ForwardDetails=...)` 호출 | 원 티켓 `resolved` + `Forwarded != nil`(동일 `RootID`, `ParentID==원티켓`, `TypeVerify`) + 루트 보드에 양쪽 기록 |
| `TC-V2-COORD-13` | FR-7 | 예외 | `Resolve` / `Reply`를 `pending_approval`, `queued`, `resolved`, `rejected`, `cancelled` 상태에서 호출 | 모두 `ErrInvalidTransition` 반환 |
| `TC-V2-COORD-14` | FR-8 | 정상+예외 | `Reject`: `pending_approval`/`delivered`에서는 `rejected` + `RejectReason` 기록; `queued`/`in_progress`/`resolved`/`cancelled`에서는 `ErrInvalidTransition` | 허용 상태만 성공, 금지 상태는 `ErrInvalidTransition` |
| `TC-V2-COORD-15` | FR-8 | 정상+예외 | `Cancel`: (a) Scope-Locked `in_progress` 티켓 취소 시 `cancelled` + Scope Lock 해제/재계산, (b) `resolved`/`rejected`/`cancelled` 상태에서 취소 시도 | (a) `cancelled` + `AllowedWritePaths` 해제, (b) `ErrInvalidTransition` |

---

### 2.5 `TrustPolicy` 자동 승인 & 보안 불변식 (`TC-V2-TRUST`, FR-3)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-V2-TRUST-01` | 정상(기본값) | 빈 `TrustPolicy{}` (`DefaultApproval=""`)로 `Send` | `StatusPendingApproval` 유지 (자동 승인 미발생) |
| `TC-V2-TRUST-02` | 정상(규칙 매칭) | `AutoApproveRules: [{From:"dev", To:"test", Type:"verify"}]` 설정 후 (a) 일치하는 `DEV→TEST verify` `Send`, (b) `From` 불일치(`PLAN→TEST verify`), (c) `Type` 불일치(`DEV→TEST task`) | (a) 자동 승인되어 `delivered`(세션 있음) 또는 `queued`(세션 없음), (b)(c) `pending_approval` 유지 |
| `TC-V2-TRUST-03` | 보안 불변식 | `DefaultApproval: "auto"` + `RequireManualIfScopeLock: true` 설정 후 (a) `DEV` 대상 `fix` + `Targets: ["a.go"]` `Send`, (b) `DEV` 대상 `fix` + `Targets: nil` `Send`, (c) `TEST` 대상 `verify` + `Targets: ["a.go"]` `Send` | **(a) Scope Lock 대상이므로 반드시 `pending_approval` 강제**, (b)(c) Scope Lock 비대상이므로 자동 승인 허용 |
| `TC-V2-TRUST-04` | 보안 불변식 | `AutoApproveRules: [{From:"plan", To:"dev", Type:"task"}]` + `RequireManualIfScopeLock: true` 명시 규칙 충돌 시 `Targets: ["x.go"]` 포함 `Send` | 명시 규칙보다 `RequireManualIfScopeLock`이 우선하여 **`pending_approval` 강제** |

---

### 2.6 `Hook` 무프롬프트 수신 & `Watcher` (`TC-V2-HOOK`, `TC-V2-WATCH`, FR-9)

| TC-ID | 대상 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-V2-HOOK-01` | `hook.Handler.HandleEvent` | 정상 | 활성 세션에 `delivered` 티켓 1건 배치 후 `SessionStart` / `PreInvocation` 이벤트 호출 | stdout JSON `injectSteps`에 Envelope v2 포함, 티켓 상태 `in_progress` 전이, `Session.DeliveredHandoffIDs`에 ID 추가, `ActiveHandoffID` 갱신 |
| `TC-V2-HOOK-02` | `hook.Handler.HandleEvent` | 멱등/중복방지 | `TC-V2-HOOK-01` 직후 동일 세션에서 `PreInvocation` 재호출 | 이미 주입된 티켓은 **재주입되지 않음** (`injectSteps` 0건) |
| `TC-V2-HOOK-03` | `hook.Handler.HandleEvent` | 보안/격리 | 동일 세션 대상 `pending_approval`, `queued` 티켓 및 타 세션 대상 `delivered` 티켓만 존재할 때 `PreInvocation` 호출 | `injectSteps` 0건, 어떤 티켓 상태도 변경되지 않음 |
| `TC-V2-HOOK-04` | `hook.Handler.HandleEvent` | 불변식 4(핫패스) | `state.db` 파일이 없거나 손상된 바이트(`"corrupted"`)가 기록된 상태에서 `PreToolUse` 이벤트 호출 | `PreToolUse` 정책 판정이 에러 없이 정상 동작 (SQLite 미의존) |
| `TC-V2-WATCH-01` | `Watcher.Watch` | 정상(즉시) | 세션에 이미 `delivered` 티켓 존재 시 `Watch` 호출 | 즉시 `in_progress` 전이된 티켓 + Envelope v2 반환 (`err == nil`) |
| `TC-V2-WATCH-02` | `Watcher.Watch` | 정상(비동기 기상) | `Watch` 시작 후 100ms 뒤 별도 고루틴이 `Approve` 실행 → `delivered` 전이 | 타임아웃 전 즉시 기상하여 해당 티켓 + Envelope 반환 |
| `TC-V2-WATCH-03` | `Watcher.Watch` | 예외/격리 | `pending_approval`, `queued`, 타 세션 `delivered` 티켓만 존재하는 상태에서 짧은 `Timeout`(200ms)으로 `Watch` 호출 | 절대 기상하지 않고 만료 시 **`errors.Is(err, ErrWatchTimeout)` 반환** |
| `TC-V2-WATCH-04` | `Watcher.Watch` | 예외(취소) | `Timeout=5s`로 `Watch` 시작 후 100ms 뒤 `cancel()` 호출 | 즉시 종료(`context.Canceled` 또는 에러 반환), 5초 대기하지 않음 |

---

### 2.7 레거시 v1 마이그레이션 (`TC-V2-MIGRATE`, FR-10)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-V2-MIGRATE-01` | 정상 | v1 `queue.json`에 5건(`pending`, `approved`+세션없음, `approved`+세션있음, `acked`, `rejected`) 구성 후 `MigrateLegacyQueue` 실행 | 반환 건수 `5`, 각 상태가 `pending_approval`/`queued`/`delivered`/`resolved`/`rejected`로 정확히 이관, 보드 파일 생성, **원본 `queue.json` 바이트 100% 무훼손** |
| `TC-V2-MIGRATE-02` | 멱등성 | `TC-V2-MIGRATE-01` 직후 `MigrateLegacyQueue` 2차 호출 | `Store`가 비어있지 않으므로 중복 이관 없이 `0, nil` 반환, 총 티켓 수 5건 유지 |
| `TC-V2-MIGRATE-03` | 엣지 | `legacyQueuePath` 파일 미존재 | `0, nil` 반환 |
| `TC-V2-MIGRATE-04` | 예외 | `queue.json`에 손상된 JSON(`"{broken"`) 저장 후 호출 | 에러 반환, `Store` 티켓 0건, **원본 `queue.json` 무훼손** |

---

## 3. 검증 완료 기준 (Exit Criteria)

1. 위 7개 영역 **39개 시나리오** 전체를 `internal/hub/handoff/v2_blackbox_test.go` (`package handoff_test`)에 구현한다.
2. `go test -race -v ./internal/hub/handoff/...` 및 `go test -race ./...` 실행 결과를 있는 그대로 보고한다.
3. **결함 발견 시 처리**: 테스트 코드가 설계서·계약에 부합함에도 FAIL이 발생하면 테스트를 완화하지 않고 결함 목록(재현 조건, 기대 vs 실제, 위반 FR)을 정리해 보고한다.
