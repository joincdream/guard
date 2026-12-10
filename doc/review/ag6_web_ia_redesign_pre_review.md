# [AG-6] Guard Web 3-Axis IA 재설계 문서 및 계약 변경안 사전 리뷰

- **리뷰 대상**: [`doc/task/20_ag6_web_ia_redesign_plan.md`](../task/20_ag6_web_ia_redesign_plan.md), [`doc/task/20_ag6_web_ia_prototype.html`](../task/20_ag6_web_ia_prototype.html)
- **관련 티켓**: `hnd-20261210-bb72eae6`, `hnd-20261210-3b92780c` (`PLAN(af261d3b) -> REVIEW(8edfe69a)`)
- **결정론적 검증**:
  - `go build ./internal/adapters/web/contract/...`: **PASS**
  - `npx tsc --noEmit --strict --skipLibCheck web/src/contract/*.ts`: **PASS**
  - `node web/scripts/contract-check.mjs`: **PASS** (`22 Vue files, 95 PLAN contract symbols verified`)
  - `make review-web`: Stage 1 계약 락 의도대로 `*sessionService`의 `GetWorkspacePolicies` 미구현 컴파일 타임 락만 검출됨 (Stage 2 DEV 구현 대상)
- **판정**: **승인 (Approved — 사전 리뷰 5건 전량 반영 및 Stage 1 계약 락 확인 완료, Stage 2 DEV 핸드오프 진행 가능)**

---

## 0. 재확인 및 Stage 1 계약 락 검증 결과 (`hnd-20261210-3b92780c`, 2026-12-10)

1차 사전 리뷰에서 요청한 5건(High 2, Medium 2, Low 1)이 [`doc/task/20_ag6_web_ia_redesign_plan.md`](../task/20_ag6_web_ia_redesign_plan.md)와 Stage 1 PLAN 소유 계약 파일 7건(`internal/adapters/web/contract/schema/{session,thread}.go`, `internal/adapters/web/contract/service.go`, `web/src/contract/{schema,api,store,components}.ts`)에 1:1 정합성을 유지하며 빠짐없이 반영되었음을 확인했습니다.

| 항목 | 심각도 | 반영 확인 (문서 및 Stage 1 계약 파일) |
| :--- | :---: | :--- |
| 1. `AppShellProps.denySessionCount: number` 정본 고정 (`violation_count > 0`) | High | ✅ 계획서 4.2/4.3절, `web/src/contract/components.ts:134,144-145` 반영 |
| 2. `web/src/contract/store.ts` 계약 갱신 (`PolicyStoreContract` 신설, `selectedPolicy` 제거, `modeFilter`/`setModeFilter`, `sendMessage` 하위 호환 유지) | High | ✅ 계획서 4.2/6절, `web/src/contract/store.ts:42,52,62-80` 반영 |
| 3. 단일 용어 체계 누락 파일(`MessageCard.vue`, `StatusBadge.vue`, `PolicyRuleList.vue` 삭제, `SessionDetailPane`의 `Scope Lock` 및 `WAIT`/`BLOCKED` 제거) 반영 | Medium | ✅ 계획서 4.3절 변경 매트릭스(L259-270) 전량 반영 |
| 4. 교차 점프·필터 엣지 케이스 확정 (내장 규칙 안내 배너·커스텀 모드 병합, Phase 1 양방향 `ThreadFilter.Mode`, `sender_violations > 0`, `SessionView.ActiveRootID`) | Medium | ✅ 계획서 4.1~4.3절, `contract/schema/thread.go:92`, `contract/schema/session.go:51`, `web/src/contract/schema.ts:112,268` 반영 |
| 5. `SessionService.GetWorkspacePolicies` 단일 확정, `Rules` `json:"rules"` 태그(`[]` 보장), `@theme` 토큰 치환 불변식 | Low | ✅ 계획서 4.1/4.4절, `contract/service.go:32`, `contract/schema/session.go:86-91`, `web/src/contract/api.ts:49` 반영 |

