# [web_gmail_two_pane_ux_plan.md] `guard-web` Gmail형 2단 레이아웃 및 라벨-세션 통합 UX 설계서

- **작성일**: 2026-12-04
- **선행 문서**: [web_gmail_navigation_ux_plan.md](./web_gmail_navigation_ux_plan.md), [17_web_control_tower_frontend_design.md](../17_web_control_tower_frontend_design.md)
- **목적**: 기존 3단 분할 UI(`사이드바 | 360px 스레드 목록 | 스레드 상세`)와 좌측 `활성 세션` 중복 섹션을 제거하고, **Gmail 기본 2단 구조(`사이드바 | 넓은 메인: 목록 ↔ 상세 전환`)** 와 **라벨 통합 세션 상태 표시**로 전환한다.

---

## 1. 문제 정의 (현재 3단 UI의 구조적 한계)

1. **과도한 고정 폭 소모 (600px 손실)**
   - 현재 `AppShell.vue`는 좌측 사이드바(`240px`) + 중앙 스레드 목록(`360px`)을 항상 고정 점유한다.
   - 중앙 목록은 360px 안에 상태·제목·발신→수신·ID가 3줄로 구겨져 스캔 효율이 낮고, 우측 상세 영역은 마크다운 보드·Git Diff·파일 프리뷰를 보기에 좁다.
   - 스레드를 선택하지 않은 초기 화면에서는 우측 넓은 영역이 빈 화면(`EmptyState`)으로 낭비된다.
2. **좌측 사이드바 정보 중복 (`라벨` + `활성 세션`)**
   - `라벨` 섹션에 이미 `PLAN / DEV / TEST / REVIEW` 모드가 나열되어 있는데, 그 아래에 `활성 세션` 섹션이 또 존재해 시선이 분산되고 세로 공간이 길어진다.
3. **메일 클라이언트 멘탈 모델 불일치**
   - 일반적인 메일(Gmail 기본 화면)은 `메일함/라벨 클릭 → 넓은 메일 목록 → 행 클릭 → 본문(스레드) 진입 → ← 목록으로 복귀` 흐름을 따른다.

---

## 2. 목표 UX 명세 (Gmail-Style 2-Pane + 라벨 상태 통합)

### 2.1 전체 레이아웃 (2단 구조)

```text
+--------------------+------------------------------------------------------------------+
| Topbar (48px)      | Guard Control Tower   [workspace]    [SSE] [Pending] [Blocked]   |
+--------------------+------------------------------------------------------------------+
| [ + 새 메시지 ]     |  라벨 · DEV (5)                                                  |
|                    |  ┌────────────────────────────────────────────────────────────┐  |
| 메일함              |  │ ● DEV(a1b2c3) RUNNING · DENY 0   ● DEV(d4e5f6) IDLE        │  |
|  📥 받은 편지함     |  └────────────────────────────────────────────────────────────┘  |
|  ⚠️ 승인 대기   2  |                                                                  |
|  🔵 진행 중     4  |  [승인대기]  Gmail UX 구현 요청           PLAN → DEV    3  방금   |
|                    |  [진행중]   계약 검사기 보완              REVIEW → PLAN 2  10분전 |
| 라벨               |  [완료]     토큰 락 적용                  PLAN → DEV    4  1시간전 |
|  ○ PLAN            |                                                                  |
|  ● DEV        2    |  ──────────────────────────────────────────────────────────────  |
|  ● TEST       1    |  * 행 클릭 시 우측 메인 전체가 스레드 상세 화면으로 전환           |
|  ○ REVIEW          |  * 상단 툴바: [ ← 받은 편지함 ]                [ 이전 ] [ 다음 ]  |
+--------------------+------------------------------------------------------------------+
```

### 2.2 좌측 사이드바 (`SidebarPane.vue`) — `메일함` + `라벨` 2개 섹션만 유지

1. **별도 `활성 세션` 섹션 제거**
   - 좌측 사이드바는 `[ + 새 메시지 ]` → `메일함` → `라벨` 구조만 유지한다.
