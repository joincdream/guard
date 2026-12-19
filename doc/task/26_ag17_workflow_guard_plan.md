# AG-17: 결정적 워크플로우 가드(Workflow Guard) 관리 체계 설계 및 구현 계획 (Final v2.2)

- **Jira 이슈**: `AG-17` — `[Guard] 선언형 경량 워크플로우 가드(Workflow Guard) — 허용 전이·필수 관문·최종 마감 경로 코드 강제`
- **연계 이슈**: `AG-16` (모드별 시맨틱 레이어), `AG-18` (로컬 상주 서버 `guardd` 데몬 아키텍처 전환)
- **작성일**: 2026-12-19
- **작성 모드**: `PLAN`
- **상태**: **Stage 1 최종 승인 완료**(`APPROVED`, `hnd-20261219-53d6c065`) → Stage 1 커밋 체크포인트 확인 및 Stage 2(`guard-web`) 착수 대기

---

## 1. 확정된 의사결정 (Approved Decisions)

| 항목 | 확정 내용 |
| :--- | :--- |
| **1. 실행 단위** | **A안 (`AG-17` 1개 티켓 내 2단계 체크포인트)**: **Stage 1**(DB Control Plane · 엔진 · 프롬프트 주입 · `guard workflow` CLI) `DEV→TEST→REVIEW` 완료·커밋 → **Stage 2**(`guard-web` REST API · 시각적 관리 UI · 상시 가시성) `DEV→TEST→REVIEW` 완료·커밋 → `AG-17` 최종 마감. |
| **2. `standard-4mode` `TEST → PLAN`** | **차단 (`REVIEW` 경유 강제)**: `TEST`의 허용 전이는 `review`(`review\|verify`)와 `dev`(`fix\|review`)로 제한한다. Blocker/계약 에스컬레이션은 `--to human --escalate` 또는 `DEV`/`REVIEW` 경유로 처리하며, 운영자는 `guard-web` 매트릭스에서 언제든 커스터마이징 가능. |
| **3. 본 저장소 초기 활성화** | Stage 1 완료 시 본 저장소에 `standard-4mode` 프리셋을 DB에 적용하고 `guard-policy.yaml`에도 Export 베이스라인을 반영(Dogfooding). |
| **4. 최종 보고 vs 에스컬레이션** | 기존 `HandoffType`(`task\|verify\|fix\|review\|reply`)·`handoff_tickets` DDL 변경 없이 `--escalate` 플래그(`HandoffDetails.Escalation = true`)로 명시 구분. |
| **5. `AG-18` 데몬 대비 경계** | 현재 실행은 로컬 SQLite(`.guard/state.db`) 직접 접근을 유지하되, `WorkflowStore` / `WorkflowClient` 포트 인터페이스와 REST API 스키마를 1:1 정합시켜 향후 `AG-18` 서버화 시 구현체 1곳만 교체 가능하도록 설계(`Daemon-Ready`). |
| **6. 사전 설계 리뷰 보완 (v2.2)** | ① `WorkflowGateRule.WhenParticipated` 추가(`test-verify`는 `dev` 참여 스레드에만 적용 → 비코드 스레드 교착 해소), ② `standard-4mode` `invalidated_by_types: ["fix", "task"]` 확대 및 `REVIEW` 반려=`--type fix` / 최종 승인=`--type review` 일원화(`guard-review.md` 동기화), ③ DB↔YAML 드리프트 감지(`YAMLDrift`) 상시 경고(YAML 자동 덮어쓰기 제외), ④ `recent_deny_count` 최근 24시간 창 적용, ⑤ `MessageCard` `[ESCALATION]` 배지 + 기존 500ms SSE 스냅샷 다이제스트 연동. |

---

## 2. 배경 및 설계 철학

### 2.1 해결하려는 문제
1. **HOTL 자율 라우팅 이탈 (`AG-11` 실전 관찰)**:
   - `REVIEW`가 최종 승인 후 `PLAN`을 건너뛰고 직접 `--to human`으로 종료 보고.
   - `REVIEW → TEST → DEV → PLAN` 같은 불필요 릴레이 홉으로 토큰·`MaxAutoHops` 소모.
   - `TEST` 검증 통과 및 `REVIEW` 승인 이력이 없거나, `fix` 재작업 이후 재검증을 거치지 않은 상태에서도 최종 보고 발행 가능.
2. **단순 YAML 설정의 관리 한계 (기억 의존 제거)**:
   - 파일에만 규칙을 두면 운영자가 *"설정을 켰던가? 어떻게 했지?"*를 기억에 의존해 YAML 파일을 열어봐야 하며, 변경 이력·롤백·드라이런 검증·차단 감사가 불가능하다.

### 2.2 핵심 아키텍처 원칙 — "LLM은 비결정적이어도 관리 체계는 결정적으로"
`.guard/state.db`(SQLite WAL)에 저장된 **단일 규칙 정본(Single Source of Truth)** 1개가 다음 3가지를 동시에 구동하여 설정·문서·코드·프롬프트 간 Drift를 0%로 만든다.

1. **사전 유도 (Soft Guidance)**: 활성 규칙을 Envelope(`<workflow_guard>`) 및 PTY Wakeup(`[WORKFLOW]`) 프롬프트에 자동 주입.
2. **실행 강제 (Hard Guard)**: `guard handoff send` 실행 시 `Handoff Coordinator`가 동일 정본으로 전이·종료 권한·관문을 결정적 차단하고 `workflow_audit_logs`에 기록(`guard-web` 미실행 시에도 100% 동작).
3. **관리·가시성 (`guard-web` & `guard workflow` CLI)**: 상단 배지, 스레드 실시간 관문 진행 바, 전이 매트릭스 편집기, 드라이런 시뮬레이터, 불변 버전/1클릭 롤백, 차단 감사 로그, YAML 양방향 동기화.

