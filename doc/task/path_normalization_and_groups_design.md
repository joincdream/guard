# [path_normalization_and_groups_design.md] 경로 정규화(P0) 및 패턴 그룹 참조(P1) 설계서

- **작성일**: 2026-11-30
- **작성 모드**: `PLAN`
- **목표**:
  1. **[P0 / Bug]** `guard hook`에 절대 경로 또는 심볼릭 링크 경로가 입력될 때 워크스페이스 상대 경로 패턴 매칭이 실패하는 버그를 해결한다.
  2. **[P1 / Feature]** `guard-policy.yaml` 최상단에 `groups` 섹션을 도입하고 `@<group_name>` 참조 전개를 지원하여 정책 중복과 수동 동기화 오류를 제거한다.
- **영향 범위**:
  - `internal/core/` (`path_normalizer.go`, `groups.go`, `evaluator.go`, `matcher.go`, `command.go`)
  - `internal/hub/policy/` (`loader.go`)
  - `internal/adapters/hook/` (`path_normalizer.go`, `handler.go`)
  - `cmd/guard/` (`main.go`)

---

## 1. 아키텍처 경계 및 데이터 흐름

`internal/core`의 **순수 도메인 무상태 원칙(파일시스템/OS 의존성 배제)**을 유지하면서, 어댑터(`internal/adapters/hook`)와 로더(`internal/hub/policy`) 계층에서 OS 리소스를 처리해 주입한다.

```mermaid
flowchart LR
    H["internal/adapters/hook<br/>Handler + FSPathNormalizer"] -->|"EvalRequest + PathNormalizer"| C["internal/core<br/>EvaluateRequest / Matcher / Command"]
    L["internal/hub/policy<br/>LoadFile / LoadDetailedWithOptions"] -->|"ExpandPolicyGroups"| G["internal/core<br/>GroupExpander + Policy.Groups"]
    L -->|"LoadResult (Policy, Warnings, ConfigErrors)"| H
    L -->|"LoadResult"| CLI["cmd/guard<br/>status / doctor"]
```

---

## 2. [P0] 절대 경로 및 심볼릭 링크 경로 정규화 설계

### 2.1 문제 요약
- 현재 `internal/adapters/hook/handler.go`는 `input.ExtractTargetPath()`의 원본 절대 경로를 그대로 `core.EvaluateRequest`에 전달한다.
- `internal/core/matcher.go`의 `MatchPattern`은 `/**`로 끝나는 패턴만 `/<prefix>/` 부분 문자열로 매칭하고, `src/internal/telemetry/*.go`나 `internal/**/*.go` 같은 상대 경로 패턴은 절대 경로(`/home/...` 또는 `/mnt/data/...`) 입력 시 `path.Match` / `^...$` 정규식 매칭에 실패한다.
- `run_command` 셸 명령어(`cat /home/.../emit.go`, `echo x > /home/.../emit.go` 등)에서 추출되는 경로 인자 역시 동일한 문제가 존재한다.

### 2.2 Domain DTO & Interface (`internal/core/path_normalizer.go` 신규)

```go
package core

// NormalizedPath는 워크스페이스 루트 기준으로 정규화된 경로 결과를 담는 DTO입니다.
type NormalizedPath struct {
	Raw         string // 도구/명령어로부터 전달받은 원본 경로
	Relative    string // 워크스페이스 기준 slash 정규화 상대 경로 (외부 경로이면 빈 문자열)
	Canonical   string // 심볼릭 링크가 해소된 절대 경로 (외부 경로 fallback 용도)
	InWorkspace bool   // 워크스페이스 내부 경로 여부 (rel != ".." && !strings.HasPrefix(rel, "../"))
}

// MatchTarget은 패턴 매칭에 사용할 최종 경로 문자열을 반환합니다.
// 워크스페이스 내부 경로면 Relative를 우선 반환하고, 외부 경로면 Canonical(없으면 Raw)을 반환합니다.
func (n NormalizedPath) MatchTarget() string

// PathNormalizer는 원시 파일 경로를 워크스페이스 기준 상대 경로로 정규화하는 인터페이스입니다.
// 파일시스템(filepath.EvalSymlinks 등) 의존 구현은 어댑터 계층에 둡니다.
type PathNormalizer interface {
	Normalize(targetPath string) NormalizedPath
}
```

### 2.3 `EvalRequest` 확장 (`internal/core/evaluator.go`)

```go
type EvalRequest struct {
	Mode           string
	ToolName       string
	TargetPath     string
	CommandLine    string
	PathNormalizer PathNormalizer // Optional: nil이면 기존 순수 문자열 normalizePath 동작 유지
}
```

