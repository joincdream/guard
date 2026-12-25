---
ticket: AG-24
thread: hnd-20261225-b9d9ceec
review_target: test
verdict: CHANGES_REQUESTED
p0: 0
p1: 4
p2: 2
gates: Frontend 3/3 PASS (typecheck·eslint·contract-check·vitest 312/312) · Web Go vet/race PASS · review-web pre-existing AG-23 Go debt
date: 2026-12-25
tags: [guard, hotl-review, AG-24]
---

# [AG-24] HOTL 리뷰 리포트 (TEST)

> [!danger] 판정: CHANGES REQUESTED (P0: 0 · P1: 4 · P2: 2)
> **게이트**: 프론트엔드 3/3 PASS (312/312) · Go web `vet`/`-race` PASS (`lint-web`/`contract-check-web`은 AG-23 사전 부채) · **범위 준수**: 일치 (Go 파일 미수정, `web/dist` ↔ `internal/adapters/web/dist` 동기화 확인) · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- 프로덕션 코드(`AppShell`, `TerminalDrawer`, `StageInspector`, `SessionListPane`, `SessionDetailPane`, `SidebarPane`, `App.vue`, `contract/components.ts`)는 설계서(`1-A / 2-1 / 3-1`)·디자인 토큰 계약·DEF-1~6 수정을 억지 우회나 에러 삼킴 없이 정합성 있게 충족하며, 레거시 테스트 동기화도 정당합니다.
- 다만 신규 `ag24_pty_terminal_unification.test.ts`에서 운영자 지시(테스트 모범 사례 및 예외/경계 케이스 검증) 기준으로 **조건부 단언(침묵 통과 위험), 공허 단언(주석과 불일치), 범위 미한정 단언(3칩 상한 회귀 미탐지), 미사용 `ResizeObserver` 목/경계 미검증** 4건의 P1 테스트 결함이 발견되어 `TEST` 보완을 요청합니다.

## 2. 운영자 판단 필요 (`P0 · P1`)

> [!danger] P1-1: DEF-4 회귀 테스트의 조건부 단언(`if (sessionDetailBtn)`)으로 침묵 통과 위험
> - **현황**: 풀스크린(`fixed inset-0`)에서 `세션 상세` 클릭 시 화면 가림 해제를 검증하는 핵심 회귀 테스트가 `if (sessionDetailBtn)` 분기 안에 모든 단언을 감싸고 있어, 버튼이 누락·숨김 회귀해도 단언을 건너뛰고 PASS 처리됩니다.
> - **관련 코드**: [ag24_pty_terminal_unification.test.ts:1067-1081 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:1067)
> - **선택지**:
>   - **A안 (권장)**: `expect(sessionDetailBtn).toBeDefined()`를 무조건 단언한 뒤 `if` 분기를 제거하여 회귀 시 즉시 FAIL되도록 고정합니다.
>   - **B안**: 현행 유지 (버튼 누락 회귀를 감지 못하므로 비권장).
>
> > [!example]- 코드 미리보기: `ag24_pty_terminal_unification.test.ts` (L1067-L1082)
> > ```ts
> >     // Click '세션 상세' inside TerminalDrawer (if present)
> >     const sessionDetailBtn = drawerRegion()
> >       .findAll('button')
> >       .find((b) => b.text().includes('세션 상세') || (b.attributes('title') ?? '').includes('세션 상세'));
> >     if (sessionDetailBtn) {
> >       await sessionDetailBtn.trigger('click');
> >       await flushPromises();
> >       // Main navigated to SessionDetailPane
> >       expect(wrapper.find('main').text()).toContain('실시간 세션 제어');
> >       // Fullscreen overlay MUST NOT remain fixed inset-0 blocking SessionDetailPane!
> >       const stillBlocking = drawerRegion().exists() && drawerRegion().classes().includes('fixed');
> >       expect(
> >         stillBlocking,
> >         'DEFECT: Clicking 세션 상세 in full-screen TerminalDrawer left fixed inset-0 overlay covering SessionDetailPane!',
> >       ).toBe(false);
> >     }
> > ```

