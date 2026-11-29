# Contract 03: Handoff v2 티켓 상태 머신, 하이브리드 스토리지 및 자동화 (`core`, `handoff`, `session`, `hook`, `cli`)

> **역할 경계**: 본 문서와 대응하는 Go 계약 파일(`internal/hub/handoff/model.go`, `contract.go`, `contract_check_test.go`)은 **`PLAN` 소유(DEV Read-Only)**입니다.  
> **기반 설계서**: [13_handoff_v2_ticket_design.md](../13_handoff_v2_ticket_design.md), [14_plan_dev_contract_boundary_design.md](../14_plan_dev_contract_boundary_design.md)

---

## 1. `guard/internal/core` (YAML 정책 스키마 SSOT)

### 신규 DTO 및 `Policy` 확장
```go
type HandoffAutoApproveRule struct {
	From string `yaml:"from,omitempty"`
	To   string `yaml:"to,omitempty"`
	Type string `yaml:"type,omitempty"`
}

type HandoffPolicy struct {
	DefaultApproval          string                   `yaml:"default_approval,omitempty"` // "manual" (default) | "auto"
	AutoApproveRules         []HandoffAutoApproveRule `yaml:"auto_approve_rules,omitempty"`
	RequireManualIfScopeLock *bool                    `yaml:"require_manual_if_scope_lock,omitempty"` // nil이면 기본 true
}

type Policy struct {
	Version string        `yaml:"version"`
	Rules   []Rule        `yaml:"rules"`
	Handoff HandoffPolicy `yaml:"handoff,omitempty"`
}
```
* **경계 원칙**: `internal/core`와 `internal/hub/policy`가 `guard-policy.yaml`의 `handoff` 섹션 파싱을 단일 책임(SSOT)으로 처리하며, `cmd/guard` 및 `internal/adapters`가 이를 `handoff.TrustPolicy`로 변환해 `handoff.NewCoordinator`에 주입한다. `internal/hub/handoff`는 `internal/hub/policy`를 import하지 않는다.

---

## 2. `guard/internal/hub/handoff`

### 2.1 상태·유형·에러 계약 (`model.go`)
* **8종 상태 (`HandoffStatus`)**:
  * 전달 단계: `StatusPendingApproval` (`"pending_approval"`), `StatusQueued` (`"queued"`), `StatusDelivered` (`"delivered"`)
  * 처리 단계: `StatusInProgress` (`"in_progress"`)
  * 응답 대기: `StatusWaitingResponse` (`"waiting_response"`)
  * 종료 단계: `StatusResolved` (`"resolved"`), `StatusRejected` (`"rejected"`), `StatusCancelled` (`"cancelled"`)
  * v1 하위 호환 별칭 유지: `StatusPending` (`"pending"`), `StatusApproved` (`"approved"`), `StatusAcked` (`"acked"`)
* **5종 유형 (`HandoffType`)**: `TypeTask`, `TypeVerify`, `TypeFix`, `TypeReview`, `TypeReply`
* **Sentinel Errors**:
  * 기존 유지: `ErrNotFound`, `ErrInvalidItem`, `ErrInvalidTransition`, `ErrInvalidSessionID`
  * 신규 추가: `ErrParentNotActive`, `ErrBoardWriteFailed`, `ErrWatchTimeout`

### 2.2 핵심 엔티티 및 DTO (`model.go`)
* `HandoffItem` v2 추가 필드: `RootID`, `WaitingForID`, `BoardPath`, `Details *HandoffDetails`, `Resolution *HandoffResolution`, `History []StatusTransition`
* 요청/응답 DTO: `SendRequest`, `AskRequest`, `ResolveRequest`, `ReplyRequest`, `AskResult`, `ReplyResult`, `WatchOptions`, `BoardEntry`, `AutoApproveRule`, `TrustPolicy`
* 기존 `ListFilter` 확장(DEV 반영): `RootID`, `ParentID` 필터 지원 및 `OnlyActive`는 비종료 5종(`pending_approval`, `queued`, `delivered`, `in_progress`, `waiting_response`) 매칭.

### 2.3 인터페이스 계약 (`contract.go`)
* **`Store`** (Control Plane — SQLite WAL, `modernc.org/sqlite`):
  * `Create`, `Get`, `List`, `ListThread`, `Transition`, `CreateChildAndWaitParent`, `ResolveAndWakeParent`, `ClaimQueuedForMode`, `Close`
* **`BoardWriter`** (Data Plane — Append-Only Markdown, `<workspace>/.guard/board/<root-id>.md`):
  * `BoardPath(rootID string) (string, error)`
  * `Append(entry BoardEntry) (string, error)` — 기존 내용 덮어쓰기 금지, 파일 끝에만 추가
* **`Coordinator`** (Single Writer 게이트웨이):
  * `Send`, `Approve`, `Reject`, `Cancel`, `Start`, `Ask`, `Resolve`, `Reply`, `ConsumeQueuedForMode`, `Get`, `List`
