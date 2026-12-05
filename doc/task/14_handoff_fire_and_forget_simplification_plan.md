# [handoff_fire_and_forget_simplification_plan.md] Handoff 메시지 상태 단순화 (Fire-and-Forget 메일 모델 + 수동 스레드 Close) 설계서

- **작성일**: 2026-12-05
- **선행 문서**: [web_gmail_two_pane_ux_plan.md](./web_gmail_two_pane_ux_plan.md), [followup_handoff_queued_state_ux.md](../review/followup_handoff_queued_state_ux.md)
- **목적**: 복잡한 8-상태 이슈 트래커형 티켓 머신을 폐기하고, **승인 게이트가 있는 Fire-and-Forget 메일 모델(메시지 3-상태 + 스레드 수동 `Open`/`Closed`)**로 단순화하며, `guard-web`의 심볼릭 링크 경로 불일치 버그를 함께 해결한다.

---

## 1. 문제 정의 (현재 8-상태 머신의 구조적 한계)

현재 `internal/hub/handoff/model.go`와 `rules.go`는 8개 상태(`pending_approval`, `queued`, `delivered`, `in_progress`, `waiting_response`, `resolved`, `rejected`, `cancelled`) + 레거시 3개 상태를 강제하고 있으며, 실제 운영에서 다음 문제가 반복 발생했다.

1. **내부 배달 상태(`queued`)가 업무 흐름을 차단**
   - `queued`는 "승인은 됐지만 활성 세션의 `.inbox` 파일에 알림을 밀어넣지 못한 상태"라는 내부 구현 디테일이다.
   - 한 번 `queued`가 되면 `ValidateStatusTransition`이 `in_progress`(`start`)와 `resolved`(`ack`/`resolve`)를 모두 막아, 사용자·에이전트 모두 취소 외에는 대응할 수 없다.
2. **Push 전용 배달 모델과 심볼릭 링크 경로 버그**
   - `cmd/guard-web/main.go`의 `resolveWorkspaceRoot`가 `filepath.Abs`만 호출하고 `filepath.EvalSymlinks`를 적용하지 않아, CLI 세션(`/mnt/data/...`)과 워크스페이스 문자열이 불일치한다.
   - 그 결과 활성 세션이 실행 중임에도 `guard-web`에서 승인한 모든 티켓이 `no active session`으로 오판되어 `queued`에 갇혔다.
3. **에이전트 상태 관리 부담 및 좀비 티켓 누적**
   - 에이전트가 `start` → `ask` → `reply` → `ack` 순서를 정확히 지키지 않으면 상태 전이 에러가 발생한다.
   - `--parent`로 후속 핸드오프가 이어져도 이전 티켓이 `active`로 남아 `진행 중` 메일함에 미종결 티켓이 계속 누적된다.
4. **메일 UX 멘탈 모델 불일치**
   - 메일 시스템은 본질적으로 **Fire-and-Forget(전송되면 끝)**이며, 개별 메시지에 "진행 중/완료" 개념이 없다. 작업의 종결 여부는 에이전트가 아니라 **사람(운영자)이 스레드 단위로 수동 `Close` 태깅**하는 것이 자연스럽다.

---

## 2. 목표 도메인 모델 (메시지 3-상태 + 스레드 2-상태)

개별 메시지의 생명주기(불변 기록)와 작업 스레드의 종결 상태(사람 제어)를 명확히 분리한다.

### 2.1 개별 메시지 상태 (`MessageStatus`: 3종)

```text
                  ┌──(반려)──▶ [rejected]
[pending_approval]┤
                  └──(승인)──▶ [sent]  (세션 유무 무관 즉시 전송, 활성 세션 있으면 .inbox 알림 Push)
```

| 상태 | 의미 | 비고 |
| :--- | :--- | :--- |
| **`pending_approval`** | 발송 전 운영자 승인 대기 (HOTL 게이트) | Scope Lock·작업 위임 통제 유지 |
| **`sent`** | 승인되어 수신 측에 전송 완료 (종결·불변) | 기존 `queued`, `delivered`, `in_progress`, `waiting_response` 통합 |
| **`rejected`** | 승인 단계에서 반려됨 (종결·불변) | `reject_reason` 기록 |

- **`queued`, `in_progress`, `waiting_response`, `resolved`, `cancelled` 폐기**:
  - 승인 전 중단 → `rejected`
  - 승인 후 전송된 메시지는 회수하지 않고, 작업 중단·완료 시 스레드를 `closed` 처리한다.
- **기존 DB 레거시 상태 하위 호환 매핑 (Read-time 정규화)**:
  - `pending` → `pending_approval`
  - `approved`, `queued`, `delivered`, `in_progress`, `waiting_response`, `resolved`, `acked`, `cancelled` → `sent`
  - `handoff_threads` 행이 없는 기존 스레드의 초기 상태: 해당 `root_id`의 모든 기존 티켓이 terminal(`resolved`, `cancelled`, `rejected`, `acked`)이면 **`closed`**, 그 외에는 **`open`**으로 판정한다 (4.1절과 동일 기준).

