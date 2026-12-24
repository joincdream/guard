# AG-20: 종료(closed) 스레드와 승인 대기(pending_approval) 상태 정합성 수정 설계서

- **Jira 이슈**: `AG-20` — `[Guard Web / Handoff] 종료(closed)된 스레드에 pending_approval 티켓 발행 시 승인 버튼 미노출` (+ `HUMAN` 승인 요청 스레드 종료 후에도 승인 대기에 잔존하는 버그 통합 수정)
- **작성일**: 2026-12-24
- **작성 모드**: `PLAN`
- **계약 변경**: **없음 (Zero Contract Change)**

---

## 1. 문제 정의 및 근본 원인

`closed` 스레드 상태와 `pending_approval` 메시지 상태 사이의 불변식(Invariant)이 깨져 두 가지 증상이 발생합니다.

### 증상 A: `HUMAN` 승인 요청이 있는 스레드를 닫아도 여전히 "승인 대기"에 잔존
1. `coordinator.CloseThread`([coordinator.go](../../internal/hub/handoff/coordinator.go))가 `handoff_threads.status = 'closed'`만 변경하고, 스레드 내 `PLAN → HUMAN` `pending_approval` 메시지는 그대로 남겨둡니다.
2. `thread_service.go` (`Overview`, `buildThreadSummary`, `matchesThreadFilter`), `vault_manager.go` (`countPendingInRepo`), `event_broker.go` (`Snapshot`, `diffAndBroadcastHandoffs`, `snapshotMessageFingerprints`), `session_service.go` (`deriveSessionState`)가 모두 `thread_status == 'closed'` 여부를 확인하지 않고 `pending_approval`을 무조건 집계·노출합니다.
3. 결과적으로 닫힌 스레드가 사이드바/상단 바/Vault 배지 `승인 대기 N` 및 `승인 대기` 목록에 영구 잔존하며, 진입해도 `ThreadDetailPane.vue`가 `isThreadClosed`일 때 `DecisionSummaryCard`를 숨겨 처리가 불가능합니다.

### 증상 B (`AG-20`): 이미 `closed`된 스레드에 새 `guard handoff send --thread <root-id>` 발행 시 승인 버튼 미노출
- `coordinator.Send`가 이미 `closed` 상태인 기존 스레드에 새 `pending_approval` 티켓을 발행하면서 스레드를 `open`으로 재개하지 않아, 새 티켓이 닫힌 스레드 안에 고립됩니다.

---

## 2. 불변식 및 설계 원칙

1. **불변식 1 — 닫힌 스레드는 실행 가능한 승인 대기 항목을 갖지 않는다**:
   - 모든 승인 대기 카운트(`Overview.PendingApprovalCount`, `VaultSummary.PendingApprovalCount`, SSE `Snapshot`/`HandoffsUpdated`), `box=pending_approval` 필터, `ThreadSummary.HasPendingApproval`, `approval_required` SSE 알림, 세션 `WAIT` 상태 판정은 **`thread_status != 'closed'`인 스레드의 메시지만** 대상으로 합니다.
   - 이로써 기존 DB에 이미 닫힌 채 잔존하던 스레드들도 별도 마이그레이션 없이 즉시 승인 대기에서 정리됩니다.
2. **불변식 2 — `CloseThread` 시 대기 중인 `HUMAN` 대상 티켓 자동 확인(`sent`) 처리**:
   - 운영자가 스레드를 명시적으로 종료(`CloseThread`)할 때, 해당 스레드 내 `StatusPendingApproval`이면서 `IsHumanTarget(to.mode)`인 티켓은 에이전트 PTY Push 없이 `StatusSent`(`note: "closed with thread (human ack)"`)로 자동 종결합니다.
   - 반면 에이전트 대상(`PLAN → DEV` 등) `pending_approval` 티켓은 종료 시 임의 승인(실행)하지 않고 유지하며, 스레드가 `closed`인 동안 집계/필터에서 제외하고 재오픈(`ReopenThread`) 시 다시 승인 대기로 복구합니다.
