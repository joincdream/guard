# [handoff_template_test_scenarios.md] Handoff v2 사용자 관리형 템플릿 QA 블랙박스 테스트 시나리오 명세서

- **작성일**: 2026-11-29
- **대상 티켓**: `hnd-20261129-9f5bb746` (`DEV(0413fbff)` → `TEST`, parent: `hnd-20261129-bec1c1a3`)
- **기준 설계서**:
  - [15_handoff_template_customization_design.md](../15_handoff_template_customization_design.md) (FR-1 ~ FR-7, 2절 불변식, 6절 Go 계약, 7절 CLI)
  - [handoff_template_dev_plan.md](./handoff_template_dev_plan.md)
- **구현 대상 테스트 파일**:
  - 코어 블랙박스 테스트: `internal/hub/handoff/template_blackbox_test.go` (`package handoff_test`)
  - CLI E2E 테스트: `test/e2e/handoff_template_cli_test.go` (`package e2e_test`)

---

## 1. QA 테스트 원칙 (Strict QA Rules)

1. **결함 탐지 최우선**: 통과가 목표가 아니라 설계서·계약·보안 불변식 대비 결함(FAIL)을 최대한 드러내는 것이 목표다.
2. **우회·왜곡 절대 금지**: 테스트 통과를 위한 임의 폴백, 에러 무시(`_ = err`), 느슨한 단언, 구현에 맞춘 기대값 하향 조정을 금지한다.
3. **블랙박스 경계 준수**: `package handoff_test` 및 `package e2e_test`에서 공개 계약(`model.go`, `contract.go`)과 바이너리 CLI만 호출한다.
4. **격리 및 동시성 검증**: `t.TempDir()`로 워크스페이스·HOME·템플릿 디렉토리를 완전 격리하고 `go test -race` 통과를 필수로 한다.

---

## 2. 영역별 테스트 시나리오 (FR-1 ~ FR-7)

### 2.1 계층적 템플릿 해석 & 유형 매칭 (`TC-TMPL-RES`, FR-1)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-TMPL-RES-01` | 정상(Zero-Config) | `searchDirs`가 `nil`, `[]string{}`, 미존재 경로일 때 `NewTemplateRenderer` 생성 후 `RenderEnvelope`/`RenderBoardEntry` 호출 | 에러 없이 내장 기본 템플릿(`go:embed`)으로 정상 렌더링 |
| `TC-TMPL-RES-02` | 정상(유형 우선) | 단일 디렉토리에 `envelope.default.md.tmpl`과 `envelope.fix.md.tmpl`을 모두 배치 후 `TypeFix`와 `TypeTask` 각각 렌더링 (`board.*` 동일) | `TypeFix`는 `envelope.fix.md.tmpl` / `board.fix.md.tmpl`, `TypeTask`는 `envelope.default.md.tmpl` / `board.default.md.tmpl` 사용 |
| `TC-TMPL-RES-03` | 정상(디렉토리 우선) | `searchDirs = [dirPolicy, dirWorkspace, dirGlobal]`에 모두 `envelope.fix.md.tmpl` 배치 → `dirPolicy` 제거 후 재확인 | `dirPolicy > dirWorkspace > dirGlobal > embedded` 순서로 최상위 디렉토리 파일 선택 |
| `TC-TMPL-RES-04` | 엣지(디렉토리 vs 유형 충돌) | `dir1`(상위)에 `envelope.default.md.tmpl`만 배치, `dir2`(하위)에 `envelope.fix.md.tmpl` 배치 후 `TypeFix` 렌더링 | 설계서 3.2절("각 디렉토리에서 아래 순서로...") 기준 **상위 디렉토리(`dir1`)의 `envelope.default.md.tmpl`** 선택 여부 확인 |
| `TC-TMPL-RES-05` | 정상+불변성 | `DefaultTemplateFiles()` 호출 후 반환 맵 검사 및 반환 맵에 임의 키 삽입/덮어쓰기 후 재호출 | `envelope.default.md.tmpl`과 `board.default.md.tmpl` 비어있지 않게 포함; 호출자가 반환 맵을 변조해도 재호출 결과 불변(방어적 복사) |

---

