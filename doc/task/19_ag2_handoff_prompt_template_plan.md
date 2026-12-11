# [AG-2] 파일 기반 핸드오프·기상 프롬프트 템플릿 고도화 및 모드 전환별 라우팅 작업 계획서

- **Jira 티켓**: `AG-2` (`https://joincdream.atlassian.net/browse/AG-2`)
- **작성일**: 2026-12-07
- **선행 참조 문서**:
  - [15_handoff_template_customization_design.md](../15_handoff_template_customization_design.md) (Handoff v2 템플릿 엔진 기초 설계)
  - [14_handoff_fire_and_forget_simplification_plan.md](./14_handoff_fire_and_forget_simplification_plan.md) (Handoff v3 Fire-and-Forget 모델)
  - [16_ag1_reactive_wakeup_plan.md](./16_ag1_reactive_wakeup_plan.md) (PTY Push 자동 기상)
- **목적**: 핸드오프 승인 시 대상 에이전트 세션에 주입되는 **PTY 기상 프롬프트(`wakeup`)**와 **인박스/보드 양식(`envelope`, `board`)**을 세션·모드 전환 쌍(`From → To`, 예: `dev → review`, `plan → dev`)에 따라 파일 기반 템플릿으로 세밀하게 제어할 수 있도록 고도화하고, AI/CLI 중심의 관리·검증·미리보기 워크플로우를 확립한다.

---

## 1. 배경 및 아키텍처 결정

### 1.1 현행(As-Is) 코드베이스 분석 및 한계
기존 `internal/hub/handoff/template_renderer.go`에 Handoff v2 시절의 기본 `TemplateRenderer`가 구현되어 있으나, `AG-1`(PTY Push) 및 v3 Fire-and-Forget 전환 이후 다음 4가지 구조적 공백이 존재한다.

1. **PTY 기상 프롬프트 하드코딩 (`internal/hub/handoff/pusher.go`)**
   - `buildWakeupPrompt(item)`이 `TemplateRenderer`를 사용하지 않고 고정 문자열(`"[GUARD HANDOFF ...] ... 'guard handoff show ...'와 인박스를 확인하고 즉시 작업을 진행하세요."`)을 직접 조립한다.
   - `Coordinator.Approve()`가 `pushWakeupPrompt()`를 호출할 때 `c.renderer`를 전달하지 않는다.
2. **세션/모드 전환(`From → To`) 기준 라우팅 부재 (`template_renderer.go`)**
   - 현재 `findTemplatePath(kind, handoffType)`는 오직 `HandoffType`(`task | verify | fix | review`)만 기준으로 `envelope.<type>.md.tmpl`을 탐색한다.
   - 실무에서는 동일한 `review`나 `task` 유형이라도 **`DEV → REVIEW`**, **`PLAN → DEV`**, **`TEST → DEV`** 등 발신·수신 모드 조합에 따라 지시해야 할 체크리스트와 완료 보고 형식이 다르다.
3. **내장 기본 템플릿의 v2 레거시 잔존 (`templates/envelope.default.md.tmpl`)**
   - 내장 `envelope.default.md.tmpl` 하단 *"다음 액션"*이 v3에서 단순화·제거된 명령(`guard handoff start`, `ask`, `reply`, `resolve`)을 안내하고 있어 에이전트 혼선을 유발한다.
4. **매칭 결과 확인 및 미리보기 도구 부재**
   - 사용자가 특정 전환(`--from dev --to review --type review`)에 실제로 어떤 템플릿 파일이 선택되고 어떤 최종 프롬프트가 PTY로 주입되는지 사전 확인할 CLI 수단이 없다.

