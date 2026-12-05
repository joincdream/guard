# [web_gmail_navigation_ux_plan.md] `guard-web` Gmail 스타일 메일함·라벨 내비게이션 UX 설계서

- **작성일**: 2026-12-04
- **배경 문서**: [17_web_control_tower_frontend_design.md](../17_web_control_tower_frontend_design.md), [web_message_action_ux_plan.md](./web_message_action_ux_plan.md)
- **목적**: `guard-web`의 분산된 2중 필터 구조(좌측 메일함 + 중앙 리스트 상단 모드 바)를 Gmail과 동일한 **단일 좌측 내비게이션(메일함 + 라벨)** 구조로 통합하여, 일반 메일 클라이언트와 일치하는 직관적인 UX를 제공한다.

---

## 1. 문제 정의 (현재 UX의 어색한 요소)

현재 `guard-web`은 3단 메일 레이아웃(`AppShell.vue`)을 채택하고 있으나, 분류 체계가 두 곳에 분산되어 있어 일반 메일 클라이언트와 멘탈 모델이 어긋난다.

1. **내비게이션 이중화 (1단 메일함 + 2단 상단 모드 바)**
   - 1단(`SidebarPane.vue`)에 `메일함(승인 대기 / 진행 중 / 전체 스레드)`이 있고, 2단(`ThreadListPane.vue`, 폭 `360px`) 상단에 `ALL | PLAN | DEV | TEST | REVIEW` 가로 바가 별도로 존재한다.
   - 사용자가 현재 어떤 범위의 스레드를 보고 있는지 파악하려면 좌측 사이드바와 중앙 상단 두 곳을 동시에 확인해야 한다.
2. **리스트 헤더의 역할 혼선 및 확장성 한계**
   - 좁은 2단 리스트(`22.5rem`) 상단에 모드 버튼이 가로로 배치되어 있어, 추후 `guard-policy.yaml`의 커스텀 모드가 추가되면 줄바꿈되거나 레이아웃이 깨진다.
   - 메일 리스트 상단에는 1차 분류 탭 대신 **현재 보고 있는 메일함/라벨 제목과 건수**가 표시되는 것이 자연스럽다.
3. **진입 시 메일함 순서**
   - 현재 `메일함` 최상단이 `승인 대기`이고 `전체 스레드`가 맨 아래에 있어, Gmail의 `받은 편지함` 최상단 배치와 반대된다.

---

## 2. 목표 UX 명세 (Gmail-Style Navigation)

### 2.1 좌측 사이드바(`SidebarPane.vue`) 구조

```text
+----------------------------------+
|  [ + 새 메시지 ]                  |
|                                  |
|  메일함                           |
|   📥 받은 편지함                  |  ← box='all', to_mode='' (기본 진입 뷰)
|   ⚠️ 승인 대기               2    |  ← box='pending_approval', to_mode=''
|   🔵 진행 중                 4    |  ← box='active', to_mode=''
|                                  |
|  라벨                             |
|   🏷 PLAN                         |  ← box='all', to_mode='plan'
|   🏷 DEV                          |  ← box='all', to_mode='dev'
|   🏷 TEST                         |  ← box='all', to_mode='test'
|   🏷 REVIEW                       |  ← box='all', to_mode='review'
|                                  |
|  ▾ 활성 세션                 2    |  ← 접기/펼치기(collapsible) 지원
|   > DEV · abc12345     RUNNING   |
|   > TEST · def67890    IDLE      |
+----------------------------------+
```

#### 세부 구성 규칙
1. **메일함 섹션**
   - **`받은 편지함`** (`id: 'all'`): 최상단 배치, 기본 선택 상태. 전체 스레드를 표시한다.
   - **`승인 대기`** (`id: 'pending_approval'`): `overview.pending_approval_count` 카운트 표시 (1건 이상 시 `text-status-wait` 강조).
   - **`진행 중`** (`id: 'active'`): `overview.active_threads_count` 카운트 표시.