2. **라벨 항목에 세션 활성 상태 통합**
   - 각 모드 라벨(`PLAN`, `DEV`, `TEST`, `REVIEW`)의 앞쪽 인디케이터(점)와 우측 카운트로 활성 세션 상태를 즉시 표현한다:
     - **활성 세션 없음**: 비활성 인디케이터(`bg-fg-muted` 또는 빈 원 아이콘), 카운트 미표시.
     - **활성 세션 있음 (차단 없음)**: 활성 인디케이터(`bg-status-active`), 우측에 해당 모드의 활성 세션 수 표시.
     - **활성 세션 중 차단 발생 (`violation_count > 0` 또는 `state === 'BLOCKED'`)**: 경고 인디케이터(`bg-status-blocked`), 우측에 세션 수 강조(`text-status-blocked`).
   - 모드명 비교는 대소문자를 무시(`sess.mode.toLowerCase() === mode.toLowerCase()`)한다.
3. **좌측 클릭 동작 (항상 목록 뷰로 전환)**
   - `메일함` 또는 `라벨` 항목을 클릭하면 현재 열려 있는 스레드 상세(`selectedRootId`)나 세션 상세(`selectedSessionId`)를 닫고, **해당 뷰의 목록 화면(`list`)** 으로 즉시 전환한다.

### 2.3 우측 메인 영역 — 단일 영역 3-상태 전환 (`list` | `thread` | `session`)

`AppShell.vue`에서 3단 `<section class="w-thread-list">`를 제거하고, 우측 `<main>` 단일 영역에서 아래 3가지 뷰 중 하나를 렌더링한다.

| 메인 뷰 상태 | 조건 | 렌더링 컴포넌트 |
| :--- | :--- | :--- |
| **`session`** | `selectedSessionId !== null` | `SessionDetailPane.vue` |
| **`thread`** | `selectedRootId !== null` | `ThreadDetailPane.vue` |
| **`list`** (기본) | 둘 다 `null` | `ThreadListPane.vue` |

#### A. 목록 뷰 (`ThreadListPane.vue`)
1. **뷰 헤더**: 현재 뷰 제목(`받은 편지함`, `승인 대기`, `진행 중`, `라벨 · DEV`) + 표시 건수(`threads.length`).
2. **컴팩트 세션 상태 스트립 (Session Strip)**
   - 현재 뷰에 해당하는 활성 세션이 **1개 이상일 때만** 뷰 헤더 바로 아래에 1줄 칩 스트립으로 표시한다 (0개면 영역 자체를 숨김):
     - `라벨` 뷰 (`toModeFilter !== ''`): 해당 모드와 일치하는 활성 세션만 표시.
     - `메일함` 뷰 (`toModeFilter === ''`): 전체 활성 세션 표시.
   - 각 세션 칩 내용: `[상태 점] [MODE(shortId)] [STATE] [DENY N (0 초과 시)]`
   - 세션 칩 클릭 시 `selectSession(session.id)` emit → 우측 메인 영역이 `SessionDetailPane`으로 전환되어 정책 룰 조회 및 DENY 초기화 수행(1:N 다중 세션 완전 지원).
3. **Gmail형 1행 1스레드 와이드 리스트**
   - 우측 전체 폭을 활용해 각 스레드를 1행(`flex items-center gap-3 px-4 py-2.5`)으로 깔끔하게 표시한다:
     - 좌측 고정: 상태 배지 (`StatusBadge`)
     - 중앙 가변(`min-w-0 flex-1`): 제목 (`subject`, 1줄 truncate)
     - 우측 메타(`shrink-0`): `FROM → TO`, 메시지 수(`MessageSquare` + `message_count`), `root_id` (또는 상대 시간)

#### B. 스레드 상세 뷰 (`ThreadDetailPane.vue`)
1. **상단 내비게이션 바 추가**
   - 좌측: **`← <현재 뷰 이름>`** 버튼 (`back` emit → `threadStore.clearSelection()`으로 목록 복귀).
   - 우측: **`이전` / `다음`** 버튼 (`prevRootId`, `nextRootId`가 있을 때 활성화, 클릭 시 `navigate(rootId)` emit → 목록으로 나가지 않고 연속 검토·승인 가능).
2. **본문 영역**: 기존 메시지 타래 / 공유 보드 / Git Diff 탭 및 액션 버튼(`승인`, `반려`, `완료 처리`, `작업 취소`)을 우측 전체 폭으로 그대로 유지한다.

