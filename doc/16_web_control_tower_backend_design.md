# [16_web_control_tower_backend_design.md] Guard 웹 대시보드(`guard web`) Backend 설계서

- **작성일**: 2026-12-01
- **상태**: 리뷰 대기 (1~7단계 완료: DTO · Interface 계약 명세 포함)
- **기술 스택**: Go 1.27.1 · 표준 `net/http` (`http.ServeMux`) · SSE (`text/event-stream`) · `//go:embed` · 기존 `internal/hub/*` (`handoff.Coordinator`, `session.Manager`, `policy`)
- **관련 문서**:
  - [web_control_tower_dev_plan.md](./task/web_control_tower_dev_plan.md)
  - [13_handoff_v2_ticket_design.md](./13_handoff_v2_ticket_design.md)
  - [03_tui_control_tower.md](./03_tui_control_tower.md)

---

## 1. 타깃 페르소나

### 1.1 프로필: 로컬에서 AI 에이전트로 개발하는 개발자
- **역할**: 설계, 코드 리뷰, 주요 의사결정을 직접 맡고, 구현·테스트 작성·버그 수정은 로컬에서 돌리는 AI 코딩 에이전트(`PLAN`, `DEV`, `TEST` 등)에 맡기는 개발자.
- **개발 환경**:
  - 로컬 PC(Linux / macOS / WSL2) 또는 원격 개발 서버(SSH 포트 포워딩).
  - 터미널과 IDE를 함께 띄워 두고, 하나의 프로젝트에서 2~4개의 AI 세션을 동시에 실행.
  - 각 세션은 `guard` 가드레일(모드별 읽기·쓰기·명령어 제한, Handoff Scope Lock) 안에서 동작.

### 1.2 평소 작업 흐름 (HOTL: Human-on-the-Loop)
1. **작업 분배**: `PLAN` 세션에서 설계 문서를 만들고, `DEV` 세션에 `task` Handoff를 보낸다.
2. **승인 처리 (`pending_approval`)**: 쓰기 범위(Scope Lock)가 바뀌거나 모드 간 작업이 넘어갈 때, 내용을 확인한 뒤 승인(`approve`)하거나 반려(`reject`)한다.
3. **모니터링 및 개입**: 평소에는 브라우저 탭에 대시보드를 띄워 두고 다른 작업을 하다가, 에이전트가 정책에 막혀 멈추거나(`BLOCKED`) 승인·질문 요청(`pending_approval`, `waiting_response`)이 올라올 때만 확인하고 개입한다.
4. **결과 확인 및 마무리**: `DEV`가 `TEST`로 넘긴 `verify` 티켓의 결과와 `git diff`, 관련 문서를 확인하고 작업을 마무리한다.

### 1.3 현재(`guard top` TUI + CLI)에서 겪는 문제
| 영역 | 불편한 점 |
| :--- | :--- |
| **Handoff 흐름 파악** | `RootID` → `ParentID` → 하위 티켓(`task` → `verify` → `fix` → `reply`)의 연결 구조와 8단계 상태가 한눈에 안 보여서, 지금 어떤 작업이 어디서 멈춰 있는지 따라가기 어렵다. |
| **승인 전 확인 작업** | `pending_approval` 티켓을 승인하기 전에 `References` 문서, 공유 보드(`.guard/board/<root_id>.md`), `Targets` 경로, `git diff --stat`, 해당 세션의 `DENY` 기록을 보려면 터미널과 에디터를 계속 오가야 한다. |
| **실시간 알림 부족** | TUI 화면을 계속 보고 있지 않으면 승인 대기나 반복 `DENY`로 멈춘 세션을 놓치기 쉽다. |
| **입력 불편** | 반려 사유를 쓰거나 조건이 많은 Handoff(`--criteria`, `--targets`, `--ref` 등)를 새로 보낼 때 CLI 옵션이나 TUI 단축키로 매번 입력하기 번거롭다. |

### 1.4 백엔드에 요구되는 핵심 조건
1. **별도 설정 없이 바로 실행**: DB 서버나 별도 백그라운드 서비스를 깔지 않아도, 프로젝트 폴더에서 `guard web` 한 줄로 바로 뜨고 종료할 때 깔끔하게 정리되어야 한다.
2. **승인에 필요한 정보 한 번에 조회**: 티켓 상세 API 한 번 호출로 티켓 정보, `Details`, 상태 변경 이력(`History`), 공유 보드 내용, 요청한 세션의 `DENY` 횟수, `git diff --stat`을 함께 내려줘서 화면을 오갈 필요가 없어야 한다.
3. **실시간 업데이트 (SSE Push)**: 새로고침하지 않아도 새 승인 요청(`approval_required`), 티켓 상태 변경, 세션 `DENY` 이벤트를 브라우저에 바로 보내야 한다.
4. **안전한 로컬 실행**:
   - 로컬 파일을 다루므로 기본 바인딩은 `127.0.0.1`로 제한하고, 파일 조회 API는 프로젝트 루트 밖의 경로에 접근할 수 없어야 한다(Path Traversal 차단).
   - 모든 상태 변경은 기존 `handoff.Coordinator`를 통해서만 처리해 CLI, `guard top`, Hook과 데이터가 꼬이지 않아야 한다.
5. **로컬·원격 모두 지원**: 로컬 브라우저뿐만 아니라 SSH 포트 포워딩 환경에서도 추가 설정 없이 그대로 동작해야 한다.

### 1.5 이번 설계에서 제외하는 항목 (Out of Scope)
- 다중 사용자 계정, 권한 관리(RBAC), 클라우드 배포
- Slack/Discord 같은 외부 메신저 알림 연동
- 브라우저 안에서 직접 터미널 셸(PTY) 실행 (필요하면 추후 WebSocket으로 별도 확장)

---

## 2. 기능 요구사항 및 유스케이스

### 2.0 Handoff 관리 모델: 이메일 스레드 기반
Handoff는 **이메일(메일함 + 스레드 답장)** 모델로 관리한다.
- **스레드 (`RootID`)**: 하나의 작업 주제를 묶는 메일 스레드 단위. 최초 요청의 제목(`Summary`)이 스레드 제목이 된다.
- **메시지 (`HandoffItem`)**: 스레드 안에서 `From → To`(예: `PLAN → DEV`, `DEV → TEST`)로 주고받는 개별 메시지. `ParentID`로 이전 메시지에 대한 답장(`reply`/`ask`/`verify`/`fix`) 관계를 표현한다.
- **첨부 및 컨텍스트**: `References`(참고 문서), `Targets`(수정 허용 범위 / Scope Lock), `Details`(작업 조건·테스트 명령·질문 등)를 메시지 첨부 정보로 다룬다.
- **HOTL 승인 게이트**: 발송된 메시지 중 승인이 필요한 건(`pending_approval`)은 **승인 대기함**에 모이며, 사람이 승인(`approve`)해야 수신 세션의 인박스로 전달(`delivered`/`queued`)된다.

### 2.1 기능 요구사항 (Functional Requirements)

