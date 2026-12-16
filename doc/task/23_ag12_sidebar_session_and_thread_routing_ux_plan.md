# [AG-12] 사이드바 활성 세션 ID 정리 및 스레드 목록 핸드오프 라우팅(`From → To`) 시인성 개선 작업 계획

- **Jira 티켓**: `AG-12` — `[Guard Web] 사이드바 활성 세션 ID 정리 및 스레드 목록 핸드오프 라우팅(From→To) 시인성 개선`
- **작성일**: 2026-12-16 (초안: 2026-12-13)
- **작성 모드**: `PLAN`
- **상태**: **완료** (`PLAN` → `DEV` → `TEST` → `REVIEW` `FINAL APPROVED`, 결함 0건 · Frontend 126/126 PASS · `make review-web` / `make lint-frontend` / `make build-web-full` PASS)
- **최종 리뷰 리포트**: [`doc/review/ag12_sidebar_and_routing_ux_final_review.md`](../review/ag12_sidebar_and_routing_ux_final_review.md) (스레드 `hnd-20261216-cca1e422`)
- **영향 범위**: Web Frontend 전용 (`web/src/utils/`, `web/src/components/layout/`, `web/src/components/thread/`, `web/src/components/*.test.ts`)
- **계약 / 백엔드 변경**: **없음** (기존 `web/src/contract/**` 및 Go 백엔드 REST/SSE API 100% 재사용)

---

## 1. 배경 및 목표 (Background & Goals)

### 1.1 현재 문제점
1. **좌측 사이드바 활성 세션 ID 노이즈 (`web/src/components/layout/SidebarPane.vue:139-141`)**
   - 현재 사이드바 폭(`--spacing-sidebar: 15rem`, 240px) 내에서 활성 세션 항목이 항상 `{{ sess.mode.toUpperCase() }} · {{ sess.id.slice(0, 8) }}` 형태로 8자리 랜덤 hex 세션 ID를 노출한다.
   - 대부분의 워크스페이스에서는 모드(`PLAN`, `DEV`, `TEST`, `REVIEW`)당 1개의 세션만 실행되므로 hex ID는 의미 없는 시각적 노이즈가 되며, 우측의 `DENY N` 배지 및 `WORKING`/`IDLE` 상태 텍스트와 좁은 공간을 다투어 잘림(truncation)을 유발한다.
2. **스레드 목록 핸드오프 라우팅(`From → To`) 시인성 부족 (`web/src/components/thread/ThreadListPane.vue:110-122`)**
   - 현재 각 스레드 행의 배치 순서는 `[상태 배지] → [제목(flex-1)] → [From → To (hidden sm:flex)] → [메시지 수] → [root_id]`이다.
   - `From → To` 라우팅 정보가 우측 끝에 일반 보조 텍스트(`text-fg-secondary`)로 작게 배치되어 있고 좁은 뷰포트(`hidden sm:flex`)에서는 숨겨진다. 행마다 제목 길이나 상태 배지 너비에 따라 시각적 주목도가 떨어져 어떤 모드에서 어떤 모드로 전달된 핸드오프인지 한눈에 스캔하기 어렵다.