### 2.2 스레드 상태 (`ThreadStatus`: 2종 — 사람 수동 제어)

| 상태 | 의미 | 제어 주체 |
| :--- | :--- | :--- |
| **`open`** | 진행 중인 협업 스레드 (기본값) | 스레드 생성 시 자동 `open` |
| **`closed`** | 운영자가 완료/종료 태깅한 스레드 | **사람(운영자) 전용** (`guard-web` 버튼 / `guard handoff close`) |

- **스레드 = 컨테이너, 메시지 = 독립 1:N 배치**:
  - 과거 트리형 상태 머신의 잔재인 메시지 간 링크(`parent_id`, `waiting_for_id`) 의존을 제거한다.
  - `handoff_threads`가 스레드 자체의 `root_id`, `subject`, `status(open|closed)`를 독립 소유하고, 각 메시지는 `root_id`(= `thread_id`)만 참조해 스레드 안에 독립적으로 배치된다.
  - 따라서 **스레드 삭제**는 물론 **임의의 개별 메시지 삭제**도 다른 메시지나 스레드 구조를 깨뜨리지 않는다.
- 에이전트는 **오직 `inbox`(수신 확인)와 `send`(발송) 2개 명령**만 사용한다.
- `closed` 스레드도 운영자가 원할 때 `Reopen`(`open`으로 복귀)할 수 있다.

---

## 3. 핵심 설계 규칙 및 엣지 케이스 해소

### 3.1 `inbox` 조회 규칙 (최신 `sent` 메시지 기준)
메시지에 `resolved` 상태가 없어도 인박스가 스스로 깨끗하게 유지되도록 다음 규칙을 적용한다.

1. **`open` 상태인 스레드**만 대상에 포함한다 (`closed` 스레드는 모든 인박스에서 자동 제외).
2. 각 `open` 스레드에서 **상태가 `sent`인 메시지 중 가장 최신 메시지**를 기준으로 삼는다.
   - `pending_approval`이나 `rejected` 메시지는 기준에서 제외한다 (미승인 건이 수신자 인박스에 노출되거나 기존 수신자의 인박스를 가리지 않도록 방지).
3. 그 최신 `sent` 메시지의 수신자(`to_mode` 또는 `to_session_id`)가 현재 조회 주체와 일치(또는 `to_mode == "all"`)하는 스레드만 인박스에 표시한다.
   - **흐름 예시**: `PLAN → DEV` 승인(`sent`) → `DEV` 인박스에 노출 → `DEV`가 작업 후 `DEV → TEST` 발송·승인(`sent`) → 최신 `sent` 수신자가 `TEST`로 이동하여 `DEV` 인박스에서 자동 정리되고 `TEST` 인박스에 노출 → 최종 완료 시 운영자가 스레드 `Close` → 모든 인박스에서 제거.

### 3.2 `Scope Lock` (`--targets`) 바인딩 및 해제 불변식 (보안 경계)
`queued`와 `resolved`/`cancelled`를 제거할 때 DEV 쓰기 잠금(`AllowedWritePaths`)이 누락되거나 조기 해제되지 않도록 아래 규칙을 강제한다.

1. **바인딩 시점 (2중 보장)**:
   - **승인 시 (`Approve`)**: 활성 대상 세션이 있으면 즉시 `sessMgr.UpdateScope()`로 바인딩하고 `.inbox` 알림을 Push한다.
   - **세션 부트스트랩 시 (오프라인 승인 보완)**: 기존 `ConsumeQueuedForMode`를 대체하여, 세션이 새로 시작될 때 **`open` 스레드 중 최신 `sent` 메시지가 내 모드(`dev` 등)이며 `ShouldApplyScopeLock == true`인 메시지들의 `targets` 합집합**을 계산해 `sessMgr.UpdateScope()`에 바인딩한다.
2. **해제(재계산) 시점**:
   - **후속 `send`가 승인(`sent`)될 때**: 동일 스레드의 최신 `sent` 수신자가 다른 모드로 넘어갔으므로 이전 모드 세션의 Scope Lock을 재계산(`reconcileSessionScope`)한다.
     - *주의*: `DEV`가 후속 `send`를 보낸 직후(`pending_approval`)에는 아직 Lock을 풀지 않는다 (운영자가 반려할 수 있으므로).
   - **운영자가 스레드를 `Close`할 때**: 해당 스레드의 `targets`가 활성 계산에서 제외되므로 관련 세션의 Scope Lock을 즉시 재계산해 해제한다.
   - **운영자 수동 해제**: 필요 시 세션 상세에서 직접 해제 가능.

### 3.3 `Close` / `Reopen` 및 삭제 원칙 (시스템 자동 전이 없음 — 전적 수동 제어)
스레드 `open` / `closed`, 메시지 승인·반려, 삭제는 **시스템이 임의로 전이하지 않고, 오직 사람(운영자)이 수동으로 결정**한다.

