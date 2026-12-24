# 마크다운 뷰어 Mermaid 차트 렌더링 및 공용 마크다운 렌더러 설계서

- **작업 구분**: `guard-web` Frontend 기능 추가 (공용 마크다운 + Mermaid 차트 렌더링)
- **작성일**: 2026-12-24
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/32_file_preview_drawer_ux_plan.md`](./32_file_preview_drawer_ux_plan.md)
- **계약 변경**: **없음 (Zero Contract Change)**

---

## 1. 배경 및 목표

`guard`의 설계서(`doc/task/*.md`), 리뷰 리포트(`doc/review/*.md`), 공유 보드(`.guard/board/*.md`), 핸드오프 본문(`payload`)에는 아키텍처·상태 전이·시퀀스 다이어그램이 ```` ```mermaid ```` 코드 블록으로 자주 포함됩니다. 현재는 일반 코드 블록으로만 표시되어 시각적 흐름 파악이 어렵습니다.

또한 현재 `FilePreviewDrawer.vue`, `BoardViewer.vue`, `StageArtifactCard.vue`, `MessageCard.vue` 4개 컴포넌트가 각각 `MarkdownIt` + `DOMPurify` 인스턴스를 중복 보유하고 있습니다.

### 목표
1. 공용 마크다운 렌더러(`MarkdownContent.vue` + `utils/markdown.ts`)로 통합해 중복을 제거하고 일관된 보안·타이포그래피를 적용합니다.
2. ```` ```mermaid ```` 코드 블록을 **지연 로드(`import('mermaid')`)** 기반 SVG 차트로 자동 렌더링합니다.
3. 라이트/다크 테마 자동 연동, 차트↔원본 코드 전환, 문법 오류 시 안전한 코드 폴백, 다층 XSS 방어를 보장합니다.

---

## 2. 아키텍처 및 모듈 설계

### 2.1 토큰 기반 세그먼트 분리 (`web/src/utils/markdown.ts`)

단일 `v-html` 문자열 내부를 사후 DOM 탐색(`querySelector`)·`innerHTML`로 변조하는 대신, `markdown-it`의 **CommonMark 토큰 스트림(`md.parse`)** 단계에서 일반 마크다운 HTML 조각과 Mermaid 블록을 분리합니다.

```ts
export type MarkdownSegment =
  | { kind: 'html'; html: string }
  | { kind: 'mermaid'; source: string; index: number };

export function parseMarkdownSegments(source: string): MarkdownSegment[];
```

- **분리 규칙**:
  - `md.parse(source, env)` 토큰을 순회하며 **`token.type === 'fence' && token.level === 0 && isMermaidFence(token.info)`** 인 토큰만 `{ kind: 'mermaid', source: token.content.trim(), index }` 세그먼트로 분리합니다.
  - `isMermaidFence(info)`: `info.trim().toLowerCase().split(/\s+/)[0] === 'mermaid'`.
  - 중첩 울타리(예: 4-backtick ```` ````markdown ```` 안의 Mermaid 예시 코드)나 `token.level > 0` 블록은 CommonMark 파서가 자동 구분하므로 오작동하지 않고 일반 코드 블록으로 안전하게 렌더링됩니다.
  - 비-Mermaid 토큰 묶음은 `md.renderer.render(slice, md.options, env)` 후 `DOMPurify.sanitize(..., { ADD_ATTR: ['target', 'rel'] })`를 거쳐 `{ kind: 'html', html }`로 출력합니다.
- **기존 보안·테이블 규칙 통합 이관** (`FilePreviewDrawer.vue`에서 검증된 규칙 그대로 유지):
  - `MarkdownIt({ html: false, linkify: true, breaks: true })`
  - `table_open`/`table_close` → `<div class="overflow-x-auto">` 래핑
  - `link_open` → `new URL()` + `http:`/`https:` 비공백 호스트 화이트리스트 통과 시에만 `target="_blank" rel="noopener noreferrer"` 부여(백슬래시·`javascript:`·`data:`·`vbscript:` 차단)

### 2.2 지연 로드 & 직렬화 Mermaid 렌더러 (`web/src/utils/mermaidRenderer.ts`)

- **패키지 추가**: `web/package.json` `dependencies`에 `mermaid` 추가 (`npm install` / lockfile 갱신).
- **지연 로드 (Code-Splitting)**:
  - 정적 `import mermaid from 'mermaid'` 금지.
  - 반드시 `const mod = await import('mermaid')`로 동적 임포트하여, **Mermaid 블록이 실제로 존재하는 문서를 열 때만** Mermaid 청크를 로드합니다(초기 대시보드 로딩 비용 0).
- **직렬화 렌더 큐 (동시성 안전)**:
  - `mermaid.initialize({ theme })`는 전역 상태를 변경하므로, 다중 다이어그램 동시 렌더링·테마 전환 시 충돌을 막기 위해 모듈 레벨 Promise 체인 큐로 `initialize` → `render`를 직렬화합니다.
- **보안·안정성 설정**:
  - `startOnLoad: false`
  - `securityLevel: 'strict'`
  - `suppressErrorRendering: true` (문법 오류 시 Mermaid가 `document.body`에 에러 폭탄 SVG를 전역 주입하는 부작용 차단)
  - 테마: `'dark'` (`data-theme="dark"`) / `'default'` (`light`)
  - 입력 길이 상한: `MAX_MERMAID_SOURCE_LENGTH = 20_000` (초과 시 렌더링 중단하고 크기 초과 오류 + 코드 폴백 반환)
  - 고유 DOM ID 생성: 모듈 단조 카운터 기반 유효 ID (`mmd-chart-<seq>`)
  - **2차 SVG 살균 (Defense-in-Depth)**:
    - `DOMPurify.sanitize(svg, { USE_PROFILES: { svg: true, svgFilters: true, html: true }, ADD_TAGS: ['foreignObject', 'style'], FORBID_TAGS: ['script', 'iframe', 'object', 'embed', 'form', 'input', 'textarea', 'audio', 'video', 'link', 'meta', 'base'] })`
    - Mermaid가 생성하는 `#mmd-chart-<seq>` 스코프 색상 스타일과 줄바꿈 라벨을 보존하면서 `<script>`·인라인 `on*` 핸들러·`javascript:` URI를 완전 차단합니다.
  - **테스트 주입 훅 (선택적 의존성 주입)**:
    - `renderMermaidDiagram(source, theme)`가 단위 테스트에서 JSDOM 환경(SVG `getBBox` 미구현)에서도 정상·오류·레이스·XSS 시나리오를 결정론적으로 검증할 수 있도록 모듈 단위로 모킹 가능한 깔끔한 함수 경계를 유지합니다.

### 2.3 개별 다이어그램 컴포넌트 (`web/src/components/ui/MermaidBlock.vue`)

각 Mermaid 블록을 독립적으로 렌더링·제어합니다.

- **Props**: `{ source: string }` (내부 UI 전용 컴포넌트 — PLAN 계약 변경 불필요)
- **상태**:
  - `status`: `'loading' | 'ready' | 'error'`
  - `svgHtml`: `string`
  - `errorMessage`: `string`
  - `showSource`: `boolean` (기본 `false`, 사용자가 `[코드]` / `[차트]` 토글 가능)
- **비동기 레이스 방지 (`renderGen`)**:
  - `source` 변경 또는 테마 변경 시 `renderGen += 1`. `await renderMermaidDiagram(...)` 완료 후 `reqGen !== renderGen` 또는 언마운트 완료 상태(`unmounted === true`)이면 결과를 폐기합니다.
- **라이트/다크 테마 실시간 연동**:
  - `document.documentElement.dataset.theme === 'dark'`를 감지하는 `MutationObserver`(`attributes: true, attributeFilter: ['data-theme']`)를 등록해 테마 전환 시 자동 재렌더링하고, `onBeforeUnmount`에서 `observer.disconnect()`로 반드시 해제합니다.
- **UI 구성** (시맨틱 토큰 전용):
  - 상단 미니 헤더(`bg-surface-subtle border-b border-border-subtle px-3 py-1.5`): `Mermaid` 라벨 + `[코드 보기]` / `[차트 보기]` 토글 버튼.
  - 차트 영역(`overflow-x-auto bg-surface p-4`): 렌더링된 SVG 출력 (`[&_svg]:mx-auto [&_svg]:max-w-full [&_svg]:h-auto`).
  - 로딩 상태: `다이어그램을 렌더링하는 중...` (`text-meta text-fg-muted`).
  - 오류 폴백: `border-status-blocked-border bg-status-blocked-bg text-status-blocked` 안내 배너(`Mermaid 차트를 렌더링할 수 없습니다`) + 오류 요약 + 아래에 원본 Mermaid `<pre>` 코드를 자동 표시해 문서 열람이 깨지지 않게 합니다.

### 2.4 공용 마크다운 컴포넌트 (`web/src/components/ui/MarkdownContent.vue`)

- **Props**:
  - `content: string`
  - `compact?: boolean` (기본 `false`: 문서 뷰어용 `space-y-3 text-body`; `true`: 카드 본문용 `space-y-2 text-meta`)
- **렌더링**:
  - `segments = computed(() => parseMarkdownSegments(props.content))`
  - `v-for`로 `html` 세그먼트는 검증된 타이포그래피 클래스(`h1~h4`, `ul/ol/li`, `table/th/td`, `blockquote`, `hr`, `a`, `code`, `pre`, `pre code`)를 적용해 `v-html` 렌더링(동기 렌더링이므로 기존 테스트 100% 호환).
  - `mermaid` 세그먼트는 `<MermaidBlock :source="seg.source" />`로 렌더링.

### 2.5 적용 컴포넌트 (4곳 통합)

| 컴포넌트 | 변경 내용 |
| :--- | :--- |
| `web/src/components/file/FilePreviewDrawer.vue` | 자체 `MarkdownIt`/`DOMPurify` 제거 → `<MarkdownContent :content="file.content" />` 사용 (3단계 폭·Raw/복사 기능 그대로 유지) |
| `web/src/components/thread/BoardViewer.vue` | 자체 `MarkdownIt`/`DOMPurify` 제거 → `<MarkdownContent :content="markdown" />` 사용 |
| `web/src/components/thread/StageArtifactCard.vue` | `payload` 마크다운 렌더링을 `<MarkdownContent :content="trimmedPayload" compact />`로 교체 |
| `web/src/components/thread/MessageCard.vue` | `payload` 마크다운 렌더링을 `<MarkdownContent :content="message.payload" compact />`로 교체 |

---

## 3. 계약 및 디자인 토큰 준수 점검

- **계약 변경**: 없음 (`web/src/contract/**`, Go 코드 변경 없음).
- **디자인 토큰 (`web/scripts/contract-check.mjs`)**:
  - 신규 컴포넌트(`MarkdownContent.vue`, `MermaidBlock.vue`) 포함 모든 `.vue` 파일에서 `<style>` 블록, 인라인 `style=`, raw Tailwind 팔레트, 임의 대괄호 치수(`-[...]`) 사용 금지.
- **번들 및 `go:embed` 주의**:
  - `mermaid` 도입으로 `web/dist/assets/` 및 `internal/adapters/web/dist/assets/`에 지연 로드용 별도 JS 청크가 생성됩니다.
  - `make build-web-full` 실행 시 `internal/adapters/web/dist/`가 자동 동기화되며, 커밋 시 `.gitignore`의 `dist/` 규칙 때문에 신규 청크 파일을 `git add -f`로 포함해야 합니다.

---

## 4. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/33_markdown_mermaid_rendering_plan.md`) 작성 및 DEV 위임 | 승인 후 `--to dev --type task` 발행 |
| **Stage 1** | `DEV` | `mermaid` 패키지 설치(`web/package.json`), `utils/markdown.ts`·`utils/mermaidRenderer.ts`·`ui/MermaidBlock.vue`·`ui/MarkdownContent.vue` 구현, 4개 마크다운 뷰어 컴포넌트 통합, `make build-web-full` SPA 빌드 동기화 | `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 신규 테스트(`web/src/utils/markdown.test.ts`, `web/src/components/ui/MarkdownContent.test.ts`) 작성 및 전체 회귀 검증:<br>1) 토큰 분리: `mermaid` 울타리 vs 일반 코드 블록 vs 4-backtick 중첩 울타리 vs 빈 입력<br>2) Mermaid 정상 SVG 렌더링 및 `차트/코드` 토글<br>3) 문법 오류 및 20,000자 초과 시 오류 배너 + 원본 코드 폴백(크래시 없음)<br>4) SVG XSS 살균(`<script>`, `onload`/`onclick`, `javascript:` href 제거)<br>5) 비동기 레이스(파일·소스 빠른 교체 / 언마운트 후 늦은 응답 폐기) 및 `data-theme` 라이트↔다크 전환 재렌더링·`MutationObserver` 해제<br>6) 기존 26개 테스트 파일 100% 회귀 통과 | `make lint-frontend`, `make contract-check-frontend`, `make test-frontend` 전량 PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 동적 임포트 코드 스플리팅 확인(`dist/assets/` 청크 분리), SVG XSS 방어, `suppressErrorRendering`, 디자인 토큰 위반 0건 감사 | `doc/review/markdown_mermaid_final_review.md` 작성 후 `PLAN` 승인 회신 |
