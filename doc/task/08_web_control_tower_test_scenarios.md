# [web_control_tower_test_scenarios.md] Guard 웹 대시보드(`guard-web`) Backend QA 블랙박스 테스트 시나리오 명세서

- **작성일**: 2026-12-02
- **대상 티켓**: `hnd-20261202-2b1b6d43` (`PLAN(f103a4b3)` → `TEST(d6f3fb43)`)
- **기준 설계서 및 계약**:
  - [web_control_tower_dev_plan.md](./web_control_tower_dev_plan.md) (Stage 3)
  - [16_web_control_tower_backend_design.md](../16_web_control_tower_backend_design.md) (FR-01 ~ FR-07, 4절 API/SSE, 5절 보안·동시성·에러, 6절 테스트 전략, 7절 계약)
  - `internal/adapters/web/contract/*.go`, `internal/adapters/web/contract/schema/*.go`
- **구현 대상 테스트 파일**:
  - Storage 단위 테스트: `internal/adapters/web/internal/storage/*_test.go` (`package storage_test`)
  - Service 단위 테스트: `internal/adapters/web/internal/service/*_test.go` (`package service_test`)
  - Middleware 단위 테스트: `internal/adapters/web/internal/middleware/*_test.go` (`package middleware_test`)
  - 블랙박스 API 계약 테스트: `internal/adapters/web/api_contract_test.go` (`package web_test`)
  - E2E 바이너리 테스트: `test/e2e/web_api_test.go` (`package e2e_test`)

---

## 1. QA 테스트 원칙 (Strict QA Rules)

1. **순수 블랙박스 검증**: 구현 코드(`web/internal/**/*.go`, `web/server.go`, `cmd/guard-web/**`)를 열람하지 않고 오직 설계서와 `contract/**`(인터페이스·`New*Func` 생성자·`schema` DTO·`contract.Err*`)만을 근거로 외부 `*_test` 패키지에서 테스트를 작성한다.
2. **락 파일 보호**: `internal/adapters/web/contract_check_test.go`는 PLAN 소유 컴파일 타임 계약 락 파일이므로 절대 수정하지 않는다.
3. **엄격한 스키마 디코딩**: 모든 HTTP JSON 응답은 `json.NewDecoder`에 `DisallowUnknownFields()`를 적용해 `contract/schema` 타입으로 디코딩함으로써 그림자 DTO 및 스키마 이탈을 원천 차단한다.
4. **셀프 호스팅 완전 격리**: 모든 단위·통합·E2E 테스트는 `t.TempDir()`, 격리된 `HOME`, 임의 루프백 포트(`127.0.0.1:0`)만 사용하며 워크스페이스의 `.guard/state.db`나 `~/.guard/sessions/`에 접근하지 않는다.
5. **결함 탐지 우선**: 실패(FAIL) 시 테스트 기대값을 구현에 맞춰 하향 조정하지 않고, 결함 재현 정보와 함께 `DEV`로 `fix` Handoff를 발행한다.

---

## 2. 영역별 테스트 시나리오

### 2.1 Storage 레이어 단위 테스트 (`TC-WEB-STG`)

대상: `internal/adapters/web/internal/storage/*_test.go` (`storage.NewFileReader`, `storage.NewGitInspector`, `storage.NewHandoffRepo`, `storage.NewSessionRepo`, `storage.NewPolicyRepo`)

