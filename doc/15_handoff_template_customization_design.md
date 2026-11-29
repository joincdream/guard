# [15_handoff_template_customization_design.md] Handoff v2 사용자 관리형 템플릿(프롬프트 & 보드 양식) 설계서

> **상태**: Draft (Contract-Ready 초안)  
> **기반 문서**: [13_handoff_v2_ticket_design.md](./13_handoff_v2_ticket_design.md), [14_plan_dev_contract_boundary_design.md](./14_plan_dev_contract_boundary_design.md)  
> **관련 티켓**: `hnd-20261129-5343569d` (`DEV(0413fbff) -> PLAN`)  
> **관련 코드**: `internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go`, `internal/hub/handoff/envelope.go`, `internal/hub/handoff/board_writer.go`

---

## 1. 배경 및 목적

### 1.1 현행(As-Is) 한계
현재 Handoff v2의 메시지 렌더링은 두 곳 모두 Go 소스 코드에 고정 문자열로 하드코딩되어 있습니다.
- **[envelope.go](../internal/hub/handoff/envelope.go)**: 수신 세션 인박스/훅 주입용 Markdown Envelope 양식과 *"다음 액션"* 프롬프트 힌트가 한국어 고정 포맷으로 내장되어 있음.
- **[board_writer.go](../internal/hub/handoff/board_writer.go)**: 공유 작업 로그 보드(`.guard/board/<root-id>.md`)의 라운드별 기록 섹션 포맷이 하드코딩되어 있음.

이로 인해 다음과 같은 실무 요구를 코드 재빌드 없이 수용하기 어렵습니다.
1. 프로젝트·팀별 언어(한국어/영어) 및 문서 스타일 커스터마이징.
2. Handoff 유형(`task`, `verify`, `fix`, `review`, `reply`)별로 수신 에이전트에게 강제할 체크리스트·행동 지침 차별화 (예: `fix` 수신 시 재현 테스트 선행 지시, `verify` 수신 시 리포트 경로 강제).
3. 커스텀 모드(`REVIEW`, `SECURITY`, `DOCS` 등) 도입 시 모드 특화 프롬프트 양식 적용.

### 1.2 목표
- 사용자가 프로젝트 내부 또는 전역 디렉토리에서 **Markdown 템플릿 파일**을 직접 편집·버전 관리하여 Handoff Envelope 및 공유 보드 양식을 오버라이드할 수 있게 합니다.
- 별도 설정이나 템플릿 파일이 없는 환경에서도 **Zero-Config(내장 기본 템플릿)**로 기존과 100% 동일하게 동작합니다.
- 기존 Handoff v2 계약(`FormatEnvelope`, `NewMarkdownBoardWriter`, `NewCoordinator`)의 하위 호환성을 유지하면서 `TemplateRenderer` 인터페이스를 확장합니다.

---

## 2. 핵심 설계 원칙 및 불변식 (Invariants)

1. **프로토콜 마커 강제 보호 (Protocol Marker Wrapping)**
   - Envelope의 시작/종료 HTML 주석 마커는 시스템 파싱 및 중복 주입 방지의 기준입니다:
     ```markdown
     <!-- GUARD_HANDOFF_ENVELOPE: START (ID: ..., Type: ..., Status: ...[, Parent: ...]) -->
     ... (사용자 템플릿 렌더링 본문) ...
     <!-- GUARD_HANDOFF_ENVELOPE: END -->
     ```
   - 사용자 템플릿은 **본문 영역만** 정의하며, `START`/`END` 마커는 `TemplateRenderer` 엔진이 항상 강제 래핑합니다.
2. **Board Append-Only 헤더 보호**
   - 보드 파일 최초 생성 시 기록되는 `# Ticket Board: <root-id>` 최상위 헤더는 `BoardWriter`가 고정 생성하며, 사용자 템플릿은 각 라운드의 엔트리 블록(`---` 이하)만 렌더링합니다.