| ID | 영역 | 요구사항 | 연계 도메인 |
| :--- | :--- | :--- | :--- |
| **FR-01** | 메일함 요약 | 현재 프로젝트 경로, 활성 세션 수, 승인 대기(`pending_approval`) 메시지 수, 스레드/상태별 집계를 한 번에 조회할 수 있어야 한다. | `session.Manager`, `handoff.Coordinator` |
| **FR-02** | 스레드 목록·메시지 조회 | 필터(`pending_approval`, `active`, `all`, `to_mode`, `session_id`)별 메일 스레드 목록(`RootID` 기준 그룹핑, 최신 메시지·안 읽은/승인 대기 여부·메시지 수 포함)과 개별 메시지 목록을 조회할 수 있어야 한다. | `handoff.Coordinator` |
| **FR-03** | 스레드 상세·승인 근거 조회 | 특정 스레드(`RootID`)에 속한 전체 메시지를 시간순으로 조회하고, 각 메시지의 첨부 정보(`Details`, `Targets`, `References`, `History`)와 공유 보드(`.guard/board/<root_id>.md`) 원문, 보낸 세션의 `ViolationCount`, 워크스페이스 `git diff --stat`을 함께 반환해야 한다. | `handoff.Coordinator`, `session.Manager`, `git` |
| **FR-04** | 메시지 발송·답장·승인 액션 | 웹에서 새 메시지 발송(`Send`), 특정 메시지에 답장/질문(`Reply`/`Ask`), 승인(`Approve`), 반려(`Reject`, 사유 필수), 취소(`Cancel`)를 실행할 수 있어야 하며, 모든 쓰기는 `handoff.Coordinator`를 거쳐야 한다. | `handoff.Coordinator` |
| **FR-05** | 첨부 문서 안전 조회 | 메시지의 `References` 경로와 공유 보드 파일을 읽기 전용으로 조회할 수 있어야 한다. 프로젝트 루트 밖 경로 접근(Path Traversal)과 대용량 파일(1MB 초과)은 차단한다. | Local FS (Read-Only) |
| **FR-06** | 세션·이벤트·정책 조회 및 초기화 | 활성 세션 목록(파생 상태 `WAIT`/`BLOCKED`/`ACTIVE`/`IDLE` 및 현재 처리 중인 `ActiveHandoffID` 요약 포함), 최근 `Events`(`ALL`/`DENY` 필터), 세션별 활성 정책(`policy.LoadDetailed`)과 `AllowedWritePaths`(Scope Lock)를 조회하고, 위반 카운트 초기화(`ResetViolations`)를 실행할 수 있어야 한다. | `session.Manager`, `policy` |
| **FR-07** | 실시간 업데이트 (SSE) | `GET /api/events` SSE 스트림으로 최초 연결 스냅샷, 메시지/스레드 변경(`handoffs_updated`), 새 승인 대기 도착(`approval_required`), 세션·이벤트 변경(`sessions_updated`)을 브라우저에 실시간 전송해야 한다. | SSE Broker + Diff Poller |

> **세션 파생 상태 판별 기준 (FR-06)**
> - `WAIT`: 해당 세션과 연결된 `pending_approval` 또는 `waiting_response` 티켓이 존재
> - `BLOCKED`: 최근 이벤트에서 연속 `deny`가 발생해 작업이 막힌 상태
> - `ACTIVE`: 최근 활동 기준 정상 실행 중
> - `IDLE`: 일정 시간 동안 새 이벤트가 없는 유휴 상태

---

### 2.2 핵심 유스케이스 (Use Cases)

#### UC-01: 승인 대기 Handoff 확인 및 승인
- **사전 조건**: 에이전트(예: `PLAN` 또는 `DEV`)가 `guard handoff send`를 실행해 `pending_approval` 티켓이 생성됨.
- **흐름**:
  1. 백엔드 SSE 브로커가 새 `pending_approval` 티켓을 감지하고 브라우저에 `approval_required` 이벤트를 보낸다.
  2. 개발자가 해당 티켓을 클릭하면 백엔드가 상세 API(`FR-03`)로 티켓 내용, `Targets`(Scope Lock 대상), 공유 보드 내용, 요청 세션 `DENY` 횟수, `git diff --stat`을 함께 반환한다.
  3. 개발자가 `References` 링크를 클릭하면 파일 조회 API(`FR-05`)로 문서 내용을 확인한다.
  4. 개발자가 승인 버튼을 누르면 백엔드가 `Coordinator.Approve(ctx, id, "human")`를 호출한다.
  5. 티켓 상태가 `delivered`(대상 세션이 오프라인이면 `queued`)로 바뀌고, 대상 세션 인박스 전달과 Scope Lock이 적용된다.
  6. SSE로 `handoffs_updated`와 `sessions_updated`가 전파되어 화면이 자동 갱신된다.
- **예외**: 이미 승인·취소된 티켓에 중복 승인 요청이 들어오면 `409 Conflict`를 반환한다.

#### UC-02: Handoff 반려 및 사유 기록
- **사전 조건**: `pending_approval` 상태의 티켓이 존재함.
- **흐름**:
  1. 개발자가 반려 사유를 입력하고 반려를 요청한다.
  2. 백엔드는 사유가 비어 있으면 `400 Bad Request`를 반환한다.
  3. 유효한 요청이면 `Coordinator.Reject(ctx, id, reason, "human")`을 호출해 상태를 `rejected`로 바꾸고 공유 보드에 사유를 남긴다.
  4. SSE로 상태 변경을 브라우저에 알린다.

#### UC-03: 스레드 단위 작업 흐름 추적
- **사전 조건**: 하나의 작업에서 `task` → `verify` → `fix` → `reply` 등 여러 티켓이 이어져 있음.
- **흐름**:
  1. 개발자가 스레드 뷰를 열면 백엔드가 `RootID`별로 묶인 티켓 목록과 `ParentID`/`WaitingForID` 연결 정보를 반환한다(`FR-02`).
  2. 개발자는 어떤 티켓이 하위 응답을 기다리며 멈춰 있는지(`waiting_response`) 한눈에 확인하고, 특정 티켓을 눌러 공유 보드 타임라인과 상태 변경 이력(`History`)을 확인한다.

#### UC-04: 웹 대시보드에서 새 Handoff 발행
- **사전 조건**: 개발자가 특정 모드(`plan`, `dev`, `test` 등) 또는 세션에 직접 작업을 지시하려 함.
- **흐름**:
  1. 개발자가 대상 모드/세션, 타입(`task`/`verify`/`fix`/`review`), 요약, `Details`, `References`, `Targets`를 입력해 전송한다.
  2. 백엔드가 입력값을 검증한 뒤 `Coordinator.Send`를 호출한다.
  3. `TrustPolicy` 설정에 따라 `pending_approval` 또는 즉시 `delivered`/`queued` 상태로 생성되며, 결과 티켓과 함께 `201 Created`를 반환한다.

#### UC-05: 정책 위반(`DENY`)으로 막힌 세션 원인 확인 및 초기화
- **사전 조건**: 실행 중인 AI 세션에서 `deny` 이벤트가 반복 발생해 `BLOCKED` 상태가 됨.
- **흐름**:
  1. SSE `sessions_updated`로 세션 목록에 `BLOCKED` 배지와 증가한 `ViolationCount`가 표시된다.
  2. 개발자가 해당 세션을 선택해 `DENY` 이벤트 로그(차단된 도구·대상 경로·규칙명·사유)와 적용 중인 정책 파일·Scope Lock(`AllowedWritePaths`)을 확인한다(`FR-06`).
  3. 원인을 해결한 뒤 필요하면 위반 카운트 초기화를 실행해(`ResetViolations`) 상태를 정리한다.

---

### 2.3 비기능 요구사항 (Non-Functional Requirements)

| 항목 | 기준 |
| :--- | :--- |
| **응답 속도** | 로컬 조회 API(`/api/overview`, `/api/sessions`, `/api/handoffs`)는 일반 환경에서 100ms 이내 응답. `git diff --stat`은 2초 타임아웃을 두고, git 저장소가 아니거나 실패해도 상세 API 전체가 실패하지 않도록 생략 처리. |
| **데이터 정합성** | 모든 Handoff 쓰기는 `handoff.Coordinator` 단일 경로로만 처리해 CLI/`guard top`/Hook과 SQLite WAL 충돌을 방지. `PreToolUse` 훅의 정책 판정 경로에는 영향을 주지 않음. |
| **보안** | 기본 바인딩 `127.0.0.1:8787`. `POST` 요청은 루프백 `Origin` 검증 적용. 파일 조회 API는 심볼릭 링크를 풀고(`filepath.EvalSymlinks`) 프로젝트 루트 내부인지 검증. |
| **종료 안정성** | `SIGINT`/`SIGTERM` 수신 시 활성 SSE 스트림, HTTP 서버, SQLite 핸들을 정상 종료하며 고루틴 누수가 없어야 함(`go test -race` 통과). |
## 3. 컴포넌트 구조 및 패키지 설계

### 3.1 AI 개발 범위 격리 디렉토리 구조 (`contract/` vs `internal/`)
AI 에이전트가 `guard handoff --targets` 범위 제한(Scope Lock) 안에서 자신의 역할만 안전하게 개발하도록, `internal/adapters/web/` 아래를 **계약 전용(`contract/`)**과 **구현 전용(`internal/`)**으로 물리적으로 분리하고, 구현은 **Storage · Service · Middleware · API** 4개 레이어로 나눈다.

