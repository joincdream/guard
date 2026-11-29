# [handoff_v2_dev_plan.md] Handoff v2 계약 기반 구현 작업 계획서

- **작성일**: 2026-11-29
- **핸드오프 티켓**: `hnd-20261129-210631ea` (`PLAN(dcb83434)` → `DEV(0413fbff)`)
- **목표**: PLAN이 확정한 Handoff v2 계약(`model.go`, `contract.go`, `contract_check_test.go` Read-Only)을 준수하여 SQLite(WAL) + Append-Only Markdown 보드 기반의 하이브리드 스토리지, 8단계 상태 머신, 고수준 CLI, 훅/워치 수신 자동화 및 TUI 연동을 구현하고 기존 v1 중복 타입·호출부를 정리함
- **기준 문서 및 계약 (Read-Only)**:
  - [13_handoff_v2_ticket_design.md](../13_handoff_v2_ticket_design.md)
  - [14_plan_dev_contract_boundary_design.md](../14_plan_dev_contract_boundary_design.md)
  - `internal/hub/handoff/model.go`
  - `internal/hub/handoff/contract.go`
  - `internal/hub/handoff/contract_check_test.go`
- **수정 허용 범위 (Scope Locked)**:
  - `internal/hub/handoff/**` *(계약 파일 및 `*_test.go` 제외)*
  - `internal/hub/session/manager.go`
  - `cmd/guard/**`
  - `internal/adapters/**`

---

## 1. 계약 준수 및 제약 사항 (Invariants)

1. **계약 파일 수정 금지**: `model.go`, `contract.go`, `contract_check_test.go` 및 모든 `*_test.go` 파일은 읽기/수정 금지.
2. **공개 API 동결 & Unexported 구현체**:
   - `Store`, `BoardWriter`, `Coordinator`, `Watcher` 구현체는 모두 소문자(`sqliteStore`, `markdownBoardWriter`, `coordinator`, `watcher`)로 은닉하고 생성자(`NewSQLiteStore`, `NewMarkdownBoardWriter`, `NewCoordinator`, `NewWatcher`)가 인터페이스를 반환.
   - 구현 파일 내 `var _ <Interface> = (*<impl>)(nil)` 컴파일 타임 검증 선언.
   - 계약에 없는 Exported `struct`/함수 및 `json:`/`yaml:` 태그를 가진 그림자 DTO 신설 금지.
3. **핫 패스 격리**: `PreToolUse` 정책 판정은 `state.db`에 의존하지 않고 기존 저지연 경로 유지.
4. **검증 범위**: DEV 모드에서는 `go build ./...` 및 `go vet ./...`로 컴파일·정적 검증 후 `TEST` 모드로 핸드오프.

---

## 2. 세부 작업 계획 (Tasks)

### Task 1: v1 중복 타입 정리 및 순수 함수 5종 구현 (`internal/hub/handoff/`)
* **대상 파일**: `internal/hub/handoff/queue.go`, `router.go`, `envelope.go`, `rules.go`(또는 내부 헬퍼)
* **작업 내용**:
  * `queue.go`의 중복 `ListFilter` 및 `router.go`의 중복 `ApproveResult` 제거(이미 `model.go`에 계약 정의됨).
  * 기존 v1 유틸(`GenerateID`, `ValidSafeID`, `ValidType`, `IsKnownMode` 등) 정리 및 v2 5종 타입(`task`, `verify`, `fix`, `review`, `reply`) 대응.
  * 계약 순수 함수 5종 구현:
    1. `ValidateStatusTransition(from, to HandoffStatus) error` — 8단계 상태 머신 전이 규칙 검증
    2. `NormalizeLegacyStatus(raw HandoffStatus, hasAssignedSession bool) HandoffStatus` — v1(`pending`/`approved`/`acked`) 정규화
    3. `FormatEnvelope(item HandoffItem, scopeLocked bool) (string, error)` — Markdown Envelope v2 렌더링(구조화 `Details`, 공유 보드 `@.guard/board/<root_id>.md`, 다음 액션 CLI 힌트 포함)
    4. `ShouldApplyScopeLock(item HandoffItem, targetMode string, writableModes []string) bool` — 커스텀 쓰기 모드 포함 판별
    5. `MigrateLegacyQueue(ctx context.Context, legacyQueuePath string, store Store, board BoardWriter) (int, error)` — 기존 `queue.json` 1회 이관(원본 무훼손)
* **완료 기준**: `model.go`/`contract.go`와 심볼 충돌 없음, 5개 순수 함수 시그니처 100% 일치.

### Task 2: `Store` (SQLite WAL) 및 `BoardWriter` (Append-Only Markdown) 구현
* **대상 파일**: `internal/hub/handoff/sqlite_store.go`, `internal/hub/handoff/board_writer.go`
* **작업 내용**:
  * `NewSQLiteStore(dbPath string) (Store, error)` (`modernc.org/sqlite` 사용):
    * WAL 모드, `busy_timeout`, 외래키 활성화 및 `handoff_tickets` / `handoff_transitions` 스키마·인덱스 초기화.
    * `Create`, `Get`, `List`, `ListThread`, `Transition`, `CreateChildAndWaitParent`(단일 트랜잭션), `ResolveAndWakeParent`(단일 트랜잭션), `ClaimQueuedForMode`(원자적 클레임), `Close` 구현.
  * `NewMarkdownBoardWriter(boardDir string) (BoardWriter, error)`:
    * `BoardPath(rootID)` 안전 ID 검증 및 `<boardDir>/<rootID>.md` 반환.
    * `Append(entry BoardEntry) (string, error)` 파일 락 기반 순수 Append-Only 기록(최초 생성 시 헤더 작성, 기존 내용 덮어쓰기/삭제 금지).
