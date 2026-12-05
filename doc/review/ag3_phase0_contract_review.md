# [AG-3] Phase 0 Go↔TS 계약 및 계획서 보완본 리뷰

- **리뷰 대상**:
  - 계획서: `doc/task/18_ag3_frontend_toast_log_system_plan.md`
  - Go 계약: `internal/adapters/web/contract/middleware.go`, `service.go`, `schema/common.go`, `schema/event.go`, `schema/thread.go`
  - TS 계약: `web/src/contract/schema.ts`, `api.ts`, `logging.ts`, `store.ts`, `components.ts`
- **핸드오프 티켓**: `hnd-20261205-76ef1a2c` (`PLAN(ebf7cd6a) -> REVIEW(f2c68e7f)`)
- **리뷰 일자**: 2026-12-05
- **종합 판정**: **계약 파일 승인 (Pass) / 실행 워크플로·게이트 주의사항 2건 보완 권고**

---

## 1. 결정론적 검증 결과

| 검증 항목 | 명령어 | 결과 | 비고 |
| :--- | :--- | :--- | :--- |
| Go 계약 패키지 컴파일 | `go test -v ./internal/adapters/web/contract/...` | **PASS** | `contract`, `contract/schema` 컴파일 정상 |
| TS 디자인 토큰·Shadow 계약 검사 | `node web/scripts/contract-check.mjs` | **PASS** | 20개 Vue 파일, 89개 PLAN 계약 심볼 위반 0건 |
| TS 전체 타입체크 | `make contract-check-frontend` (`vue-tsc --noEmit`) | **FAIL (기존 테스트 픽스처 미갱신)** | `web/src/api/guardApi.test.ts:104`에서 신규 필수 필드 `ApproveMessageResponse.pushed` 누락 (`TS2741`) |

---

## 2. 이전 사전 리뷰 반영 및 Go↔TS 정합성 검증

### 2.1 사전 리뷰 7건 반영 확인
- **[High-1] 반영 완료**: `internal/adapters/web/contract/middleware.go`에 `MiddlewareSet.RequestID`, `WithRequestID`, `RequestIDFromContext`(nil-safe, unexported key struct)가 정의되었고, 계획서 Phase 1 경로도 `internal/middleware/`, `internal/api/`로 정정되었습니다.
- **[High-2] 반영 완료**: `web/src/contract/api.ts`에 `ApiErrorShape`(`requestId?`, `details?`) 및 `EventStreamHandlers.onSystemLog?`가 추가되었고, `status === 0` → `'NETWORK_ERROR'` 분류 규약이 확정되었습니다.
- **[Medium-1~3] 반영 완료**: 4절 `backend` 카테고리 필터 추가, `PublishSystemLog` 3개 지점 스팸·중복 억제 정책, `main.ts` DI 배선 순서 및 `attachToLogger` 멱등성 규칙이 계획서에 반영되었습니다.
- **[Low-1~2] 반영 완료**: `AllSSEEventTypes()` / `SSE_EVENT_TYPES` 대칭화, `AppShellProps`/`AppShellEmits` 계약화, `contract-check.mjs` 임의 대괄호(`[...]`) 금지 주의사항이 반영되었습니다.

### 2.2 Go ↔ TS 1:1 계약 정합성 매트릭스

| 계약 심볼 | Go (`internal/adapters/web/contract/schema/`) | TS (`web/src/contract/`) | 일치 여부 |
| :--- | :--- | :--- | :---: |
| `ErrorCode` / Enum 목록 | `common.go`: `AllErrorCodes()` (7종) | `schema.ts`: `ERROR_CODES` (동일 7종·순서) | ✅ |
| `ErrorDetail` | `code`, `message`, `request_id?`, `details?` | `code`, `message`, `request_id?`, `details?` | ✅ |
| `ApproveMessageResponse` | `message`, `session_id?`, `scope_locked`, `buffered`, `pushed`, `push_reason?` | `message`, `session_id?`, `scope_locked`, `buffered`, `pushed`, `push_reason?` | ✅ |
| `SSEEventType` / Enum 목록 | `event.go`: `AllSSEEventTypes()` (5종) | `schema.ts`: `SSE_EVENT_TYPES` (동일 5종·순서) | ✅ |
| `SystemLogLevel` | `debug`, `info`, `warning`, `error` | `'debug' \| 'info' \| 'warning' \| 'error'` | ✅ |
| `SystemLogCategory` | `handoff`, `session`, `sse`, `system` | `'handoff' \| 'session' \| 'sse' \| 'system'` | ✅ |
| `SystemLogEventData` | `level`, `category`, `code?`, `title`, `detail?`, `request_id?`, `meta?`, `timestamp` | `level`, `category`, `code?`, `title`, `detail?`, `request_id?`, `meta?`, `timestamp` | ✅ |

---