```mermaid
flowchart LR
    subgraph ControlPlane["결정적 관리 체계 (Single Source of Truth)"]
        DB[(".guard/state.db<br/>workflow_config<br/>workflow_revisions<br/>workflow_audit_logs")]
        YAML["guard-policy.yaml<br/>(Seed / GitOps Export)"]
        PRESET["Built-in Presets<br/>off / standard-4mode / strict-4mode"]
        YAML -. "Seed / Import / Export" .-> DB
        PRESET -. "1-Click Apply" .-> DB
    end

    subgraph Ports["Daemon-Ready Port 경계 (AG-18 대비)"]
        CLIENT["WorkflowClient / WorkflowStore<br/>(현재: Local SQLite | 미래: AG-18 Remote RPC)"]
    end

    subgraph ManagementTools["관리 도구 (기억 의존 제거)"]
        WEB["guard-web<br/>상단 배지 · 스레드 관문 바<br/>전이 매트릭스 · 시뮬레이터<br/>이력 롤백 · 차단 감사 로그"]
        CLI["guard workflow CLI<br/>status · preset · check · gates<br/>history · rollback · audit<br/>import · export"]
    end

    subgraph Runtime["런타임 강제 & 프롬프트 동기화"]
        COORD["Handoff Coordinator<br/>Send() 결정적 차단 + 감사 기록"]
        TMPL["TemplateRenderer<br/>Envelope & Wakeup 자동 주입"]
    end

    DB <--> CLIENT
    CLIENT <--> WEB
    CLIENT <--> CLI
    CLIENT --> COORD
    CLIENT --> TMPL
    COORD -- "Deny / Escalate / FinalReport 감사 기록" --> CLIENT
```

---

## 3. 정책 해석 규칙 및 내장 프리셋 명세

### 3.1 정책 해석 우선순위 (Source Precedence)
`ResolveEffectiveWorkflowPolicy(ctx, wfStore, workspaceRoot)`:
1. **SQLite DB 활성 행 존재 시 (`workflow_config` row present)**:
   - DB 정책을 최우선 적용 (`Source: "db"`, `Version: rec.Version`, `PresetID: rec.PresetID`).
   - **중요 불변식**: 운영자가 DB에서 `preset_id="off"`(빈 정책)를 명시 저장한 경우, YAML 베이스라인으로 폴백하지 않고 **명시적 비활성(`Source: "db"`, `PresetID: "off"`)**으로 동작한다.
2. **DB 행 미존재 시 (`nil`)**:
   - `guard-policy.yaml` 후보 경로(`GUARD_POLICY_PATH` → `<ws>/guard-policy.yaml` → `<ws>/.agents/guard-policy.yaml` → `~/.config/guard/guard-policy.yaml`)에서 최상위 `workflow:` 로드 (`Source: "yaml"`, `Version: 0`).
   - 정책 파일이 존재하지만 YAML 파싱 또는 규칙 검증에 실패하면 **Fail-Closed 에러** 반환.
3. **둘 다 미정의 시**:
   - 빈 정책 반환 (`Source: "none"`, `Version: 0`) → **100% 하위 호환(no-op)**.
4. **DB ↔ YAML 침묵 드리프트 방지 (`YAMLDrift`)**:
   - `Source == "db"`이고 `guard-policy.yaml`에 `workflow:` 베이스라인이 존재하는 경우, 정규화된 DB 정책과 YAML 베이스라인을 비교(`WorkflowPoliciesEqual`)하여 차이가 있으면 **`YAMLDrift = true`**를 반환한다.
   - `guard workflow status`, `guard-web` 상단 배지, `WorkflowGuardPane`에 **"guard-policy.yaml과 DB 정책 차이 있음"** 경고를 상시 표시하고 `[YAML 불러오기]` / `[YAML 내보내기]`로 즉시 동기화할 수 있게 한다.
   - *(Git working tree 오염 방지를 위해 UI 저장 시 `guard-policy.yaml`을 자동 덮어쓰지는 않는다.)*

> **HOTL 오버라이드 격리**: `Workflow Guard`는 `AG-11`의 `.guard/trust-override.json`과 완전히 분리되어, `guard-web`에서 HOTL(자동 승인)을 켜더라도 절대 약화·우회되지 않는다.

### 3.2 내장 프리셋 카탈로그 (`BuiltinWorkflowPresets()`)

#### 1) `off`
- 빈 `WorkflowPolicy{}` (전이·관문 제한 없음, 자유 라우팅).