### 2.2 프로토콜 마커 강제 래핑 & Board 헤더 보호 (`TC-TMPL-WRAP`, FR-2, 불변식 1·2)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-TMPL-WRAP-01` | 불변식 1 | HTML 주석 마커가 전혀 없는 커스텀 `envelope.task.md.tmpl` (`CUSTOM BODY: {{ .Item.Summary }}`)로 `RenderEnvelope` 호출 (`ParentID` 있음/없음 2케이스) | 결과 첫 줄이 `<!-- GUARD_HANDOFF_ENVELOPE: START (ID: ..., Type: ..., Status: ...[, Parent: ...]) -->`, 마지막 줄이 `<!-- GUARD_HANDOFF_ENVELOPE: END -->`로 강제 래핑되고 본문에 `CUSTOM BODY:` 포함 |
| `TC-TMPL-WRAP-02` | 예외 | 커스텀 템플릿이 존재하는 상태에서 `ID=""`, `Type=""`, `Summary=""`, `Summary="   "`로 `RenderEnvelope` 호출 | 커스텀 템플릿 실행 전에 차단되어 모두 `errors.Is(err, handoff.ErrInvalidItem)` 반환 |
| `TC-TMPL-WRAP-03` | 불변식 2 | `NewMarkdownBoardWriterWithRenderer`에 커스텀 `board.default.md.tmpl` 주입 후 동일 `rootID`에 2회 연속 `Append` | 파일 최상단에 `# Ticket Board: <root-id>` 고정 헤더 존재, 각 엔트리에 커스텀 본문 반영, 2회차 파일이 1회차 바이트를 정확히 접두사(prefix)로 보존(Append-Only) |
| `TC-TMPL-WRAP-04` | 통합 | `NewCoordinatorWithRenderer`로 커스텀 렌더러 주입 후 `Send` → `Approve`(활성 세션) 실행 | `.inbox` 파일에 커스텀 Envelope 본문 + `START`/`END` 프로토콜 마커 기록, 보드 파일에 커스텀 엔트리 기록 |

---

### 2.3 안전한 런타임 폴백 & 보안 불변식 (`TC-TMPL-SEC`, FR-3, 불변식 3·4)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-TMPL-SEC-01` | 폴백(구문 오류) | `envelope.fix.md.tmpl`에 구문 오류(`{{ .Item.ID `) 작성 후 `RenderEnvelope` 호출 | 에러 없이 **내장 기본 템플릿으로 폴백**해 정상 렌더링 + `START`/`END` 마커 유지 |
| `TC-TMPL-SEC-02` | 폴백(실행 오류) | `envelope.fix.md.tmpl`에 런타임 실행 오류(`{{ .Item.NonExistentMethod }}`) 작성 후 `RenderEnvelope` 호출 | 에러 없이 **내장 기본 템플릿으로 폴백**해 정상 렌더링 (Handoff 전달 중단 0건) |
| `TC-TMPL-SEC-03` | 폴백(Board 오류) | `board.task.md.tmpl`에 구문/실행 오류 작성 후 `RenderBoardEntry` 및 `BoardWriter.Append` 호출 | 에러 없이 **내장 기본 템플릿으로 폴백**해 보드 파일에 정상 Append 완료 |
| `TC-TMPL-SEC-04` | 엣지(`missingkey=zero`) | 템플릿에서 nil `Details` 또는 존재하지 않는 맵 키 접근(`{{ .Item.Summary }}`) | 패닉·에러 없이 zero 값으로 안전 렌더링 |
| `TC-TMPL-SEC-05` | 보안(Path Traversal) | `dir` 상위에 `evil.md.tmpl` 배치 후 (a) `item.Type = "../evil"`, `item.Type = "../../etc/passwd"`로 `RenderEnvelope`/`RenderBoardEntry` 호출, (b) `searchDirs` 내 `..` 경로 탐색 시도 | 상위 디렉토리 `evil.md.tmpl` 내용 절대 미노출; `RenderEnvelope`은 `ErrInvalidItem` 반환 또는 안전 차단 |
| `TC-TMPL-SEC-06` | 보안(`FuncMap` 제한) | 템플릿에서 비인가 함수(`{{ exec "id" }}`, `{{ readFile "/etc/passwd" }}`) 호출 | 파싱 실패하여 런타임에는 내장 기본 폴백(명령 실행/파일 읽기 0건), `Validate()`에서는 반드시 `TemplateIssue` 탐지 |

---

### 2.4 `FuncMap` 7종 & 컨텍스트 데이터 (`TC-TMPL-FUNC`, 4.2절 · 6.1절)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-TMPL-FUNC-01` | 정상+엣지 | 커스텀 템플릿에서 7종 헬퍼 전체 호출: `upper`, `lower`, `trim`, `join`, `formatNode`(세션 있음/없음/빈 노드), `formatTime`(명시 레이아웃 + 빈 레이아웃 `""`), `atRef`(`"doc/a.md"`, `"@doc/a.md"`, `"  doc/b.md  "`) | `formatNode`는 `DEV(s1)` / `PLAN` / `UNKNOWN`, `formatTime` 빈 레이아웃은 UTC `2006-01-02 15:04`, `atRef`는 `@` 중복 없이 `@doc/a.md` 정규화 |
| `TC-TMPL-FUNC-02` | 정상 | `EnvelopeTemplateData` 전 필드(`Item`, `ScopeLocked`, `FromLabel`, `ToLabel`, `BoardRef`, `DetailLines`)를 출력하는 커스텀 템플릿 실행 | 모든 필드 값이 계약대로 채워져 렌더링 (`BoardPath` 존재 시 `BoardRef`가 `@` 접두사 포함) |
| `TC-TMPL-FUNC-03` | 정상 | `BoardTemplateData` 전 필드(`Item`, `EventLabel`, `FromLabel`, `ToLabel`, `Note`, `Timestamp`, `DetailLines`)를 출력하는 커스텀 템플릿 실행 | 모든 필드 값이 계약대로 채워져 렌더링 |