3. **Zero-Config & 안전한 폴백 (Graceful Fallback)**
   - 외부 템플릿 파일이 없으면 바이너리 내장 기본 템플릿(`go:embed`)을 사용합니다.
   - 런타임 전달 경로에서 사용자 템플릿 파싱/실행 오류가 발생하면, **Handoff 전달을 중단하지 않고 내장 기본 템플릿으로 폴백**하며 경고 로그(또는 stderr 안내)를 남깁니다. 단, 명시적 검증 명령(`guard handoff templates validate`)에서는 즉시 실패(Non-Zero Exit)로 보고합니다.
4. **보안 및 경로 안전성**
   - 템플릿 경로 탐색 시 `..` 등 Path Traversal을 차단하며, `Type` 값은 검증된 안전한 식별자(`ValidSafeID`)만 파일명 조합에 사용합니다.
   - `text/template` 실행 시 외부 명령 실행이나 임의 파일 읽기 함수는 `FuncMap`에 일절 노출하지 않습니다.

---

## 3. 템플릿 저장 위치 및 조회 우선순위

### 3.1 디렉토리 계층 (Resolution Order)
템플릿은 **Git 추적 가능한 워크스페이스 설정**을 기본으로 하되, 정책 오버라이드와 사용자 전역 설정을 지원합니다.

| 우선순위 | 위치 | 용도 | Git 추적 |
| :---: | :--- | :--- | :---: |
| **1** | `guard-policy.yaml`의 `handoff.template_dir` | 정책에서 명시한 커스텀 경로 (워크스페이스 기준 상대/절대 경로) | 선택 |
| **2** | `<workspace>/.agents/templates/handoff/` | **워크스페이스 기본 템플릿 디렉토리 (권장)** | **추적 (팀 공유)** |
| **3** | `~/.guard/templates/handoff/` | 사용자 전역 개인 템플릿 | 비추적 (로컬) |
| **4** | 바이너리 내장 (`go:embed templates/*.md.tmpl`) | Zero-Config 기본 템플릿 (최종 폴백) | 바이너리 내장 |

> **왜 `.guard/`가 아니라 `.agents/`인가?**  
> `<workspace>/.guard/`는 `.gitignore`에 등록되는 로컬 런타임 데이터(`state.db`, `board/`) 공간입니다. 사용자가 작성해 팀과 공유하는 템플릿은 기존 `.agents/hooks.json`, `.agents/rules/guard-workflow.md`와 함께 `.agents/templates/handoff/`에 두는 것이 일관됩니다.

### 3.2 파일명 매칭 규칙 (유형별 오버라이드)

각 디렉토리에서 아래 순서로 첫 번째 존재하는 파일을 선택합니다.

- **Envelope 템플릿 (수신 에이전트 프롬프트)**:
  1. `envelope.<type>.md.tmpl` (예: `envelope.task.md.tmpl`, `envelope.verify.md.tmpl`, `envelope.fix.md.tmpl`, `envelope.review.md.tmpl`, `envelope.reply.md.tmpl`)
  2. `envelope.default.md.tmpl`
  3. 내장 기본 `envelope.default.md.tmpl`
- **Board 엔트리 템플릿 (공유 작업 로그 보드)**:
  1. `board.<type>.md.tmpl` (예: `board.task.md.tmpl`, `board.fix.md.tmpl` 등)
  2. `board.default.md.tmpl`
  3. 내장 기본 `board.default.md.tmpl`

### 3.3 `guard-policy.yaml` 정책 확장

```yaml
handoff:
  default_approval: manual
  template_dir: ".agents/templates/handoff" # 생략 시 기본 탐색 순서 적용
  auto_approve_rules:
    - type: reply
```

---

## 4. 템플릿 문법, 헬퍼 함수 및 데이터 컨텍스트

### 4.1 템플릿 엔진
- Go 표준 라이브러리 **`text/template`** 사용 (외부 의존성 0, 단일 바이너리 유지).
- 누락 키 방어: `tmpl.Option("missingkey=zero")` 적용.

### 4.2 기본 제공 헬퍼 함수 (`FuncMap`)

