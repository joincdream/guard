# AG-21: 시간순 실행 트레일(Execution Step Trail) UI/UX 개편 설계 및 개발 계획서

- **Jira 이슈**: `AG-21` — `[Guard Web] 고정 5슬롯 파이프라인을 시간순 실행 트레일(Execution Step Trail) UI로 개편`
- **작성일**: 2026-12-22
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](./28_ag19_hotl_pipeline_ui_plan.md)

---

## 1. 배경 및 문제 정의

`AG-19`에서 도입한 고정 5슬롯 파이프라인(`PLAN - DEV - TEST - REVIEW - HUMAN`)은 CI/CD형 선형 프로세스를 전제하며, `pipeline_builder.go`가 스레드 내 모든 메시지를 모드별 단일 슬롯으로 덮어쓰기(collapse)합니다.

실제 Guard 기반 멀티 에이전트 개발 작업은 고정 선형 흐름이 아니라 아래와 같이 유동적으로 왕복·반복됩니다(예: 실제 `AG-19` 스레드 `hnd-20261221-33ef092f`):

```text
PLAN → REVIEW → PLAN → DEV → REVIEW → DEV → TEST → DEV → TEST → REVIEW → PLAN → HUMAN
```

이로 인해 실사용 시 3가지 구조적 불편이 발생합니다.

1. **현재 작업 위치 혼란**: 아직 `DEV` 전인 사전 리뷰(`PLAN → REVIEW`) 단계에서도 `PLAN - DEV - TEST - REVIEW` 고정 슬롯의 오른쪽 `REVIEW`에 불이 들어와, 지금 몇 번째 루프의 어디에 있는지 직관적으로 파악하기 어렵습니다.
2. **과거 이력 은닉**: 동일 모드가 여러 차례 실행될 때 `StageArtifact`는 마지막 1건만 남고 이전 이력은 `"N차 전달 · 이전 건은 하단 메시지 타래 참조"`로 묻혀, 과거 산출물·반려 사유·승인 지시어를 클릭 한 번으로 확인할 수 없습니다.
3. **미래 단계와 실행 이력의 혼재**: 아직 수행되지 않은 단계(`idle`)와 실제 수행된 단계가 같은 트랙에 섞여 있어, 실제 경로와 남은 필수 관문(AG-17)이 혼동됩니다.

---

## 2. 설계 원칙

1. **시간순 실행 트레일 (Execution Step Trail)**
   - 실제 발생한 핸드오프 순서대로 스텝 노드를 좌→우로 순차 누적합니다.
   - **현재 위치는 항상 맨 오른쪽(최신) 노드**(`is_current: true`)로 고정되어 즉시 인지됩니다.
2. **스텝 단위 1:1 인스펙션**
   - 각 노드는 모드명이 아닌 고유 스텝 키(`step_id`, `step_index`)로 식별됩니다.
   - 과거 어느 노드를 클릭해도 `StageInspector`에서 해당 시점의 Handoff Artifact·참조 문서·Scope Lock·승인 지시어·반려 사유를 즉시 조회할 수 있습니다.
3. **긴 스레드(20~40홉) 스캔 성능 유지**
   - **Level 1 보드 목록**: 최근 5개(자율 진행 `compact` 행은 4개) 스텝만 표시하고 앞단은 `+N` 축약 배지로 접습니다.
   - **Level 2 상세 화면**: 전체 실행 트레일을 가로 스크롤 영역에 표시하며, 진입 시 포커스(또는 최신 우측) 노드로 자동 스크롤합니다.
4. **역할 분리 및 정직한 관측 표기**
   - **실행 트레일**: 지금까지 실제로 거친 단계와 현재 지점만 표시합니다(미래 `idle` 슬롯 생성 금지).
   - **남은 필수 관문(AG-17)**: 기존 `WorkflowGateStrip`에서 미충족/무효화 관문 체크리스트를 전담합니다.
   - **실시간 세션 상태**: `active_tool`·`deny_count` 등 실시간 세션 관측치는 **최신 활성 스텝(`is_current: true`)** 에만 바인딩합니다. 과거 스텝에 현재 세션의 DENY나 실행 중 스피너를 섞지 않습니다.
5. **AG-19 Quiet Surface 디자인 토큰 준수**
   - `web/src/styles/tokens.css`의 기존 시맨틱 토큰만 사용하며, 원시 색상·인라인 `style=`·`<style>` 블록을 금지합니다.

---

## 3. 스텝 트레일 도출 알고리즘 (Backend Core)

