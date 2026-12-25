# AG-25: 브라우저 주력 터미널 워크스페이스 UX 개선 설계서 (다크 팔레트 · 확장 레이아웃 · 마찰 제거)

- **작업 주제**: `[Guard Web] 터미널 전용 다크 팔레트, 하단/우측 확장 레이아웃(Split Dock) 및 주력 작업 마찰 제거`
- **작성일**: 2026-12-25
- **작성 모드**: `PLAN`
- **선행 설계**:
  - [`doc/task/37_ag23_live_web_terminal_plan.md`](./37_ag23_live_web_terminal_plan.md)
  - [`doc/task/38_pty_terminal_ux_unification_plan.md`](./38_pty_terminal_ux_unification_plan.md)

---

## 1. 배경 및 목표

`AG-24`로 PTY 출력 정책이 단일 `xterm.js` Split Dock으로 통합되었으나, `guard-web` 브라우저 안에서 터미널 작업을 **주력**으로 수행할 때 다음 3가지 실사용 한계가 남아 있습니다.

1. **시인성 저하**: `guard-web`이 Light 테마일 때 터미널 캔버스도 밝은 배경(`--color-code-bg`)을 사용해, 어두운 배경 전제인 CLI/TUI ANSI 색상이 뭉개집니다.
2. **협소한 고정 크기**: 하단 Split Dock이 고정 픽셀(`h-72` 288px / `h-96` 384px)로 제한되어 있어 상단 2줄 헤더를 제외하면 실제 터미널 행 수가 14~16줄에 불과합니다.
3. **반복 클릭 마찰**: 터미널을 열거나 세션을 전환할 때마다 `관전 모드` + `호스트 크기`로 리셋되고, 이미 열린 세션의 사이드바 `[터미널]` 아이콘을 다시 눌러도 닫히지 않습니다(`P2-1`).

본 설계는 `guard-web`의 기존 디자인 토큰 계약(`contract-check.mjs`)을 100% 준수하면서 터미널을 **주력 작업 가능한 워크스페이스 수준**으로 끌어올립니다.

---

## 2. 핵심 UX 설계 (3대 축)

### 2.1 터미널 전용 다크 팔레트 고정 (`tokens.css` + `terminalClient.ts`)
- 앱 테마(`light` / `dark`)와 무관하게 PTY 캔버스는 **항상 고대비 다크 터미널 팔레트**를 사용합니다.
- [`web/src/styles/tokens.css`](../../web/src/styles/tokens.css)의 `@theme` 블록에 시맨틱 토큰을 정의합니다 (Vue 컴포넌트 내 원시 색상 0건 유지):
  - 표면/전경: `--color-terminal-bg` (`#0d1117`), `--color-terminal-fg` (`#e6edf3`), `--color-terminal-cursor` (`#58a6ff`), `--color-terminal-selection` (`rgb(56 139 253 / 0.35)`)
  - 고대비 ANSI 16색: `--color-terminal-black` ~ `--color-terminal-bright-white` (GitHub Dark 기반 고대비 표준 팔레트)
- [`TerminalDrawer.vue`](../../web/src/components/session/TerminalDrawer.vue) 캔버스 컨테이너는 `bg-code-bg` 대신 **`bg-terminal-bg`**를 사용합니다.
- [`web/src/utils/terminalClient.ts`](../../web/src/utils/terminalClient.ts)의 `readTerminalTheme()`은 `--color-terminal-*` 토큰을 읽어 `xterm.js` `ITheme`에 매핑합니다.

### 2.2 확장 Split Dock 레이아웃: 하단/우측 분할 전환 + 비율 기반 4단계 크기

와이드 화면에서 TUI(`agy`, 로그, 코드 출력)를 주력으로 다루기 위해 **도킹 위치 전환**과 **화면 비율 기반 크기 프리셋**을 도입합니다.

