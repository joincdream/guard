# Obsidian 마크다운 확장 (Callouts · YAML Frontmatter) 렌더링 설계서

- **작업 구분**: `guard-web` Frontend 공용 마크다운 렌더러 확장
- **작성일**: 2026-12-24
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/33_markdown_mermaid_rendering_plan.md`](./33_markdown_mermaid_rendering_plan.md)
- **계약 변경**: **없음 (Zero Contract Change)**

---

## 1. 배경 및 문제 정의

`guard`의 리뷰 리포트(`doc/review/*.md`), OKF 지식 문서(`doc/okf/*.md`), 작업 계획서 등은 **Obsidian과 `guard-web` 양쪽에서 동일하게 읽기 좋은 마크다운**을 목표로 작성됩니다.

그러나 현재 `web/src/utils/markdown.ts` + `MarkdownContent.vue`에는 Obsidian 전용 구문 지원이 없어 두 가지 가독성 문제가 발생합니다.

1. **Obsidian Callouts 미지원**:
   - `> [!danger]+ ...`, `> [!warning] ...`, `> [!info]- ...`, `> [!tip] ...`, `> [!success] ...` 등이 일반 회색 `<blockquote>`로 `[!danger]+` 문자열이 그대로 노출됩니다.
   - 접기/펼치기(`+` 기본 펼침 / `-` 기본 접힘) 토글도 동작하지 않습니다.
2. **YAML Frontmatter 깨짐**:
   - 문서 최상단 `---\nticket: ...\nverdict: REQUEST_CHANGES\n---` 블록을 `markdown-it`이 `<hr>` + Setext `<h2>`로 오파싱해 거대한 굵은 제목 한 줄로 뭉개져 보입니다.

---

## 2. 설계 원칙

1. **기존 세그먼트 아키텍처 확장 (외부 의존성 추가 0건)**:
   - `web/src/utils/markdown.ts`의 `MarkdownSegment` 유니온에 `frontmatter`와 `callout` 세그먼트를 추가해 Vue 네이티브 컴포넌트로 안전하게 렌더링합니다.
2. **보안 무결성 유지**:
   - Frontmatter 키/값은 Vue 텍스트 보간(`{{ ... }}`)으로만 출력해 XSS 표면을 원천 차단합니다.
   - Callout 제목(`titleHtml`)과 본문(`bodyHtml`)은 모두 `MarkdownIt({ html: false })` + 안전 외부 URL 검사 + `DOMPurify.sanitize(..., { ADD_ATTR: ['target', 'rel'] })`를 통과합니다.
3. **Quiet Surface 디자인 토큰 준수 (`web/src/styles/tokens.css`)**:
   - 모든 Callout 톤과 Frontmatter 배지는 `@theme` 시맨틱 토큰(`status-blocked-*`, `status-wait-*`, `status-active-*`, `status-info-*`, `status-waiting-*`, `border-border-*`, `bg-surface-*`)만 사용합니다.
   - `<style>` 블록, 인라인 `style=`, raw Tailwind 팔레트, 임의 대괄호 치수(`-[...]`) 금지.
4. **전 마크다운 뷰어 자동 적용**:
   - `MarkdownContent.vue`를 공용 사용하는 `FilePreviewDrawer`, `BoardViewer`, `StageArtifactCard`, `MessageCard` 4곳에 추가 배선 없이 일괄 반영됩니다.

---

## 3. 상세 설계

### 3.1 타입 및 파서 확장 (`web/src/utils/markdown.ts`)

```ts
export interface FrontmatterEntry {
  key: string;
  value: string | string[];
}

export type CalloutTone = 'danger' | 'warning' | 'info' | 'success' | 'tip' | 'note';

export type CalloutFold = 'none' | 'open' | 'closed';

export type MarkdownSegment =
  | { kind: 'frontmatter'; entries: FrontmatterEntry[] }
  | { kind: 'html'; html: string }
  | { kind: 'mermaid'; source: string; index: number }
  | {
      kind: 'callout';
      calloutType: string;
      tone: CalloutTone;
      titleHtml: string;
      fold: CalloutFold;
      bodyHtml: string;
    };
```

#### (1) YAML Frontmatter 추출 (`extractFrontmatter`)
- **감지 조건**:
  - 문서 시작(선택적 UTF-8 BOM `\uFEFF` 허용) 첫 줄이 `---`(+ 선택적 후행 공백) + 개행으로 시작하고, 이후 줄에 닫는 `---`(또는 `...`)가 존재해야 합니다.
  - 방어 상한: 200줄 또는 16,384자 초과 시 일반 마크다운으로 폴백.
- **지원 문법 (무의존성 안전 파서)**:
  - 스칼라: `key: value` (첫 번째 `:` 기준 분리 → `2026-12-24T13:18:00+09:00` 같은 ISO 타임스탬프·URL 안전 보존; 양끝 단일/이중 따옴표 언래핑).
  - 인라인 배열: `tags: [guard, hotl-review, "AG-22"]` → `string[]`.
  - 멀티라인 리스트:
    ```yaml
    tags:
      - guard
      - hotl-review
    ```
    → `string[]`.
  - 주석(`# ...`) 및 빈 줄 무시.
- **안전 폴백**:
  - 유효한 `key: value` 항목이 0건이거나 YAML 키-값/리스트/주석이 아닌 일반 본문 줄이 섞여 있으면(예: 문서 첫 줄이 수평선 `---`인 경우) Frontmatter로 처리하지 않고 원문 전체를 일반 마크다운으로 통과시킵니다.

#### (2) Obsidian Callouts 추출 (`parseMarkdownSegments` 내 최상위 `blockquote` 감지)
- `md.parse(bodySource, env)` 토큰 스트림을 순회하며 **`token.type === 'blockquote_open' && token.level === 0`** 을 만나면 매칭되는 `blockquote_close` (`level === 0`)까지 슬라이스합니다.
- 첫 내부 토큰이 `paragraph_open` + `inline`이고, `inline.content`가 아래 정규식에 일치하면 Callout 세그먼트로 변환합니다:
  ```ts
  const CALLOUT_HEADER_RE =
    /^\[!([A-Za-z][A-Za-z0-9_-]*)\]([+-])?(?:[ \t]+([^\n]*))?(?:\n([\s\S]*))?$/;
  ```
  - `calloutType`: `group[1].toLowerCase()`
  - `fold`: `group[2] === '+' ? 'open' : group[2] === '-' ? 'closed' : 'none'`
  - `titleHtml`:
    - `group[3]?.trim()`이 있으면 `md.renderInline(title, env)` → `DOMPurify.sanitize(..., { ADD_ATTR: ['target', 'rel'] })` (제목 안의 인라인 코드 `` `PLAN_FINDER` ``, 볼드, 링크 정상 렌더링!).
    - 제목이 비어 있으면 타입 기본 라벨(예: `Danger`, `Warning`, `Info`, `Tip`, `Success`, `Note` 또는 첫 글자 대문자화)을 사용.
  - `bodyHtml`:
    - `group[4]`(첫 줄 바로 다음 줄에 개행으로 이어진 문단 텍스트, 예: `> [!success] 제목\n> **게이트**: 4/4 PASS`)가 비어 있지 않으면 해당 텍스트를 `md.parse(group[4], env)`(동일 `env` 전달로 문서 하단 참조 링크 유지!)로 렌더한 HTML을 앞에 붙이고,
    - 첫 문단 뒤에 이어지는 나머지 내부 토큰(목록 `- **Static Receipt**: ...`, 추가 문단, 코드 블록, 표, 중첩 인용구 등)을 `renderSanitizedTokens(restInnerTokens, env)`로 렌더링해 결합합니다.
    - 내부 본문이 전혀 없는 1줄 Callout이면 `bodyHtml = ''`.
  - 정규식 불일치(일반 `> 인용문`)는 기존과 100% 동일하게 `pending` 토큰에 넣어 일반 `<blockquote>`로 렌더링합니다.

#### (3) Callout 타입 → 시맨틱 톤 매핑 (`resolveCalloutTone`)
| Callout 타입 (대소문자 무시) | `tone` | 아이콘 (`lucide-vue-next`) | 시맨틱 토큰 |
| :--- | :--- | :--- | :--- |
| `danger`, `error`, `failure`, `fail`, `missing`, `bug` | `danger` | `AlertOctagon` | `border-status-blocked-border bg-status-blocked-bg text-status-blocked` |
| `warning`, `caution`, `attention` | `warning` | `AlertTriangle` | `border-status-wait-border bg-status-wait-bg text-status-wait` |
| `success`, `check`, `done` | `success` | `CheckCircle2` | `border-status-active-border bg-status-active-bg text-status-active` |
| `tip`, `hint`, `important` | `tip` | `Lightbulb` | `border-status-waiting-border bg-status-waiting-bg text-status-waiting` |
| `info`, `note`, `abstract`, `summary`, `tldr`, `todo`, `question`, `help`, `faq`, `example` | `info` | `Info` | `border-status-info-border bg-status-info-bg text-status-info` |
| `quote`, `cite`, 기타 미등록 타입 | `note` | `FileText` | `border-border-strong bg-surface-subtle text-fg-secondary` |

### 3.2 UI 컴포넌트 신설

#### (1) `web/src/components/ui/FrontmatterCard.vue`
- **Props**: `{ entries: FrontmatterEntry[]; compact?: boolean }`
- **레이아웃**:
  - 카드 컨테이너: `overflow-hidden rounded-panel border border-border-subtle bg-surface-subtle`
  - 상단 바:
    - 접기/펼치기 버튼(`aria-expanded`, 기본 펼침) + `FileSliders` / `Tag` 아이콘 + `문서 속성 (N)`
    - `verdict` 항목이 존재하면 상단 바 우측에도 요약 상태 배지 강조 표시(`APPROVED`/`PASS` → `status-active`, `REQUEST_CHANGES`/`CHANGES_REQUESTED`/`REJECTED`/`FAIL` → `status-blocked`, 기타 → `status-info`).
  - 속성 그리드 (`compact ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-2'`):
    - 각 항목을 깔끔한 `key` (`font-mono text-code text-fg-muted`) + `value` 2열 셀로 배치.
    - 값 렌더링 규칙:
      - `Array.isArray(entry.value)`: 시맨틱 태그 칩 목록 (`rounded-badge border border-border-subtle bg-surface px-2 py-0.5 font-mono text-code text-fg-secondary`).
      - `key === 'verdict'`: 시맨틱 판정 배지 (`APPROVED`/`PASS` → `status-active`, `REQUEST_CHANGES`/`CHANGES_REQUESTED`/`REJECTED`/`FAIL` → `status-blocked`, 그 외 `status-info`).
      - `key`가 `p0`·`p1`이고 양수 숫자일 때 `text-status-blocked font-semibold`, `p2`이고 양수일 때 `text-status-wait font-semibold`, `0`일 때 `text-fg-muted`.
      - 일반 스칼라(티켓 ID·태스크·마일스톤·날짜 등): `font-mono text-code text-fg-primary break-words`.

#### (2) `web/src/components/ui/CalloutBlock.vue`
- **Props**: `{ calloutType: string; tone: CalloutTone; titleHtml: string; fold: CalloutFold; bodyHtml: string; compact?: boolean }`
- **동작**:
  - `isFoldable = computed(() => props.fold !== 'none')`
  - `expanded = ref<boolean>(props.fold !== 'closed')`
  - `watch(() => [props.fold, props.titleHtml, props.bodyHtml], ...)`로 prop 변경 시 초기 펼침 상태 동기화.
  - 컨테이너: 좌측 강조 보더 + 톤별 배경/테두리(`rounded-panel border border-l-4`, `tone`에 따른 시맨틱 토큰).
  - 헤더:
    - `isFoldable === true`: `<button type="button" :aria-expanded="expanded" @click="expanded = !expanded">` + 톤 아이콘 + `titleHtml`(`v-html`, 인라인 코드 스타일 포함) + `ChevronDown`/`ChevronRight`.
    - `isFoldable === false`: 정적 `<div>` + 톤 아이콘 + `titleHtml`.
  - 본문 (`v-if="bodyHtml && (!isFoldable || expanded)"`):
    - `MarkdownContent.vue`와 공용 prose 클래스(`getMarkdownProseClass(compact)`)를 공유해 Callout 내부의 목록(`- **Static Receipt**: ...`), 코드, 볼드, 링크, 표가 깨짐 없이 일관되게 렌더링됩니다.

#### (3) `web/src/components/ui/MarkdownContent.vue` 업데이트
- `htmlProseClass` 생성 로직을 공용 유틸 `getMarkdownProseClass(compact: boolean)`(`web/src/utils/markdown.ts`)로 추출해 `MarkdownContent.vue`와 `CalloutBlock.vue`가 공유합니다.
- `v-for` 분기에 `seg.kind === 'frontmatter'` → `<FrontmatterCard>` 및 `seg.kind === 'callout'` → `<CalloutBlock>` 추가.

---

## 4. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/34_obsidian_callouts_and_frontmatter_plan.md`) 작성 및 DEV 구현 위임 | `--to dev --type task` 발행 |
| **Stage 1** | `DEV` | `web/src/utils/markdown.ts` 확장, `FrontmatterCard.vue`·`CalloutBlock.vue` 신설, `MarkdownContent.vue` 연동, `make build-web-full` SPA 빌드 동기화 | `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | `markdown.test.ts`·`MarkdownContent.test.ts` 보강:<br>1) Frontmatter 파싱(스칼라·ISO 타임스탬프·따옴표·인라인 배열·멀티라인 리스트·BOM·주석) + 비-Frontmatter `---` 수평선/미종결/16KB 초과 안전 폴백<br>2) Callout 6종 톤 매핑(`danger`/`warning`/`info`/`tip`/`success`/`note` 및 대소문자·미등록 타입) + `+`(기본 펼침)/`-`(기본 접힘)/비접이식 토글 동작<br>3) Callout 제목 인라인 마크다운(백틱·볼드·링크) + 본문 리스트/단락/중첩 인용구/문서 하단 참조 링크 보존 + XSS(`<script>`, `javascript:`, `<img onerror>`) 전량 차단<br>4) 일반 `> 인용문` 및 기존 29개 테스트 파일 100% 회귀 통과 | `make lint-frontend`, `make contract-check-frontend`, `make test-frontend` 전량 PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + XSS·디자인 토큰 위반·Frontmatter 오파싱 경계 감사 | `doc/review/obsidian_markdown_final_review.md` 작성 후 `PLAN` 승인 회신 |