* **완료 기준**: `var _ Store = (*sqliteStore)(nil)`, `var _ BoardWriter = (*markdownBoardWriter)(nil)` 컴파일 통과.

### Task 3: `Session` 매니저 확장 및 `Coordinator` / `Watcher` 구현
* **대상 파일**: `internal/hub/session/manager.go`, `internal/hub/handoff/coordinator.go`, `internal/hub/handoff/watcher.go`
* **작업 내용**:
  * `internal/hub/session/manager.go`에 계약 메서드 2종 추가(파일 락 기반 원자 갱신):
    * `MarkHandoffDelivered(sessionID, handoffID string) (*Session, error)`
    * `SetActiveHandoff(sessionID, handoffID string) (*Session, error)`
  * `NewCoordinator(store, board, sessMgr, workspaceRoot, knownModes, trust) (Coordinator, error)`:
    * Single Writer 게이트웨이로 `Send`, `Approve`, `Reject`, `Cancel`, `Start`, `Ask`, `Resolve`, `Reply`, `ConsumeQueuedForMode`, `Get`, `List` 구현.
    * `TrustPolicy` 기반 자동 승인 평가(`require_manual_if_scope_lock` 불변식 준수).
    * `delivered` 시 조건부 Scope Lock 적용, `resolved`/`cancelled` 시 잔여 활성 티켓 기준 Scope Lock 재계산·해제.
    * `Resolve`/`Reply` 시 `waiting_response` 부모 티켓 자동 기상 및 인박스 회신 전달, `ForwardTo` 원스텝 후속 발행.
    * `ConsumeQueuedForMode`의 커스텀 모드(`IsKnownMode`) 지원.
  * `NewWatcher(coord Coordinator, dbPath string) (Watcher, error)`:
    * `Watch(ctx, opts)`에서 `delivered` 티켓 감지 시 `Start` 호출 후 Envelope v2 반환, 타임아웃 시 `ErrWatchTimeout` 반환(`pending_approval` 무시).
* **완료 기준**: `var _ Coordinator = (*coordinator)(nil)`, `var _ Watcher = (*watcher)(nil)` 컴파일 통과.

### Task 4: 기존 호출부 정리 및 CLI v2 확장 (`cmd/guard/`, `internal/adapters/launcher/`)
* **대상 파일**: `cmd/guard/handoff.go`, `cmd/guard/main.go`, `internal/adapters/launcher/launcher.go`
* **작업 내용**:
  * 기존 v1 `handoff.Manager` / `ApproveAndRoute` 호출부를 v2 `Coordinator`(워크스페이스 `.guard/state.db`, `.guard/board/`) 기반으로 전환 및 최초 기동 시 레거시 `queue.json` 자동 마이그레이션 연동.
  * `guard-policy.yaml`의 선택적 `handoff:` 섹션(`TrustPolicy`) 파싱 연동(`internal/core` 수정 없이 `cmd/guard`에서 보조 파싱).
  * 고수준 서브커맨드 추가: `start`, `ask`, `reply`, `resolve` (`ack` 별칭 유지), `cancel`, `show`, `watch` 및 `send`의 구조화 플래그(`--criteria`, `--test-cmd`, `--defect`, `--severity`, `--question`, `--targets-from-git`).
  * `launcher.go`에서 세션 기동 시 `ConsumeQueuedForMode` 호출로 커스텀 모드 오프라인 버퍼 소비 연동.
* **완료 기준**: `cmd/guard` 및 `launcher` 컴파일 정상화, v1 하위 호환(`ack`, `inbox`, `send`, `approve`, `reject`) 유지.

### Task 5: 훅 무프롬프트 수신 자동화 및 `guard top` TUI v2 연동 (`internal/adapters/hook/`, `internal/adapters/tui/`)
* **대상 파일**: `internal/adapters/hook/handler.go` (및 훅 등록부), `internal/adapters/tui/` (`app.go`, `model.go`, `update.go`, `handoff_modal.go`, `styles.go`)
* **작업 내용**:
  * **Hook**: `HandleEvent(event string, r io.Reader) error` 구현 — `PreToolUse` 핫 패스 유지, `SessionStart`/`PreInvocation` 시 미주입 `delivered` 티켓 조회 → `injectSteps` 반환 → `Coordinator.Start` + `MarkHandoffDelivered`. `EnsureWorkspaceHook`에 해당 이벤트 등록.
  * **TUI**: 기존 `handoff.Manager` / `ApproveAndRoute` 호출부를 `Coordinator` 기반으로 전환하고 8종 상태 배지(`pending_approval`, `queued`, `delivered`, `in_progress`, `waiting_response`, `resolved`, `rejected`, `cancelled`), 스레드 트리 들여쓰기 및 상세/이력 표시 반영.
* **완료 기준**: 전체 패키지 `go build ./... && go vet ./...` 에러 0건.

---

## 3. 진행 순서 및 완료 절차

1. **구현 순서**: `Task 1` → `Task 2` → `Task 3` → `Task 4` → `Task 5`
2. **컴파일·정적 검증**: `go build ./... && go vet ./...` 통과 확인
3. **완료 보고 및 핸드오프**:
   - `guard handoff ack hnd-20261129-210631ea` 실행
   - `TEST` 모드로 `verify` 핸드오프 발행 (`go test ./...` 및 블랙박스 검증 요청)