#### (1) 도킹 위치 (`bottom` / `right`, `localStorage` 키: `guard-web-terminal-dock`)
- **하단 분할 (`bottom`, 기본값)**: 상단 스레드/세션 + 하단 터미널 (`flex-col`).
- **우측 분할 (`right`)**: 좌측 스레드/세션 + 우측 **전체 높이** 터미널 (`flex-row`). 세로 행 수가 2배 이상 확보되어 주력 작업에 최적화됩니다.
- [`AppShell.vue`](../../web/src/components/layout/AppShell.vue)는 `terminalDock` prop에 따라 메인+터미널 래퍼의 축을 `flex-col`(`bottom`) / `flex-row`(`right`)로 전환하고, 도킹 경계선(`border-t` vs `border-l`)을 맞춥니다.

#### (2) 비율 기반 4단계 크기 프리셋 (`localStorage` 키: `guard-web-terminal-height`)
기존 고정 픽셀(`h-72`, `h-96`)을 뷰포트 비율 기반 표준 Tailwind 클래스로 교체해 큰 화면에서도 넉넉한 작업 공간을 확보합니다(`contract-check.mjs` 준수, 인라인 `style=` 및 임의 대괄호 `[...]` 0건):

| 프리셋 ID | 라벨 | 하단 분할 (`bottom`) | 우측 분할 (`right`) | 용도 |
| :--- | :---: | :--- | :--- | :--- |
| `small` | `작게` | `shrink-0 h-1/3` (33%) | `shrink-0 w-2/5` (40%) | 스레드 중심 + 터미널 모니터링 |
| `medium` (기본) | `보통` | `shrink-0 h-1/2` (50%) | `shrink-0 w-1/2` (50%) | 스레드·터미널 균형 병행 작업 |
| `large` (신규) | `크게` | `shrink-0 h-2/3` (67%) | `shrink-0 w-3/5` (60%) | **터미널 주력 작업** + 상단/좌측 컨텍스트 유지 |
| `full` | `전체` | `fixed inset-0 z-40 h-full` | `fixed inset-0 z-40 h-full` | 집중 풀스크린 |

- 기존 `localStorage`에 저장된 `'small'` / `'medium'` / `'full'` 값은 그대로 호환됩니다.

#### (3) 컴팩트 2행 헤더 고정 (~56px · 하단/우측 모든 폭에서 일관 배치)
우측 40~50% 분할(약 416~600px)에서 1줄 강제 통합 시 발생하는 무질서한 2~3줄 줄바꿈과 닫기 버튼 위치 흔들림을 막기 위해, **기존 2줄(~80px)의 긴 안내 문구 배지·과도한 패딩을 걷어낸 컴팩트 2행 고정 헤더(~56px)**를 채택합니다:
- **1행 (상시 고정 바, `px-2.5 py-1`)**:
  - 좌측(`min-w-0 flex-1 overflow-x-auto`): 세션 전환 탭
  - 우측(`shrink-0`): 연결 상태 점 + `cols×rows` 표기(`fitToWeb=false` 시 1클릭 `[창 맞춤]` 액션 병기) + `[세션 상세 ↗]` 아이콘 버튼 + **`[✕]` 닫기 버튼 상시 고정**
- **2행 (제어·레이아웃 바, `px-2.5 py-1`)**:
  - 좌측: `[제어 | 관전]` 토글 · `[웹맞춤]` 토글 · `[Ctrl+C]`
  - 우측: `[하단 | 우측]` 도킹 토글 · `[작 | 보 | 크 | 전체]` 크기 프리셋 · `[재연결]` 아이콘 버튼
  - 기존 2행의 긴 텍스트 상태 배지(`읽기 전용 · 키 입력 잠금...` 등)는 제거하고, 토글 활성 톤·상단 경계선(`border-status-info`)·`title` 툴팁으로 전달합니다.

### 2.3 주력 사용 마찰 제거 및 안전 불변식 유지

