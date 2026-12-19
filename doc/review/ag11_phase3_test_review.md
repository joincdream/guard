# [AG-11] Phase 3 테스트 품질 및 결정론적 게이트 리뷰 리포트

- **Jira 티켓**: `AG-11` — `HITL↔HOTL 동적 제어 기능 개발`
- **스레드 ID**: `hnd-20261219-48b4746e`
- **대상 핸드오프**: `hnd-20261219-5c8c8037` (`TEST(3ee469af)` → `REVIEW(895e75e1)`)
- **검토 일시**: 2026-12-19
- **운영자 지시어**: 정상 케이스뿐 아니라 예외/경계 케이스의 충분성, 억지 통과(에러 무시·하드코딩·느슨한 단언) 여부, 테스트 모범 사례 준수 여부를 검토.
- **종합 판정**: **최종 승인 (`APPROVED`)** — 1차 리뷰 결함(`Critical 1 · High 3 · Medium 1`) 전건 해소 및 전 결정론적 게이트 통과 확인 (2차 재검토: `hnd-20261219-0c4c7bee`)

---

## 1. 결정론적 게이트 검증 결과

| 검사 명령 | 결과 | 상세 |
| :--- | :---: | :--- |
| `make review-web` (`make lint-web`) | **실패 (`gocyclo` 2건)** | ① `internal/adapters/web/contract/schema/trust_policy.go:45` (`(UpdateTrustPolicyRequest).Validate`, 복잡도 **19 > 15** — **PLAN 소유**)<br/>② `internal/adapters/web/ag11_hitl_hotl_api_test.go:74` (`TestAPI_AG11_TrustPolicyCRUDAndStrictHITLPreservation`, 복잡도 **17 > 15** — **TEST 소유**) |
| `make contract-check-web` | **통과** | AST·생성자 계약 락 통과 |
| `go test -race` (AG-11 대상 전 패키지) | **통과** | `internal/core`, `internal/hub/{session,handoff}`, `internal/adapters/{hook,web}` 모두 통과 *(참고: `test/e2e`의 `TestTmplCLI06_DocTemplatesOutput` 실패는 AG-11과 무관한 기존 `cmd/guard/template_doc.go` 불일치)* |
| `make lint-frontend` / `make contract-check-frontend` / `make test-frontend` | **통과** | 16 test files, 130 tests passed |

---

## 2. 발견된 결함

### `[CRITICAL-1]` `make review-web` 결정론적 게이트 미통과 (`gocyclo` 위반 2건)
- **근거**:
  - **PLAN 소유 파일**: `internal/adapters/web/contract/schema/trust_policy.go:45` — `(UpdateTrustPolicyRequest).Validate()` 순환 복잡도 19 (`> 15`).
  - **TEST 소유 파일**: `internal/adapters/web/ag11_hitl_hotl_api_test.go:74` — `TestAPI_AG11_TrustPolicyCRUDAndStrictHITLPreservation` 순환 복잡도 17 (`> 15`).
- **조치**:
  - **PLAN**: `trust_policy.go`의 규칙 검증 루프를 내부 헬퍼(예: `validateAutoApproveRule`)로 분리해 복잡도를 15 이하로 낮출 것(공개 계약 시그니처 유지).
  - **TEST**: `TestAPI_AG11_TrustPolicyCRUDAndStrictHITLPreservation`을 서브테스트(`t.Run`) 또는 단언 헬퍼로 분리해 복잡도를 15 이하로 낮출 것.

---

### `[HIGH-1]` 핵심 보안 불변식 미검증 및 Assertion 버그 (거짓/느슨한 통과)
1. **`ManualScopeLock` 보존 불변식이 이름만 있고 실제 미검증** (`internal/hub/session/ag11_pause_scope_test.go:63-91`):
   - 함수명은 `TestAG11_ManualScopeLockPreservedAcrossSync`이지만 `SetManualScope(lock)` 직후 `SyncSessionScope`나 `reconcileWorkspaceScopes`를 한 번도 호출하지 않고 바로 `SetManualScope(nil)`로 해제합니다.
   - `internal/hub/handoff/ag11_hitl_hotl_test.go`에도 `ManualScopeLock == true`인 세션이 핸드오프 `Approve` / `CloseThread` / `SyncSessionScope` 이후에도 수동 경로를 유지하는지 검증하는 테스트가 전혀 없습니다.