1. **`pending_approval` 메시지가 남아 있는 스레드를 `Close`할 때**:
   - 시스템이 몰래 `rejected`로 바꾸지 않는다. `Close`는 오직 스레드 태그만 `closed`로 변경하며, 남아 있는 `pending_approval` 메시지는 운영자가 `승인 대기`에서 직접 `승인` 또는 `반려`를 결정한다.
2. **`closed` 스레드에 에이전트가 후속 `send --thread <root-id>`를 보낼 때** *(기존 `--parent`는 호환용으로 해당 메시지의 스레드를 자동 참조)*:
   - 에이전트의 행동으로 스레드가 자동 `open` 되지 않는다. 메시지는 `pending_approval`로 생성되고 스레드는 `closed` 상태를 유지하며, 운영자가 해당 메시지를 보고 직접 반려하거나 필요 시 스레드를 수동 `Reopen` + `승인`한다.
3. **스레드 삭제 및 개별 메시지 삭제**:
   - 메시지가 `root_id`(= `thread_id`)에 독립 배치되므로 **스레드 단위 삭제**와 **개별 메시지 삭제** 모두 허용한다 (UI에서는 실수 방지를 위해 확인 모달/Confirm 필수).
   - **스레드 삭제**: 해당 `root_id`의 `handoff_transitions`, `handoff_tickets`, `handoff_threads` 레코드와 `.guard/board/<root_id>.md`(`BoardWriter.Delete(rootID)`)를 삭제하고 관련 `Scope Lock`을 재계산한다.
   - **개별 메시지 삭제**: 해당 메시지의 `handoff_transitions` 및 `handoff_tickets` 행을 삭제하고 관련 `Scope Lock`을 재계산한다. **스레드의 마지막 메시지가 삭제되면 빈 스레드를 남기지 않고 해당 `handoff_threads` 행과 보드 파일(`BoardWriter.Delete`)도 함께 삭제**한다.
4. **`ThreadID` / `ParentID` 귀속 규약**:
   - `ThreadID`와 `ParentID`가 동시에 전달되면 **`ThreadID`를 우선**한다.
   - 지정된 `ThreadID`가 존재하지 않으면 신규 스레드를 암묵 생성하지 않고 **`ErrNotFound` (HTTP 404)**를 반환한다.
   - `ThreadID`가 비어 있고 `ParentID`만 전달된 경우(하위 호환), 해당 `ParentID` 메시지의 `root_id`를 조회해 귀속한다(없으면 `ErrNotFound`).
   - 둘 다 비어 있으면 새 스레드(`root_id = 새 메시지 ID`, `status = open`)를 생성한다.

### 3.4 선행 버그 수정: `guard-web` 워크스페이스 심볼릭 링크 정규화
- 대상: `cmd/guard-web/main.go` (`resolveWorkspaceRoot`)
- 수정: `filepath.Abs` 이후 `filepath.EvalSymlinks`를 적용(실패 시 `Abs` 폴백)하여 CLI(`cmd/guard/main.go`)와 동일한 정규화 경로를 사용한다.
- 효과: `guard-web` 승인 시 활성 세션을 정상 매칭하여 실시간 `.inbox` Push 알림과 즉시 Scope Lock 바인딩이 정상 동작한다.

### 3.5 `guard handoff watch` 자동 기상 연동 (Reactive Wakeup)
`guard-web`에서 승인 클릭 후 CLI로 이동해 수동으로 작업 개시를 지시하지 않아도 되도록 `Watcher`(`internal/hub/handoff/watcher.go`)를 v3 3-상태 모델에 맞춘다.

1. **감지 대상**: 기존 `delivered` 대신 `Coordinator.Inbox(ctx, mode, sessionID)`의 **`sent` 상태 메시지** 중 `watch`가 새로 수신한 항목(중복 기상 방지를 위해 마지막 확인 시점/ID 이후 도착분 또는 미소비 항목 기준)을 감지한다.
2. **stdout 작업 지시서 출력 후 즉시 종료**:
   - 새 `sent` 메시지가 감지되면 `watch` 프로세스는 해당 메시지의 **ID·스레드(`root_id`)·발신→수신·제목·참조 문서(`references`)·수정 대상(`targets`)·상세 본문(`payload`)**을 표준 출력(stdout)으로 출력하고 `exit 0`으로 종료한다.
   - Antigravity 런타임은 백그라운드 명령 종료 시 stdout 전체를 알림으로 에이전트에 자동 주입하므로(Reactive Wakeup), 대기 중이던 세션이 별도 수동 입력 없이 즉시 깨어나 작업을 개시한다.
3. **운영 흐름**: 세션 시작 시 최초 1회 대기 모드를 켜두면 `guard handoff watch` 대기 → `guard-web` 승인 → 자동 기상·작업 수행 → 다음 모드로 `send` → 다시 `watch` 대기로 연쇄 자동화된다.

---

