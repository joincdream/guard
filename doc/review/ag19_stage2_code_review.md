# AG-19 Stage 2 선행 코드 리뷰 리포트

- **검토 대상 티켓**: `hnd-20261221-aea66f49` (1차) → `hnd-20261221-ac3bf297` (재리뷰, Thread: `hnd-20261221-33ef092f`)
- **검토 기준**: [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](../task/28_ag19_hotl_pipeline_ui_plan.md) (v2.2), `web/src/contract/components.ts`, `web/src/styles/tokens.css`
- **검토 일시**: 2026-12-22
- **최종 판정**: **`APPROVED`** *(P1 3건 · P2 1건 전량 보완, `make review-web` · `make lint-frontend` 통과 및 SPA 재동기화 확인 — TEST 단계 진행 가능)*

---

## 0. 재리뷰 검증 결과 (`APPROVED`)

- **결정론적 게이트**: `make review-web` (`lint-web` 0 issues · `contract-check-web` · `go test -race` · `contract-check-frontend` 32 Vue files · 185 symbols · 토큰 위반 0건) 및 `make lint-frontend` (`vue-tsc` + `eslint` 0 errors) **전량 PASS**.
- **보완 확인**:
  - **P1-1 (`DecisionSummaryCard.vue`)**: `isSessionBoundToCurrentThread`로 `activeSenderSession`과 `senderDenyEntries` 모두 타 스레드 전환 세션 격리 확인, `isHumanTarget` `'human' || 'user'` 일관화 확인.
  - **P1-2 (`ThreadDetailPane.vue`)**: `isThreadClosed` 시 `pendingMessages` 빈 배열 반환으로 종료 스레드 활성 승인 카드 차단 확인.
  - **P1-3 (`DecisionSummaryCard.vue`)**: `isDirty` 보호 및 textarea `@input="handleDirectiveInput"`(`selectedPresetId = null`) 확인.
  - **P2-1 (`SessionDetailPane.vue`, `App.vue`)**: `<SessionEventAccordion :key="session.id">` 추가 및 `policyInitialTab` `nextTick` 재점프 보완 확인.

---

*(아래 1~3장은 1차 코드 리뷰 기록 원문입니다.)*

---

## 1. 결정론적 검증 결과

| 게이트 / 명령 | 결과 | 비고 |
| :--- | :---: | :--- |
| `make review-web` | **PASS** | `lint-web` 0 issues · `contract-check-web` PASS · `go test -race` PASS · `contract-check-frontend` (32 Vue files, 185 symbols, 토큰 위반 0건) |
| `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint` 0 errors |
| `make test-frontend` | **11건 레거시 UI 실패** | Stage 2 의도된 UI 개편(Level 3 아코디언 기본 접힘, 3유형 CTA 라벨, 정책 4탭 분리)에 따른 기존 DOM 단언 실패 (`App.test.ts` 4, `ag14` 3, `ag3` 2, `ag6` 1, `ag9` 1) — 코드 리뷰 승인 후 TEST 단계 갱신 대상 |

---

## 2. 심각도별 결함 목록

### [P1-1] `DecisionSummaryCard.vue` — 타 스레드로 전환된 발신 세션에 초록 `DENY 0건` 오표기 (거짓 확실성 방지 스펙 위반)