- **호환성**: `PathNormalizer == nil`인 기존 호출(`core.Evaluate`, 기존 단위 테스트)은 변경 없이 기존 동작을 유지한다.
- **적용 지점**:
  1. `evaluatePathRules` (`internal/core/matcher.go`): `TargetPath` 매칭 전 `PathNormalizer`가 있으면 `Normalize(targetPath).MatchTarget()`으로 변환 후 `MatchPattern` 수행.
  2. `evaluateCommandRules` (`internal/core/command.go`): 셸 명령어에서 추출된 파일 경로 토큰도 동일 `PathNormalizer`를 경유해 `evaluatePathRules`로 전달하여 셸 우회 차단.

### 2.4 Adapter 구현 구조체 (`internal/adapters/hook/path_normalizer.go` 신규)

```go
package hook

import "guard/internal/core"

// FSPathNormalizer는 OS 파일시스템 기반으로 심볼릭 링크와 미생성 신규 파일 경로를 해석하는
// core.PathNormalizer 구현체입니다.
type FSPathNormalizer struct {
	rawRoot       string                       // filepath.Clean 적용된 원본 워크스페이스 루트
	canonicalRoot string                       // EvalSymlinks 적용된 물리 워크스페이스 루트
	evalSymlinks  func(string) (string, error) // 테스트 주입용 (기본값: filepath.EvalSymlinks)
}

// NewFSPathNormalizer는 주어진 워크스페이스 루트 기준으로 정규화기를 생성합니다.
func NewFSPathNormalizer(workspaceRoot string) *FSPathNormalizer

// Normalize는 입력 경로를 워크스페이스 기준 상대 경로로 정규화합니다.
func (n *FSPathNormalizer) Normalize(targetPath string) core.NormalizedPath
```

### 2.5 정규화 알고리즘 및 불변식 (Invariants)

1. **기준 워크스페이스 루트**:
   - `hook.Handler.Handle()`의 `effectiveWorkspace` (`payloadCWD` > `h.workspaceRoot`)를 기준으로 `NewFSPathNormalizer(effectiveWorkspace)`를 1회 생성해 `EvalRequest.PathNormalizer`에 주입한다.
   - `~/.config/guard/guard-policy.yaml` 등 글로벌 정책 파일의 디렉토리는 루트로 사용하지 않는다.
2. **심볼릭 링크 및 신규 미생성 파일 해석 (`resolveWithNearestExistingAncestor`)**:
   - `targetPath`에 `evalSymlinks`를 시도한다.
   - 파일이 아직 존재하지 않아(`os.ErrNotExist`) 실패하면, 존재하는 가장 가까운 상위 디렉토리를 찾을 때까지 `filepath.Dir`로 올라가며 잔여 경로 조각을 누적한다.
   - 존재하는 상위 디렉토리에 `evalSymlinks`를 적용한 뒤 누적된 잔여 경로를 `filepath.Join`으로 결합한다.
3. **워크스페이스 내부/외부 판별**:
   - `rel, err := filepath.Rel(canonicalRoot, resolvedTarget)` 후 `filepath.ToSlash(rel)`을 적용한다.
   - `rel == ".." || strings.HasPrefix(rel, "../")`이면 워크스페이스 외부 경로로 판정하여 `InWorkspace = false`, `Relative = ""`, `Canonical = filepath.ToSlash(resolvedTarget)`을 반환한다. (주의: `..foo.go` 같은 파일명을 오탐하지 않도록 `strings.HasPrefix(rel, "..")` 단독 사용 금지)
   - 내부 경로이면 `InWorkspace = true`, `Relative = slashRel`을 반환한다.
4. **단일 디렉토리 와일드카드(`*`) 보장**:
   - `matcher.go`의 `path.Match` 및 `globToRegexp`(`[^/]*`)의 기존 시맨틱을 유지한다.
   - 정규화된 상대 경로 `src/internal/telemetry/emit.go`는 `src/internal/telemetry/*.go`에 매칭되고, 하위 경로 `src/internal/telemetry/runtime/service.go`는 매칭되지 않는다.
5. **세션 감사 로그 보존**:
   - `session.Event.Target` 기록 시에는 추적성을 위해 원본 `targetPath`를 유지한다.

---

## 3. [P1] `guard-policy.yaml` 패턴 그룹(`groups`) 참조 설계

### 3.1 배경
- `DEV` write, `PLAN` write `exclude_patterns`, `TEST` read `exclude_patterns` 등 여러 룰에 동일한 계약/테스트 파일 패턴 목록을 중복 작성하는 유지보수 부담과 누락·오타 위험을 제거한다.
- YAML 기본 앵커(`&`/`*`)는 리스트 병합을 네이티브로 지원하지 않아 Go `[]string` 언마샬링과 호환되지 않으므로, 명시적 `@<group_name>` 참조 전개 방식을 채택한다.

### 3.2 `Policy` 구조체 확장 (`internal/core/evaluator.go`)