#### 2) `standard-4mode` (권장 기본 — 확정안 반영)
```yaml
workflow:
  strict_transitions: false
  allowed_transitions:
    - from: "plan"
      to: ["dev", "test", "review", "human"]
    - from: "dev"
      to: ["test"]
      types: ["verify", "reply"]
    - from: "dev"
      to: ["plan", "review"]
      types: ["review", "reply"]
    - from: "test"
      to: ["review"]
      types: ["review", "verify"]
      hint: "TEST 검증 통과 시 --to review --type review 로 REVIEW 모드에 넘기십시오."
    - from: "test"
      to: ["dev"]
      types: ["fix", "review"]
    - from: "review"
      to: ["plan"]
      types: ["review", "reply", "fix"]
      hint: "REVIEW 최종 승인 시 --to plan --type review, 보완/수정 요청 시 --type fix, 단순 질의 시 --type reply 를 사용하십시오."
    - from: "review"
      to: ["dev", "test"]
      types: ["fix", "review"]
  final_report:
    allowed_from: ["plan"]
    allow_escalation_from: ["*"]
    required_gates:
      - name: "test-verify"
        from: "test"
        to: "review"
        types: ["review", "verify"]
        when_participated: ["dev"]
        invalidated_by_types: ["fix", "task"]
        hint: "DEV 구현이 포함된 스레드에서는 TEST 검증 통과(test -> review) 이력이 필요합니다."
      - name: "review-approve"
        from: "review"
        to: "plan"
        types: ["review"]
        invalidated_by_types: ["fix", "task"]
        hint: "REVIEW 최종 승인(review -> plan --type review) 이력이 필요합니다."
```
- `TEST → PLAN`: **차단** (`allowed_transitions`에 미포함 → `REVIEW` 경유 강제).
- **비코드·기획 전용 스레드 (`PLAN → REVIEW → PLAN → human`)**: `dev`가 참여하지 않았으므로 `test-verify`는 `Applicable: false`(미적용)로 처리되어 `review-approve` 통과만으로 정상 마감 가능(교착 해소).
- **구현 스레드 (`PLAN → DEV → ...`)**: `dev`가 참여(`sent` 티켓의 `from` 또는 `to`가 `dev`)했으므로 `test-verify` + `review-approve` 모두 필수.
- **멀티 스테이지 (`Stage 1 → Stage 2` 동일 스레드)**: `invalidated_by_types: ["fix", "task"]`로 Stage 2 `PLAN → DEV --type task` 발행 시 이전 Stage 관문이 자동 무효화되어 재검증 강제.
- **`REVIEW` 승인 vs 반려 분리 (`.agents/rules/guard-review.md` 동기화)**:
  - `APPROVED` (최종 승인) → `--to plan --type review` (`review-approve` 관문 충족)
  - `CHANGES_REQUESTED` (결함·설계 보완 요청) → `--to <dev|plan|test> --type fix` (관문 미충족 + 기존 관문 자동 무효화)
  - `DECISION_NEEDED` (운영자 판단 필요) → `--to human --type review --escalate` (또는 단순 질의 시 `--to plan --type reply`, 관문 미충족)
- `REVIEW → human` (비-에스컬레이션): **차단** (`allowed_from: ["plan"]` + `allowed_transitions` 미포함).
- `REVIEW → TEST` (`reply`/`task` 릴레이): **차단** (`fix`/`review`만 허용).
- `DEV ↔ PLAN`, `TEST/REVIEW → DEV (fix)`, `REVIEW → TEST (fix)`: **자유 허용**.
- 전 모드 `--to human --escalate`: **허용** (`pending_approval` 고정 + `[ESCALATION]` 표기 + 감사 로그 기록).

#### 3) `strict-4mode`
- `standard-4mode`와 동일한 전이·최종 보고 규칙에 다음 2가지 강화 적용:
  - `strict_transitions: true` (명시되지 않은 발신 모드도 차단)
  - `required_gates[*].when_participated` 제거(스레드 성격과 무관하게 모든 최종 보고에 `test-verify` + `review-approve` 무조건 강제)

---

## 4. SQLite 스키마 설계 (`.guard/state.db`)

기존 `internal/hub/handoff/sqlite_store.go`의 `sqliteSchema` 초기화에 `CREATE TABLE IF NOT EXISTS`로 추가한다(기존 DB 무중단 호환, 기존 테이블 DDL 변경 없음).

```sql
CREATE TABLE IF NOT EXISTS workflow_config (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    preset_id   TEXT NOT NULL DEFAULT 'custom',
    version     INTEGER NOT NULL DEFAULT 1,
    policy_json TEXT NOT NULL,
    updated_by  TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    updated_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS workflow_revisions (
    version     INTEGER PRIMARY KEY,
    preset_id   TEXT NOT NULL,
    policy_json TEXT NOT NULL,
    actor       TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    created_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS workflow_audit_logs (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    thread_id      TEXT NOT NULL DEFAULT '',
    from_mode      TEXT NOT NULL DEFAULT '',
    to_mode        TEXT NOT NULL DEFAULT '',
    handoff_type   TEXT NOT NULL DEFAULT '',
    escalate       INTEGER NOT NULL DEFAULT 0,
    decision       TEXT NOT NULL,
    violation_code TEXT NOT NULL DEFAULT '',
    reason         TEXT NOT NULL DEFAULT '',
    policy_version INTEGER NOT NULL DEFAULT 0,
    policy_source  TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_wf_audit_created  ON workflow_audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_wf_audit_decision ON workflow_audit_logs(decision, created_at DESC);
```