`internal/adapters/web/internal/service/pipeline_builder.go`는 시간순(`created_at ASC`, 동률 시 `id ASC`)으로 정렬된 `Messages`를 순회해 스텝 시퀀스 `[]stepDraft`를 생성합니다.

### 3.1 스텝 구성 규칙

각 `stepDraft`는 `{stepIndex, mode, incomingMsg, outgoingMsg}`를 가집니다.

```text
for each msg in Messages (oldest -> newest):
  fromMode = resolveTargetMode(msg.From, sessModeByID)  // 빈 값이면 "unknown"
  toMode   = resolveTargetMode(msg.To, sessModeByID)

  1) 발신 스텝 결정:
     - steps가 비어 있으면 새 스텝 {mode: fromMode, outgoingMsg: msg} 추가
     - 직전 스텝(last)의 outgoingMsg == nil && last.mode == fromMode 이면
       last.outgoingMsg = msg 로 결합 (연속 중복 노드 방지: A→B, B→C ⇒ [A]→[B]→[C])
     - 그 외(직전 스텝이 이미 발신 완료되었거나 다른 모드인 경우 — 재전송·팬아웃·재오픈 후속 작업 등)에는
       새 스텝 {mode: fromMode, outgoingMsg: msg} 추가

  2) 수신 스텝 생성:
     - msg.Status == "rejected" 이면 수신 스텝을 생성하지 않음 (전달이 반려되어 발신 스텝에서 멈춤)
     - msg.Status in ("sent", "pending_approval") 이고 toMode != "" && toMode != "all" 이면
       새 스텝 {mode: toMode, incomingMsg: msg, outgoingMsg: nil} 추가
```

### 3.2 주요 시나리오 검증

| 시나리오 | 메시지 시퀀스 | 생성되는 실행 트레일 |
| :--- | :--- | :--- |
| 최초 위임 승인 대기 | `M1: PLAN → DEV [pending_approval]` | `#1 PLAN ✓ → #2 DEV ⏸` |
| 일반 왕복 루프 | `M1: PLAN→REVIEW [sent]`, `M2: REVIEW→PLAN [sent]`, `M3: PLAN→DEV [sent]`, `M4: DEV→TEST [pending_approval]` | `#1 PLAN ✓ → #2 REVIEW ✓ → #3 PLAN ✓ → #4 DEV ✓ → #5 TEST ⏸` |
| 브로드캐스트 승인 대기 | `M1: PLAN → ALL [pending_approval]` | `#1 PLAN ⏸ (전체 전달 승인 대기)` |
| 브로드캐스트 전달 완료 | `M1: PLAN → ALL [sent]` | `#1 PLAN ✓ (단계 전달 완료)` |
| 반려 직후 (미해소) | `M1: PLAN→DEV [sent]`, `M2: DEV→TEST [rejected]` | `#1 PLAN ✓ → #2 DEV ✕ (핸드오프 반려됨)` |
| 반려 후 재전송 | `M1: PLAN→DEV [sent]`, `M2: DEV→TEST [rejected]`, `M3: DEV→TEST [sent]` | `#1 PLAN ✓ → #2 DEV ↺ (반려 후 재시도됨) → #3 DEV ✓ → #4 TEST ●` |
| 최종 보고 후 재오픈 추가 작업 | `... → M21: PLAN→HUMAN [sent]`, `M22: PLAN→DEV [sent]` | `... → #21 PLAN ✓ → #22 HUMAN ✓ → #23 PLAN ✓ → #24 DEV ●` |
| 종료된 스레드 | `M1: PLAN→DEV [sent]`, `M2: DEV→HUMAN [sent]`, `thread_status=closed` | `#1 PLAN ✓ → #2 DEV ✓ → #3 HUMAN ✓ (종료 완료)` |
| 빈 스레드 (방어) | `[]` | `[]` (`total_steps=0`, `attention_level=none`) |

### 3.3 스텝 상태(`PipelineStageState`) 및 스레드 `AttentionLevel` 규칙

- **식별자**:
  - `step_index`: 1부터 시작하는 순번 (`1, 2, ..., N`)
  - `step_id`: `"step-1"`, `"step-2"`, ..., `"step-N"` (append-only 신규 메시지 추가 및 tail 수신→발신 전이 시 기존 스텝 ID 유지; 단, `DELETE /api/messages/{id}`로 중간 메시지를 삭제한 경우 재번호될 수 있으며 §5.3 포커스 폴백으로 안전 복구)
  - `is_current`: 마지막 스텝(`idx == len(steps)-1`)에만 `true`
  - `latest_message_id`: `outgoingMsg.ID`가 있으면 해당 ID, 없으면 `incomingMsg.ID`
  - `handoff_type`: `outgoingMsg.Type`이 있으면 해당 타입, 없으면 `incomingMsg.Type`