```text
cmd/guard-web/main.go                     # 신규 독립 바이너리 진입점 (기존 cmd/guard 미수정)

internal/adapters/web/                    # 최상위 조립(Wiring) 및 서버 생명주기
├── server.go                             # internal/* 생성자 조립 및 http.Server 실행/종료
├── assets.go                             # //go:embed 정적 파일 서빙 + SPA fallback
│
├── contract/                             # [PLAN 전용] 모든 DTO·인터페이스 (DEV 쓰기 금지)
│   ├── server.go                         #   Server, ServerConfig
│   ├── storage.go                        #   HandoffRepo, SessionRepo, PolicyRepo, FileReader, GitInspector
│   ├── service.go                        #   ThreadService, SessionService, FileService, EventBroker
│   ├── middleware.go                     #   미들웨어 옵션/시그니처
│   ├── api.go                            #   RouterConfig, 핸들러 조립 계약
│   └── schema/                           #   [1] Schema: 요청/응답 DTO, SSE 페이로드, 입력 검증
│       ├── common.go                     #     ErrorResponse, 공통 에러 코드
│       ├── thread.go                     #     Overview, ThreadSummary, ThreadDetail, Send/Reply/Reject 요청
│       ├── session.go                    #     SessionView, SessionPolicyView, EventView
│       ├── file.go                       #     FileContentResponse
│       └── event.go                      #     SSEEvent (snapshot, handoffs_updated, approval_required 등)
│
└── internal/                             # [DEV 전용] 모든 구현체 (PLAN 쓰기 금지, Go internal 규칙 적용)
    ├── storage/                          # [2] Storage: 도메인 저장소·로컬 파일·git I/O 구현
    │   ├── handoff_repo.go               #   internal/hub/handoff.Coordinator 래퍼 (Single Writer 유지)
    │   ├── session_repo.go               #   internal/hub/session.Manager 래퍼
    │   ├── policy_repo.go                #   internal/hub/policy.LoadDetailed 래퍼
    │   ├── file_reader.go                #   워크스페이스 내부 Read-Only 파일 조회 (Path Traversal·1MB 제한)
    │   └── git_inspector.go              #   git diff --stat 조회 (2초 타임아웃, 실패 시 빈 값 반환)
    │
    ├── service/                          # [3] Service: 비즈니스 조합·상태 계산·실시간 브로커 구현
    │   ├── thread_service.go             #   RootID 스레드 그룹핑, 상세+근거 조합, 발송/답장/승인/반려/취소
    │   ├── session_service.go            #   WAIT/BLOCKED/ACTIVE/IDLE 상태 계산, 정책 조회, 위반 초기화
    │   ├── file_service.go               #   참조 문서 및 공유 보드 조회 유스케이스
    │   └── event_broker.go               #   SSE 구독 관리, 500ms Diff Poller, Notify() 즉시 갱신 트리거
    │
    ├── middleware/                       # [4] Middleware: HTTP 횡단 관심사 구현
    │   ├── origin.go                     #   POST 요청 루프백 Origin 검증 (localhost/127.0.0.1/::1)
    │   ├── recover.go                    #   패닉 복구 → JSON 500 응답
    │   └── logging.go                    #   slog 기반 요청/응답 로깅
    │
    └── api/                              # [5] API: HTTP 라우팅 및 요청/응답 핸들러 구현
        ├── router.go                     #   http.ServeMux 라우트 등록 및 미들웨어 체인 연결
        ├── response.go                   #   JSON 직렬화, 도메인 에러 → HTTP 상태 코드 매핑
        ├── thread_handler.go             #   /api/overview, /api/threads*, /api/messages*
        ├── session_handler.go            #   /api/sessions*
        ├── file_handler.go               #   /api/files
        └── event_handler.go              #   /api/events (SSE 스트리밍)
```

### 3.2 레이어별 역할 경계 (AI Scope Lock 기준)
각 패키지는 아래 표의 허용 범위 안에서만 작성하며, 순환 참조를 원천 차단한다.

| 레이어 (Targets) | 담당 역할 | 의존 가능 대상 | 금지 사항 |
| :--- | :--- | :--- | :--- |
| **`contract/schema/`** | API/SSE 요청·응답 DTO, JSON 태그, 기본 입력 검증 | Go 표준 라이브러리만 | `net/http`, `internal/hub/*`, I/O 코드 금지 |
| **`contract/`** | 레이어 간 인터페이스·설정 계약 (`PLAN` 전용) | `contract/schema`, `internal/hub/{handoff,session}`(설정 타입), 표준 라이브러리 | 구현 로직 작성 금지, `DEV` 수정 금지 |
| **`internal/storage/`** | 기존 `internal/hub/*` 호출, 파일 읽기, `git diff` 실행 | `contract`, `contract/schema`, `internal/hub/{handoff,session,policy}` | `net/http`, SQLite(`state.db`) 직접 오픈, 비즈니스 가공 금지 |
| **`internal/service/`** | 스레드 그룹핑, 세션 상태 판별, 승인 근거 조합, SSE 브로커 | `contract`, `contract/schema` | `net/http`, `internal/storage`, `internal/hub/*` 직접 import 금지 |
| **`internal/middleware/`** | Origin 검증, Recover, 요청 로깅 | `net/http`, `contract`, `contract/schema` | `service`, `storage`, `internal/hub/*` 접근 금지 |
| **`internal/api/`** | URL/Query/Body 파싱, `service` 호출, HTTP 상태 코드·JSON/SSE 응답 | `net/http`, `contract`, `contract/schema`, `internal/middleware` | `internal/storage`, `internal/service`, `internal/hub/*` 직접 import 금지, 비즈니스 로직 금지 |
| **루트 (`web/`)** | 의존성 조립(`storage → service → api`), `http.Server` 실행/종료, `embed` | `contract`, `internal/*` | 개별 비즈니스 로직 구현 금지 |

```text
의존성 방향 (단방향 DAG):
cmd/guard-web/main.go
  └─▶ web (조립: server.go, assets.go)
        ├─▶ internal/api        ──▶ contract, contract/schema, internal/middleware
        ├─▶ internal/middleware ──▶ contract, contract/schema
        ├─▶ internal/service    ──▶ contract, contract/schema
        ├─▶ internal/storage    ──▶ contract, contract/schema, internal/hub/*
        └─▶ contract/schema     ──▶ (Go stdlib only)
```

### 3.3 AI 계약 우회 방지 3중 방어 구조
AI 에이전트가 인터페이스나 개발 범위를 임의로 우회하지 못하도록 **쓰기 격리 · 정적/컴파일 차단 · 블랙박스 검증** 3단계로 강제한다.

1. **1차 — 쓰기 격리 (`guard-policy.yaml` & `--targets`)**
   - `PLAN` 모드만 `internal/adapters/web/contract/**`에 쓰기 가능.
   - `DEV` 모드는 `internal/adapters/web/contract/**` 및 모든 `*_test.go` 수정 금지. 작업 위임 시 레이어 단위로 `--targets`(예: `internal/adapters/web/internal/service/**`)를 지정해 다른 레이어 파일 수정을 물리적으로 차단.
2. **2차 — 컴파일러 & 린터 차단 (`go build` + `golangci-lint depguard`)**
   - **Go `internal/` 접근 제어**: 구현체를 `web/internal/` 아래에 두어, `web/server.go` 외의 외부 패키지(`cmd/guard` 등)가 구현체를 import하면 컴파일 에러 발생.
   - **레이어 우회 import 차단 (`depguard`)**:
     - `web/internal/api/**` → `web/internal/storage`, `web/internal/service`, `guard/internal/hub/*`, `reflect` import 금지
     - `web/internal/service/**` → `net/http`, `web/internal/storage`, `guard/internal/hub/*`, `reflect` import 금지
     - `web/internal/middleware/**` → `web/internal/service`, `web/internal/storage`, `guard/internal/hub/*` import 금지
   - **구현체 은닉 + 컴파일 타임 생성자 락**:
     - 모든 구현체 struct는 unexported(`type threadService struct{}`)로 숨기고, 생성자는 반드시 `contract.<Interface>` 타입을 반환.
     - `PLAN`이 `contract/*.go`에 생성자 함수 타입(`New*Func`)을 단일 원천으로 선언하고, `contract_check_test.go`(DEV 수정 금지)에서 이를 참조해 반환 타입이나 파라미터 변경 시 컴파일 즉시 실패하도록 락을 건다.
     ```go
     var _ contract.NewThreadServiceFunc = service.NewThreadService
     ```
   - **인터페이스 적용 범위 기준**: 레이어 간 경계(`storage ↔ service ↔ api`)와 외부 I/O 경계(`FileReader`, `GitInspector`, `EventBroker`)에만 단일 구현 인터페이스를 두고, 패키지 내부 헬퍼·순수 변환 함수·DTO(`schema`)에는 불필요한 인터페이스를 두지 않는다.
