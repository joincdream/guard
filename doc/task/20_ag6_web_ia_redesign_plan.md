# AG-6: Guard Web HOTL 대시보드 정보 구조(IA) 재설계

- **Jira Ticket**: [AG-6](https://joincdream.atlassian.net/browse/AG-6)
- **연관 티켓**: [AG-5](https://joincdream.atlassian.net/browse/AG-5) (활성 세션 클릭 가능성 및 작업 로그 진입 UX 개선)
- **인터랙티브 프로토타입 (확정본)**: [20_ag6_web_ia_prototype.html](./20_ag6_web_ia_prototype.html)
- **상태**: **Done (Stage 1~4 완료 · 최종 리뷰 결함 0건 통과)**
- **사전 리뷰 리포트**: [ag6_web_ia_redesign_pre_review.md](../review/ag6_web_ia_redesign_pre_review.md) (High 2 · Medium 2 · Low 1 전량 반영)
- **최종 리뷰 리포트**: [ag6_web_ia_redesign_stage4_review.md](../review/ag6_web_ia_redesign_stage4_review.md) (결함 0건, 최종 승인)
- **완료일**: 2026-12-11

---

## 1. 배경 및 목표

`guard-web`은 AI 에이전트 팀이 가드레일(`guard-policy.yaml`) 안에서 안전하게 작업하도록 감독하고, 사람의 판단이 필요한 시점에 즉시 개입하는 **HOTL(Human-On-The-Loop) 대시보드**다.

기존 인터페이스는 기본 기능이 모두 구현되어 있었으나, 정보 관리 관점에서 도메인 축이 혼재되어 시니어 개발자가 화면을 탐색할 때 예상과 다른 결과가 출력되는 문제가 있었다. 본 문서는 **확정된 3-Axis IA 및 단일 용어 체계**를 기준으로 백엔드·프론트엔드 계약, 컴포넌트 변경 범위, 검증 기준을 최종 명세한다.

### 확정된 핵심 설계 결정 (ADR 요약)

| # | 결정 항목 | 확정 내용 | 근거 |
| :-: | :--- | :--- | :--- |
| ADR-1 | **사이드바 `라벨` 폐지 및 3-Axis 분리** | `핸드오프` / `활성 세션` / `설정(가드레일 정책)` 3개 축으로 분리하고, 모드는 각 축 내부의 필터·배지·탭으로 표현 | `라벨`의 세션 상태 표시와 스레드 필터 동작 간 정체성 혼재 해소 |
| ADR-2 | **`+ 새 메시지 / ComposeModal` 제거** | 웹 UI에서 핸드오프 발행 버튼 및 모달을 완전 제거 | 작업 지시·실행 확인은 피드백 루프가 완결되는 CLI 역할이며, `guard-web`은 **승인·검수·실시간 관제·정책 열람 전용** |
| ADR-3 | **실시간 로그 vs 정적 정책 분리** | `SessionDetailPane` 하단 정책 목록을 제거하고 사이드바 `설정 > 가드레일 정책`으로 독립. 로그 내 정책 링크는 **`DENY` 이벤트의 `[rule_name]` 한정**으로 제공 | 자주 관찰하는 변동 로그와 간혹 참조하는 정적 설정의 분리. `ALLOW` 로그의 시각적 노이즈 제거 |
| ADR-4 | **단일 용어 체계 (Glossary)** | `Blocked`/`차단 세션`/`Violations`/`WORK`/`open`/`closed` 혼용 폐지 → **`DENY` / `승인 대기` / `진행 중` / `종료됨` / `WORKING` / `IDLE`**로 일괄 통일 | Fire-and-Forget 구조상 물리적 세션 차단 기능이 없으므로 실제 동작과 100% 일치하는 용어 사용 |

---

## 2. 현행(As-Is) IA 진단 요약

| # | 현행 문제 | 코드 근거 | 해결 방향 |
| :-: | :--- | :--- | :--- |
| 1 | 사이드바 `라벨` 정체성 혼재 (숫자=세션, 클릭=스레드) | `SidebarPane.vue`, `useThreadStore.ts` | `라벨` 폐지 → `핸드오프` 인라인 모드 필터 + `활성 세션` 분리 |
| 2 | 활성 세션 0개 시 상단 세션 바 은닉 및 메일함 중복 | `ThreadListPane.vue` | `SessionListPane` 신설 + 빈 상태(`guard run` 안내) 명시 |
| 3 | 최상단 `+ 새 메시지` (Gmail 잔재) | `SidebarPane.vue`, `ComposeModal.vue` | 웹 UI에서 완전 제거 (CLI 발행 ↔ Web 승인·관제 분리) |
| 4 | `SessionDetailPane` 하단에 묻힌 정책 목록 | `SessionDetailPane.vue` | `PolicyCatalogPane` 신설 + `GET /api/policies` 연동 |
| 5 | 상단 `Pending` / `Blocked` 배지 클릭 불가 | `AppShell.vue` | `승인 대기: N` / `DENY 세션: N` 클릭 퀵 점프 버튼화 |
| 6 | 용어·카운트 불일치 (`Blocked`, `Violations`, `WORK`, `open`) | 전 컴포넌트 | 단일 용어 체계(3.4절) 일괄 적용 |

---

## 3. 확정(To-Be) 정보 구조(IA)

### 3.1 3-Axis HOTL Control Tower

1. **축 1 — 핸드오프 (`Handoffs`)**: *사람의 개입·검수 큐*
   - `승인 대기`, `진행 중`, `종료됨` (목록 상단 인라인 모드 필터 칩 `전체 | PLAN | DEV | TEST | REVIEW` 조합)
   - 스레드 상세(`ThreadDetailPane`): `메시지 타래` / `공유 보드` / `Git Diff` + 승인·반려(`RejectModal` 유지)·종료·다시 열기·삭제(`ConfirmDeleteModal` 유지)
2. **축 2 — 활성 세션 (`Sessions`)**: *실시간 런타임 관제*
   - `전체 세션` 대시보드(`SessionListPane`) + 실행 중인 개별 세션 목록
   - 세션 상세(`SessionDetailPane`): **실시간 도구 호출 로그(`ALL`/`DENY`)**, `Scope Lock(allowed_write_paths)`, **`DENY 초기화`**에 집중. `ALLOW` 이벤트에는 정책 링크를 두지 않고 **`DENY` 이벤트의 `[rule_name]`** 클릭 시에만 정책 화면으로 점프
3. **축 3 — 설정 (`Config`) > 가드레일 정책 (`Policies`)**: *정적 설정 참조*
   - `guard-policy.yaml`의 모드별(`PLAN / DEV / TEST / REVIEW`) 규칙 열람(`PolicyCatalogPane`)
   - **활성 세션이 0개인 상태에서도** 언제든 워크스페이스 정책 확인 가능

### 3.2 내비게이션 계층 및 클릭 흐름도

#### ① IA 계층 구조도

```mermaid
flowchart LR
    ROOT["Guard Control Tower (guard-web)"]

    ROOT --> TOP["Topbar (글로벌 상태 & 퀵 점프)"]
    ROOT --> SIDE["Sidebar (3-Axis 내비게이션)"]
    ROOT --> DRW["Global Drawers & Modals"]

    TOP --> T_SSE["SSE 연결 상태"]
    TOP --> T_PEND["승인 대기 N (클릭 점프)"]
    TOP --> T_DENY["DENY 세션 N (클릭 점프)"]
    TOP --> T_LOG["로그 드로어 버튼"]

    SIDE --> AX1["축 1: 핸드오프 (HANDOFFS)"]
    SIDE --> AX2["축 2: 활성 세션 (SESSIONS)"]
    SIDE --> AX3["축 3: 설정 (CONFIG)"]

    AX1 --> H_PEND["승인 대기 (pending_approval)"]
    AX1 --> H_OPEN["진행 중 (open)"]
    AX1 --> H_CLOSED["종료됨 (closed)"]

    AX2 --> S_ALL["전체 세션 (SessionListPane)"]
    AX2 --> S_ITEM["개별 활성 세션 (예: DEV · a1b2c3d4)"]

    AX3 --> P_VIEW["가드레일 정책 (PolicyCatalogPane)"]

    DRW --> D_FILE["FilePreviewDrawer (참조 파일)"]
    DRW --> D_LOG["EventLogDrawer (시스템 로그)"]
    DRW --> M_REJ["RejectModal (반려 사유)"]
    DRW --> M_DEL["ConfirmDeleteModal (삭제 확인)"]
```

#### ② 클릭-화면 전환 흐름도 (User Flow)

```mermaid
flowchart TD
    TB_PEND["Topbar: 승인 대기 N"] --> TL["ThreadListPane (함 + 모드 필터 칩)"]
    SB_HANDOFF["Sidebar: 승인 대기 / 진행 중 / 종료됨"] --> TL
    TL -->|"모드 칩 클릭 (전체/PLAN/DEV/TEST/REVIEW)"| TL
    TL -->|"스레드 행 클릭"| TD["ThreadDetailPane (메시지 타래 / 공유 보드 / Git Diff)"]

    TB_DENY["Topbar: DENY 세션 N"] --> SL["SessionListPane (전체 활성 세션 현황)"]
    SB_SESS_ALL["Sidebar: 전체 세션"] --> SL
    SL -->|"세션 카드 클릭"| SD["SessionDetailPane (실시간 도구 로그 / DENY 초기화)"]
    SB_SESS_ITEM["Sidebar: 개별 세션 아이템"] --> SD

    SB_POL["Sidebar: 가드레일 정책"] --> PC["PolicyCatalogPane (모드별 정적 정책 규칙)"]

    TD -->|"발신자 DENY 배지 클릭"| SD
    SD -->|"Active Handoff ID 클릭"| TD
    SD -->|"DENY 이벤트 rule_name 클릭"| PC
    TD -->|"참조 파일 경로 클릭"| D_FILE["FilePreviewDrawer"]
```

### 3.3 화면별 역할 및 기대 출력 계약 (Predictability Contract)

| 클릭 대상 | 위치 | 화면 전환 (`MainViewMode`) | 기대 출력 |
| :--- | :--- | :--- | :--- |
| **`승인 대기`** | 사이드바 · 핸드오프 / 상단 바 배지 | `thread_list` (`box=pending_approval`) | 승인 대기 스레드 목록 + 상단 모드 필터 칩 (세션 칩 바 없음) |
| **`진행 중`** | 사이드바 · 핸드오프 | `thread_list` (`box=open`) | 진행 중 스레드 목록 + 상단 모드 필터 칩 |
| **`종료됨`** | 사이드바 · 핸드오프 | `thread_list` (`box=closed`) | 종료됨 스레드 목록 + 상단 모드 필터 칩 |
| **모드 필터 칩** | `ThreadListPane` 상단 툴바 | 현재 `box` 유지 + 모드 필터 적용 | 현재 함 내에서 해당 모드 관련 스레드만 필터링 |
| **스레드 행** | `ThreadListPane` | `thread_detail` (`ThreadDetailPane`) | 뒤로가기(현재 함), 이전/다음, `종료`/`다시 열기`, 삭제 + 탭(`메시지 타래` / `공유 보드` / `Git Diff`) |
| **`전체 세션`** | 사이드바 · 활성 세션 / 상단 `DENY 세션` 배지 | `session_list` (`SessionListPane`) | 모든 활성 세션 카드(모드, ID, `WORKING`/`IDLE`, `current_tool` + 경과시간, `active_task_summary`, `DENY N`). 0개일 때 `guard run` 실행 안내 |
| **개별 세션 아이템** | 사이드바 · 활성 세션 / `SessionListPane` | `session_detail` (`SessionDetailPane`) | 세션 헤더(모드, ID, PID, 경로, `Scope Lock`, `DENY 초기화`) + 실시간 도구 호출 로그(`ALL`/`DENY`) |
| **`가드레일 정책`** | 사이드바 · 설정 | `policy_catalog` (`PolicyCatalogPane`) | `guard-policy.yaml` 출처 + 모드 탭(`PLAN / DEV / TEST / REVIEW`) + 규칙 카드 목록 |
| **`Active: <handoff_id>`** | `SessionDetailPane` 헤더 | `thread_detail` | 해당 세션이 수행 중인 스레드로 이동 |
| **`Session <sid> DENY: N`** | `ThreadDetailPane` 헤더 | `session_detail` | 해당 발신자 세션 상세로 이동 |
| **`DENY` 이벤트 `[rule_name]`** | `SessionDetailPane` (`DENY` 한정) | `policy_catalog` | 해당 모드 탭으로 전환 및 차단 원인 규칙 하이라이트 (`ALLOW` 이벤트에는 미노출) |
| **참조 파일 경로** | `MessageCard` | Drawer (`FilePreviewDrawer`) | 우측 드로어에서 워크스페이스 파일 원문 열람 |
| **`로그`** | 상단 바 우측 | Drawer (`EventLogDrawer`) | SSE 연결·API 오류·액션 결과 시스템 로그 열람 |

### 3.4 단일 용어 체계 (Glossary) 및 상태 규칙

모든 화면에서 동일한 개념은 반드시 아래 단일 용어만 사용한다.

| 개념 | 폐지 표현 | 통일 용어 | 적용 위치 |
| :--- | :--- | :--- | :--- |
| **정책 거부** | `Blocked`, `차단 세션`, `Violations`, `위반` | **`DENY`** | 상단 바 `DENY 세션: N` · 사이드바/카드/상세 `DENY N` · 로그 필터 `DENY` · 버튼 `DENY 초기화` |
| **승인 대기** | `Pending: N` | **`승인 대기`** | 상단 바 `승인 대기: N` · 사이드바 `승인 대기` · 스레드/메시지 배지 `승인 대기` |
| **스레드 상태** | `받은 편지함 (Open)`, `open`, `종료됨 (Closed)`, `closed`, `스레드 닫기` | **`진행 중`** / **`종료됨`** | 사이드바 · 목록 헤더 · 상세 배지 · 액션 버튼(`종료` / `다시 열기`) |
| **메시지 상태** | `pending_approval`, `sent`, `rejected` | **`승인 대기`** / **`전달 완료`** / **`반려됨`** | 메시지 카드 상태 배지 |
| **세션 활동** | `ACTIVE`, `WORK` | **`WORKING`** / **`IDLE`** | 사이드바 · 세션 카드 · 세션 상세 |

- **기본 진입 화면**: 고정 기본값 **`진행 중`** (`thread_list`, `box=open`)
- **세션 상태 시각 신호**:
  - `violation_count > 0` (`DENY` 발생): `bg-status-blocked` (붉은 점 + `DENY N`)
  - `WORKING`: `bg-status-active animate-pulse` (초록 맥박 점 + 실행 중 도구명)
  - `IDLE`: `bg-status-idle` (회색 점)

---

## 4. 기술 설계 및 계약 명세 (Contract-First)

> **주의**: `internal/adapters/web/contract/**`, `internal/adapters/web/contract_check_test.go`, `web/src/contract/**`는 **PLAN 소유 계약 파일**이다. 반드시 PLAN 모드에서 계약을 선행 갱신한 뒤 DEV 모드로 핸드오프한다.

### 4.1 백엔드 API 확장: `GET /api/policies` · 양방향 `mode` 필터 · `active_root_id`

1. **`GET /api/policies` (`SessionService.GetWorkspacePolicies`로 단일 확정)**
   - 기존 [policy_repo.go](file:///home/yundream/mytask/kms/guard/internal/adapters/web/internal/storage/policy_repo.go)의 `LoadForWorkspace(workspaceRoot)`를 재사용하여, `NewSessionServiceFunc`·`RouterConfig`·`contract_check_test.go` 화이트리스트 변경 없이 `SessionService`에 읽기 전용 메서드를 추가한다.
   - **Service 메서드**: `GetWorkspacePolicies(ctx context.Context) (schema.WorkspacePoliciesResponse, error)`
   - **Response DTO (`schema.WorkspacePoliciesResponse`)**:
     - `Rules` JSON 태그는 빈 슬라이스가 `[]`로 직렬화되도록 `omitempty` 없이 `json:"rules"`로 선언한다.
     - 정책 파싱 경고(`snap.Warnings`)는 기존 `GetSessionPolicy`와 동일하게 `emitPolicyWarningsIfChanged`로 발행한다.
     - 정책 파일이 없거나 비어 있으면 `rules: []`와 함께 `200 OK`를 반환한다.
   ```json
   {
     "workspace_root": "/home/yundream/mytask/kms/guard",
     "policy_source": "guard-policy.yaml",
     "warnings": [],
     "rules": [
       {
         "name": "dev-deny-tests",
         "mode": "dev",
         "type": "write",
         "patterns": ["**/*_test.go", "**/*.test.ts"],
         "exclude_patterns": [],
         "message": "DEV 모드에서는 테스트 파일 접근이 차단됩니다."
       }
     ]
   }
   ```
2. **스레드 양방향 모드 필터 (`GET /api/threads?mode=<mode>`) — Phase 1 포함**
   - `schema.ThreadFilter`에 `Mode string` 필드를 추가해 `From.Mode` 또는 `To.Mode` 중 하나라도 일치하는 스레드를 매칭한다(기존 `ToMode`/`to_mode`는 하위 호환 유지).
   - 프로토타입과 실제 UI 간 `PLAN -> DEV` 티켓 필터링 불일치를 원천 방지한다.
3. **세션 활성 스레드 루트 ID (`SessionView.ActiveRootID`)**
   - `schema.SessionView`에 `ActiveRootID string` (`json:"active_root_id,omitempty"`)을 추가하고, `ListSessions`에서 `ActiveHandoffID`에 해당하는 메시지의 `RootID`를 매핑한다.
   - `SessionDetailPane`의 `Active` 링크는 `active_root_id`가 존재할 때만 클릭 링크로 노출하여 자식 메시지 ID 전달로 인한 `404 NOT_FOUND`를 방지한다.
4. **백엔드 수정 대상**
   - PLAN 소유: `internal/adapters/web/contract/schema/session.go`, `internal/adapters/web/contract/schema/thread.go`, `internal/adapters/web/contract/service.go`
   - DEV 구현: `internal/adapters/web/internal/service/session_service.go`, `internal/adapters/web/internal/service/thread_service.go`, `internal/adapters/web/internal/api/router.go`, `internal/adapters/web/internal/api/session_handler.go`, `internal/adapters/web/internal/api/thread_handler.go`

### 4.2 프론트엔드 계약 변경 (`web/src/contract/`)

1. **`web/src/contract/schema.ts`**
   - `WorkspacePoliciesResponse` 추가 (`workspace_root`, `policy_source`, `warnings?`, `rules: PolicyRuleView[]`).
   - `ThreadFilter`에 `mode?: string` 추가 (양방향 모드 필터; 기존 `to_mode?` 하위 호환 유지).
   - `SessionView`에 `active_root_id?: string` 추가.
2. **`web/src/contract/api.ts`**
   - `ApiClient`에 `getPolicies(): Promise<WorkspacePoliciesResponse>;` 추가.
   - `ApiClient.sendMessage` 및 `getSessionPolicy`는 백엔드 REST 하위 호환을 위해 계약은 유지한다(UI 호출만 제거).
3. **`web/src/contract/store.ts`**
   - `PolicyStoreContract` (**신규**):
     ```ts
     export interface PolicyStoreContract {
       policies: WorkspacePoliciesResponse | null;
       loading: boolean;
       error: string | null;

       fetchPolicies(): Promise<void>;
     }
     ```
   - `ThreadStoreContract`:
     - `modeFilter: string` 및 `setModeFilter(mode: string): Promise<void>`로 양방향 모드 필터 계약 확정 (`toModeFilter` / `setToModeFilter` 대체).
     - `sendMessage`는 백엔드/테스트 하위 호환을 위해 계약 유지(UI에서 미호출).
   - `SessionStoreContract`:
     - `selectedPolicy` 제거 (`SessionDetailPane`에서 정책 목록 제거됨에 따라 `useSessionStore.selectSession()` 및 `useEventSync.onSessionsUpdated()`의 불필요한 `/policy` 반복 호출 제거).
4. **`web/src/contract/components.ts`**
   - `MainViewMode`:
     ```ts
     export type MainViewMode =
       | 'thread_list'
       | 'thread_detail'
       | 'session_list'
       | 'session_detail'
       | 'policy_catalog';
     ```
   - `AppShellProps` / `AppShellEmits`:
     - `AppShellProps`에 **`denySessionCount: number` 필수 추가** — 정본은 반드시 `sessionStore.sessions.filter(s => s.violation_count > 0).length`이며 `overview.blocked_sessions`는 사용하지 않는다.
     - `AppShellEmits`에 `jumpPending: []`, `jumpDenySessions: []` 추가.
   - `SidebarPaneProps` / `SidebarPaneEmits`:
     - 제거: `compose`, `selectLabel`, `toModeFilter`
     - 추가 Props: `activeView: MainViewMode`, `selectedSessionId: string | null`, `policyRuleCount?: number`
     - Emits: `selectBox: [box: ThreadBoxFilter]`, `selectSessionOverview: []`, `selectSession: [sessionId: string]`, `selectPolicies: []`
   - `ThreadListPaneProps` / `ThreadListPaneEmits`:
     - 제거: `activeSessions`, `selectSession`
     - 추가 Props: `modeFilter: string`, `labelModes?: readonly string[]`
     - Emits: `selectThread: [rootId: string]`, `selectModeFilter: [mode: string]`
   - `ThreadDetailPaneEmits`:
     - 추가: `openSession: [sessionId: string]`
   - `SessionListPaneProps` / `SessionListPaneEmits` (**신규**):
     - Props: `sessions: SessionView[]`, `loading: boolean`
     - Emits: `selectSession: [sessionId: string]`
   - `SessionDetailPaneProps` / `SessionDetailPaneEmits`:
     - 제거: `policy: SessionPolicyResponse | null`
     - 추가 Emits: `openThread: [rootId: string]`, `openPolicyRule: [mode: string, ruleName: string]`
   - `PolicyCatalogPaneProps` / `PolicyCatalogPaneEmits` (**신규**):
     - Props: `policies: WorkspacePoliciesResponse | null`, `activeMode: string`, `highlightRuleName?: string | null`, `loading: boolean`, `error: string | null`, `labelModes?: readonly string[]`
     - Emits: `selectMode: [mode: string]`

### 4.3 프론트엔드 파일 변경 매트릭스 및 엣지 케이스 처리

| 구분 | 파일 경로 | 변경 내용 |
| :---: | :--- | :--- |
| **신규** | `web/src/components/session/SessionListPane.vue` | 전체 활성 세션 현황 카드 그리드 + 활성 세션 0개 시 `guard run` 안내 빈 상태 |
| **신규** | `web/src/components/policy/PolicyCatalogPane.vue` | 모드 탭(기본 4모드 + 정책/세션에서 발견된 커스텀 모드 동적 병합)별 `guard-policy.yaml` 규칙 뷰어 + `highlightRuleName` 강조. `highlightRuleName`이 정책에 없는 내장 보호 규칙(`ruleHandoffSelfApproveBlock` 등)일 경우 상단 안내 배너 표시 |
| **신규** | `web/src/stores/usePolicyStore.ts` | `GET /api/policies` 조회 상태 관리 (`PolicyStoreContract` 컴파일 타임 락 검증) |
| **수정** | `web/src/api/guardApi.ts` | `getPolicies()` HTTP 호출 및 `listThreads`의 `mode` 쿼리 파라미터 직렬화 구현 |
| **수정** | `web/src/stores/useThreadStore.ts` | `modeFilter` / `setModeFilter(mode)`로 전환하고 현재 `boxFilter` 유지 |
| **수정** | `web/src/stores/useSessionStore.ts` | `selectedPolicy` 제거 및 `selectSession`의 `/policy` 호출 제거 |
| **수정** | `web/src/stores/useEventSync.ts` | `onSessionsUpdated`의 세션 정책 재조회 제거 |
| **수정** | `web/src/components/ui/StatusBadge.vue` | 한글 상태 라벨(`승인 대기`, `전달 완료`, `반려됨`, `진행 중`, `종료됨`)의 `resolvedTone` 자동 매핑 보강 |
| **수정** | `web/src/components/layout/AppShell.vue` | `Pending`/`Blocked` 배지 → 클릭 가능한 `승인 대기: N` / `DENY 세션: N`(`denySessionCount` 기반) 버튼 전환 |
| **수정** | `web/src/components/layout/SidebarPane.vue` | `+ 새 메시지`·`라벨` 제거 → 3-Axis(`핸드오프` / `활성 세션` / `설정 > 가드레일 정책`) 개편 |
| **수정** | `web/src/components/thread/ThreadListPane.vue` | 세션 칩 바 제거, 모드 인라인 필터 칩 바(커스텀 모드 포함) 추가, 용어 통일(`진행 중`/`종료됨`) |
| **수정** | `web/src/components/thread/ThreadDetailPane.vue` | 상태 배지·버튼 용어 통일(`진행 중`/`종료됨`/`종료`), `sender_violations` 중 **`count > 0`인 세션만** `Session <sid> DENY: N` 클릭 배지로 노출 (`openSession`) |
| **수정** | `web/src/components/thread/MessageCard.vue` | 메시지 상태 배지를 `승인 대기`(`wait`) / `전달 완료`(`active`) / `반려됨`(`blocked`)로 통일 |
| **수정** | `web/src/components/session/SessionDetailPane.vue` | 하단 `PolicyRuleList` 제거, 헤더에서 `session.allowed_write_paths`를 `Scope Lock`으로 직접 렌더링, `WAIT`/`BLOCKED` 배지 제거 → `DENY N`(`violation_count > 0`) + `WORKING`/`IDLE`만 표시, `session.active_root_id` 기반 `Active` 링크 + **`DENY` 이벤트 한정 `[rule_name]`** 클릭 점프 |
| **수정** | `web/src/App.vue` | `ComposeModal` 제거, 5-뷰(`MainViewMode`) 라우팅, `denySessionCount` 정본 주입, 상호 점프 핸들러 연결 (`RejectModal`, `ConfirmDeleteModal` 유지) |
| **삭제** | `web/src/components/thread/ComposeModal.vue` | 웹 UI 발행 기능 제거에 따라 삭제 |
| **삭제** | `web/src/components/session/PolicyRuleList.vue` | `SessionDetailPane`에서 정책 분리 후 소비자 소멸로 삭제 (`PolicyCatalogPane`으로 대체) |

### 4.4 디자인 토큰 및 프론트엔드 계약 불변식

- 모든 신규/수정 Vue 컴포넌트는 [web/src/styles/tokens.css](file:///home/yundream/mytask/kms/guard/web/src/styles/tokens.css)의 `@theme` 시맨틱 토큰만 사용한다.
- 프로토타입 HTML의 인라인 `style=`/`rgba()`를 그대로 복사하지 않으며, 하이라이트 카드 등은 반드시 시맨틱 토큰 클래스(예: `border-status-wait bg-status-wait-bg ring-1 ring-status-wait-border`)를 사용한다.
- 원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`/`:style=`, 임의 대괄호 값(`-[...]`), `<style>` 블록을 금지한다.
- Props/Emits는 반드시 `web/src/contract/components.ts`에서 import해 `defineProps<...>()` / `defineEmits<...>()`로 직접 소비한다.

### 4.5 Phase 2 (후속 선택 과제)

- URL 해시 동기화 (`#/handoffs/pending`, `#/sessions/<id>`, `#/policies/dev`)

---

## 5. 검증 기준 (Acceptance Criteria) 및 품질 게이트

### 기능·UX 검증 체크리스트
- [x] 좌측 사이드바에서 `+ 새 메시지` 버튼과 `라벨` 섹션이 제거되고 `핸드오프` / `활성 세션` / `설정(가드레일 정책)` 3축으로 분리되어 있다.
- [x] `핸드오프`의 모든 함(`승인 대기`, `진행 중`, `종료됨`)에서 상단 모드 필터 칩이 현재 함을 유지한 채 정상 동작한다.
- [x] `활성 세션 > 전체 세션` 클릭 시 실행 중인 세션 현황(0개일 때 `guard run` 안내)이 출력되며, 개별 세션 클릭 시 실시간 로그 중심의 `SessionDetailPane`이 열린다.
- [x] `SessionDetailPane` 하단에 정책 목록이 노출되지 않으며, `ALLOW` 이벤트에는 정책 링크를 표시하지 않고 **`DENY` 이벤트의 `[rule_name]`** 클릭 시에만 `PolicyCatalogPane`의 해당 모드·규칙으로 이동해 하이라이트된다.
- [x] 활성 세션이 0개인 상태에서도 `설정 > 가드레일 정책` 클릭 시 `GET /api/policies`를 통해 `guard-policy.yaml` 규칙을 정상 열람할 수 있다.
- [x] 상단 바 `승인 대기: N` / `DENY 세션: N` 배지 클릭 시 각각 `승인 대기` 목록과 `전체 세션` 화면으로 즉시 이동한다.
- [x] 기존 `RejectModal`(반려 사유 입력)과 `ConfirmDeleteModal`(삭제 확인)이 정상 동작한다.
- [x] 모든 화면에서 `Blocked`/`차단 세션`/`Violations`/`WORK`/`open`/`closed` 혼용 표현이 제거되고 단일 용어 체계(`DENY`/`승인 대기`/`진행 중`/`종료됨`/`WORKING`/`IDLE`)로 통일되어 있다.

### 자동화 품질 게이트
```bash
make lint-frontend
make contract-check-frontend
make review-web
```

---

## 6. 모드별 작업 분담 (Guardrail Handoff Plan)

| 순서 | 담당 모드 | 작업 내용 |
| :-: | :--- | :--- |
| 1 | **PLAN** | 백엔드 계약(`GET /api/policies`, `ThreadFilter.Mode`, `SessionView.ActiveRootID`) 및 프론트엔드 계약(`web/src/contract/{schema,api,store,components}.ts`) 갱신 후 DEV로 핸드오프 |
| 2 | **DEV** | 백엔드 `GET /api/policies`·양방향 `mode` 필터·`active_root_id` 구현 + 프론트엔드 3-Axis IA 컴포넌트(`SessionListPane`, `PolicyCatalogPane`, `usePolicyStore` 등) 구현, `ComposeModal`·`PolicyRuleList` 제거, 용어 일괄 통일 후 TEST로 핸드오프 |
| 3 | **TEST** | 백엔드 `GET /api/policies`·양방향 `mode` 필터 테스트 + 프론트엔드 컴포넌트/스토어 테스트 갱신(`ComposeModal`·`PolicyRuleList` 테스트 제거 포함) 및 E2E 검증 후 REVIEW로 핸드오프 |
| 4 | **REVIEW** | `make review-web` 실행 및 디자인 토큰·계약·단일 용어 체계 준수 여부 최종 리뷰 |