| 함수명 | 시그니처 | 설명 |
| :--- | :--- | :--- |
| `upper` | `func(string) string` | 대문자 변환 (`strings.ToUpper`) |
| `lower` | `func(string) string` | 소문자 변환 (`strings.ToLower`) |
| `trim` | `func(string) string` | 앞뒤 공백 제거 (`strings.TrimSpace`) |
| `join` | `func([]string, string) string` | 문자열 슬라이스 결합 (`strings.Join`) |
| `formatNode` | `func(HandoffNode) string` | `DEV(sess-01)`, `PLAN`, `UNKNOWN` 형식 변환 |
| `formatTime` | `func(time.Time, string) string` | UTC 기준 시간 포맷 (`layout`이 비어 있으면 `"2006-01-02 15:04"`) |
| `atRef` | `func(string) string` | 경로 앞에 `@` 접두사 정규화 (`doc/a.md` → `@doc/a.md`) |

### 4.3 기본 템플릿 예시

#### 1) `envelope.fix.md.tmpl` (사용자 커스터마이징 예시)
```gotemplate
### 🛠️ [FIX Ticket: {{ .Item.ID }}] {{ .FromLabel }} → {{ .ToLabel }}

**결함 요약**: {{ trim .Item.Summary }}
{{- if .Item.Details }}
{{- if .Item.Details.DefectID }}
- **Defect ID**: `{{ .Item.Details.DefectID }}` ({{ .Item.Details.Severity }})
{{- end }}
{{- if .Item.Details.ReproSteps }}
- **재현 절차**: {{ join .Item.Details.ReproSteps " -> " }}
{{- end }}
{{- if .Item.Details.Expected }}
- **기대 동작**: {{ .Item.Details.Expected }}
{{- end }}
{{- if .Item.Details.Actual }}
- **실제 동작**: {{ .Item.Details.Actual }}
{{- end }}
{{- end }}

**참조 문서 (Read-Only)**:
{{- if .BoardRef }}
- {{ .BoardRef }} *(공유 작업 로그 보드)*
{{- end }}
{{- range .Item.References }}
- {{ atRef . }}
{{- end }}

{{- if .Item.Targets }}
**{{ if .ScopeLocked }}수정 허용 대상 (Scope Locked){{ else }}작업 대상{{ end }}**:
{{- range .Item.Targets }}
- `{{ trim . }}`
{{- end }}
{{- end }}

> **필수 준수 사항**:
> 1. 수정 전 결함 재현 원인을 먼저 확인하세요.
> 2. 계약 파일(`model.go`, `contract.go`)은 수정하지 마세요.
> 3. 완료 후: `guard handoff reply {{ .Item.ID }} --outcome fixed -m "<수정 요약>" --forward-to test --type verify`
```

#### 2) `board.default.md.tmpl` (기본 보드 엔트리 구조)
```gotemplate

---
## [{{ formatTime .Timestamp "2006-01-02 15:04" }}] {{ .EventLabel }} | {{ .FromLabel }} -> {{ .ToLabel }} (`{{ .Item.ID }}`{{ if .Item.ParentID }}, parent: `{{ .Item.ParentID }}`{{ end }}{{ if and .Item.Resolution .Item.Resolution.Outcome }}, outcome: `{{ .Item.Resolution.Outcome }}`{{ end }})
{{- if trim .Item.Summary }}
- **요약**: {{ trim .Item.Summary }}
{{- end }}
{{- range .DetailLines }}
{{ . }}
{{- end }}
{{- if .Item.Resolution }}
{{- if trim .Item.Resolution.Summary }}
- **결정/결과**: {{ trim .Item.Resolution.Summary }}
{{- end }}
{{- if .Item.Resolution.Artifacts }}
- **산출물**: {{ join .Item.Resolution.Artifacts ", " }}
{{- end }}
{{- end }}
{{- if .Item.References }}
- **참조**: {{ range $i, $r := .Item.References }}{{ if $i }}, {{ end }}`{{ atRef $r }}`{{ end }}
{{- end }}
{{- if .Item.Targets }}
- **대상**: {{ range $i, $t := .Item.Targets }}{{ if $i }}, {{ end }}`{{ trim $t }}`{{ end }}
{{- end }}
{{- if trim .Note }}
- **메모**: {{ trim .Note }}
{{- end }}
```

---

## 5. 상세 기능 요구사항 (FR-1 ~ FR-6)