### 트랜잭션 및 불변 이력 규칙
- `SaveWorkflowConfig`: 단일 트랜잭션 내에서 `SELECT COALESCE(MAX(version), 0) + 1 FROM workflow_revisions`로 단조 증가 버전을 발급하고 `workflow_config` UPSERT + `workflow_revisions` INSERT를 원자적으로 수행한다.
- `RollbackWorkflowConfig(targetVersion)`: `workflow_revisions`에서 `targetVersion`을 조회(미존재 시 `ErrNotFound`), `ValidateWorkflowPolicy` 검증 후 과거 이력을 삭제하지 않고 **새 버전 `v(N+1)`**을 추가한다(`note`가 비어 있으면 `"rollback to v<targetVersion>"`).
- `ClearWorkflowConfig`: `DELETE FROM workflow_config WHERE id = 1`만 수행하여 DB 활성 오버라이드를 해제(YAML 베이스라인 복귀)하되, `workflow_revisions`와 `workflow_audit_logs`는 영구 보존한다.
- **Read-Only Vault 보호 (`AG-7`)**: `guard-web`에서 `.guard/state.db`가 아직 없는 새 Vault를 조회(`GET /api/workflow`, `GET /api/workflow/revisions`, `GET /api/workflow/audit`)할 때는 SQLite 파일을 생성하지 않고 YAML 베이스라인 / 빈 목록을 반환한다. 쓰기 작업(`PUT`, `POST /preset`, `POST /import`) 시점에만 DB를 연다.

---

## 5. Stage 1 상세 설계 — Control Plane Core · DB · Enforcement · CLI

### 5.1 PLAN 소유 계약 (`internal/hub/handoff/model.go`, `contract.go`)

#### 1) `internal/hub/handoff/model.go`
- Sentinel 에러 추가: `ErrWorkflowViolation = errors.New("workflow guard violation")`
- 위반 코드 상수 추가:
  ```go
  const (
      ViolationNone                 = ""
      ViolationInvalidEscalate      = "invalid_escalate_target"
      ViolationEscalationForbidden  = "escalation_forbidden"
      ViolationFinalReportForbidden = "final_report_forbidden"
      ViolationTransitionDenied     = "transition_denied"
      ViolationMissingRequiredGates = "missing_required_gates"
      ViolationUnresolvedTargetMode = "unresolved_target_mode"
      ViolationSenderModeRequired   = "sender_mode_required"
      ViolationPolicyError          = "policy_error"
  )
  ```
- `HandoffDetails`: `Escalation bool` (`json:"escalation,omitempty"`) 추가.
- `SendRequest`: `Escalate bool` 추가.
- `EnvelopeTemplateData`: `ToMode string`, `Workflow WorkflowPromptContext` 추가.
- `WakeupTemplateData`: `Workflow WorkflowPromptContext` 추가.
- 도메인 모델 추가:
  - `WorkflowTransitionRule`, `WorkflowGateRule` (`WhenParticipated []string` 포함), `WorkflowFinalReportPolicy`, `WorkflowPolicy`
  - `WorkflowPresetInfo` (`ID`, `Name`, `Description`, `Policy`)
  - `WorkflowConfigRecord`, `WorkflowRevision`, `WorkflowAuditEntry`
  - `EffectiveWorkflowPolicy` (`Source`, `Version`, `PresetID`, `Policy`, `YAMLDrift`, `UpdatedBy`, `Note`, `UpdatedAt`)
  - `GateEvaluationStatus` (`Applicable bool` 포함 — `WhenParticipated` 미충족 시 `false`), `WorkflowEvalInput`, `WorkflowEvalResult`, `WorkflowPromptContext`

#### 2) `internal/hub/handoff/contract.go` (Daemon-Ready Port 분리)
기존 `Store`, `Coordinator`, `NewCoordinator`, `NewCoordinatorWithRenderer` 시그니처는 **100% 하위 호환**을 유지하고, 독립 포트 인터페이스를 추가한다:

```go
// WorkflowStore defines the persistent storage port for Workflow Guard config, revisions, and audits.
// SQLiteStore implements both Store and WorkflowStore.
type WorkflowStore interface {
	GetWorkflowConfig(ctx context.Context) (*WorkflowConfigRecord, error)
	SaveWorkflowConfig(ctx context.Context, presetID string, wf WorkflowPolicy, actor, note string) (WorkflowConfigRecord, error)
	ClearWorkflowConfig(ctx context.Context) error
	ListWorkflowRevisions(ctx context.Context, limit int) ([]WorkflowRevision, error)
	RollbackWorkflowConfig(ctx context.Context, targetVersion int, actor, note string) (WorkflowConfigRecord, error)
	AppendWorkflowAudit(ctx context.Context, entry WorkflowAuditEntry) error
	ListWorkflowAudits(ctx context.Context, decision string, limit int) ([]WorkflowAuditEntry, error)
	CountWorkflowAuditsSince(ctx context.Context, decision string, since time.Time) (int, error)
	LatestWorkflowAuditID(ctx context.Context) (int64, error)
}

// WorkflowClient defines the high-level Control Plane port consumed by CLI and guard-web.
// Today backed by LocalWorkflowClient (SQLite + YAML); designed for drop-in replacement
// with a RemoteWorkflowClient in AG-18 (guardd daemon).
type WorkflowClient interface {
	GetEffective(ctx context.Context) (EffectiveWorkflowPolicy, error)
	GetYAMLBaseline() (WorkflowPolicy, bool, error)
	Save(ctx context.Context, presetID string, wf WorkflowPolicy, actor, note string) (WorkflowConfigRecord, error)
	ApplyPreset(ctx context.Context, presetID, actor, note string) (WorkflowConfigRecord, error)
	ResetToYAML(ctx context.Context) (EffectiveWorkflowPolicy, error)
	ImportFromYAML(ctx context.Context, actor, note string) (WorkflowConfigRecord, error)
	ExportYAML(ctx context.Context) (string, error)
	Simulate(ctx context.Context, input WorkflowEvalInput) (WorkflowEvalResult, EffectiveWorkflowPolicy, error)
	EvaluateThreadGates(ctx context.Context, rootID string) ([]GateEvaluationStatus, EffectiveWorkflowPolicy, error)
	ListRevisions(ctx context.Context, limit int) ([]WorkflowRevision, error)
	Rollback(ctx context.Context, targetVersion int, actor, note string) (WorkflowConfigRecord, error)
	ListAudits(ctx context.Context, decision string, limit int) ([]WorkflowAuditEntry, error)
	CountRecentDenies(ctx context.Context, window time.Duration) (int, error)
	LatestAuditID(ctx context.Context) (int64, error)
}
```