3. **3차 — 블랙박스 계약 검증 (`TEST` 모드)**
   - HTTP 통합 테스트에서 응답 JSON을 `contract/schema` 타입으로 디코딩할 때 `dec.DisallowUnknownFields()`를 적용해, DEV가 핸들러 안에 임의 struct(그림자 DTO)를 만들어 필드를 변형하는 우회를 차단한다.

### 3.4 공개 계약 초안 (`internal/adapters/web/contract/server.go`)
```go
package contract

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// ServerConfig configures the local HOTL web dashboard server.
type ServerConfig struct {
	Addr           string              // 기본값: "127.0.0.1:8787"
	SessionManager *session.Manager    // 필수
	Coordinator    handoff.Coordinator // 필수
	WorkspaceRoot  string              // 필수 (파일 조회 및 git diff 기준 경로)
	PollInterval   time.Duration       // 기본값: 500ms
	Logger         *slog.Logger        // nil이면 기본 로거 사용
}

// Server defines the lifecycle and HTTP handler contract for guard web.
type Server interface {
	// Start binds the listener and blocks until ctx is cancelled or a fatal error occurs.
	Start(ctx context.Context) error
	// Handler returns the root http.Handler (used for httptest unit/integration tests).
	Handler() http.Handler
}

// NewServerFunc is the constructor contract for internal/adapters/web.NewServer.
type NewServerFunc func(cfg ServerConfig) (Server, error)
```
- `Handler() http.Handler`를 인터페이스에 포함해, 테스트 코드가 실제 포트를 열지 않고도 `httptest.NewServer(srv.Handler())` 또는 `httptest.NewRecorder()`로 모든 API와 미들웨어를 검증할 수 있게 한다.
- `PreToolUse` 훅의 정책 판정 경로에는 `internal/adapters/web`을 전혀 연결하지 않는다.

### 3.5 요청별 레이어 통과 흐름

| 경로 | 레이어 흐름 | 핵심 포인트 |
| :--- | :--- | :--- |
| **읽기 (GET)** | `internal/api` → `contract.ThreadService` → `contract.HandoffRepo` → `internal/hub/*` | `internal/service`가 `RootID`별 이메일 스레드와 보드·`git diff`를 조합해 `contract/schema`로 반환. |
| **쓰기 (POST)** | `internal/middleware(Origin)` → `internal/api` → `contract.ThreadService` → `contract.HandoffRepo(Coordinator)` → `event_broker.Notify()` | 쓰기 완료 즉시 `Notify()`를 호출해 500ms 대기 없이 모든 브라우저 탭에 바로 반영. |
| **실시간 (SSE)** | `internal/api/event_handler` → `contract.EventBroker` ← (500ms 폴링 or `Notify()`) | 외부 CLI/에이전트 변경도 500ms 안에 감지해 변경된 이벤트만 전송. |
| **정적 에셋** | `web/assets.go` (`//go:embed`) | `/api/*` 외 경로는 정적 파일 서빙, 없으면 SPA `index.html` 반환. |
## 4. REST API & SSE 이벤트 명세

### 4.1 공통 규약
- **Base Path**: `/api` (프론트엔드는 상대 경로 `/api/...` 호출)
- **Content-Type**: `application/json; charset=utf-8` (SSE 제외)
- **시간 포맷**: RFC 3339 (`2026-12-01T23:00:00+09:00`)
- **공통 에러 응답 (`schema.ErrorResponse`)**:
```json
{
  "error": {
    "code": "INVALID_TRANSITION",
    "message": "handoff item is already approved"
  }
}
```
- **HTTP 상태 코드 매핑**:
  | HTTP 상태 | 에러 코드 예시 | 발생 조건 |
  | :--- | :--- | :--- |
  | `400 Bad Request` | `INVALID_INPUT` | 필수 필드 누락(예: 반려 사유 빈 값), 잘못된 JSON/쿼리 파라미터 |
  | `403 Forbidden` | `FORBIDDEN_ORIGIN`, `PATH_OUTSIDE_WORKSPACE` | 루프백 외 `Origin`의 `POST` 요청, 프로젝트 루트 밖 파일 조회 시도 |
  | `404 Not Found` | `NOT_FOUND` | 존재하지 않는 스레드/메시지/세션/파일 |
  | `409 Conflict` | `INVALID_TRANSITION` | 이미 승인·반려·취소된 메시지에 중복 상태 변경 시도 |
  | `413 Payload Too Large` | `FILE_TOO_LARGE` | 조회 대상 파일이 1MB 초과 |
  | `500 Internal Server Error` | `INTERNAL_ERROR` | 예기치 않은 서버·저장소 오류 |

---

### 4.2 엔드포인트 목록

#### 메일함 · 스레드 · 메시지 (Handoff)
| Method & Path | 설명 | 연계 `Coordinator` 메서드 |
| :--- | :--- | :--- |
| `GET /api/overview` | 메일함 요약 (워크스페이스, 세션 수, 승인 대기 수, 상태별 집계) | `List`, `CleanAndList` |
| `GET /api/threads` | 이메일 스레드 목록 (`RootID` 기준 그룹핑). 쿼리: `box=pending_approval\|active\|all`, `to_mode`, `session_id` | `List` |
| `GET /api/threads/{root_id}` | 특정 스레드의 전체 메시지(시간순) + 공유 보드 원문 + `git diff --stat` + 발신 세션 위반 수 | `List(RootID)`, `FileReader`, `GitInspector` |
| `POST /api/messages` | 새 스레드 시작 또는 후속 메시지 발송 (`201 Created`) | `Send` |
| `POST /api/messages/{id}/ask` | 기존 메시지에 하위 질문 보내기(부모는 `waiting_response`) (`201 Created`) | `Ask` |
| `POST /api/messages/{id}/reply` | 메시지 답장/완료 처리(대기 중인 부모 자동 기상) (`200 OK`) | `Reply` |
| `POST /api/messages/{id}/approve` | 승인 대기 메시지 승인 (`200 OK`) | `Approve` |
| `POST /api/messages/{id}/reject` | 승인 대기 메시지 반려 (`reason` 필수) (`200 OK`) | `Reject` |
| `POST /api/messages/{id}/cancel` | 진행 전/대기 메시지 취소 (`200 OK`) | `Cancel` |

#### 세션 · 정책 · 파일 · 실시간 스트림
| Method & Path | 설명 | 연계 도메인 |
| :--- | :--- | :--- |
| `GET /api/sessions` | 활성 세션 목록 + 파생 상태(`WAIT`/`BLOCKED`/`ACTIVE`/`IDLE`) + 현재 작업 요약 | `session.Manager`, `Coordinator` |
| `GET /api/sessions/{id}/policy` | 세션별 적용 정책 파일, 모드 규칙, Scope Lock(`AllowedWritePaths`) 조회 | `policy.LoadDetailed`, `session.Manager` |
| `POST /api/sessions/{id}/reset` | 세션 위반 카운트(`ViolationCount`) 초기화 (`200 OK`) | `session.Manager.ResetViolations` |
| `GET /api/files?path=<rel_path>` | `References` 문서 및 공유 보드 파일 안전 조회 (Read-Only) | `FileReader` |
| `GET /api/events` | 실시간 상태 변경 알림 SSE 스트림 (`text/event-stream`) | `EventBroker` |

---

### 4.3 주요 Request / Response 스키마

#### 1) `GET /api/overview`
```json
{
  "workspace_root": "/mnt/data/mytask/kms/guard",
  "active_sessions": 3,
  "blocked_sessions": 1,
  "pending_approval_count": 2,
  "active_threads_count": 4,
  "status_counts": {
    "pending_approval": 2,
    "queued": 0,
    "delivered": 1,
    "in_progress": 2,
    "waiting_response": 1,
    "resolved": 12,
    "rejected": 1,
    "cancelled": 0
  }
}
```

#### 2) `GET /api/threads?box=pending_approval`
```json
{
  "threads": [
    {
      "root_id": "hnd-20261201-001a",
      "subject": "웹 백엔드 API 구현",
      "latest_message_id": "hnd-20261201-003c",
      "latest_type": "verify",
      "latest_status": "pending_approval",
      "latest_from": { "mode": "dev", "session_id": "dev-01" },
      "latest_to": { "mode": "test" },
      "has_pending_approval": true,
      "has_waiting_response": false,
      "message_count": 3,
      "updated_at": "2026-12-01T23:10:00+09:00"
    }
  ]
}
```