### 1.2 핵심 아키텍처 결정: 파일 기반(Prompt-as-Code) + AI/CLI 관리
- **웹 편집 UI(CRUD) 배제**: 향후 `guard-web`에서 **Wails 데스크탑 앱**으로 전환할 예정이므로, 투자 대비 효용이 낮은 웹 전용 템플릿 편집 UI는 본 티켓 범위에서 제외한다.
- **단일 정본(Single Source of Truth)**: 모든 템플릿은 Git 추적 가능한 파일(`<workspace>/.agents/templates/handoff/*.md.tmpl`)로 관리하며, 생성·튜닝은 에디터와 AI 에이전트(`guard doc --templates` 참조)가 수행한다.
- **코어 100% 재사용**: 본 티켓의 변경은 `internal/hub/handoff/`, `cmd/guard/`, 그리고 `guard-web`의 코디네이터 초기화 경로(`cmd/guard-web/main.go`)에 집중되므로, Wails 전환 후에도 그대로 재사용된다. (승인 화면의 Read-only 프롬프트 미리보기 UI는 Wails 전환 후 `AG-5` UX 작업에서 필요 시 노출한다.)

---

## 2. 핵심 유즈케이스 시나리오 (User & Agent Journey)

AG-2가 완료되었을 때 개발자(운영자)와 AI 에이전트가 실제로 경험하는 전체 흐름입니다.

### UC-1. 초기 스캐폴딩 & AI를 이용한 프로젝트 맞춤 템플릿 제작
**상황**: 새 프로젝트에서 `DEV → REVIEW` 핸드오프 시 리뷰어가 항상 `make review-web`을 먼저 돌리고 리포트를 남기도록 강제하고 싶다.

1. **기본 템플릿 및 주요 전환 프리셋 생성**
   ```bash
   $ guard handoff templates init --presets
   ✓ Created .agents/templates/handoff/wakeup.default.md.tmpl
   ✓ Created .agents/templates/handoff/envelope.default.md.tmpl
   ✓ Created .agents/templates/handoff/board.default.md.tmpl
   ✓ Created .agents/templates/handoff/wakeup.plan_to_dev.md.tmpl
   ✓ Created .agents/templates/handoff/wakeup.dev_to_test.md.tmpl
   ✓ Created .agents/templates/handoff/wakeup.dev_to_review.md.tmpl
   ✓ Created .agents/templates/handoff/wakeup.test_to_dev.md.tmpl
   ✓ Created .agents/templates/handoff/wakeup.review_to_dev.md.tmpl
   ```
2. **AI 에이전트에게 프로젝트 맞춤 튜닝 지시**
   - 사용자가 에이전트에게 지시:
     > *"`guard doc --templates` 문법을 참고해서 `.agents/templates/handoff/wakeup.dev_to_review.md.tmpl`에 `make review-web` 실행 후 결과를 `doc/review/`에 남기라는 지시를 넣어줘."*
   - AI가 `guard doc --templates`로 사용 가능한 변수(`.Item.ID`, `.RootID`, `.FromLabel`, `.ToLabel` 등)를 확인한 뒤 파일을 수정한다:
     ```gotemplate
     [GUARD HANDOFF {{ .Item.ID }} | Thread: {{ .RootID }}] {{ .FromLabel }} -> {{ .ToLabel }}: {{ trim .Item.Summary }}.
     `guard handoff show {{ .Item.ID }}`로 변경 범위를 확인한 뒤, `make review-web`을 실행하고 리뷰 리포트를 `doc/review/`에 작성한 다음 `guard handoff send --thread {{ .RootID }}`로 회신하세요.
     ```
     *(템플릿 파일은 가독성을 위해 여러 줄로 작성해도 되며, PTY 주입 시 자동으로 안전한 1줄로 정규화된다.)*
3. **문법 검증 및 Git 커밋**
   ```bash
   $ guard handoff templates validate
   ✓ Validated 8 template(s) in .agents/templates/handoff/ (0 errors)
   ```
   - `.agents/templates/handoff/`를 Git에 커밋하여 팀·세션 전체에 공유한다.

---

### UC-2. 사전 확인 (Preview): "어떤 파일이 매칭되어 어떤 프롬프트가 날아가는가?"
**상황**: 실제 핸드오프를 날리기 전에 `DEV → REVIEW` 전환 시 의도한 템플릿이 정확히 선택되는지, 최종 PTY 주입 문자열이 깨지지 않는지 확인하고 싶다.

