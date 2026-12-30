# AG-26: 터미널 마우스 리사이즈 · 경량 적응형 헤더 · 멀티 인스턴스 Keep-Alive 설계서

- **Jira 이슈**: `AG-26` — `[Guard Web] 터미널 마우스 드래그 리사이즈, 경량 적응형 헤더 및 멀티 인스턴스 Keep-Alive`
- **상태**: `Completed` (`hnd-20261226-9cc6111c` Stage 3 REVIEW 최종 승인 완료 — P0: 0 · P1: 0 · P2: 0, 최종 완료 보고 발행)
- **작성일**: 2026-12-26
- **작성 모드**: `PLAN`
- **선행 설계**:
  - [`doc/task/37_ag23_live_web_terminal_plan.md`](./37_ag23_live_web_terminal_plan.md)
  - [`doc/task/38_pty_terminal_ux_unification_plan.md`](./38_pty_terminal_ux_unification_plan.md)
  - [`doc/task/39_terminal_primary_workspace_ux_plan.md`](./39_terminal_primary_workspace_ux_plan.md)
- **관련 리뷰**: [`doc/review/ag26_terminal_workbench_ux_design_review.md`](../review/ag26_terminal_workbench_ux_design_review.md)

---

## 1. 확정 범위 및 배경

`AG-25`로 터미널 전용 다크 팔레트와 하단/우측 분할(Split Dock)이 도입되었으나, 실사용에서 가장 빈번한 두 가지 UX 마찰이 남아 있습니다.

1. **고정 비율 + 중복 컨트롤 헤더**: 하단(`h-1/3`, `h-1/2`, `h-2/3`)·우측(`w-2/5`, `w-1/2`, `w-3/5`) 고정 프리셋만 지원해 마우스로 원하는 크기에 미세 조절할 수 없고, `작게/보통/크게`·`창 맞춤`/`웹 크기 맞춤` 등 중복 컨트롤이 헤더 공간을 차지합니다.
2. **세션 탭 전환 시 연결 파괴·재생성**: `TerminalDrawer.vue`가 단일 `xtermInstance`·`activeSocket`만 보유해, 드로어가 열린 상태에서 세션 탭을 전환할 때마다 WebSocket을 끊고 `xterm`을 새로 생성합니다. 이로 인해 스크롤 위치·텍스트 선택이 초기화되고, 전환해 둔 백그라운드 세션의 새 출력을 인지할 수 없습니다.

### 범위 경계 (확정)
- **포함 (In Scope)**:
  1. **① 하단/우측 마우스 드래그 리사이즈 (키보드 접근성 포함) + 도킹 방향별 경량 적응형 헤더**
  2. **② 드로어가 열린 동안의 멀티 인스턴스 Keep-Alive (0ms 즉시 전환 + 스크롤백 유지 + 방문 비활성 탭 미확인 출력 점)**
- **제외 / 향후 보류 (Out of Scope)**:
  - VS Code 우측 터미널 목록 사이드바, 일반 로컬 셸(`ShellManager`) 직접 관리, 터미널 2분할(Split Pane), 드로어 닫힘 상태의 백그라운드 WS 유지, 미방문 탭 사전 연결 및 TUI 스피너 필터링은 본 작업 범위에서 제외합니다. (Go 백엔드 변경 없음, Frontend 전용 개선)

---

## 2. 상세 UX 및 기술 설계

### 2.1 마우스 드래그 리사이즈 (하단 / 우측 독립 영속화)

#### (1) 리사이즈 핸들 (Splitter) 레이아웃 및 접근성
- `TerminalDrawer.vue` 최상위 `<section ref="drawerRef">` 내부에서 도킹 축에 따라 핸들을 배치합니다(`AppShell.vue` 구조 변경 불필요):
  - **하단 도킹 (`!isFullscreen && effectiveDockPosition === 'bottom'`)**:
    - `<section>` 축 `flex-col` + 최상단에 가로 리사이즈 핸들(`h-1.5 w-full shrink-0 cursor-row-resize select-none`) + 하단에 터미널 본체(`flex min-h-0 min-w-0 flex-1 flex-col`).
  - **우측 도킹 (`!isFullscreen && effectiveDockPosition === 'right'`)**:
    - `<section>` 축 `flex-row` + 좌측에 세로 리사이즈 핸들(`w-1.5 h-full shrink-0 cursor-col-resize select-none`) + 우측에 터미널 본체(`flex min-h-0 min-w-0 flex-1 flex-col`).
  - **전체 화면 (`isFullscreen === true`)**:
    - 기존과 동일하게 `fixed inset-0 z-40 h-full shadow-2xl`, 리사이즈 핸들 숨김.
