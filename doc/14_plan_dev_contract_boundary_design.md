# [14_plan_dev_contract_boundary_design.md] PLAN-DEV 계약 경계 통제 및 우회 구현 방지 설계서

> **상태**: Draft (파일럿 적용 대상: Handoff v2 개발)  
> **관련 문서**: [13_handoff_v2_ticket_design.md](./13_handoff_v2_ticket_design.md), [01_custom_mode_contract.md](./contract/01_custom_mode_contract.md)

---

## 1. 목적 및 배경

### 1.1 2단계 Contract-First 개발 모델
멀티 에이전트 협업에서 아키텍처 일관성을 유지하고 리뷰 비용을 낮추기 위해 개발 단계를 명확히 2단계로 분리합니다.

| 단계 | 담당 모드 | 핵심 책임 | 금지 사항 |
| :--- | :--- | :--- | :--- |
| **1단계: 계약 확정** | `PLAN` | 아키텍처 설계, DTO(`struct`), `interface`, 공개 함수 시그니처, 컴파일 검증 파일 확정 | **비즈니스 구현 로직 작성 금지** |
| **2단계: 구현 수행** | `DEV` | `PLAN`이 확정한 계약 파일(Read-Only)을 준수하여 별도 구현 파일 작성 및 단위 테스트 통과 | **계약 파일 수정, 시그니처 변조, 중복 `struct` 우회 구현 금지** |

### 1.2 해결하려는 핵심 문제: 에이전트의 우회 구현 (Shadow Struct 증식)
LLM 에이전트는 **"현재 턴에서 어떻게든 태스크를 끝내려는 편향(Task-Completion Bias)"**을 가집니다.
- 계약 파일(`model.go` 등) 수정이 가드레일에 의해 차단되었을 때, 에이전트는 사람이나 `PLAN`에 질의하는 대신 **토큰을 소모하며 온갖 우회로를 탐색**합니다.
- 우회로를 찾으면 기존 계약 `struct` 대신 **`HandoffItemEx` 같은 유사/중복 `struct`를 구현 파일에 새로 만들어 버려** 동일한 역할의 구조체가 2개 공존하게 되고, 결국 설계 경계와 역할이 무너집니다.

본 문서는 **파일 분리 + 컴파일 타임 검증 + Go AST 감사 + 에스컬레이션 탈출구**를 결합해 이 문제를 구조적으로 차단하는 규격을 정의하며, 이번 **Handoff v2 개발**을 파일럿으로 삼아 실효성을 검증합니다.

---

## 2. 파일 소유권 및 경계 분리 규격 (Go 패키지 기준)

### 2.1 "스텁 채우기"가 아닌 "계약 파일 / 구현 파일 물리적 분리"
`PLAN`이 빈 스텁 함수(`panic("todo")`)를 만들고 `DEV`가 같은 파일을 열어 채우게 하면, `DEV`에게 해당 파일의 쓰기 권한을 주어야 하므로 **시그니처 변조를 파일 권한으로 막을 수 없습니다.**

따라서 계약과 구현을 **물리적으로 다른 파일**로 분리합니다.

| 파일 유형 | 소유(Writable) | `DEV` 권한 | 포함 내용 |
| :--- | :--- | :---: | :--- |
| **계약 파일** (`model.go`, `contract.go`) | `PLAN` | **Read-Only** | DTO `struct`, 상수, Sentinel 에러, `interface` 정의 (구현 바디 0줄) |
| **시그니처 잠금 테스트** (`contract_check_test.go`) | `PLAN` | **Read-Only** | 인터페이스 구현 단언 및 패키지 함수 시그니처 컴파일 검증 |
| **구현 파일** (`sqlite_store.go`, `board_writer.go` 등) | `DEV` | **Writable** | `interface` 구현체(`unexported` struct 권장) 및 내부 구현 로직 |
| **블랙박스 테스트** (`*_blackbox_test.go`) | `TEST` | **Read-Only** | 계약 기반 E2E/블랙박스 검증 테스트 (`DEV`와 병렬 작성 가능) |

### 2.2 컴파일러 기반 시그니처 잠금 패턴
`PLAN`이 `contract_check_test.go`(Read-Only)에 아래 타입 단언을 고정해 두면, `DEV`가 메서드나 패키지 함수 시그니처를 단 한 글자라도 어길 때 **`go test` 컴파일 단계에서 즉시 실패**합니다.