2. **라벨 섹션 (신규 이동)**
   - 기존 `ThreadListPane.vue` 상단의 `ALL | PLAN | DEV | TEST | REVIEW` 중 `ALL`을 제거하고, 각 모드를 **세로 라벨 항목**으로 배치한다.
   - 항목 패딩은 메일함보다 컴팩트하게(`py-1.5`) 유지해 좌측 세로 공간을 절약한다.
   - 아이콘(`Tag` 등 `lucide-vue-next` 아이콘) + 대문자 모드명(`PLAN`, `DEV`, `TEST`, `REVIEW`)으로 표기한다.
   - 향후 커스텀 모드 동적 연동 시 이 섹션에 세로로 자연스럽게 추가할 수 있다.
3. **활성 세션 섹션**
   - 메일함 + 라벨 추가로 세로 높이가 늘어나므로, 섹션 헤더 클릭으로 **접기/펼치기(기본 펼침)** 를 지원한다.

### 2.2 중앙 스레드 리스트(`ThreadListPane.vue`) 구조

- **상단 모드 바 제거**: 기존 `ALL | PLAN | DEV | TEST | REVIEW` 가로 버튼 바를 완전히 제거한다.
- **뷰 헤더(List Header) 추가**: 리스트 최상단에 현재 선택된 뷰 이름과 표시 건수를 한 줄로 표시한다.
  - 예: `받은 편지함` · `12`, `승인 대기` · `2`, `진행 중` · `4`, `라벨 · DEV` · `5`
  - 추후 검색창이나 정렬 드롭다운을 추가할 자리로도 활용 가능하다.

### 2.3 단일 선택(Single-Active) 내비게이션 규칙

Gmail과 동일하게 좌측의 **`메일함` 항목**, **`라벨` 항목**, **`활성 세션` 항목** 중 **항상 하나만 활성 강조(`bg-surface-active`)** 된다.

| 사용자 클릭 동작 | `boxFilter` | `toModeFilter` | `selectedSessionId` | 활성 강조 위치 |
| :--- | :--- | :--- | :--- | :--- |
| **받은 편지함** 클릭 | `'all'` | `''` | `null` | 메일함 → 받은 편지함 |
| **승인 대기** 클릭 | `'pending_approval'` | `''` | `null` | 메일함 → 승인 대기 |
| **진행 중** 클릭 | `'active'` | `''` | `null` | 메일함 → 진행 중 |
| **라벨 (`PLAN`/`DEV`/`TEST`/`REVIEW`)** 클릭 | `'all'` | `'<mode>'` | `null` | 라벨 → 해당 모드 |
| **활성 세션** 클릭 | *(유지)* | *(유지)* | `'<sessionId>'` | 활성 세션 → 해당 세션 |

> **설계 결정**:
> - 라벨 클릭 시 `boxFilter`를 `'all'`로 리셋하고 `toModeFilter`만 적용하므로, "승인 대기 + DEV" 같은 보이지 않는 잔여 교차 필터로 인해 목록이 비어 보이는 혼란을 원천 차단한다.
> - 라벨 매칭 기준은 기존 백엔드 API(`GET /api/threads?box=all&to_mode=<mode>`)를 그대로 사용하여 백엔드·계약 변경 없이 즉시 반영한다.

---

## 3. 계약·아키텍처 영향도 및 불변식