- **위치**: [`web/src/components/thread/DecisionSummaryCard.vue`](../../web/src/components/thread/DecisionSummaryCard.vue#L200-L210), [`L364-L387`](../../web/src/components/thread/DecisionSummaryCard.vue#L364-L387)
- **현상**:
  - `activeSenderSession`이 `props.sessions.find((s) => s.id === sid)`만 검사하고, 해당 세션이 **다른 스레드로 전환되었는지(`s.active_root_id && s.active_root_id !== props.thread.root_id`)**를 확인하지 않습니다.
  - 이로 인해 발신 세션이 다른 스레드 B로 넘어간 상태에서 스레드 A의 의사결정 카드를 열면, 바로 아래 `StageInspector`는 `미관측 (타 스레드 전환)`으로 표시하는데 상단 `DecisionSummaryCard`는 초록색 **`활성 발신 세션 정책 위반 DENY 0건`**을 출력하는 모순이 발생합니다(설계서 v2.2 P0-2 거짓 확실성 방지 스펙 위반).
  - 동일하게 `senderDenyEntries`도 타 스레드로 전환된 세션의 위반을 그대로 노출할 수 있습니다.
- **조치**:
  - `activeSenderSession`에서 `!s.active_root_id || s.active_root_id === props.thread.root_id` 조건을 확인하거나, 백엔드 `props.thread.pipeline?.stages`의 발신 단계 바인딩(`session_id` / `policy` guardrail `status`)을 기준으로 `DENY 0건` vs `미관측 (종료 또는 타 스레드 전환)`을 일치시키십시오.
  - `isHumanTarget`도 백엔드 `IsHumanTarget`과 일관되게 `'human' || 'user'`를 허용하십시오.

---

### [P1-2] `ThreadDetailPane.vue` — 종료된 스레드(`closed`)의 잔존 `pending_approval` 메시지에 활성 `DecisionSummaryCard` 노출

- **위치**: [`web/src/components/thread/ThreadDetailPane.vue`](../../web/src/components/thread/ThreadDetailPane.vue#L68-L82), [`L259-L274`](../../web/src/components/thread/ThreadDetailPane.vue#L259-L274)
- **현상**:
  - `pendingMessages`가 `isThreadClosed`를 확인하지 않고 `status === 'pending_approval'` 메시지를 추출합니다.
  - Stage 1 `DEF-1`에서 확립한 규칙대로 종료 스레드에 잔존 `pending_approval` 메시지가 있어도 보드·파이프라인에서는 개입 상태를 억제하지만, `ThreadDetailPane`을 열면 이미 종료된 스레드 상단에 활성 `DecisionSummaryCard`(`확인 및 스레드 종료` / `승인 및 DEV로 전달`)가 그대로 렌더링됩니다.
- **조치**: `pendingMessages` 계산 시 `if (!props.thread || isThreadClosed.value) return [];`로 종료 스레드에서는 활성 의사결정 카드를 숨기십시오(필요 시 상단 `[다시 열기]`로 재오픈 후 처리).

---

### [P1-3] `DecisionSummaryCard.vue` — `isDirty` 보호 누락으로 SSE/프리셋 갱신 시 비운 지시어 덮어쓰기 및 프리셋 배지 stale

- **위치**: [`web/src/components/thread/DecisionSummaryCard.vue`](../../web/src/components/thread/DecisionSummaryCard.vue#L88-L127), [`L444-L452`](../../web/src/components/thread/DecisionSummaryCard.vue#L444-L452)
- **현상**:
  1. `watch(autoApplyPreset, ...)`가 `draftComment.value.trim() === ''`만 검사하고 `isDirty` 플래그가 없습니다(기존 `MessageCard.vue:124`는 `isDirty`로 보호). 운영자가 자동 채움된 지시어를 의도적으로 지워 지시어 없이 승인하려 할 때 프리셋 목록이 SSE/모달로 갱신되면 **지운 입력창이 프리셋 원문으로 무음 복원**됩니다.
  2. 사용자가 textarea를 직접 수정해도 `selectedPresetId`가 초기화되지 않아, 커스텀 텍스트를 입력한 뒤에도 드롭다운 버튼에 이전 프리셋 배지가 그대로 남아 있습니다.
- **조치**: `isDirty` ref를 추가해(`targetMessage.id` 변경 시 `false` 초기화, textarea `@input` 시 `isDirty = true` 및 `selectedPresetId = null`) 사용자 입력을 보호하고 프리셋 배지 정합성을 유지하십시오.

---

### [P2-1] 세션 전환 시 아코디언 상태 잔존 및 정책 탭 재점프 미반응

- **위치**:
  - [`web/src/components/session/SessionDetailPane.vue`](../../web/src/components/session/SessionDetailPane.vue#L543) & [`SessionEventAccordion.vue`](../../web/src/components/session/SessionEventAccordion.vue#L31)
  - [`web/src/components/policy/PolicyCatalogPane.vue`](../../web/src/components/policy/PolicyCatalogPane.vue#L57-L64) & [`web/src/App.vue`](../../web/src/App.vue#L293)
- **현상**:
  1. `SessionDetailPane.vue`에서 `<SessionEventAccordion>`에 `:key="session.id"`가 없어, 다른 세션으로 전환해도 `expandedGroups` 맵이 초기화되지 않고 키가 누적됩니다.
  2. `App.vue`에서 `WF v2` 클릭 시 `policyInitialTab = 'workflow'`로 설정된 뒤 사용자가 `trust` 탭으로 이동하고 다시 헤더 `WF v2`를 클릭하면, prop 값이 `'workflow' === 'workflow'`로 동일해 `watch`가 발화하지 않아 `workflow` 탭으로 돌아가지 않습니다.
- **조치**:
  1. `SessionDetailPane.vue`의 `<SessionEventAccordion>`에 `:key="session.id"`를 추가하십시오.
  2. `App.vue`에서 `policy_catalog` 이탈 시 `policyInitialTab.value = null`로 초기화하거나, `handleJumpWorkflow`/`handleOpenPolicyRule`에서 탭 재진입이 항상 반영되도록 보완하십시오.

---

## 3. 정상 구현 확인 항목 (양호)

- **3유형 CTA 분기** (`DecisionSummaryCard.vue`, `App.vue:handleApproveAndClose`): 에이전트 간 전달(`승인 및 {TO}로 전달` + 프리셋 피커/기본값 저장/관리), 최종 보고(지시어 기본 접힘 + `확인 및 스레드 종료` / `확인만 처리` / `반려 → {FROM}`), 에스컬레이션(판단·지시 필수 입력 + `{FROM}에게 결정 회신`)이 백엔드 `approveHumanTarget` 및 v2.2 스펙과 일치.
- **Stage Inspector** (`StageInspector.vue`, `ThreadDetailPane.vue`): `HUMAN` 중복 노출 제거, 승인 대기 시 타 단계 탐색 중 `DecisionSummaryCard` 유지, 2-Track 가드레일(`unobserved` 점선 카드 포함) 및 Handoff Artifact(`AttemptCount`, References 프리뷰, Scope Lock Targets, 정책 규칙 딥링크) 정합 구현.
- **Level 3 아코디언 & 정책 4탭** (`ThreadDetailPane.vue`, `SessionEventAccordion.vue`, `PolicyCatalogPane.vue`): 원문/Diff/보드 기본 접힘 + 모두 펼치기, 연속 `ALLOW` 자동 접힘 + `DENY` 상시 펼침, 정책 4개 수평 탭 분리, 토큰 계약 0 위반 확인.
