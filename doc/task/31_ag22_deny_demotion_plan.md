# AG-22: DENY 정책 차단을 실패 경보(BLOCKED)에서 저채도 부가 감사 정보로 강등 설계 및 개발 계획서

- **Jira 이슈**: `AG-22` — `[Guard Web] DENY 정책 차단을 실패 경보(BLOCKED)에서 저채도 부가 감사 정보로 강등`
- **작성일**: 2026-12-23
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/29_ag21_execution_step_trail_plan.md`](./29_ag21_execution_step_trail_plan.md), [`doc/task/30_ag22_stage_io_and_live_output_plan.md`](./30_ag22_stage_io_and_live_output_plan.md)

---

## 1. 배경 및 문제 정의

`DENY`는 `guard` 정책 엔진이 정상 작동해 금지된 경로·명령 접근을 사전에 차단한 **정상 방어 기록(감사 이벤트)** 이며, 작업 실패나 파이프라인 중단을 의미하지 않습니다.

그러나 현재 `guard-web`은 `violation_count >= 1` 또는 연속 DENY 발생 시 이를 **치명적 실패 경보(`BLOCKED`)** 로 취급합니다.

1. **백엔드 상태 왜곡 (`pipeline_builder.go`)**:
   - 활성 세션에 DENY가 1건만 있어도 현재 스텝의 `state`를 `blocked(✕)`로 덮어쓰고, 스레드 전체를 `AttentionBlocked`(개입 필요 빨간 카드)로 강제 승격합니다.
   - `buildStepPolicyGuardrails`가 DENY 존재 시 정책 샌드박스 체크를 `status: "violated"`로 내려, `StageInspector` 헤더에 빨간 경고 배지가 승격되고 하단 가드레일 아코디언이 강제 펼쳐집니다.
2. **상시 화면 빨간 노이즈**:
   - 좌측 사이드바(`SidebarPane.vue`)의 빨간 `DENY N` 배지
   - Level 1 보드(`ThreadListPane.vue`)의 `개입 필요` 승격 및 빨간 `DENY N` 배지
   - Level 2 상세 헤더(`ThreadDetailPane.vue`)의 빨간 `Session xxxx DENY: N` 배지
   - `StageInspector.vue` 헤더 경고 칩 / 라이브 상태 도트 / 정책 규칙 버튼, `DecisionSummaryCard.vue` 컴팩트·전체 모드의 빨간 `DENY N` 경고 버튼

이로 인해 자율적으로 정상 진행 중인 작업이 실패한 것처럼 오인되며, 운영자가 실제로 개입해야 하는 **에스컬레이션 · 미해소 반려 · 승인 대기** 신호가 묻힙니다.

---

## 2. 설계 원칙 및 범위 경계

### 2.1 핵심 원칙
1. **진짜 `blocked(✕)`의 엄격한 한정**:
   - 파이프라인 스텝의 `blocked(✕)` 및 스레드 `AttentionBlocked`는 **운영자 개입 없이 진행 불가능한 상황**에만 부여합니다:
     - **에스컬레이션 판단 대기** (`details.escalation == true && status == pending_approval`)
     - **미해소 핸드오프 반려** (현재 꼬리 스텝 `outgoingMsg.Status == rejected`)
   - `DENY`(단건·연속 무관)는 스텝 상태(`running` / `paused` / `passed`) 및 스레드 주의 등급(`AttentionLevel`)을 절대 변경하지 않습니다.
2. **정책 샌드박스 `DENY`는 `applied`(정상 방어 작동)로 해석**:
   - `buildStepPolicyGuardrails`에서 `ViolationCount > 0`이어도 정책 엔진이 정상 적용되어 차단한 기록이므로 `status: "applied"`를 유지합니다(`violated`는 워크플로우 관문 무효화 및 운영자 반려에만 한정).
   - 감사 추적용 데이터(`PipelineStageNode.DenyCount`, `ThreadPipelineSummary.TotalDenyCount`, `StageGuardrailCheck.RuleName`, `ThreadDetailResponse.SenderViolations`)는 기존 API 스키마 그대로 유지합니다.
3. **상시 화면 노이즈 제거 vs 부가 감사 정보 저채도 유지**:
   - 상시 탐색 영역(사이드바·보드 목록·상세 헤더)에서는 빨간 `DENY` 배지를 완전히 제거합니다.
   - 상세 검토 영역(`StageInspector`, `DecisionSummaryCard`)에서는 빨간 `status-blocked` 대신 **중립 저채도 톤(`text-fg-muted`, `border-border-subtle`, `bg-surface`/`bg-canvas`)** 으로 `정책 차단 N건` 보조 링크(세션 상세 / 정책 규칙 이동)만 조용히 표시합니다.
4. **세션 감사 전용 화면 100% 보존**:
   - `SessionDetailPane.vue`, `SessionEventAccordion.vue`, `SessionListPane.vue`의 기존 `DENY` 필터(`ALL`/`DENY`), `DENY N` 배지, `DENY 초기화`, 규칙 점프 기능은 변경하지 않습니다.
   - `session_service.go`의 `SessionStateBlocked` 및 `OverviewResponse.BlockedSessions`, `VaultSwitcher.vue` 역시 기존 세션 감사/멀티 Vault 요약 호환을 위해 범위 외로 보존합니다.

---

## 3. 계약 영향 검토 (Stage 0)

**Go 및 TypeScript 계약 파일 변경 없음 (`Zero Contract Change`)**.

- 기존 DTO 필드(`PipelineStageNode.DenyCount`, `ThreadPipelineSummary.TotalDenyCount`, `StageGuardrailCheck.Status`, `ThreadDetailResponse.SenderViolations`)와 컴포넌트 Props/Emits(`openSession`, `openPolicyRule`)를 그대로 재사용합니다.
- 모든 프론트엔드 변경은 기존 `web/src/styles/tokens.css`의 시맨틱 토큰(`text-fg-muted`, `border-border-subtle`, `border-border-strong`, `bg-surface`, `bg-canvas`, `bg-surface-subtle`)만 사용합니다.

---

## 4. 백엔드 변경 명세 (`internal/adapters/web/internal/service/pipeline_builder.go`)

### 4.1 `deriveCurrentBlockedReason(ctx stepStateContext)`
- **제거**: `ctx.BoundSession.ViolationCount > 0` 및 `countTrailingDenies(ctx.BoundSession.Events) >= consecutiveDenyBlockTrigger` 분기 제거.
- **유지**:
  1. `isEscalationMessage(ctx.PendingMsg)` → `"에스컬레이션 판단 대기", true`
  2. `ctx.Step.outgoingMsg != nil && ctx.Step.outgoingMsg.Status == statusRejected` → `"핸드오프 반려됨", true`
- **결과**: DENY가 발생한 활성 세션이라도 현재 스텝은 실제 진행 상태에 따라 `running`(도구 실행 중 / 작업 수신 및 진행 중), `paused`(승인 대기 / 일시정지), `passed`(완료)로 정직하게 산출됩니다.

### 4.2 `deriveExecutionTrailAttention` 및 `blockedAttentionReason`
- `deriveExecutionTrailAttention`:
  - `case tracker.blockedStep != nil || tracker.hasPendingEscalation || tracker.totalDenyCount > 0:` → **`case tracker.blockedStep != nil || tracker.hasPendingEscalation:`** 로 변경 (`tracker.totalDenyCount > 0` 완전 제외).
- `blockedAttentionReason`:
  - `totalDenyCount` 분기(`"DENY %d"`) 제거. `hasPendingEscalation`이면 `"ESCALATION"`, 그 외 `"반려됨"` 반환.
- `tracker.totalDenyCount` 및 `ThreadPipelineSummary.TotalDenyCount` 집계 자체는 부가 감사 메타데이터로 그대로 유지합니다.

### 4.3 `buildStepPolicyGuardrails(in stepGuardrailInput)`
- `in.BoundSession != nil && !in.SessionSwitched` 분기:
  - `ViolationCount > 0`일 때:
    - `Status`: `schema.GuardrailCheckViolated` → **`schema.GuardrailCheckApplied`**
    - `Detail`: `fmt.Sprintf("규칙 %d건 활성 · 정책 차단 %d건", ruleCount, in.BoundSession.ViolationCount)`
    - `RuleName`: `lastDenyRuleName(in.BoundSession.Events)` 유지 (하단 저채도 규칙 링크용)
  - `ViolationCount == 0`일 때:
    - `Status`: `schema.GuardrailCheckApplied`
    - `Detail`: `fmt.Sprintf("규칙 %d건 활성 · 정책 차단 0건", ruleCount)`

---

## 5. 프론트엔드 변경 명세

| 파일 | 변경 내용 | 비고 |
| :--- | :--- | :--- |
| **`web/src/components/layout/SidebarPane.vue`** | 활성 세션 행의 빨간 `DENY {{ sess.violation_count }}` 배지 제거 (`PAUSED` / `WORKING` / `IDLE`만 표시) | 세션 도트·툴팁·클릭 진입 유지 |
| **`web/src/components/thread/ThreadListPane.vue`** | 개입 필요 카드(L301~307) 및 승인 대기 전용 박스(L457~463)에서 빨간 `DENY {{ thread.pipeline?.total_deny_count }}` 배지 제거. `attention_reason` 배지는 `!thread.pipeline?.has_escalation && thread.pipeline?.attention_reason` 조건으로 깔끔하게 노출 | DENY만 있는 스레드는 자율 진행 중 그룹 유지 |
| **`web/src/components/thread/ThreadDetailPane.vue`** | 헤더의 빨간 `Session {{ sid.slice(0, 8) }} DENY: {{ count }}` 배지 블록 및 미사용 `violationEntries` computed 제거 | `WorkflowGateStrip`·`PipelineGraph` 영향 없음 |
| **`web/src/components/thread/StageInspector.vue`** | 1) `hasGuardrailAlert` 및 `alertCount`에서 `props.stage.deny_count > 0` 제거 (`violatedGuardrailsCount > 0 \|\| Boolean(props.stage.gate_invalidated)`만 경고 승격).<br>2) 라이브 세션 상태 도트에서 `boundSession.violation_count > 0 ? 'bg-status-blocked'` 제거(`PAUSED → wait`, `WORKING → active`, `IDLE → idle`).<br>3) 라이브 출력 폴백·진행 중 최근 도구 호출 목록의 `deny` 칩을 중립 저채도 톤(`border-border-subtle bg-surface-subtle text-fg-muted`)으로 강등.<br>4) 하단 가드레일 `category === 'policy'` 카드의 `chk.rule_name` 버튼에 중립 저채도 톤(`border-border-subtle bg-surface text-fg-muted hover:border-border-strong hover:text-fg-primary`) 적용.<br>5) `category === 'policy'` 카드 내 `(stage.deny_count ?? 0) > 0 && stage.session_id`일 때 저채도 보조 링크 `정책 차단 {{ stage.deny_count }}건 (세션 감사 ↗)` 추가(`emit('openSession', stage.session_id)`). | 관문 무효화(`workflow_gate`)·반려(`trust_approval`) 경고 승격은 기존대로 유지 |
| **`web/src/components/thread/DecisionSummaryCard.vue`** | 1) **컴팩트 모드(Row 1)**: 빨간 `AlertTriangle + DENY N` 버튼 → 중립 저채도 보조 링크(`border-border-subtle bg-surface text-fg-muted hover:border-border-strong hover:text-fg-primary`) `정책 차단 {{ count }}건` (`openSession(sid)` 호출). 초록 `DENY 0` 칩 제거해 시각적 노이즈 최소화.<br>2) **전체 모드(Evidence Strip)**: 빨간 `AlertTriangle + 세션 xxxx DENY N` 버튼 → 중립 저채도 보조 링크(`border-border-subtle bg-canvas text-fg-muted hover:border-border-strong hover:text-fg-primary`) `세션 {{ sid.slice(0, 8) }} 정책 차단 {{ count }}건`. `DENY 0건` 문구도 저채도(`text-fg-muted`) `활성 발신 세션 정책 차단 0건`으로 정렬. | 민감 경계 태그(`boundaryTags`) 및 에스컬레이션 경보는 유지 |

### 변경하지 않는 파일 (보존 확인)
- `web/src/components/session/SessionDetailPane.vue`
- `web/src/components/session/SessionEventAccordion.vue`
- `web/src/components/session/SessionListPane.vue`
- `internal/adapters/web/internal/service/session_service.go`

---

## 6. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 핵심 산출물 | 게이트 / 완료 기준 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/31_ag22_deny_demotion_plan.md`) 작성, Jira `AG-22` → `진행 중` 전이, 계약 무변경 확인 | 사용자 검토 승인 후 `DEV` 구현 위임 (`--to dev --type task`) |
| **Stage 1** | `DEV` | `pipeline_builder.go` 및 5개 Vue 컴포넌트(`SidebarPane`, `ThreadListPane`, `ThreadDetailPane`, `StageInspector`, `DecisionSummaryCard`) 수정 + `make build-web-full` SPA 동기화 | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 1) **신규 AG-22 블랙박스 테스트**: 단건/연속 DENY 발생 시 스텝 `running/paused/passed` 유지 & `AttentionNone` 검증, 에스컬레이션/미해소 반려 시 `blocked`·`AttentionBlocked` 유지 검증, 정책 샌드박스 `status=applied` 및 저채도 UI 검증, 사이드바/목록/헤더 빨간 `DENY` 배지 미노출 검증, `SessionDetailPane`/`SessionListPane`/`SessionEventAccordion` 감사 기능 보존 검증.<br>2) **기존 테스트 정합화**: `AG-8`/`AG-19`/`AG-21` 중 "DENY → `blocked`/`AttentionBlocked`/사이드바·헤더 빨간 DENY 배지"를 기대하던 구 단언을 `AG-22` 스펙에 맞춰 갱신. | `make review-web`, `make test-frontend`, `go test -race ./...` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 진짜 `blocked` 조건(에스컬레이션/반려) 누락 여부, 감사 화면 보존 여부, 디자인 토큰 위반 여부 감사 | `doc/review/ag22_deny_demotion_final_review.md` 작성 후 `PLAN` 승인 회신 |

---

## 7. 리스크 및 주의사항

1. **기존 테스트 중 구 스펙(`DENY → BLOCKED`) 단언 충돌 예상**:
   - `ag19_pipeline_service_test.go`, `ag21_execution_trail_test.go`, `ag19_pipeline_ui.test.ts`, `ag19_stage2_ui.test.ts`, `ag12_sidebar_and_routing_ux.test.ts`, `ag14_inline_approve.test.ts` 등에 DENY를 `blocked`/빨간 배지로 단언하는 케이스가 존재할 가능성이 높습니다. `TEST` 단계에서 구 스펙 단언은 `AG-22` 요구사항에 맞게 명시적으로 갱신하고, 진짜 `blocked`(에스컬레이션·반려) 단언은 유지/강화합니다.
2. **작업 순서(커밋 경계)**:
   - 현재 워크스페이스에 직전 작업(단계 I/O 비교 뷰 · 컴팩트 승인 바 · PTY 출력 미리보기)의 미커밋 변경이 존재합니다. 커밋 히스토리 분리를 위해 직전 변경분을 먼저 커밋한 뒤 `AG-22` 구현을 진행하거나, 함께 진행할지 운영자 판단에 따릅니다.