#### C. 세션 상세 뷰 (`SessionDetailPane.vue`)
1. **상단 내비게이션 바 추가**
   - 좌측: **`← <현재 뷰 이름>`** 버튼 (`back` emit → `sessionStore.clearSelection()`으로 목록 복귀).
2. **본문 영역**: 기존 세션 메타, 이벤트 로그(`ALL`/`DENY` 필터), 적용 정책 룰(`PolicyRuleList`), `DENY 카운트 초기화` 기능을 100% 유지한다.

---

## 3. 계약·아키텍처 영향도 및 불변식

### 3.1 백엔드 및 스토어 계약
- **백엔드 (`internal/adapters/web/**`)**: **변경 없음**.
- **`web/src/contract/{schema,api,store}.ts`**: **변경 없음**. 기존 `useThreadStore`, `useSessionStore`의 모든 메서드(`setBoxFilter`, `setToModeFilter`, `selectThread`, `clearSelection`, `selectSession` 등)를 그대로 활용한다.

### 3.2 PLAN 소유 컴포넌트 계약 갱신 (`web/src/contract/components.ts`)
Stage 0 (`PLAN`)에서 아래 인터페이스 계약을 확정한다. DEV는 모든 대상 컴포넌트에서 해당 계약을 `defineProps<...>()` / `defineEmits<...>()`로 직접 소비해야 한다.

- **`SidebarPaneProps` / `SidebarPaneEmits`**:
  - `SidebarPaneProps`: `overview`, `boxFilter`, `toModeFilter`, `sessions` (라벨 활성 점·카운트 계산용), `labelModes?`. (`selectedSessionId` 제거)
  - `SidebarPaneEmits`: `compose`, `selectBox`, `selectLabel`. (`selectSession` 제거)
- **`ThreadListPaneProps` / `ThreadListPaneEmits`**:
  - `ThreadListPaneProps`: `viewTitle`, `threads`, `loading`, `activeSessions?: SessionView[]`. (`selectedRootId`는 2단 목록 뷰에서 필수 아님 — 필요 시 optional 유지)
  - `ThreadListPaneEmits`: `selectThread: [rootId: string]`, `selectSession: [sessionId: string]`.
- **`ThreadDetailPaneProps` / `ThreadDetailPaneEmits`** (신규 계약화):
  - `ThreadDetailPaneProps`: `thread`, `loading`, `actionPendingId`, `error`, `backLabel?: string`, `prevRootId?: string | null`, `nextRootId?: string | null`.
  - `ThreadDetailPaneEmits`: `back: []`, `navigate: [rootId: string]`, `approve`, `reject`, `cancel`, `resolve`, `openFile`.
- **`SessionDetailPaneProps` / `SessionDetailPaneEmits`** (신규 계약화):
  - `SessionDetailPaneProps`: `session`, `policy`, `loading`, `resetting?: boolean`, `error`, `backLabel?: string`.
  - `SessionDetailPaneEmits`: `back: []`, `resetViolations: [sessionId: string]`.

### 3.3 디자인 토큰 불변식 (`web/src/styles/tokens.css`)
- 새 원시 색상·인라인 스타일·`<style>` 블록·임의 대괄호 값 추가 금지.
- 기존 `@theme` 토큰(`bg-status-active`, `bg-status-blocked`, `bg-fg-muted`, `bg-surface`, `bg-surface-hover`, `bg-surface-active` 등)만으로 라벨 활성 점과 세션 스트립을 표현한다.

---

## 4. 단계별 구현 계획

역할 분리 정책(`guard-policy.yaml`)에 따라 **PLAN → DEV → TEST → REVIEW** 순서로 진행한다.

### Stage 0: 컴포넌트 계약 확정 (`PLAN`)
- **Targets**: `web/src/contract/components.ts`
- **작업 내용**: 3.2절의 `SidebarPane`, `ThreadListPane`, `ThreadDetailPane`, `SessionDetailPane` Props/Emits 인터페이스 정의 및 갱신.
- **완료 기준**: 계약 문법 오류 없음 (DEV 구현 전 `App.vue` 등 기존 컴포넌트와 일시적 타입 차이 발생 가능 — Stage 1에서 일괄 정합).