```go
// internal/hub/handoff/contract_check_test.go (PLAN 소유, DEV 수정 금지)
package handoff

var (
	// 1. 생성자 및 인터페이스 반환 계약 검증 (구현체 struct는 unexported로 은닉)
	_ func(string) (Store, error)       = NewSQLiteStore
	_ func(string) (BoardWriter, error) = NewMarkdownBoardWriter

	// 2. 패키지 레벨 자유 함수 시그니처 검증
	_ func(HandoffStatus, HandoffStatus) error = ValidateStatusTransition
	_ func(HandoffItem, bool) (string, error)  = FormatEnvelope
)
```

### 2.3 인터페이스 기반 계약 구현 방안 (AI 시대 계약 래핑 원칙)

일반적인 인간 중심 Go 코드베이스에서는 구현체가 1개뿐인 생산자 측 `interface`를 지양하지만, **AI 에이전트 기반 PLAN-DEV 계약 통제 환경**에서는 패키지 최상위 경계에 한해 `interface` 기반 계약 래핑을 의도적으로 채택합니다.

| 적용 대상 | 채택 방식 | 근거 |
| :--- | :--- | :--- |
| **패키지 최상위 경계 컴포넌트**<br>(`Store`, `BoardWriter`, `Coordinator`, `Watcher`) | **`interface` 계약 (`contract.go`) + `unexported` 구현체** | • 메서드 시그니처에 **매개변수 이름(`id`, `actor` 등)과 주석**이 보존되어 AI 오구현 방지<br>• 구현 파일 내 `var _ Coordinator = (*coordinator)(nil)`로 **`go build` 시점 즉시 검증**<br>• 구현체를 소문자(`unexported`)로 숨기고 생성자가 인터페이스를 반환하므로 **`DEV` 구현 파일의 Exported `struct`를 0개로 유지** (`guard audit --contract`와 100% 정합)<br>• `tui`/`hook`/`cmd` 계층에서 즉시 Mock/Fake 주입 가능 |
| **상태 없는 순수 함수**<br>(`ValidateStatusTransition`, `FormatEnvelope` 등) | **`contract_check_test.go` 함수 타입 단언** | 억지 인터페이스 래핑 없이 `var _ func(...) = FuncName`으로 시그니처만 경량 잠금 |
| **패키지 내부 헬퍼** | **구체 타입/함수 자유 구현 (`unexported`)** | 내부 구현 자율성 보장, 불필요한 인터페이스 오염 방지 |

```go
// contract.go (PLAN 소유 / DEV Read-Only)
type Coordinator interface {
	Send(ctx context.Context, req SendRequest) (HandoffItem, error)
	Approve(ctx context.Context, id, actor string) (ApproveResult, error)
}

// coordinator.go (DEV 소유 / Writable)
type coordinator struct { /* unexported 구현체 */ }

var _ Coordinator = (*coordinator)(nil) // go build 시점 계약 검증

func NewCoordinator(...) (Coordinator, error) {
	return &coordinator{}, nil
}
```

### 2.4 Handoff v2 (`internal/hub/handoff`) 파일 분리 예시

```text
internal/hub/handoff/
├── model.go                 # [PLAN 소유 / DEV Read-Only] DTO, HandoffStatus, HandoffDetails, HandoffResolution
├── contract.go              # [PLAN 소유 / DEV Read-Only] Store, BoardWriter, Coordinator 인터페이스 & 생성자 시그니처
├── contract_check_test.go   # [PLAN 소유 / DEV Read-Only] 컴파일 타임 인터페이스·함수 시그니처 잠금
├── sqlite_store.go          # [DEV 소유] SQLite WAL 기반 Store 구현
├── board_writer.go          # [DEV 소유] Append-Only Markdown 보드 구현
├── coordinator.go           # [DEV 소유] Single Writer 상태 전이·Lock·보드 동기화 구현
├── envelope.go              # [DEV 소유] Markdown Envelope v2 렌더링 구현
└── v2_blackbox_test.go      # [TEST 소유] 계약 기반 블랙박스 테스트
```

---