```go
type Policy struct {
	Version string              `yaml:"version"`
	Groups  map[string][]string `yaml:"groups,omitempty"` // 신규: 재사용 가능한 패턴 그룹 정의
	Rules   []Rule              `yaml:"rules"`
	Handoff HandoffPolicy       `yaml:"handoff,omitempty"`
}
```

- `internal/hub/policy/model.go`는 `type Policy = core.Policy` 별칭이므로 별도 변환 없이 자동 반영된다.
- `groups` 미선언 기존 YAML 파일과 100% 하위 호환된다.

### 3.3 Domain Error DTO & `GroupExpander` Interface (`internal/core/groups.go` 신규)

```go
package core

import "errors"

var (
	ErrUnknownPatternGroup = errors.New("unknown pattern group")
	ErrCyclicPatternGroup  = errors.New("cyclic pattern group reference")
	ErrInvalidGroupName    = errors.New("invalid pattern group name")
)

// GroupExpansionError는 정책의 @group 참조 전개 중 발생한 설정 오류 DTO입니다.
type GroupExpansionError struct {
	RuleName  string   // 오류가 발생한 룰 이름 (groups 내부 참조 오류 시 빈 문자열)
	Field     string   // "groups", "patterns", "exclude_patterns"
	GroupName string   // 문제된 그룹 이름 ('@' 제외)
	Chain     []string // 순환 참조 진단 경로 (예: ["a", "b", "a"])
	Err       error    // Sentinel error (errors.Is 호환)
}

func (e *GroupExpansionError) Error() string
func (e *GroupExpansionError) Unwrap() error

// GroupExpander는 Policy 내 @<group_name> 참조를 전개하고 유효성을 검증합니다.
type GroupExpander interface {
	Expand(p *Policy) error
}

// DefaultGroupExpander는 DFS 기반 다단계 전개 및 순환 참조 검출을 수행하는 기본 구현체입니다.
type DefaultGroupExpander struct {
	MaxDepth int // 방어적 최대 중첩 깊이 (0이면 기본값 16 적용)
}

// Expand는 p.Groups 이름 유효성 검증 및 각 Rule의 Patterns/ExcludePatterns 전개를 수행합니다.
func (e *DefaultGroupExpander) Expand(p *Policy) error

// ExpandPolicyGroups는 DefaultGroupExpander를 호출하는 편의 함수입니다.
func ExpandPolicyGroups(p *Policy) error
```

### 3.4 전개 규칙 및 불변식 (Invariants)

1. **그룹 이름 및 참조 문법 (리터럴 경로 충돌 방지)**:
   - 유효한 그룹 이름 패턴: `^[a-zA-Z0-9_-]+$` (슬래시 `/`, 와일드카드 `*`, `?`, 공백 불가).
   - `groups` 맵 키가 유효하지 않으면 `*GroupExpansionError{Field: "groups", Err: ErrInvalidGroupName}`를 반환한다.
   - `patterns` / `exclude_patterns` 항목이 `@`로 시작하면서 **슬래시(`/`)와 와일드카드(`*`, `?`)를 포함하지 않는 경우**(`^@[a-zA-Z0-9_-]+$`)에만 그룹 참조로 해석한다.
   - 이를 통해 프론트엔드/모노레포의 `@scope/pkg/**`, `@types/**` 같은 리터럴 경로 패턴과 충돌하지 않는다.
2. **미정의 그룹 및 순환 참조 검출**:
   - 존재하지 않는 `@unknown_group` 참조 시 `*GroupExpansionError{Err: ErrUnknownPatternGroup}` 반환.
   - DFS 방문 상태(`unvisited` / `visiting` / `visited`)로 다단계 중첩 참조(`all_protected: ["@test_files", "@contracts"]`)를 지원하고, 순환 참조 발생 시 `*GroupExpansionError{Err: ErrCyclicPatternGroup, Chain: [...]}` 반환.
3. **적용 범위 및 정규화**:
   - `Rule.Patterns`와 `Rule.ExcludePatterns` 모두에 동일하게 전개한다(`type: read`, `write`, `command` 공통 지원).
   - 전개 결과는 선언 순서를 유지하며 중복 패턴을 제거(dedup)한다.

### 3.5 Policy Loader DTO 확장 (`internal/hub/policy/loader.go`)

```go
// PolicyLoadError는 후보 정책 파일 파싱/검증 실패를 구조화한 DTO입니다.
type PolicyLoadError struct {
	Path string // 실패한 정책 파일 경로
	Err  error  // YAML 문법 오류 또는 *core.GroupExpansionError
}

// LoadResult는 해석된 정책, 출처, 경고 및 구조화된 설정 오류를 담습니다.
type LoadResult struct {
	Policy       *Policy
	Source       string
	Warnings     []string          // 기존 호환 유지
	ConfigErrors []PolicyLoadError // 신규: 명시적 설정 오류 목록 (errors.Is 판별 가능)
}

// HasConfigErrors는 정책 파일 로드 과정에서 설정 오류가 있었는지 반환합니다.
func (r LoadResult) HasConfigErrors() bool
```