* **`Watcher`** (Reactive Wakeup):
  * `Watch(ctx context.Context, opts WatchOptions) (HandoffItem, string, error)`

### 2.4 생성자 및 순수 함수 계약 (`contract_check_test.go` 잠금 대상)
구현체 `struct`는 모두 `unexported`(소문자)로 은닉하고 생성자가 인터페이스를 반환한다:
```go
func NewSQLiteStore(dbPath string) (Store, error)
func NewMarkdownBoardWriter(boardDir string) (BoardWriter, error)
func NewCoordinator(store Store, board BoardWriter, sessMgr *session.Manager, workspaceRoot string, knownModes []string, trust TrustPolicy) (Coordinator, error)
func NewWatcher(coord Coordinator, dbPath string) (Watcher, error)

func ValidateStatusTransition(from, to HandoffStatus) error
func NormalizeLegacyStatus(raw HandoffStatus, hasAssignedSession bool) HandoffStatus
func FormatEnvelope(item HandoffItem, scopeLocked bool) (string, error)
func ShouldApplyScopeLockWithModes(item HandoffItem, targetMode string, writableModes []string) bool
func MigrateLegacyQueue(ctx context.Context, legacyQueuePath string, store Store, board BoardWriter) (int, error)
```

### 2.5 v1 API 점진 전환 계약
* 기존 `Manager`, `NewManager`, `ApproveAndRoute`, `ShouldApplyScopeLock` 공개 시그니처는 **하위 호환 래퍼로 유지**하여 기존 `test/e2e/handoff_*_test.go` 회귀 테스트가 깨지지 않도록 보장한다.
* `ConsumePendingForMode`는 `ValidAgentMode` 하드코딩을 제거하고 `IsKnownMode(normMode, m.knownModes)`를 사용한다.

### 2.6 주요 동작 계약
* **상태 전이 원자성**: `Ask`는 자식 티켓 생성 + 부모 `in_progress → waiting_response` 전이 + 보드 Append를 단일 트랜잭션 흐름으로 수행한다. 부모가 `in_progress`가 아니면 `ErrParentNotActive`를 반환한다.
* **회신 자동 기상**: `Resolve`/`Reply` 시 부모가 `waiting_response`이고 `WaitingForID == child.ID`이면 부모를 `delivered`로 자동 복귀시키고 부모 인박스에 회신 Envelope을 전달한다.
* **Scope Lock 라이프사이클**: `delivered` 시 조건부 Scope Lock 적용, `resolved`/`cancelled` 시 해당 티켓의 Scope Lock 자동 해제(잔여 활성 티켓 기준으로 재계산).
* **자동 승인 게이트**: `TrustPolicy` 규칙에 매칭되면 `Send`/`Ask` 직후 자동 `Approve` 수행. 단, `RequireManualIfScopeLock`이 `true`이고 Scope Lock 대상이면 `pending_approval` 유지.
* **Watch 신뢰 경계**: `Watch`는 오직 `delivered` 상태 티켓에만 반응하며 `pending_approval` 티켓은 무시한다. 타임아웃 도달 시 `ErrWatchTimeout` 반환.

---

## 3. `guard/internal/hub/session`

### `Session` DTO 확장 (`internal/hub/session/model.go`)
```go
type Session struct {
	// ... 기존 필드 유지 ...
	ActiveHandoffID     string   `json:"activeHandoffId,omitempty"`
	DeliveredHandoffIDs []string `json:"deliveredHandoffIds,omitempty"`
}
```
### 신규 메서드 계약 (`internal/hub/session/manager.go`)
* `MarkHandoffDelivered(sessionID, handoffID string) (*Session, error)` — 중복 ID는 무시(멱등).
* `SetActiveHandoff(sessionID, handoffID string) (*Session, error)` — `handoffID == ""`이면 활성 티켓 해제.

---

## 4. `guard/internal/adapters/hook`

* `HandleEvent(event string, r io.Reader) error`:
  * `event == "PreToolUse"` (또는 빈 문자열): 기존 정책 판정 핫 패스 유지 (`state.db` 미접근).
  * `event == "SessionStart"` 또는 `"PreInvocation"`: 해당 세션의 미주입(`!DeliveredHandoffIDs`) `delivered` 티켓을 조회해 `injectSteps[].systemMessage`로 Markdown Envelope v2 반환, `Coordinator.Start` + `MarkHandoffDelivered` 수행.

---

## 5. CLI 계약 (`cmd/guard/handoff.go`)

* 신규 서브커맨드: `start`, `ask`, `reply`, `resolve`, `cancel`, `show`, `watch`
* 기존 서브커맨드 유지: `send` (`--targets-from-git`, `--criteria`, `--test-cmd`, `--defect`, `--severity`, `--question` 확장), `inbox` (`--status` 필터 확장), `approve`, `reject`, `ack` (`resolve` 별칭)
* 컴파일 타임 계약 검증 명령:
  ```bash
  go test -tags=handoff_v2_contract ./internal/hub/handoff/...
  ```