#### 3) `GET /api/threads/{root_id}`
```json
{
  "root_id": "hnd-20261201-001a",
  "subject": "웹 백엔드 API 구현",
  "board_path": ".guard/board/hnd-20261201-001a.md",
  "board_markdown": "# Handoff Board ...",
  "git_diff_stat": {
    "available": true,
    "summary": "4 files changed, 210 insertions(+), 12 deletions(-)",
    "files": ["internal/adapters/web/internal/api/router.go"]
  },
  "sender_violations": {
    "dev-01": 0
  },
  "messages": [
    {
      "id": "hnd-20261201-001a",
      "root_id": "hnd-20261201-001a",
      "parent_id": "",
      "type": "task",
      "status": "resolved",
      "from": { "mode": "plan", "session_id": "plan-01" },
      "to": { "mode": "dev", "session_id": "dev-01" },
      "summary": "웹 백엔드 API 구현",
      "details": {
        "goal": "REST API 및 SSE 핸들러 구현",
        "acceptance_criteria": ["go test -race 통과"]
      },
      "references": ["doc/16_web_control_tower_backend_design.md"],
      "targets": ["internal/adapters/web/internal/api/**"],
      "history": [],
      "created_at": "2026-12-01T22:40:00+09:00",
      "updated_at": "2026-12-01T23:05:00+09:00"
    }
  ]
}
```

#### 4) `POST /api/messages` (발송) & `POST /api/messages/{id}/approve` · `reject`
- **`POST /api/messages` Request**:
```json
{
  "parent_id": "",
  "type": "task",
  "from": { "mode": "plan" },
  "to": { "mode": "dev" },
  "summary": "storage 레이어 구현",
  "details": {
    "goal": "HandoffRepo, FileReader 구현",
    "acceptance_criteria": ["Path Traversal 차단 테스트 통과"]
  },
  "references": ["doc/16_web_control_tower_backend_design.md"],
  "targets": ["internal/adapters/web/internal/storage/**"]
}
```
- **`POST /api/messages/{id}/approve` Response (`200 OK`)**:
```json
{
  "message": { "id": "hnd-20261201-003c", "status": "delivered" },
  "session_id": "test-01",
  "scope_locked": false,
  "buffered": false
}
```
- **`POST /api/messages/{id}/reject` Request**:
```json
{
  "reason": "Targets 범위에 contract 디렉토리가 포함되어 있습니다."
}
```

#### 5) `GET /api/sessions` & `GET /api/files?path=<rel_path>`
- **`GET /api/sessions` Response**:
```json
{
  "sessions": [
    {
      "id": "dev-01",
      "mode": "DEV",
      "state": "ACTIVE",
      "workspace": "/mnt/data/mytask/kms/guard",
      "active_handoff_id": "hnd-20261201-001a",
      "active_task_summary": "웹 백엔드 API 구현",
      "allowed_write_paths": ["internal/adapters/web/internal/api/**"],
      "violation_count": 0,
      "updated_at": "2026-12-01T23:12:00+09:00",
      "events": []
    }
  ]
}
```
- **`GET /api/files?path=doc/16_web_control_tower_backend_design.md` Response**:
```json
{
  "path": "doc/16_web_control_tower_backend_design.md",
  "size_bytes": 8420,
  "content_type": "text/markdown",
  "content": "# [16_web_control_tower_backend_design.md] ..."
}
```

---

### 4.4 SSE 실시간 이벤트 명세 (`GET /api/events`)

- **응답 헤더**:
  - `Content-Type: text/event-stream`
  - `Cache-Control: no-cache`
  - `Connection: keep-alive`
  - `X-Accel-Buffering: no`
- **전송 원칙 (Thin Event + Pull)**: SSE 메시지는 무거운 전체 목록 대신 **변경 알림 시그널**만 보낸다. 브라우저는 이벤트를 받으면 필요한 조회 API(`/api/overview`, `/api/threads`, `/api/sessions`)를 호출해 최신 상태를 동기화한다.
- **Heartbeat**: 연결 유지를 위해 15초마다 SSE 주석(`: ping\n\n`) 전송.

| 이벤트명 (`event:`) | 발생 시점 | 페이로드 (`data:`) |
| :--- | :--- | :--- |
| **`snapshot`** | SSE 최초 연결 직후 1회 | `{"pending_approval_count":2,"active_sessions":3,"timestamp":"..."}` |
| **`handoffs_updated`** | 티켓 생성·승인·반려·답장·상태 변경 시 | `{"pending_approval_count":1,"updated_root_ids":["hnd-..."],"timestamp":"..."}` |
| **`approval_required`** | 새 `pending_approval` 메시지 도착 시 (브라우저 알림 트리거) | `{"message_id":"hnd-...","root_id":"hnd-...","from":"dev","to":"test","type":"verify","summary":"...","timestamp":"..."}` |
| **`sessions_updated`** | 세션 추가·종료·`DENY` 등 이벤트 변경 시 | `{"active_sessions":3,"blocked_session_ids":["dev-01"],"timestamp":"..."}` |
## 5. 보안 · 동시성 · 에러 처리

### 5.1 로컬 보안 정책

1. **네트워크 바인딩**
   - 기본 주소는 `127.0.0.1:8787` (루프백 전용)으로 제한한다.
   - `--addr`로 루프백 외 주소(`0.0.0.0` 등)를 지정하면 서버 시작 시 `slog.Warn`으로 보안 경고를 출력한다.

2. **Origin 검증 미들웨어 (`internal/middleware/origin.go`)**
   - 상태를 바꾸는 요청(`POST`, `PUT`, `PATCH`, `DELETE`)에 적용한다.
   - `Origin` 헤더가 비어 있으면 통과(로컬 CLI/`curl` 호출), 값이 있으면 `url.Parse(origin).Hostname()`이 `localhost`, `127.0.0.1`, `::1` 중 하나일 때만 허용한다(포트 번호는 비교하지 않아 SSH 포트 포워딩 호환).
   - 외부 도메인 `Origin`은 즉시 `403 Forbidden` (`FORBIDDEN_ORIGIN`)으로 차단한다.

3. **파일 조회 경로 검증 (`internal/storage/file_reader.go`)**
   - `filepath.Clean`으로 상대 경로를 정리한 뒤 워크스페이스 루트와 결합하고, 루트와 대상 경로 모두 `filepath.EvalSymlinks`로 실제 경로를 확인한다.
   - `filepath.Rel(rootReal, targetReal)` 결과가 `".."`, `"../"` 접두사, 또는 절대 경로이면 `403 Forbidden` (`PATH_OUTSIDE_WORKSPACE`)을 반환한다.
   - 일반 파일(`info.Mode().IsRegular()`)만 허용하며 디렉토리·특수 파일은 거부한다.
   - 파일 크기는 `io.LimitReader(f, maxBytes+1)`로 **최대 1MB**까지만 읽고, 초과 시 `413 Payload Too Large` (`FILE_TOO_LARGE`)를 반환한다.

4. **HTTP 서버 및 서브프로세스 안전 설정 (`gosec` 준수)**
   - `http.Server`: `ReadHeaderTimeout: 5 * time.Second`, `IdleTimeout: 60 * time.Second`, `MaxHeaderBytes: 1 << 20`.
   - SSE 연결이 끊기지 않도록 `http.Server.WriteTimeout`은 `0`으로 두고, 일반 API 핸들러는 요청 `context.WithTimeout`으로 상한(10초)을 둔다.
   - 모든 `POST` JSON 바디는 `http.MaxBytesReader(w, r.Body, 1<<20)`(1MB)로 제한한다.
   - `git_inspector.go`는 셸(`sh -c`)을 쓰지 않고 `exec.CommandContext(ctx, "git", "-C", workspaceRoot, "diff", "--stat")`로 고정 인자만 실행하며 2초 타임아웃을 적용한다.

---

### 5.2 동시성 및 리소스 종료 관리

1. **데이터 정합성 (SQLite WAL + Single Writer)**
   - 모든 Handoff 쓰기는 `handoff.Coordinator`를 경유하므로 기존 SQLite WAL과 `busy_timeout` 설정으로 CLI·`guard top`·Hook·웹 간 동시 접근을 안전하게 처리한다.
   - 두 탭에서 같은 `pending_approval` 메시지를 동시에 승인해도 두 번째 요청은 `handoff.ErrInvalidTransition`으로 걸러져 `409 Conflict`를 반환한다.