- **스텝별 상태 판정**:
  - **과거 스텝 (`is_current == false`)**:
    1. `(incomingMsg.Status == pending_approval || (outgoingMsg.Status == pending_approval && 수신 스텝 미생성))` && `thread_status != closed`:
       - 에스컬레이션이면 `blocked` (`에스컬레이션 판단 대기`), 일반이면 `paused` (`승인 대기` / `승인 대기 · Scope Lock`)
    2. `outgoingMsg.Status == rejected`:
       - 후속 진행 또는 종료로 이미 종결된 과거 반려이므로 **`invalidated`** (`↺`)로 표기해 정상 스레드에 오경보 빨간불(`blocked`)을 남기지 않음.
       - 사유 문구는 사실 기반으로 구분: 이후 동일 발신 모드의 재전송 스텝이 존재하면 `"반려 후 재시도됨"`, 스레드가 `closed`이면 `"반려됨 (종료)"`, 타 모드로 후속 진행된 경우 `"반려됨 (후속 진행)"`.
    3. 그 외: **`passed`** (`✓`, `단계 전달 완료` 또는 `운영자 확인 완료`)
  - **현재 스텝 (`is_current == true`)**:
    - `thread_status == closed`: `outgoingMsg.Status == rejected`이면 `invalidated` (`반려됨 (종료)`), 그 외 `passed` (`종료 완료` / `단계 전달 완료`)
    - `thread_status != closed`: 우선순위 `blocked > invalidated > paused > running > passed > idle`
      1. `blocked`: 에스컬레이션 대기(`incomingMsg` 또는 수신 스텝 미생성 `outgoingMsg`의 `Escalation == true && Status == pending_approval`), 바인딩 세션 `ViolationCount > 0` / 연속 DENY, 또는 `outgoingMsg.Status == rejected` (`핸드오프 반려됨`)
      2. `invalidated`: 해당 모드 워크플로우 관문이 `Applicable && Invalidated && !Satisfied`
      3. `paused`: `incomingMsg.Status == pending_approval` (최종 보고 / Scope Lock / 전달 승인 대기), **수신 스텝 미생성 브로드캐스트(`toMode == "all"` 또는 빈 값) `outgoingMsg.Status == pending_approval`** (`전체 전달 승인 대기` / `승인 대기 · Scope Lock`), 또는 바인딩 세션 `Paused`
      4. `running`: 바인딩 세션 `working` 또는 `incomingMsg.Status == sent` (`mode != human && outgoingMsg == nil`)
      5. `passed`: `mode == human && incomingMsg.Status == sent` (`운영자 확인 완료`) 또는 수신 스텝 미생성 `outgoingMsg.Status == sent` (`단계 전달 완료`)

- **스레드 `AttentionLevel` 및 `FocusStepID` 도출**:
  - 과거에 종결된 반려(`invalidated`)는 `AttentionBlocked`를 유발하지 않습니다.
  - 우선순위: `blocked`(활성 DENY / 에스컬레이션[`incomingMsg` 및 브로드캐스트 `outgoingMsg` 포함] / 현재 스텝 반려) > `wait`(미승인 `pending_approval`[`incomingMsg` 및 브로드캐스트 `outgoingMsg` 포함] 또는 세션 일시정지) > `none`.
  - `FocusStepID`는 위 최우선 주의 스텝의 `step_id`, 없으면 `is_current` 스텝(맨 오른쪽 최신 스텝)의 `step_id`로 설정합니다. `FocusStage`는 하위 호환을 위해 해당 스텝의 `mode`를 병행 채웁니다.

### 3.4 과거 스텝 vs 현재 스텝의 Guardrails & Artifact 분리

- **Artifact (`StageArtifact`)**:
  - 스텝에 `outgoingMsg != nil`이면 **해당 스텝의 `outgoingMsg` 1건**으로 생성하며 `direction: "outgoing"`을 설정합니다(같은 모드의 반복 실행은 트레일에서 직접 독립 노드로 표시).
  - `outgoingMsg == nil && incomingMsg != nil`인 경우(현재 실행 중 `running`, 승인 대기 `paused`, 또는 `HUMAN` 스텝 모두 포함), **`incomingMsg` 1건**을 `direction: "incoming"`으로 생성합니다. 이로써 운영자가 진행 중인 스텝(예: `#4 DEV ●`)을 클릭해도 지금 무엇을 지시받아 어떤 Scope Lock·참조 문서로 작업 중인지 빈 화면 없이 즉시 확인할 수 있습니다.
  - `StageArtifact.RejectReason` 필드를 추가해 반려된 스텝 클릭 시 반려 사유를 바로 확인할 수 있게 합니다.