```bash
$ guard handoff templates preview --from dev --to review --type review --summary "AG-2 템플릿 라우팅 구현"

[Resolution]
  Kind     : wakeup
  Matched  : .agents/templates/handoff/wakeup.dev_to_review.md.tmpl (file)
  Pattern  : wakeup.dev_to_review.md.tmpl

[Rendered Prompt (PTY 1-line sanitized)]
[GUARD HANDOFF hnd-preview-0001 | Thread: hnd-preview-0001] DEV(preview) -> REVIEW(preview): AG-2 템플릿 라우팅 구현. `guard handoff show hnd-preview-0001`로 변경 범위를 확인한 뒤, `make review-web`을 실행하고 리뷰 리포트를 `doc/review/`에 작성한 다음 `guard handoff send --thread hnd-preview-0001`로 회신하세요.
```

- 만약 아직 `dev_to_review` 파일이 없고 `to_review`만 있다면 `Matched`에 `wakeup.to_review.md.tmpl`이, 아무것도 없다면 `wakeup.default.md.tmpl (embedded)`가 표시되어 폴백 경로를 한눈에 파악할 수 있다.

---

### UC-3. 실제 런타임 동작 (Before / After): 승인 클릭 → 모드 맞춤형 자동 기상
**상황**: `DEV` 세션이 구현을 마치고 `guard handoff send --to review --type review --thread hnd-... -m "AG-2 구현 완료"`를 발행했다. 운영자가 `guard-web`(또는 향후 Wails 앱)에서 **승인(Approve)**을 클릭한다.

- **Before (기존 AG-1 하드코딩)**:
  `REVIEW` 터미널에 모든 모드 공통의 단조로운 문장만 주입됨:
  > `[GUARD HANDOFF hnd-...] DEV -> REVIEW: AG-2 구현 완료. 'guard handoff show hnd-...'와 인박스를 확인하고 즉시 작업을 진행하세요.`
- **After (AG-2 적용 후)**:
  1. `Coordinator.Approve()`가 `REVIEW` 세션의 `.inbox`에 최신 v3 명령어(`show`, `send --thread`)가 반영된 Envelope을 기록한다.
  2. 동시에 `TemplateRenderer.RenderWakeupPrompt()`가 `wakeup.dev_to_review.md.tmpl`을 선택해 1줄로 렌더링하고 PTY 소켓으로 Push한다.
  3. `REVIEW` 에이전트 터미널에 **리뷰어 전용 지시(`make review-web` 실행 + `doc/review/` 작성 + `--thread` 회신)**가 즉시 타이핑·제출되어, 운영자의 추가 개입 없이 프로젝트 규칙대로 리뷰를 시작한다.

---

### UC-4. 오류 안전망 (Graceful Fallback): 템플릿 문법 실수 시에도 업무 중단 없음
**상황**: 사용자가 `wakeup.dev_to_review.md.tmpl`을 직접 편집하다가 중괄호를 빠뜨린(`{{ .Item.ID }`) 채로 핸드오프를 승인했다.

- `Approve()`는 **실패하지 않는다.**
- 서버/CLI stderr에 경고(`⚠️ [Handoff Template] parse failed (...), falling back to built-in`)를 남긴 뒤, 즉시 내장 `wakeup.default.md.tmpl`로 폴백하여 `REVIEW` 세션을 정상 기상시킨다.
- 이후 사용자는 `guard handoff templates validate`를 실행해 정확한 오류 파일과 원인(line/column)을 확인하고 수정한다.

---

## 3. 아키텍처 및 템플릿 해석 규칙

### 3.1 데이터 흐름 다이어그램