3. **불변식 3 — `closed` 스레드에 새 `Send` 발행 시 자동 재개(`open`)**:
   - `coordinator.Send`가 기존 스레드(`rootID != item.ID`)에 새 메시지를 정상 생성(`store.Create` 성공)한 뒤 해당 스레드가 `closed` 상태이면 자동으로 `ThreadOpen`으로 전환합니다.
   - 유효성 검사나 Workflow Guard에 의해 `Send`가 거절된 경우에는 `store.Create` 전이므로 닫힌 스레드가 잘못 재개되지 않습니다.
4. **프론트엔드 방어 UI (`ThreadDetailPane.vue`)**:
   - 닫힌 스레드에 미처리 에이전트 `pending_approval` 티켓이 남아 있는 경우(종료됨 함에서 열람 시), 빈 화면 대신 안내 배너(`"이 스레드는 종료 상태이며 미처리 승인 대기 N건이 있습니다."`) + `[다시 열기]` 액션 버튼을 표시해 운영자가 원인을 즉시 인지·조치할 수 있게 합니다.

---

## 3. 상세 변경 명세

### 3.1 Handoff 코어 (`internal/hub/handoff/coordinator.go`)

1. **`Send(ctx, req)`**:
   - `c.store.Create(ctx, item, ...)` 성공 직후, `rootID != created.ID`인 경우:
     - `st, err := c.store.GetThreadState(ctx, rootID)` 조회 (`ErrNotFound` 무시).
     - `st != nil && st.Status == ThreadClosed`이면 `c.store.SetThreadStatus(ctx, rootID, ThreadOpen, actor, now)` 호출해 스레드를 `open`으로 자동 재개 (실패 시 에러 반환).
2. **`CloseThread(ctx, rootID, actor)`**:
   - `c.store.SetThreadStatus(ctx, trimmedRoot, ThreadClosed, actor, now)`로 스레드를 `closed` 처리.
   - `items, err := c.store.List(ctx, ListFilter{RootID: trimmedRoot})` 조회 후 `NormalizeLegacyStatus(it.Status, false) == StatusPendingApproval && IsHumanTarget(it.To.Mode)`인 항목들을 `c.store.Transition(ctx, it.ID, StatusSent, StatusTransition{ From: it.Status, To: StatusSent, Actor: effectiveActor, Note: "closed with thread (human ack)", Timestamp: now }, ...)`로 전환(PTY Push 없음, `ApproveComment` 유지/공란).
   - 이어서 `c.reconcileWorkspaceScopes(ctx)` 호출.

### 3.2 Web Service Layer (`internal/adapters/web/internal/service/`)

공용 헬퍼 추가 (예: `thread_service.go` 내부 package-private 함수):
```go
func isThreadClosed(rootID string, states map[string]schema.ThreadStateResponse) bool
func filterOpenThreadMessages(msgs []schema.Message, states map[string]schema.ThreadStateResponse) []schema.Message
```

| 파일 | 변경 내용 |
| :--- | :--- |
| **`thread_service.go`** | 1) `Overview`: `openMsgs := filterOpenThreadMessages(msgs, threadStates)`를 사용해 `PendingApprovalCount`는 open 스레드의 `pending_approval`만 집계, `deriveSessionState(sess, openMsgs, now)` 적용.<br>2) `buildThreadSummary`: `threadStatus`를 먼저 산출하고 `threadStatus != threadStatusClosed`일 때만 `HasPendingApproval = true` 설정.<br>3) `matchesThreadFilter`: `case statusPendingApproval:`에서 `summary.ThreadStatus == threadStatusClosed \|\| !summary.HasPendingApproval`이면 제외. |
| **`vault_manager.go`** | `countPendingInRepo`: `repo.ListThreadStates(ctx)`를 함께 조회(에러 시 빈 맵 폴백)해 `closed` 스레드에 속한 `pending_approval` 메시지를 제외하고 카운트. |
| **`event_broker.go`** | 1) `Snapshot`: `ListThreadStates`를 조회해 open 스레드의 `pending_approval`만 `PendingApprovalCount` 집계.<br>2) `diffAndBroadcastHandoffs` & `snapshotMessageFingerprints`: `states`를 반영해 `nextPending`에서 `closed` 스레드 메시지를 제외하고, `closed` 스레드 메시지에 대해 `approval_required` SSE 이벤트를 발행하지 않음.<br>3) `pollOnce` / `diffAndBroadcastSessions`: `deriveSessionState`에 `filterOpenThreadMessages(msgs, states)` 전달. |
| **`session_service.go`** | `ListSessions` 및 `enrichSessionView`: `s.handoffs.ListThreadStates(ctx)`를 조회해 `deriveSessionState`에 `filterOpenThreadMessages(msgs, threadStates)` 전달 (닫힌 스레드의 `pending_approval`로 세션이 `WAIT` 고착되는 현상 방지). |

