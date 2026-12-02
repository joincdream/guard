# [web_control_tower_dev_plan.md] Guard 웹 대시보드(`guard-web`) 단계적 개발 계획서

- **작성일**: 2026-12-01
- **기준 설계서**: [16_web_control_tower_backend_design.md](../16_web_control_tower_backend_design.md)
- **개발 전략**:
  - **셀프 호스팅 보호**: 기존 `cmd/guard`, `internal/core`, `internal/hub`, `internal/adapters/tui`는 수정하지 않고, 신규 독립 바이너리 `cmd/guard-web` (`./guard-web`)로 개발한다.
  - **이메일 스레드 모델**: Handoff를 `RootID`(스레드) + `HandoffItem`(메시지) + `pending_approval`(승인 대기함) 구조로 관리한다.
  - **AI 역할 격리**: `internal/adapters/web/contract/`(PLAN 전용)와 `internal/adapters/web/internal/`(DEV 전용)을 물리적으로 분리하고, `guard-policy.yaml` + `depguard` + `TEST` 블랙박스 테스트 3중 방어를 적용한다.

---

## Stage 0: 가드레일 및 빌드 안전장치 구성 (`PLAN`)

개발을 시작하기 전에 AI가 계약이나 안정 버전 `guard`를 침범하지 못하도록 규칙을 먼저 잠근다.

| 작업                     | 대상 파일               | 내용                                                                                                                                                                                                                                 |
| :--------------------- | :------------------ | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **0.1 모드별 정책 설정**      | `guard-policy.yaml` | `PLAN`(`doc/**`, `web/contract/**`, `contract_check_test.go`), `DEV`(`web/internal/**`, `server.go`, `assets.go`, `cmd/guard-web/**`, `web/**`), `TEST`(`*_test.go`, `test/e2e/web_*_test.go`) 쓰기 권한 분리 및 `make install` 명령 차단 추가. |
| **0.2 레이어 우회 린트 규칙**   | `.golangci.yml`     | `depguard`에 `web/internal/api`, `web/internal/service`, `web/internal/middleware`의 금지 import 규칙(`storage`, `internal/hub/*`, `net/http`, `reflect`) 추가.                                                                            |
| **0.3 Makefile 안전 가드** | `Makefile`          | `install` 타겟에 `ALLOW_INSTALL=1` 가드 추가(실수 덮어쓰기 방지) 및 `build-web` (`go build -o guard-web ./cmd/guard-web`) 타겟 신설.                                                                                                                   |

- **완료 기준**: `make lint` 정상 동작, `make install` 단독 실행 시 가드로 차단됨.

---

## Stage 1: 계약 및 스키마 동결 (`PLAN`)

DEV 구현 전에 모든 인터페이스와 JSON DTO를 확정하고 컴파일 타임 락을 건다.

| 작업 | 대상 파일 (`PLAN` 전용) | 내용 |
| :--- | :--- | :--- |
| **1.1 Schema DTO 정의** | `internal/adapters/web/contract/schema/{common,thread,session,file,event}.go` | 4절 API/SSE 명세 기준 요청·응답 구조체, 에러 코드, 입력값 검증 함수 작성. |
| **1.2 레이어 인터페이스 정의** | `internal/adapters/web/contract/{server,storage,service,middleware,api}.go` | `Server`, `HandoffRepo`, `SessionRepo`, `PolicyRepo`, `FileReader`, `GitInspector`, `ThreadService`, `SessionService`, `FileService`, `EventBroker` 인터페이스 정의. |
| **1.3 컴파일 타임 계약 락** | `internal/adapters/web/contract_check_test.go` | 각 레이어 생성자 함수 시그니처 락 선언(Stage 2 완료 후 `go test` 컴파일 단계에서 자동 검증). |

- **완료 기준**: `contract/**` 패키지 `go build ./internal/adapters/web/contract/...` 통과 후 Read-Only 동결.

---

## Stage 2: Backend 레이어별 구현 (`DEV`)

각 Step은 별도 Handoff(`--targets` Scope Lock)로 위임하며, `DEV`는 `contract/**`와 `*_test.go`를 수정할 수 없다.

