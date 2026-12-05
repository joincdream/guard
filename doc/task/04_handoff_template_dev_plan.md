# [handoff_template_dev_plan.md] Handoff v2 사용자 관리형 템플릿 구현 작업 계획서

- **작성일**: 2026-11-29
- **핸드오프 티켓**: `hnd-20261129-bec1c1a3` (`PLAN(dcb83434)` → `DEV`, parent: `hnd-20261129-5343569d`)
- **목표**: PLAN이 확정한 `TemplateRenderer` 계약(`model.go`, `contract.go`, `contract_check_test.go` Read-Only)을 준수하여 `go:embed` 내장 기본 템플릿, 계층적 디렉토리 해석, 프로토콜 마커 강제 래핑·폴백, `guard doc --templates` 및 `guard handoff templates init|list|validate` CLI를 구현함
- **기준 문서 및 계약 (Read-Only)**:
  - [15_handoff_template_customization_design.md](../15_handoff_template_customization_design.md)
  - `internal/hub/handoff/model.go`
  - `internal/hub/handoff/contract.go`
  - `internal/hub/handoff/contract_check_test.go`
- **수정 허용 범위 (Targets)**:
  - `internal/hub/handoff/**` *(계약 파일 및 `*_test.go` 제외)*
  - `internal/core/**`
  - `cmd/guard/**`
  - `doc/task/**`

---

## 1. 계약 준수 및 불변식 (Invariants)

1. **계약 파일 수정 금지**: `model.go`, `contract.go`, `contract_check_test.go` 및 모든 `*_test.go` 파일은 읽기/수정 금지.
2. **Unexported 구현체**: `TemplateRenderer` 구현체는 소문자(`templateRenderer`)로 은닉하고 `var _ TemplateRenderer = (*templateRenderer)(nil)` 컴파일 검증 선언.
3. **프로토콜 마커 강제 보호**: `RenderEnvelope`은 사용자 템플릿 결과 앞뒤에 `<!-- GUARD_HANDOFF_ENVELOPE: START (...) -->`와 `<!-- GUARD_HANDOFF_ENVELOPE: END -->`를 항상 강제 래핑.
4. **Board 헤더 보호**: `# Ticket Board: <root-id>` 최상위 헤더는 `BoardWriter`가 고정 생성하고, 템플릿은 라운드 엔트리 블록만 렌더링.
5. **안전한 폴백 & 보안**:
   - 런타임 렌더링 시 외부 템플릿 구문/실행 오류가 발생하면 내장 기본 템플릿으로 폴백(전달 중단 금지).
   - Path Traversal(`..`) 차단, `ValidSafeID` 검증, `FuncMap`에 외부 명령/임의 파일 읽기 함수 노출 금지.
6. **기존 계약 100% 하위 호환**: 기존 `FormatEnvelope`, `NewMarkdownBoardWriter`, `NewCoordinator` 시그니처와 동작 유지.

---

## 2. 세부 작업 계획 (Tasks)

### Task 1: 내장 기본 템플릿 작성 (`internal/hub/handoff/templates/`)
* **대상 파일**:
  * `internal/hub/handoff/templates/envelope.default.md.tmpl`
  * `internal/hub/handoff/templates/board.default.md.tmpl`
* **작업 내용**:
  * 현행 `envelope.go` 및 `board_writer.go`의 출력 구조와 100% 호환되는 Go `text/template` 기본 템플릿 작성.
  * `EnvelopeTemplateData` (`Item`, `ScopeLocked`, `FromLabel`, `ToLabel`, `BoardRef`, `DetailLines`) 및 `BoardTemplateData` (`Item`, `EventLabel`, `FromLabel`, `ToLabel`, `Note`, `Timestamp`, `DetailLines`) 컨텍스트 기준 작성.
* **완료 기준**: 기존 Handoff v2 출력 포맷과 동등한 마크다운 렌더링 보장.