컴파일 타임 계약 락 추가:
```go
_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy, *WorkflowPolicy, TemplateRenderer) (Coordinator, error) = NewCoordinatorWithWorkflow
_ func(Store, WorkflowStore, string) (WorkflowClient, error)                                                                         = NewLocalWorkflowClient
_ func() []WorkflowPresetInfo                                                                                                        = BuiltinWorkflowPresets
_ func(string) (WorkflowPresetInfo, bool)                                                                                            = LookupWorkflowPreset
_ func(string) (WorkflowPolicy, bool, error)                                                                                         = LoadWorkflowPolicyFromYAML
_ func(WorkflowPolicy) error                                                                                                         = ValidateWorkflowPolicy
_ func(WorkflowPolicy) (string, error)                                                                                               = FormatWorkflowPolicyYAML
_ func(WorkflowPolicy, WorkflowEvalInput) WorkflowEvalResult                                                                         = EvaluateWorkflowGuardDetailed
_ func(WorkflowPolicy, []HandoffItem) []GateEvaluationStatus                                                                         = EvaluateThreadGates
_ func(WorkflowPolicy, int, string, string, string) WorkflowPromptContext                                                            = BuildWorkflowPromptContext
```

### 5.2 평가 엔진 및 경계 케이스 (`internal/hub/handoff/workflow.go` [NEW])
함수별 순환 복잡도(`gocyclo <= 15`)를 준수하도록 역할별 헬퍼로 분리한다:
1. **`ValidateWorkflowPolicy(wf)`**:
   - `AllowedTransitions`: 각 규칙의 `from` 비어있지 않음, `to` ≥ 1개, `types`는 모두 `ValidType` 통과.
   - `FinalReport.RequiredGates`: 각 관문의 `name`·`from` 비어있지 않음, `name` 중복 금지, `types`·`invalidated_by_types`는 모두 `ValidType` 통과.
2. **`EvaluateWorkflowGuardDetailed(wf, input)`**:
   - **Step 0 (`--escalate` 정합)**: `input.Escalate && !IsHumanTarget(input.ToMode)` → `Allowed: false, ViolationCode: ViolationInvalidEscalate`.
   - **Step 1 (비활성 no-op)**: `wf.IsEmpty()` → `Allowed: true`.
   - **Step 2 (운영자/우회 모드)**: `from ∈ {"human", "user", "all", "qa"}` → `Allowed: true`.
   - **Step 3 (빈 발신자 방어)**: `from == ""`이고 `wf.StrictTransitions`이면 `ViolationSenderModeRequired` 차단(비-strict에서도 `--to human` 최종 보고 시 `allowed_from` 미일치로 차단).
   - **Step 4 (`--to human` 분기)**:
     - `input.Escalate == true`: `allow_escalation_from`(미지정 시 `["*"]`) 검사 → 일치 시 `Allowed: true` (전이·관문 면제).
     - `input.Escalate == false`:
       1. `final_report.allowed_from` 비어있지 않고 `from` 미포함 → `ViolationFinalReportForbidden` + `SuggestedRoutes` + `--escalate` 안내.
       2. `allowed_transitions` 제약 적용 시 `to=human` 전이 검증.
       3. `EvaluateThreadGates(wf, input.ThreadItems)` 실행 → 미충족 관문이 1개라도 있으면 `ViolationMissingRequiredGates` + 누락 관문 목록 + `Gates` 반환.
   - **Step 5 (일반 모드 간 전이)**:
     - `len(wf.AllowedTransitions) == 0` → `Allowed: true`.
     - `toMode == ""` → Fail-Closed(`ViolationUnresolvedTargetMode`).
     - `from` 또는 `"*"` 일치 규칙 수집 → 없으면 `!StrictTransitions`일 때 `Allowed: true`, `StrictTransitions`일 때 `ViolationTransitionDenied`.
     - 합집합 평가: `(to에 toMode 또는 "*" 포함) && (types 비어있음 || types에 input.Type 포함)`.
3. **`EvaluateThreadGates(wf, threadItems)`**:
   - `threadItems`를 `CreatedAt ASC, ID ASC`로 결정적 정렬.
   - `NormalizeLegacyStatus(t.Status, false) == StatusSent`인 티켓만 평가(`pending_approval`, `rejected` 배제).
   - 참여 모드 집합(`participatedModes`): `status == sent`인 모든 티켓의 `From.Mode`, `To.Mode`를 수집.
   - 각 관문별로:
     - `len(gate.WhenParticipated) > 0`이고 `participatedModes`와 교집합이 없으면 `Applicable = false, Satisfied = true`로 판정(비코드 스레드 미적용, 최종 보고 차단 안 함).
     - 그 외에는 `Applicable = true`로 설정하고, `invalidators := gate.InvalidatedByTypes` (`nil`이면 기본 `["fix", "task"]`, 빈 슬라이스 `[]string{}`이면 무효화 없음) 기준으로 순회:
       1. `t.Type ∈ invalidators`이고 이전에 `Satisfied == true`였으면 `Satisfied = false, Invalidated = true, InvalidatedByTicketID = t.ID, InvalidatedAt = &t.UpdatedAt`.
       2. `t.From.Mode == gate.From` && (`gate.To == ""` || `t.To.Mode == gate.To`) && (`len(gate.Types) == 0` || `t.Type ∈ gate.Types`)이면 `Satisfied = true, Invalidated = false, SatisfiedByTicketID = t.ID, SatisfiedAt = &t.UpdatedAt`.

