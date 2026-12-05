# [AG-3] Phase 1~3 백엔드 표준화 및 프론트엔드 중앙 로그·토스트 시스템 최종 리뷰

- **리뷰 대상**: `internal/adapters/web/internal/**`, `web/src/logging/**`, `web/src/api/**`, `web/src/stores/**`, `web/src/components/**`, `web/src/App.vue`, `web/src/main.ts`
- **설계 기준**: `doc/task/18_ag3_frontend_toast_log_system_plan.md`
- **핸드오프 티켓**: `hnd-20261205-a91e5d89`, `hnd-20261205-ab4d68dd` (`DEV -> REVIEW`), `hnd-20261205-0abf1237` (`TEST -> REVIEW`), `hnd-20261205-79083692` (`PLAN -> REVIEW`)
- **리뷰 일자**: 2026-12-05
- **종합 판정**: **최종 승인 (FINAL PASS — Phase 0~5 전 영역 결함 0건, `make review-web` · `make test-frontend` 전원 통과)**

---

## 1. 결정론적 검증 결과 (Phase 5 최종 게이트)

| 검증 항목 | 명령어 | 결과 | 비고 |
| :--- | :--- | :--- | :--- |
| Web 전체 결정론적 리뷰 | `make review-web` | **PASS** | `go vet` · `lint-web` (**0 issues**) · `contract-check-web` · `go test -race` · `contract-check-frontend` 전원 통과 |
| Go AST 계약·생성자 락 | `make contract-check-web` | **PASS** | 전 패키지(`web`, `middleware`, `service`, `storage`) 통과 |
| Go 백엔드·계약 동기화 테스트 | `go test -race -count=1 ./internal/adapters/web/... ./cmd/guard-web/...` | **PASS** | `-race` 하에 전 테스트 통과 (`contract_sync_test.go` 포함) |
| Frontend 타입·토큰·Shadow 계약 | `make contract-check-frontend` (`vue-tsc` + `contract-check.mjs`) | **PASS** | TS 에러 0건, 22개 Vue 파일, 89개 PLAN 계약 심볼 위반 0건 |
| Frontend 단위·통합 테스트 | `make test-frontend` (`vitest --run`) | **PASS** | **9개 테스트 파일, 59개 테스트 전원 통과** |
| Frontend ESLint | `cd web && npm run lint` | **PASS** | 경고/오류 0건 |

> 참고: `make gate-fast` 내 `go fmt` 및 `go vet ./...`는 모두 통과했으나, 저장소 전체 `golangci-lint run ./...`는 AG-3 범위 외 기존 코드(`cmd/`, `internal/hub/setup/`, `internal/adapters/tui/`, `web/node_modules/`)의 기존 이슈가 존재합니다. AG-3 변경 범위(`internal/adapters/web/...`, `web/src/...`)의 린트·계약·테스트 이슈는 **0건**입니다.

---

## 2. 의미론적 코드 리뷰 결과

### 2.1 백엔드 (`internal/adapters/web/internal/`) — 결함 없음 (Pass)
- **`X-Request-Id` 미들웨어 및 전 계층 전파**:
  - `middleware/request_id.go`: `^[A-Za-z0-9._-]{1,64}$` 정규식 검증으로 헤더·로그 인젝션을 차단하고, 미수신/불일치 시 `crypto/rand` 기반 `req-<16hex>` 생성 후 응답 헤더 및 `contract.WithRequestID` 주입이 정확합니다.
  - `api/router.go`: 최외곽 체인 `RequestID -> Recover -> Logging -> OriginCheck` 순서가 정확히 적용되었습니다.
  - `api/response.go`, `middleware/logging.go`, `origin.go`, `recover.go`: 모든 REST 에러(4xx/5xx)와 미들웨어 에러(403 Origin, 500 Panic)에 `ErrorDetail.RequestID`가 일관되게 채워집니다.
- **승인 Push 진단 (`handoff_repo.go`, `thread_service.go`)**:
  - Hub `ApproveResult` 비변경 원칙을 준수하고 `derivePushReason`으로 4개 상태(`""`, `"offline_buffered"`, `"no_active_session"`, `"socket_unavailable_or_failed"`)를 결정론적으로 파생합니다.
  - `!Pushed && !Buffered` 폴백 시 화이트리스트 메타(`message_id`, `push_reason`, 선택적 `session_id`)만 담아 `PublishSystemLog(info, handoff)`를 호출합니다.
