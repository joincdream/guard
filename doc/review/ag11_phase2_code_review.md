# [AG-11] Phase 2 구현 코드·계약 정합성 사전 리뷰 리포트

- **Jira 티켓**: `AG-11` — `HITL↔HOTL 동적 제어 기능 개발`
- **스레드 ID**: `hnd-20261219-48b4746e`
- **대상 핸드오프**:
  - 1차 리뷰: `hnd-20261219-3b84b51b` (`DEV(2d0776c3)` → `REVIEW(895e75e1)`)
  - 2차 재리뷰: `hnd-20261219-f45ece2d` (`DEV(2d0776c3)` → `REVIEW(895e75e1)`)
- **검토 일시**: 2026-12-19
- **기준 문서**: `doc/task/25_ag11_dynamic_hitl_hotl_control_plan.md` (v3)
- **운영자 지시어**: 설계서와 계약을 기준으로 실질적 결함(스펙/계약 위반, 동시성·리소스 누수, 보안·격리, 에러 삼킴 등)만 엄격히 지적하고 Out of Scope 요구 및 과잉 엔지니어링은 배제.
- **종합 판정 (1차 → 2차 재리뷰)**:
  - **1차 판정 (`hnd-20261219-3b84b51b`)**: 수정 요청 (`CHANGES REQUESTED` — High 2 · Medium 1)
  - **2차 재리뷰 판정 (`hnd-20261219-f45ece2d`)**: **승인 (`APPROVED` — Phase 3 TEST 이관 가능)** — 1차 리뷰 결함 3건이 모두 계약 변경 없이 정합적으로 수정되었으며 빌드·ESLint·프론트엔드 계약 검사를 통과함.

---

## 1. 결정론적 검증 결과

| 검사 항목 | 결과 | 상세 |
| :--- | :---: | :--- |
| `node web/scripts/contract-check.mjs` | **통과** | 25 Vue files, 121 PLAN contract symbols verified |
| `cd web && npm run lint` (ESLint) | **통과** | 오류 0건 |
| `make review-web` (`go vet`) | **실패 (TEST 이관 대상)** | `internal/adapters/web/internal/service/service_test.go` mock `HandoffRepo`/`SessionRepo` 신규 메서드 미구현 (`DEV` 모드 테스트 파일 수정 차단으로 정상적인 후속 `TEST` 갱신 대상) |
| `make lint-frontend` (`vue-tsc`) | **실패 (TEST 이관 대상)** | `web/src/**/*.test.ts` 8개 파일(10개소) mock `ApiClient` 신규 7개 메서드 미구현 (동일하게 `TEST` 갱신 대상) |

---

## 2. 실질적 결함 (DEV 수정 필요)

### `[HIGH-1]` `Strict HITL` 해제 시 기존 런타임 자동 승인 규칙·설정 영구 유실
- **위치**:
  - `internal/hub/handoff/trust_override.go:137-142` (`ResolveEffectiveTrustPolicy`)
  - `internal/adapters/web/internal/storage/trust_policy_repo.go:128` (`buildResponse`)
  - `web/src/App.vue:514-534` (`handleToggleStrictHitl`)
  - `web/src/components/policy/PolicyCatalogPane.vue:115-128` (`handleToggleStrictHitl`)
- **원인**:
  - `StrictHITL == true`일 때 `ResolveEffectiveTrustPolicy`가 안전을 위해 `Effective.DefaultApproval = "manual"`, `Effective.AutoApproveRules = nil`, `Effective.RequireManualIfScopeLock = true`를 강제 반환합니다.
  - `trust_policy_repo.go`는 API 응답의 `Effective`에 이 강제 마스킹된 값만 담아 내려주며, `trust-override.json`에 저장되어 있던 **기존 런타임 규칙/설정은 응답에 별도로 노출하지 않습니다**.
  - 그 결과 사용자가 `Strict HITL`을 켰다가 다시 해제(`nextStrict = false`)하면 `App.vue`와 `PolicyCatalogPane.vue`가 비어 있는 `tp.effective.auto_approve_rules`를 보고 `tp.base.auto_approve_rules`(YAML 기본값)로 폴백해 `PUT /api/trust-policy`를 호출하므로, **긴급 정지 직전에 설정해 둔 런타임 자동 승인 규칙, `default_approval`, `require_manual_if_scope_lock=false` 설정이 영구 유실**됩니다.