| 항목 | 기존 동작 | 변경 후 (Browser-First + 안전 가드) |
| :--- | :--- | :--- |
| **입력 모드 기본값 & 보존** | 매번 `관전 모드`(잠금)로 초기화 | 최초 기본값 **`직접 제어`**로 시작하되, 사용자의 `직접 제어`/`관전` 선택을 **`localStorage`(`guard-web-terminal-control-mode`)에 영속화** (사용자가 명시적으로 `관전`을 켜면 닫고 다시 열어도 `관전` 유지) |
| **타 Vault 전환 안전장치** | `vaultId` 변경 시 `관전 모드` 강제 초기화 | **불변식 유지**: 다른 워크스페이스(Vault)로 전환 시 `localStorage` 선호와 무관하게 메모리 상태를 즉시 **`관전 모드`로 안전 초기화** (타 워크스페이스 오입력 차단) |
| **포커스 정책 (오입력·`Esc` 중단 방지)** | 연결·세션 전환 시 포커스 미정의 | 드로어 오픈 및 세션 탭 전환 시 **자동 포커스 생략** — 사용자가 **터미널 캔버스를 클릭**하거나 **`직접 제어` 버튼을 명시 클릭**할 때만 `xtermInstance.focus()` 부여. 이를 통해 "상황 확인용 탭 클릭" 직후 습관적 `Esc`로 `WORKING` 세션을 중단하는 사고를 방지 |
| **`웹 크기 맞춤` 선호·유도·복원** | 열기마다 `false` 리셋, 해제 시 복원 미정의 | 1) 최초 기본값 `false`(호스트 PTY 보호) + **`localStorage`(`guard-web-terminal-fit-to-web`) 영속화**<br>2) `fitToWeb=false` 상태에서 우측/대형 분할 시 1행 상태 영역에 **`호스트 cols×rows · [창 맞춤]` 1클릭 유도 버튼** 표시<br>3) 서버 `ready`/`size`에서 마지막 `hostCols`·`hostRows`를 별도 보관해, **`fitToWeb` 해제(`true → false`) 시 로컬 xterm 크기를 `(hostCols × hostRows)`로 즉시 복원** (호스트 측 추가 `resize` 프레임 미전송) |
| **세션 전환 시 흐름 유지** | 세션 탭 전환마다 `관전 모드`로 강제 리셋 | 동일 Vault 내 세션 탭 전환 시 현재 `controlMode`와 `fitToWeb` 유지 (포커스는 위 정책에 따라 캔버스 클릭 시 진입) |
| **사이드바 재클릭 토글 (`P2-1`)** | 이미 열린 세션 아이콘 재클릭 시 무동작 | 사이드바에서 **현재 열린 세션의 `[터미널]` 아이콘 재클릭 시 터미널 닫기 토글** (스레드/세션 목록·상세의 `[터미널]` 버튼은 열기/세션 전환 유지) |
| **풀스크린 해제 유지** | `세션 상세` 이동 시 `full`이면 축소 | 유지: `full` 상태에서 `세션 상세` 이동 시 `medium`으로 자동 축소해 상세 화면 가림 방지 |
| **`Escape` 키 정책** | `관전`에서 닫기 / `직접 제어`에서 PTY 전달 | 유지 (`관전`에서 닫기 / `직접 제어`에서 PTY 전달; 드로어 닫기는 우상단 고정 `✕` 또는 사이드바 재클릭 토글 사용) |

---

## 3. 목표 레이아웃

### 우측 분할 (`right` · `크게 60%`) — 주력 작업 권장 모드
```text
┌─────────────────────────────────────────────────────────────────────────────┐
│ Guard │ Vault Switcher                        [HOTL | Strict HITL] [개입] … │
├──────────────┬──────────────────────┬───────────────────────────────────────┤
│ 활성 세션     │ [스레드 / 세션]       │ [● DEV][○ TEST]   ● 110×48 [↗] [✕]   │
│  ● DEV  [>_] │  • Input / Output    │ [제어|관전][웹맞춤][Ctrl+C] [하|우][작|보|크|전][↻]
│  ○ TEST [>_] │  • 승인 액션 바       ├───────────────────────────────────────┤
│              │  • Diff / 로그       │                                       │
│              │                      │   (고대비 다크 xterm.js 캔버스         │
│              │                      │    — 전체 높이 · 클릭 즉시 입력)      │
│              │                      │                                       │
└──────────────┴──────────────────────┴───────────────────────────────────────┘
```