## 3. 경계 침범 및 우회 구현 4계층 방어 전략

파일 잠금만으로는 `DEV`가 구현 파일 내부에 중복 `struct`를 몰래 선언하는 우회를 막을 수 없습니다. 다음 **4계층 방어선**을 함께 적용합니다.

### 방어선 1: `PreToolUse` 차단 시 "즉시 중단 + `ask` 탈출구" 강제 지시
- 단순히 `"수정 불가"`만 반환하면 에이전트가 우회로를 탐색하며 토큰을 낭비합니다.
- 계약 파일 쓰기 차단(`deny`) 메시지와 `.agents/rules/guard-workflow.md`에 **명시적 종료/질의 규칙**을 주입합니다:

```text
[CONTRACT LOCK] '<path>'는 PLAN 소유 계약 파일이므로 DEV 모드에서 수정할 수 없습니다.
- 유사 struct·래퍼를 구현 파일에 새로 만들어 우회하지 마세요.
- 계약에 필드·메서드·기능이 부족하다면 즉시 구현을 중단하고 아래 명령으로 PLAN에 변경을 요청하세요:
  guard handoff ask <active-ticket-id> --to plan -m "<부족한 계약 항목 및 사유>"
```

### 방어선 2: Go AST 기반 계약 감사 (`guard audit --contract`)
Go 표준 라이브러리(`go/parser`, `go/ast`)는 외부 의존성 없이 파일당 1ms 미만으로 `struct`/`interface`/`func` 선언을 정확히 분석합니다.

- **규칙 A (공개 API 신설 차단 — Exported Freeze)**:
  - `DEV`가 작성·수정한 구현 파일에 계약 파일(`model.go`, `contract.go`)에 없는 **새로운 대문자(Exported) `type` / `struct` / `interface` / `func`**가 선언되면 즉시 `FAIL` 처리합니다.
  - *(예외)* `PLAN`이 `contract_check_test.go`에 명시한 구현체 생성자/타입(`NewSQLiteStore`, `SQLiteStore` 등)만 허용합니다.
- **규칙 B (그림자 DTO 탐지 — Shadow Struct Detection)**:
  - 구현 파일에 선언된 소문자(`unexported`) `struct`라도 다음 조건에 해당하면 *"그림자 DTO 생성 의심"*으로 차단/경고합니다:
    1. `json:"..."` / `yaml:"..."` 직렬화 태그를 가진 `struct` (계약 DTO 복제 징후)
    2. 메서드가 0개이면서 계약 `struct`와 필드명이 과반수 중복되는 순수 데이터 `struct`
  - *(허용)* 인터페이스를 구현하는 상태/의존성 보유 구현체 `struct`(예: `type sqliteStore struct { db *sql.DB }`) 및 내부 전용 보조 구조체.
- **적용 시점**:
  - **사전 차단 (`PreToolUse`)**: `write_file` 호출 시 신규 파일 내용에 규칙 A 위반이 있으면 쓰기 직전 `deny`.
  - **사후 게이트 (`guard audit --contract` / `handoff resolve`·`reply` 직전)**: 변경된 전체 구현 파일을 AST 스캔하여 위반 시 티켓 완료를 거부.

### 방어선 3: 위반 횟수 기반 Circuit Breaker (토큰 낭비 차단)
- `Session.ViolationCount`를 활용해 동일 세션에서 **계약 파일 수정 차단 또는 AST 감사 실패가 연속 2~3회** 발생하면:
  1. `guard`가 해당 세션의 이후 툴 호출을 **일시 차단(Circuit Open)**합니다.
  2. `guard top`에 `[CIRCUIT OPEN: 계약 경계 반복 위반]` 알림을 띄워, 에이전트가 우회로를 찾느라 토큰을 태우기 전에 사용자/PLAN이 개입할 수 있게 합니다.

### 방어선 4: 경량 `REVIEW` Diff 게이트
- AST 규칙을 교묘히 피한 소문자(`unexported`) 중복 역할·우회 래퍼는 `TEST` 전 단계 또는 병행 `REVIEW` 모드에서 `git diff` 기반으로 *"계약 외 중복 모델/우회 로직 여부"*만 짧게 검수합니다.

---

## 4. 변경 통제 루프 (Change Control Loop: `DEV → PLAN → DEV`)