> **Stage 2 DEV 구현 참고 (Non-blocking Note)**: `SessionStoreContract.selectSession(sessionId: string): Promise<void>` 시그니처가 비동기 반환 타입(`Promise<void>`)을 유지하므로, DEV에서 `useSessionStore.ts`의 `/policy` 호출을 제거할 때도 `async function selectSession(sessionId: string): Promise<void>` 형태를 유지해 컴파일 타임 스토어 계약(`AssertSessionStoreContract`)과 기존 호출부(`await`) 호환성을 그대로 만족시키면 됩니다.

---

## 1. 1차 리뷰 총평 (History)

사이드바 `라벨`의 도메인 혼재(세션 카운트 vs 스레드 필터)와 Gmail 잔재(`+ 새 메시지`)를 제거하고 **`핸드오프` / `활성 세션` / `설정(가드레일 정책)` 3-Axis**로 분리한 IA 설계, `DENY` 이벤트의 `[rule_name]` 한정 정책 점프, 그리고 Fire-and-Forget 런타임과 일치하는 단일 용어 체계(`DENY` / `승인 대기` / `진행 중` / `종료됨` / `WORKING` / `IDLE`)는 기존 HOTL 관제 목적에 매우 부합합니다.

또한 백엔드 `GET /api/policies`를 `SessionService` 읽기 전용 메서드로 확장하고 프론트엔드 `web/src/contract/`를 선행 갱신하는 구조는 현행 Contract-First(`contract_check_test.go`, `web/scripts/contract-check.mjs`) 및 글로벌 디자인 토큰(`web/src/styles/tokens.css`) 체계와 근본적인 아키텍처 충돌이 없습니다.

다만 실제 코드베이스(`internal/adapters/web/`, `internal/core/`, `web/src/`)와 대조한 결과, **Stage 1(PLAN 계약 갱신) 및 Stage 2(DEV 구현) 착수 전에 반드시 명세를 확정·보완해야 할 계약 누락 및 런타임 불일치 항목 5건(High 2, Medium 2, Low 1)**이 확인되었습니다.

---

## 2. 질의별 검토 및 발견사항 (심각도순)

### [High] 1. 상단 바 `DENY 세션: N` 카운트 정본 불일치 위험 (`overview.blocked_sessions` vs `violation_count > 0`)

- **근거**:
  - 계획서 4.2절(L211)은 `AppShellProps` 변경안에 `denySessionCount?: number 추가(또는 overview 기반 계산)`이라고 두 경로를 허용하고 있습니다.
  - 그러나 백엔드 `OverviewResponse.blocked_sessions`(`internal/adapters/web/internal/service/thread_service.go:91-97`, `session_service.go:235-246`)는 `deriveSessionState(sess, msgs, now) == schema.SessionStateBlocked`만 집계합니다.
  - `deriveSessionState`는 ① 대기 중 핸드오프(`WAIT`)가 없고 ② **이벤트 말미에 연속 2회 이상(`consecutiveDenyBlockTrigger = 2`) `deny`가 이어진 경우**에만 `BLOCKED`를 반환합니다. 즉, `DENY`가 1회 발생했거나(`violation_count == 1`), `DENY` 2회 뒤 `ALLOW` 도구가 1회 실행되면 `sess.violation_count > 0`인데도 `overview.blocked_sessions == 0`이 됩니다.
  - 반면 계획서 3.4절(L145)과 프로토타입(`20_ag6_web_ia_prototype.html:583`)은 모두 `violation_count > 0`을 `DENY` 세션 판정 기준으로 사용합니다(`activeSessions().filter((s) => s.violation_count > 0).length`).
- **영향**: DEV가 `"또는 overview 기반 계산"`을 택해 `overview.blocked_sessions`를 표시하면, 사이드바와 `SessionListPane`에는 `DENY 1` / `DENY 2` 세션이 붉은 배지로 떠 있는데 상단 바에는 `DENY 세션: 0`이 표시되어 2절 진단 #6("용어·카운트 불일치")이 재발합니다.
- **권고 수정**:
  - 4.2절에서 `(또는 overview 기반 계산)` 문구를 제거하고, `AppShellProps`에 `denySessionCount: number`를 명시하여 `sessionStore.sessions.filter(s => s.violation_count > 0).length`를 단일 정본으로 주입하도록 확정하십시오.

---