2. **연산자 우선순위 오류로 인한 느슨한 Assertion** (`internal/adapters/hook/ag11_pause_scope_test.go:95`):
   - `if out.Decision != "deny" || !strings.Contains(out.Reason, "session-scope-lock") && !strings.Contains(out.Reason, "Scope") && out.Reason == ""`
   - `&&` 우선순위 때문에 `out.Reason`이 비어 있지 않기만 하면(전혀 무관한 정책 오류여도) 뒤쪽 사유 검사가 항상 `false`가 되어 통과합니다. 또한 실제 반환 문구는 `[SCOPE LOCK]`이며 세션 이벤트의 `RuleName == "session-scope-lock"`도 확인하지 않고 있습니다.
   - **수정**: `out.Decision != "deny"`, `!strings.Contains(out.Reason, "[SCOPE LOCK]")`, 그리고 저장된 `sess.Events` 최신 항목의 `RuleName == "session-scope-lock"`을 엄격히 단언하십시오.
3. **테스트 이름과 본문 불일치 (Mode 전환 · Scope Lock UI 테스트 누락)** (`web/src/components/ag11_hitl_hotl.test.ts:230-261`):
   - `it('SessionDetailPane: emits Pause/Resume, Mode switch, and Scope Lock events', ...)`에 Pause/Resume 검증만 있고 **Mode 전환(`updateMode`) 및 Scope Lock 추가/삭제/전체 해제(`updateScope`) 검증이 통째로 빠져 있습니다**.

---

### `[HIGH-2]` 백엔드 예외·경계 케이스 테스트 부족
Phase 3 계획서(`doc/task/25_ag11_dynamic_hitl_hotl_control_plan.md` §5) 및 보안 불변식 대비 아래 핵심 예외·경계 케이스가 누락되었습니다:

1. **Handoff (`internal/hub/handoff/ag11_hitl_hotl_test.go`)**:
   - `RequireManualIfScopeLock` 경계 분기: `plan → dev` 자동 승인 규칙 활성 시 `--targets`가 있는 `task`/`fix` 티켓이 `RequireManualIfScopeLock=true`이면 `pending_approval`, `false`이면 `sent`로 자동 승인되는지 검증 누락.
   - `--to human` 오프라인 발신자 폴백 & `Inbox()` 정합성: 발신 세션이 오프라인일 때 `ApproveComment`로 승인 시 `Buffered=true`, 이후 동일 모드 세션이 `Inbox(mode, newSID)`로 운영자 회신을 수신하는지, 그리고 `human_ack_only`(빈 코멘트) 티켓은 `Inbox()`에 노출되지 않는지 검증 누락.
   - `--to user` 별칭 정규화(`ModeHuman`) 및 `MaxAutoHops == 0` 시 기본값(`DefaultMaxAutoHops=6`) 적용 경계 검증 누락.
   - Circuit Breaker Fail-Closed 2번째 경로: `store.ListThread` 에러 시 자동 승인을 우회하지 않고 `pending_approval`로 보류하는지 검증 누락.
2. **Core (`internal/core/ag11_scope_lock_test.go`)**:
   - `PathNormalizer`를 통한 워크스페이스 상대경로 정규화 매칭, 빈/공백 `AllowedWritePaths` 경계, 그리고 `AllowedWritePaths` 내부 경로라도 모드 `write` 규칙(예: `DEV` 모드 `*_test.go`)에 위반되면 차단되는 규칙 결합 검증 누락.