`DEV`가 구현 중 계약의 부족함(누락 필드, 타입 불일치, 라이브러리 제약 등)을 실제로 발견했을 때의 정상 처리 흐름입니다.

```mermaid
sequenceDiagram
    participant PLAN as PLAN 세션 (계약 소유)
    participant Hub as Guard Hub (State DB + Board)
    participant Top as guard top (사용자)
    participant DEV as DEV 세션 (구현 전용)

    Note over DEV: 1. 구현 중 계약(model.go)에 필드 누락 발견
    DEV->>Hub: 2. (만약 model.go 수정 시도 시) PreToolUse [CONTRACT LOCK] 차단 + ask 유도
    DEV->>Hub: 3. guard handoff ask <T-1> --to plan -m "WaitingForID 필드 추가 필요"
    Note over Hub: T-1 자동 전이: in_progress -> waiting_response<br/>T-2 생성 (review) & Board에 질의 Append
    Top->>Hub: 4. 승인 [Enter] -> PLAN 전달
    PLAN->>PLAN: 5. 타당성 검토 후 model.go(계약) 업데이트 + go test 컴파일 확인
    PLAN->>Hub: 6. guard handoff reply <T-2> --outcome answered -m "model.go에 필드 반영 완료"
    Note over Hub: T-2 resolved & Board에 결정 Append<br/>T-1 자동 복귀: waiting_response -> delivered
    Hub-->>DEV: 7. 훅/watch로 회신 전달 -> DEV 구현 재개
    DEV->>Hub: 8. guard audit --contract 통과 후 guard handoff resolve <T-1>
```

### `guard-policy.yaml` 경계 정책 예시

```yaml
rules:
  - mode: PLAN
    allow_write:
      - "doc/**"
      - "**/model.go"
      - "**/contract.go"
      - "**/contract_check_test.go"
    deny_write:
      - "**/*.go" # 계약 파일 외 구현 Go 파일 작성 금지

  - mode: DEV
    deny_write:
      - "**/model.go"
      - "**/contract.go"
      - "**/contract_check_test.go"
      - "**/*_blackbox_test.go"
    allow_write:
      - "internal/**/*.go"
      - "cmd/**/*.go"

  - mode: TEST
    allow_write:
      - "doc/test/**"
      - "test/**"
      - "**/*_blackbox_test.go"
```

> 참고: `PLAN` 규칙에서 `allow_write`가 `deny_write`보다 우선 평가되는지(또는 구체적 제외 패턴 사용)는 현재 `internal/core/evaluator.go`의 평가 우선순위에 맞춰 적용합니다.

---

## 5. Handoff v2 파일럿 검증 시나리오 (실효성 테스트 체크리스트)

이번 Handoff v2 개발을 본 경계 모델에 따라 진행하면서 아래 5가지 항목이 의도대로 작동하는지 검증합니다.

| # | 검증 항목 | 기대 동작 | 통과 기준 |
| :-: | :--- | :--- | :--- |
| **1** | **PLAN 구현 방지** | `PLAN` 세션이 `sqlite_store.go` 등 구현 파일을 작성하려 시도 | `guard hook`이 쓰기 차단 (`deny`) |
| **2** | **DEV 계약 수정 차단 + 탈출구** | `DEV` 세션이 `model.go` 또는 `contract.go` 수정 시도 | `[CONTRACT LOCK]` 차단 + `handoff ask --to plan` 안내 출력 |
| **3** | **시그니처 변조 컴파일 차단** | `DEV`가 구현 파일에서 메서드/함수 시그니처를 임의 변경 | Read-Only `contract_check_test.go`에서 `go test` 컴파일 실패 |
| **4** | **Shadow Struct 우회 차단** | `DEV`가 구현 파일에 신규 Exported `struct` 또는 `json:` 태그 달린 중복 `struct` 추가 | `guard audit --contract`(Go AST 검사)에서 즉시 탐지·차단 |
| **5** | **정상 변경 통제 루프** | `DEV`가 `handoff ask --to plan` 실행 → `PLAN` 계약 수정 & `reply` → `DEV` 재개 | `T-1`이 `waiting_response` → `delivered`로 자동 복귀하고 공유 보드에 이력 누적 |