- **수정 방향**:
  - 최소 변경으로 해결: `Strict HITL` 토글 시 프론트엔드가 `base`로 덮어쓰지 않고, `trust-override.json`의 기존 `auto_approve_rules`/`default_approval`/`require_manual_if_scope_lock`을 보존하거나(`StrictHITL: false` 전환 시 기존 오버라이드 필드를 유지) `PUT` 전에 직전 규칙이 손실되지 않도록 처리하십시오. *(계약 변경이 필요 없는 방식 우선 검토: 예: 백엔드 `trust_policy_repo.Update`에서 `req.StrictHITL`을 `true`→`false`로 토글하고 `req.AutoApproveRules`가 비어 있을 때 기존 저장된 `ov`의 규칙을 보존하거나, `App.vue`/`PolicyCatalogPane.vue`에서 직전 비-Strict 상태를 복원 — 단, 명시적 규칙 전체 삭제와 구분되게 처리할 것.)*

---

### `[HIGH-2]` `effectiveTrustPolicy()` 및 Circuit Breaker 조회 실패 시 에러 삼킴 (Fail-Open)
- **위치**:
  - `internal/hub/handoff/coordinator.go:714-720` (`effectiveTrustPolicy`)
  - `internal/hub/handoff/coordinator.go:736-740` (`evaluateAutoApprove`)
- **원인**:
  1. `effectiveTrustPolicy()`에서 `LoadTrustOverride(c.workspaceRoot)`가 에러(예: `.guard/trust-override.json` 손상·권한 오류)를 반환하면 로그나 실패 처리 없이 **조용히 무시하고 `c.trust`로 폴백**합니다. 운영자가 `Strict HITL`을 켜둔 상태에서 오버라이드 파일이 손상되면 **수동 승인 잠금이 조용히 풀리고 자동 승인이 실행되는 Fail-Open 보안 결함**이 됩니다.
  2. `evaluateAutoApprove()`에서 `c.store.ListThread(ctx, item.RootID)`가 에러를 반환하면 조용히 무시하고 **`return true, false`로 자동 승인을 그대로 통과**시킵니다. 이력 조회 장애 시 **Per-Thread Circuit Breaker(`MaxAutoHops`)가 무력화**됩니다.
- **수정 방향**:
  - `LoadTrustOverride` 에러 시 Fail-Closed(수동 승인 강제: `DefaultApproval: "manual"`, `AutoApproveRules: nil`, `RequireManualIfScopeLock: true`)로 처리하고 전이 메모/경고 로그에 출처(`trust override load failed`)를 남기십시오.
  - `c.store.ListThread` 에러 시 Fail-Closed(`return false, false` 또는 에러 반환/수동 승인 강제)로 처리해 장애 상황에서 Circuit Breaker를 우회해 자동 승인되지 않도록 수정하십시오.

---

### `[MEDIUM-1]` `UpdateMode` 후 `SyncSessionScope` 실패 시 에러 삼킴
- **위치**: `internal/adapters/web/internal/service/session_service.go:196-202`
- **원인**: `UpdateMode`에서 `ManualScopeLock == false`일 때 호출하는 `s.handoffs.SyncSessionScope(...)`가 실패해도 로그나 경고 이벤트 없이 무시됩니다. 모드 변경 자체는 성공하더라도 이전 모드의 Scope Lock이 조용히 남아 예상치 못한 `session-scope-lock` 차단을 유발할 수 있습니다.
- **수정 방향**: `syncErr != nil`인 경우 최소한 `s.events.PublishSystemLog`(warning)로 관제 로그에 기록해 운영자가 동기화 실패를 인지할 수 있게 하십시오.