### [High] 2. `web/src/contract/store.ts` 계약 변경 범위 누락 (`PolicyStoreContract` 및 기존 스토어 계약 정리)

- **근거**:
  - 현행 프론트엔드의 모든 Pinia 스토어는 PLAN 소유 계약 파일인 `web/src/contract/store.ts`에 `*StoreContract` 인터페이스를 두고, 각 스토어 파일 말미에서 `type Assert*StoreContract = ... extends *StoreContract ? true : never`로 컴파일 타임 락을 검증합니다(`useThreadStore.ts:233-236`, `useSessionStore.ts:92-94`).
  - 계획서 4.3절(L238)은 신규 스토어 `web/src/stores/usePolicyStore.ts`를 도입하지만, 4.2절(`web/src/contract/` 변경 명세)과 6절(PLAN 작업 범위, L287)에는 `schema.ts`, `api.ts`, `components.ts`만 적혀 있고 **`web/src/contract/store.ts`가 누락**되어 있습니다.
  - 또한 `SessionDetailPane`에서 `policy` prop을 제거함에 따라 현재 `useSessionStore.selectSession()`(`useSessionStore.ts:32-55`)과 `useEventSync.onSessionsUpdated()`(`useEventSync.ts:72-78`)가 매 세션 선택·폴링마다 수행하는 `GET /api/sessions/{id}/policy` 호출 및 `SessionStoreContract.selectedPolicy`의 유지/제거 여부가 정의되지 않았고, `ComposeModal` 제거에 따른 `ApiClient.sendMessage` / `ThreadStoreContract.sendMessage` 유지(하위 호환) 또는 제거 여부도 미정입니다.
- **영향**: `web/src/contract/store.ts`는 DEV 모드에서 쓰기가 물리적으로 차단(`guard-contract-files-write`)되어 있으므로, PLAN 단계에서 함께 갱신하지 않으면 DEV/TEST 단계에서 스토어 계약 검증 불일치로 역핸드오프가 발생합니다.
- **권고 수정**:
  1. 4.2절 및 6절 PLAN 수정 대상에 `web/src/contract/store.ts`를 추가하고 `PolicyStoreContract`(`policies: WorkspacePoliciesResponse | null`, `loading: boolean`, `error: string | null`, `fetchPolicies(): Promise<void>`)를 명세하십시오.
  2. `SessionStoreContract.selectedPolicy`(및 `useEventSync`의 `/policy` 재호출 제거 여부)와 `ApiClient.sendMessage` / `ThreadStoreContract.sendMessage`(백엔드 REST 하위 호환을 위해 계약은 유지하고 UI만 제거할지 여부)를 명시하십시오.

---

### [Medium] 3. 단일 용어 체계(3.4절) 완결을 위한 `MessageCard.vue` · `StatusBadge.vue` · `PolicyRuleList.vue` 변경 매트릭스 보완

- **근거**:
  1. **메시지 상태 용어(`MessageCard.vue`, `StatusBadge.vue`)**:
     - 계획서 3.4절(L140)은 메시지 카드 상태 배지에서 `pending_approval`, `sent`, `rejected`를 폐지하고 **`승인 대기` / `전달 완료` / `반려됨`**으로 통일하도록 규정합니다.
     - 그러나 현행 `web/src/components/thread/MessageCard.vue:70`은 `<StatusBadge :label="normalizedStatus" />`로 영문 상태값을 그대로 출력하며, `web/src/components/ui/StatusBadge.vue:15-50`의 자동 색상 매핑(`resolvedTone`)에는 한글 라벨(`승인 대기`, `전달 완료`, `반려됨`, `진행 중`, `종료됨`) 분기가 없어 `tone` prop 없이 한글 라벨만 넘기면 모두 회색(`idle`)으로 렌더링됩니다. 또한 `StatusBadge.vue:72`에 `uppercase` 클래스가 고정되어 있는 점은 한글에는 무해하나 참고가 필요합니다.
     - 4.3절 파일 변경 매트릭스(L234-L247)에 `MessageCard.vue`와 `StatusBadge.vue`가 누락되어 있습니다.
  2. **`SessionDetailPane.vue`의 `Scope Lock` 데이터 소스 전환 및 `WAIT`/`BLOCKED` 배지 정리**:
     - 현행 `SessionDetailPane.vue`는 `Scope Lock`을 직접 그리지 않고 하위 `PolicyRuleList.vue`(`policy.allowed_write_paths`)에 위임하고 있었습니다. `policy` prop 제거 후 `session.allowed_write_paths`를 헤더에서 직접 렌더링해야 함을 명시해야 합니다.
     - 현행 `SessionDetailPane.vue:37-43,121-124`(및 `ThreadListPane.vue:99-109`)는 `session.state`(`WAIT` / `BLOCKED`) 배지를 노출합니다. 3.4절 단일 용어 체계에 맞춰 프로토타입(L899-900)처럼 `WAIT`/`BLOCKED` 배지를 제거하고 `DENY N`(`violation_count > 0` 시) + `WORKING`/`IDLE` 배지만 표시한다는 규칙을 명확히 해야 합니다.
  3. **고아 컴포넌트 `PolicyRuleList.vue` 처리**:
     - `SessionDetailPane.vue`에서 제거된 뒤 소비자가 사라지는 `web/src/components/session/PolicyRuleList.vue`를 `ComposeModal.vue`와 함께 **삭제**할지 `PolicyCatalogPane.vue` 내부 하위 컴포넌트로 재사용할지 4.3절에 명시하십시오.