```mermaid
flowchart LR
    subgraph Templates["Template Sources (Resolution Order)"]
        D1["1. guard-policy.yaml (handoff.template_dir)"]
        D2["2. <workspace>/.agents/templates/handoff/"]
        D3["3. ~/.guard/templates/handoff/"]
        D4["4. go:embed built-in templates"]
    end

    subgraph Engine["internal/hub/handoff (TemplateRenderer)"]
        Resolve["ResolveTemplate(kind, item)\nfrom_to_to > to_<mode> > <type> > default"]
        RenderW["RenderWakeupPrompt()\n+ sanitizeTerminalPrompt()"]
        RenderE["RenderEnvelope()\n+ START/END Marker Wrap"]
        RenderB["RenderBoardEntry()"]
    end

    subgraph Consumers["Consumers"]
        Push["Coordinator.Approve -> pushWakeupPrompt (PTY Socket)"]
        Inbox["Coordinator.deliverToInbox (.inbox)"]
        Board["BoardWriter.Append (.guard/board/)"]
        CLI["guard handoff templates preview / validate / list / init"]
    end

    Templates --> Resolve
    Resolve --> RenderW --> Push
    Resolve --> RenderE --> Inbox
    Resolve --> RenderB --> Board
    Resolve --> CLI
```

### 3.2 디렉토리 탐색 우선순위 (기존 유지)
1. `guard-policy.yaml` → `handoff.template_dir` (워크스페이스 기준 상대/절대 경로)
2. `<workspace>/.agents/templates/handoff/` *(권장, Git 추적)*
3. `~/.guard/templates/handoff/` *(사용자 전역 개인 템플릿)*
4. 바이너리 내장 (`go:embed templates/*.md.tmpl`) *(Zero-Config 최종 폴백)*

> **공용 탐색 경로 해석**: `cmd/guard/handoff.go`와 `cmd/guard-web/main.go` 간 중복을 방지하기 위해 `handoff.DefaultTemplateSearchDirs(workspaceRoot, policyTemplateDir, overrideDir string) []string` 공용 함수를 사용한다.

### 3.3 파일명 매칭 우선순위 (모드 전환 확장 + 하위 호환)
각 탐색 디렉토리에서 `<kind>`(`wakeup` | `envelope` | `board`)에 대해 아래 순서대로 **첫 번째 존재하는 파일**을 선택한다. (`from`, `to`, `type`은 소문자 정규화 및 `ValidSafeID` 검증 필수)

| 순위 | 파일명 패턴 | 예시 (`DEV → REVIEW`, `type=review`) | 용도 |
| :---: | :--- | :--- | :--- |
| **1** | `<kind>.<from>_to_<to>.md.tmpl` | `wakeup.dev_to_review.md.tmpl` | 특정 모드 전환 쌍 전용 지침 |
| **2** | `<kind>.to_<to>.md.tmpl` | `wakeup.to_review.md.tmpl` | 수신 모드별 공통 지침 |
| **3** | `<kind>.<type>.md.tmpl` | `wakeup.review.md.tmpl` | 핸드오프 유형별 지침 *(기존 v2 호환)* |
| **4** | `<kind>.default.md.tmpl` | `wakeup.default.md.tmpl` | 기본 템플릿 |
| **5** | 내장 `<kind>.default.md.tmpl` | *(embedded)* | Zero-Config 최종 폴백 |

> **디렉토리 vs 패턴 우선순위**:
> 상위 디렉토리(예: 워크스페이스 `.agents/templates/handoff/`)에서 패턴 1→2→3→4를 먼저 찾고, 해당 디렉토리에 매칭 파일이 없을 때 다음 디렉토리로 내려간다. (워크스페이스 설정이 전역 개인 설정보다 항상 우선하도록 보장)