- **Guardrails (`[]StageGuardrailCheck`)**:
  - **결정론적 Track**:
    - `workflow_gate`: `gate.SatisfiedByTicketID == stepMsgID`이면 `applied`, `gate.InvalidatedByTicketID == stepMsgID`이면 `violated`로 티켓 단위 정확 매핑. (현재 스텝은 기존 관문 미충족/무효화 상태도 함께 표시)
    - `trust_approval`: 해당 스텝 메시지의 승인 모드(`auto` / `manual` / `pending` / `rejected`).
    - `scope_lock`: 현재 스텝은 바인딩 세션 `AllowedWritePaths` 또는 `incomingMsg.Targets`, 과거 스텝은 `incomingMsg.Targets` 기준.
    - `policy`: 현재 스텝(`is_current`)만 활성 세션의 실시간 DENY/도구 호출 관측치를 연결; 과거 스텝은 `unobserved` (`과거 완료 단계 · 실시간 세션 로그 미보존`)로 정직 표기.
  - **비결정론적 Track**:
    - `mode_semantics` (AG-16), 해당 스텝 수신 시 전달된 운영자 지시어(`incomingMsg.ApproveComment`), 해당 스텝의 AI 보고 요약(`outgoingMsg.Summary`).

### 3.5 `ListThreads` 페이로드 윈도우링

- `ListThreads` (`IncludeDetail: false`): `TotalSteps = len(allSteps)`를 항상 정확한 전체 개수로 기록하되, `Stages` 배열은 최신 최대 **20개** 스텝으로 상한을 두어 초대형 스레드에서도 목록 응답 크기를 안정적으로 제한합니다.
- `GetThread` (`IncludeDetail: true`): 모든 스텝(`len(Stages) == TotalSteps`)과 스텝별 `Guardrails`/`Artifact`를 전체 반환합니다.

---

## 4. 계약 변경 명세 (Stage 0 — PLAN 소유)

모든 계약 변경은 **기존 필드를 깨지 않는 순수 확장(Additive)** 으로 설계합니다.

### 4.1 Go 계약 (`internal/adapters/web/contract/schema/thread.go`)

- `StageArtifact`:
  - `+ Direction string \`json:"direction,omitempty"\`` (`"outgoing" | "incoming"`)
  - `+ RejectReason string \`json:"reject_reason,omitempty"\``
- `PipelineStageNode`:
  - `+ StepID string \`json:"step_id,omitempty"\``
  - `+ StepIndex int \`json:"step_index,omitempty"\``
  - `+ IsCurrent bool \`json:"is_current,omitempty"\``
  - `+ HandoffType string \`json:"handoff_type,omitempty"\``
- `ThreadPipelineSummary`:
  - `+ FocusStepID string \`json:"focus_step_id,omitempty"\``
  - `+ TotalSteps int \`json:"total_steps,omitempty"\``

### 4.2 TypeScript DTO 계약 (`web/src/contract/schema.ts`)

Go 계약과 1:1 미러링:
- `StageArtifact`: `direction?: 'outgoing' | 'incoming'`, `reject_reason?: string`
- `PipelineStageNode`: `step_id?: string`, `step_index?: number`, `is_current?: boolean`, `handoff_type?: string`
- `ThreadPipelineSummary`: `focus_step_id?: string`, `total_steps?: number`

### 4.3 프론트엔드 컴포넌트 계약 (`web/src/contract/components.ts`)

- `PipelineGraphProps`:
  ```ts
  export interface PipelineGraphProps {
    stages: PipelineStageNode[];
    focusedStage?: string | null;    // 하위 호환용 모드 포커스
    focusedStepId?: string | null;   // AG-21 스텝 단위 포커스 우선 키
    totalSteps?: number;             // 목록 윈도우링 시 전체 스텝 수
    maxVisibleSteps?: number;        // Level 1 축약 표시 최대 스텝 수 (미지정 시 전체)
    attentionLevel?: AttentionLevel; // 숨겨진 스텝에 주의 항목이 있을 때 +N 배지 톤 강조용
    compact?: boolean;
    interactive?: boolean;
  }
  ```