### 5.3 Coordinator · Renderer · CLI · Doctor 연동
- **`coordinator.go`**:
  - `Send()`에서 `item.ValidateWithModes` 직후, **`store.Create`·`board.Append` 이전**에 실행:
    - `req.Escalate` → `item.Details.Escalation = true`.
    - `effectiveFromMode` / `effectiveToMode`: `Mode == ""`이고 `SessionID != ""`이면 `sessMgr.Get()`으로 동일 워크스페이스 세션 모드 해석(세션 ID 직접 지정 우회 차단).
    - `effectiveWorkflowPolicy(ctx)`: 명시 주입 `c.workflow` > DB `WorkflowStore` > YAML 베이스라인. 로드/검증 오류 시 Fail-Closed(감사 로그 기록 후 `ErrWorkflowViolation` 반환).
    - `!wf.IsEmpty()`이고 `--to human` 비-에스컬레이션 + `len(RequiredGates) > 0` + `rootID != id`일 때 `store.ListThread(ctx, rootID)` 조회(오류 시 Fail-Closed).
    - 평가 `deny` 시: `WorkflowStore.AppendWorkflowAudit(decision="deny", ...)` 기록 후 `ErrWorkflowViolation` 반환(**티켓·보드 Zero Side-Effect**).
    - 평가 `allow`이고 `--to human`(최종 보고 또는 `--escalate`) 시: `decision="allow"` 감사 로그 기록.
  - `deliverToInbox` / `approveAgentTarget`: 활성 워크플로우 정책으로 `BuildWorkflowPromptContext` 생성해 Envelope·Wakeup 렌더링에 전달.
- **`envelope.go` / `template_renderer.go` / `pusher.go` / `templates/*.md.tmpl`**:
  - `Details.Escalation` 시 `- **에스컬레이션**: Blocker / 운영자 판단 요청 (최종 완료 보고 아님)` 출력, 보드 `EventLabel`에 `" (ESCALATION)"` 표기.
  - Envelope: `.Workflow.Enabled` 시 `<workflow_guard source="..." version="vN" mode="...">` 블록 렌더링(미활성 시 기존 출력 100% 동일).
  - Wakeup: `.Workflow.Enabled` && `.Workflow.SummaryLine != ""` 시 `[WORKFLOW: ...]` 1줄 요약 주입.
- **`cmd/guard/workflow.go` [NEW] / `cmd/guard/handoff.go` / `cmd/guard/main.go`**:
  - `guard handoff send --escalate` 플래그 추가(`reorderPositionalFirst` `boolFlags` 포함).
  - `guard workflow` 서브커맨드: `status [--json]`, `preset list`, `preset apply <id> [-m "<note>"]`, `check --from <m> --to <m> --type <t> [--thread <id>] [--escalate] [--json]`, `gates <root-id> [--json]`, `history [--limit N]`, `rollback <version> [-m "<note>"]`, `audit [--decision deny|allow] [--limit N] [--json]`, `import [-m "<note>"]`, `export`.
- **`internal/hub/setup/doctor.go`**:
  - `checkPolicyYAML`에서 `handoff.LoadWorkflowPolicyFromYAML` 구문·규칙 검증 추가.
- **Dogfooding (`guard-policy.yaml`, `.agents/rules/guard-workflow.md`, `.agents/rules/guard-review.md`)**:
  - Stage 1 검증 통과 후 본 저장소에 `standard-4mode` 적용 및 `guard-policy.yaml` Export.
  - `.agents/rules/guard-workflow.md`에 `--escalate` 규약 명시.
  - `.agents/rules/guard-review.md`의 후속 핸드오프 규칙을 **`APPROVED` → `--to plan --type review`**, **`CHANGES_REQUESTED` → `--to <dev|plan|test> --type fix`**, **`DECISION_NEEDED` → `--to human --type review --escalate` (또는 단순 질의 `--to plan --type reply`)**로 동기화하여 반려가 승인으로 오인되지 않도록 일원화.

---

## 6. Stage 2 상세 설계 — `guard-web` Control Tower 관리 UI 및 상시 가시성

### 6.1 Web Backend 계약 및 REST API (`internal/adapters/web/`)

#### 1) PLAN 소유 계약 (`contract/schema/workflow.go` [NEW], `contract/schema/thread.go`, `contract/storage.go`, `contract/service.go`, `contract_check_test.go`)
- `OverviewResponse`: `Workflow *WorkflowOverviewBadge` (`json:"workflow,omitempty"` — `enabled`, `source`, `preset_id`, `version`, `yaml_drift`, `recent_deny_count` *[최근 24시간 기준]*) 추가.
- `ThreadDetailResponse`: `WorkflowGates *ThreadGateStatusResponse` (`json:"workflow_gates,omitempty"` — `enabled`, `version`, `source`, `all_satisfied`, `final_report_modes`, `gates[]` *[각 관문의 `applicable` 포함]*) 추가.
- `MessageDetails`: `Escalation bool` (`json:"escalation,omitempty"`) 추가.
- `VaultRuntime`에 `Workflow() WorkflowService` 추가, `VaultRepos`에 `Workflow WorkflowRepo` 추가, `contract_check_test.go`에 생성자 락 추가.
- **SSE 실시간 차단 가시화 (경량 폴링 통합)**: 별도 CLI→Web IPC를 신설하지 않고(`AG-18` 영역), 기존 `EventBroker`의 500ms 스냅샷 다이제스트에 `WorkflowRepo.LatestAuditID` / `recent_deny_count`를 포함해 에이전트가 `DENY` 차단될 때 상단 배지 및 감사 로그를 500ms 내에 자동 갱신한다.

