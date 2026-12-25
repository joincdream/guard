# PTY 화면 출력 정책 및 웹 터미널 UI/UX 단일화 설계서

- **작업 주제**: `[Guard Web] PTY 화면 목적 재정의 및 단일 실시간 터미널(Split Dock) UI/UX 통합`
- **작성일**: 2026-12-25
- **작성 모드**: `PLAN`
- **선행 설계**:
  - [`doc/task/30_ag22_stage_io_and_live_output_plan.md`](./30_ag22_stage_io_and_live_output_plan.md)
  - [`doc/task/37_ag23_live_web_terminal_plan.md`](./37_ag23_live_web_terminal_plan.md)

---

## 1. 배경 및 확정된 출력 정책

`AG-22`(1차원 ANSI 제거 텍스트 스냅샷 + 인라인 빠른 프롬프트) 위에 `AG-23`(`xterm.js` 실시간 오버레이 드로어)이 정리 없이 중첩되면서, 같은 세션의 PTY 출력·입력 정책·진입점이 화면마다 불일치하는 문제가 발생했습니다.

사용자 입장에서 `guard-web`(HOTL 관제 타워)의 PTY 화면 목적을 재정의하고, 아래 **3대 단일 정책**으로 UI/UX를 통합합니다.

### 1.1 사용자 목적별 역할 분리

| 사용자 질문 | 목적 | 담당 UI (단일 정본) | PTY 필요 여부 |
| :--- | :--- | :--- | :---: |
| *"살아서 정상 진행 중인가?"* | **평시 상태 확인** | 구조화된 세션 상태 바 (`WORKING/IDLE/PAUSED`, `current_tool`, 경과 시간, 최근 도구 호출 1~3건) | 불필요 |
| *"왜 막혔고 화면에 뭐가 떠 있나?"* | **상황 진단 (관전)** | **단일 실시간 터미널 (`xterm.js`, 기본 `관전 모드`)** | **필수** |
| *"창 전환 없이 바로 응답/중단하자"* | **예외 개입 (제어)** | **단일 실시간 터미널 (`xterm.js`, `직접 제어` 토글 + `Ctrl+C`)** | **필수** |

### 1.2 확정된 3대 UI/UX 원칙 (권장안 `1-A / 2-1 / 3-1`)

1. **단일 렌더링 (`1-A`)**: PTY 원본 출력은 `xterm.js`로만 제공합니다. TUI 화면이 깨지는 인라인 텍스트 스냅샷(`마지막/최근 터미널 출력 (PTY 링버퍼)`) UI와 불필요한 `/output` 자동 폴링을 제거합니다.
2. **레이아웃 분할 도킹 (`2-1`)**: 터미널은 본문을 덮는 `fixed` 오버레이가 아니라, **`AppShell` 메인 영역 하단에 도킹되는 Split Dock**으로 배치합니다. 스레드 I/O·승인 카드와 터미널을 가림 없이 병행할 수 있으며, `전체` 프리셋 선택 시에만 전체 화면으로 확장합니다.
3. **단일 개입 경로 (`3-1`)**: 실시간 에이전트 입력·개입은 터미널의 **`직접 제어`** 모드로 단일화합니다. 인라인 `빠른 프롬프트 전송` 입력창을 제거하여, 모든 화면에서 *"평시 입력 잠금 → 명시적 제어 전환 시 입력"* 안전 정책을 일관되게 유지합니다. (구조화된 단계 지시는 기존 핸드오프 승인 코멘트를 사용합니다.)

---

## 2. 화면별 정리 범위 및 진입점·명칭 통일

### 2.1 용어 및 진입점 통일 규칙

- **단일 명칭**: 모든 화면에서 버튼/아이콘 라벨을 **`터미널`** (접근성 라벨: `<세션> 터미널 열기`)로 통일합니다. (`라이브 터미널 열기`, `실시간 터미널 열기` 등 혼용 제거)
- **단일 동작**: 어느 진입점을 클릭하든 동일한 하단 Split Dock(`TerminalDrawer`)이 해당 세션 탭으로 열립니다. 이미 같은 세션이 열려 있을 때 사이드바/헤더에서 다시 클릭하면 포커스 또는 닫기 토글이 예측 가능하게 동작합니다.