- `PipelineGraphEmits`:
  - `selectStage: [stageKey: string]` (`stage.step_id ?? stage.mode` 전달 — 시그니처 호환 유지)
  - `expandTrail: []` (`+N` 축약 배지 클릭 시 스레드 상세로 이동해 전체 트레일 열람)
- `ThreadListPaneEmits.selectThread` 및 `ThreadDetailPaneProps.initialFocusStage`:
  - 기존 파라미터·프로퍼티명을 하위 호환 유지하되 `step_id`(AG-21) 또는 `mode`(구형 폴백)를 모두 수용함을 주석으로 명시.

---

## 5. 프론트엔드 UI/UX 변경 명세

### 5.1 `PipelineGraph.vue`
- **키 및 포커스**:
  - `v-for` 키를 `stage.step_id || \`${stage.mode}-${idx}\``로 변경해 동일 모드가 여러 번 반복되어도 Vue DOM 키 충돌이 발생하지 않도록 수정.
  - 포커스 판정: `focusedStepId`가 있으면 `stage.step_id === focusedStepId`, 없으면 `focusedStage`로 하위 호환.
- **축약 윈도우 (`maxVisibleSteps`) 및 숨김 주의 신호**:
  - `visibleStages`: `maxVisibleSteps > 0 && stages.length > maxVisibleSteps`이면 마지막 `maxVisibleSteps`개만 슬라이스.
  - `hiddenCount`: `Math.max(0, (totalSteps ?? stages.length) - visibleStages.length)`.
  - `hasHiddenAttention`: `hiddenCount > 0`이고 `attentionLevel && attentionLevel !== 'none'`이며, `focusedStepId`가 존재하되 `visibleStages` 내에 없는 경우 `true`.
  - `hiddenCount > 0`일 때 좌측 선두에 `+<hiddenCount>` 축약 버튼 표시(클릭 시 `emit('expandTrail')`):
    - `hasHiddenAttention === true`: `attentionLevel === 'blocked'`이면 `status-blocked` 시맨틱 톤(`! +N`), `'wait'`이면 `status-wait` 시맨틱 톤(`⏸ +N`), 툴팁 `"이전 N개 단계 중 확인 필요 항목 있음"`.
    - 일반 상태: 중립 톤(`border-border-subtle bg-surface-subtle text-fg-muted`), 툴팁 `"이전 N개 단계 보기"`.
- **스텝 칩 & 방향성**:
  - `step_index`가 있으면 칩 좌측에 번호(`#1`, `#2`, ...)를 저채도 모노스페이스(`text-fg-muted`)로 표기.
  - 스텝 간 연결선에 방향성 표시(`→` 화살표 또는 구분선) 적용.
  - `maxVisibleSteps`가 없는 상세 화면에서는 가로 스크롤 컨테이너(`overflow-x-auto`)로 배치하고, 포커스 스텝(또는 최신 우측 스텝)이 뷰포트에 보이도록 자동 스크롤(`scrollIntoView({ inline: 'nearest', block: 'nearest' })`).

### 5.2 `ThreadListPane.vue`
- **개입 필요 카드**: `<PipelineGraph :stages="resolvedStages(thread)" :focused-step-id="thread.pipeline?.focus_step_id" :attention-level="thread.pipeline?.attention_level" :total-steps="thread.pipeline?.total_steps" :max-visible-steps="5" @select-stage="..." @expand-trail="openThreadWithStage(thread)" />`
- **자율 진행 중 통합 리스트**: `compact` + `:focused-step-id="thread.pipeline?.focus_step_id"` + `:attention-level="thread.pipeline?.attention_level"` + `:total-steps="thread.pipeline?.total_steps"` + `:max-visible-steps="4"` 적용.
- **폴백(`resolvedStages`)**: `thread.pipeline`이 없는 구형 데이터 폴백도 고정 5슬롯 대신 실제 `latest_from` → `latest_to` 1~2스텝 트레일로 단순화.
- **포커스 전달**: `openThreadWithStage`는 클릭된 `stageKey` 또는 `thread.pipeline?.focus_step_id ?? thread.pipeline?.focus_stage`를 `selectThread`로 전달.

### 5.3 `ThreadDetailPane.vue`
- **스텝 포커스 관리 (`focusedStepKey`)**:
  - 초기값 우선순위: `props.initialFocusStage` → `props.thread?.pipeline?.focus_step_id` → `props.thread?.pipeline?.focus_stage` → 마지막 스텝의 `step_id`.
  - `selectedStageNode` 조회: `step_id` 일치 우선 → 없으면 해당 `mode`를 가진 **가장 최신 스텝**으로 폴백.