#### 2) REST API 엔드포인트 (AG-18 데몬 표준 API 1:1 정합)

| Method & Path | 설명 | 상태 코드 |
| :--- | :--- | :--- |
| `GET /api/workflow` | 활성 정책(`source`, `version`, `preset_id`, `effective`), YAML 베이스라인, 프리셋 목록, 가용 모드, 최근 차단 수 | 200 |
| `PUT /api/workflow` | 정책 저장(검증 + 신규 revision 생성 + SSE `system_log` 브로드캐스트) | 200 / 400 |
| `DELETE /api/workflow` | DB 활성 설정 해제(YAML 베이스라인 복귀, 이력·감사 로그 보존 + SSE 브로드캐스트) | 200 |
| `POST /api/workflow/preset` | 내장 프리셋(`off`/`standard-4mode`/`strict-4mode`) 1클릭 적용 | 200 / 400 |
| `POST /api/workflow/import` | `guard-policy.yaml`의 `workflow:`를 DB 신규 버전으로 가져오기 | 200 / 400 / 404 |
| `GET /api/workflow/export` | 현재 활성 정책의 결정적 YAML 텍스트 반환 | 200 |
| `POST /api/workflow/simulate` | 드라이런 시뮬레이션(`from`, `to`, `type`, `thread_id`, `escalate` → `WorkflowEvalResult`) | 200 / 400 / 404 |
| `GET /api/workflow/revisions` | 변경 이력 목록 (`?limit=20`) | 200 |
| `POST /api/workflow/rollback` | 지정 버전으로 1클릭 롤백(신규 버전 발급 + SSE 브로드캐스트) | 200 / 400 / 404 |
| `GET /api/workflow/audit` | 차단·에스컬레이션 감사 로그 (`?decision=deny&limit=50`) | 200 |

- `internal/adapters/web/internal/storage/handoff_repo.go`: `handoff.ErrWorkflowViolation` → `contract.ErrInvalidTransition` (HTTP `409 Conflict`) 매핑 및 `Escalation` DTO 변환.
- 모든 엔드포인트는 기존 `X-Guard-Vault` 헤더 기반 Vault 격리를 그대로 적용.