## 4. 저장소·계약·UI 변경 범위

### 4.1 SQLite 스키마 (`internal/hub/handoff/sqlite_store.go`)
스레드를 독립 컨테이너 엔티티(`subject` + `open`/`closed` 상태)로 영속화하기 위해 `handoff_threads` 테이블을 추가한다 (`CREATE TABLE IF NOT EXISTS`로 기존 DB와 무중단 호환).

```sql
CREATE TABLE IF NOT EXISTS handoff_threads (
    root_id    TEXT PRIMARY KEY,
    subject    TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'open', -- 'open' | 'closed'
    closed_by  TEXT,
    closed_at  DATETIME,
    updated_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_threads_status ON handoff_threads(status);
```

- 새 스레드 생성 시 `handoff_threads`에 `(root_id, subject, 'open')` 행을 생성한다.
- 각 메시지(`handoff_tickets`)는 `root_id`로 스레드에 독립 소속되며, `parent_id` 링크에 의존하지 않는다 (`parent_id` 컬럼은 기존 DB 호환을 위해 nullable 유지하되 런타임 로직에서 의존 제거).
- 기존 DB에 `handoff_threads` 행이 없는 `root_id`는 조회 시 **모든 기존 티켓이 terminal(`resolved`, `cancelled`, `rejected`, `acked`)이면 `closed`, 그 외에는 `open`**으로 판정하고, `subject`는 최초 메시지의 `summary`로 폴백한다.

### 4.2 Go 백엔드 계약 (`internal/hub/handoff/`, `internal/adapters/web/contract/`)
- **`internal/hub/handoff/model.go` & `contract.go`**:
  - `StatusSent HandoffStatus = "sent"` 정본 추가 (`StatusPendingApproval`, `StatusSent`, `StatusRejected` 3종).
  - `ThreadStatus` (`ThreadOpen = "open"`, `ThreadClosed = "closed"`), `ThreadState` DTO 추가.
  - `SendRequest`에 `ThreadID string` 추가 (`ParentID`는 하위 호환용, 동시 전달 시 `ThreadID` 우선).
  - `BoardWriter`에 `Delete(rootID string) error` 추가 (파일 락 기반 안전한 보드 파일 삭제).
  - `Store` / `Coordinator`에 `CloseThread`, `ReopenThread`, `DeleteThread`, `DeleteMessage(ctx, id) (deletedRootID string, err error)`, `GetThreadState`, `ListThreadStates`, `SyncSessionScope`, `Inbox(ctx, mode, sessionID) ([]HandoffItem, error)` 추가.
  - 레거시 상태 머신 메서드(`Cancel`, `Start`, `Ask`, `Resolve`, `Reply`, `ConsumeQueuedForMode`, `CreateChildAndWaitParent`, `ResolveAndWakeParent`, `ClaimQueuedForMode`)는 Stage 1에서 일괄 제거할 수 있도록 계약 인터페이스에서 제거한다.
  - `Approve()`는 세션 유무와 무관하게 항상 `StatusSent`로 전이하고, 활성 세션이 있으면 Push 알림 + Scope Lock 적용.
- **`internal/adapters/web/contract/`**:
  - `OverviewResponse.ActiveThreadsCount`는 `open` 스레드 수, `ClosedThreadsCount`는 `closed` 스레드 수를 의미.
  - `ThreadSummary` 및 `ThreadDetailResponse`에 `thread_status: "open" | "closed"`, `closed_at?`, `closed_by?` 추가.
  - 신규 엔드포인트 (기존 `/api/...` 체계 통일):
    - `POST /api/threads/{rootId}/close`
    - `POST /api/threads/{rootId}/reopen`
    - `DELETE /api/threads/{rootId}` (스레드 삭제)
    - `DELETE /api/messages/{id}` (개별 메시지 삭제)
  - 기존 메시지별 `ask` / `reply` / `resolve` / `cancel` 계약 메서드 및 엔드포인트 제거.

### 4.3 프론트엔드 계약 및 UI (`web/src/`)
- **`web/src/contract/schema.ts` & `api.ts` & `store.ts` & `components.ts`**:
  - `MessageStatus = 'pending_approval' | 'sent' | 'rejected'` (레거시 값은 표시 유틸에서 `sent`로 매핑).
  - `ThreadStatus = 'open' | 'closed'`.
  - `ThreadBoxFilter = 'open' | 'pending_approval' | 'closed'` (3단 메일함 확정).
  - `ApiClient` 및 `useThreadStore`에 `closeThread(rootId)`, `reopenThread(rootId)`, `deleteThread(rootId)`, `deleteMessage(messageId)` 추가하고 레거시 메서드(`askMessage`, `replyMessage`, `resolveMessage`, `cancelMessage`) 제거.