### 3.4 `wakeup` 템플릿 안전 불변식 (Terminal Safety Invariants)
- **필수 입력 검증**: `RenderWakeupPrompt(item, scopeLocked)`는 `item.ID` 또는 `item.Summary`가 비어 있으면 `ErrInvalidItem`을 반환한다(`RenderEnvelope`과 일관).
- **단일 라인 강제 새니타이징**: `RenderWakeupPrompt`는 템플릿 렌더링 결과에 `sanitizeTerminalPrompt()`를 항상 적용하여 제어 문자(`\r`, `\n`, `0x00~0x1f`, `0x7f`)를 단일 공백으로 치환한다. 사용자는 템플릿 파일을 가독성 좋게 여러 줄로 작성할 수 있으며, PTY 주입 시 안전하게 1줄 프롬프트로 정규화된다.
- **빈 출력·오류 시 안전한 폴백**: 사용자 템플릿 파싱/실행 오류가 발생하거나, `sanitizeTerminalPrompt()` 적용 결과가 빈 문자열(`""`)인 경우 stderr에 경고를 남기고 즉시 내장 `wakeup.default.md.tmpl`로 폴백한다(승인·전달 절대 비차단).
- **64KB 페이로드 초과 시 폴백**: `pushWakeupPrompt`에서 최종 NDJSON 페이로드가 `pushMaxPayloadSize`(64KB)를 초과하면(예: 사용자 템플릿이 실수로 대용량 `{{ .Item.Payload }}`를 포함한 경우) Push를 포기하지 않고 stderr 경고를 남긴 뒤 내장 `wakeup.default.md.tmpl` 결과로 1회 폴백하여 에이전트 기상을 보장한다.
- **경로 보안**: `from`, `to`, `type` 중 `ValidSafeID`를 통과하지 못한 값은 파일명 조합에서 제외하여 Path Traversal을 원천 차단한다.

---

## 4. 기능 요구사항 (Functional Requirements)