2. **SSE 브로커 동시성 (`internal/service/event_broker.go`)**
   - 구독자 목록(`map[chan schema.SSEEvent]struct{}`)은 `sync.RWMutex`로 보호한다.
   - 느린 브라우저 탭 하나 때문에 브로커 전체가 멈추지 않도록 구독자 채널에 버퍼(16)를 두고 **Non-blocking 전송**(`select { case ch <- ev: default: }`)을 사용한다.
   - 웹 쓰기 후 호출하는 `Notify()`는 크기 1 버퍼 채널(`notifyCh chan struct{}`)에 non-blocking으로 신호를 넣어 짧은 시간의 중복 갱신을 하나로 병합한다.

3. **Graceful Shutdown**
   - `SIGINT` / `SIGTERM` 수신 시 다음 순서로 정리한다.
     1. 서버 루트 `ctx` 취소 → `EventBroker` 폴러 중지 및 모든 활성 SSE 구독자 채널 닫기
     2. `http.Server.Shutdown(shutdownCtx)` (5초 타임아웃)으로 처리 중인 HTTP 요청 마무리
     3. `Coordinator` / SQLite 스토어 핸들 `Close()`
   - 모든 동시성 경로는 `go test -race` 통과를 필수 기준으로 삼는다.

---

### 5.3 에러 처리 전략

1. **도메인 에러 → HTTP 상태 코드 중앙 매핑 (`internal/api/response.go`)**

| 내부 에러 (`errors.Is`)                                                    | HTTP 상태 | 에러 코드                    |
| :--------------------------------------------------------------------- | :-----: | :----------------------- |
| `contract.ErrNotFound`, `os.ErrNotExist`                               |  `404`  | `NOT_FOUND`              |
| `contract.ErrInvalidInput`, JSON 파싱/검증 오류                            |  `400`  | `INVALID_INPUT`          |
| `contract.ErrInvalidTransition`                                        |  `409`  | `INVALID_TRANSITION`     |
| `contract.ErrPathOutsideWorkspace`                                     |  `403`  | `PATH_OUTSIDE_WORKSPACE` |
| `contract.ErrForbiddenOrigin`                                          |  `403`  | `FORBIDDEN_ORIGIN`       |
| `contract.ErrFileTooLarge`                                             |  `413`  | `FILE_TOO_LARGE`         |
| 기타 미분류 에러                                                              |  `500`  | `INTERNAL_ERROR`         |

2. **부분 실패 허용 (Graceful Degradation)**
   - `GET /api/threads/{root_id}`에서 `git diff --stat`이 실패(git 미설치, git 저장소 아님, 2초 타임아웃)해도 API 전체를 실패시키지 않고 `git_diff_stat.available: false`로 내려준다.
   - 공유 보드 파일(`.guard/board/<root_id>.md`)이 아직 없는 경우에도 에러 대신 빈 문자열(`""`)로 반환한다.

3. **패닉 복구 (`internal/middleware/recover.go`)**
   - 핸들러 실행 중 패닉이 발생하면 서버 프로세스를 죽이지 않고 스택 트레이스를 `slog.Error`로 기록한 뒤, 클라이언트에는 내부 구현 정보가 노출되지 않는 `500 INTERNAL_ERROR` JSON을 반환한다.
## 6. 테스트 및 품질 게이트 전략

### 6.1 계층별 테스트 구성

| 단계 | 위치 | 검증 대상 및 방식 |
| :--- | :--- | :--- |
| **1. 컴파일 타임 계약 락** | `internal/adapters/web/contract_check_test.go` *(PLAN 작성, DEV 수정 금지)* | 각 레이어 생성자 시그니처와 인터페이스 구현 여부를 `go test` 컴파일 단계에서 강제 검증. |
| **2. Storage 단위 테스트** | `internal/adapters/web/internal/storage/*_test.go` | `FileReader` 보안 케이스(`../`, 심볼릭 링크 외부 탈출, 디렉토리, 1MB 초과 → `403`/`413`), `GitInspector` 비저장소·타임아웃 시 `available: false` 폴백. |
| **3. Service 단위 테스트** | `internal/adapters/web/internal/service/*_test.go` | Mock `storage` 주입으로 HTTP 없이 순수 로직 검증: `RootID` 스레드 그룹핑·정렬, 세션 상태(`WAIT`/`BLOCKED`/`ACTIVE`/`IDLE`) 판별, `EventBroker` 다중 구독·느린 구독자 non-blocking·`Notify()` 병합·종료 시 고루틴 누수 없음. |
| **4. Middleware 단위 테스트** | `internal/adapters/web/internal/middleware/*_test.go` | `OriginCheck`(루프백 임의 포트 허용, 외부 도메인 `403`, `GET` 통과), `Recover`(패닉 시 `500 INTERNAL_ERROR` JSON 반환). |
| **5. 블랙박스 API 계약 테스트** | `internal/adapters/web/api_contract_test.go` | `httptest.NewServer(srv.Handler())`로 전체 엔드포인트 호출. 모든 응답 JSON을 `contract/schema` 타입에 `DisallowUnknownFields()`로 디코딩해 그림자 DTO·스키마 이탈 차단. 중복 승인 `409`, 빈 반려 사유 `400`, SSE(`snapshot` → 쓰기 → `handoffs_updated` / `approval_required`) 수신 검증. |
| **6. E2E 테스트** | `test/e2e/web_api_test.go` | 실제 `./guard-web` 바이너리를 `t.TempDir()` + 격리 `HOME` + `127.0.0.1:0`으로 기동. 메시지 발송 → 스레드 상세 조회 → 승인 → 보드 파일 기록 및 Scope Lock 반영 → `SIGTERM` 정상 종료까지 전 과정 검증. |

---

### 6.2 테스트 격리 원칙 (셀프 호스팅 보호)
- 모든 단위·통합·E2E 테스트는 `t.TempDir()`과 임시 `HOME` 환경변수, 임의 포트(`127.0.0.1:0`)만 사용한다.
- 테스트 코드가 현재 개발 중인 워크스페이스의 `.guard/state.db`나 사용자 홈의 `~/.guard/sessions/`에 접근하는 것을 금지한다.
- 안정 버전 가드레일 바이너리(`~/.local/bin/guard`)는 전체 게이트 통과 전까지 교체하지 않는다.

---

### 6.3 품질 게이트 통과 기준 (`Makefile` 연계)

| 게이트 티어 | 명령어 | 포함 검사 및 통과 기준 |
| :--- | :--- | :--- |
| **Tier 1 (빠른 검증)** | `make gate-fast` | `fmt-check` + `vet` + `lint` (`golangci-lint`: `depguard` 레이어 우회 차단, `gosec`, `gocyclo`, `gocognit`) + `build` (`./guard-web` 포함) |
| **Tier 2 (핵심 게이트)** | `make gate` | Tier 1 + `mod-check` + `test-race` (`go test -race -count=1`) + `coverage` (전체 `internal/...` >= 55%, 신규 `internal/adapters/web/...` 목표 >= 70%) + `sec-vuln` (`govulncheck`) + `sec-secrets` (`gitleaks`) |
| **Tier 3 (전체 게이트)** | `make gate-full` | Tier 2 + `e2e` (`./test/e2e/...`) + `duplication` (`dupl`) |

---

### 6.4 모드별 검증 책임
- **`DEV` 모드**: 구현 완료 후 `go build ./...`, `go vet ./...`, `make lint`(`depguard` 포함) 통과를 확인한 뒤 `TEST` 모드로 Handoff 발행.
- **`TEST` 모드**: 계층별 테스트(2~6단계)를 작성하고 `make gate-full` 전체 통과를 확인. 결함 발견 시 `DEV` 모드로 `fix` Handoff 발행.

---

## 7. 계약 및 스키마 정의서 (Stage 1 동결 기준)

> **설계 원칙**: `internal/service`와 `internal/api`가 `internal/hub/*`를 직접 import하지 않도록(`depguard` 준수), `contract/storage.go`와 `contract/service.go`는 모두 `contract/schema` 타입과 `contract/errors.go`의 센티넬 에러만 주고받는다. `internal/hub/*` 타입·에러 변환은 오직 `internal/storage` 레이어에서만 수행한다.

### 7.1 `contract/schema/` (DTO 및 입력 검증)