3. **Web API (`internal/adapters/web/ag11_hitl_hotl_api_test.go`)**:
   - **SSE 브로드캐스트 검증 누락** (Phase 3 계획서 명시 항목): Pause/Resume·Mode·Scope·TrustPolicy 변경 시 SSE 이벤트 발행 검증 0건.
   - `PUT /api/trust-policy` 유효성 경계: `to: "human"` 규칙 거부(`400`), 빈 규칙 `{}` 거부(`400`), `max_auto_hops < 0` / `> 100` 거부(`400`), 잘못된 `type` 거부(`400`).
   - `PATCH /api/sessions/{id}/scope`: 절대경로(`/etc/passwd`) 거부(`400`), 빈 배열(`[]`) 전달 시 `ManualScopeLock=false` 해제 검증, 존재하지 않는 세션 `404` 및 타 워크스페이스 세션에 대한 `mode`/`scope`/`resume` `404` 격리 검증(현재 `pause`만 검증).
   - `POST /api/sessions/{id}/resume`: `session-paused` 이벤트 누적 후 재개 시 `State`가 `BLOCKED`로 오탐되지 않고 정상 복귀하는지 검증.

---

### `[HIGH-3]` 프론트엔드 예외·경계 케이스 테스트 부족 (`web/src/components/ag11_hitl_hotl.test.ts`)
1. `PolicyCatalogPane`: 동적 경로 규칙 추가/삭제, `RequireManualIfScopeLock` 체크박스 토글 및 `→ dev` 경고 배지 표시, `MaxAutoHops` 경계값 클램핑(`0` → `1` / `999` → `100`), `Strict HITL` 활성 시 하위 컨트롤 `disabled` 상태 검증 누락.
2. `SessionDetailPane`: Mode 드롭다운 변경 → `updateMode` emit, Scope Lock 경로 추가/제거/전체 해제 → `updateScope` emit, `..` 상위 경로 입력 시 로컬 에러 표시 및 API 미호출 검증 누락.
3. `usePolicyStore` / `useSessionStore`: API 실패(reject) 시 `error` 상태 설정 및 `savingTrustPolicy`가 `false`로 복구되는 예외 케이스 누락.

---

### `[MEDIUM-1]` 테스트 모범 사례 위반 (하드코딩·미검증 모의 동작)
1. `internal/hub/handoff/ag11_hitl_hotl_test.go:305`: `os.MkdirTemp("/tmp", ...)`로 `/tmp` 경로 하드코딩 (표준 `os.MkdirTemp("", ...)` 또는 기존 `newPushTestEnv` 헬퍼 재사용 권장).
2. `internal/hub/handoff/ag11_hitl_hotl_test.go:345`: 일시정지된 `devSess`에 대한 `startAG11PushServer` 반환 채널을 `_`로 버려 실제 소켓 미수신 여부를 검증하지 않음.
3. `web/src/components/ag11_hitl_hotl.test.ts:104-116, 199`: `App.vue`의 `Strict HITL` OFF 클릭 시 실제 전송 페이로드(`{ strict_hitl: false, default_approval: '', auto_approve_rules: [] }`)를 정확히 단언하지 않고 `strict_hitl: false`만 느슨하게 검증함.

---

## 3. 조치 순서 (PLAN → TEST → REVIEW)
1. **PLAN**: `internal/adapters/web/contract/schema/trust_policy.go:45`의 `Validate()` 복잡도를 15 이하로 분리한 뒤 `TEST`로 핸드오프.
2. **TEST**: `ag11_hitl_hotl_api_test.go` 복잡도 분리 + `[HIGH-1~3]`·`[MEDIUM-1]` 보강 후 **`make review-web`**, `go test -race ./internal/...`, `make lint-frontend`, `make contract-check-frontend`, `make test-frontend` 전 항목 통과 확인 후 `REVIEW`로 재요청.

---

## 4. 2차 재검토 결과 (`hnd-20261219-0c4c7bee`, 2026-12-19) — 최종 승인 (`APPROVED`)

### 4.1 결정론적 게이트 재검증

| 검사 명령 | 결과 | 상세 |
| :--- | :---: | :--- |
| `make review-web` | **통과** | `lint-web` 0 issues (`gocyclo` 위반 해소), `contract-check-web` 통과, `go test -race ./internal/adapters/web/...` 통과, `contract-check-frontend` 통과 (25 Vue files, 121 symbols) |
| `go test -race ./internal/core/... ./internal/hub/session/... ./internal/hub/handoff/... ./internal/adapters/hook/... ./internal/adapters/web/...` | **통과** | 전 AG-11 대상 백엔드 패키지 레이스 테스트 통과 |
| `make lint-frontend` | **통과** | `vue-tsc --noEmit` + `eslint .` 오류 0건 |
| `make test-frontend` | **통과** | 16 test files, 131 tests passed |