- **`HUMAN` 스텝 인스펙터 표시 규칙**:
  - 현재 승인 대기 중인 `primaryPendingMessage`와 동일한 `latest_message_id`를 가진 `HUMAN` 스텝일 때만 `StageInspector`를 숨겨 상단 `DecisionSummaryCard`와 중복을 방지합니다.
  - 이미 완료된 과거 `HUMAN` 스텝을 클릭한 경우에는 `StageInspector`를 표시해 과거 최종 보고 및 승인 이력을 열람할 수 있게 합니다.
- **실행 트레일 헤더 요약**:
  - 스텝이 2개 이상일 때 트레일 상단 우측에 총 스텝 수(예: `총 12단계 · 현재 #12 TEST`)를 간결하게 표기해 현재 위치를 즉시 인지시킵니다.

### 5.4 `StageInspector.vue`
- 헤더에 `#<step_index> <MODE> 단계 인스펙터` + `현재 단계` / `과거 단계` 시맨틱 배지 표기.
- Artifact 섹션 타이틀을 `artifact.direction === 'incoming'`일 때 **`수신 Handoff Artifact (현재 작업 컨텍스트)`**, 그 외(`'outgoing'` 또는 미지정)일 때 **`전달 Handoff Artifact (다음 단계 컨텍스트)`** 로 명확히 구분.
- `artifact.reject_reason`이 있을 때 `border-status-blocked-border bg-status-blocked-bg` 반려 사유 블록 표시.
- 단일 스텝 1:1 바인딩이므로 기존의 `"N차 전달 · 이전 N-1건은 하단 메시지 타래 참조"` 배지는 `attempt_count > 1`일 때만 하위 호환으로 유지(신규 트레일에서는 각 스텝이 독립 노드이므로 자연스럽게 미노출).

---

## 6. 단계별 실행 계획 및 품질 게이트

| 단계 | 담당 모드 | 핵심 산출물 | 게이트 / 완료 기준 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` → `REVIEW` | 본 설계서(`29_ag21_execution_step_trail_plan.md`) 사전 리뷰 후 Go/TS 계약 동결 (`thread.go`, `schema.ts`, `components.ts`) | `REVIEW` 사전 설계·계약 승인, `make contract-check-web` & `make contract-check-frontend` PASS |
| **Stage 1** | `DEV` → `REVIEW`(선행) → `TEST` → `REVIEW`(최종) | 백엔드 `pipeline_builder.go`·`thread_service.go` 전환, 프론트엔드 `PipelineGraph`·`ThreadListPane`·`ThreadDetailPane`·`StageInspector` 개편, `make build-web-full` SPA 동기화, Go/Frontend 단위·통합 테스트 보강 | `make review-web`, `make lint-frontend`, `make test-frontend` 전량 PASS, `AG-19` 기존 회귀 0건 |

---

## 7. 리스크 및 대응

1. **기존 `AG-19` 테스트 호환성**:
   - `ag19_pipeline_service_test.go`, `ag19_pipeline_api_test.go`, `ag19_pipeline_ui.test.ts`, `ag19_stage2_ui.test.ts` 중 "고정 5슬롯(`stages.length === 5`, `idle` 노드 존재)"을 단언하는 테스트는 `AG-21` 스펙에 맞게 갱신하고, 왕복 루프·반려 재시도·과거 스텝 인스펙션·`+N` 축약·20스텝 윈도우링 전용 테스트를 추가합니다.
2. **스레드 진입 후 SSE 실시간 갱신 시 포커스 튐 방지**:
   - 사용자가 과거 스텝(`#3 PLAN`)을 보고 있는 동안 스레드에 새 스텝(`#13`)이 추가되어도, 이미 유효한 `focusedStepKey`(`step-3`)가 존재하므로 포커스가 강제로 최신으로 튀지 않도록 유지합니다(단, 기존에 최신 스텝을 보고 있었거나 현재 `focusedStepKey`가 목록에서 사라진 경우에만 최신으로 이동).
3. **`PipelineGraph`의 `scrollIntoView` JSDOM 호환성**:
   - 테스트 환경(Vitest/jsdom)에서는 `Element.prototype.scrollIntoView`가 미정의일 수 있으므로 `typeof el.scrollIntoView === 'function'` 가드를 반드시 적용합니다.
