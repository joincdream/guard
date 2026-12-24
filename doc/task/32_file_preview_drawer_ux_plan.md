# 파일/마크다운 뷰어(`FilePreviewDrawer`) 크기 확장 및 읽기 경험 개선 설계서 (B안)

- **작업 구분**: `guard-web` Frontend UX 개선 (`FilePreviewDrawer`)
- **작성일**: 2026-12-24
- **작성 모드**: `PLAN`
- **계약 변경**: **없음 (Zero Contract Change)**

---

## 1. 배경 및 문제 정의

현재 `guard-web`에서 참조 문서(`doc/task/*.md`, `doc/review/*.md`, 소스 파일 등)를 클릭하면 열리는 `FilePreviewDrawer.vue`는 다음 두 가지 구조적 한계로 인해 장문 마크다운 문서를 읽기 어렵습니다.

1. **좁은 고정 폭 (`max-w-2xl`, 672px)**:
   - 좌우 패딩(`p-4`)과 스크롤바를 제외하면 실제 본문 영역이 ~620px에 불과해, 다열 Markdown 테이블·ASCII 아키텍처 다이어그램·코드 블록이 심하게 줄바꿈되거나 잘립니다.
   - 사용자가 화면 크기를 넓히거나 전체 화면으로 전환할 수 있는 수단이 없습니다.
2. **마크다운 요소 스타일 누락**:
   - 현재 스타일이 지정된 요소가 `h1`, `h2`, `code`, `pre` 4종뿐입니다.
   - Tailwind CSS v4 Preflight에 의해 `ul`/`ol` 불릿·번호·들여쓰기, `table`/`th`/`td` 테두리·패딩·배경, `h3`/`h4`, `blockquote`, `hr`, `a` 스타일이 빠져 목록과 표가 일반 텍스트처럼 뭉개집니다.
3. **검토 편의 기능 부재**:
   - 마크다운 원문(Raw) 확인이나 문서 내용 복사 기능이 없어 원문 인용·검토 시 번거롭습니다.

---

## 2. 목표 및 확정 범위 (B안)

1. **뷰어 크기 확대 + 3단계 프리셋 전환 (`기본` / `넓게` / `전체`) + `localStorage` 유지**
2. **마크다운 타이포그래피 및 누락 요소(`table`, `ul/ol`, `h1~h4`, `blockquote`, `a`, `hr`, `pre code`) 스타일 완비**
3. **헤더 편의 기능 추가: `미리보기 / 원문(Raw)` 전환 토글 + `내용 복사` 버튼**

---

## 3. 상세 설계 (`web/src/components/file/FilePreviewDrawer.vue`)

### 3.1 3단계 뷰어 폭 프리셋 및 영속화

저장소의 프론트엔드 계약 검사(`web/scripts/contract-check.mjs`)가 인라인 `style=`과 임의 대괄호 치수(`-[80vw]`, `-[900px]` 등)를 금지하므로, 표준 Tailwind 폭 토큰 기반 3단계 프리셋을 사용합니다.

| 모드 키 | 라벨 | Tailwind 폭 클래스 | 실제 폭 (데스크톱 기준) | 비고 |
| :--- | :--- | :--- | :--- | :--- |
| `'default'` | `기본` | `max-w-4xl` | `896px` | 기존 `max-w-2xl`(672px) 대비 +33% 확대 (초기 기본값) |
| `'wide'` | `넓게` | `max-w-6xl` | `1152px` | 다열 테이블·넓은 코드 블록 검토에 최적 |
| `'full'` | `전체` | `max-w-none` | `100%` (전체 뷰포트) | 좌측 경계선 제거(`border-l-0`), 집중 읽기 모드 |

- **상태 영속화**:
  - 키: `guard-web-file-preview-width` (`localStorage`)
  - 허용값 검증: `'default' | 'wide' | 'full'` 외의 값이나 스토리지 접근 오류 시 `'default'`로 안전 폴백(`try/catch` 필수).
- **UI 컨트롤**:
  - 헤더 우측(닫기 버튼 좌측)에 `role="group"` `aria-label="뷰어 크기"` 세그먼트 버튼 3개(`기본` · `넓게` · `전체`) 배치, 활성 버튼은 `aria-pressed="true"` 및 `bg-surface text-fg-primary` 강조.

### 3.2 `미리보기 / 원문(Raw)` 전환 토글

- **노출 조건**: `file !== null && isMarkdown === true`일 때만 헤더에 `미리보기` / `원문` 세그먼트 토글 표시 (`role="group"`, `aria-label="보기 모드"`).
- **상태 초기화**:
  - `props.path` 또는 `props.file?.path`가 변경되거나 `props.open`이 `false → true`로 전환될 때 기본값 `'preview'`로 자동 복원합니다.
- **렌더링**:
  - `'preview'` (마크다운 파일): 정제된 마크다운 HTML 렌더링.
  - `'raw'` (또는 비마크다운 파일): 모노스페이스 `<pre>` 원문 렌더링(`bg-code-bg border-border-subtle font-mono text-code`).

### 3.3 내용 복사 버튼 (`복사` / `복사됨`)