### 3.1 계약 및 백엔드 영향도
- **백엔드 (`internal/adapters/web/**`)**: 변경 없음. 기존 `GET /api/threads?box=...&to_mode=...` 엔드포인트와 `OverviewResponse`를 그대로 사용한다.
- **프론트엔드 계약 (`web/src/contract/**`)**:
  - `schema.ts`, `api.ts`, `store.ts`: **변경 없음**. 기존 `ThreadStoreContract`의 `boxFilter`, `toModeFilter`, `setBoxFilter(box)`, `setToModeFilter(mode)` 시그니처를 유지한다.
  - **`components.ts` (PLAN 확정 완료)**: `SidebarPaneProps`, `SidebarPaneEmits`, `ThreadListPaneProps`, `ThreadListPaneEmits`, `SidebarBoxItem`, `DEFAULT_LABEL_MODES`를 PLAN 소유 계약으로 정의하였다. DEV는 해당 타입을 직접 `import`하여 `defineProps<...>()`, `defineEmits<...>()`에 적용해야 하며 그림자 인터페이스를 재선언하지 않는다.
  - 단일 요청으로 뷰를 전환하기 위해 `useThreadStore.ts` 내부에서:
    - `setBoxFilter(box)` 호출 시 `boxFilter.value = box`, `toModeFilter.value = ''`로 동기 설정 후 `fetchThreads()` 1회 호출.
    - `setToModeFilter(mode)` 호출 시 `toModeFilter.value = mode`, `boxFilter.value = 'all'`로 동기 설정 후 `fetchThreads()` 1회 호출.
  - 이를 통해 스토어 계약 변경 없이도 **이중 API 요청(2회 fetch)을 방지**하고 단일 선택 규칙을 스토어 레벨에서 일관되게 보장한다.