### Step 2.1: Storage 레이어
- **Targets**: `internal/adapters/web/internal/storage/**`
- **작업 내용**:
  - `handoff_repo.go` (`handoff.Coordinator` 래퍼), `session_repo.go` (`session.Manager` 래퍼), `policy_repo.go` (`policy.LoadDetailed` 래퍼)
  - `file_reader.go`: `EvalSymlinks` + `filepath.Rel` Path Traversal 차단, 일반 파일 검사, 1MB 크기 제한
  - `git_inspector.go`: 셸 없이 `git -C <root> diff --stat` (2초 타임아웃, 실패 시 `available: false`)

### Step 2.2: Service 레이어
- **Targets**: `internal/adapters/web/internal/service/**`
- **작업 내용**:
  - `thread_service.go`: `RootID`별 이메일 스레드 그룹핑·정렬, 상세+보드+`git diff`+위반 수 조합, `Send`/`Ask`/`Reply`/`Approve`/`Reject`/`Cancel` 실행 후 `EventBroker.Notify()` 호출
  - `session_service.go`: `WAIT`/`BLOCKED`/`ACTIVE`/`IDLE` 파생 상태 계산, 활성 작업 요약 매핑, 정책 조회, 위반 초기화
  - `file_service.go`: 참조 문서·공유 보드 조회 유스케이스
  - `event_broker.go`: `sync.RWMutex` 구독자 관리, 500ms Diff Poller, `Notify()` 신호 병합, Non-blocking 전송, Graceful Shutdown

### Step 2.3: Middleware 레이어
- **Targets**: `internal/adapters/web/internal/middleware/**`
- **작업 내용**:
  - `origin.go`: `POST`/`PUT`/`PATCH`/`DELETE` 루프백 `Origin` 검증(`localhost`, `127.0.0.1`, `::1`, 포트 무관)
  - `recover.go`: 패닉 복구 → `slog.Error` 기록 및 `500 INTERNAL_ERROR` JSON 응답
  - `logging.go`: `slog` 기반 요청/응답 상태·지연 시간 로깅

### Step 2.4: API 레이어
- **Targets**: `internal/adapters/web/internal/api/**`
- **작업 내용**:
  - `router.go`: Go 표준 `http.ServeMux` 라우트 등록 및 미들웨어 체인 연결
  - `response.go`: JSON 직렬화, `http.MaxBytesReader`(1MB), 도메인 에러 → HTTP 상태 코드(`400`/`403`/`404`/`409`/`413`/`500`) 중앙 매핑
  - `thread_handler.go`, `session_handler.go`, `file_handler.go`, `event_handler.go`(SSE 스트리밍 + 15초 Heartbeat)

### Step 2.5: 서버 조립 및 독립 CLI (`guard-web`)
- **Targets**: `internal/adapters/web/server.go`, `internal/adapters/web/assets.go`, `cmd/guard-web/**`
- **작업 내용**:
  - `server.go`: `storage → service → middleware → api` 조립, `gosec` 준수 `http.Server` 타임아웃 설정, `SIGINT`/`SIGTERM` 3단계 Graceful Shutdown
  - `assets.go`: `//go:embed` 정적 파일 서빙 + SPA `index.html` fallback (초기 placeholder `index.html` 포함)
  - `cmd/guard-web/main.go`: `--addr` (기본 `127.0.0.1:8787`), `--no-open`, 루프백 외 바인딩 시 경고 로그, `Coordinator`/`SessionManager` 초기화 및 종료 정리

- **Stage 2 완료 기준**: `make build-web`, `go vet ./...`, `make lint-web`(`depguard` 포함), `make contract-check-web` 에러 0건.

---

## Stage 3: Backend 테스트 및 품질 게이트 (`TEST`)

- **Targets**: `internal/adapters/web/**/*_test.go`, `test/e2e/web_api_test.go`
- **작업 내용**:
  1. **단위 테스트**: `storage`(보안·경계 케이스), `service`(Mock 기반 스레드/세션 상태/SSE 동시성), `middleware`(`Origin`, `Recover`)
  2. **블랙박스 API 계약 테스트 (`api_contract_test.go`)**: `httptest.NewServer(srv.Handler())` + `DisallowUnknownFields()` 엄격 디코딩, 에러 상태 코드, SSE 이벤트 수신 검증
  3. **E2E 테스트 (`test/e2e/web_api_test.go`)**: `t.TempDir()` + 격리 `HOME` + `127.0.0.1:0`으로 `./guard-web` 실제 바이너리 기동 후 발송 → 조회 → 승인 → 보드/Scope Lock 반영 → `SIGTERM` 종료 검증
