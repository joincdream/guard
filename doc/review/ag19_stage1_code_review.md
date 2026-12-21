# AG-19 Stage 1 선행 코드 리뷰 리포트

- **검토 대상 티켓**: `hnd-20261221-12700880` (1차) → `hnd-20261221-d3a7e316` (재리뷰, Thread: `hnd-20261221-33ef092f`)
- **검토 기준**: [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](../task/28_ag19_hotl_pipeline_ui_plan.md) (v2.2), Go/TS 계약 파일(`schema/thread.go`, `contract/service.go`, `contract/schema.ts`, `contract/components.ts`, `styles/tokens.css`)
- **검토 일시**: 2026-12-21
- **최종 판정**: **`APPROVED`** *(P0 1건 · P1 3건 · P2 1건 전량 보완 및 `make review-web` · `make lint-frontend` 통과 확인 — TEST 단계 진행 가능)*

---

## 0. 재리뷰 검증 결과 (`APPROVED`)

- **결정론적 게이트**: `make review-web` (`lint-web` 0 issues, `contract-check-web`, `go test -race ./internal/adapters/web/...`, `contract-check-frontend` 29 Vue files · 185 symbols · 토큰 위반 0건) 및 `make lint-frontend` (`vue-tsc` + `eslint`) **전량 PASS**.
- **보완 확인**:
  - **P0-1 (`schema/thread.go`)**: 4개 exported `const` 블록 doc 주석 추가 확인 (`lint-web` 0 issues).
  - **P1-1 (`thread_service.go`)**: `ListThreads`에서 `s.sessions.ListActive(ctx)` 에러 전파(`loadActiveSessionsBestEffort` 제거) 및 `buildSessionMsgRootMap`에서 `contract.ErrNotFound` 외 에러 전파 확인.
  - **P1-2 (`pipeline_builder.go`)**: `HasEscalation: idx.hasPendingEscalation` 반영 확인.
  - **P1-3 (`pipeline_builder.go`)**: `closed` 스레드 라이브 세션 바인딩·`paused`/`blocked` 차단 및 `statusRejected`의 `LatestModeMsg` 기반 복구 해제 확인.
  - **P2-1 (`ThreadListPane.vue`)**: `isPendingOnlyBox` 카드에 `ESCALATION`/`DENY N`/`isBlockedThread` 스타일 일관 적용 확인.

---

*(아래 1~4장은 1차 코드 리뷰 기록 원문입니다.)*

---

## 1. 결정론적 검증 결과

| 게이트 / 명령 | 결과 | 비고 |
| :--- | :---: | :--- |
| `make review-web` (`lint-web`) | **FAIL** | `internal/adapters/web/contract/schema/thread.go` exported `const` 주석 누락 4건 (`revive`, **PLAN 소유 계약 파일**) |
| `golangci-lint run ./internal/adapters/web/internal/service/...` | **PASS** | 0 issues |
| `go vet ./internal/adapters/web/...` | **PASS** | 0 issues |
| `go test -race ./internal/adapters/web/...` | **PASS** | 기존 Go 테스트 전량 통과 |
| `make contract-check-frontend` | **PASS** | 29 Vue files, 185 PLAN contract symbols, 토큰 위반 0건 |
| `make lint-frontend` (`vue-tsc` + `eslint`) | **PASS** | 0 errors |
| `make test-frontend` (`vitest --run`) | **9건 레거시 UI 실패** | 의도된 AG-19 UI 변경에 따른 기존 DOM 단언 실패 (`App.test.ts` 4, `ag12` 3, `ag11` 1, `ag6` 1) — TEST 단계에서 갱신 대상 (DEV 결함 아님) |

---

## 2. 심각도별 결함 목록 (소유 모드 구분)

### [P0-1] PLAN 계약 파일 `lint-web` 실패로 `make review-web` 게이트 차단 (소유: `PLAN`)