| TC-ID | 대상 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-WEB-STG-01` | `FileReader` | 정상 | 워크스페이스 내부 일반 텍스트/마크다운 파일(`doc/sample.md`) 조회 | 에러 없음, `Path` 일치, `SizeBytes == len(content)`, `Content` 원문 일치, `ContentType` 비어있지 않음 |
| `TC-WEB-STG-02` | `FileReader` | 보안(Path Traversal) | `../outside.txt`, `sub/../../outside.txt`, 워크스페이스 외부 절대 경로(`/etc/hosts` 등) 조회 | 모두 `errors.Is(err, contract.ErrPathOutsideWorkspace)` 반환 |
| `TC-WEB-STG-03` | `FileReader` | 보안(Symlink 탈출) | 워크스페이스 내부에 외부 파일을 가리키는 심볼릭 링크(`link.md -> <outside>/secret.txt`) 생성 후 조회 | `EvalSymlinks` 검증에 의해 `errors.Is(err, contract.ErrPathOutsideWorkspace)` 반환 |
| `TC-WEB-STG-04` | `FileReader` | 경계(크기 제한) | (a) 정확히 `1MB (1<<20)` 파일, (b) `1MB + 1byte` 파일 조회 | (a) 정상 반환(`SizeBytes == 1<<20`), (b) `errors.Is(err, contract.ErrFileTooLarge)` 반환 |
| `TC-WEB-STG-05` | `FileReader` | 예외(비정규·미존재) | (a) 디렉토리 경로 조회, (b) 존재하지 않는 파일 조회 | (a) 일반 파일 아님 에러 반환(성공 금지), (b) `contract.ErrNotFound` 또는 `os.ErrNotExist` 반환 |
| `TC-WEB-STG-06` | `GitInspector` | 정상 | `t.TempDir()`에 임시 git 저장소 초기화, 초기 커밋 후 파일 수정·추가 상태에서 `DiffStat(ctx)` 호출 | `Available == true`, `Summary` 비어있지 않음, `Files`에 수정 파일 포함 |
| `TC-WEB-STG-07` | `GitInspector` | 폴백(비저장소·취소) | (a) git 저장소가 아닌 일반 `t.TempDir()`, (b) 이미 취소된 `ctx`로 `DiffStat(ctx)` 호출 | 패닉/블로킹 없이 `Available == false` 반환 (Graceful Degradation) |
| `TC-WEB-STG-08` | `HandoffRepo` | 정상+예외 | 임시 SQLite/Coordinator 기반 `Send` → `Get` → `List(rootID)` → `Approve` → 중복 `Approve` / 미존재 ID `Get` | 정상 CRUD 동작, 미존재 ID는 `contract.ErrNotFound`, 중복 승인은 `contract.ErrInvalidTransition` 반환 |
| `TC-WEB-STG-09` | `SessionRepo` / `PolicyRepo` | 정상+예외 | 격리 `HOME`에서 세션 등록 후 `ListActive`, `Get`, `ResetViolations`, 미존재 세션 `Get` 및 `PolicyRepo.LoadForWorkspace` 호출 | 등록 세션 조회·위반 카운트 0 초기화 성공, 미존재 세션 `contract.ErrNotFound`, `PolicySnapshot` 정상 반환 |

---

### 2.2 Service 레이어 단위 테스트 (`TC-WEB-SVC`)

대상: `internal/adapters/web/internal/service/*_test.go` (Mock `contract.*Repo`/`FileReader`/`GitInspector`/`EventBroker` 주입)

| TC-ID | 대상 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-WEB-SVC-01` | `ThreadService.Overview` | 정상 | 다수 세션(`ACTIVE`/`BLOCKED`) 및 다양한 상태(`pending_approval`, `in_progress`, `resolved` 등)의 메시지 Mock 주입 | `WorkspaceRoot`, `ActiveSessions`, `BlockedSessions`, `PendingApprovalCount`, `ActiveThreadsCount`, `StatusCounts` 정확히 집계 |
| `TC-WEB-SVC-02` | `ThreadService.ListThreads` | 정상(그룹핑·정렬) | 동일 `RootID`에 여러 메시지, 서로 다른 `RootID` 3개(갱신 시각 상이) Mock 주입 | `RootID`별 정확히 1개 `ThreadSummary`로 그룹핑, 최신 `UpdatedAt` 내림차순 정렬, `Subject`(루트 요약)·`MessageCount`·`HasPendingApproval`·`HasWaitingResponse` 정확 반영 |
| `TC-WEB-SVC-03` | `ThreadService.ListThreads` | 정상(필터링) | `Box=("pending_approval"\|"active"\|"all")`, `ToMode`, `SessionID` 필터 조합 호출 | 각 필터 조건에 일치하는 스레드만 반환 (`active`는 종료 상태만 있는 스레드 제외) |
| `TC-WEB-SVC-04` | `ThreadService.GetThread` | 정상+부분실패 | (a) 보드 파일 존재 + `GitInspector` 정상 + 발신 세션 위반 수 존재, (b) 보드 파일 미존재(`ErrNotFound`) + `GitDiffStat.Available == false`, (c) 미존재 `rootID` | (a) 메시지 시간순(`CreatedAt` 오름차순) 정렬 + `BoardMarkdown`/`GitDiffStat`/`SenderViolations` 조합, (b) 에러 없이 `BoardMarkdown == ""` 및 `Available == false` 반환, (c) `contract.ErrNotFound` |
| `TC-WEB-SVC-05` | `ThreadService` 쓰기 | 검증+알림 | `Send`/`Ask`/`Reply`/`Reject`에 필수 필드 누락 요청 전달 vs 유효 요청으로 `Send`/`Ask`/`Reply`/`Approve`/`Reject`/`Cancel` 실행 | 유효성 실패 시 `errors.Is(err, contract.ErrInvalidInput)` 반환 및 Repo/Notify 미호출; 성공 시 `EventBroker.Notify()` 반드시 호출 |
| `TC-WEB-SVC-06` | `SessionService.ListSessions` | 정상(파생 상태) | 세션별 조건 구성: (a) 연결된 `pending_approval`/`waiting_response` 존재, (b) 최근 연속 `deny` 다수 발생(충분한 마진: 3회 이상), (c) 최근 `allow` 활동 존재, (d) 오래된 `UpdatedAt`/이벤트 없음(1시간 이상 경과) | 각각 `WAIT`, `BLOCKED`, `ACTIVE`, `IDLE`로 정확히 판별되며 `ActiveHandoffID`·`ActiveTaskSummary` 매핑 |
| `TC-WEB-SVC-07` | `SessionService` 정책·초기화 | 정상+예외 | `GetSessionPolicy` 정상/미존재 세션 호출, `ResetViolations` 호출 | 해당 세션 모드에 맞는 정책 규칙과 `AllowedWritePaths` 반환, 미존재 세션 `contract.ErrNotFound`, `ResetViolations` 성공 시 `EventBroker.Notify()` 호출 |
| `TC-WEB-SVC-08` | `FileService` | 정상+예외 | `FileReader` Mock을 통한 정상 조회 및 `ErrPathOutsideWorkspace`/`ErrFileTooLarge`/`ErrNotFound` 전파 | 결과와 센티넬 에러 손실 없이 그대로 전달 |
| `TC-WEB-SVC-09` | `EventBroker` | 동시성·Non-blocking | 다중 구독자(빠른 구독자 2 + 읽지 않는 느린 구독자 1) 연결 후 `Notify()` 대량 연속 호출 및 상태 변경(새 `pending_approval` 추가, 세션 변경) | 빠른 구독자가 `approval_required` / `handoffs_updated` / `sessions_updated`를 블로킹 없이 수신, 느린 구독자로 인한 데드락/지연 없음, `unsubscribe()` 안전 동작 |
| `TC-WEB-SVC-10` | `EventBroker` | Graceful Shutdown | `Start(ctx)` 고루틴 실행 중 `ctx` 취소 + 동시 `Subscribe`/`Notify` 수행 (`go test -race`) | `Start`가 타임아웃 내 반환되고 모든 활성 구독자 채널이 닫힘, `-race` 데이터 레이스 0건 |

---

### 2.3 Middleware 레이어 단위 테스트 (`TC-WEB-MW`)

대상: `internal/adapters/web/internal/middleware/*_test.go` (`middleware.NewMiddlewareSet`)

| TC-ID | 대상 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-WEB-MW-01` | `OriginCheck` | 정상(읽기·빈 Origin) | (a) `GET` + `Origin: https://evil.example.com`, (b) `POST`/`PUT`/`PATCH`/`DELETE` + `Origin` 헤더 없음 | 모두 다음 핸들러 호출(`200 OK`) |
| `TC-WEB-MW-02` | `OriginCheck` | 정상(루프백 허용) | `POST` + `Origin` 각각 `http://localhost:5173`, `http://127.0.0.1:8787`, `http://[::1]:18787`, `https://localhost:3000` | 포트·스킴 무관하게 루프백 호스트 모두 통과(`200 OK`) |
| `TC-WEB-MW-03` | `OriginCheck` | 보안(외부 차단) | `POST`/`PUT`/`PATCH`/`DELETE` + `Origin: https://evil.example.com`, `http://localhost.evil.com`, 잘못된 URL 형식 `Origin` | 모두 다음 핸들러 미호출, `403 Forbidden`, `schema.ErrorResponse` (`code == "FORBIDDEN_ORIGIN"`) 엄격 디코딩 통과 |
| `TC-WEB-MW-04` | `Recover` | 예외(패닉 복구) | 하위 핸들러가 `panic("secret internal boom")` 발생 | 서버 미종료, `500 Internal Server Error`, `schema.ErrorResponse` (`code == "INTERNAL_ERROR"`), 응답 바디에 `"secret internal boom"` 미노출 |
| `TC-WEB-MW-05` | `Logging` | 정상+SSE 호환 | 상태 코드(`201`/`404`) 기록 핸들러 및 `w.(http.Flusher)` 타입 단언을 수행하는 SSE 핸들러 실행 | 상태 코드·응답 바디 원본 유지, `w.(http.Flusher)` 단언 성공 및 `Flush()` 정상 동작 |

---

### 2.4 블랙박스 API 계약 테스트 (`TC-WEB-API`)

대상: `internal/adapters/web/api_contract_test.go` (`web.NewServer` + `httptest.NewServer(srv.Handler())`, 모든 JSON 응답 `DisallowUnknownFields()` 엄격 디코딩)

| TC-ID | 엔드포인트 / 영역 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-WEB-API-01` | `web.NewServer` | 예외 | `SessionManager == nil`, `Coordinator == nil`, `WorkspaceRoot == ""` 등 필수 설정 누락 | 각각 에러 반환 (nil 서버) |
| `TC-WEB-API-02` | `GET /api/overview` | 정상 | 초기 및 메시지/세션 추가 후 호출 | `200 OK`, `Content-Type: application/json`, `schema.OverviewResponse` 엄격 디코딩 및 집계 수치 일치 |
| `TC-WEB-API-03` | `POST /api/messages` → `GET /api/threads` → `GET /api/threads/{root_id}` | 정상 | 새 스레드 발송(`201`) → `box=all`/`pending_approval` 필터 조회 → 스레드 상세 조회 | 각각 `schema.Message`, `schema.ThreadListResponse`, `schema.ThreadDetailResponse` 엄격 디코딩, 메시지·보드·`git_diff_stat` 필드 정합성 확인 |
| `TC-WEB-API-04` | `ask` / `reply` / `approve` / `reject` / `cancel` | 정상 | (a) `POST /api/messages/{id}/approve` (`200`), (b) `POST /api/messages/{id}/ask` (`201`) → `POST /api/messages/{child}/reply` (`200`), (c) `POST /api/messages/{id}/reject` (`200`), (d) `POST /api/messages/{id}/cancel` (`200`) | 각 응답이 `ApproveMessageResponse`, `AskMessageResponse`, `ReplyMessageResponse`, `Message`로 엄격 디코딩되고 상태 전이(`delivered`/`queued`, `waiting_response`→기상, `rejected`, `cancelled`) 일치 |
| `TC-WEB-API-05` | `GET /api/sessions*` & `POST /api/sessions/{id}/reset` | 정상 | 활성 세션 목록, 세션 정책 조회, 위반 카운트 초기화 | `SessionListResponse`, `SessionPolicyResponse`, `ResetViolationsResponse`(`violation_count == 0`) 엄격 디코딩 |
| `TC-WEB-API-06` | `GET /api/files?path=...` | 정상 | 워크스페이스 내 참조 문서 조회 | `200 OK`, `schema.FileContentResponse` 엄격 디코딩 및 본문 일치 |
| `TC-WEB-API-07` | 도메인 에러 매핑 (`400`/`403`/`404`/`409`/`413`) | 예외 전수 | - `400`: 깨진 JSON, `Send` 필수 필드 누락, `Reject` 빈 `reason`, `GET /api/files` 빈 `path`<br>- `403`: 외부 `Origin` POST (`FORBIDDEN_ORIGIN`), `GET /api/files?path=../secret` (`PATH_OUTSIDE_WORKSPACE`)<br>- `404`: 미존재 스레드·메시지·세션·파일 (`NOT_FOUND`)<br>- `409`: 이미 승인된 메시지 재승인/반려 (`INVALID_TRANSITION`)<br>- `413`: 1MB 초과 파일 조회 (`FILE_TOO_LARGE`) 및 1MB 초과 POST JSON 바디 | 모든 케이스가 명세된 HTTP 상태 코드와 `schema.ErrorResponse`(`code` 정확 일치, `DisallowUnknownFields()`) 반환 |
| `TC-WEB-API-08` | `GET /api/events` (SSE) | 실시간 | SSE 연결 후 응답 헤더 확인 → 최초 `event: snapshot` 수신 → 별도 요청으로 메시지 발송/승인 → 후속 `event: handoffs_updated` / `approval_required` 수신 검증 | 헤더 4종(`text/event-stream`, `no-cache`, `keep-alive`, `X-Accel-Buffering: no`) 확인, 각 `data:` JSON이 `SnapshotEventData`/`HandoffsUpdatedEventData`/`ApprovalRequiredEventData`로 엄격 디코딩됨 *(주의: `srv.Handler()` 단독 사용 시 `EventBroker` 기동 여부에 따라 `srv.Start` 또는 `api.NewRouter` 조합 확인)* |
| `TC-WEB-API-09` | 정적 에셋 & SPA Fallback | 정상+예외 | (a) `GET /`, `GET /threads/abc` 요청, (b) `GET /api/nonexistent` 요청 | (a) `200 OK` HTML 반환, (b) `404 Not Found` 반환 |

---

### 2.5 E2E 바이너리 테스트 (`TC-WEB-E2E`)

대상: `test/e2e/web_api_test.go` (`./guard-web` 실제 바이너리 빌드 및 프로세스 기동)

| TC-ID           |     구분     | 시나리오 및 입력                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | 기대 결과 (엄격 단언)                                                                                                                             |
| :-------------- | :--------: | :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------- |
| `TC-WEB-E2E-01` | E2E 전체 흐름  | 1. `t.TempDir()`로 격리 워크스페이스 및 `HOME` 생성 (`guard-policy.yaml` 및 활성 수신 세션 준비)<br>2. `./guard-web --addr 127.0.0.1:0 --no-open` 기동 및 실제 리스닝 주소 확보<br>3. `POST /api/messages`로 `targets`가 포함된 `pending_approval` 메시지 발송<br>4. `GET /api/threads` 및 `GET /api/threads/{root_id}`로 스레드·상세 조회<br>5. `POST /api/messages/{id}/approve`로 승인<br>6. 공유 보드 파일(`.guard/board/<root_id>.md`) 생성·내용 기록 및 수신 세션 `AllowedWritePaths`(Scope Lock) 반영 확인 (`GET /api/sessions` & `GET /api/files`) | 전 단계 HTTP 상태 코드·`DisallowUnknownFields()` 엄격 디코딩 통과, 보드 파일 실제 디스크 기록 및 Scope Lock(`scope_locked == true`, `allowed_write_paths` 반영) 검증 완료 |
| `TC-WEB-E2E-02` | E2E 종료 안정성 | `TC-WEB-E2E-01` 실행 중인 `./guard-web` 프로세스에 활성 SSE 연결을 유지한 상태에서 `SIGTERM` 전송                                                                                                                                                                                                                                                                                                                                                                                                     | 5초 타임아웃 내에 SSE 연결 종료 및 프로세스 정상 종료(exit code `0`)                                                                                          |

---

## 3. 검증 완료 기준 (Exit Criteria)

1. 위 5개 영역 **35개 시나리오**를 대상 테스트 파일에 구현한다.
2. 아래 품질 게이트 명령이 모두 에러 0건으로 통과해야 한다:
   - `make lint-web`
   - `make contract-check-web`
   - `go test -race -count=1 ./internal/adapters/web/... ./test/e2e/...`
   - `make gate-full`
3. `internal/adapters/web/...` 테스트 커버리지 **70% 이상**을 달성한다.
4. 구현 결함 발견 시 테스트를 우회 수정하지 않고 재현 로그·실패 TC-ID를 포함해 `DEV`로 `fix` Handoff를 발행한다.