| ID | 영역 | 상세 요구사항 | 예외 및 경계 조건 |
| :--- | :--- | :--- | :--- |
| **FR-1** | **계층적 템플릿 해석** | `searchDirs` 순서대로 `envelope.<type>.md.tmpl` → `envelope.default.md.tmpl` → 내장 기본값 순으로 템플릿을 선택한다. Board도 동일 규칙(`board.<type>.md.tmpl` → `board.default.md.tmpl` → 내장 기본값)을 따른다. | `searchDirs`가 비어 있거나 디렉토리가 존재하지 않아도 에러 없이 내장 기본 템플릿을 사용한다. |
| **FR-2** | **Envelope 마커 강제 래핑** | `RenderEnvelope`은 사용자 템플릿 결과 앞뒤에 `<!-- GUARD_HANDOFF_ENVELOPE: START (...) -->`와 `<!-- GUARD_HANDOFF_ENVELOPE: END -->`를 항상 부착한다. | 사용자 템플릿이 마커를 누락해도 프로토콜 마커가 보장된다. `ID`, `Type`, `Summary` 검증 실패 시 `ErrInvalidItem` 반환. |
| **FR-3** | **안전한 런타임 폴백** | 외부 템플릿에 구문 오류 또는 실행 오류가 발생하면, `RenderEnvelope` / `RenderBoardEntry`는 내장 기본 템플릿으로 폴백해 렌더링을 완료한다. | 폴백 발생 시 기존 Handoff 전송·보드 기록이 중단되지 않아야 한다. |
| **FR-4** | **명시적 템플릿 검증 (`Validate`)** | `TemplateRenderer.Validate()`는 `searchDirs` 내 모든 `.md.tmpl` 파일의 구문 파싱 및 더미 데이터 실행을 검사하고 오류 목록을 반환한다. | `guard handoff templates validate` CLI가 이를 호출해 문법 오류 시 Non-Zero Exit 반환. |
| **FR-5** | **기본 템플릿 추출 (`init`)** | `guard handoff templates init [--dir <path>] [--force]` 명령은 내장 기본 템플릿 파일들을 지정 디렉토리(기본 `.agents/templates/handoff/`)에 생성한다. | 기존 파일이 있으면 `--force` 없이 덮어쓰지 않는다. |
| **FR-6** | **AI 레퍼런스 문서 출력 (`guard doc --templates`)** | `guard doc --templates` 실행 시 사용 가능한 컨텍스트 변수(`EnvelopeTemplateData`, `BoardTemplateData`), 헬퍼 함수(`FuncMap`), 파일명 규칙, Few-shot 샘플을 stdout으로 출력한다. | 바이너리 내장 스키마 기준으로 출력하여 설치 버전과 항상 동기화한다. |
| **FR-7** | **기존 계약 100% 하위 호환** | 기존 `FormatEnvelope(item, scopeLocked)` 및 `NewMarkdownBoardWriter(boardDir)` 시그니처와 동작은 변경 없이 유지되며, 내부적으로 기본 `TemplateRenderer`를 사용한다. | 기존 Handoff v2 단위/블랙박스 테스트가 수정 없이 통과해야 한다. |

---

## 6. Go 계약 확장 명세 (PLAN 소유 / DEV Read-Only)

[14_plan_dev_contract_boundary_design.md](./14_plan_dev_contract_boundary_design.md)에 따라 아래 DTO, 인터페이스, 생성자 시그니처는 `PLAN`이 `model.go`, `contract.go`, `contract_check_test.go`에 확정하고, `DEV`는 별도 구현 파일(`template_renderer.go` 및 `templates/*.md.tmpl`)에서 `unexported` 구현체로 작성합니다.

### 6.1 DTO 확장 (`internal/hub/handoff/model.go`)