- **접근성 및 키보드 조절 (`P2-1` 반영)**:
  - 핸들에 `role="separator"`, `tabindex="0"`, `data-testid="terminal-resize-handle"`, `aria-label="터미널 크기 조절"`, `aria-orientation="horizontal" | "vertical"`, `aria-valuemin="20"`, `aria-valuemax="85"`, `aria-valuenow="<현재비율>"` 부여.
  - 키보드 조절: 하단 도킹 시 `ArrowUp`(확대 +5%) / `ArrowDown`(축소 -5%), 우측 도킹 시 `ArrowLeft`(확대 +5%) / `ArrowRight`(축소 -5%), `Enter` 또는 `Home`(기본 50% 복원).
  - 호버·포커스·드래그 활성 중 `bg-status-info` 강조선 및 중앙 그립 바 표시. 드래그 중 텍스트 선택 방지.

#### (2) 드래그 계산 · 클램핑 · 더블클릭 복원 · 영속화
- **비율(%) 기반 관리**:
  - 범위: 최소 `20%`, 최대 `85%`, 기본값 `50%`.
  - `pointerdown` 시 `drawerRef.value.parentElement.getBoundingClientRect()` 기준으로:
    - 하단 도킹: `pct = ((parentRect.bottom - e.clientY) / parentRect.height) * 100`
    - 우측 도킹: `pct = ((parentRect.right - e.clientX) / parentRect.width) * 100`
  - **이중 안전 클램핑**:
    - JS에서 `20 <= pct <= 85` 클램핑 (컨테이너 크기가 유효할 때 메인 영역 최소 `200px` · 터미널 최소 `140px`/`320px` 보장).
    - CSS(`tokens.css`)에서도 `min-height: 8.75rem`, `min-width: 20rem`, `max-height/width: calc(100% - 12.5rem)` 이중 가드.
- **더블클릭 기본 복원**: 핸들 `dblclick` 시 현재 도킹 방향의 크기를 `50%`로 즉시 복원하고 저장.
- **독립 `localStorage` 영속화 + `isFullscreen` 비영속화 (`P2-2` 반영)**:
  - 신규 영속 키 (분할 비율만 영속화):
    - `guard-web-terminal-bottom-size` (숫자 문자열, 예: `"50"`)
    - `guard-web-terminal-right-size` (숫자 문자열, 예: `"50"`)
  - **`isFullscreen`은 비영속(메모리 전용, 기본 `false`)**: 전체 화면은 임시 집중 모드로 동작하며, 새로고침 또는 드로어 재오픈 시 항상 분할 도킹으로 복귀해 관제 화면이 예기치 않게 덮이는 현상을 방지합니다.
  - 기존 `guard-web-terminal-height` 초기 1회 폴백 마이그레이션:
    - 신규 키가 없을 때 기존 값이 `'small'`이면 bottom `33` / right `40`, `'large'`이면 bottom `67` / right `60`, `'medium'` 또는 `'full'`이면 `50`으로 초기화합니다.

#### (3) 입력 모드 연동 자동 창 맞춤(Auto-Fit) 및 외부 `size` 정합성 (`P1-1` 반영)
별도의 `[웹 크기 맞춤]` / `[창 맞춤]` 토글 버튼을 제거하되, `관전 모드`의 비간섭 약속과 로컬 터미널 병행 시 화면 정합성을 모두 보장합니다.

- **`직접 제어` 모드 (`control`, 기본값) — 자동 창 맞춤**:
  - 브라우저가 주력 제어 주체이므로, 서버 `ready` 수신·드래그 리사이즈(`60ms` 스로틀 + `pointerup` 확정)·키보드 리사이즈·도킹 축 전환·전체 화면 전환·탭 전환(비활성→활성)·`ResizeObserver` 감지 시 **가시 상태의 활성 세션에 한해** `fitAddon.fit()` 및 `resize` WebSocket 프레임을 자동 전송합니다.
  - `관전 모드`에서 `직접 제어`로 전환할 때도 즉시 `syncWebFitSize(activeSid)`를 호출해 현재 웹 창 크기에 맞춥니다.