> [!danger] P1-2: SSE 세션 소멸 경계 테스트의 공허 단언(`aside.exists()`)
> - **현황**: 도킹 중인 세션이 SSE `sessions` 목록에서 사라지는 경계 테스트가 주석과 달리 `expect(wrapper.find('aside').exists()).toBe(true)`만 검증해, 사이드바 버튼 0건·드로어 폴백 ID 칩 표시·`세션 상세` 버튼 숨김(`activeSession === null`)을 전혀 검증하지 못합니다.
> - **관련 코드**: [ag24_pty_terminal_unification.test.ts:1087-1122 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:1087)
> - **선택지**:
>   - **A안 (권장)**: 사이드바 터미널 버튼 0건, 드로어 영역 유지 및 세션 ID 폴백 칩(`dev-app-`) 렌더링, `세션 상세` 버튼 미노출을 명시적으로 단언합니다.
>   - **B안**: 현행 유지 (실제 상태 전이 회귀 미탐지).
>
> > [!example]- 코드 미리보기: `ag24_pty_terminal_unification.test.ts` (L1110-L1122)
> > ```ts
> >     // Backend now returns 0 active sessions
> >     (api.listSessions as ReturnType<typeof vi.fn>).mockResolvedValue({ sessions: [] });
> >     holder.handlers?.onSessionsUpdated?.({
> >       active_sessions: 0,
> >       blocked_session_ids: [],
> >       working_session_ids: [],
> >       timestamp: '2026-12-25T02:10:00Z',
> >     });
> >     await flushPromises();
> >
> >     // Must not throw and sidebar has 0 session terminal buttons
> >     expect(wrapper.find('aside').exists()).toBe(true);
> >     wrapper.unmount();
> > ```

> [!danger] P1-3: `StageInspector` 컴팩트 바 최대 3칩 상한이 전체 `wrapper.text()` 검증에 가려져 회귀 미탐지
> - **현황**: `StageInspector` 우측 진행 패널(`progressRecentEvents`)이 최근 5건을 표시하므로, 전체 `wrapper.text()`에서 `oldest_1.ts`만 부재를 확인하면 컴팩트 상태 바(`recentToolCalls`)가 3건→5건으로 회귀해도 테스트가 통과합니다. 또한 `events: []` 경계에서 `"최근 도구"` 라벨 미노출도 검증되지 않았습니다.
> - **관련 코드**: [ag24_pty_terminal_unification.test.ts:658-667 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:658)
> - **선택지**:
>   - **A안 (권장)**: `wrapper.find('[aria-label="활성 세션 상태 바"]')`로 범위를 한정해 `recent_6.ts`·`recent_5_denied.ts`·`recent_4.ts` 포함 및 `oldest_3.ts` 제외를 단언하고, `events: []`일 때 `"최근 도구"` 영역 미렌더링 경계를 추가합니다.
>   - **B안**: 현행 유지 (3칩 상한 회귀 미탐지).
>
> > [!example]- 코드 미리보기: `ag24_pty_terminal_unification.test.ts` (L658-L667)
> > ```ts
> >     // 2. Compact status bar shows activity, tool, latest 3 events ONLY (oldest_1..3 excluded from compact bar!)
> >     expect(text).toContain('WORKING');
> >     expect(text).toContain('edit_file');
> >     expect(text).toContain('recent_6.ts');
> >     expect(text).toContain('recent_5_denied.ts');
> >     expect(text).toContain('recent_4.ts');
> >     expect(text).not.toContain('oldest_1.ts');
> > ```

> [!danger] P1-4: Split Dock `ResizeObserver` 동기화 경계(`fitToWeb` on/off) 및 정확히 16,384/16,385B 경계 미검증
> - **현황**: 설계서 §3.1이 명시한 `ResizeObserver` 기반 `FitAddon.fit()`·`resize` 프레임 동기화를 검증하기 위해 `MockResizeObserver`와 `resizeObservers` 배열을 선언해 두고도 테스트 본문에서 단 한 번도 `trigger()`하지 않았습니다. (`fitToWeb=false`에서 리사이즈 프레임 미전송, `fitToWeb=true`에서 전송 경계 모두 미검증.) 아울러 DEF-5 청킹의 정확한 off-by-one 경계(`16384B` 1프레임 vs `16385B` 2프레임, 4바이트 이모지의 16384B 경계 걸침)도 함께 보강이 필요합니다.
> - **관련 코드**: [ag24_pty_terminal_unification.test.ts:185-202 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/web/src/components/ag24_pty_terminal_unification.test.ts:185)
> - **선택지**:
>   - **A안 (권장)**: `resizeObservers[i].trigger()`로 `fitToWeb=false`(미전송) → `fitToWeb=true`(전송) 경계를 검증하고, `16384B`(1프레임)·`16385B`(2프레임)·`'a'.repeat(16381) + '🚀'`(4바이트 경계 걸침) 단언을 추가합니다.
>   - **B안**: 미사용 `resizeObservers` 제거 후 프리셋 전환 검증만 유지 (설계서 §3.1 리사이즈 경계 누락).
>
> > [!example]- 코드 미리보기: `ag24_pty_terminal_unification.test.ts` (L185-L202)
> > ```ts
> > const resizeObservers: MockResizeObserver[] = [];
> >
> > class MockResizeObserver {
> >   private cb: ResizeObserverCallback;
> >   disconnected = false;
> >   constructor(cb: ResizeObserverCallback) {
> >     this.cb = cb;
> >     resizeObservers.push(this);
> >   }
> >   observe() {}
> >   unobserve() {}
> >   disconnect() {
> >     this.disconnected = true;
> >   }
> >   trigger() {
> >     this.cb([], this as unknown as ResizeObserver);
> >   }
> > }
> > ```

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경됨 (정상) | `web/src/contract/components.ts` Stage 0 계약 준수, 40 Vue 파일·202 심볼 통과, 백엔드·스토어 하위 호환 유지 |
| 보안 / 격리 / 정책 | 통과 | 관전 모드 기본 잠금(`open`/`sessionId`/`vaultId` 전환 시 초기화), XSS 이스케이프, DENY 강등 유지, 디자인 토큰 위반 0건 |
| 테스트 품질 / 경계 커버리지 | 주의 | 레거시 테스트 약화·에러 삼킴·억지 하드코딩은 없으나, 신규 `ag24` 테스트 내 조건부 단언·공허 단언·범위 미한정·`ResizeObserver` 미호출 4건 보완 필요 |