| 화면 / 컴포넌트 | 기존 상태 | 변경 후 (통일안) |
| :--- | :--- | :--- |
| **[`AppShell.vue`](../../web/src/components/layout/AppShell.vue)** | `<aside>` + `<main>` 2분할. 터미널은 `App.vue` 최상단 `Teleport(body)` 오버레이 | `<main>` 영역을 세로 Flex 컨테이너로 감싸 **`<main>`(스크롤) + `<slot name="terminal" />`(Split Dock)** 구조로 개편 |
| **[`TerminalDrawer.vue`](../../web/src/components/session/TerminalDrawer.vue)** | `<Teleport to="body">` + `fixed inset-x-0 bottom-0` (본문 하단 가림) | `Teleport` 제거. `작게(h-72)`/`보통(h-96)`은 `shrink-0` 하단 도킹 패널로 본문과 분할 표시, `전체(full)`일 때만 `fixed inset-0 z-40` 풀스크린 확장. 높이는 기존 `localStorage` 유지. (도킹 상태에서 메인 리사이즈·`fitAddon` 정상 반영) |
| **[`StageInspector.vue`](../../web/src/components/thread/StageInspector.vue)** | 상태 바 + **PTY 스냅샷 박스(6줄)** + **빠른 프롬프트 입력창** + `[터미널 열기]` | **컴팩트 활성 세션 상태 바**로 단순화: `WORKING/IDLE/PAUSED · session · current_tool · 경과` + 최근 도구 호출 요약 칩/1줄 + `[터미널]` `[일시정지]` `[세션 상세 ↗]`. 스냅샷 박스·`새로고침`·`빠른 프롬프트` 제거 |
| **[`SessionDetailPane.vue`](../../web/src/components/session/SessionDetailPane.vue)** | 실시간 세션 제어 + **PTY 링버퍼 출력 섹션(8줄)** + **빠른 프롬프트 입력창** + `[라이브 터미널 열기]` + 도구 호출 로그 | 헤더 우측 액션 영역에 **`[터미널]`** 버튼 배치 (`DENY 초기화` 옆). 별도의 `최근 터미널 출력 (PTY 링버퍼)` 섹션 및 `빠른 프롬프트` 입력창 제거 → `실시간 세션 제어` 바로 아래에 `실시간 도구 호출 로그`가 위치해 시선 흐름 단순화 |
| **[`SessionListPane.vue`](../../web/src/components/session/SessionListPane.vue)** | 터미널 진입점 없음 | 각 세션 카드 하단 푸터(또는 헤더 액션)에 **`[터미널]`** 버튼(`@click.stop`) 추가 — 목록에서 즉시 터미널 도킹 오픈 |
| **[`SidebarPane.vue`](../../web/src/components/layout/SidebarPane.vue)** | 활성 세션 행 우측 소형 `Terminal` 아이콘 (`실시간 터미널 열기`) | 유지 + 현재 터미널에 열려 있는 세션 아이콘 강조(`text-status-info` 활성 표시) 및 라벨 `터미널 열기`로 통일 |

---

## 3. 목표 레이아웃 (Split Dock)

```text
┌─────────────────────────────────────────────────────────────────────────────┐
│ Guard │ Vault Switcher                        [HOTL | Strict HITL] [개입] … │
├──────────────┬──────────────────────────────────────────────────────────────┤
│ 핸드오프      │ [메인 콘텐츠: 스레드 상세 / 세션 목록 / 세션 상세] (독립 스크롤) │
│  승인 대기    │  • StageInspector: 활성 세션 상태 바 + [터미널] [일시정지]      │
│  진행 중      │    (깨지는 PTY 텍스트 6줄 & 빠른 프롬프트 제거)                 │
│  종료됨       │  • 좌측 Input ↔ 우측 Output 2컬럼 비교                         │
│              │  • 하단 가드레일 / 심층 근거                                    │
│ 활성 세션     ├──────────────────────────────────────────────────────────────┤
│  전체 세션    │ [● DEV a1b2c3] [○ TEST d4e5f6]  ● 연결됨 · 120×34 (호스트 크기)│
│  ● DEV  [>_] │ [👁 관전 모드 | ⌨️ 직접 제어] [웹 크기 맞춤] [Ctrl+C] [작|보|전][✕]│
│  ○ TEST [>_] │                                                              │
│              │   (xterm.js 단일 실시간 PTY 화면 — 본문을 가리지 않음)          │
│ 설정          │                                                              │
│  가드레일     │                                                              │
└──────────────┴──────────────────────────────────────────────────────────────┘
```

### 3.1 Split Dock 세부 동작 규칙
- **높이 프리셋 (`작게` / `보통` / `전체`)**:
  - `작게` (`h-72`, 288px): 스레드 Input/Output·승인 카드를 주로 보면서 터미널 흐름을 하단에 띄워두는 기본 병행 모드.
  - `보통` (`h-96`, 384px): 일반 진단 및 대화 제어 기본값.
  - `전체` (`fixed inset-0 z-40 h-full`): 복잡한 TUI 메뉴 조작·긴 로그 검토를 위한 집중 풀스크린.
- **크기 동기화 & 안전 기본값 (기존 `AG-23` 불변식 유지)**:
  - 드로어가 열릴 때 기본값은 항상 **`관전 모드`(입력 잠금)** + **`호스트 크기 유지`**.
  - `관전 모드`에서만 `Escape`로 터미널 닫기 허용; `직접 제어`에서는 `Escape`를 PTY로 전달.
  - `웹 크기 맞춤` 활성 시, 높이 프리셋 전환 또는 창 리사이즈마다 `ResizeObserver`로 `FitAddon.fit()` 및 `resize` 프레임 동기화.