#### 1) `contract/schema/common.go`
```go
package schema

type ErrorCode string

const (
	ErrCodeInvalidInput          ErrorCode = "INVALID_INPUT"
	ErrCodeForbiddenOrigin       ErrorCode = "FORBIDDEN_ORIGIN"
	ErrCodePathOutsideWorkspace  ErrorCode = "PATH_OUTSIDE_WORKSPACE"
	ErrCodeNotFound              ErrorCode = "NOT_FOUND"
	ErrCodeInvalidTransition     ErrorCode = "INVALID_TRANSITION"
	ErrCodeFileTooLarge          ErrorCode = "FILE_TOO_LARGE"
	ErrCodeInternal              ErrorCode = "INTERNAL_ERROR"
)

type ErrorDetail struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}
```

#### 2) `contract/schema/thread.go`
```go
package schema

import "time"

type NodeRef struct {
	Mode      string `json:"mode,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

type StatusTransition struct {
	From      string    `json:"from,omitempty"`
	To        string    `json:"to"`
	Actor     string    `json:"actor"`
	Note      string    `json:"note,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

type MessageDetails struct {
	// task
	Goal               string   `json:"goal,omitempty"`
	AcceptanceCriteria []string `json:"acceptance_criteria,omitempty"`
	OutOfScope         []string `json:"out_of_scope,omitempty"`
	// verify
	ChangesSummary    string   `json:"changes_summary,omitempty"`
	TestCommands      []string `json:"test_commands,omitempty"`
	VerificationFocus []string `json:"verification_focus,omitempty"`
	// fix
	DefectID   string   `json:"defect_id,omitempty"`
	Severity   string   `json:"severity,omitempty"`
	ReproSteps []string `json:"repro_steps,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	Actual     string   `json:"actual,omitempty"`
	// review
	Questions []string `json:"questions,omitempty"`
	Options   []string `json:"options,omitempty"`
}

type MessageResolution struct {
	Outcome               string    `json:"outcome"`
	Summary               string    `json:"summary"`
	Artifacts             []string  `json:"artifacts,omitempty"`
	NextRecommendedAction string    `json:"next_recommended_action,omitempty"`
	ResolvedBy            string    `json:"resolved_by,omitempty"`
	ResolvedAt            time.Time `json:"resolved_at"`
}

