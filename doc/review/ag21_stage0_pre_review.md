# AG-21 Stage 0 시간순 실행 트레일 UI 설계서 및 계약 사전 리뷰

- **티켓**: `hnd-20261222-066bb03b` (Thread: `hnd-20261222-066bb03b`)
- **검토 대상**:
  - `doc/task/29_ag21_execution_step_trail_plan.md`
  - `internal/adapters/web/contract/schema/thread.go`
  - `web/src/contract/schema.ts`
  - `web/src/contract/components.ts`
- **판정**: **CHANGES_REQUESTED** (`P0 1건`, `P1 2건`, `P2 3건` — 개발 착수 전 설계·계약 보완 요청)

---

## 1. 선행 검증 및 계약 정합성

| 점검 항목 | 결과 | 비고 |
| :--- | :--- | :--- |
| `go vet ./internal/adapters/web/contract/...` | PASS | 컴파일 오류 없음 |
| `make contract-check-frontend` | PASS | 32 Vue files, 185 PLAN contract symbols verified |
| Go ↔ TS 1:1 미러링 | PASS | `StageArtifact.RejectReason`, `PipelineStageNode.(StepID, StepIndex, IsCurrent, HandoffType)`, `ThreadPipelineSummary.(FocusStepID, TotalSteps)` 일치 |
| 하위 호환성 | PASS | 전 항목 순수 확장(Additive, `omitempty` / optional) |

### 긍정 평가 (사용자 가치 측면)
- 고정 5슬롯 덮어쓰기를 시간순 누적 트레일로 전환하고 `is_current`를 우측 최신 노드에 고정한 방향성이 AG-21의 핵심 문제(위치 혼란, 과거 이력 은닉, 미래 `idle` 혼재)를 정확히 해결합니다.
- 실시간 세션 상태(`active_tool`, `deny_count`)를 `is_current`에만 연결하고 과거 스텝을 `unobserved`로 정직 표기하는 원칙이 신뢰성을 높입니다.
- `primaryPendingMessage`와 일치하는 `HUMAN` 스텝에서만 `StageInspector`를 숨기고 과거 완료 `HUMAN` 스텝은 열람 가능하게 둔 규칙, 그리고 SSE 갱신 시 과거 스텝 포커스 유지 규칙이 실사용 UX에 잘 부합합니다.

---

## 2. 지적 사항 (비즈니스 목표 · 실사용자 관점)

### [P0] `toMode == "all"`(또는 빈 `toMode`) 브로드캐스트 `pending_approval` 상태 누락
- **위치**: `doc/task/29_ag21_execution_step_trail_plan.md` §3.1, §3.3
- **문제**: §3.1에서 `toMode == "all"`이거나 빈 값이면 수신 스텝을 생성하지 않으므로 메시지는 발신 스텝의 `outgoingMsg`에만 존재합니다. 그러나 §3.3 `현재 스텝` 상태 판정은 `incomingMsg.Status == pending_approval` 및 `incomingMsg.Status == sent`만 검사합니다. 그 결과 `PLAN → ALL [pending_approval]`(또는 에스컬레이션) 메시지가 `paused`/`blocked` 및 `AttentionWait`/`AttentionBlocked`로 잡히지 않을 수 있습니다.
- **보완 요청**:
  - `현재 스텝` 및 `AttentionLevel` 도출 규칙에 `outgoingMsg.Status == pending_approval`(수신 스텝 미생성 케이스 포함) 조건을 명시하십시오.
  - §3.2 시나리오 표에 `to=all` 브로드캐스트 케이스(`pending_approval` / `sent`)를 추가하십시오.

### [P1] 현재 활성 실행 스텝(`running`) 클릭 시 Handoff Artifact 빈 화면
- **위치**: `doc/task/29_ag21_execution_step_trail_plan.md` §3.4, §5.4
- **문제**: §3.4는 `outgoingMsg != nil`이거나 `outgoingMsg == nil && mode == "human"`일 때만 `StageArtifact`를 생성합니다. 운영자가 진행 중인 스텝(예: `#4 DEV ●`)을 클릭해 *"지금 DEV가 무엇을 지시받아 어떤 Scope Lock·참조 문서로 작업 중인가?"*를 확인하려 할 때 `StageInspector` 우측 컬럼이 빈 문구(`"전달된 Handoff Artifact가 아직 없습니다."`)로 표시되어 §2 원칙 #2("어느 노드를 클릭해도 즉시 컨텍스트 조회")를 충족하지 못합니다.
- **보완 요청**:
  - `outgoingMsg == nil && incomingMsg != nil`인 실행 스텝(`running`/`paused`)에도 `incomingMsg`를 `StageArtifact`로 노출하고, `StageInspector` 헤더/라벨을 발신 건(`전달 Handoff Artifact`)과 수신 건(`수신 Handoff Artifact · 현재 작업 컨텍스트`)으로 명확히 구분하는 규칙을 §3.4·§5.4에 반영하십시오. (기존 계약 필드만으로 표현 가능, 필요 시 `direction?: 'incoming' | 'outgoing'` 선택 확장.)