| ID | 구분 | 상세 요구사항 | 예외 및 경계 조건 |
| :--- | :--- | :--- | :--- |
| **FR-01** | **PTY 기상 프롬프트 템플릿화 (`wakeup`) 및 `guard-web` 연동** | `TemplateRenderer.RenderWakeupPrompt(item, scopeLocked)`를 추가하고, `Coordinator.Approve()`가 `pushWakeupPrompt()` 호출 시 `c.renderer`를 통해 렌더링된 프롬프트를 PTY 소켓으로 전송한다. `cmd/guard-web/main.go`의 `openCoordinator()`도 `DefaultTemplateSearchDirs` → `NewTemplateRenderer` → `NewCoordinatorWithRenderer`로 연동하여 `guard-web` 승인 시 사용자 템플릿이 동일하게 적용되게 한다. | `c.renderer == nil`, 렌더링 오류, 빈 출력, 또는 64KB 초과 시 내장 기본 `wakeup.default.md.tmpl` 결과로 폴백한다. |
| **FR-02** | **모드 전환 기반 계층 매칭** | `wakeup`, `envelope`, `board` 모두 `from_to_to` → `to_<to>` → `<type>` → `default` → 내장 순으로 템플릿을 해석한다. `ResolveTemplate(kind, item)`로 실제 선택된 경로/소스(`file` vs `embedded`)와 탐색 후보를 조회할 수 있다. | `From.Mode` 또는 `To.Mode`가 비어 있거나 `ValidSafeID` 불합격 시 해당 단계를 건너뛰고 하위 패턴으로 폴백한다. |
| **FR-03** | **내장 기본 템플릿 v3 현행화 및 프리셋 분리** | ① `templates/wakeup.default.md.tmpl`을 신설한다.<br>② `templates/envelope.default.md.tmpl`의 v2 레거시 명령(`start`/`ask`/`reply`/`resolve`)을 v3 Fire-and-Forget 명령(`guard handoff show`, `guard handoff send --thread {{ .RootID }}`)으로 현행화한다.<br>③ 전환 프리셋 5종(`wakeup.plan_to_dev.md.tmpl`, `wakeup.dev_to_test.md.tmpl`, `wakeup.dev_to_review.md.tmpl`, `wakeup.test_to_dev.md.tmpl`, `wakeup.review_to_dev.md.tmpl`)은 별도 임베드 경로 `templates/presets/*.md.tmpl`로 분리하고 `PresetTemplateFiles()`로 노출한다. | `DefaultTemplateFiles()`는 기존대로 `templates/*.md.tmpl`(default 3종)만 반환한다. `--force` 없이는 기존 사용자 파일을 덮어쓰지 않으며, 기본 `init`은 default 3종, `--presets` 지정 시 프리셋 5종을 함께 생성한다. |
| **FR-04** | **CLI 검증·조회·미리보기 강화** | ① `guard handoff templates preview --from <mode> --to <mode> [--type <type>] [--kind wakeup\|envelope\|board] [--summary <text>]`: 매칭된 템플릿 경로(또는 `embedded`)와 최종 렌더링 결과를 stdout으로 출력한다.<br>② `guard handoff templates validate`: 파일 접두사별(`wakeup.`→`WakeupTemplateData`, `board.`→`BoardTemplateData`, `envelope.`→`EnvelopeTemplateData`)로 더미 실행을 검증하며, `wakeup.*` 결과가 새니타이징 후 빈 문자열이면 `TemplateIssue`를 반환한다.<br>③ `guard handoff templates list`: 각 파일의 종류(`wakeup`/`envelope`/`board`)와 매칭 범위(`from_to_to`, `to_mode`, `type`, `default`)를 표시한다. | `wakeup.`/`envelope.`/`board.` 외의 알 수 없는 접두사 `.md.tmpl` 파일은 `Validate()`에서 `TemplateIssue`(unknown template prefix)로 보고한다. `validate`는 오류가 1건이라도 있으면 Non-Zero Exit 반환. `preview`는 `--kind` 생략 시 `wakeup`을 기본 출력한다. |
| **FR-05** | **AI 레퍼런스 문서 최신화 (`guard doc --templates`)** | `cmd/guard/template_doc.go`에 `WakeupTemplateData`, `from_to_to` 매칭 규칙, `wakeup.*` 단일 라인 새니타이징 주의사항, v3 명령 규칙, Few-shot 샘플을 반영하여 AI 에이전트가 문서를 읽고 프로젝트 맞춤형 템플릿을 즉시 생성할 수 있게 한다. | 바이너리 내장 스키마와 항상 동기화된다. |
| **FR-06** | **기존 계약 100% 하위 호환** | 기존 `envelope.<type>.md.tmpl`, `board.<type>.md.tmpl`, `FormatEnvelope`, `NewTemplateRenderer`, `NewCoordinator` 시그니처 및 동작을 깨지 않는다. | 기존 핸드오프/템플릿 단위·통합 테스트가 수정 없이 통과해야 한다. |

---

## 5. Go 계약 확장 명세 (PLAN 소유 / DEV Read-Only)

`guard-policy.yaml`의 계약 경계 규칙에 따라 아래 DTO 및 인터페이스 확장은 **Stage 0 (PLAN)**에서 `internal/hub/handoff/model.go` 및 `internal/hub/handoff/contract.go`에 확정한다.

### 5.1 DTO 추가 및 확장 (`internal/hub/handoff/model.go`)

```go
// EnvelopeTemplateData 확장: RootID(빈 경우 Item.ID 폴백) 추가하여 WakeupTemplateData와 문법 통일
type EnvelopeTemplateData struct {
	Item        HandoffItem
	RootID      string
	ScopeLocked bool
	FromLabel   string
	ToLabel     string
	BoardRef    string
	DetailLines []string
}

// WakeupTemplateData is the canonical read-only context passed to PTY wakeup prompt templates.
type WakeupTemplateData struct {
	Item        HandoffItem
	RootID      string
	ScopeLocked bool
	FromMode    string // normalized lowercase mode (e.g. "dev")
	ToMode      string // normalized lowercase mode (e.g. "review")
	FromLabel   string // e.g. "DEV(0413fbff)"
	ToLabel     string // e.g. "REVIEW(a1b2c3d4)"
	BoardRef    string // "@.guard/board/<root-id>.md" when BoardPath is set
}

// TemplateResolution describes which template source was selected for a given kind and item.
type TemplateResolution struct {
	Kind       string // "wakeup" | "envelope" | "board"
	Path       string // filesystem path, or embedded template name when Embedded is true
	Pattern    string // matched filename (e.g. "wakeup.dev_to_review.md.tmpl")
	Embedded   bool   // true when built-in embedded fallback was selected
	Candidates []string
}
```