type Message struct {
	ID           string             `json:"id"`
	RootID       string             `json:"root_id"`
	ParentID     string             `json:"parent_id,omitempty"`
	WaitingForID string             `json:"waiting_for_id,omitempty"`
	BoardPath    string             `json:"board_path"`
	Type         string             `json:"type"`
	From         NodeRef            `json:"from"`
	To           NodeRef            `json:"to"`
	Summary      string             `json:"summary"`
	Details      *MessageDetails    `json:"details,omitempty"`
	References   []string           `json:"references,omitempty"`
	Targets      []string           `json:"targets,omitempty"`
	Payload      string             `json:"payload,omitempty"`
	Status       string             `json:"status"`
	Resolution   *MessageResolution `json:"resolution,omitempty"`
	RejectReason string             `json:"reject_reason,omitempty"`
	History      []StatusTransition `json:"history,omitempty"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

type OverviewResponse struct {
	WorkspaceRoot        string         `json:"workspace_root"`
	ActiveSessions       int            `json:"active_sessions"`
	BlockedSessions      int            `json:"blocked_sessions"`
	PendingApprovalCount int            `json:"pending_approval_count"`
	ActiveThreadsCount   int            `json:"active_threads_count"`
	StatusCounts         map[string]int `json:"status_counts"`
}

type ThreadFilter struct {
	Box       string // "pending_approval" | "active" | "all" (기본: "all")
	ToMode    string
	SessionID string
}

type ThreadSummary struct {
	RootID             string    `json:"root_id"`
	Subject            string    `json:"subject"`
	LatestMessageID    string    `json:"latest_message_id"`
	LatestType         string    `json:"latest_type"`
	LatestStatus       string    `json:"latest_status"`
	LatestFrom         NodeRef   `json:"latest_from"`
	LatestTo           NodeRef   `json:"latest_to"`
	HasPendingApproval bool      `json:"has_pending_approval"`
	HasWaitingResponse bool      `json:"has_waiting_response"`
	MessageCount       int       `json:"message_count"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type ThreadListResponse struct {
	Threads []ThreadSummary `json:"threads"`
}

type GitDiffStat struct {
	Available bool     `json:"available"`
	Summary   string   `json:"summary,omitempty"`
	Files     []string `json:"files,omitempty"`
}

type ThreadDetailResponse struct {
	RootID           string         `json:"root_id"`
	Subject          string         `json:"subject"`
	BoardPath        string         `json:"board_path"`
	BoardMarkdown    string         `json:"board_markdown"`
	GitDiffStat      GitDiffStat    `json:"git_diff_stat"`
	SenderViolations map[string]int `json:"sender_violations"`
	Messages         []Message      `json:"messages"`
}

type SendMessageRequest struct {
	ParentID   string          `json:"parent_id,omitempty"`
	Type       string          `json:"type"`
	From       NodeRef         `json:"from"`
	To         NodeRef         `json:"to"`
	Summary    string          `json:"summary"`
	Details    *MessageDetails `json:"details,omitempty"`
	References []string        `json:"references,omitempty"`
	Targets    []string        `json:"targets,omitempty"`
	Payload    string          `json:"payload,omitempty"`
}

type AskMessageRequest struct {
	From       NodeRef  `json:"from"`
	To         NodeRef  `json:"to"`
	Summary    string   `json:"summary"`
	Questions  []string `json:"questions,omitempty"`
	Options    []string `json:"options,omitempty"`
	References []string `json:"references,omitempty"`
}

type AskMessageResponse struct {
	Parent Message `json:"parent"`
	Child  Message `json:"child"`
}

type ReplyMessageRequest struct {
	Outcome               string          `json:"outcome"`
	Summary               string          `json:"summary"`
	Artifacts             []string        `json:"artifacts,omitempty"`
	NextRecommendedAction string          `json:"next_recommended_action,omitempty"`
	ForwardTo             *NodeRef        `json:"forward_to,omitempty"`
	ForwardType           string          `json:"forward_type,omitempty"`
	ForwardTargets        []string        `json:"forward_targets,omitempty"`
	ForwardDetails        *MessageDetails `json:"forward_details,omitempty"`
}

type ReplyMessageResponse struct {
	Resolved    Message  `json:"resolved"`
	WokenParent *Message `json:"woken_parent,omitempty"`
	Forwarded   *Message `json:"forwarded,omitempty"`
}

type ApproveMessageResponse struct {
	Message     Message `json:"message"`
	SessionID   string  `json:"session_id,omitempty"`
	ScopeLocked bool    `json:"scope_locked"`
	Buffered    bool    `json:"buffered"`
}

type RejectMessageRequest struct {
	Reason string `json:"reason"`
}

type CancelMessageRequest struct {
	Reason string `json:"reason,omitempty"`
}
```
- 입력 검증 메서드(`Validate() error`): `SendMessageRequest`(타입·수신자·요약 필수), `AskMessageRequest`(수신자·요약 필수), `ReplyMessageRequest`(요약 필수), `RejectMessageRequest`(`reason` 공백 불가).

#### 3) `contract/schema/session.go`
```go
package schema

import "time"

type SessionState string

const (
	SessionStateWait    SessionState = "WAIT"
	SessionStateBlocked SessionState = "BLOCKED"
	SessionStateActive  SessionState = "ACTIVE"
	SessionStateIdle    SessionState = "IDLE"
)

type SessionEvent struct {
	Timestamp  time.Time `json:"timestamp"`
	ToolCallID string    `json:"tool_call_id,omitempty"`
	Decision   string    `json:"decision"`
	Tool       string    `json:"tool"`
	Target     string    `json:"target"`
	RuleName   string    `json:"rule_name,omitempty"`
	Reason     string    `json:"reason,omitempty"`
}

type SessionView struct {
	ID                string         `json:"id"`
	Mode              string         `json:"mode"`
	State             SessionState   `json:"state"`
	PID               int            `json:"pid"`
	Workspace         string         `json:"workspace"`
	ActiveHandoffID   string         `json:"active_handoff_id,omitempty"`
	ActiveTaskSummary string         `json:"active_task_summary,omitempty"`
	AllowedWritePaths []string       `json:"allowed_write_paths,omitempty"`
	ViolationCount    int            `json:"violation_count"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	Events            []SessionEvent `json:"events"`
}

type SessionListResponse struct {
	Sessions []SessionView `json:"sessions"`
}

type PolicyRuleView struct {
	Name            string   `json:"name"`
	Mode            string   `json:"mode"`
	Type            string   `json:"type"`
	Patterns        []string `json:"patterns,omitempty"`
	ExcludePatterns []string `json:"exclude_patterns,omitempty"`
	Message         string   `json:"message,omitempty"`
}

type SessionPolicyResponse struct {
	SessionID         string           `json:"session_id"`
	Mode              string           `json:"mode"`
	PolicySource      string           `json:"policy_source"`
	Warnings          []string         `json:"warnings,omitempty"`
	AllowedWritePaths []string         `json:"allowed_write_paths,omitempty"`
	Rules             []PolicyRuleView `json:"rules"`
}

type ResetViolationsResponse struct {
	SessionID      string `json:"session_id"`
	ViolationCount int    `json:"violation_count"`
}
```

#### 4) `contract/schema/file.go` & `contract/schema/event.go`
```go
// file.go
package schema

type FileContentResponse struct {
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
	Content     string `json:"content"`
}
```
```go
// event.go
package schema

import "time"

type SSEEventType string

const (
	SSEEventSnapshot         SSEEventType = "snapshot"
	SSEEventHandoffsUpdated  SSEEventType = "handoffs_updated"
	SSEEventApprovalRequired SSEEventType = "approval_required"
	SSEEventSessionsUpdated  SSEEventType = "sessions_updated"
)

type SSEEvent struct {
	Type SSEEventType `json:"type"`
	Data any          `json:"data"`
}

type SnapshotEventData struct {
	PendingApprovalCount int       `json:"pending_approval_count"`
	ActiveSessions       int       `json:"active_sessions"`
	Timestamp            time.Time `json:"timestamp"`
}

type HandoffsUpdatedEventData struct {
	PendingApprovalCount int       `json:"pending_approval_count"`
	UpdatedRootIDs       []string  `json:"updated_root_ids"`
	Timestamp            time.Time `json:"timestamp"`
}

type ApprovalRequiredEventData struct {
	MessageID string    `json:"message_id"`
	RootID    string    `json:"root_id"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Type      string    `json:"type"`
	Summary   string    `json:"summary"`
	Timestamp time.Time `json:"timestamp"`
}

type SessionsUpdatedEventData struct {
	ActiveSessions    int       `json:"active_sessions"`
	BlockedSessionIDs []string  `json:"blocked_session_ids"`
	Timestamp         time.Time `json:"timestamp"`
}
```

---

### 7.2 `contract/` (공통 에러 및 레이어 인터페이스)

#### 1) `contract/errors.go`
```go
package contract

import "errors"

var (
	ErrNotFound             = errors.New("resource not found")
	ErrInvalidInput         = errors.New("invalid input")
	ErrInvalidTransition    = errors.New("invalid status transition")
	ErrPathOutsideWorkspace = errors.New("path is outside workspace root")
	ErrFileTooLarge         = errors.New("file exceeds maximum allowed size")
	ErrForbiddenOrigin      = errors.New("forbidden request origin")
)
```

#### 2) `contract/storage.go`
```go
package contract

import (
	"context"

	"guard/internal/adapters/web/contract/schema"
)

type PolicySnapshot struct {
	Source   string
	Warnings []string
	Rules    []schema.PolicyRuleView
}

type HandoffRepo interface {
	List(ctx context.Context, rootID string) ([]schema.Message, error)
	Get(ctx context.Context, id string) (*schema.Message, error)
	Send(ctx context.Context, req schema.SendMessageRequest, actor string) (schema.Message, error)
	Ask(ctx context.Context, parentID string, req schema.AskMessageRequest, actor string) (schema.AskMessageResponse, error)
	Reply(ctx context.Context, id string, req schema.ReplyMessageRequest, actor string) (schema.ReplyMessageResponse, error)
	Approve(ctx context.Context, id, actor string) (schema.ApproveMessageResponse, error)
	Reject(ctx context.Context, id, reason, actor string) (schema.Message, error)
	Cancel(ctx context.Context, id, reason, actor string) (schema.Message, error)
}

type SessionRepo interface {
	ListActive(ctx context.Context) ([]schema.SessionView, error)
	Get(ctx context.Context, id string) (*schema.SessionView, error)
	ResetViolations(ctx context.Context, id string) (schema.ResetViolationsResponse, error)
}

type PolicyRepo interface {
	LoadForWorkspace(workspaceRoot string) PolicySnapshot
}

type FileReader interface {
	ReadWorkspaceFile(ctx context.Context, relPath string) (schema.FileContentResponse, error)
}

type GitInspector interface {
	DiffStat(ctx context.Context) schema.GitDiffStat
}
```

#### 3) `contract/service.go`
```go
package contract

import (
	"context"

	"guard/internal/adapters/web/contract/schema"
)

type ThreadService interface {
	Overview(ctx context.Context) (schema.OverviewResponse, error)
	ListThreads(ctx context.Context, filter schema.ThreadFilter) (schema.ThreadListResponse, error)
	GetThread(ctx context.Context, rootID string) (schema.ThreadDetailResponse, error)
	SendMessage(ctx context.Context, req schema.SendMessageRequest) (schema.Message, error)
	AskMessage(ctx context.Context, parentID string, req schema.AskMessageRequest) (schema.AskMessageResponse, error)
	ReplyMessage(ctx context.Context, id string, req schema.ReplyMessageRequest) (schema.ReplyMessageResponse, error)
	ApproveMessage(ctx context.Context, id string) (schema.ApproveMessageResponse, error)
	RejectMessage(ctx context.Context, id string, req schema.RejectMessageRequest) (schema.Message, error)
	CancelMessage(ctx context.Context, id string, req schema.CancelMessageRequest) (schema.Message, error)
}

type SessionService interface {
	ListSessions(ctx context.Context) (schema.SessionListResponse, error)
	GetSessionPolicy(ctx context.Context, sessionID string) (schema.SessionPolicyResponse, error)
	ResetViolations(ctx context.Context, sessionID string) (schema.ResetViolationsResponse, error)
}

type FileService interface {
	ReadFile(ctx context.Context, relPath string) (schema.FileContentResponse, error)
}

type EventBroker interface {
	Start(ctx context.Context)
	Subscribe() (<-chan schema.SSEEvent, func())
	Snapshot(ctx context.Context) schema.SnapshotEventData
	Notify()
}
```

#### 4) `contract/middleware.go` & `contract/api.go`
```go
// middleware.go
package contract

import "net/http"

type Middleware func(http.Handler) http.Handler

type MiddlewareSet struct {
	Recover     Middleware
	Logging     Middleware
	OriginCheck Middleware
}
```
```go
// api.go
package contract

import "net/http"

type RouterConfig struct {
	Threads       ThreadService
	Sessions      SessionService
	Files         FileService
	Events        EventBroker
	Middlewares   MiddlewareSet
	StaticHandler http.Handler
}
```

---

### 7.3 요구사항 ↔ 계약 매핑 체크리스트

| 요구사항 | 담당 인터페이스 메서드 | 입출력 DTO |
| :--- | :--- | :--- |
| **FR-01** 메일함 요약 | `ThreadService.Overview` | `schema.OverviewResponse` |
| **FR-02** 스레드 목록 조회 | `ThreadService.ListThreads` | `schema.ThreadFilter` → `schema.ThreadListResponse` |
| **FR-03** 스레드 상세·승인 근거 | `ThreadService.GetThread` (`FileReader`, `GitInspector` 조합) | `schema.ThreadDetailResponse` |
| **FR-04** 발송·질문·답장·승인·반려·취소 | `ThreadService.{Send,Ask,Reply,Approve,Reject,Cancel}Message` | `schema.*MessageRequest` / `Response` |
| **FR-05** 첨부 문서 안전 조회 | `FileService.ReadFile` → `FileReader.ReadWorkspaceFile` | `schema.FileContentResponse`, `ErrPathOutsideWorkspace`, `ErrFileTooLarge` |
| **FR-06** 세션·정책·위반 초기화 | `SessionService.{ListSessions,GetSessionPolicy,ResetViolations}` | `schema.SessionListResponse`, `SessionPolicyResponse`, `ResetViolationsResponse` |
| **FR-07** 실시간 SSE Push | `EventBroker.{Start,Subscribe,Snapshot,Notify}` | `schema.SSEEvent` (4종 페이로드) |
| **5.1** 루프백 Origin / 패닉 복구 | `MiddlewareSet.{OriginCheck,Recover,Logging}` | `schema.ErrorResponse`, `ErrForbiddenOrigin` |