- **동시성·스팸 억제 (`event_broker.go`, `session_service.go`)**:
  - `event_broker.go`: `pollMu` 보호 하에 `pollErrorCooldown = 30s`로 동일 폴링 오류 폭주를 억제하고, 정상 복구 시 `delete(b.pollErrState, source)`로 상태를 초기화합니다.
  - `session_service.go`: `warnMu` 락을 `PublishSystemLog` 호출 전에 해제하여 브로드캐스트 중 데드락 위험이 없으며, 정렬된 경고 다이제스트로 워크스페이스당 중복 발행을 억제합니다.

### 2.2 프론트엔드 (`web/src/`) — 보완 완료 (Pass)

#### [Medium-1] `useLogStore.ts` `detach()` 호출 시 활성 Toast 타이머 미정리 → **해결 완료 (`hnd-20261205-ab4d68dd`)**
- **위치**: `web/src/stores/useLogStore.ts` (L157-168)
- **검증**: `detach()` 내부(L164)에 `clearAllToastTimers()`가 추가되어 분리/재연결 시 잔여 `setTimeout` 누수가 차단됨을 확인했습니다.

#### [Low-1] `EventLogDrawer.vue` 필터 버튼 접근성(`aria-pressed`) 보강 → **해결 완료 (`hnd-20261205-ab4d68dd`)**
- **위치**: `web/src/components/ui/EventLogDrawer.vue` (L123, L142)
- **검증**: 레벨·카테고리 필터 버튼에 `:aria-pressed="levelFilter === item.value"` / `:aria-pressed="categoryFilter === item.value"`가 반영되었으며 `contract-check.mjs` 및 `eslint` 모두 통과했습니다.

#### [Low-2] `request_id` 표시 위치 확인 (정보성)
- **위치**: `web/src/components/ui/EventLogDrawer.vue` (L203-211) vs `web/src/components/ui/ToastContainer.vue`
- **내용**: `EventLogDrawer.vue`에서는 `request_id`가 전용 배지로 명확히 노출되며, `ToastContainer.vue`는 간결한 제목/상세만 표시합니다(설계서 1.1절 다이어그램과 일치). Phase 4 UI 테스트 작성 시 `request_id` 노출 검증 대상은 `EventLogDrawer`임을 기준으로 작성하면 됩니다.

---

## 3. 잘 구현된 항목
- **순수 TS 코어 분리**: `web/src/logging/` 하위 4개 파일(`logger.ts`, `errorMapper.ts`, `consoleSink.ts`, `toastPolicy.ts`)이 Vue/Pinia 의존성 없이 순수 TS로 구현되었고 Sink 예외 격리가 안전합니다.
- **중복 토스트 차단**: `httpClient.ts`는 `category: 'api'`, `toast: false`로 로그만 기록하고, `App.vue`가 `dedupeKey: api:${requestId}`로 사용자 대면 토스트를 일원화했습니다.
- **부트스트랩 DI 순서**: `web/src/main.ts`에서 단일 `logger` 생성 → 개발환경 `consoleSink` 등록 → `createGuardApi({ logger })` → `setStoreDependencies` → `app.use(pinia)` 직후 `useLogStore(pinia).attachToLogger(logger)` → `app.mount('#app')` 순서가 설계서와 정확히 일치합니다.
- **디자인 토큰 100% 준수**: `ToastContainer.vue`, `EventLogDrawer.vue`, `AppShell.vue` 모두 `tokens.css` 시맨틱 토큰과 표준 Tailwind 유틸리티만 사용하여 `contract-check.mjs` 위반 0건을 달성했습니다.

---

## 4. Phase 4 (`TEST`) 및 Phase 5 (`REVIEW`) 최종 결론

- **Phase 0 (`PLAN`)**: Go↔TS 계약 1:1 정합 및 `event.go` `revive` 주석 보완 완료 (**PASS**).
- **Phase 1~3 (`DEV`)**: 백엔드 표준화 및 프론트엔드 중앙 로그·토스트 시스템 구현·리뷰 보완 완료 (**PASS**).
- **Phase 4 (`TEST`)**: 기존 테스트 2건 복구 및 예외·엣지 케이스 6건 포함 전 시나리오(Go `-race` + Frontend 59개 테스트) 통과 (**PASS**).
- **Phase 5 (`REVIEW`)**: `make review-web`, `make test-frontend` 전원 통과 확인. **`[AG-3]` 최종 승인 (FINAL PASS)**.