- **사이드바 활성 표시**:
  - `terminalDrawerOpen && terminalSessionId === sess.id`인 세션은 사이드바 터미널 아이콘이 활성 톤(`bg-status-info-bg text-status-info`)으로 표시되어, 현재 어떤 세션이 하단에 도킹되어 있는지 즉시 인지 가능.

---

## 4. 계약 및 백엔드 정리 범위

### 4.1 Frontend 계약 변경 (Stage 0 — `PLAN` 소유)

- **[`web/src/contract/components.ts`](../../web/src/contract/components.ts)**:
  - `SessionListPaneEmits`: `+ openTerminal: [sessionId: string]` 추가.
  - `SidebarPaneProps`: `+ activeTerminalSessionId?: string | null` 추가 (도킹 중인 세션 강조용, 선택적).
  - `StageInspectorProps` / `StageInspectorEmits`, `ThreadDetailPaneProps` / `ThreadDetailPaneEmits`, `SessionDetailPaneProps` / `SessionDetailPaneEmits`:
    - `sessionOutput`, `sessionOutputLoading`, `sendingPrompt`, `promptError`, `refreshOutput`, `sendPrompt` 등 스냅샷/빠른 프롬프트 관련 필드는 **선택적(`?`) 유지 또는 제거** 중 구현 단계에서 테스트 영향과 함께 정리합니다.
    - 본 작업에서는 UI에서 완전히 제거하고, 컴포넌트 계약에서도 미사용 PTY 스냅샷/빠른 프롬프트 Props·Emits를 정리해 죽은 인터페이스를 남기지 않습니다. (`SessionStoreContract`의 `fetchSessionOutput`/`sendSessionPrompt` 및 `ApiClient`는 백엔드 호환성을 위해 유지하되 `App.vue`에서 더 이상 호출하지 않음.)
- **디자인 토큰 (`web/src/styles/tokens.css`)**: 변경 없음 (기존 `@theme` 시맨틱 토큰과 표준 Tailwind 유틸리티만 사용; `<style>` 블록·인라인 `style=`·임의 대괄호 값 0건 준수).

### 4.2 백엔드 및 런처 정책 (비파괴적 유지 + 폴링 중단)

- **프론트엔드 `/output` 자동 폴링 중단**: `App.vue`, `ThreadDetailPane.vue`, `SessionDetailPane.vue`, `useEventSync.ts`에서 `GET /api/sessions/{id}/output` 자동 조회를 제거해 불필요한 Unix 소켓 왕복과 상태 노이즈를 없앱니다.
- **백엔드 API·런처 호환성 유지**:
  - `handoff.PushRawPrompt`는 핸드오프 승인/반려/재개(`resumeNotify`) 알림 전달에 필수이므로 유지합니다.
  - 기존 `GET /api/sessions/{id}/output`, `POST /api/sessions/{id}/prompt` 및 `pty_output_buffer.go`는 외부 스크립트 및 기존 Go 테스트 호환을 위해 본 UX 통합 단계에서는 삭제하지 않고 유지합니다. (향후 별도 정리 티켓으로 deprecate/제거 가능)

---

## 5. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 작업 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서 확정 + [`web/src/contract/components.ts`](../../web/src/contract/components.ts) 계약 갱신 + `DEV` 핸드오프 발행 | `node web/scripts/contract-check.mjs`, `npx vue-tsc --noEmit` 확인 후 위임 |
| **Stage 1** | `DEV` | `AppShell.vue` Split Dock 슬롯 추가, `TerminalDrawer.vue` 도킹 전환(`Teleport` 제거 + `full`만 `fixed`), `StageInspector.vue`·`SessionDetailPane.vue`에서 PTY 스냅샷/빠른 프롬프트 제거 및 컴팩트 상태 바·`[터미널]` 진입점 정리, `SessionListPane.vue` `[터미널]` 버튼 추가, `SidebarPane.vue` 활성 터미널 표시·라벨 통일, `App.vue` `/output` 폴링 및 프롬프트 핸들러 정리 + `make build-web-full` | `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 프론트엔드 테스트 갱신 및 추가: Split Dock 렌더링(메인 비가림 + `full` 확장), 모든 진입점(사이드바·스레드·세션 목록/상세) 명칭·동작 통일, 인라인 스냅샷·빠른 프롬프트 미노출 및 `/output` 미호출 검증, 기존 `ag22_stage_io_and_live_output.test.ts` 및 `ag23_live_terminal.test.ts` 스펙 동기화, 전체 회귀 PASS | `make review-web`, `make test-frontend`, `go test -race ./...` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 디자인 토큰 계약 감사 + 레이아웃 스크롤/포커스/키보드(`Escape`) 회귀 점검 | `doc/review/` 리포트 작성 후 `PLAN` 승인 회신 |