### 5.2 인터페이스 및 공용 함수 계약 확장 (`internal/hub/handoff/contract.go`)

```go
type TemplateRenderer interface {
	RenderEnvelope(item HandoffItem, scopeLocked bool) (string, error)
	RenderBoardEntry(entry BoardEntry) (string, error)
	RenderWakeupPrompt(item HandoffItem, scopeLocked bool) (string, error)
	ResolveTemplate(kind string, item HandoffItem) TemplateResolution
	Validate() []TemplateIssue
}

// Compile-time pure function signature locks 추가:
var (
	_ func() map[string]string                   = DefaultTemplateFiles      // templates/*.md.tmpl (default 3종 전용)
	_ func() map[string]string                   = PresetTemplateFiles       // templates/presets/*.md.tmpl (전환 프리셋 5종 전용)
	_ func(string, string, string) []string      = DefaultTemplateSearchDirs // (workspaceRoot, policyTemplateDir, overrideDir)
)
```

> **임베드 경로 분리 불변식**:
> - `internal/hub/handoff/templates/*.md.tmpl`: 기본 3종(`wakeup.default.md.tmpl`, `envelope.default.md.tmpl`, `board.default.md.tmpl`) 전용 (`DefaultTemplateFiles()` 반환 대상)
> - `internal/hub/handoff/templates/presets/*.md.tmpl`: 전환 프리셋 5종 전용 (`PresetTemplateFiles()` 반환 대상)

### 5.3 내장 기본 `wakeup.default.md.tmpl` 예시

```gotemplate
[GUARD HANDOFF {{ .Item.ID }} | Thread: {{ .RootID }}] {{ .FromLabel }} -> {{ .ToLabel }}: {{ trim .Item.Summary }}. `guard handoff show {{ .Item.ID }}`와 인박스를 확인하고 즉시 작업을 진행하세요.
```

### 5.4 전환 프리셋 예시 (`templates/presets/wakeup.dev_to_review.md.tmpl`)

```gotemplate
[GUARD HANDOFF {{ .Item.ID }} | Thread: {{ .RootID }}] {{ .FromLabel }} -> {{ .ToLabel }} ({{ upper (printf "%s" .Item.Type) }}): {{ trim .Item.Summary }}. `guard handoff show {{ .Item.ID }}`로 변경 범위와 참조 문서를 확인하고, 계약 준수·품질 게이트·보안/회귀 리스크 관점에서 리뷰를 수행한 뒤 결과를 `guard handoff send --thread {{ .RootID }}`로 회신하세요.
```

---

## 6. 단계별 실행 계획 (Guard 모드별 역할 분담)

