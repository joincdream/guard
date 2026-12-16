# 핸드오프 반려(Reject) 시 발신 세션 실시간 Wakeup Push 최종 리뷰 리포트 (Phase 4)

- **스레드 ID**: `hnd-20261216-48a38e80`
- **대상 핸드오프**: `hnd-20261216-e929519a` (`TEST(0189599b)` → `REVIEW(e4c6054b)`)
- **검토 완료 일시**: 2026-12-16
- **기준 문서**: `doc/task/23_handoff_reject_wakeup_plan.md`, `doc/okf/contracts-and-design.md`, `.agents/rules/guard-review.md`
- **최종 판정**: **최종 승인 (`FINAL APPROVED` — 심각도별 결함 0건 · 전체 계약·정적·레이스·프론트엔드 게이트 통과)**

---

## 1. 결정론적 품질 게이트 검증 결과

| 검증 항목 | 실행 명령 | 결과 | 비고 |
| :--- | :--- | :---: | :--- |
| **Go 정적 분석 (`vet`)** | `make vet` (`go vet ./...`) | **PASS** | 경고·오류 0건 |
| **Web 엄격 정적 린트** | `make lint-web` | **PASS** | `0 issues` (`errcheck`, `nilerr`, `depguard`, `gosec`, `unused` 등) |
| **Web 백엔드 계약 락** | `make contract-check-web` | **PASS** | `-tags=contract_lock` + AST 비계약 Exported 심볼·그림자 DTO·하드코딩 검사 통과 |
| **변경 파일 포맷 (`gofmt`)** | `gofmt -l <변경 Go 파일 16개>` | **PASS** | 본 태스크 변경 파일 포맷 위반 0건 |
| **Go `-race` 단위·통합·계약** | `go test -race ./internal/hub/handoff ./cmd/guard ./internal/adapters/tui ./internal/adapters/web/...` | **PASS** | 반려 Wakeup Push, CLI, TUI, Web API/SSE 계약 테스트 전량 통과, 데이터 레이스 0건 |
| **Frontend 타입 · ESLint** | `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint .` 오류 0건 |
| **Frontend 계약 · 디자인 토큰** | `make contract-check-frontend` | **PASS** | 25개 Vue 파일, 112개 PLAN 계약 심볼 검증 통과, 토큰 위반 0건 |
| **Frontend 단위·통합 테스트** | `npm --prefix web test -- --run src/stores/stores.test.ts src/api/guardApi.test.ts src/App.test.ts` | **PASS** | 3개 파일 / 36개 테스트 전량 통과 |
| **바이너리 컴파일 확인** | `go build ./cmd/guard ./cmd/guard-web` | **PASS** | CLI 및 Web 바이너리 정상 빌드 |

---

## 2. 의미론적 코드 리뷰 (`git diff` ↔ 설계서 대조)

### 2.1 계약 정합성 (Contract-First)
- **Hub 계약** (`internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go`): `RejectResult{Item, SessionID, Pushed}` 및 `Coordinator.Reject` 시그니처가 설계서 §3.1과 정확히 일치함.
- **Web 백엔드 계약** (`internal/adapters/web/contract/schema/thread.go`, `storage.go`, `service.go`): `RejectMessageResponse{Message, SessionID, Pushed, PushReason}` 및 `HandoffRepository.Reject` / `ThreadService.RejectMessage` 시그니처가 설계서 §3.3과 일치함.
- **Web 프론트엔드 계약** (`web/src/contract/schema.ts`, `api.ts`, `store.ts`): `RejectMessageResponse` 인터페이스 및 `ApiClient.rejectMessage` / `ThreadStoreContract.rejectMessage`가 백엔드 JSON 스키마와 1:1 정합함.

### 2.2 에러 처리 및 임의 폴백(Silent Fallback) 점검
- **저장소·보드 에러 전파**: `coordinator.Reject`는 ID 검증 실패(`ErrInvalidItem`), DB 상태 전이 실패(`c.store.Transition`), 보드 기록 실패(`c.board.Append`) 시 에러를 즉시 반환하며 임의로 무시하지 않음.
- **입력 검증 래핑**: `threadService.RejectMessage`는 빈 ID 및 `req.Validate()` 실패를 `contract.ErrInvalidInput`(HTTP 400)으로 정확히 래핑함.
- **명시적 Best-Effort 경계 준수**: 설계서 §1.2(4) 및 §4에 명시된 대로 DB·보드 반영 이후의 PTY 소켓 Wakeup Push만 비차단 Best-Effort로 동작하며, 미전달 사유를 `deriveRejectPushReason` (`no_active_session` / `socket_unavailable_or_failed`) 및 SSE `system_log`(`SystemLogInfo`)로 투명하게 노출함.