- `LoadFile(path)` 내부에서 `yaml.Unmarshal` 직후 `core.ExpandPolicyGroups(&p)`를 실행해 오류가 있으면 즉시 반환한다.
- `LoadDetailedWithOptions`는 `LoadFile` 실패(단, `os.ErrNotExist` 제외) 시 기존 `Warnings`에 문자열을 추가함과 동시에 `ConfigErrors`에도 `PolicyLoadError{Path, Err}`를 기록한다.
- **CLI 연계**:
  - `guard doctor` (`internal/hub/setup/doctor.go`): 기존 `len(polRes.Warnings) > 0` 검사로 자동 `SeverityError`(exit code 1) 보고.
  - `guard status` (`cmd/guard/main.go`): `polRes.HasConfigErrors()`이면 오류 내용을 명시적으로 출력하고 비정상 종료 코드(`1`)를 반환한다.

---

## 4. 변경 대상 파일 및 하위 호환성 매트릭스

| 패키지 | 파일 | 변경 유형 | 하위 호환성 |
|---|---|---|---|
| `internal/core` | `path_normalizer.go` | 신규 (`NormalizedPath`, `PathNormalizer`) | 기존 API 무영향 |
| `internal/core` | `groups.go` | 신규 (`GroupExpander`, `GroupExpansionError`, `ExpandPolicyGroups`) | 기존 API 무영향 |
| `internal/core` | `evaluator.go` | `Policy.Groups`, `EvalRequest.PathNormalizer` 필드 추가 | 제로값 호환 (`omitempty`, `nil` 안전) |
| `internal/core` | `matcher.go`, `command.go` | `PathNormalizer` 주입 시 정규화 경로로 매칭 | `nil`이면 기존 동작 유지 |
| `internal/hub/policy` | `loader.go` | `LoadFile` 내 `ExpandPolicyGroups` 호출, `LoadResult.ConfigErrors` 추가 | `groups` 미선언 YAML 100% 호환 |
| `internal/adapters/hook` | `path_normalizer.go`, `handler.go` | `FSPathNormalizer` 구현 및 `Handle()` 주입 | Hook JSON 입출력 스키마 무변경 |
| `cmd/guard` | `main.go` | `guard status`에서 `ConfigErrors` 명시 출력 및 exit code 1 반환 | 정상 정책 시 기존과 동일 |

---

## 5. 완료 조건 (Acceptance Criteria)

### P0: 경로 정규화
1. 상대 경로(`src/internal/telemetry/emit.go`), 심볼릭 링크 절대 경로(`/home/.../src/internal/telemetry/emit.go`), 물리 절대 경로(`/mnt/data/.../src/internal/telemetry/emit.go`) 모두 `src/internal/telemetry/*.go` 패턴에 대해 `{"decision":"deny", ...}` 반환.
2. 아직 존재하지 않는 신규 파일(`/home/.../src/internal/telemetry/new_file.go`)에 대한 `DEV` `write_file` 호출도 `deny` 반환.
3. 하위 디렉토리 파일(`/home/.../src/internal/telemetry/runtime/service.go`)에 대한 `DEV` `write_file` 호출은 `allow` 반환 (`*`가 `/`를 넘지 않음).
4. 워크스페이스 외부 경로(`/tmp/outside.go` 등)는 `InWorkspace == false`로 판별되어 원본/정규화 절대 경로로 fallback 매칭.
5. `run_command` 내 절대 경로 인자(`cat /home/.../emit.go`, `echo x > /home/.../emit.go`)도 동일하게 정규화되어 매칭.

### P1: 패턴 그룹(`groups`) 참조
1. `groups` 미선언 기존 `guard-policy.yaml`이 오류 없이 100% 동일하게 로드·평가됨.
2. `patterns` 및 `exclude_patterns` 내 `@group_name` 참조가 전개되어 정상 매칭됨.
3. 존재하지 않는 `@unknown_group` 참조 시 `policy.LoadFile`이 `ErrUnknownPatternGroup`을 포함한 에러를 반환하고, `guard status` 및 `guard doctor`가 명시적 설정 오류를 보고(exit code 1).
4. 순환 참조(`a -> b -> a` 또는 `a -> a`) 시 `ErrCyclicPatternGroup` 반환.
5. `@scope/pkg/**`, `@types/**` 등 슬래시/와일드카드가 포함된 `@` 시작 패턴은 그룹 참조로 오인하지 않고 리터럴 패턴으로 유지.