- **완료 기준**: `make lint-web`, `make contract-check-web`, `go test -race -count=1 ./internal/adapters/web/... ./test/e2e/...` 및 `make gate-full` 통과, `internal/adapters/web/...` 커버리지 70% 이상 달성. 결함 발견 시 `DEV`로 `fix` Handoff 발행.

---

## Stage 4: Frontend SPA 구축 및 단일 바이너리 통합 (`PLAN` → `DEV` → `TEST`)

Backend API와 SSE가 `make gate-full`로 고정된 뒤, [17_web_control_tower_frontend_design.md](../17_web_control_tower_frontend_design.md) 기준으로 **Vue 3 (`<script setup lang="ts">`) + TypeScript (`strict`) + Vite + Pinia (Setup Store) + Tailwind CSS (다크 모드 전용)** SPA를 SoC 4계층으로 구축한다.

| 작업 | 담당 | 대상 경로 | 내용 |
| :--- | :---: | :--- | :--- |
| **4.0 계약 동결 및 가드레일** | `PLAN` | `guard-policy.yaml`, `Makefile`, `web/src/contract/{schema,api,store}.ts` | `web/src/contract/**` 쓰기 격리 규칙 추가, `web-build`/`lint-frontend`/`test-frontend` Makefile 타겟 추가, Go `contract/schema` 1:1 TypeScript DTO 및 `ApiClient`/`EventStreamClient`/`Store` 인터페이스 동결. |
| **4.1 스캐폴딩 & Transport (`api/`)** | `DEV` | `web/{package.json,tsconfig.json,vite.config.ts,eslint.config.js,vitest.config.ts,index.html}`, `web/src/api/**` | Vite + Vue 3 + TypeScript + Tailwind + ESLint(`script-setup` 강제·`no-restricted-imports` 레이어 차단) 초기화, `/api` 프록시, `guardApi.ts`(13개 REST) 및 `sseClient.ts`(지수 백오프 재연결) 구현. |
| **4.2 Data Store (`stores/`)** | `DEV` | `web/src/stores/**` | Pinia Setup Store 기반 `useThreadStore`, `useSessionStore`, `useFileStore`, `useEventSync`(SSE 동기화 + 브라우저 `Notification API`) 구현. |
| **4.3 UI 컴포넌트 & 조립** | `DEV` | `web/src/components/**`, `web/src/{App.vue,main.ts,style.css}` | 경량 다크 테마 프리미티브 4종(`StatusBadge`, `ActionButton`, `ModalDialog`, `EmptyState`), 3단 레이아웃(좌측 메일함·세션 / 중앙 스레드 목록 / 우측 스레드 상세↔세션 상세 전환), `BoardViewer`/`FilePreviewDrawer`(`markdown-it`+`dompurify`), `ComposeModal`/`ReplyAskModal`/`RejectModal` 구현 및 `main.ts` 조립. |
| **4.4 블랙박스 테스트 & 통합 검증** | `TEST` → `DEV` | `web/src/**/*.test.ts`, `internal/adapters/web/dist/**` | Vitest + `@vue/test-utils` 기반 `api/`·`stores/`·`components/` 블랙박스 테스트 작성(`make lint-frontend`, `make test-frontend`), `make web-build` → `make build-web` 단일 바이너리 통합 후 `HOME=/tmp/guard-sandbox ./guard-web --addr 127.0.0.1:18787` 수동 검증. |

---

## 전체 진행 순서 요약

```text
Stage 0 (가드레일·depguard·Makefile)
  └─▶ Stage 1 (PLAN: contract/ + schema/ + contract_check_test.go 동결)
        └─▶ Stage 2 (DEV: 2.1 Storage → 2.2 Service → 2.3 Middleware → 2.4 API → 2.5 조립/CLI)
              └─▶ Stage 3 (TEST: 단위·블랙박스·E2E + make gate-full)
                    └─▶ Stage 4 (Frontend SPA + //go:embed 통합 + 최종 검증)
```