### Task 2: `TemplateRenderer` 구현 (`internal/hub/handoff/template_renderer.go`)
* **대상 파일**: `internal/hub/handoff/template_renderer.go`
* **작업 내용**:
  * `//go:embed templates/*.md.tmpl`로 내장 기본 템플릿 임베드 및 `DefaultTemplateFiles() map[string]string` 구현.
  * `NewTemplateRenderer(searchDirs []string) (TemplateRenderer, error)` 구현 (`unexported` `templateRenderer`).
  * `FuncMap` 7종 구현: `upper`, `lower`, `trim`, `join`, `formatNode`, `formatTime`, `atRef` + `missingkey=zero`.
  * 계층적 해석: `searchDirs` 순서대로 `envelope.<type>.md.tmpl` → `envelope.default.md.tmpl` → 내장 기본값 (`board.*` 동일).
  * `RenderEnvelope(item, scopeLocked)`: 필수 필드(`ID`, `Type`, `Summary`) 검증(`ErrInvalidItem`), 본문 렌더링(오류 시 내장 폴백), `START`/`END` 마커 강제 래핑.
  * `RenderBoardEntry(entry)`: 본문 렌더링(오류 시 내장 폴백).
  * `Validate() []TemplateIssue`: `searchDirs` 내 모든 `.md.tmpl` 파일의 파싱 및 더미 데이터 실행 검증.
* **완료 기준**: `var _ TemplateRenderer = (*templateRenderer)(nil)` 컴파일 통과 및 FR-1 ~ FR-4 충족.

### Task 3: 기존 컴포넌트 연동 (`envelope.go`, `board_writer.go`, `coordinator.go`)
* **대상 파일**:
  * `internal/hub/handoff/envelope.go`
  * `internal/hub/handoff/board_writer.go`
  * `internal/hub/handoff/coordinator.go`
* **작업 내용**:
  * `envelope.go`: `FormatEnvelope(item, scopeLocked)`가 기본 내장 `TemplateRenderer`를 호출하도록 전환(하위 호환 유지).
  * `board_writer.go`: `NewMarkdownBoardWriterWithRenderer(boardDir string, renderer TemplateRenderer) (BoardWriter, error)` 추가; `NewMarkdownBoardWriter`는 기본 렌더러로 위임; `Append`에서 `renderer.RenderBoardEntry(entry)` 사용.
  * `coordinator.go`: `NewCoordinatorWithRenderer(store, board, sessMgr, workspaceRoot, knownModes, trust, renderer) (Coordinator, error)` 추가; `NewCoordinator`는 기본 렌더러로 위임; `deliverToInbox`에서 주입된 `renderer.RenderEnvelope` 사용.
* **완료 기준**: 기존 생성자·함수 100% 하위 호환 + 신규 계약 생성자 시그니처 일치.

### Task 4: 정책 해석 및 CLI 서브커맨드 구현 (`cmd/guard/`)
* **대상 파일**:
  * `cmd/guard/main.go`
  * `cmd/guard/doc.go` (또는 `printDoc` 정의 파일)
  * `cmd/guard/handoff.go`
* **작업 내용**:
  * 템플릿 탐색 디렉토리 해석 유틸 추가: `TrustPolicy.TemplateDir` → `<workspace>/.agents/templates/handoff/` → `~/.guard/templates/handoff/`.
  * `openHandoffCoordinator`에서 `NewTemplateRenderer(searchDirs)`를 생성해 `NewMarkdownBoardWriterWithRenderer` 및 `NewCoordinatorWithRenderer`로 연결.
  * `guard doc --templates`: 사용 가능한 컨텍스트 변수(`EnvelopeTemplateData`, `BoardTemplateData`), `FuncMap`, 파일명 규칙, Few-shot 샘플 출력 (FR-6).
  * `guard handoff templates` 서브커맨드 추가:
    * `init [--dir <path>] [--force]`: `DefaultTemplateFiles()`를 대상 디렉토리(기본 `.agents/templates/handoff/`)에 추출 (`--force` 없이 기존 파일 덮어쓰기 금지, FR-5).
    * `list [--dir <path>]`: 각 유형별 활성 템플릿 경로 및 출처(`policy`/`workspace`/`global`/`embedded`) 출력.
    * `validate [--dir <path>]`: `renderer.Validate()` 실행 및 오류 존재 시 목록 출력 후 Exit 1 반환 (FR-4).
* **완료 기준**: `go build ./... && go vet ./...` 에러 0건.

---

## 3. 진행 순서 및 완료 절차

1. **구현 순서**: `Task 1` → `Task 2` → `Task 3` → `Task 4`
2. **컴파일·정적 검증**: `go build ./... && go vet ./...` 통과 확인
3. **완료 보고**: 결과 보고 후 사용자 승인에 따라 수신 티켓 완료 처리 및 `TEST` 핸드오프 발행
