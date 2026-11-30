package main

import "guard/internal/i18n"

// PolicyDoc returns the localized AI policy specification and Few-Shot template
// according to the active i18n language ("ko" or "en").
func PolicyDoc() string {
	if i18n.Lang() == "ko" {
		return policyDocSpecKO
	}
	return policyDocSpecEN
}

const policyDocSpecEN = `# Guard Policy Specification & Few-Shot Sample (guard-policy.yaml)

## 1. Policy Lookup Priority
guard loads the first valid guard-policy.yaml found in the following order:
  1. $GUARD_POLICY_PATH
  2. ./guard-policy.yaml (current working directory)
  3. <workspace>/.agents/guard-policy.yaml
  4. ~/.config/guard/guard-policy.yaml
  5. Built-in fallback rules

## 2. Top-Level Schema
- version : Policy schema version (e.g. "1.0")
- groups  : (Optional) Reusable named pattern groups (map[string][]string), referenced via "@<group_name>"
- rules   : List of guardrail evaluation rules
- handoff : (Optional) Handoff approval & template settings
    * default_approval            : "manual" | "auto"
    * auto_approve_rules          : List of { from, to, type } match rules
    * require_manual_if_scope_lock: bool
    * template_dir                : Custom handoff template directory (see 'guard doc --templates')

## 3. Rule Schema & Pattern Syntax
- name            : Unique rule identifier (string)
- mode            : "DEV" | "PLAN" | "TEST" | "<CUSTOM_MODE>" | "" (empty matches all modes except ALL/QA; custom modes defined here work with 'guard <mode>')
- type            : "read" (blocks read_file & shell readers) | "write" (blocks write_file, edit_file, >, >>, tee, sed -i) | "command" (blocks matching shell commands & subshell wrappers, alias: "exec")
- patterns        : List of file path, command, or "@<group_name>" patterns to block
    * Path normalization : guard hook automatically normalizes absolute paths, symlinks, not-yet-created files, and shell command path arguments relative to the workspace root. Write path patterns relative to the workspace root.
    * Suffix match       : "*_test.go", "*.spec.ts", "*.env"
    * Single-dir glob    : "*.ts", "src/internal/telemetry/*.go" ('*' does NOT cross '/')
    * Multi-dir wildcard : "**/tests/**", "**/testutil/**", "src/internal/**" ('**' matches recursively)
    * Command match      : "go test*", "make test*", "pytest" (for type: "command"; plain prefix or '*'/'?' wildcard)
    * Pattern group ref  : "@test_files", "@contracts" (expanded from top-level 'groups')
- exclude_patterns: (Optional) Patterns or "@<group_name>" refs exempted even when matched by patterns (e.g. "go test -list*", "@contracts")
- message         : Violation message returned to the agent on deny

## 4. Pattern Groups (groups & @group_name)
- Group names must match '^[a-zA-Z0-9_-]+$' (no '/', '*', '?', or spaces).
- Entries in 'patterns' or 'exclude_patterns' are treated as group references ONLY when they strictly match '^@[a-zA-Z0-9_-]+$'.
- Literal paths starting with '@' that contain '/' or wildcards (e.g. "@scope/pkg/**", "@types/**") are preserved as literal path patterns.
- Multi-level nested group references are supported and deduplicated in declaration order.
- Unknown group references, invalid group names, or cyclic references fail policy loading and are reported by 'guard status' (exit code 1) and 'guard doctor'.

## 5. Sample guard-policy.yaml (Few-Shot Template)
` + "```yaml" + `
version: "1.0"

groups:
  test_files:
    - "*_test.go"
    - "*.test.ts"
    - "*.spec.ts"
    - "**/tests/**"
    - "**/testutil/**"
  contracts:
    - "**/model.go"
    - "**/contract.go"
    - "**/contract/**"

rules:
  # 1. DEV (Cleanroom): Block reading test files to prevent test cheating
  - name: "guard-test-files-read"
    mode: "DEV"
    type: "read"
    patterns:
      - "@test_files"
    message: "[POLICY VIOLATION] Reading test files is forbidden in DEV mode. Refer only to specifications and compile checks (go build, go vet)."

  # 1-2. DEV (Cleanroom): Block running test commands to prevent output-driven overfitting
  - name: "guard-test-command-exec"
    mode: "DEV"
    type: "command"
    patterns:
      - "go test*"
      - "make test*"
    message: "[POLICY VIOLATION] Running test commands (go test, make test) is forbidden in DEV mode. Run compile checks (go build, go vet) and hand off verification to TEST mode."

  # 2. PLAN (Design): Block modifying production source code except contracts
  - name: "guard-source-code-write"
    mode: "PLAN"
    type: "write"
    patterns:
      - "src/internal/**"
      - "src/cmd/**"
      - "src/web/**"
    exclude_patterns:
      - "@contracts"
    message: "[POLICY VIOLATION] Modifying production source code is forbidden in PLAN mode. Write documentation and contract files only."

  # 3. TEST (TDD): Block reading production code except tests and contracts
  - name: "guard-production-code-read"
    mode: "TEST"
    type: "read"
    patterns:
      - "src/internal/**"
      - "src/cmd/**"
    exclude_patterns:
      - "@test_files"
      - "@contracts"
    message: "[POLICY VIOLATION] Reading production implementation code is forbidden in TEST mode. Only contracts and test files are allowed."

  # 4. Global Secret Guard (applies to all modes except ALL/QA when mode is empty)
  - name: "guard-secrets-read"
    mode: ""
    type: "read"
    patterns:
      - "*.env"
      - "**/.env*"
      - "**/secrets/**"
    message: "[POLICY VIOLATION] Accessing sensitive configuration (.env, secrets) files is forbidden."
` + "```" + `

## 6. Quick Verification After Generating guard-policy.yaml
  # Check loaded policy, group expansion errors (exit code 1 on config error), and workspace health:
  guard status
  guard doctor

  # Simulate PreToolUse hook checks (returns {"decision":"deny",...} or {"decision":"allow"}):
  echo '{"sessionId":"verify","tool_name":"read_file","tool_args":{"Path":"pkg/foo_test.go"}}' | GUARD_SESSION_ID="" AGENT_MODE=DEV guard hook
  echo '{"sessionId":"verify","tool_name":"run_command","tool_args":{"CommandLine":"go test ./..."}}' | GUARD_SESSION_ID="" AGENT_MODE=DEV guard hook
  echo '{"sessionId":"verify","tool_name":"write_file","tool_args":{"Path":"src/internal/app.go"}}' | GUARD_SESSION_ID="" AGENT_MODE=PLAN guard hook
`