### 3.3 Frontend (`web/src/components/thread/ThreadDetailPane.vue`)

- `closedPendingCount` computed 추가: `isThreadClosed.value`일 때 `props.thread.messages` 내 `normalizeMessageStatus(m.status) === 'pending_approval'` 건수 계산.
- `isThreadClosed && closedPendingCount > 0`일 때 헤더 바로 아래에 저채도 안내 배너(`border-status-wait-border bg-status-wait-bg text-status-wait`) 표시:
  - 문구: `이 스레드는 종료 상태이며 미처리 승인 대기 핸드오프 {{ closedPendingCount }}건이 있습니다. 처리가 필요하면 스레드를 다시 열어주세요.`
  - 우측 `[다시 열기]` 버튼(`emit('reopenThread', thread.root_id)`).
- 디자인 토큰 계약 100% 준수(`tokens.css` 시맨틱 토큰만 사용, raw 색상·인라인 `style=`·`<style>` 금지).

---

## 4. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/35_ag20_closed_thread_pending_consistency_plan.md`) 작성, Jira `AG-20` → `진행 중` 전이, DEV 구현 위임 | `--to dev --type task` 발행 |
| **Stage 1** | `DEV` | `coordinator.go`, `thread_service.go`, `vault_manager.go`, `event_broker.go`, `session_service.go`, `ThreadDetailPane.vue` 수정 + `make build-web-full` SPA 동기화 | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 백엔드/프론트엔드 단위·통합·`-race` 테스트 작성 및 전체 회귀 검증:<br>1) `HUMAN` `pending_approval` 스레드 `CloseThread` → 메시지 `sent`(human ack, PTY Push 없음) + `Overview`/`ListThreads(pending_approval)`/`VaultSummary`/`EventBroker.Snapshot`에서 즉시 0건 확인<br>2) 에이전트(`PLAN→DEV`) `pending_approval`이 있는 스레드 `CloseThread` → 메시지 임의 승인 안 됨(여전히 `pending_approval`), 하지만 모든 승인 대기 집계·필터·세션 `WAIT`에서 제외 → `ReopenThread` 시 다시 승인 대기로 정상 복귀<br>3) `AG-20`: 이미 `closed`된 스레드에 `Send(--thread)` 발행 → 자동 `open` 재개 + `pending_approval` 목록·상세 승인 카드 노출; 반대로 Workflow Guard/검증 실패 `Send` 시에는 `closed` 유지<br>4) 이미 DB에 닫힌 채 잔존한 `pending_approval` 메시지(레거시/기존 상태)도 `Overview`/`ListThreads`/`VaultSummary`/`EventBroker`에서 제외되는지 검증<br>5) `ThreadDetailPane.vue`: 닫힌 스레드에 미처리 `pending_approval` 존재 시 안내 배너 및 `[다시 열기]` 버튼 동작 검증 | `make review-web`, `make test-frontend`, `go test -race ./...` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 에이전트 메시지 오승인 방지·동시성(`-race`)·기존 테스트 회귀 감사 | `doc/review/ag20_closed_thread_pending_final_review.md` 작성 후 `PLAN` 승인 회신 |
