# [17_web_control_tower_frontend_design.md] Guard 웹 대시보드(`guard-web`) Frontend 설계서

- **작성일**: 2026-12-02
- **상태**: 확정 (Stage 4 기준 설계서)
- **기술 스택**: Vue 3 (`<script setup lang="ts">` 전용) · TypeScript (`strict: true`) · Vite · Pinia (Setup Store) · Tailwind CSS (다크 모드 전용) · `lucide-vue-next` · `markdown-it` + `dompurify` · Vitest + `@vue/test-utils` (`jsdom`)
- **검증 런타임**: Node.js `v24.12.0` · npm `11.6.2`
- **관련 문서**:
  - [16_web_control_tower_backend_design.md](./16_web_control_tower_backend_design.md)
  - [web_control_tower_dev_plan.md](./task/web_control_tower_dev_plan.md)

---

## 1. 설계 목표 및 제약

1. **로컬 HOTL 이메일 스레드 관제 UI**: `pending_approval` 승인·반려, `RootID` 스레드 추적, `References` 문서·공유 보드·`git diff` 확인, 세션 `BLOCKED`/`DENY` 진단 및 위반 초기화를 한 화면에서 처리한다.
2. **단일 바이너리(`//go:embed`) 경량 통합**: `vite build` 결과물(`web/dist`)을 `internal/adapters/web/dist/`로 동기화해 `./guard-web` 단일 바이너리에 임베드한다.
3. **AI 멀티 에이전트(`PLAN`/`DEV`/`TEST`) 패턴 드리프트 차단**:
   - Vue 3 `<script setup lang="ts">` + Pinia Setup Store 단일 문법만 허용한다(Options API, 외부 상태/페칭 라이브러리, 대형 UI 컴포넌트 프레임워크 금지).
   - 백엔드와 동일한 **SoC 4계층 + `contract/` 동결 + ESLint 레이어 우회 차단 + 블랙박스 테스트** 3중 방어를 적용한다.

---

## 2. SoC 4계층 아키텍처 및 AI 역할 격리

### 2.1 디렉토리 구조 (`web/src/`)