---

## 4. 계약 변경 명세 (Stage 0 — `PLAN` 소유)

1. **[`web/src/styles/tokens.css`](../../web/src/styles/tokens.css)**:
   - `@theme` 블록에 `--color-terminal-bg`, `--color-terminal-fg`, `--color-terminal-cursor`, `--color-terminal-selection` 및 ANSI 16색(`--color-terminal-black` ~ `--color-terminal-bright-white`) 추가.
2. **[`web/src/contract/components.ts`](../../web/src/contract/components.ts)**:
   - `export type TerminalDockPosition = 'bottom' | 'right';` 추가.
   - `AppShellProps`: `+ terminalDock?: TerminalDockPosition;` 추가.
   - `TerminalDrawerProps`: `+ dockPosition?: TerminalDockPosition;` 추가.
   - `TerminalDrawerEmits`: `+ changeDockPosition: [position: TerminalDockPosition];` 추가.
   - `SidebarPaneEmits`: `+ toggleTerminal?:` 대신 기존 `openTerminal: [sessionId: string]` 계약 유지 (사이드바의 토글 여부는 `App.vue`에서 `@open-terminal="handleToggleSidebarTerminal"`로 분기 처리해 하위 호환성 극대화).
3. **Go 백엔드**: 변경 없음.

---

## 5. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 작업 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서 확정 + `tokens.css` 터미널 다크 팔레트 추가 + `components.ts` 계약 갱신 + `DEV` 핸드오프 발행 | `node web/scripts/contract-check.mjs` PASS |
| **Stage 1** | `DEV` | `terminalClient.ts`(`--color-terminal-*` 다크 테마 매핑), `AppShell.vue`(`terminalDock` 기반 `flex-col`/`flex-row` 분할), `TerminalDrawer.vue`(컴팩트 2행 헤더 고정, `bg-terminal-bg`, `bottom`/`right` 전환, `small`/`medium`/`large`/`full` 비율 프리셋, 기본 `control` + `controlMode`/`fitToWeb` `localStorage` 영속화 + `vaultId` 변경 시 `watch` 안전 초기화 + 캔버스/버튼 명시 클릭 포커스 + `hostCols`/`hostRows` 복원 및 `[창 맞춤]` 유도), `App.vue`(`terminalDock` 상태 영속화 + 사이드바 재클릭 토글 닫기) + `make build-web-full` | `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 다크 팔레트 토큰 매핑(Light/Dark 앱 테마 모두 다크 유지), `bottom`/`right` 도킹 축 전환 및 4단계 비율 클래스(`h-1/3`, `h-1/2`, `h-2/3`, `w-2/5`, `w-1/2`, `w-3/5`, `fixed inset-0`), 기본 `직접 제어` + `controlMode` 영속화 + `vaultId` 전환 시 `관전 모드` 안전 초기화 + 탭 전환 시 비자동 포커스(캔버스 클릭 포커스), `fitToWeb` 영속화·`[창 맞춤]` 유도·해제 시 `(hostCols×hostRows)` 복원, 컴팩트 2행 헤더 구조, 사이드바 재클릭 토글 닫기 검증 + 기존 `ag23`/`ag24` 테스트 동기화 및 전체 회귀 PASS | `make test-frontend`, `make lint-frontend`, `make contract-check-frontend` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 디자인 토큰 계약·보안(Vault 전환 잠금)·레이아웃 스크롤/리사이즈 감사 | `doc/review/` 리포트 작성 후 `PLAN` 승인 회신 |