---

## 3. 정합성 확인 통과 항목 (요약)
- `internal/core/evaluator.go`: `evaluateScopeLock`이 `ALL`/`QA` 바이패스 이전에 실행되어 `write_file`/`edit_file`에 일관 강제됨.
- `internal/adapters/hook/handler.go`: `sess.Paused` 체크가 정책 평가 최상단에서 수행되며 즉시 턴 종료 안내 문구 포함.
- `internal/hub/session/manager.go`: `SetPaused`, `SetManualScope` 모두 exclusive flock + atomic save 적용, `session-paused` 이벤트는 `ViolationCount` 미증가 및 연속 중복 병합 처리됨.
- `internal/hub/handoff/coordinator.go`: `--to human` 무조건 `pending_approval` 고정, `ApproveComment` 유무에 따른 `human_ack_only` / 발신자 회신 분기, `targetSess.Paused` 시 `session_paused` Push 보류 정상 구현.
- `internal/adapters/web/internal/storage/session_repo.go`: 모든 변경 API에서 `ensureWorkspaceSession`으로 `session.SameWorkspace` 격리 검증 수행.
- `web/src/styles/tokens.css` 디자인 토큰 및 ESLint 계약 검사 통과.

---

## 4. 2차 재리뷰 검증 결과 (`hnd-20261219-f45ece2d` — `APPROVED`)

### 4.1 1차 결함 수정 검증

| 항목 | 상태 | 검증 근거 |
| :--- | :---: | :--- |
| **`[HIGH-1]` `Strict HITL` 해제 시 런타임 규칙 복원** | **해소** | `trust_policy_repo.go:74-84`, `App.vue:522-537`, `PolicyCatalogPane.vue:119-135` — `StrictHITL` 해제 시 빈 규칙/기본값 신호를 받아 `trust-override.json`의 직전 비-Strict 설정(`DefaultApproval`, `AutoApproveRules`, `RequireManualIfScopeLock`, `MaxAutoHops`)을 복원하며, 일반 상태에서의 명시적 규칙 삭제와도 충돌하지 않음. |
| **`[HIGH-2]` `effectiveTrustPolicy()` 및 Circuit Breaker Fail-Closed** | **해소** | `coordinator.go:138-144, 712-762` — `LoadTrustOverride()` 및 `ListThread()` 실패 시 모두 Fail-Closed(수동 승인 강제)로 전환하고 `StatusTransition.Note`에 실패 사유(`trust override load failed`, `auto-approve thread lookup failed`)를 명시적으로 기록함. |
| **`[MEDIUM-1]` `UpdateMode` 후 `SyncSessionScope` 실패 로깅** | **해소** | `session_service.go:196-214` — `SyncSessionScope` 실패 시 `PublishSystemLog`(warning)로 관제 로그에 기록함. |

### 4.2 결정론적 검증 재실행
- `go build ./...`: 통과
- `node web/scripts/contract-check.mjs`: 통과 (25 Vue files, 121 PLAN contract symbols verified)
- `cd web && npm run lint`: 통과 (0 errors)

### 4.3 Phase 3 (`TEST`) 이관 필수 작업
1. 기존 테스트 mock 갱신: `internal/adapters/web/internal/service/service_test.go` (`HandoffRepo.SyncSessionScope`, `SessionRepo` 신규 메서드) 및 `web/src/**/*.test.ts` 8개 파일 (`ApiClient` 신규 7개 메서드).
2. `doc/task/25_ag11_dynamic_hitl_hotl_control_plan.md` §5 Phase 3 테스트 케이스 구현(이번 수정 항목인 `Strict HITL` ON→OFF 규칙 복원 및 Fail-Closed 동작 포함) 후 `go test -race ./...`, `make review-web`, `make lint-frontend`, `make test-frontend` 통과 확인.