## 4. 검증 게이트 요약
`go vet ./internal/adapters/web/... ./cmd/guard-web/...` PASS · `go test -race -count=1 ./internal/adapters/web/... ./cmd/guard-web/...` PASS · `make contract-check-frontend` PASS (40 Vue files, 202 PLAN symbols) · `make lint-frontend` PASS (0 errors/warnings) · `make test-frontend` PASS (33/33 files, 312/312 tests) · `diff -rq web/dist internal/adapters/web/dist` 일치. *(사전 존재 AG-23 Go 부채로 `make lint-web` 70건·`make contract-check-web` 13건 실패)*

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 이미 열린 세션의 사이드바 `[터미널]` 아이콘(`aria-pressed="true"`) 재클릭 시 무동작 (비차단)
> - 설계서 §2.1은 "이미 같은 세션이 열려 있을 때 사이드바/헤더에서 다시 클릭하면 포커스 또는 닫기 토글이 예측 가능하게 동작"을 기술하지만, 현재 `App.vue`의 `handleOpenTerminal`은 동일 `sessionId` 재클릭 시 닫기 토글도 xterm 포커스도 수행하지 않는 no-op입니다. 후속 UX 개선 시 사이드바 토글 닫기 또는 포커스 명시 구현을 권장합니다.
> - 관련 코드: [App.vue:120-127 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/web/src/App.vue:120)

> [!info]- P2-2: `make review-web`의 AG-23 Go 백엔드 사전 부채 (`lint-web` 70건, `contract-check-web` 13건) (비차단)
> - AG-24에서 수정된 Go 파일은 0건이며, 실패 항목은 모두 선행 AG-23 커밋(`edecf4b`)의 `internal/adapters/web/internal/api/session_handler.go`, `ag23_live_terminal_api_test.go`, `ag23_websocket_middleware_test.go`에서 발생한 사전 부채입니다. 별도 정리 티켓으로 해소 권장합니다.
> - 관련 코드: [session_handler.go:346 (IDE 열기)](vscode://file/mnt/data/mytask/kms/guard/internal/adapters/web/internal/api/session_handler.go:346)

> [!note]- 세부 검증 실행 로그
> - `git diff --name-only -- cmd/ internal/core/ internal/hub/ internal/adapters/hook/ internal/adapters/launcher/ internal/adapters/tui/ internal/adapters/web/internal/ internal/adapters/web/contract/ internal/adapters/web/*.go` → 출력 없음 (Go 미수정 확인)
> - `diff -rq web/dist internal/adapters/web/dist` → 차이 없음 (`guard-web` 12:19:45 최신 빌드)
> - `go vet ./internal/adapters/web/... ./cmd/guard-web/...` → PASS
> - `go test -race -count=1 ./internal/adapters/web/... ./cmd/guard-web/...` → PASS (`web` 6.771s, `middleware` 1.031s, `service` 1.751s, `storage` 1.772s)
> - `make contract-check-frontend` → PASS (`40 Vue files, 202 PLAN contract symbols verified`)
> - `make lint-frontend` → PASS (`vue-tsc --noEmit` + `eslint .` 0 errors)
> - `make test-frontend` → PASS (`33 passed (33)`, `312 passed (312)`)
> - `make review-web` → `lint-web` 70건(`ag23_live_terminal_api_test.go`, `session_handler.go`, `ag23_websocket_middleware_test.go`), `contract-check-web` 13건(`session_handler.go` shadow DTO) 사전 존재 부채 확인

## 6. 다음 액션
- `TEST`에 `--type fix` 핸드오프 발행: `web/src/components/ag24_pty_terminal_unification.test.ts` 내 P1 4건(조건부 단언 제거, SSE 세션 소멸 상태 단언 보강, 컴팩트 바 3칩 상한 범위 한정 + 0건 경계, `ResizeObserver` `fitToWeb` on/off 및 16384/16385B 경계 검증) 보완 후 재회신 요청.