```text
web/
├── package.json
├── tsconfig.json                     # strict: true, noUncheckedIndexedAccess: true
├── vite.config.ts                    # /api 개발 프록시 (http://127.0.0.1:8787)
├── eslint.config.js                  # script-setup 강제, no-explicit-any, 레이어 경계 차단
├── vitest.config.ts                  # jsdom 환경, 커버리지 설정
├── index.html                        # dark class 고정 (<html class="dark">)
└── src/
    ├── main.ts                       # [DEV] 최상위 조립 (api -> stores 주입 -> Vue 마운트)
    ├── App.vue                       # [DEV] 3단 셸 + SSE 연결 + 전역 모달/드로어 연결
    ├── style.css                     # [DEV] Tailwind CSS 엔트리
    │
    ├── contract/                     # [PLAN 전용] 계약 레이어 (DEV 쓰기 금지)
    │   ├── schema.ts                 #   Go contract/schema/*.go 1:1 TypeScript DTO & 에러 코드
    │   ├── api.ts                    #   ApiClient, EventStreamClient, ApiError 계약
    │   └── store.ts                  #   ThreadStore, SessionStore, FileStore 인터페이스 계약
    │
    ├── api/                          # [DEV] Transport 레이어 (백엔드 storage 대응)
    │   ├── httpClient.ts             #   fetch 래퍼, JSON 파싱, ErrorResponse -> ApiError 변환
    │   ├── guardApi.ts               #   contract.ApiClient 구현체 (13개 REST 엔드포인트)
    │   └── sseClient.ts              #   contract.EventStreamClient 구현체 (EventSource + 지수 백오프)
    │
    ├── stores/                       # [DEV] Data Store 레이어 (백엔드 service 대응, Pinia Setup Store)
    │   ├── registry.ts               #   ApiClient / EventStreamClient 주입 레지스트리
    │   ├── useThreadStore.ts         #   overview, threads, selectedThread, filter, 승인/반려/발송/답장/취소
    │   ├── useSessionStore.ts        #   sessions, selectedSession, selectedPolicy, resetViolations
    │   ├── useFileStore.ts           #   References 파일 프리뷰 드로어 상태 및 로딩
    │   └── useEventSync.ts           #   SSE 이벤트 수신 -> store 갱신 + Notification API 알림
    │
    └── components/                   # [DEV] Presentation 레이어 (순수 렌더링 + 이벤트 방출)
        ├── ui/                       #   공통 프리미티브 4종
        │   ├── StatusBadge.vue       #     세션/메시지 상태 시맨틱 배지
        │   ├── ActionButton.vue      #     primary / danger / ghost / loading 버튼
        │   ├── ModalDialog.vue       #     공통 모달 (ESC/배경 클릭 닫기, 포커스 관리)
        │   └── EmptyState.vue        #     빈 목록·미선택 안내
        ├── layout/
        │   ├── AppShell.vue          #     상단 헤더(워크스페이스·SSE 상태·요약) + 3단 본문
        │   └── SidebarPane.vue       #     좌측 240px: 새 메시지 버튼, 메일함 필터, 활성 세션 목록
        ├── thread/
        │   ├── ThreadListPane.vue    #     중앙 360px: 스레드 목록 + 모드 필터
        │   ├── ThreadDetailPane.vue  #     우측 flex-1: 헤더 + 탭(메시지 타래 | 공유 보드 | Git Diff)
        │   ├── MessageCard.vue       #     개별 메시지(From->To, Details, Targets, References, History, 액션)
        │   ├── BoardViewer.vue       #     공유 보드 마크다운 렌더링 (markdown-it + dompurify)
        │   ├── GitDiffPanel.vue      #     git diff --stat 파일 목록 및 요약 표시
        │   ├── ComposeModal.vue      #     새 메시지 발송(Send) 모달
        │   ├── ReplyAskModal.vue     #     답장(Reply) / 질문(Ask) 모달
        │   └── RejectModal.vue       #     반려(Reject, 사유 필수) / 취소(Cancel) 모달
        ├── session/
        │   ├── SessionDetailPane.vue #     세션 상세(ALL/DENY 이벤트 로그, 정책, Scope Lock, 위반 초기화)
        │   └── PolicyRuleList.vue    #     활성 정책 규칙 및 AllowedWritePaths 표시
        └── file/
            └── FilePreviewDrawer.vue #     우측 슬라이드 드로어(References 문서 마크다운/코드 프리뷰)
```

### 2.2 레이어별 의존성 경계 (단방향 DAG)

| 레이어 (`--targets`) | 의존 가능 대상 | 금지 사항 (`ESLint no-restricted-imports`) |
| :--- | :--- | :--- |
| **`web/src/contract/**`** (`PLAN`) | 없음 (Pure TypeScript) | `vue`, `pinia`, `api/`, `stores/`, `components/`, DOM/fetch 금지 |
| **`web/src/api/**`** (`DEV`) | `contract/` | `vue`, `pinia`, `stores/`, `components/` 금지 |
| **`web/src/stores/**`** (`DEV`) | `contract/`, `vue`, `pinia` | `api/` 직접 import 금지(주입 사용), `components/` 금지 |
| **`web/src/components/ui/**`** (`DEV`) | `contract/schema`, `vue`, `lucide-vue-next` | `api/`, `stores/` import 금지 |
| **`web/src/components/{layout,thread,session,file}/**`** (`DEV`) | `contract/`, `stores/`, `components/ui/`, `vue`, `lucide-vue-next`, `markdown-it`, `dompurify` | `api/` 직접 import 및 `fetch`/`EventSource` 직접 호출 금지 |
| **`web/src/main.ts`, `App.vue`** (`DEV`) | 모든 레이어 (조립 전용) | 개별 HTTP/비즈니스 로직 구현 금지 |

### 2.3 3중 방어 구조 (Backend 대응)

1. **1차 — 쓰기 격리 (`guard-policy.yaml` 확장)**:
   - `PLAN`만 `web/src/contract/**` 수정 가능
   - `DEV`는 `web/src/contract/**` 및 `web/**/*.test.ts` 수정 금지
   - `TEST`는 `web/**/*.test.ts` 및 `web/src/contract/**` 열람(쓰기는 `*.test.ts`만)