- **`관전 모드` (`watch`) — 호스트 PTY 비간섭 보호**:
  - 로컬 OS 터미널에 간섭하지 않도록 **`resize` WebSocket 프레임을 절대 전송하지 않습니다** (타 Vault 전환 시 강제 진입되는 관전 잠금 포함).
  - 서버 `ready` / `size` 프레임이 전달하는 호스트 `(cols × rows)` 그대로 `xterm.resize(cols, rows)`를 적용합니다.
- **외부 `size` 프레임 수신 시 정합성 보장 (진동 루프 없음)**:
  - 로컬 터미널 `SIGWINCH`나 다른 브라우저 창에 의해 서버가 `size` 프레임을 브로드캐스트하면, 현재 모드와 무관하게 웹 `xterm` 표시 크기만 `(frame.cols × frame.rows)`로 동기화해 ANSI 커서 기반 TUI 화면 깨짐 고착을 방지합니다(서버로 `resize`를 되돌려 보내지 않으므로 진동 루프 없음).
  - `직접 제어` 모드에서 외부 요인으로 웹 창과 해상도가 달라진 경우, 헤더의 `cols×rows` 배지를 클릭하거나 경계선을 드래그하면 즉시 웹 창 크기로 재맞춤(`syncWebFitSize`)할 수 있습니다.
- 기존 `guard-web-terminal-fit-to-web` 설정 키 및 별도 `[웹 크기 맞춤]`/`[창 맞춤]` 버튼은 제거합니다.

#### (4) 디자인 토큰 계약 준수 (`contract-check.mjs` 100% 호환)
- Vue `<template>` 내 `:style=` / `style=` 인라인 속성 및 임의 대괄호 치수(`h-[...]`, `w-[...]`)를 일절 사용하지 않습니다.
- [`web/src/styles/tokens.css`](../../web/src/styles/tokens.css)에 정의된 CSS Custom Property 기반 클래스 `.terminal-dock-bottom` / `.terminal-dock-right`를 `<section>`에 적용하고, `<script setup>`에서 `drawerRef.value?.style.setProperty('--terminal-drawer-height', `${pct}%`)` / `setProperty('--terminal-drawer-width', `${pct}%`)`로 동적 치수만 갱신합니다.

---

### 2.2 도킹 방향별 경량 적응형 헤더 (`P1-2` 반영)

기존의 중복 컨트롤(`작게/보통/크게`, `[웹 크기 맞춤]`/`[창 맞춤]`)을 제거하고, 2분할 토글 2쌍(`제어|관전`, `하단|우측`)을 **단일 상태 토글 버튼**으로 경량화합니다. 또한 뷰포트 브레이크포인트(`xl:`) 대신 **도킹 방향(`bottom`/`fullscreen` vs `right`)** 기준으로 레이아웃을 고정해 어떤 폭에서도 `[✕]` 위치 흔들림과 탭 압박을 원천 차단합니다.

#### (1) 단일 상태 토글 경량화
- **입력 모드 단일 필 토글**: `[⌨ 제어]` (`bg-status-info-bg text-status-info`) ↔ `[👁 관전]` (`bg-surface-active text-fg-primary`) — 텍스트 라벨을 항상 유지해 현재 키 입력 전달 여부에 대한 안전 시인성을 보장하면서도 기존 2분할 대비 ~70px 절감.
- **도킹 전환 단일 아이콘 버튼**: 하단 도킹 중 `[◫]` (`title="우측 분할로 전환"`), 우측 도킹 중 `[⬓]` (`title="하단 분할로 전환"`) — 기존 2분할 대비 ~28px 절감.

#### (2) 하단 도킹 (`bottom`) 및 전체 화면 (`isFullscreen`) — 1행 슬림 헤더 (~36px)