## 3. 테스트 영합 안티패턴 (Test-Appeasement) 점검

- **계약 약화 없음 (양호)**: `ApproveMessageResponse.pushed`는 Go 측에서 `omitempty` 없는 필수 `bool`이므로 TS에서도 필수 `pushed: boolean`으로 유지했습니다. 기존 테스트(`guardApi.test.ts:104`) 통과를 위해 `pushed?: boolean`으로 억지 완화하지 않은 점은 올바릅니다.
- **테스트 전용 백도어 없음 (양호)**: `AllErrorCodes()`, `AllSSEEventTypes()`는 Go↔TS SSOT 열거 정본이며 프로덕션 동작을 왜곡하거나 테스트 전용 분기를 만들지 않습니다.
- **적절한 Optional 경계 (양호)**: `StoreDependencies.logger?: FrontendLogger`와 `AppShellProps.logCount?`/`unreadAlertCount?`는 합리적인 선택적 의존성/기본값 설계입니다.

---

## 4. 발견된 운영·게이트 이슈 (Medium 2건, Low 1건)

### [Medium-1] `guardApi.test.ts:104` 타입 에러로 인해 Phase 2·3 DEV 게이트(`vue-tsc`)가 차단됨
- **근거**:
  - `web/tsconfig.json`(L21)이 `src/**/*.ts`를 포함하므로 `make lint-frontend`와 `make contract-check-frontend`의 `vue-tsc --noEmit`이 `src/api/guardApi.test.ts`를 함께 검사합니다.
  - Phase 0 계약 확정으로 `guardApi.test.ts:104`에서 `TS2741: Property 'pushed' is missing` 에러가 발생합니다.
  - `guard-policy.yaml`상 `DEV` 모드는 `*.test.ts` 수정이 금지되므로, 이 상태 그대로 Phase 2·3을 `DEV`에 위임하면 `DEV`가 `make lint-frontend` / `make contract-check-frontend` 게이트를 통과할 수 없습니다.
- **권고 조치**:
  - 계약(`pushed: boolean`)은 **절대 완화하지 말고** 유지하되, Phase 1~3 DEV 착수 전(또는 병렬로) `TEST` 모드에 기존 테스트 픽스처(`web/src/api/guardApi.test.ts:104`의 `pushed: true` 추가 등) 선행 정합성 갱신을 위임하거나, Phase 2~3 DEV 게이트 시 해당 기존 테스트 1건의 기지 오류를 예외로 인지하고 Phase 4 TEST에서 일괄 정리하도록 핸드오프에 명시하십시오. (전자인 **TEST 선행 픽스처 동기화**가 DEV 게이트를 깨끗하게 유지하는 가장 깔끔한 방법입니다.)

### [Medium-2] `guard-policy.yaml` 모드별 명령 차단 규칙과 계획서 완료 게이트 불일치
- **근거**:
  - `guard-policy.yaml`의 `guard-plan-test-command-exec`(PLAN) 및 `guard-test-command-exec`(DEV) 규칙은 `make contract-check-web*` 실행을 명시적으로 차단합니다.
  - 그러나 계획서 Phase 0(PLAN, L366)과 Phase 1(DEV, L375) 완료 게이트에 `make contract-check-web`이 포함되어 있습니다.
- **권고 조치**:
  - Phase 0(PLAN) 게이트: `node web/scripts/contract-check.mjs` + `REVIEW` 위임으로 계약 검증 (`make contract-check-web`은 `TEST`/`REVIEW` 모드에서 수행).
  - Phase 1(DEV) 게이트: `make gate-fast`, `go build ./cmd/guard-web`만 명시하고 `make contract-check-web`은 Phase 4(`TEST`) / Phase 5(`REVIEW`) 게이트로 이동하십시오.

### [Low-1] 계획서 Phase 4 잔여 오기 (`httpapi 테스트`)
- **위치**: `doc/task/18_ag3_frontend_toast_log_system_plan.md` L407
- **내용**: `httpapi 테스트`가 남아 있습니다. 실제 패키지인 `middleware_test.go`, `api` 테스트로 정정하십시오.

---

## 5. 결론 및 권고 다음 단계

- **Phase 0 Go↔TS 계약 파일 자체는 결함 없이 승인(Pass)** 합니다.
- 계획서의 게이트 문구([Medium-2], [Low-1])만 가볍게 정리한 뒤, **Phase 1(`DEV`) 백엔드 구현**을 즉시 착수할 수 있습니다.
- 프론트엔드 Phase 2·3(`DEV`) 착수 전에는 [Medium-1]에 따라 `TEST` 모드에서 `web/src/api/guardApi.test.ts:104` 픽스처를 `pushed: true`로 선행 갱신하면 DEV의 `make lint-frontend` / `make contract-check-frontend` 게이트가 막힘없이 통과합니다.