### Stage 1: 2단 레이아웃 및 라벨-세션 통합 구현 (`DEV`)
- **Targets**:
  - `web/src/components/layout/AppShell.vue`
  - `web/src/components/layout/SidebarPane.vue`
  - `web/src/components/thread/ThreadListPane.vue`
  - `web/src/components/thread/ThreadDetailPane.vue`
  - `web/src/components/session/SessionDetailPane.vue`
  - `web/src/App.vue`
  - `internal/adapters/web/dist/**`
- **작업 내용**:
  1. `AppShell.vue`: 3단 `<section class="w-thread-list">` 제거, 좌측 `sidebar` + 우측 `main` 2단 구조로 단순화.
  2. `SidebarPane.vue`: `활성 세션` 섹션 제거, 라벨 항목에 활성 세션 인디케이터 점(활성/차단/비활성) 및 세션 수 표시.
  3. `ThreadListPane.vue`: 상단 컴팩트 세션 상태 스트립(칩 클릭 → `selectSession`) + Gmail형 1행 1스레드 와이드 리스트 구현.
  4. `ThreadDetailPane.vue`: 상단 `← <backLabel>` 및 `이전` / `다음` 내비게이션 툴바 추가.
  5. `SessionDetailPane.vue`: 상단 `← <backLabel>` 뒤로가기 버튼 추가.
  6. `App.vue`:
     - 단일 메인 뷰 전환(`session` → `thread` → `list`).
     - 좌측 `selectBox` / `selectLabel` 클릭 시 `threadStore.clearSelection()` + `sessionStore.clearSelection()` 후 필터 전환(항상 목록 뷰 복귀).
     - 현재 `threads` 배열에서 `selectedRootId` 기준 `prevRootId` / `nextRootId` computed 계산 후 `ThreadDetailPane`에 전달.
     - 현재 뷰에 맞는 `visibleActiveSessions` computed 계산 후 `ThreadListPane`에 전달.
  7. `make contract-check-frontend`, `make lint-frontend`, `make build-web-full` 실행.
- **완료 기준**: `make contract-check-frontend`, `make lint-frontend`, `make build-web-full` 모두 통과.

### Stage 2: 테스트 갱신 및 검증 (`TEST`)
- **Targets**: `web/src/App.test.ts`, `web/src/stores/stores.test.ts`
- **작업 내용**: 2단 전환(`list` ↔ `thread` ↔ `session`), 라벨 활성 인디케이터, 세션 스트립 진입, 이전/다음 스레드 이동, 뒤로가기 시나리오 검증.
- **완료 기준**: `make test-frontend` 전 항목 통과.

### Stage 3: 최종 리뷰 (`REVIEW`)
- `make review-web`, `make lint-frontend`, `make test-frontend` 통과 및 설계·계약·토큰 정합성 확인.

---

## 5. 수용 기준 및 핵심 테스트 시나리오

### 수용 기준 (Acceptance Criteria)
- [ ] 화면이 **2단(좌측 사이드바 + 우측 메인)** 으로 구성되며, 3단 고정 리스트 패널이 존재하지 않는다.
- [ ] 좌측 사이드바에 `활성 세션` 섹션이 없고, `메일함`과 `라벨` 2개 섹션만 표시된다.
- [ ] 실행 중인 세션이 있는 모드의 라벨에는 활성 점(차단 시 경고 점)과 세션 수가 표시되고, 세션이 없는 라벨은 비활성 점만 표시된다.
- [ ] 초기 진입 시 우측 전체 폭에 `받은 편지함` 1행 1스레드 목록이 표시된다.
- [ ] 스레드 행 클릭 시 우측 메인 전체가 스레드 상세로 전환되며, `← <뷰 이름>` 버튼 클릭 시 목록으로 복귀한다.
- [ ] 스레드 상세에서 `이전` / `다음` 버튼으로 인접 스레드로 바로 이동할 수 있다.
- [ ] 목록 상단 세션 칩 클릭 시 세션 상세(`SessionDetailPane`)로 전환되며, `← <뷰 이름>` 버튼으로 목록 복귀가 가능하다.
- [ ] 상세 화면이 열려 있는 상태에서 좌측 메일함 또는 라벨을 클릭하면 해당 목록 뷰로 즉시 전환된다.
- [ ] `make contract-check-frontend` 및 `make lint-frontend` 통과 (디자인 토큰/그림자 계약 위반 0건).