- **UI 컴포넌트 (`SidebarPane.vue`, `ThreadListPane.vue`, `ThreadDetailPane.vue`, `MessageCard.vue`)**:
  - `ThreadDetailPane.vue`:
    - 스레드 상단 툴바(`[ ← 뷰 이름 ] ... [ 스레드 닫기 / 다시 열기 ] [ 삭제 ] [ 이전 ] [ 다음 ]`)에 스레드 상태 토글 버튼과 `삭제` 버튼(확인 모달 포함)을 배치한다. 앱 전역 `Topbar`에는 두지 않는다.
    - **메시지 타래 정렬**: **최신 메시지 상단 (`created_at DESC`)** — 스레드 진입 시 방금 도착한 `승인 대기` 메시지와 `승인/반려` 버튼이 스크롤 없이 최상단에 노출된다. (전체 시간순 독해는 `공유 보드` 탭 활용)
  - `MessageCard.vue`: 개별 메시지의 `완료 처리` / `작업 취소` 버튼 제거 → `pending_approval`일 때만 `승인` / `반려` 버튼 노출. 우측 상단에 개별 메시지 `삭제` 버튼(확인 모달 포함)을 두어 독립 삭제를 지원한다.
  - `ThreadListPane.vue`: 스레드 목록 정렬은 **최신 스레드 상단 (`updated_at DESC`)**을 유지하고, 각 스레드 행의 상태 배지를 `승인 대기` / `진행 중(Open)` / `종료(Closed)` 3종으로 단순화.
  - **발신/수신 노드 표시 단순화 (공통)**: `REVIEW(a363ec6d) → PLAN(2f9511e3)`처럼 괄호 안의 랜덤 세션 ID를 노출하지 않고, 모드명만 **`REVIEW → PLAN`** 으로 표시한다 (`mode`가 비어 있고 `session_id`만 있는 경우에만 폴백 표시, 세션 ID 확인이 필요하면 호버 `title` 툴팁으로 제공).

### 4.4 CLI · TUI · 에이전트 규칙
- **CLI (`cmd/guard/handoff.go`)**:
  - `guard handoff send --thread <root-id>` 추가 (`--parent <msg-id>`는 하위 호환 별칭으로 해당 메시지의 스레드에 귀속).
  - `guard handoff close <root-id>` / `guard handoff reopen <root-id>` / `guard handoff delete <root-id|message-id>` 추가 (운영자 전용).
  - `guard handoff inbox`: 3.1절 "최신 `sent` 메시지 규칙"으로 단순화.
  - `guard handoff watch`: 3.5절 v3 `sent` 감지 및 작업 지시서(`summary`, `references`, `targets`, `payload`) 전체 stdout 출력 후 종료.
  - `start`, `ask`, `reply`, `ack`, `resolve`, `cancel` 서브커맨드는 제거하거나 deprecated 안내(또는 no-op 호환) 처리.
- **TUI (`internal/adapters/tui/`)**:
  - 상태 필터 및 단축키를 `pending_approval / sent / rejected` + 스레드 `close/reopen`에 맞춰 정리.
- **에이전트 규칙 (`.agents/rules/guard-workflow.md`, `AGENTS.md`)**:
  - `guard handoff ack <id>` 의무 규칙 제거. 에이전트 워크플로우를 **`inbox` 확인 → 작업 수행 → `send` 발행** 2단계로 단순화.
  - 자동 기상(Reactive Wakeup) 대기 모드 사용 시 `guard handoff watch` 백그라운드 대기 → 기상 시 작업 수행 → 다음 모드 `send` → 재대기 루프 가이드 명시.

### 4.5 화면 구성 목업 (UI Mockup HTML)

#### ① 목록 화면 (List View — `받은 편지함 (Open)`)