const policyDocSpecKO = `# Guard 정책 명세 및 Few-Shot 샘플 (guard-policy.yaml)

## 1. 정책 파일 탐색 우선순위 (Policy Lookup Priority)
guard는 다음 순서로 가장 먼저 발견된 유효한 guard-policy.yaml을 로드합니다:
  1. $GUARD_POLICY_PATH 환경변수
  2. ./guard-policy.yaml (현재 작업 디렉터리)
  3. <workspace>/.agents/guard-policy.yaml
  4. ~/.config/guard/guard-policy.yaml
  5. 내장 기본 정책 (Built-in fallback)

## 2. 최상위 스키마 (Top-Level Schema)
- version : 정책 스키마 버전 (예: "1.0")
- groups  : (선택) 재사용 가능한 패턴 그룹 정의 (map[string][]string), "@<group_name>"으로 참조
- rules   : 가드레일 평가 규칙 목록
- handoff : (선택) 핸드오프 승인 및 템플릿 설정
    * default_approval            : "manual" | "auto"
    * auto_approve_rules          : { from, to, type } 자동 승인 매칭 규칙 목록
    * require_manual_if_scope_lock: bool
    * template_dir                : 사용자 정의 핸드오프 템플릿 디렉터리 ('guard doc --templates' 참조)

## 3. 규칙 스키마 및 패턴 문법 (Rule Schema & Pattern Syntax)
- name            : 규칙 고유 식별자 (문자열)
- mode            : "DEV" | "PLAN" | "TEST" | "<커스텀모드>" | "" (비워두면 ALL/QA 제외 모든 모드에 적용; 여기에 정의한 커스텀 모드는 'guard <mode>'로 사용 가능)
- type            : "read" (read_file 및 셸 열람 차단) | "write" (write_file, edit_file, >, >>, tee, sed -i 차단) | "command" (일치하는 셸 명령어 및 서브셸 래퍼 실행 차단, 별칭: "exec")
- patterns        : 차단할 파일 경로, 명령어 또는 "@<group_name>" 패턴 목록
    * 경로 정규화        : guard hook은 절대 경로, 심볼릭 링크, 미생성 신규 파일, 셸 명령어 경로 인자를 워크스페이스 기준 상대 경로로 자동 정규화합니다. 경로 패턴은 워크스페이스 루트 기준 상대 경로로 작성하세요.
    * 접미사 매칭        : "*_test.go", "*.spec.ts", "*.env"
    * 단일 디렉터리 Glob : "*.ts", "src/internal/telemetry/*.go" ('*'는 '/'를 넘지 않음)
    * 다중 디렉터리 매칭 : "**/tests/**", "**/testutil/**", "src/internal/**" ('**'는 하위 디렉터리 재귀 매칭)
    * 명령어 매칭        : "go test*", "make test*", "pytest" (type: "command" 전용; 접두 명령어 또는 '*'/'?' 와일드카드)
    * 패턴 그룹 참조     : "@test_files", "@contracts" (최상위 'groups'에서 자동 전개)
- exclude_patterns: (선택) patterns에 매칭되더라도 예외로 허용할 패턴 또는 "@<group_name>" 참조 (예: "go test -list*", "@contracts")
- message         : 차단(deny) 시 에이전트에게 반환할 위반 안내 메시지

## 4. 패턴 그룹 (groups & @group_name)
- 그룹 이름은 '^[a-zA-Z0-9_-]+$'만 허용됩니다 ('/', '*', '?', 공백 불가).
- 'patterns' 및 'exclude_patterns' 항목이 '^@[a-zA-Z0-9_-]+$'에 정확히 일치할 때만 그룹 참조로 전개됩니다.
- '@'로 시작하더라도 '/' 또는 와일드카드가 포함된 리터럴 경로(예: "@scope/pkg/**", "@types/**")는 그룹 참조로 오인하지 않고 리터럴 패턴으로 유지됩니다.
- 다단계 중첩 참조를 지원하며 선언 순서를 유지한 채 중복 패턴을 자동 제거합니다.
- 미정의 그룹 참조, 잘못된 그룹명, 순환 참조 발생 시 정책 로드에 실패하며 'guard status'(종료 코드 1)와 'guard doctor'에서 오류로 보고됩니다.

## 5. guard-policy.yaml 완성형 샘플 (Few-Shot Template)
` + "```yaml" + `
version: "1.0"

groups:
  test_files:
    - "*_test.go"
    - "*.test.ts"
    - "*.spec.ts"
    - "**/tests/**"
    - "**/testutil/**"
  contracts:
    - "**/model.go"
    - "**/contract.go"
    - "**/contract/**"

rules:
  # 1. DEV (Cleanroom): 테스트 치팅 방지를 위한 테스트 파일 열람 차단
  - name: "guard-test-files-read"
    mode: "DEV"
    type: "read"
    patterns:
      - "@test_files"
    message: "[POLICY VIOLATION] DEV 모드에서는 테스트 파일 열람이 금지됩니다. 명세서와 컴파일 검증(go build, go vet)만 참조하세요."

  # 1-2. DEV (Cleanroom): 테스트 출력 기반 땜빵 코드 방지를 위한 테스트 명령어 실행 차단
  - name: "guard-test-command-exec"
    mode: "DEV"
    type: "command"
    patterns:
      - "go test*"
      - "make test*"
    message: "[POLICY VIOLATION] DEV 모드에서는 테스트 명령어(go test, make test 등)를 직접 실행할 수 없습니다. 컴파일 검증(go build, go vet)만 수행하고 검증은 TEST 모드로 핸드오프하세요."

  # 2. PLAN (Design): 설계 단계에서 계약 파일 외 프로덕션 소스 코드 임의 수정 차단
  - name: "guard-source-code-write"
    mode: "PLAN"
    type: "write"
    patterns:
      - "src/internal/**"
      - "src/cmd/**"
      - "src/web/**"
    exclude_patterns:
      - "@contracts"
    message: "[POLICY VIOLATION] PLAN 모드에서는 계약 파일 외 프로덕션 소스 코드를 수정할 수 없습니다. 문서 및 계약 파일만 작성하세요."

  # 3. TEST (TDD): 계약 및 테스트 파일 외 프로덕션 구현 코드 열람 차단
  - name: "guard-production-code-read"
    mode: "TEST"
    type: "read"
    patterns:
      - "src/internal/**"
      - "src/cmd/**"
    exclude_patterns:
      - "@test_files"
      - "@contracts"
    message: "[POLICY VIOLATION] TEST 모드에서는 프로덕션 구현 코드 열람이 금지됩니다. 계약 및 테스트 파일만 허용됩니다."

  # 4. 전역 민감 파일 보호 (mode가 비어 있으면 ALL/QA 제외 모든 모드에 적용)
  - name: "guard-secrets-read"
    mode: ""
    type: "read"
    patterns:
      - "*.env"
      - "**/.env*"
      - "**/secrets/**"
    message: "[POLICY VIOLATION] 민감 설정(.env, secrets) 파일 접근이 금지됩니다."
` + "```" + `

## 6. 정책 작성 후 즉시 검증 방법 (Quick Verification)
  # 로드된 정책 파일, 패턴 그룹 설정 오류(오류 시 exit code 1) 및 워크스페이스 진단 확인:
  guard status
  guard doctor

  # PreToolUse 훅 판정 시뮬레이션 ({"decision":"deny",...} 또는 {"decision":"allow"} 반환 확인):
  echo '{"sessionId":"verify","tool_name":"read_file","tool_args":{"Path":"pkg/foo_test.go"}}' | GUARD_SESSION_ID="" AGENT_MODE=DEV guard hook
  echo '{"sessionId":"verify","tool_name":"run_command","tool_args":{"CommandLine":"go test ./..."}}' | GUARD_SESSION_ID="" AGENT_MODE=DEV guard hook
  echo '{"sessionId":"verify","tool_name":"write_file","tool_args":{"Path":"src/internal/app.go"}}' | GUARD_SESSION_ID="" AGENT_MODE=PLAN guard hook
`