### 3.2 디자인 토큰 불변식 (`web/src/styles/tokens.css`)
- 모든 컴포넌트는 `@theme` 시맨틱 토큰(`bg-surface`, `bg-surface-hover`, `bg-surface-active`, `text-fg-primary`, `text-fg-secondary`, `text-fg-muted`, `border-border-subtle` 등)만 사용한다.
- 원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`, 임의 대괄호 값(`[...]`), `<style>` 블록을 금지한다.

---

## 4. 단계별 구현 계획

역할 분리 정책(`guard-policy.yaml`)에 따라 PLAN 단계에서 `web/src/contract/components.ts` 계약을 확정했으며, 이후 구현·검증은 **DEV → TEST → REVIEW** 순서로 진행한다.

### Stage 1: 프론트엔드 리팩토링 및 임베드 빌드 (`DEV`)
- **Targets**:
  - `web/src/stores/useThreadStore.ts`
  - `web/src/components/layout/SidebarPane.vue`
  - `web/src/components/thread/ThreadListPane.vue`
  - `web/src/App.vue`
  - `internal/adapters/web/dist/**` (빌드 산출물 동기화)
- **작업 내용**:
  1. `useThreadStore.ts`:
     - `setBoxFilter(box)` 실행 시 `toModeFilter.value = ''` 초기화 후 `fetchThreads()` 1회 호출.
     - `setToModeFilter(mode)` 실행 시 `boxFilter.value = 'all'` 설정 후 `fetchThreads()` 1회 호출.
  2. `SidebarPane.vue`:
     - `web/src/contract/components.ts`에서 `SidebarPaneProps`, `SidebarPaneEmits`, `SidebarBoxItem`, `DEFAULT_LABEL_MODES`를 import해 `defineProps<SidebarPaneProps>()` / `defineEmits<SidebarPaneEmits>()`로 소비.
     - `boxes` 순서 및 라벨 변경: `받은 편지함` (`all`) → `승인 대기` (`pending_approval`) → `진행 중` (`active`).
     - 메일함 활성 조건을 `boxFilter === item.id && toModeFilter === '' && selectedSessionId === null`로 명확화.
     - `라벨` 섹션 추가 (`labelModes ?? DEFAULT_LABEL_MODES`), 활성 조건: `toModeFilter === mode && selectedSessionId === null`.
     - `활성 세션` 섹션 접기/펼치기 토글 상태(`sessionsExpanded`, 기본 `true`) 추가.
  3. `ThreadListPane.vue`:
     - `web/src/contract/components.ts`에서 `ThreadListPaneProps`, `ThreadListPaneEmits`를 import해 `defineProps<ThreadListPaneProps>()` / `defineEmits<ThreadListPaneEmits>()`로 소비.
     - 상단 모드 필터 버튼 바 및 `changeToMode` emit 제거.
     - 상단 헤더에 `viewTitle`과 `threads.length` 카운트 표시.
  4. `App.vue`:
     - `SidebarPane`에 `to-mode-filter` 전달 및 `@select-label="handleSelectLabel"` 연결 (`sessionStore.clearSelection()` + `threadStore.setToModeFilter(mode)`).
     - `ThreadListPane`의 `@change-to-mode` 제거, 현재 `boxFilter`/`toModeFilter` 기반 `currentListTitle` computed 전달 (`받은 편지함`, `승인 대기`, `진행 중`, `라벨 · <MODE>`).
  5. `make contract-check-frontend`, `make lint-frontend`, `make build-web-full` 실행.
- **완료 기준**: `make contract-check-frontend` 통과, `make lint-frontend` 통과, `make build-web-full` 성공.

### Stage 2: 단위 및 컴포넌트 테스트 갱신 (`TEST`)
- **Targets**:
  - `web/src/stores/stores.test.ts`
  - `web/src/App.test.ts`
- **작업 내용**:
  - 아래 5절의 테스트 시나리오를 반영하여 기존 테스트 갱신 및 신규 케이스 추가.
  - `make test-frontend` 실행 및 전 항목 통과 확인.

### Stage 3: 정적·의미론적 리뷰 (`REVIEW`)
- `make review-web` 및 `make lint-frontend` 실행.
- 디자인 토큰 하드코딩 0건 및 계약 파일 무변경 확인.

---

## 5. 수용 기준 및 테스트 시나리오

### 수용 기준 (Acceptance Criteria)
- [ ] 초기 진입 시 좌측 메일함 최상단의 **`받은 편지함`** 이 활성화되고 전체 스레드가 표시된다.
- [ ] 중앙 스레드 리스트(`ThreadListPane`) 상단에 `ALL | PLAN | DEV | TEST | REVIEW` 가로 바가 존재하지 않고, 현재 뷰 제목과 스레드 개수가 표시된다.
- [ ] 좌측 `라벨`에서 `DEV` 클릭 시 `listThreads({ box: 'all', to_mode: 'dev' })`가 **1회** 호출되며, 좌측 활성 표시는 `라벨 > DEV`에만 표시된다.
- [ ] `라벨 > DEV` 선택 상태에서 `승인 대기` 클릭 시 `listThreads({ box: 'pending_approval' })`가 **1회** 호출(`to_mode` 미포함)되며, 활성 표시는 `메일함 > 승인 대기`로 이동한다.
- [ ] 좌측 `활성 세션` 헤더 클릭 시 세션 목록이 접히고 펼쳐진다.
- [ ] `web/src/**/*.vue`에 원시 색상, 인라인 `style=`, `<style>` 블록이 0건이다.

### 핵심 테스트 시나리오
1. **기본 진입**: `App` 마운트 시 `받은 편지함`이 최상단에 렌더링되고, 리스트 헤더에 `받은 편지함`이 표시된다.
2. **라벨 선택 전환**: `라벨` 섹션의 `DEV` 클릭 → `GET /api/threads?box=all&to_mode=dev` 호출, 리스트 헤더가 `라벨 · DEV`로 변경, `받은 편지함` 활성 해제.
3. **라벨 → 메일함 복귀**: `DEV` 라벨 활성 상태에서 `승인 대기` 클릭 → `toModeFilter`가 `''`로 초기화되어 `box: 'pending_approval'`만 전달.
4. **세션 선택 → 라벨/메일함 복귀**: 활성 세션 클릭 시 우측 `SessionDetailPane` 표시 및 메일함/라벨 활성 해제 → 이후 라벨 클릭 시 `selectedSessionId`가 해제되고 해당 라벨 스레드 표시.
5. **활성 세션 접기/펼치기**: `활성 세션` 헤더 토글 시 세션 카드 목록 숨김/복원.