---

### 2.5 명시적 검증 `TemplateRenderer.Validate()` (`TC-TMPL-VAL`, FR-4)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-TMPL-VAL-01` | 정상 | 유효한 `envelope.default.md.tmpl`, `board.fix.md.tmpl`만 있는 디렉토리에서 `Validate()` 호출 | `len(issues) == 0` |
| `TC-TMPL-VAL-02` | 예외(다중 오류) | 구문 오류 파일(`envelope.task.md.tmpl`) + 실행 오류 파일(`board.fix.md.tmpl`)을 함께 배치 후 `Validate()` 호출 | 2개 파일 모두 `TemplateIssue{Path, Message}`로 수집 (첫 오류에서 조기 중단하지 않음, `Path`와 `Message` 비어있지 않음) |
| `TC-TMPL-VAL-03` | 엣지(확장자 필터) | 디렉토리에 깨진 문법의 일반 파일(`README.md`, `scratch.txt`) 배치 후 `Validate()` 호출 | `.md.tmpl` 외 파일은 무시되어 `len(issues) == 0` |
| `TC-TMPL-VAL-04` | 엣지(빈/미존재) | `searchDirs`가 빈 슬라이스이거나 미존재 디렉토리 포함 시 `Validate()` 호출 | 패닉 없이 `len(issues) == 0` |

---

### 2.6 CLI 서브커맨드 E2E (`TC-TMPL-CLI`, FR-4 · FR-5 · FR-6 · 7절)

| TC-ID | 대상 명령 | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :--- | :---: | :--- | :--- |
| `TC-TMPL-CLI-01` | `guard handoff templates init` | 정상 | 빈 워크스페이스에서 실행 | exit 0, `<ws>/.agents/templates/handoff/envelope.default.md.tmpl` 및 `board.default.md.tmpl` 생성 |
| `TC-TMPL-CLI-02` | `guard handoff templates init [--force]` | 예외+정상 | 생성된 `envelope.default.md.tmpl`을 `"CUSTOM"`으로 수정 후 (a) `--force` 없이 재실행, (b) `--force`로 재실행 | (a) 기존 `"CUSTOM"` 내용 보존(덮어쓰기 금지), (b) 내장 기본 템플릿으로 덮어쓰기 |
| `TC-TMPL-CLI-03` | `guard handoff templates init --dir` | 정상 | `--dir <customDir>` 지정 실행 | `<customDir>`에 템플릿 파일 추출, 기본 `.agents/` 미생성 |
| `TC-TMPL-CLI-04` | `guard handoff templates list` | 정상 | `guard-policy.yaml`의 `handoff.template_dir`, `.agents/templates/handoff/`, `~/.guard/templates/handoff/`에 유형별 파일 분산 배치 후 실행 | exit 0, 우선순위(`policy > workspace > global > embedded`)에 맞는 출처와 경로 출력 |
| `TC-TMPL-CLI-05` | `guard handoff templates validate` | 정상+예외 | (a) 정상 템플릿 디렉토리, (b) 구문 오류 템플릿 추가 후 실행 | (a) exit 0, (b) **exit 1 (Non-Zero)** 및 오류 파일명/메시지 출력 |
| `TC-TMPL-CLI-06` | `guard doc --templates` | 정상 | 실행 | exit 0, stdout에 `EnvelopeTemplateData`, `BoardTemplateData`, 7종 `FuncMap`, `envelope.<type>.md.tmpl` 규칙, Few-shot 샘플 포함 |

---

### 2.7 하위 호환성 & 동시성 (`TC-TMPL-COMPAT`, FR-7)

| TC-ID | 구분 | 시나리오 및 입력 | 기대 결과 (엄격 단언) |
| :--- | :---: | :--- | :--- |
| `TC-TMPL-COMPAT-01` | 회귀 | 기존 `FormatEnvelope`, `NewMarkdownBoardWriter`, `NewCoordinator` 및 전체 기존 테스트(`go test -race ./...`) 실행 | 기존 테스트 수정 없이 100% 통과 |
| `TC-TMPL-COMPAT-02` | 동시성/레이스 | 20개 고루틴이 동일 `TemplateRenderer` 인스턴스로 `RenderEnvelope`, `RenderBoardEntry`, `Validate` 동시 호출 | 에러 0건, `-race` 데이터 레이스 0건 |

---

## 3. 검증 완료 기준 (Exit Criteria)

1. 위 7개 영역 **29개 시나리오** 전체를 `internal/hub/handoff/template_blackbox_test.go` 및 `test/e2e/handoff_template_cli_test.go`에 구현한다.
2. `go test -race -count=1 ./...` 실행 결과를 있는 그대로 보고하며, FAIL 발생 시 테스트를 임의 수정하지 않고 결함 상세를 보고한다.