### 4.2 1차 리뷰 결함 해소 확인

- **`[CRITICAL-1]` 해소**: `trust_policy.go`의 `Validate()`가 `validateAutoApproveRule()`로 분리되었고, `ag11_hitl_hotl_api_test.go`가 `t.Run` 서브테스트와 헬퍼(`doAG11ExpectJSON`, `doAG11ExpectStatus`)로 구조화되어 `make review-web` 통과.
- **`[HIGH-1]` 해소**:
  - `TestAG11_ManualScopeLockPreservedAcrossApproveSyncAndClose`가 `Approve` → `SyncSessionScope` → `CloseThread` 전 구간에서 수동 잠금 경로 보존을 직접 검증.
  - `hook/ag11_pause_scope_test.go`가 `out.Decision == "deny"`, `[SCOPE LOCK]` 문구, 최신 세션 이벤트의 `RuleName == "session-scope-lock"`을 엄격히 단언.
  - `ag11_hitl_hotl.test.ts`의 `SessionDetailPane` 테스트가 Pause/Resume·Mode 전환·Scope Lock(`..` 로컬 차단, 추가, 개별 삭제, 전체 해제)을 모두 검증.
- **`[HIGH-2]` 해소**:
  - Handoff: `RequireManualIfScopeLock` 분기(`task`/`fix`), `--to human` 오프라인 `Buffered=true` 및 `Inbox()` 노출/`human_ack_only` 비노출, `--to user` 별칭 정규화, `MaxAutoHops == 0` 기본값(6) 및 7번째 홉 차단, `ListThread` 에러 시 Fail-Closed(`pending_approval`) 검증 완료.
  - Core: `PathNormalizer` 정규화 매칭(워크스페이스 내부/외부), 빈/공백 `AllowedWritePaths` 경계, 모드 `write` 규칙(`DEV`의 `*_test.go`)과의 결합 검증 완료.
  - Web API: 5종 제어 변경(`pause`/`resume`/`mode`/`scope`/`trust_policy`) SSE `system_log` 브로드캐스트, `PUT /api/trust-policy` 7종 입력 오류(`400`), `PATCH /scope` 절대경로/상위경로 거부 및 `[]` 해제, `resume` 후 `BLOCKED` 미오탐, 타 워크스페이스·미존재 세션 전 4개 엔드포인트 `404` 격리 검증 완료.
- **`[HIGH-3]` 해소**: `PolicyCatalogPane`(동적 규칙 추가/삭제, `RequireManualIfScopeLock` 토글, `MaxAutoHops` `-1`→`1`/`999`→`100` 클램핑, `Strict HITL` 활성 시 하위 컨트롤 `disabled`, YAML 복원), `SessionDetailPane`, `usePolicyStore`/`useSessionStore` API reject 시 에러 상태·`savingTrustPolicy=false` 복구 검증 완료.
- **`[MEDIUM-1]` 해소**: `os.MkdirTemp("", "ag11-pty2-")` 표준화, `devPushedCh` 150ms 대기 검증으로 일시정지 세션 소켓 미수신 확인, `App.vue` Strict HITL OFF 정확한 페이로드(`toHaveBeenLastCalledWith`) 단언 완료.

### 4.3 테스트 모범 사례 최종 점검
- 억지 통과를 위한 에러 무시, 임의 폴백/하드코딩, 느슨한 단언 부재 확인.
- 정상 케이스와 예외·경계·격리·동시성(`-race`)·Fail-Closed 경로가 설계서(`doc/task/25_ag11_dynamic_hitl_hotl_control_plan.md` §4~§5) 기준으로 충분히 검증됨.
- **최종 판정**: **승인 (`APPROVED`)** — AG-11 Phase 3/4 완료 처리 가능.