```go
// TrustPolicy 확장 필드
type TrustPolicy struct {
	DefaultApproval          string            `yaml:"default_approval,omitempty"`
	AutoApproveRules         []AutoApproveRule `yaml:"auto_approve_rules,omitempty"`
	RequireManualIfScopeLock bool              `yaml:"require_manual_if_scope_lock,omitempty"`
	TemplateDir              string            `yaml:"template_dir,omitempty"` // 커스텀 템플릿 디렉토리 (선택)
}

// EnvelopeTemplateData is the canonical read-only context passed to envelope templates.
type EnvelopeTemplateData struct {
	Item        HandoffItem
	ScopeLocked bool
	FromLabel   string
	ToLabel     string
	BoardRef    string   // "@.guard/board/<root-id>.md" (BoardPath가 있을 때)
	DetailLines []string // HandoffDetails 기본 포맷 라인 목록
}

// BoardTemplateData is the canonical read-only context passed to board entry templates.
type BoardTemplateData struct {
	Item        HandoffItem
	EventLabel  string
	FromLabel   string
	ToLabel     string
	Note        string
	Timestamp   time.Time
	DetailLines []string
}

// TemplateIssue describes a parse or execution error detected during template validation.
type TemplateIssue struct {
	Path    string
	Message string
}
```

### 6.2 인터페이스 및 생성자 계약 (`internal/hub/handoff/contract.go`)

```go
// TemplateRenderer renders Handoff envelopes and shared board entries using
// user-managed templates with built-in fallback. Concrete implementations must remain unexported.
type TemplateRenderer interface {
	RenderEnvelope(item HandoffItem, scopeLocked bool) (string, error)
	RenderBoardEntry(entry BoardEntry) (string, error)
	Validate() []TemplateIssue
}

// --- 추가 생성자 계약 (contract_check_test.go 잠금 대상) ---
// NewTemplateRenderer(searchDirs []string) (TemplateRenderer, error)
// NewMarkdownBoardWriterWithRenderer(boardDir string, renderer TemplateRenderer) (BoardWriter, error)
// NewCoordinatorWithRenderer(store Store, board BoardWriter, sessMgr *session.Manager, workspaceRoot string, knownModes []string, trust TrustPolicy, renderer TemplateRenderer) (Coordinator, error)
// DefaultTemplateFiles() map[string]string // 내장 기본 템플릿 파일명 -> 원문 맵 (templates init용)
```

> **구현 파일 분리 원칙**:
> - `internal/hub/handoff/template_renderer.go` (`DEV` 소유): `type templateRenderer struct` (`unexported`), `var _ TemplateRenderer = (*templateRenderer)(nil)`
> - `internal/hub/handoff/templates/*.md.tmpl` (`DEV` 소유): `//go:embed templates/*.md.tmpl` 내장 기본 템플릿

---

## 7. CLI 서브커맨드 확장 (`cmd/guard/handoff.go`, `cmd/guard/main.go`)

```text
guard doc --templates                                       # AI 레퍼런스용 템플릿 변수·함수·파일명 규칙·Few-shot 샘플 출력
guard handoff templates init     [--dir <path>] [--force]   # 내장 기본 템플릿을 .agents/templates/handoff/에 추출
guard handoff templates list     [--dir <path>]             # 현재 활성 템플릿 해석 결과(출처: workspace/global/embedded) 출력
guard handoff templates validate [--dir <path>]             # 사용자 템플릿 문법 및 렌더링 검증 (오류 시 exit 1)
```

---

## 8. 단계별 구현 로드맵

1. **Step 1 (PLAN — 계약 확정)**:
   - 본 설계서 확정 후 `model.go`, `contract.go`, `contract_check_test.go`에 6절의 DTO·인터페이스·생성자 잠금 추가.
   - `hnd-20261129-5343569d` 티켓에 계약 확정 결과 회신(`reply`).
2. **Step 2 (DEV — 코어 렌더러 및 내장 템플릿 구현)**:
   - `internal/hub/handoff/templates/`에 기본 `envelope.default.md.tmpl`, `board.default.md.tmpl` 작성 (`go:embed`).
   - `internal/hub/handoff/template_renderer.go` 구현 및 `envelope.go`, `board_writer.go`, `coordinator.go` 연동.
3. **Step 3 (DEV — 정책 및 CLI 연동)**:
   - `guard-policy.yaml`의 `handoff.template_dir` 파싱 연동 및 `cmd/guard/`에 `guard doc --templates`와 `guard handoff templates init|list|validate` 서브커맨드 추가.
4. **Step 4 (TEST — 블랙박스 검증)**:
   - 우선순위 해석(`policy > .agents > ~/.guard > embedded`), 마커 강제 보호, 구문 오류 폴백, `templates validate` 실패 코드 및 `guard doc --templates` 출력 검증.