| 단계 | 담당 모드 | 대상 파일 | 작업 내용 | 검증 게이트 |
| :--- | :--- | :--- | :--- | :--- |
| **Stage 0** | **PLAN** | `internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go`, `doc/task/19_ag2_handoff_prompt_template_plan.md` | `EnvelopeTemplateData.RootID`, `WakeupTemplateData`, `TemplateResolution` DTO 및 `TemplateRenderer` / `PresetTemplateFiles` / `DefaultTemplateSearchDirs` 계약 확정 | `make gate-fast` |
| **Stage 1** | **DEV** | `internal/hub/handoff/template_renderer.go`, `internal/hub/handoff/pusher.go`, `internal/hub/handoff/coordinator.go`, `internal/hub/handoff/templates/**`, `cmd/guard/handoff.go`, `cmd/guard/template_doc.go`, `cmd/guard-web/main.go` | ① `DefaultTemplateSearchDirs` 공용화 및 `cmd/guard/handoff.go`·`cmd/guard-web/main.go` `TemplateRenderer` 연동<br>② `findTemplatePath`를 `from_to_to > to_<mode> > <type> > default` 계층으로 확장<br>③ `RenderWakeupPrompt`(입력 검증·빈 출력/64KB 초과 폴백 포함) + `ResolveTemplate` 구현 및 `Coordinator.Approve` → `pushWakeupPrompt` 연동<br>④ `templates/wakeup.default.md.tmpl` 신설, `envelope.default.md.tmpl` v3 현행화, `templates/presets/*.md.tmpl` + `PresetTemplateFiles()` + `--presets` 스캐폴딩 추가<br>⑤ `guard handoff templates preview` 신설 및 `validate`(접두사 분기·빈 결과·unknown prefix 검증)/`list`/`guard doc --templates` 고도화 | `make build`, `make build-web-full`, `make gate-fast` |
| **Stage 2** | **TEST** | `internal/hub/handoff/*_test.go`, `cmd/guard/*_test.go`, `cmd/guard-web/*_test.go` | ① 계층적 매칭 우선순위(`from_to_to` > `to_<mode>` > `type` > `default` > `embedded`) 단위 테스트<br>② `RenderWakeupPrompt` 입력 검증(`ErrInvalidItem`), 제어문자 새니타이징, 빈 출력/문법 오류/64KB 초과 시 내장 폴백, Path Traversal 차단 테스트<br>③ `Approve()`(CLI 및 `guard-web` 코디네이터 경로) 시 커스텀 `wakeup.dev_to_review.md.tmpl`이 실제 PTY 소켓 페이로드로 전달되는 통합 테스트<br>④ `DefaultTemplateFiles()`(3종) vs `PresetTemplateFiles()`(5종) 분리 및 `init --presets`, `preview`, `validate`(unknown prefix 포함) CLI 테스트 | `go test -race ./...` |
| **Stage 3** | **REVIEW** | `doc/review/` | 계약 준수, Path Traversal·Terminal Injection 보안 경계, 하위 호환성, 폴백 안정성 최종 리뷰 | `make gate-fast`, `go test -race ./...` |

---

## 7. 완료 기준 (Acceptance Criteria)

- [ ] `<workspace>/.agents/templates/handoff/wakeup.dev_to_review.md.tmpl`을 배치한 뒤 CLI 또는 `guard-web`에서 `DEV → REVIEW` 핸드오프를 승인하면, 해당 템플릿으로 렌더링된 1줄 프롬프트가 `REVIEW` 세션의 PTY 소켓으로 Push된다.
- [ ] 전환별 템플릿이 없을 때 `to_<mode>` → `<type>` → `default` → 내장 기본값 순으로 정확히 폴백된다.
- [ ] 사용자 템플릿에 문법 오류, 빈 출력, 64KB 초과, 또는 개행/제어문자가 포함되어도 `Approve()`가 실패하지 않으며(폴백 또는 새니타이징), Terminal Injection이 발생하지 않는다.
- [ ] `DefaultTemplateFiles()`는 기본 3종만, `PresetTemplateFiles()`는 전환 프리셋 5종만 반환한다.
- [ ] `guard handoff templates preview --from dev --to review --type review`로 매칭된 파일 경로와 최종 주입 프롬프트를 즉시 확인할 수 있다.
- [ ] `guard handoff templates validate`가 `wakeup.*`, `envelope.*`, `board.*` 전체의 문법·실행·빈 결과 및 알 수 없는 접두사 오류를 검출한다.
- [ ] `guard handoff templates init --presets`로 기본 템플릿과 주요 모드 전환 프리셋을 안전하게 생성할 수 있다.
- [ ] `guard doc --templates`에 최신 v3 규칙 및 `wakeup.*` / `from_to_to` 스펙이 반영되어 AI가 이를 참고해 프로젝트 맞춤 템플릿을 생성할 수 있다.
- [ ] `go test -race ./...` 및 `make gate-fast`, `make build-web-full` 통과.