### [P1] Level 1 `+N` 축약·20스텝 윈도우링 시 숨겨진 주의 스텝 신호 소실
- **위치**: `doc/task/29_ag21_execution_step_trail_plan.md` §3.5, §5.1, §5.2
- **문제**: Level 1은 최신 5개(또는 `compact` 4개) 스텝만 표시하고 `ListThreads`는 최신 20개 스텝만 반환합니다. 병렬/다중 대기 스레드에서 미해소 `pending_approval`이나 `blocked` 스텝(`FocusStepID`)이 표시 창 밖에 위치하면, 카드가 **"개입 필요"** 그룹에 있는데도 보이는 칩들은 모두 `✓`이고 `+N` 배지에는 아무 경고가 없어 운영자가 원인을 놓치게 됩니다.
- **보완 요청**:
  - §5.2 `ThreadListPane`의 `<PipelineGraph>`에 `:focused-step-id="thread.pipeline?.focus_step_id"`를 전달하도록 명시하십시오.
  - `focus_step_id`가 `visibleStages` 밖에 있고 스레드에 주의 상태(`blocked`/`wait`)가 있을 때, `+N` 축약 배지에 주의 시맨틱 톤·툴팁(`"이전 N개 단계 중 확인 필요 항목 있음"`)을 표시하는 규칙을 §5.1에 추가하십시오. (필요 시 `PipelineGraphProps`에 `attentionLevel?: AttentionLevel` 또는 `hasHiddenAttention?: boolean` 선택 추가.)

### [P2] 과거 반려 스텝 문구의 사실 정확성
- **위치**: `doc/task/29_ag21_execution_step_trail_plan.md` §3.3
- **문제**: `thread_status == closed`이거나 재시도 없이 다른 모드로 넘어간 과거 반려 스텝까지 일괄 `"반려 후 재시도됨"`으로 표기하면 실제 이력과 다른 인상을 줍니다.
- **보완 요청**: 후속 동일 발신 재전송이 실제로 있는 경우에만 `"반려 후 재시도됨"`으로 표기하고, 그 외에는 `"반려됨 (후속 진행)"` / `"반려됨 (종료)"` 등 사실에 부합하는 문구로 구분하십시오.

### [P2] `step_id` 안정성 명세 명확화
- **위치**: `doc/task/29_ag21_execution_step_trail_plan.md` §3.3
- **문제**: `"step-1"`, `"step-2"` 같은 위치 기반 ID는 append-only에서는 밀리지 않으나, `DELETE /api/messages/{id}`로 중간 메시지를 삭제하면 뒤 번호가 재정렬됩니다.
- **보완 요청**: "append-only 추가 시 기존 스텝 ID 유지, 메시지 삭제 시 재번호 가능(§5.3 포커스 폴백으로 안전 복구)"로 명세를 정직하게 보완하십시오.

### [P2] 설계서·계약 주석 소규모 정리
- **위치**: `doc/task/29_ag21_execution_step_trail_plan.md` §4.3, `web/src/contract/components.ts`
- **내용**:
  - 설계서 §4.3의 초안 흔적(`expandAll?: [] 대신...`)을 확정안(`expandTrail: []`)으로 깔끔히 정리.
  - `components.ts`의 `ThreadListPaneEmits.selectThread(rootId, focusStage?)`와 `ThreadDetailPaneProps.initialFocusStage`에 `step_id` 또는 `mode`를 수용한다는 짧은 주석 추가(호환 유지).

---

## 3. 재리뷰 결과 (`hnd-20261222-c2d1b7e6`)

- **최종 판정**: **APPROVED** (이전 지적 P0 1건 · P1 2건 · P2 3건 전량 해소 확인)

| 항목 | 해소 확인 |
| :--- | :--- |
| **[P0] 브로드캐스트 `pending_approval`** | §3.2 시나리오 표(`ALL [pending_approval]`, `ALL [sent]`) 및 §3.3 과거/현재 스텝·`AttentionLevel` 규칙 반영 확인 |
| **[P1] 활성 실행/대기 스텝 Artifact** | `StageArtifact.Direction`(`thread.go:156`) / `direction`(`schema.ts:145`) 1:1 추가, §3.4 수신 컨텍스트 노출 및 §5.4 타이틀 구분 확인 |
| **[P1] Level 1 `+N` 숨김 주의 신호** | `PipelineGraphProps.attentionLevel`(`components.ts:113`), §5.1 `hasHiddenAttention` 톤/툴팁 규칙, §5.2 `:focused-step-id`·`:attention-level` 전달 확인 |
| **[P2] 과거 반려 문구 구분** | `"반려 후 재시도됨"` / `"반려됨 (종료)"` / `"반려됨 (후속 진행)"` 사실 기반 구분 및 종료 스레드 마지막 반려 처리 확인 |
| **[P2] `step_id` 안정성 명시** | append-only 유지 및 `DELETE /api/messages/{id}` 재번호 가능성·§5.3 폴백 명시 확인 |
| **[P2] 설계서·주석 정리** | §4.3 `expandTrail: []` 확정 문구 정리, `components.ts:102, 171` 주석 추가 확인 |

### 선행 검증 재확인
- `go vet ./internal/adapters/web/contract/...`: PASS
- `make contract-check-frontend`: PASS (32 Vue files, 185 PLAN contract symbols verified)

> **결론**: Stage 0 설계 및 Go/TS 계약 동결을 승인합니다. `PLAN`은 Stage 1(`DEV`) 구현 티켓 발행을 진행해 주십시오.