<div style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; border: 1px solid #e2e8f0; border-radius: 10px; overflow: hidden; background: #ffffff; color: #0f172a; font-size: 13px; margin: 12px 0;">
  <!-- Topbar -->
  <div style="height: 44px; background: #f8fafc; border-bottom: 1px solid #e2e8f0; display: flex; align-items: center; justify-content: space-between; padding: 0 16px;">
    <div style="display: flex; align-items: center; gap: 10px;">
      <strong style="font-size: 14px;">Guard Control Tower</strong>
      <span style="font-size: 11px; color: #64748b; background: #e2e8f0; padding: 2px 8px; border-radius: 4px;">/kms/guard</span>
    </div>
    <div style="display: flex; align-items: center; gap: 8px; font-size: 11px;">
      <span style="color: #15803d; background: #dcfce7; padding: 2px 8px; border-radius: 999px;">● SSE 연결됨</span>
      <span style="color: #b45309; background: #fef3c7; padding: 2px 8px; border-radius: 999px;">승인 대기 1</span>
      <span style="color: #475569; background: #f1f5f9; padding: 2px 8px; border-radius: 999px;">차단 0</span>
    </div>
  </div>
  <!-- Body: 2-Pane -->
  <div style="display: flex; min-height: 290px;">
    <!-- Left Sidebar -->
    <div style="width: 200px; background: #f8fafc; border-right: 1px solid #e2e8f0; padding: 12px 10px; flex-shrink: 0;">
      <div style="background: #2563eb; color: #ffffff; text-align: center; padding: 7px 10px; border-radius: 6px; font-weight: 600; margin-bottom: 14px;">+ 새 메시지</div>
      <div style="font-size: 11px; color: #64748b; font-weight: 600; padding: 4px 8px;">메일함</div>
      <div style="display: flex; justify-content: space-between; align-items: center; padding: 6px 8px; border-radius: 6px; background: #e0e7ff; color: #1d4ed8; font-weight: 600;">
        <span>📥 받은 편지함 (Open)</span><span>3</span>
      </div>
      <div style="display: flex; justify-content: space-between; align-items: center; padding: 6px 8px; border-radius: 6px; color: #334155;">
        <span>⚠️ 승인 대기</span><span style="background: #fef3c7; color: #b45309; padding: 0 6px; border-radius: 999px; font-size: 11px;">1</span>
      </div>
      <div style="display: flex; justify-content: space-between; align-items: center; padding: 6px 8px; border-radius: 6px; color: #64748b;">
        <span>🗂️ 종료됨 (Closed)</span><span>12</span>
      </div>
      <div style="font-size: 11px; color: #64748b; font-weight: 600; padding: 12px 8px 4px;">라벨</div>
      <div style="display: flex; justify-content: space-between; padding: 4px 8px; color: #334155;"><span><span style="color: #16a34a;">●</span> PLAN</span><span style="color: #64748b; font-size: 11px;">1</span></div>
      <div style="display: flex; justify-content: space-between; padding: 4px 8px; color: #334155;"><span><span style="color: #16a34a;">●</span> DEV</span><span style="color: #64748b; font-size: 11px;">1</span></div>
      <div style="display: flex; justify-content: space-between; padding: 4px 8px; color: #334155;"><span><span style="color: #16a34a;">●</span> TEST</span><span style="color: #64748b; font-size: 11px;">1</span></div>
      <div style="display: flex; justify-content: space-between; padding: 4px 8px; color: #64748b;"><span>○ REVIEW</span></div>
    </div>
    <!-- Right Main: Thread List -->
    <div style="flex: 1; display: flex; flex-direction: column;">
      <div style="padding: 12px 16px; border-bottom: 1px solid #e2e8f0; display: flex; justify-content: space-between; align-items: center;">
        <strong style="font-size: 15px;">받은 편지함 (Open) <span style="color: #64748b; font-weight: 400; font-size: 13px;">(3)</span></strong>
      </div>
      <!-- Session Strip -->
      <div style="padding: 8px 16px; background: #f8fafc; border-bottom: 1px solid #e2e8f0; display: flex; gap: 8px; flex-wrap: wrap; font-size: 11px;">
        <span style="border: 1px solid #cbd5e1; background: #ffffff; padding: 3px 8px; border-radius: 999px;"><span style="color: #16a34a;">●</span> PLAN(73de) ACTIVE</span>
        <span style="border: 1px solid #cbd5e1; background: #ffffff; padding: 3px 8px; border-radius: 999px;"><span style="color: #16a34a;">●</span> DEV(f7a5) ACTIVE · Scope Locked</span>
        <span style="border: 1px solid #cbd5e1; background: #ffffff; padding: 3px 8px; border-radius: 999px;"><span style="color: #16a34a;">●</span> TEST(2e66) IDLE</span>
      </div>
      <!-- Rows -->
      <div style="display: flex; flex-direction: column;">
        <div style="display: flex; align-items: center; gap: 10px; padding: 10px 16px; border-bottom: 1px solid #f1f5f9; background: #fffbeb;">
          <span style="font-size: 11px; font-weight: 600; color: #b45309; background: #fef3c7; padding: 2px 8px; border-radius: 4px; width: 58px; text-align: center;">승인 대기</span>
          <span style="flex: 1; font-weight: 600;">[DEV] Handoff 3-상태 단순화 구현 완료 — 검증 요청</span>
          <span style="font-size: 11px; color: #475569;">DEV → TEST</span>
          <span style="font-size: 11px; color: #64748b;">💬 3</span>
          <span style="font-size: 11px; color: #94a3b8;">방금</span>
        </div>
        <div style="display: flex; align-items: center; gap: 10px; padding: 10px 16px; border-bottom: 1px solid #f1f5f9;">
          <span style="font-size: 11px; font-weight: 600; color: #1d4ed8; background: #dbeafe; padding: 2px 8px; border-radius: 4px; width: 58px; text-align: center;">진행 중</span>
          <span style="flex: 1;">guard-web 심볼릭 링크 경로 정규화 수정</span>
          <span style="font-size: 11px; color: #475569;">PLAN → DEV</span>
          <span style="font-size: 11px; color: #64748b;">💬 2</span>
          <span style="font-size: 11px; color: #94a3b8;">15분 전</span>
        </div>
        <div style="display: flex; align-items: center; gap: 10px; padding: 10px 16px; border-bottom: 1px solid #f1f5f9;">
          <span style="font-size: 11px; font-weight: 600; color: #1d4ed8; background: #dbeafe; padding: 2px 8px; border-radius: 4px; width: 58px; text-align: center;">진행 중</span>
          <span style="flex: 1;">프론트엔드 계약 검사기 정규식 보완</span>
          <span style="font-size: 11px; color: #475569;">REVIEW → PLAN</span>
          <span style="font-size: 11px; color: #64748b;">💬 4</span>
          <span style="font-size: 11px; color: #94a3b8;">1시간 전</span>
        </div>
      </div>
    </div>
  </div>