```text
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ >_ [● DEV a1b2 •] [○ TEST d4e5]     │  ● 120×34 [⌨ 제어] [^C] │ [◫] [⛶] [↻] [↗] [✕] │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

#### (3) 우측 도킹 (`right`) — 컴팩트 2행 고정 (최소 320px에서도 `[✕]` 고정 + 탭 가시성 보장)

```text
┌─────────────────────────────────────────────┐
│ >_ [● DEV a1b2 •] [○ TEST d4e5]         [✕] │ ← 1행: 세션 탭(overflow-x-auto) + 우상단 고정 [✕]
├─────────────────────────────────────────────┤
│ ● 120×34 [⌨ 제어] [^C]     [⬓] [⛶] [↻] [↗] │ ← 2행: 상태·입력 제어(좌) + 레이아웃·유틸(우)
└─────────────────────────────────────────────┘
```

- **공통 버튼 사양**:
  - `● cols×rows`: 연결 상태 점 + 해상도. `직접 제어` + `connected` 상태에서는 클릭 시 즉시 `syncWebFitSize()`를 수행하는 버튼(`title="현재 웹 터미널 크기에 다시 맞춤"`), `관전 모드`에서는 정적 표시.
  - `[Ctrl+C]`: `!canSendControlInput` 시 비활성.
  - `[전체 화면]`: `isFullscreen`에 따라 `Maximize2` ↔ `Minimize2`, `aria-pressed="isFullscreen"`, `aria-label="전체 화면 전환"`.
  - `[재연결]`(`aria-label="재연결"`), `[세션 상세]`(`aria-label="세션 상세"`, `isFullscreen` 중 클릭 시 전체 화면 자동 해제 유지), `[✕]`(`aria-label="터미널 닫기"`, 항상 1행 우상단 끝 고정).

---

### 2.3 드로어 오픈 중 멀티 인스턴스 Keep-Alive (`P1-3`, `P2-3` 반영)

> **범위 명시 (`P2-3`)**: Keep-Alive는 **드로어가 열려 있는 동안의 세션 탭 전환**에 적용됩니다. 드로어를 닫거나 Vault를 전환하면 `ptyStreamHub` 8구독자 상한과 메모리 점유 보호를 위해 모든 연결을 해제합니다.

#### (1) 세션별 런타임 레지스트리 (`Map<string, TerminalSessionRuntime>`)
기존 단일 `activeSocket` / `xtermInstance` / `fitAddonInstance`를 세션 ID별 런타임 맵으로 전환합니다.

```ts
interface TerminalSessionRuntime {
  sessionId: string;
  socket: WebSocket | null;
  terminal: XtermTerminal | null;
  fitAddon: XtermFitAddon | null;
  resizeObserver: ResizeObserver | null;
  containerEl: HTMLElement | null;
  connectGen: number;
  connectionState: TerminalConnectionState;
  cols: number;
  rows: number;
  errorCode: string | null;
  bannerMessage: string | null;
  hasUnread: boolean;
  /** 활성 상태에서 연결(ready)을 확인한 뒤 비활성으로 전환된 이력 여부 (초기 replay 오탐 방지) */
  armedForUnread: boolean;
}
```

#### (2) DOM 유지, 즉시 전환 (`v-for` + `v-show`) 및 가시성 리사이즈 가드
- `mountedSessionIds` (`ref<string[]>`)에 현재 드로어가 열려 있는 동안 사용자가 방문한 세션 ID들을 유지합니다(Lazy 연결 정책 — 미방문 세션은 사전 연결하지 않음).
- 캔버스 영역에서 각 세션을 `v-for="sid in mountedSessionIds" :key="sid"` + `v-show="sid === sessionId"`로 렌더링합니다.
  - 이미 연결(`connected` 또는 `connecting`)된 세션 탭으로 전환하면 **새 WebSocket을 열지 않고 즉시 표시 전환**하며, 스크롤백 위치와 텍스트 선택을 100% 유지합니다.
  - **숨김 탭 `0×0` 리사이즈 가드 (`P1-3`)**: `syncWebFitSize(sid)`는 `props.open && sid === props.sessionId && controlMode.value === 'control' && container.clientWidth > 0 && container.clientHeight > 0` 조건을 모두 만족할 때만 실행합니다. 비활성(`v-show="false"`) 탭은 `ResizeObserver` 콜백이 발생해도 절대 `fit`·`resize`하지 않습니다.
  - 비활성에서 활성으로 전환될 때:
    1. 해당 세션의 `hasUnread = false` 초기화.
    2. `nextTick` 후 `terminal.refresh(0, terminal.rows - 1)`로 숨김 복귀 렌더링 보정.
    3. `controlMode === 'control'`이고 `connectionState === 'connected'`이면 `syncWebFitSize(sid)` 호출.
    4. **기존 안전 불변식 유지**: 탭 전환 시 자동 포커스 생략 (캔버스 클릭 또는 `직접 제어` 전환 시에만 활성 세션 `terminal.focus()`).

#### (3) 미확인 출력 (`hasUnread`) 기준 및 비활성 단절 복귀 규칙 (`P1-3` 반영)
- **초기 `replay` 오탐 차단**:
  - 탭이 연결된 뒤 **활성 탭에서 다른 탭으로 전환되는 시점**(즉, 사용자가 해당 세션을 보고 떠난 시점)에 `connectionState === 'connected'`인 이전 활성 런타임의 `armedForUnread = true`로 설정합니다. (또는 이미 `connected` 상태에서 비활성화된 런타임에만 적용해, `connecting` 중 초기 128 KiB `replay` 청크가 늦게 도착해 오탐 점등되는 현상을 원천 차단합니다.)
  - `sid !== props.sessionId && runtime.armedForUnread && frame.data !== ''`일 때만 `hasUnread = true` 설정.
  - 탭 우측에 `status-info` 점(`data-testid="terminal-unread-dot"`, `title="새 출력 수신"`, `aria-label="새 출력 있음"`)을 표시하며, 해당 탭을 다시 선택하면 `hasUnread = false`로 즉시 해제합니다.
  - *(범위 경계: Lazy Keep-Alive 중인 비활성 탭의 신규 출력 이벤트 기준이며, ANSI 파싱으로 TUI 스피너와 텍스트 출력을 구분하는 과도한 필터링은 도입하지 않습니다.)*
- **비활성 단절 (`closed` / `error` / `exit`) 탭 복귀 규칙**:
  - **`exit` (세션 프로세스 종료)**: 자동 재연결하지 않으며, 재선택 시 마지막 화면 + 종료 배너를 유지합니다.
  - **비정상 `closed` / `error` (세션은 `props.sessions`에 활성이나 느린 소비자 드롭/네트워크 단절 발생)**: 재선택 시 자동 재연결하지 않고 **마지막 화면을 보존한 채 끊김/오류 배너 + 1클릭 `[재연결]` 버튼**을 제공합니다. (탭의 연결 이상 여부는 재선택 시 즉시 인지 가능하며, 사용자가 마지막 로그를 잃지 않도록 자동 덮어쓰기를 방지합니다.)
- **생명주기 및 리소스 해제 규칙 (누수 0 보장)**:
  - **드로어 닫기 (`open: false`)**: 모든 Keep-Alive 런타임의 `WebSocket.close()`, `Terminal.dispose()`, `ResizeObserver.disconnect()` 일괄 해제 및 `mountedSessionIds` 초기화.
  - **Vault 전환 (`vaultId` 변경)**: 모든 Keep-Alive 런타임 일괄 해제 + `controlMode = 'watch'` 안전 잠금 초기화 유지.
  - **컴포넌트 언마운트 (`onBeforeUnmount`)**: `MutationObserver`, `keydown`/`pointermove`/`pointerup` 전역 리스너, 디바운스 타이머 및 모든 런타임 완전 해제.
  - **재연결 버튼 (`handleReconnect`)**: 현재 활성 세션(`props.sessionId`)의 런타임만 정리 후 재연결(다른 Keep-Alive 탭에는 영향 없음).
  - **세션 목록 변경 (`props.sessions`)**: 목록에서 제거된 **비활성** 세션 중 `closed`/`error` 런타임 정리(현재 보고 있는 세션의 마지막 화면은 유지).
  - **테마 변경 (`props.theme` / `data-theme`)**: 모든 Keep-Alive `xterm` 인스턴스에 `readTerminalTheme()` 일괄 반영.

---

## 3. 계약 변경 명세 (Stage 0 — `PLAN` 소유)

1. **[`web/src/styles/tokens.css`](../../web/src/styles/tokens.css)**:
   - `:root`에 `--terminal-drawer-height: 50%`, `--terminal-drawer-width: 50%` 기본 변수 추가.
   - `@layer utilities`에 `.terminal-dock-bottom`, `.terminal-dock-right` 시맨틱 레이아웃 유틸리티 클래스 추가.
2. **[`web/src/contract/components.ts`](../../web/src/contract/components.ts)**:
   - 변경 없음 (기존 `TerminalDrawerProps` / `TerminalDrawerEmits` 100% 하위 호환).
3. **Go 백엔드**: 변경 없음.

---

## 4. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 작업 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 설계 리뷰 최종 승인 후 [`web/src/styles/tokens.css`](../../web/src/styles/tokens.css) 리사이즈 토큰/유틸리티 클래스 추가 + `DEV` 핸드오프 발행 | `node web/scripts/contract-check.mjs` PASS |
| **Stage 1** | `DEV` | [`TerminalDrawer.vue`](../../web/src/components/session/TerminalDrawer.vue) 개편: (1) 하단/우측 마우스 드래그 + 키보드(±5% / Enter 50%) 리사이즈 핸들 + 클램핑 + 더블클릭 50% 복원 + 하단/우측 독립 `localStorage` 영속화(`isFullscreen` 비영속) + 기존 `guard-web-terminal-height` 폴백 마이그레이션, (2) 입력 모드 연동 Auto-Fit(`control` 자동 맞춤 60ms 스로틀+`pointerup`, `watch` 호스트 크기 비간섭, 외부 `size` 프레임 정합성 + `cols×rows` 클릭 재맞춤), (3) 도킹 방향별 경량 적응형 헤더(단일 제어 토글·단일 도킹 버튼, 하단/전체 1행 vs 우측 2행 `[✕]` 고정), (4) 세션별 Keep-Alive 런타임 맵(`v-for`+`v-show`, 0ms 전환, 숨김 탭 `0×0` 리사이즈 가드, 초기 replay 제외 `hasUnread`, 단절 복귀 마지막 화면 보존, 닫기/Vault 전환/언마운트 일괄 해제) + `make build-web-full` | `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 프론트엔드 테스트 추가 및 기존 테스트 동기화: (1) 하단/우측 드래그·키보드 리사이즈 CSS 변수 갱신·20~85% 클램핑·더블클릭/Enter 50% 복원·독립 `localStorage` 영속화·`isFullscreen` 비영속·기존 프리셋 마이그레이션, (2) 입력 모드 연동 Auto-Fit(`control` 시 자동 `fit`+`resize` 전송, `watch` 시 `resize` 미전송 및 호스트 크기 추종, 외부 `size` 수신 시 웹 `xterm`만 정합화 + `cols×rows` 클릭 재맞춤, `[웹 크기 맞춤]`/`[창 맞춤]` 미노출), (3) 적응형 헤더(단일 제어/도킹 토글, 하단 1행 / 우측 2행 `[✕]` 고정, 전체 화면 토글 및 세션 상세 이동 시 해제), (4) 멀티 인스턴스 Keep-Alive(A→B→A 0ms 전환 시 WS 재연결 0회, 숨김 탭 `0×0` 리사이즈 차단, 초기 replay 오탐 차단 및 비활성 후 신규 출력 시 미확인 점 점등/복귀 해제, 비활성 `closed`/`error`/`exit` 복귀 시 마지막 화면+배너 보존, `[재연결]` 시 활성 탭만 재연결, 닫기/Vault 전환/언마운트 시 전체 `close()`/`dispose()`), (5) 기존 `AG-23`~`AG-25` 불변식(다크 팔레트, Vault 전환 `watch` 잠금, 비자동 포커스, `Escape` 분기, 사이드바 재클릭 토글) 100% 회귀 | `make test-frontend`, `make lint-frontend`, `make contract-check-frontend` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 디자인 토큰 계약(인라인 `style=` 0건)·이벤트 리스너/WebSocket/xterm 누수·접근성(`role="separator"` 키보드 포함) 감사 | `doc/review/` 리포트 작성 후 `PLAN` 승인 회신 |