### 6.2 Web Frontend 계약 및 시각적 관리 UI (`web/src/`)
> **디자인 토큰 불변식**: 모든 Vue 컴포넌트는 `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰만 사용(원시 색상·인라인 `style=`·임의 대괄호 `[...]`·`<style>` 블록 금지, `make contract-check-frontend` 통과 필수).

1. **계약 (`web/src/contract/{schema,api,store,components}.ts` — PLAN 소유)**:
   - Workflow DTO, API 메서드, `WorkflowStoreContract`, `WorkflowGateStripProps`, `WorkflowGuardPaneProps/Emits` 정의.
2. **Pinia 스토어 (`web/src/stores/useWorkflowStore.ts` [NEW])**:
   - 활성 정책·이력·감사 로그·시뮬레이션 상태 및 낙관적이지 않은 결정적 API 호출 + 에러 복구.
3. **상시 가시성 컴포넌트**:
   - **`AppShell.vue` [MODIFY]**: 상단 바 `HOTL/HITL` 배지 옆에 **`WORKFLOW: Standard v3`** (또는 `YAML` / `OFF`) 클릭 가능 버튼 배지 + `yaml_drift` 경고 표시 + 최근 24시간 차단 카운트 배지 표시 → 클릭 시 정책 뷰의 Workflow 섹션으로 즉시 이동.
   - **`WorkflowGateStrip.vue` [NEW] + `ThreadDetailPane.vue` [MODIFY]**: 스레드 상세 상단에 실시간 관문 스테퍼 표시 (`✓ test-verify`, `— 해당없음(비코드)`, `↺ fix/task 무효화`, `○ review-approve`, `🔓 최종 보고 가능 (PLAN)` / `🔒 잠김`).
   - **`MessageCard.vue` [MODIFY]**: `message.details?.escalation === true`인 메시지에 `StatusBadge` (`ESCALATION`, `wait` 톤)를 표시해 최종 완료 보고와 즉시 시각 구분.
4. **시각적 관리 패널 (`WorkflowGuardPane.vue` [NEW] + `PolicyCatalogPane.vue` [MODIFY])**:
   - **프리셋 & YAML 동기화 바**: 현재 소스(`DB vN` / `YAML` / `OFF`) 배지 + `yaml_drift` 경고 배너(`guard-policy.yaml과 DB 정책이 다릅니다`) + `[Standard]` `[Strict]` `[Off]` 1클릭 적용 + `[YAML 불러오기]` `[YAML 복사]` `[YAML 기본값 복원]`.
   - **인터랙티브 전이 매트릭스 (`From × To`)**: 행(`PLAN`, `DEV`, `TEST`, `REVIEW`, 커스텀 모드) × 열(`PLAN`, `DEV`, `TEST`, `REVIEW`, `HUMAN`) 격자에서 허용 전이·타입 배지를 한눈에 조회하고 클릭으로 토글·타입 편집 후 저장(변경 메모 입력).
   - **종료 권한 & 필수 관문 편집기**: `allowed_from`, `allow_escalation_from` 토글 + `required_gates` 추가/편집/삭제.
   - **드라이런 시뮬레이터 ("What-If Check")**: `From`, `To`, `Type`, `스레드(선택)`, `Escalate` 선택 후 `[시뮬레이션]` 클릭 → `ALLOW`/`DENY` + 위반 코드 + 누락 관문 즉시 표시.
   - **변경 이력 & 1클릭 롤백 + 차단 감사 로그 탭**: 버전 목록(`v3 ← v2 ← v1`) 롤백 버튼 + 최근 `DENY`/`ESCALATION` 감사 로그 테이블.

---

## 7. 보안·신뢰성 불변식 체크리스트

| 불변식 | 검증 포인트 |
| :--- | :--- |
| **100% 하위 호환** | DB 미설정 + YAML `workflow:` 미정의 시 기존 전 경로 허용 및 템플릿 출력 불변. |
| **DB `off` 프리셋 우선** | YAML에 규칙이 있더라도 DB에 `off`를 명시 저장하면 YAML로 폴백하지 않고 비활성 유지. |
| **Fail-Closed 로드·조회** | 손상 YAML, 잘못된 규칙, DB 읽기 오류, `ListThread` 실패 시 우회 허용 금지. |
| **SessionID 우회 차단** | `--to <sessionId>` 지정 시 세션 모드 해석 후 전이 평가; 미해석 시 Fail-Closed. |
| **HOTL 불변 격리** | `.guard/trust-override.json`의 `default_approval: auto` 설정이 Workflow Guard에 영향 없음. |
| **재작업·멀티 스테이지 무효화** | `TEST`/`REVIEW` 통과 후 `fix` 또는 `task` 티켓 `sent` 시 이전 관문 `Invalidated=true` → 재검증 전 최종 보고 차단. |
| **비코드 스레드 교착 방지** | `dev` 미참여 스레드(`PLAN → REVIEW → PLAN`)에서는 `test-verify`(`when_participated: ["dev"]`)가 `Applicable=false`로 처리되어 `review-approve`만으로 정상 마감 가능. |
| **반려/승인 오인 방지** | `review-approve`는 `types: ["review"]`만 인정하고 `CHANGES_REQUESTED`는 `--type fix`로 일원화(`guard-review.md` 동기화)하여 반려가 승인으로 오인되지 않음. |
| **DB↔YAML 침묵 드리프트 방지** | `Source == "db"`와 `guard-policy.yaml`이 다르면 `YAMLDrift=true`를 CLI·상단 배지·관리 패널에 상시 경고. |
| **미승인·반려 배제** | `pending_approval` / `rejected` 티켓은 관문 통과로 인정하지 않음. |
| **Zero Side-Effect** | 차단 시 `handoff_tickets`·보드 파일에 기록하지 않음(감사 로그 `workflow_audit_logs`만 기록). |
| **Read-Only Vault 보호** | `guard-web` 읽기 API 호출로 `.guard/state.db`를 임의 생성하지 않음(`AG-7` 격리). |

---

## 8. 실행 및 검증 로드맵

### Stage 1: DB Control Plane · 엔진 · 프롬프트 주입 · CLI
1. **Phase 1 (PLAN)**: `internal/hub/handoff/{model,contract}.go` 계약 동결 → `DEV` 핸드오프.
2. **Phase 2 (DEV)**: `workflow.go`, `sqlite_store.go`, `coordinator.go`, `envelope.go`, `template_renderer.go`, `pusher.go`, `templates/*.md.tmpl`, `cmd/guard/{workflow,handoff,main}.go`, `internal/hub/setup/doctor.go`, `guard-policy.yaml`, `.agents/rules/guard-workflow.md` 구현 → `make build`, `make gate-fast` 통과 후 `TEST` 핸드오프.
3. **Phase 3 (TEST)**: `internal/hub/handoff/ag17_workflow_guard_test.go`, `cmd/guard/ag17_workflow_cli_test.go` 작성 및 `go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...` 통과 → `REVIEW` 핸드오프.
4. **Phase 4 (REVIEW)**: Stage 1 코드·테스트·게이트 최종 승인 → `PLAN` 회신 → 커밋 체크포인트.

### Stage 2: `guard-web` Control Tower 관리 UI 및 상시 가시성
1. **Phase 1 (PLAN)**: `internal/adapters/web/contract/**`, `web/src/contract/**` 계약 동결 → `DEV` 핸드오프.
2. **Phase 2 (DEV)**: Web Storage/Service/API 10종 + SSE + `useWorkflowStore`, `AppShell`, `WorkflowGateStrip`, `ThreadDetailPane`, `WorkflowGuardPane`, `PolicyCatalogPane` 구현 → `make build-web-full`, `make lint-frontend`, `make contract-check-frontend` 통과 후 `TEST` 핸드오프.
3. **Phase 3 (TEST)**: `internal/adapters/web/ag17_workflow_api_test.go`, `web/src/components/ag17_workflow_guard.test.ts` 작성 및 `make review-web`, `make test-frontend` 통과 → `REVIEW` 핸드오프.
4. **Phase 4 (REVIEW)**: Stage 2 최종 승인 → `PLAN` 회신 → `AG-17` 최종 완료 보고(`--to human`).