---

### [Medium] 4. 3-Axis 상호 점프 및 필터의 런타임 엣지 케이스 3건 명세 보완

1. **`DENY` 이벤트 `[rule_name]` → `PolicyCatalogPane` 점프 시 비정책(내장) 규칙 및 커스텀 모드 처리**:
   - **코드 근거**: 코어 엔진 `internal/core/command.go:61-85`(`evaluateProtectedGuardCommand`)는 `guard handoff approve` 등 에이전트 자가 승인 시도 차단 시 `guard-policy.yaml`에 없는 내장 규칙명(`ruleHandoffSelfApproveBlock`)으로 `DENY` 이벤트를 기록합니다. 또한 워크스페이스에 전역 규칙(`mode: ""` 또는 `"ALL"`)이나 커스텀 모드(`doc/contract/01_custom_mode_contract.md`)가 존재할 수 있습니다.
   - **권고**: ① `highlightRuleName`이 현재 `GET /api/policies`의 `rules`에 존재하지 않을 때(내장 보호 규칙 등) `PolicyCatalogPane` 상단에 안내 배너(`"내장 보호 규칙이거나 guard-policy.yaml에 정의되지 않은 규칙입니다: <rule_name>"`)를 표시하도록 정의하고, ② 모드 탭 및 스레드 모드 필터 칩이 기본 4모드(`DEFAULT_LABEL_MODES`) 외에 정책/세션에서 발견된 커스텀 모드도 동적으로 노출하도록 명시하십시오.

2. **`ThreadListPane` 모드 필터 칩의 매칭 방향 불일치 (프로토타입 양방향 vs 백엔드 `to_mode` 단방향)**:
   - **코드 근거**: 프로토타입(`20_ag6_web_ia_prototype.html:565-570`)은 `from.mode` 또는 `to.mode` **양방향 매칭**으로 동작하지만, 실제 백엔드 `matchesThreadFilter`(`thread_service.go:522-538`)와 `useThreadStore.ts:48-53`은 `to_mode`(수신 대상 단방향)만 필터링하며 양방향 필터는 4.5절 Phase 2로 분류되어 있습니다.
   - **영향**: `PLAN -> DEV` 최초 요청 티켓이 `승인 대기` 함에 있을 때 운영자가 `PLAN` 칩을 클릭하면 프로토타입과 달리 **0건**이 출력됩니다.
   - **권고**: Phase 1에서 기존 `to_mode`를 그대로 쓸 경우 UI 라벨을 `수신 모드:`로 명시해 오해를 막거나(또는 `ThreadFilter`에 `mode` 양방향 필드를 Phase 1에 바로 포함 — 백엔드 수정량 10줄 미만).