2. **2차 — 정적·타입 게이트 (`make lint-frontend`)**:
   - `vue-tsc --noEmit` (템플릿 포함 strict 타입 검사)
   - `eslint`: `vue/component-api-style: ["error", ["script-setup"]]`, `@typescript-eslint/no-explicit-any: "error"`, `no-restricted-imports` 레이어 우회 차단
3. **3차 — 블랙박스 테스트 (`make test-frontend`, `TEST` 모드)**:
   - `api/` 단위 테스트(Mock `fetch`/`EventSource`), `stores/` 단위 테스트(Mock `ApiClient` + `createPinia()`), `components/` 블랙박스 테스트(Mock `Store` + `@vue/test-utils`)

---

## 3. 계약 명세 (`web/src/contract/`)

### 3.1 `schema.ts` (Go `contract/schema/*.go` 1:1 매핑)
- **에러 코드 (`ErrorCode`)**: `INVALID_INPUT` | `FORBIDDEN_ORIGIN` | `PATH_OUTSIDE_WORKSPACE` | `NOT_FOUND` | `INVALID_TRANSITION` | `FILE_TOO_LARGE` | `INTERNAL_ERROR`
- **공통 에러**: `ErrorDetail { code, message }`, `ErrorResponse { error }`
- **스레드/메시지**: `NodeRef`, `StatusTransition`, `MessageDetails`, `MessageResolution`, `Message`, `OverviewResponse`, `ThreadFilter`, `ThreadSummary`, `ThreadListResponse`, `GitDiffStat`, `ThreadDetailResponse`
- **요청/응답**: `SendMessageRequest`, `AskMessageRequest`, `AskMessageResponse`, `ReplyMessageRequest`, `ReplyMessageResponse`, `ApproveMessageResponse`, `RejectMessageRequest`, `CancelMessageRequest`
- **세션/정책**: `SessionState` (`WAIT` | `BLOCKED` | `ACTIVE` | `IDLE`), `SessionEvent`, `SessionView`, `SessionListResponse`, `PolicyRuleView`, `SessionPolicyResponse`, `ResetViolationsResponse`
- **파일**: `FileContentResponse { path, size_bytes, content_type, content }`
- **SSE 이벤트**: `SSEEventType` (`snapshot` | `handoffs_updated` | `approval_required` | `sessions_updated`) 및 각 페이로드(`SnapshotEventData`, `HandoffsUpdatedEventData`, `ApprovalRequiredEventData`, `SessionsUpdatedEventData`)

### 3.2 `api.ts` (13개 REST + 1개 SSE 계약)

| 메서드 | HTTP 엔드포인트 | 반환 타입 |
| :--- | :--- | :--- |
| `getOverview()` | `GET /api/overview` | `Promise<OverviewResponse>` |
| `listThreads(filter?)` | `GET /api/threads?box=&to_mode=&session_id=` | `Promise<ThreadListResponse>` |
| `getThread(rootId)` | `GET /api/threads/{root_id}` | `Promise<ThreadDetailResponse>` |
| `sendMessage(req)` | `POST /api/messages` | `Promise<Message>` |
| `askMessage(id, req)` | `POST /api/messages/{id}/ask` | `Promise<AskMessageResponse>` |
| `replyMessage(id, req)` | `POST /api/messages/{id}/reply` | `Promise<ReplyMessageResponse>` |
| `approveMessage(id)` | `POST /api/messages/{id}/approve` | `Promise<ApproveMessageResponse>` |
| `rejectMessage(id, req)` | `POST /api/messages/{id}/reject` | `Promise<Message>` |
| `cancelMessage(id, req?)` | `POST /api/messages/{id}/cancel` | `Promise<Message>` |
| `listSessions()` | `GET /api/sessions` | `Promise<SessionListResponse>` |
| `getSessionPolicy(id)` | `GET /api/sessions/{id}/policy` | `Promise<SessionPolicyResponse>` |
| `resetViolations(id)` | `POST /api/sessions/{id}/reset` | `Promise<ResetViolationsResponse>` |
| `readFile(path)` | `GET /api/files?path=` | `Promise<FileContentResponse>` |
| `EventStreamClient.connect(handlers)` | `GET /api/events` (SSE) | `() => void` (disconnect 함수) |