### 1.2 목표 (Goals)
1. **사이드바 활성 세션 라벨 정리**: 모드당 활성 세션이 1개일 때는 모드명(`PLAN`, `DEV`, `TEST`, `REVIEW`)만 표시하고, 동일 모드가 2개 이상 동시에 실행 중일 때만 결정적 순번(`DEV #1`, `DEV #2`)으로 구분한다. 원본 세션 ID와 PID는 호버 `title` 툴팁 및 `SessionDetailPane` 상세 헤더에서만 유지한다.
2. **스레드 목록 `From → To` 라우팅 시인성 강화**: `From → To` 라우팅을 `[상태 배지]` 바로 옆(제목 앞) 고정 폭 위치로 이동하고, 시맨틱 디자인 토큰 기반 라우팅 필/배지(`border-border-subtle`, `bg-canvas`, `font-mono`, `font-semibold`, 상태 연계 수신 모드 강조 톤)로 모든 뷰포트에서 세로 정렬된 상태로 항상 표시한다.
3. **디자인 토큰 계약 100% 준수**: `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰과 표준 Tailwind 유틸리티만 사용하며, `make contract-check-frontend` 위반 0건을 보장한다.

### 1.3 제외 범위 (Out of Scope)
- 백엔드 REST/SSE 스키마 및 `web/src/contract/**` 계약 변경
- `SessionListPane.vue`(메인 영역 전체 세션 카드 그리드) 및 `SessionDetailPane.vue`(상세 헤더)의 세션 ID 표시 형식 변경
- `ThreadDetailPane.vue` / `MessageCard.vue` 내부 메시지 카드의 라우팅 레이아웃 변경

---

## 2. 상세 설계 (Detailed Design)

### 2.1 사이드바 활성 세션 표시 규칙 (`web/src/utils/format.ts`, `SidebarPane.vue`)

#### 1) 순수 헬퍼 함수 설계 (`web/src/utils/format.ts`)
사이드바 라벨 계산과 툴팁 포맷 로직을 컴포넌트 템플릿에서 분리해 단위 테스트 가능한 순수 함수로 구현한다.

```ts
function parseTimestampMs(raw: string | undefined): number | null {
  const trimmed = raw?.trim() ?? '';
  if (trimmed === '') {
    return null;
  }
  const parsed = Date.parse(trimmed);
  return Number.isNaN(parsed) ? null : parsed;
}

export function buildSidebarSessionLabels(sessions: readonly SessionView[]): Map<string, string> {
  const byMode = new Map<string, SessionView[]>();
  for (const sess of sessions) {
    const modeKey = sess.mode.trim().toUpperCase() || 'UNKNOWN';
    const list = byMode.get(modeKey);
    if (list) {
      list.push(sess);
    } else {
      byMode.set(modeKey, [sess]);
    }
  }

  const labels = new Map<string, string>();
  for (const [modeKey, group] of byMode.entries()) {
    if (group.length === 1) {
      labels.set(group[0].id, modeKey);
      continue;
    }
    // SSE 갱신으로 sessions 배열 순서가 변하더라도 #1/#2 번호가 뒤바뀌지 않도록
    // 불변 기준(created_at epoch ms 오름차순 -> 파싱 불가 시 뒤로 -> id 사전순)으로 결정적 순번을 부여한다.
    const sorted = [...group].sort((a, b) => {
      const aMs = parseTimestampMs(a.created_at);
      const bMs = parseTimestampMs(b.created_at);
      if (aMs !== null && bMs !== null && aMs !== bMs) {
        return aMs - bMs;
      }
      if (aMs !== null && bMs === null) {
        return -1;
      }
      if (aMs === null && bMs !== null) {
        return 1;
      }
      return a.id.localeCompare(b.id);
    });
    sorted.forEach((sess, idx) => {
      labels.set(sess.id, `${modeKey} #${idx + 1}`);
    });
  }
  return labels;
}

export function formatSessionTooltip(sess: SessionView): string {
  const mode = sess.mode.trim().toUpperCase() || 'UNKNOWN';
  const sid = sess.id.trim();
  const base = sid !== '' ? `${mode} · ${sid}` : mode;
  return sess.pid > 0 ? `${base} (PID ${sess.pid})` : base;
}
```

#### 2) 결정적 순번 및 표시 원칙
- **단일 세션 (모드당 1개)**: `PLAN`, `DEV`, `TEST`, `REVIEW` (공백·대소문자 혼재 예: `dev` / `DEV `는 대문자 정규화로 동일 모드 집계; 빈 모드는 `UNKNOWN`).
- **복수 세션 (동일 모드 2개 이상)**: `Date.parse(created_at)` 기준 epoch ms 오름차순(타임존 오프셋·소수점 초 자릿수 차이에 안전) → 동률 또는 타임스탬프 누락 시 `id` 사전순으로 정렬해 `DEV #1`, `DEV #2` 부여.
- **렌더링 순서 보존**: `SidebarPane.vue`의 `v-for="sess in sessions"` 자체 순서는 스토어에서 내려온 순서를 그대로 유지하며, 라벨만 `computed(() => buildSidebarSessionLabels(props.sessions))`로 조회한다(`sessionLabels.get(sess.id) ?? (sess.mode.trim().toUpperCase() || 'UNKNOWN')`).
- **원본 ID 접근성**: 각 세션 `<button>`에 `:title="formatSessionTooltip(sess)"`를 부착해 마우스 호버 시 전체 세션 ID와 PID(유효한 `pid > 0`인 경우)를 확인할 수 있게 하고, 클릭 시 진입하는 `SessionDetailPane.vue` 헤더(`MODE · <full-id>`)는 기존대로 유지한다.

#### 3) Before / After 예시 (`SidebarPane.vue`)

| 상황 | Before | After | 툴팁 (`title`) |
| :--- | :--- | :--- | :--- |
| `dev` 1개, `review` 1개 | `DEV · a1b2c3d4`, `REVIEW · e5f6g7h8` | `DEV`, `REVIEW` | `DEV · a1b2c3d4 (PID 12345)` |
| `dev` 2개, `test` 1개 | `DEV · a1b2c3d4`, `DEV · 99aa88bb`, `TEST · 11223344` | `DEV #1`, `DEV #2`, `TEST` | 각 원본 ID + PID 표시 |
| `pid: 0` 세션 | `DEV · a1b2c3d4` | `DEV` | `DEV · a1b2c3d4` |

---

### 2.2 스레드 목록 `From → To` 라우팅 시인성 개선 (`ThreadListPane.vue`)

#### 1) 행(Row) 레이아웃 재배치

```text
Before:
[ 상태 배지 ]  [ 제목 (flex-1 truncate) ................... ]  [ DEV -> REVIEW (hidden sm:flex) ]  [ 💬 3 ]  [ root_id ]

After:
[ 상태 배지 (w-20) ]  [ DEV → REVIEW (w-36 sm:w-40 pill, 항상 표시) ]  [ 제목 (flex-1 truncate) ........ ]  [ 💬 3 ]  [ root_id (hidden md:inline) ]
```

#### 2) 디자인 토큰 및 계약 준수 상세
`web/scripts/contract-check.mjs`는 **원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`, 임의 대괄호 값(`w-[...]`, `min-w-[...]`), `<style>` 블록을 전면 금지**한다. 따라서 아래 표준 Tailwind 폭 클래스와 `tokens.css` 시맨틱 토큰만 사용한다.

1. **상태 배지 래퍼**:
   - `class="w-20 shrink-0"` — `승인 대기` / `진행 중` / `종료됨` 배지 너비 차이를 흡수해 바로 우측 라우팅 필의 시작선을 전 행에서 수직 정렬한다.
2. **라우팅 필 (`From → To`)**:
   - 기존 `hidden sm:flex` 제거 → 모든 화면 크기에서 항상 표시.
   - 컨테이너 클래스:
     `inline-flex w-36 shrink-0 items-center justify-center gap-1.5 rounded-badge border border-border-subtle bg-canvas px-2.5 py-0.5 font-mono text-code font-semibold sm:w-40`
   - 발신 모드(`From`):
     `<span class="truncate text-fg-secondary" :title="formatNodeTooltip(thread.latest_from)">{{ formatNodeLabel(thread.latest_from) }}</span>`
   - 화살표 아이콘:
     `<ArrowRight class="h-3 w-3 shrink-0 text-fg-muted" />`
   - 수신 모드(`To`) 3단계 시맨틱 강조 톤(상태 배지 `wait`/`idle`/`info`와 1:1 정합):
     - `thread.has_pending_approval` → `text-status-wait` (승인 대기 — 최우선 시선 집중)
     - `thread.thread_status === 'closed'` → `text-fg-secondary` (종료됨 — 차분한 완료 톤)
     - 그 외 (`open`) → `text-status-info` (진행 중 — 활성 수신 대상 강조)
     - `<span class="truncate" :class="routingTargetClass(thread)" :title="formatNodeTooltip(thread.latest_to)">{{ formatNodeLabel(thread.latest_to) }}</span>`
3. **제목 및 우측 메타**:
   - 제목: `<p class="min-w-0 flex-1 truncate text-body font-medium text-fg-primary">{{ thread.subject }}</p>`
   - 메시지 수: 기존 유지 (`flex shrink-0 items-center gap-1 font-mono text-code text-fg-muted`)
   - `root_id`: 좁은 뷰포트에서 `[상태 배지] + [From → To] + [제목]` 가독성이 압박받지 않도록 `hidden shrink-0 font-mono text-code text-fg-muted md:inline`으로 보조 메타 접힘 처리(데스크톱에서는 기존과 동일하게 노출, DOM 텍스트 유지).

---

## 3. 불변식 및 엣지 케이스

| 항목 | 보장 규칙 |
| :--- | :--- |
| **순번 결정성 (SSE 안전)** | SSE 갱신으로 `sessions` 배열 순서가 변경되어도 동일 모드 세션의 `#1`/`#2` 라벨이 뒤바뀌지 않는다 (`Date.parse(created_at)` 오름차순 → `id` 사전순). |
| **타임스탬프 포맷 내성** | `created_at`에 타임존 오프셋(`+09:00` vs `Z`)이나 소수점 자릿수 차이가 섞여 있어도 `Date.parse()` epoch ms 비교로 정확한 시간순 정렬을 보장한다. 파싱 불가/빈 값은 유효 타임스탬프 뒤로 배치한다. |
| **모드 정규화** | `dev`, `DEV`, ` dev `는 모두 `DEV` 동일 그룹으로 집계되며, 빈 문자열은 `UNKNOWN`으로 안전 폴백한다. |
| **PID 누락 방어** | `sess.pid <= 0`인 경우 툴팁에 `(PID 0)`을 출력하지 않고 `${MODE} · ${ID}`만 표시한다. |
| **라우팅 항상 표시 & 제목 보호** | `From → To` 라우팅 필은 어떤 뷰포트에서도 `hidden`으로 숨겨지지 않으며, 좁은 화면에서는 `w-36` + `root_id`의 `hidden md:inline` 조합으로 제목 영역을 보호한다. |
| **시각 위계 정합성** | 종료 스레드(`closed`)의 수신 모드(`To`)는 `text-fg-secondary`로 낮춰 `진행 중`(`text-status-info`)·`승인 대기`(`text-status-wait`)와 명확히 구분한다. |
| **디자인 토큰 계약** | 모든 변경 컴포넌트는 `make contract-check-frontend` 위반 0건을 통과해야 한다. |

---

## 4. 수정 대상 파일 (File-by-File Plan)

| 구분 | 파일 경로 | 변경 내용 |
| :---: | :--- | :--- |
| **[MODIFY]** | `web/src/utils/format.ts` | `buildSidebarSessionLabels()`, `formatSessionTooltip()` 순수 유틸 함수 추가 |
| **[MODIFY]** | `web/src/components/layout/SidebarPane.vue` | `sessionLabels` computed 적용, hex ID 제거 및 `#1/#2` 순번 표시, `:title` 툴팁 부착 |
| **[MODIFY]** | `web/src/components/thread/ThreadListPane.vue` | `[상태 배지]`(`w-20`) 바로 옆 고정 폭(`w-36 sm:w-40`) 라우팅 필 배치, `hidden sm:flex` 제거, 3단계 시맨틱 수신 톤(`routingTargetClass`), `root_id` `hidden md:inline` 적용 |
| **[NEW]** | `web/src/components/ag12_sidebar_and_routing_ux.test.ts` | 사이드바 라벨·결정적 순번·타임존/PID 엣지 케이스·툴팁 및 스레드 목록 라우팅 DOM 순서·가시성·3단계 톤 클래스 단위 테스트 |
| **[MODIFY]** | `web/src/App.test.ts`, `web/src/components/ag4_activity.test.ts`, `web/src/components/ag6_ia_redesign.test.ts` | AG-12 사이드바 hex ID 미노출(`:title` 툴팁 이동) 기준 기존 셀렉터 회귀 정비 완료 |

---

## 5. 검증 계획 및 완료 기준 (Verification & Acceptance Criteria)

### 5.1 단위·컴포넌트 테스트 시나리오 (`ag12_sidebar_and_routing_ux.test.ts`)
1. **유틸 순수 함수 (`buildSidebarSessionLabels`, `formatSessionTooltip`)**:
   - 모드당 1개 세션 → `PLAN`, `DEV`, `TEST` (순번 없음).
   - 동일 모드 복수 세션 → `created_at` 오름차순 `#1`, `#2` 부여, 입력 배열 역순 전달 시에도 동일 ID에 동일 번호 유지.
   - 타임존 오프셋 혼재(`2026-12-16T01:00:00Z` vs `2026-12-16T09:30:00+09:00`, 후자가 30분 빠름) → epoch ms 기준 정확한 `#1`/`#2` 부여.
   - 동률 `created_at` 또는 누락/비정상 `created_at` → `id` 사전순 결정적 타이브레이크.
   - 대소문자/공백 혼재(`dev`, ` DEV `) → 동일 `DEV` 그룹 집계; 빈 모드 → `UNKNOWN`.
   - `formatSessionTooltip`: `pid > 0` 시 `DEV · <id> (PID <pid>)`, `pid === 0` 시 `DEV · <id>`.
2. **`SidebarPane.vue` 렌더링**:
   - 단일 모드 세션 렌더링 시 `DEV`만 표시되고 hex ID(`a1b2c3d4`)는 버튼 텍스트에 노출되지 않으며, `title` 속성에는 원본 ID와 PID가 포함됨을 검증.
   - 동일 모드 2개 세션 렌더링 시 `DEV #1`, `DEV #2` 표시 및 `DENY`/`WORKING`/`IDLE` 상태 표시 유지 검증.
3. **`ThreadListPane.vue` 렌더링**:
   - 각 스레드 행 내부 DOM 순서가 `[상태 배지]` → `[From → To 라우팅 필]` → `[제목]` 순임을 검증.
   - 라우팅 필에 `hidden` 클래스가 없고, `border-border-subtle`, `bg-canvas`, `font-mono`, `font-semibold` 토큰 클래스가 적용됨을 검증.
   - 수신 모드(`To`) 톤 분기 검증: `has_pending_approval: true` → `text-status-wait`, `thread_status: 'open'`(미대기) → `text-status-info`, `thread_status: 'closed'` → `text-fg-secondary`.
   - `latest_from` / `latest_to`에 `title` 툴팁(`formatNodeTooltip`)이 유지됨을 검증.

### 5.2 자동화 품질 게이트
```bash
make lint-frontend
make contract-check-frontend
make test-frontend
make build-web-full
make review-web
```

### 5.3 완료 기준 (Acceptance Criteria)
- [x] 사이드바 활성 세션이 모드당 1개일 때 hex 세션 ID 없이 모드명만 표시되고, 동일 모드 2개 이상 시 `created_at` 기준 `#1`, `#2` 순번으로 결정적으로 구분된다.
- [x] 사이드바 세션 호버 시 원본 세션 ID(및 유효 PID) 툴팁이 표시되며, `SessionDetailPane` 상세 헤더에서는 원본 ID가 유지된다.
- [x] 스레드 목록에서 `From → To` 핸드오프 라우팅이 `[상태 배지]` 바로 옆(제목 앞) 고정 폭 위치에 라우팅 배지 형태로 항상 표시되며, 상태(`승인 대기`/`진행 중`/`종료됨`)에 맞는 시맨틱 톤이 적용된다.
- [x] `make lint-frontend`, `make contract-check-frontend`, `make test-frontend`, `make build-web-full`, `make review-web` 전량 통과.

---

## 6. 실행 이력 (PLAN → DEV → TEST → REVIEW · **완료**)

| 단계 | 담당 모드 | 상태 | 작업 내용 |
| :-: | :---: | :---: | :--- |
| **Phase 1** | **PLAN** | **완료** | 작업 계획서 확정 및 `SessionView.created_at` 계약 정합 정정 → `DEV` 위임 |
| **Phase 2** | **DEV** | **완료** | `web/src/utils/format.ts`, `SidebarPane.vue`, `ThreadListPane.vue` 구현 및 SPA 번들 빌드(`make build-web-full`) 완료 → `TEST` 위임 |
| **Phase 3** | **TEST** | **완료** | `ag12_sidebar_and_routing_ux.test.ts` (12 tests) 신규 작성 + `App.test.ts` / `ag4_activity.test.ts` / `ag6_ia_redesign.test.ts` 회귀 정비 + `15 files / 126 passed` → `REVIEW` 위임 |
| **Phase 4** | **REVIEW** | **완료** | `make review-web`, `make lint-frontend`, `make test-frontend` 및 테스트 품질 감사 통과 — **FINAL APPROVED (결함 0건)** ([`ag12_sidebar_and_routing_ux_final_review.md`](../review/ag12_sidebar_and_routing_ux_final_review.md)) |