</div>

#### ② 스레드 상세 화면 (Thread Detail View — 상단 `Close/Reopen` + 메시지별 `승인/반려`만 노출)

<div style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; border: 1px solid #e2e8f0; border-radius: 10px; overflow: hidden; background: #ffffff; color: #0f172a; font-size: 13px; margin: 12px 0;">
  <!-- Thread Detail Toolbar -->
  <div style="height: 46px; background: #f8fafc; border-bottom: 1px solid #e2e8f0; display: flex; align-items: center; justify-content: space-between; padding: 0 16px;">
    <div style="display: flex; align-items: center; gap: 10px;">
      <span style="border: 1px solid #cbd5e1; background: #ffffff; padding: 4px 10px; border-radius: 6px; font-weight: 500;">← 받은 편지함</span>
      <span style="font-size: 11px; font-weight: 600; color: #1d4ed8; background: #dbeafe; padding: 2px 8px; border-radius: 999px;">OPEN</span>
    </div>
    <div style="display: flex; align-items: center; gap: 8px;">
      <span style="border: 1px solid #0f172a; background: #0f172a; color: #ffffff; padding: 5px 12px; border-radius: 6px; font-weight: 600; font-size: 12px;">✓ 스레드 닫기 (Close)</span>
      <span style="border: 1px solid #fecaca; background: #ffffff; color: #dc2626; padding: 5px 10px; border-radius: 6px; font-weight: 500; font-size: 12px;">삭제</span>
      <span style="border: 1px solid #cbd5e1; background: #ffffff; padding: 4px 10px; border-radius: 6px; color: #64748b;">이전</span>
      <span style="border: 1px solid #cbd5e1; background: #ffffff; padding: 4px 10px; border-radius: 6px;">다음</span>
    </div>
  </div>
  <!-- Thread Subject & Tabs -->
  <div style="padding: 14px 16px 0; border-bottom: 1px solid #e2e8f0;">
    <div style="font-size: 16px; font-weight: 700; margin-bottom: 4px;">Handoff 3-상태 단순화 및 Scope Lock 재계산</div>
    <div style="font-size: 11px; color: #64748b; margin-bottom: 10px;">root_id: hnd-20261205-a1b2c3d4 · 메시지 2건</div>
    <div style="display: flex; gap: 16px; font-size: 12px;">
      <span style="padding-bottom: 8px; border-bottom: 2px solid #2563eb; color: #2563eb; font-weight: 600;">메시지 타래 (2)</span>
      <span style="padding-bottom: 8px; color: #64748b;">공유 보드</span>
      <span style="padding-bottom: 8px; color: #64748b;">Git Diff</span>
    </div>
  </div>
  <!-- Messages (Latest First: created_at DESC) -->
  <div style="padding: 16px; display: flex; flex-direction: column; gap: 12px; background: #f8fafc;">
    <!-- Latest Message: PENDING_APPROVAL (Top, Only Approve / Reject buttons) -->
    <div style="border: 1px solid #f59e0b; border-radius: 8px; background: #ffffff; padding: 12px 14px;">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px;">
        <div style="display: flex; align-items: center; gap: 8px;">
          <span style="font-size: 11px; font-weight: 600; color: #b45309; background: #fef3c7; padding: 2px 7px; border-radius: 4px;">승인 대기</span>
          <strong>DEV → TEST</strong>
          <span style="font-size: 11px; color: #64748b;">VERIFY · hnd-20261205-e5f6a7b8</span>
        </div>
        <div style="display: flex; align-items: center; gap: 8px;">
          <span style="font-size: 11px; color: #94a3b8;">방금</span>
          <span style="font-size: 11px; color: #94a3b8; border: 1px solid #e2e8f0; padding: 1px 6px; border-radius: 4px;">삭제</span>
        </div>
      </div>
      <div style="color: #334155; margin-bottom: 10px;">구현 완료 및 빌드 게이트 통과 — 단위/통합 테스트 검증 요청</div>
      <div style="display: flex; gap: 8px; padding-top: 8px; border-top: 1px solid #f1f5f9;">
        <span style="background: #16a34a; color: #ffffff; padding: 5px 14px; border-radius: 6px; font-weight: 600; font-size: 12px;">승인 및 전송</span>
        <span style="border: 1px solid #ef4444; color: #dc2626; background: #ffffff; padding: 5px 14px; border-radius: 6px; font-weight: 600; font-size: 12px;">반려</span>
      </div>
    </div>
    <!-- Older Message: SENT (Below, No action buttons - immutable record) -->
    <div style="border: 1px solid #e2e8f0; border-radius: 8px; background: #ffffff; padding: 12px 14px;">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px;">
        <div style="display: flex; align-items: center; gap: 8px;">
          <span style="font-size: 11px; font-weight: 600; color: #15803d; background: #dcfce7; padding: 2px 7px; border-radius: 4px;">전송됨 (SENT)</span>
          <strong>PLAN → DEV</strong>
          <span style="font-size: 11px; color: #64748b;">TASK · hnd-20261205-a1b2c3d4</span>
        </div>
        <div style="display: flex; align-items: center; gap: 8px;">
          <span style="font-size: 11px; color: #94a3b8;">09:40</span>
          <span style="font-size: 11px; color: #94a3b8; border: 1px solid #e2e8f0; padding: 1px 6px; border-radius: 4px;">삭제</span>
        </div>
      </div>
      <div style="color: #334155; margin-bottom: 6px;">SQLite handoff_threads 테이블 추가 및 3-상태 모델 구현 요청</div>
      <div style="font-size: 11px; color: #64748b;">🎯 Targets: <code>internal/hub/handoff/**</code>, <code>cmd/guard-web/main.go</code></div>
    </div>
  </div>
</div>

> *참고: 스레드가 `CLOSED` 상태일 때는 상단 툴바 버튼이 `↺ 다시 열기 (Reopen)`으로 전환되며, 상태 배지는 회색 `CLOSED`로 표시된다.*

---

## 5. 단계별 실행 계획

| 단계 | 담당 모드 | 작업 내용 | 검증 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | **PLAN** | 본 설계서 미결정 항목(6장) 확정 → `internal/hub/handoff/{model,contract}.go`, `internal/adapters/web/contract/**`, `web/src/contract/{schema,api,store,components}.ts` 계약 갱신 | `make contract-check-web`, `make contract-check-frontend` |
| **Stage 1** | **DEV** | ① `cmd/guard-web/main.go` `EvalSymlinks` 수정<br>② `sqlite_store.go` `handoff_threads` 추가, `BoardWriter.Delete`, `rules.go`/`coordinator.go` 3-상태·`Inbox`·`SyncSessionScope`·삭제 구현, `watcher.go` v3 `sent` 감지 및 stdout 작업 지시서 출력 반영, 레거시 메서드 제거<br>③ Web BE/FE `close`/`reopen`/`delete` API(`/api/threads/...`, `/api/messages/...`), 확인 모달 UI, 메시지 타래 `created_at DESC` 정렬, 노드 라벨 단순화(`REVIEW → PLAN`), 3단 메일함 반영<br>④ CLI(`send --thread`, `close`/`reopen`/`delete`, `watch`, 레거시 제거), TUI 및 `.agents/rules/guard-workflow.md` 갱신 | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` |
| **Stage 2** | **TEST** | 단위/통합 테스트 갱신: 오프라인 승인 후 부트스트랩 Scope Lock 바인딩, `inbox` 최신 `sent` 필터링, `Watcher` v3 `sent` 감지 및 중복 기상 방지, `Close`/`Reopen` 수동 토글 및 Scope Lock 해제, `closed` 스레드에 후속 `send` 시 자동 재오픈 미발생 검증, 레거시 DB 호환성 | `go test -race ./...`, `make test-frontend` |
| **Stage 3** | **REVIEW** | 전체 결정론적 게이트 + 보안 경계(Scope Lock 우회 불가 여부) 및 계약 정합성 최종 리뷰 | `make review-web`, `make gate-fast` |

---

## 6. 확정된 설계 결정 (Finalized Decisions)

1. **스레드 `Close` / `Reopen` 및 삭제**: 시스템 자동 전이 없이 전적으로 사람(운영자)이 수동 결정. 스레드 상단 툴바에 `스레드 닫기 / 다시 열기` + `삭제`, 각 메시지 카드에 개별 `삭제` 배치.
2. **정렬 및 표기**: 스레드 목록(`updated_at DESC`)과 스레드 내부 메시지 타래(`created_at DESC`) 모두 **최신 상단**. 발신/수신은 괄호 세션 ID 없이 모드명만 **`REVIEW → PLAN`** 표기.
3. **레거시 CLI (`ack`, `resolve`, `start`, `ask`, `reply`, `cancel`)**: **즉시 제거** (`.agents/rules/guard-workflow.md`와 함께 정리해 `inbox` · `send` 중심으로 단일화). 기존 DB 레코드만 읽기 시 `sent`로 자동 호환 매핑.
4. **좌측 사이드바 메일함**: **`받은 편지함 (Open)` · `승인 대기` · `종료됨 (Closed)` 3단 구성** (`ThreadBoxFilter = 'open' | 'pending_approval' | 'closed'`).