---

## 4. 화면 구성 및 HOTL UX 흐름

### 4.1 3단 고정 레이아웃
```text
┌──────────────────────────────────────────────────────────────────────────────┐
│ Guard Control Tower │ workspace_root │ SSE: Connected │ Pending: N │ Blocked │
├──────────────┬────────────────────────┬──────────────────────────────────────┤
│ 좌측 (240px) │ 중앙 (360px)           │ 우측 (flex-1)                        │
│              │                        │                                      │
│ [+ 새 메시지]│ [모드 필터: ALL/PLAN..]│ [스레드 선택 시: ThreadDetailPane]   │
│              │                        │  제목 · RootID · 보낸 세션 위반 수   │
│ 메일함       │ ┌────────────────────┐ │  탭: [메시지 타래|공유 보드|Git Diff]│
│ • 승인 대기  │ │ [WAIT] 제목        │ │  • 시간순 MessageCard 목록           │
│ • 진행 중    │ │ PLAN → DEV · 3건   │ │    - Details / Targets / References  │
│ • 전체       │ └────────────────────┘ │    - [승인] [반려] [답장] [질문]     │
│              │                        │                                      │
│ 활성 세션    │                        │ [세션 선택 시: SessionDetailPane]    │
│ • PLAN [ACT] │                        │  세션 메타 · [위반 초기화]           │
│ • DEV [BLK]  │                        │  • 이벤트 로그 (ALL / DENY 필터)     │
│ • TEST [IDL] │                        │  • 활성 정책 규칙 · Scope Lock 경로  │
└──────────────┴────────────────────────┴──────────────────────────────────────┘
                                                [References 클릭 시 우측 드로어]
```

### 4.2 주요 인터랙션 및 SSE 동기화
1. **최초 진입**: `overview`, `threads(box="all")`, `sessions` 병렬 조회 + `EventStreamClient.connect()` 연결.
2. **SSE 이벤트 반응 (`useEventSync`)**:
   - `snapshot`: 연결 상태 `connected` 전환 + 카운트 동기화.
   - `approval_required`: 브라우저 `Notification API`(권한 허용 시) 알림 발송 + `overview`·`threads` 재조회.
   - `handoffs_updated`: `overview`·`threads` 재조회; 현재 열린 스레드(`selectedRootId`)가 `updated_root_ids`에 포함되면 `getThread(selectedRootId)` 자동 재조회.
   - `sessions_updated`: `overview`·`sessions` 재조회; 세션 상세가 열려 있으면 해당 세션 정보 자동 갱신.
   - 연결 끊김 시 지수 백오프(1s → 2s → 4s → 최대 15s) 자동 재연결 + 상단 `Reconnecting` 배지 표시.
3. **액션 처리**:
   - `승인(Approve)`: 원클릭 실행(중복 클릭 방지 로딩 상태), `409 INVALID_TRANSITION` 시 토스트/배너 안내 후 스레드 자동 새로고침.
   - `반려(Reject)`: `RejectModal`에서 사유 필수 입력 후 전송.
   - `새 메시지(Send)` / `답장(Reply)` / `질문(Ask)`: `ComposeModal`, `ReplyAskModal`에서 입력 검증 후 전송.
   - `References` 클릭: `FilePreviewDrawer`로 `/api/files?path=...` 조회(`.md`는 `markdown-it` + `dompurify`, 그 외는 `<pre class="font-mono">` 표시).

---

## 5. 글로벌 디자인 토큰 (다크 모드 전용, 하드코딩 금지)

모든 색상·타이포그래피·레이아웃 치수는 `PLAN`이 정의한 [web/src/styles/tokens.css](../../web/src/styles/tokens.css)의 Tailwind v4 `@theme` 블록을 단일 원천(SSOT)으로 사용한다. `web/src/style.css`에서 `@import "tailwindcss";`와 `@import "./styles/tokens.css";`를 로드하며, **컴포넌트(`.vue`) 내부에서는 원시 팔레트(`bg-slate-*`, `text-gray-*`, `#hex` 등)나 임의 폰트 크기를 하드코딩하지 않고 시맨틱 토큰 클래스만 사용한다.**

