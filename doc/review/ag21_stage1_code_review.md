# AG-21 Stage 1 선행 코드 리뷰

- **티켓**: `hnd-20261222-c36d31e6` (Thread: `hnd-20261222-066bb03b`)
- **검토 대상**:
  - `internal/adapters/web/internal/service/pipeline_builder.go`
  - `internal/adapters/web/internal/service/thread_service.go`
  - `web/src/components/thread/PipelineGraph.vue`
  - `web/src/components/thread/ThreadListPane.vue`
  - `web/src/components/thread/ThreadDetailPane.vue`
  - `web/src/components/thread/StageInspector.vue`
- **판정**: **APPROVED** (차단 결함 0건 · `DEV → TEST` 검증 단계 인계 승인)

---

## 1. 결정론적 검증 결과

| 게이트 | 결과 | 비고 |
| :--- | :--- | :--- |
| `make lint-web` | PASS | `0 issues.` |
| `make contract-check-web` | PASS | `contract_lock` 통과 |
| `make lint-frontend` | PASS | `vue-tsc --noEmit`, `eslint .` |
| `make contract-check-frontend` | PASS | 32 Vue files, 185 PLAN contract symbols verified |
| `go test -race` (`make review-web`) | 기존 AG-19 테스트 10건 FAIL (예상) | 아래 §3 참조 — 프로덕션 버그 아님 |

> `DEV` 모드 경계상 계약 파일 변경 없음 확인, 디자인 토큰·보안·격리·에러 삼킴·리소스 누수 결함 없음.

---

## 2. 설계서·계약 대조 감사

- **스텝 트레일 도출 (`pipeline_builder.go`)**:
  - 연속 중복 결합(`last.outgoingMsg == nil && last.mode == fromMode`), `rejected` 시 수신 스텝 미생성, `step-1..step-N` 순번 부여가 §3.1~§3.3과 일치.
  - 브로드캐스트(`toMode == "all"` / 빈 값) `pending_approval`(에스컬레이션 포함)·`sent`를 `stepPendingMessage`/`isBroadcastPending`으로 정확히 처리.
  - 과거 반려는 `invalidated` + 사실 기반 사유(`반려 후 재시도됨` / `반려됨 (종료)` / `반려됨 (후속 진행)`), 현재 스텝 반려만 `blocked`.
  - 실시간 세션 상태(`session_id`, `active_tool`, `deny_count`, 활성 정책 위반)는 `is_current && thread_status != closed`일 때만 바인딩. 과거 스텝 정책 샌드박스는 `unobserved`.
  - `StageArtifact`: `outgoingMsg` → `direction: "outgoing"`, `outgoingMsg == nil && incomingMsg != nil` → `direction: "incoming"`, `RejectReason` 매핑 완료.
  - `ListThreads`(`IncludeDetail: false`)는 `TotalSteps` 전체 유지 + `Stages` 최신 20개 상한, `GetThread`는 전체 반환.
- **`thread_service.go`**: 미사용 `loadWorkflowPolicy` 및 `WorkflowPolicy` 필드 깔끔히 제거.
- **프론트엔드 4개 컴포넌트**:
  - `PipelineGraph.vue`: `step_id` 키·포커스(하위 호환 `focusedStage`), `maxVisibleSteps` 슬라이싱, `hasHiddenAttention` 시맨틱 톤(`! +N` / `⏸ +N`)·툴팁, `#N` 번호·`→` 커넥터, `overflow-x-auto` + `scrollIntoView` jsdom 가드 적용.
  - `ThreadListPane.vue`: `maxVisibleSteps=5`/`4`, `focusedStepId`/`attentionLevel`/`totalSteps`/`@expand-trail` 연결, `openThreadWithStage` 포커스 전달, `resolvedStages` 폴백 1~2스텝 단순화.
  - `ThreadDetailPane.vue`: `focusedStepKey` 우선순위·`step_id` 우선 매칭 후 최신 `mode` 폴백, SSE 갱신 시 과거 스텝 포커스 유지, `HUMAN` 인스펙터 `primaryPendingMessage.id` 일치 시에만 숨김, 트레일 헤더 요약(`총 N단계 · 현재 #N MODE`).
  - `StageInspector.vue`: `#<step_index> <MODE>` + `현재 단계`/`과거 단계` 배지, `incoming`/`outgoing` 타이틀 구분, `reject_reason` 블록 추가.

---

## 3. `make review-web` 내 기존 AG-19 테스트 FAIL 분류 (TEST 인계 항목)

아래 10건은 모두 `AG-19` 고정 5슬롯·모드 병합(`collapse`)을 단언하던 기존 테스트이며(설계서 §7 #1 예상 항목), 프로덕션 구현 결함이 아님을 코드로 대조 확인했습니다.

- `ag19_pipeline_api_test.go` (2건): `TestAPI_AG19_PipelineLifecycle_IntermediateAndGates`, `TestAPI_AG19_MultiVaultPipelineIsolation` (미실행 `human`/`sec` idle 슬롯 기대)
- `ag19_pipeline_service_test.go` (8건): `TestAG19_PipelineStatePriority_AllLevels`, `TestAG19_IntermediatePending_PausesReceiverNotHuman`, `TestAG19_EscalationLifecycle_PendingVsResolved`, `TestAG19_RejectedStage_RecoveryVsStuck`, `TestAG19_GetThread_GuardrailsArtifactsAndSensitiveBoundary`, `TestAG19_Adversarial_NonApplicableGateNotReportedFulfilled`, `TestAG19_CustomModesWildcardsAndSensitivePathBoundaries`, `TestAG19_SecondOrder_BoundReceiverAndSensitiveDeduplication` (중복 모드 금지·첫 번째 스텝 조회·과거 스텝 `applied`/실시간 세션 바인딩 기대)

> `TEST` 모드에서 위 기존 테스트와 프론트엔드 테스트(`ag19_pipeline_ui.test.ts`, `ag19_stage2_ui.test.ts`)를 `AG-21` 스펙에 맞게 갱신하고, 신규 경계 케이스(브로드캐스트 `pending_approval`, 과거/활성 `incoming` Artifact, `+N` 숨김 주의 배지, 20스텝 윈도우링, SSE 포커스 유지, 반려 문구 3분기)를 추가 검증해 주십시오.

---

## 4. 비차단 소견 (P2 — 선택 참고)

- `pipeline_builder.go:318-369` (`stepTracker.record` / `blockedAttentionReason`): 과거 `HUMAN` 에스컬레이션(`pending_approval`)과 현재 스텝의 `DENY`가 공존할 때 `focus_step_id`는 `is_current`인 `DENY` 스텝을 가리키면서 `attention_reason`은 `"ESCALATION"`을 반환할 수 있음. (동일 스레드 내 공존하는 희귀 경계 케이스.)
- `pipeline_builder.go:195-202` (`hasLaterRetryBySameMode`): 동일 발신 모드의 후속 `outgoingMsg` 존재만 확인하므로, 타겟 모드가 달라진 경우에도 `"반려 후 재시도됨"`으로 표기됨.