- **위치**: [`internal/adapters/web/contract/schema/thread.go`](../../internal/adapters/web/contract/schema/thread.go#L105-L138)
- **현상**: `make review-web` 실행 시 `golangci-lint` (`revive`)가 아래 4개 exported 상수 블록의 주석 누락으로 실패합니다.
  - `L105`: `PipelineStagePassed` 블록
  - `L117`: `AttentionNone` 블록
  - `L126`: `GuardrailDeterministic` 블록
  - `L134`: `GuardrailCheckApplied` 블록
- **조치**: DEV에서 아래 P1/P2 수정과 함께 `PLAN`에 `internal/adapters/web/contract/schema/thread.go` 4개 `const` 블록 Go doc 주석 보완을 요청하여 `make review-web`의 `lint-web` 게이트를 복구하십시오.

---

### [P1-1] `ListThreads`의 세션 조회 에러 삼킴(Error Swallowing) (소유: `DEV`)

- **위치**: [`internal/adapters/web/internal/service/thread_service.go`](../../internal/adapters/web/internal/service/thread_service.go#L176), [`L300-L308`](../../internal/adapters/web/internal/service/thread_service.go#L300-L308), [`L418-L437`](../../internal/adapters/web/internal/service/thread_service.go#L418-L437)
- **현상**:
  - `ListThreads`가 `loadActiveSessionsBestEffort(ctx)`를 호출해 `s.sessions.ListActive(ctx)` 에러를 무음으로 삼키고 `nil`을 반환합니다.
  - 동일 서비스의 `Overview`(`L88-L91`)와 `GetThread`(`L258-L265`)는 `s.sessions.ListActive(ctx)` 에러를 정상적으로 전파합니다.
  - 세션 저장소 오류·컨텍스트 취소 시 Level 1 관제 보드에서 모든 활성 세션의 `DENY`·`PAUSED`·`running` 상태가 경고 없이 사라지며, 허용 폴백 2곳(`git diff --stat`, 미생성 보드 파일) 외 에러 삼킴 금지 규칙에 위배됩니다.
- **조치**:
  - `ListThreads`에서도 `s.sessions != nil`일 때 `s.sessions.ListActive(ctx)` 에러를 상위로 전파하도록 수정하십시오 (`loadActiveSessionsBestEffort` 제거).
  - `buildSessionMsgRootMap`에서도 `s.handoffs.Get(ctx, hid)` 실패 시 `contract.ErrNotFound`만 무시하고 컨텍스트 취소/DB 오류는 전파하거나 에러를 반환하도록 정리하십시오.

---

### [P1-2] 해결된 과거 에스컬레이션이 이후 정상 승인 카드에 `ESCALATION` 배지로 잔존 (소유: `DEV`)

- **위치**: [`internal/adapters/web/internal/service/pipeline_builder.go`](../../internal/adapters/web/internal/service/pipeline_builder.go#L68), [`L93-L96`](../../internal/adapters/web/internal/service/pipeline_builder.go#L93-L96) ↔ [`web/src/components/thread/ThreadListPane.vue`](../../web/src/components/thread/ThreadListPane.vue#L263-L268)
- **현상**:
  - `buildThreadPipeline`이 `HasEscalation: idx.hasAnyEscalation`을 반환하는 반면, `derivePipelineAttention`은 `idx.hasPendingEscalation`을 사용합니다.
  - 스레드 초반에 에스컬레이션이 발생했다가 해결(`sent`)된 뒤, 정상적으로 구현·테스트·리뷰를 거쳐 `PLAN → HUMAN` 최종 완료 보고(`escalation=false`)에 도달해도, Level 1 카드에 빨간 **`ESCALATION`** 배지가 영구 잔존합니다.
- **조치**: `HasEscalation`을 현재 미해결/대기 중인 에스컬레이션(`idx.hasPendingEscalation`) 기준으로 산출하도록 수정하십시오.

---

### [P1-3] 종료 스레드(`closed`) 및 복구된 반려(`rejected`) 단계의 파이프라인 상태 오판 (소유: `DEV`)

- **위치**: [`internal/adapters/web/internal/service/pipeline_builder.go`](../../internal/adapters/web/internal/service/pipeline_builder.go#L156-L170), [`L336-L380`](../../internal/adapters/web/internal/service/pipeline_builder.go#L336-L380)
- **현상**:
  1. **종료 스레드(`closed`)**: `buildPipelineStageNode`가 `ThreadStatus == "closed"`여도 활성 세션의 `ViolationCount`를 `node.DenyCount`에 바인딩하고, `deriveBlockedReason`·`derivePausedReason`이 `ThreadStatus == "closed"`를 차단하지 않습니다. 그 결과 `종료됨` 탭에서 과거 미승인/반려 이력이나 세션 위반이 남아 있는 종료 스레드가 `⏸ 승인 대기` 또는 `✕ 반려됨` 상태로 표시됩니다.
  2. **복구된 반려(`rejected`)**: `deriveBlockedReason`(`L351`)이 `ctx.SentMsgs[len-1].Status == statusRejected`만 검사하므로, 예컨대 `DEV`가 반려된 뒤 `PLAN`이 새 작업(`PLAN → DEV`, `sent`)을 보내 복구가 진행 중이어도 `DEV`가 새 발신을 하기 전까지 `DEV` 노드가 계속 `blocked (핸드오프 반려됨)`으로 고정됩니다.
- **조치**:
  1. `in.ThreadStatus == threadStatusClosed`일 때는 라이브 세션 바인딩(`ActiveTool`/`DenyCount`)과 `deriveBlockedReason`/`derivePausedReason`을 건너뛰어 종료 스레드가 깔끔한 이력 상태(`passed`/`idle`)로 표현되도록 수정하십시오.
  2. `statusRejected` 판정은 해당 반려 메시지가 스레드의 최신 상태이거나(`lastSent.ID == ctx.LatestThreadMsg.ID`), 그 이후 해당 단계로 새 수신 메시지가 도착하지 않은 경우로 한정하십시오.

---

### [P2-1] `승인 대기` 전용 박스(`isPendingOnlyBox`)의 차단/에스컬레이션 배지 스타일 불일치 (소유: `DEV`)

- **위치**: [`web/src/components/thread/ThreadListPane.vue`](../../web/src/components/thread/ThreadListPane.vue#L397-L402)
- **현상**: `진행 중` 보드의 개입 카드(`L263-L286`)는 `ESCALATION`·`DENY N` 배지와 `isBlockedThread` 기반 장미색 태그를 표시하지만, 헤더 `개입 N` / 사이드바 `승인 대기` 클릭 시 열리는 `isPendingOnlyBox` 카드는 차단 상태여도 `attention_reason`을 호박색(`text-status-wait`)으로 고정하고 `ESCALATION`·`DENY N` 배지를 생략합니다.
- **조치**: `isPendingOnlyBox` 카드에도 `진행 중` 보드 개입 카드와 동일한 `ESCALATION` / `DENY N` / `isBlockedThread` 톤 분기를 적용하십시오.

---

## 3. 정상 구현 확인 항목 (양호)

- **Calm Header & 테마 토글** (`AppShell.vue`, `App.vue`, `tokens.css`): 라이트 기본(`#F6F7F9`) + 다크 토글(`localStorage`), `Strict HITL` 1클릭 잠금 / 2단계 3초 해제(`onBeforeUnmount` 타이머 정리 완료), `WF` 이상 점등, `otherVaultsPendingCount`, `알림 허용` 모두 스펙·계약 준수.
- **파이프라인 그래프** (`PipelineGraph.vue`): `@theme` 시맨틱 토큰 100% 준수, 색+아이콘 병행, `aria-label`·`focus-visible`, 6노드 이상 커스텀 모드 컴팩트 전환 정상.
- **멀티 Vault 격리** (`vault_manager.go`): `NewThreadServiceWithRepos`로 Vault별 `Policies`/`Semantics`/`Workflow`/`Sessions`/`Handoffs`를 격리 주입하여 교차 오염 없음.

---

## 4. 후속 TEST 단계 참고 메모 (비차단)

`make test-frontend`에서 실패한 기존 테스트 9건(`App.test.ts` 4, `ag12_sidebar_and_routing_ux.test.ts` 3, `ag11_hitl_hotl.test.ts` 1, `ag6_ia_redesign.test.ts` 1)은 모두 AG-19 Stage 1의 의도된 UI 개편(Calm Header `개입 N`, 2단계 `Strict HITL` 해제, 2그룹 파이프라인 보드)과 충돌하는 레거시 DOM 단언입니다. 위 P0/P1 수정 및 재리뷰 승인 후 `TEST` 모드에서 기존 UI 단언 갱신 + `ag19_pipeline_api_test.go` / `ag19_pipeline_ui.test.ts` 신규 작성을 진행하면 됩니다.