### 5.1 서피스 · 경계선 · 텍스트 · 액션 토큰
- **배경 계층**: 앱 캔버스 `bg-canvas`, 사이드바/목록 `bg-surface`, 카드/모달 `bg-surface-elevated`, 호버/활성 `bg-surface-hover`/`bg-surface-active`, 모달 백드롭 `bg-backdrop`
- **경계선**: 기본 `border-border-subtle`, 강조 `border-border-strong`, 포커스 `ring-focus-ring`
- **텍스트**: 본문 `text-fg-primary`, 보조 `text-fg-secondary`, 비활성/메타 `text-fg-muted`
- **액션**: Primary `bg-action-primary hover:bg-action-primary-hover`, Approve `bg-action-approve hover:bg-action-approve-hover`, Danger `bg-action-danger hover:bg-action-danger-hover`

### 5.2 시맨틱 상태 컬러 매핑 (`StatusBadge.vue`)
| 구분 | 상태 | 토큰 클래스 |
| :--- | :--- | :--- |
| **세션** | `WAIT` | `bg-status-wait-bg text-status-wait border-status-wait-border` |
| **세션** | `BLOCKED` | `bg-status-blocked-bg text-status-blocked border-status-blocked-border` |
| **세션** | `ACTIVE` | `bg-status-active-bg text-status-active border-status-active-border` |
| **세션** | `IDLE` | `bg-status-idle-bg text-status-idle border-status-idle-border` |
| **메시지** | `pending_approval` | `bg-status-wait-bg text-status-wait border-status-wait-border` |
| **메시지** | `queued`, `delivered`, `in_progress` | `bg-status-info-bg text-status-info border-status-info-border` |
| **메시지** | `waiting_response` | `bg-status-waiting-bg text-status-waiting border-status-waiting-border` |
| **메시지** | `resolved` | `bg-status-active-bg text-status-active border-status-active-border` |
| **메시지** | `rejected`, `cancelled` | `bg-status-blocked-bg text-status-blocked border-status-blocked-border` |

### 5.3 타이포그래피 · 치수 · 프리미티브
- **타이포그래피**: 페이지/스레드 제목 `text-page-title font-semibold`, 섹션/패널 제목 `text-section-title font-semibold`, 본문 `text-body`, 메타/라벨 `text-meta text-fg-secondary`, 티켓 ID·경로·`Targets`·`git diff` `font-mono text-code`
- **레이아웃 치수**: 사이드바 `w-sidebar`(240px), 스레드 목록 `w-thread-list`(360px), 상단 헤더 `h-topbar`(48px)
- **공통 프리미티브**: 4종(`StatusBadge`, `ActionButton`, `ModalDialog`, `EmptyState`)을 모든 화면에서 재사용한다.

---

## 6. 빌드·임베드 파이프라인 및 품질 게이트

### 6.1 `Makefile` 타겟 추가
- `web-install`: `cd web && npm ci`
- `lint-frontend`: `cd web && npm run typecheck && npm run lint` (`vue-tsc --noEmit` + `eslint`)
- `test-frontend`: `cd web && npm run test -- --run` (`vitest`)
- `web-build`: `cd web && npm run build && rm -rf ../internal/adapters/web/dist && cp -r dist ../internal/adapters/web/dist`
- `build-web-full`: `web-build` → `build-web` (`./guard-web` 단일 바이너리 생성)

### 6.2 `guard-policy.yaml` 프론트엔드 격리 규칙 보강
- `PLAN` 쓰기 허용에 `web/src/contract/**` 추가
- `DEV` 쓰기 금지에 `web/src/contract/**` 추가 (기존 `*.test.ts` 읽기/쓰기 차단은 이미 적용됨)
- `TEST` 읽기 허용에 `web/src/contract/**` 추가 (기존 `*.test.ts` 읽기/쓰기는 이미 적용됨)