3. **`SessionDetailPane` ↔ `ThreadDetailPane` 상호 점프 경계**:
   - **`ThreadDetailPane`의 `sender_violations`**: 백엔드 `collectSenderViolations`(`thread_service.go:395-399`)는 `ViolationCount == 0`인 활성 발신 세션도 반환합니다. 프로토타입(L723)과 동일하게 **`count > 0`인 세션만 `Session <sid> DENY: N` 클릭 배지로 노출**하도록 명시하십시오(`DENY: 0` 노이즈 방지).
   - **`SessionDetailPane`의 `Active: <active_handoff_id>`**: 현재 런타임(`cmd/`, `internal/`)에서는 `sessionMgr.SetActiveHandoff`를 호출하는 프로덕션 경로가 없어 실제 세션에서는 대부분 비어 있으며, 설령 값이 존재하더라도 `session_service.go:82-84`는 개별 **메시지 ID(`msg.ID`)** 기준으로 매핑하는 반면 `GET /api/threads/{root_id}`는 **`root_id`**만 조회합니다(자식 메시지 ID 전달 시 `404 NOT_FOUND`). 따라서 `Active` 링크 점프 대상은 `root_id`여야 함을 명시하거나(예: `SessionView`에 `active_root_id` 파생 또는 `ListSessions`에서 인박스 최신 `sent` 티켓의 `RootID` 매핑), `active_handoff_id`가 있을 때만 `root_id`로 해석해 점프하도록 계약에 반영하십시오.

---

### [Low] 5. Contract-First 정적 검사(`contract_check_test.go`, `contract-check.mjs`) 및 디자인 토큰 준수 확인

- **백엔드 `GET /api/policies` 계약 적합성 (적합 + 확정 권고 2건)**:
  1. 4.1절(L160)의 `SessionService.GetWorkspacePolicies(...) (또는 PolicyService)` 중 **`SessionService.GetWorkspacePolicies`로 단일 확정**하십시오. 기존 `NewSessionServiceFunc`와 `RouterConfig` 시그니처를 그대로 유지하므로 `internal/adapters/web/contract_check_test.go:56-76`의 생성자 화이트리스트(`allowedExports`) 변경 없이 깔끔하게 통과합니다.
  2. `WorkspacePoliciesResponse.Rules`의 JSON 태그는 빈 슬라이스가 `[]`로 직렬화되도록 `omitempty` 없이 `json:"rules"`로 선언해야 하며(4.1절 L181 불변식), `GetWorkspacePolicies` 호출 시에도 기존 `GetSessionPolicy`와 동일하게 정책 파싱 경고(`snap.Warnings`)를 `emitPolicyWarningsIfChanged`로 발행할지 1줄 명시하면 좋습니다.
- **프론트엔드 디자인 토큰 적합성 (프로토타입 포팅 주의사항)**:
  - `20_ag6_web_ia_prototype.html`에는 단일 HTML 파일 특성상 인라인 `style="..."`과 `rgba(...)` 값(예: 하이라이트 카드 `box-shadow: 0 0 0 2px rgba(252, 211, 77, 0.25)`)이 포함되어 있습니다.
  - `web/scripts/contract-check.mjs:96-136`는 Vue `<template>` 내 `<style>` 블록, 인라인 `style=`/`:style=`, 원시 색상(`#hex`, `rgb/rgba`, `bg-slate-*`), 임의 대괄호 값(`-[...]`)을 모두 차단하므로, DEV 구현 시 하이라이트 카드 등은 반드시 `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰 클래스(예: `border-status-wait bg-status-wait-bg ring-1 ring-status-wait-border`)만 사용해야 합니다.

---

## 3. 다음 액션 (PLAN 권고)

1. 위 5개 항목(특히 **#1 `denySessionCount` 정본 고정**, **#2 `web/src/contract/store.ts` 계약 추가**, **#3 `MessageCard`/`StatusBadge`/`PolicyRuleList` 매트릭스 보완**, **#4 교차 점프·모드 필터 경계 확정**)을 `doc/task/20_ag6_web_ia_redesign_plan.md`에 반영합니다.
2. 확정된 명세를 바탕으로 Stage 1 PLAN 소유 계약 파일(`internal/adapters/web/contract/**`, `web/src/contract/{schema,api,store,components}.ts`)을 갱신한 뒤 DEV 모드로 핸드오프하십시오.