### 2.3 보안 · 격리 · 동시성 불변식 점검
- **Cross-Workspace 격리 (AG-7)**: `resolveSenderSession`에서 `From.SessionID`가 타 워크스페이스 세션일 경우 `crossWorkspaceSender = true`로 마킹하여 타 워크스페이스 세션 Push뿐만 아니라 동일 워크스페이스 `From.Mode` 폴백까지 완전히 차단함 (`TestReject_CrossWorkspaceSenderBlocked` 검증 완료).
- **발신 세션 종료 시 복구 폴백**: 동일 워크스페이스 소속 `From.SessionID`의 PID가 종료된 경우에만 동일 워크스페이스의 활성 `From.Mode` 세션(`ModeAll`, `"user"` 제외)으로 안전하게 폴백함 (`TestReject_FallbackToActiveFromModeWhenSenderExited` 검증 완료).
- **Unix 소켓 검증 및 타임아웃**: 기존 `resolveLiveControlSocket` / `validateControlSocketPath`(`os.Lstat` 소켓 타입 검증, 심볼릭 링크 해석 후 세션 디렉토리 내부 경로 강제), `pushSocketTimeout`(2초), `pushMaxPayloadSize`(64KB)를 재사용하여 Path Traversal 및 블로킹을 방지함.
- **터미널 제어문자 인젝션 방지**: `buildRejectPrompt`에서 `sanitizeDirectiveInline`(제어문자 공백 치환 + `"` → `'` 치환)과 `truncateRunes(..., 200)`, 최종 `sanitizeTerminalPrompt`를 이중 적용하여 ANSI/개행 인젝션 및 따옴표 탈출을 차단함 (`TestReject_SanitizeControlCharsAndTruncateReason` 검증 완료).
- **Inbox / Scope Lock 무영향**: 반려 티켓은 `.inbox` 파일에 기록되지 않으며 `StatusRejected` 상태를 유지하므로 v3 3-state 인박스 및 세션 스코프 락에 영향을 주지 않음 (`TestReject_PushToSenderSessionAndActivityWorking` 검증 완료).

### 2.4 CLI · TUI · Web UX 대칭성
- **CLI (`cmd/guard/handoff.go`)**: `guard handoff reject`의 3분류 결과 메시지(`[Pushed]` / `push unavailable` / 기본) 및 `guard handoff show`의 `Reject:  <reason>` 출력이 `Approve`와 대칭으로 구현되고 `TestCLI_RejectAndShowOutput`으로 검증됨.
- **TUI (`internal/adapters/tui/update.go`)**: `m.coord.Reject` 새 반환 시그니처와 정상 호환됨.
- **Web Frontend (`web/src/App.vue`, `useThreadStore.ts`, `guardApi.ts`)**: `handleSubmitReject`에서 `res.pushed` 여부에 따라 `success` / `info` 토스트를 분기하고 스레드 상태를 즉시 갱신함.

---

## 3. 발견된 결함

- **Critical / High / Medium / Low**: **0건**

> **참고 (기존 무관 사항)**: 전체 저장소 `gofmt -l .` 실행 시 본 태스크 이전 커밋(AG-9 `ApproveComment` 추가분)에서 기인한 구조체 필드 정렬 차이 3건(`internal/hub/handoff/model.go`, `internal/adapters/web/contract/schema/thread.go`, `internal/hub/handoff/template_renderer.go`)이 존재하므로, 추후 `PLAN`/`DEV` 정리 시 `make fmt` 1회 실행을 권장합니다.

---

## 4. 운영자 후속 조치 안내

1. **로컬 CLI 바이너리 승격 설치** (운영자 직접 실행):
   ```bash
   ALLOW_INSTALL=1 make install
   ```
2. **웹 서버 바이너리 재빌드 (필요 시)**:
   ```bash
   make build-web-full
   ```
3. **핸드오프 스레드 종료** (운영자 전용 명령 또는 `guard-web` UI에서 종료):
   ```bash
   guard handoff close hnd-20261216-48a38e80
   ```