- **노출 조건**: `file !== null && !loading`일 때 헤더에 `[복사]` 버튼 표시.
- **동작**:
  - `globalThis.navigator?.clipboard?.writeText(props.file.content)` 호출.
  - 성공 시 버튼 상태를 `'copied'`(`복사됨`)로 2초간 전환 후 자동 복원.
  - Clipboard API 미지원 또는 거부 시 예외를 전파하지 않고 `'failed'`(`복사 실패`) 상태를 2초간 표시 후 복원.
  - **정리(Cleanup)**: 파일 변경, 드로어 닫힘, `onBeforeUnmount` 시 활성 `setTimeout`을 반드시 `clearTimeout`으로 정리.

### 3.4 마크다운 타이포그래피 및 안전 렌더링

- **본문 여백**: `p-4` → `p-6 sm:p-8` 확대.
- **보안 유지**:
  - `MarkdownIt({ html: false, linkify: true, breaks: true })` 유지.
  - `DOMPurify.sanitize(md.render(props.file.content))` 유지 (XSS 차단).
  - 외부 링크(`http://` 또는 `https://`)는 `markdown-it` `link_open` 렌더러 훅으로 `target="_blank"` 및 `rel="noopener noreferrer"`를 부여하되, `DOMPurify.sanitize` 설정(`ADD_ATTR: ['target', 'rel']`)에서도 안전한 링크 속성만 허용하고 `javascript:`/`data:` 등 비허용 스킴은 차단 유지.
- **테이블 가로 스크롤 보존**:
  - `markdown-it`의 `table_open` / `table_close` 규칙으로 테이블을 `<div class="overflow-x-auto">`로 감싸 넓은 표가 드로어 레이아웃을 깨지 않고 표 단위 가로 스크롤을 지원하도록 함.
- **시맨틱 토큰 기반 요소 스타일 (`web/src/styles/tokens.css` 전용)**:
  - 제목: `h1` (`text-page-title font-bold border-b border-border-subtle pb-2`), `h2` (`text-section-title font-semibold pt-2 border-b border-border-subtle pb-1`), `h3`/`h4` (`text-body font-semibold pt-1`).
  - 목록: `ul` (`list-disc pl-6 space-y-1`), `ol` (`list-decimal pl-6 space-y-1`), `li` (`leading-relaxed`).
  - 테이블: `table` (`w-full border-collapse text-meta`), `th` (`border border-border-subtle bg-surface-subtle px-3 py-2 text-left font-semibold text-fg-primary`), `td` (`border border-border-subtle px-3 py-2 align-top text-fg-secondary`).
  - 인용구: `blockquote` (`border-l-4 border-border-strong bg-surface-subtle px-4 py-2 text-fg-secondary rounded-r-control`).
  - 구분선: `hr` (`border-border-subtle my-4`).
  - 링크: `a` (`text-status-info underline underline-offset-2 hover:opacity-85`).
  - 코드: 인라인 `code` (`rounded-control bg-code-bg px-1 py-0.5 font-mono text-code`), 블록 `pre` (`overflow-x-auto rounded-panel border border-border-subtle bg-code-bg p-4`), 블록 내부 `pre code` (`bg-transparent p-0`).

---

## 4. 계약 및 디자인 토큰 준수 점검

- **계약 변경**: 없음 (`FilePreviewDrawer` Props/Emits 인터페이스 `open`, `path`, `file`, `loading`, `error`, `close` 100% 유지).
- **디자인 토큰 제약 (`web/scripts/contract-check.mjs`)**:
  - `<style>` 블록 사용 금지
  - 인라인 `style=` / `:style=` 사용 금지
  - raw 색상(`#hex`, `rgb()`, `bg-slate-*` 등) 사용 금지
  - 임의 대괄호 치수(`-[...]`) 사용 금지 (`[&_ul]:...` 등 자식 선택자 변형은 허용)
- **하위 호환성**: `App.vue` 및 `useFileStore.ts` 변경 불필요.

---

## 5. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/32_file_preview_drawer_ux_plan.md`) 작성 및 DEV 구현 위임 | 설계 승인 후 `--to dev --type task` 발행 |
| **Stage 1** | `DEV` | `web/src/components/file/FilePreviewDrawer.vue` 개선 + `make build-web-full` SPA 빌드 동기화 | `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | `web/src/components/file/FilePreviewDrawer.test.ts` 신규 작성 및 전체 회귀 검증:<br>1) 3단계 폭 전환(`default`/`wide`/`full`) 클래스 반영 및 `localStorage` 저장·복원·손상값 폴백<br>2) 마크다운 `미리보기`/`원문(Raw)` 전환 및 파일 변경 시 `'preview'` 자동 리셋, 비마크다운 파일에서 토글 미노출<br>3) `복사` 성공(`복사됨` → 2초 복원) 및 Clipboard API 미지원/실패 시 예외 없는 폴백<br>4) 테이블(`overflow-x-auto` 래핑)·목록(`ul/ol`)·인용구·외부 링크(`target="_blank" rel="noopener noreferrer"`) 렌더링 및 `<script>`/`javascript:` XSS 살균 검증<br>5) `Escape` 닫기 및 백드롭 클릭 닫기 유지 | `make lint-frontend`, `make contract-check-frontend`, `make test-frontend` 전량 PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + XSS/토큰 위반/타이머 누수 감사 | `doc/review/file_preview_drawer_ux_final_review.md` 작성 후 `PLAN` 승인 회신 |
