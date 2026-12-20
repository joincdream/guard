# AG-16: 모드별 시맨틱 레이어(Mode Semantic Layer) 관리 체계 설계 및 구현 계획 (v1.2 · 시나리오 중심)

- **Jira 이슈**: `AG-16` — `[Guard] 자율 추론 핸드오프 정확도 향상을 위한 모드별 시맨틱 레이어 구축`
- **연계 이슈**: `AG-17` (Workflow Guard — 완료), `AG-18` (로컬 상주 서버 `guardd` 데몬 아키텍처 전환)
- **작성일**: 2026-12-20
- **작성 모드**: `PLAN`
- **상태**: **완료** (Stage 1 + Stage 2 최종 리뷰 승인 `APPROVED`, `hnd-20261220-75ceb81b` · 사용자 커밋 및 최종 종료 승인 대기)

---

## 1. 한눈에 이해하는 실제 동작 시나리오

이 문서는 기능 나열 대신, **실제로 `PLAN`이 `DEV`로 핸드오프하고, `DEV`가 그 정보를 받아 다음 목적지를 결정하는 전 과정**을 기준으로 `AG-16`이 어디서 어떤 데이터를 읽어 어떤 모습으로 동작하는지 설명합니다.

### 시나리오 1: `PLAN → DEV` 핸드오프 전 과정 (어디서 무엇을 읽어, 어떤 모습이 되는가)

```mermaid
sequenceDiagram
    actor User as 운영자 (guard-web)
    participant DB as .guard/state.db<br/>(mode_semantics_config<br/>+ workflow_config)
    participant YAML as guard-policy.yaml<br/>(modes: 베이스라인)
    participant PLAN as PLAN 세션
    participant Coord as Handoff Coordinator<br/>+ TemplateRenderer
    participant Inbox as ~/.guard/sessions/<dev>.inbox<br/>+ <dev>.sock (PTY)
    participant DEV as DEV 세션

    Note over User,YAML: [0단계] 운영자가 guard-web 또는 CLI로 모드별 시맨틱 저장 (DB 우선, 없으면 YAML)
    User->>DB: standard-4mode 적용 또는 모드별 역할·라우팅 규칙 편집

    Note over PLAN,Coord: [1단계] PLAN이 핸드오프 발행
    PLAN->>Coord: guard handoff send --to dev --type task --thread <id> -m "구현 위임"
    Coord->>DB: AG-17 Workflow Guard 검증 (plan -> dev [task] 허용?)
    DB-->>Coord: ALLOW -> 티켓 생성 (status=pending_approval 또는 HOTL 자동승인)

    Note over Coord,Inbox: [2단계] 승인 시점 — guard가 수신자(DEV)용 시맨틱을 읽어 프롬프트 조립
    Coord->>DB: 1) mode_semantics_config 조회 (없으면 YAML modes: 폴백)
    Coord->>DB: 2) workflow_config 조회 (AG-17 허용 전이)
    Coord->>Coord: BuildModeSemanticsPromptContext("dev")<br/>= DEV 본인 상세 규칙 + 타 모드(plan/test/review/커스텀) 1줄 요약
    Coord->>Inbox: 3) Envelope(.inbox)에 <mode_semantics> 블록 렌더링 기록
    Coord->>Inbox: 4) PTY 소켓(.sock)에 1줄 [SEMANTICS: ...] Wakeup Push

    Note over Inbox,DEV: [3단계] DEV가 깨어나서 작업 후 3곳(PLAN/TEST/REVIEW) 중 목적지 선택
    Inbox-->>DEV: Wakeup + Envelope 전달
    DEV->>DEV: <mode_semantics mode="dev">의 상황별 라우팅 규칙을 읽고 다음 대상 결정
    DEV->>Coord: 구현·빌드 통과 -> --to test --type verify<br/>계약 변경 필요 -> --to plan --type review<br/>리뷰 질의 회신 -> --to review --type reply
```

---

#### [0단계] 데이터는 어디에, 어떤 모습으로 저장되어 있는가?

저장소 우선순위는 **`AG-17`과 동일한 2단계**입니다.
1. **1순위 — `.guard/state.db`의 `mode_semantics_config` 테이블** (`guard-web` UI 또는 `guard semantics` CLI로 관리·버전 기록)
2. **2순위 — `guard-policy.yaml`의 최상위 `modes:` 섹션** (DB에 설정이 없을 때 자동 로드되는 Git 추적 베이스라인)
3. **둘 다 없으면** — 비활성(`source="none"`, 기존 동작과 100% 동일)

**실제 저장된 데이터 모습 (`dev` 모드 예시, `guard-policy.yaml` 및 DB JSON 동일 구조):**
```yaml
modes:
  dev:
    title: "클린룸 프로덕션 구현자"
    role: "동결된 계약과 설계서 기준으로 프로덕션 코드 구현 및 빌드·정적 검증 통과"
    responsibilities:
      - "프로덕션 백엔드·프론트엔드·CLI 구현 (테스트·계약 파일 수정 금지)"
      - "make build / make gate-fast / make lint-frontend 통과 확인"
    exit_criteria:
      - "빌드·린트·프론트엔드 계약 검사 0 오류"
    routing_rules:
      - when: "구현 및 빌드·정적 검증 통과 — 단위·통합 테스트 검증 위임"
        to: "test"
        type: "verify"
      - when: "TEST 선행 중간 코드 리뷰 요청 필요"
        to: "review"
        type: "review"
      - when: "PLAN 소유 계약 파일 변경이 필요해 차단됨"
        to: "plan"
        type: "review"
      - when: "REVIEW의 코드 결함 수정 완료 또는 리뷰 질의 회신"
        to: "review"
        type: "reply"
    escalate_to_human_when:
      - "외부 의존성 장애·권한 문제 등 구현 불가 Blocker 발생"
```

---

#### [1단계] `PLAN`이 핸드오프를 보내려고 할 때, `PLAN`은 어디서 정보를 읽는가?

`PLAN`이 처한 두 가지 상황별로 정확히 다릅니다:

1. **핸드오프로 깨어난 `PLAN` 턴** (예: `REVIEW`가 승인을 보냈거나 `DEV`가 계약 문의를 보낸 직후):
   - `PLAN`이 방금 받은 인박스 Envelope 안에 이미 **`<mode_semantics mode="plan">` 블록이 자동 주입**되어 있습니다.
   - `PLAN`은 별도 명령어를 칠 필요 없이 자신의 `routing_rules`를 그대로 읽고 판단합니다:
     - `"계약 동결 완료 → --to dev --type task"`
     - `"사전 설계 리뷰 필요 → --to review --type review"`
     - `"REVIEW 최종 승인 수신 → --to human --type review"`
2. **사용자가 터미널에서 직접 시작한 첫 턴 (Cold-Start, 수신 Envelope 없음)**:
   - 수신 핸드오프가 없는 최초 턴에서는 `<mode_semantics>`가 자동 주입되지 않으며(본 이슈의 1차 목표는 핸드오프 후속 홉의 자율 라우팅 정확도 향상), 필요 시 `guard semantics show plan` 명령으로 `.guard/state.db`(또는 `guard-policy.yaml`)에 저장된 자신의 시맨틱 규칙을 조회할 수 있습니다. *(세션 기동 시 초기 시스템 프롬프트/Hook 자동 주입은 본 이슈 범위 밖이며, 향후 `AG-18` 데몬/세션 부트스트랩 단계에서 확장 가능합니다.)*
3. **`PLAN`이 `guard handoff send --to dev --type task ...`를 실행한 순간**:
   - `Coordinator.Send()`는 먼저 **`AG-17` Workflow Guard**(`workflow_config`)로 `plan → dev (task)` 전이가 허용되는지 코드로 검증해 티켓을 생성합니다. *(시맨틱 레이어는 티켓 생성을 차단하지 않습니다 — 차단은 `AG-17`의 책임, 상황별 안내는 `AG-16`의 책임입니다.)*

---

#### [2단계] 승인(또는 HOTL 자동 승인) 시점에 `guard`가 실제로 조립해 배달하는 모습

티켓이 승인(`Coordinator.Approve`)되면 `guard`는 수신자 모드(`dev`)를 기준으로 `.guard/state.db`(없으면 `guard-policy.yaml`)에서 **`dev`의 상세 시맨틱 + 타 모드(`plan`, `test`, `review`, 커스텀 모드)의 1줄 요약**을 읽어 아래 2곳에 자동 주입합니다.

##### ① 실제 `DEV` 인박스 파일(`~/.guard/sessions/<dev-id>.inbox`)에 쓰이는 Envelope 모습
> **중복·모순 방지 규칙 (`P1-2` 반영)**: `.Workflow.Enabled` 또는 `.Semantics.Enabled`가 참일 때는 `<hotl_autonomous_directive>`와 `[HOTL AUTO-APPROVED]`에서 기존의 하드코딩된 4모드 경로 문구를 제거하고 **"확인 질문 없이 완수 후 아래 `<workflow_guard>`·`<mode_semantics>`에 따라 자율 발행"**만 남깁니다. 둘 다 비활성일 때만 기존 하드코딩 문구를 그대로 유지합니다(100% 하위 호환).

```markdown
<!-- GUARD_HANDOFF_ENVELOPE: START (ID: hnd-20261220-a1b2c3d4, Type: task, Status: sent) -->
### 🎫 [Ticket: hnd-20261220-a1b2c3d4] TASK | PLAN(fc27e9cf) → DEV(89ab12cd)
- **Meta**: `thread=hnd-20261220-00001111` | `scope_lock=active` | `auto_approved=true` | `operator_directive=none`

**요약**: [AG-16 Stage 1] 모드별 시맨틱 레이어 DB·엔진·CLI 구현
... (참조 문서, 작업 대상, 본문) ...

<hotl_autonomous_directive>
이 티켓은 HOTL 자동 승인(auto-approve)으로 전달되었습니다.
1. 사용자에게 확인 질문을 하지 말고 요구된 작업을 끝까지 완료하십시오.
2. 작업 완료 후 스레드 보드 맥락과 아래 `<workflow_guard>`·`<mode_semantics>` 규칙에 따라 다음 대상에게 `guard handoff send --thread hnd-20261220-00001111`를 자율 발행하십시오.
</hotl_autonomous_directive>

<workflow_guard source="db" version="v2" mode="dev">
- 허용된 다음 전이: test(verify|reply), plan(review|reply), review(review|reply)
- 최종 완료 보고(`--to human`): PLAN 전용 (직접 종료 보고 차단)
- Blocker/트레이드오프 에스컬레이션: `guard handoff send --to human --type review --escalate --thread hnd-20261220-00001111`
</workflow_guard>

<mode_semantics source="db" version="v1" mode="dev">
- 역할: 클린룸 프로덕션 구현자 — 동결된 계약과 설계서 기준으로 프로덕션 코드 구현 및 빌드·정적 검증 통과
- 책임:
  - 프로덕션 백엔드·프론트엔드·CLI 구현 (테스트·계약 파일 수정 금지)
  - make build / make gate-fast / make lint-frontend 통과 확인
- 완료 조건:
  - 빌드·린트·프론트엔드 계약 검사 0 오류
- 상황별 핸드오프 기준:
  - 구현 및 빌드·정적 검증 통과 — 단위·통합 테스트 검증 위임 → `--to test --type verify`
  - TEST 선행 중간 코드 리뷰 요청 필요 → `--to review --type review`
  - PLAN 소유 계약 파일 변경이 필요해 차단됨 → `--to plan --type review`
  - REVIEW의 코드 결함 수정 완료 또는 리뷰 질의 회신 → `--to review --type reply`
- 사람 에스컬레이션(`--to human --escalate`) 기준:
  - 외부 의존성 장애·권한 문제 등 구현 불가 Blocker 발생
- 워크스페이스 타 모드 요약:
  - `plan` (총괄 기획 · 계약 설계자): 요구사항 분석, 설계서 작성, 계약 동결, 최종 완료 보고 전담
  - `test` (블랙박스 품질 · 회귀 검증자): 설계서와 계약 기준 테스트 작성 및 전체 게이트 실행
  - `review` (독립 아키텍처 · 보안 · 테스트 감사관): 읽기 전용 감사 및 결정론적 게이트 최종 판정
</mode_semantics>

> **다음 액션**: ...
<!-- GUARD_HANDOFF_ENVELOPE: END -->
```

##### ② 실제 `DEV` 터미널(PTY 소켓)에 입력되는 1줄 Wakeup 프롬프트 모습
```text
[GUARD HANDOFF hnd-20261220-a1b2c3d4 | Thread: hnd-20261220-00001111] PLAN(fc27e9cf) -> DEV(89ab12cd): [AG-16 Stage 1] 모드별 시맨틱 레이어 구현. [HOTL AUTO-APPROVED: 확인 질문 없이 작업을 완료하고 아래 WORKFLOW/SEMANTICS 규칙에 따라 `guard handoff send --thread hnd-20261220-00001111`를 자율 발행하세요.] [WORKFLOW: next=test(verify|reply),plan(review|reply),review(review|reply) | final_report=PLAN전용 | escalate=--to human --escalate] [SEMANTICS(dev): 클린룸 프로덕션 구현자 | 라우팅: 구현·빌드통과->test(verify), 선행리뷰->review(review), 계약변경->plan(review)] `guard handoff show hnd-20261220-a1b2c3d4`와 인박스를 확인하고 즉시 작업을 진행하세요.
```

> **핵심 차이**:
> - `<workflow_guard>` (`AG-17`)는 **"허용된 3개의 문(`test`, `plan`, `review`)"**을 알려주고, 규칙 위반 시 코드로 막습니다.
> - `<mode_semantics>` (`AG-16`)는 그 3개의 문 중 **"지금 네 상황에서 어느 문을 열어야 하는지"**를 DB에서 읽어 정확히 주입합니다.

---

### 시나리오 2: 커스텀 모드(`SEC` 보안 감사관)를 코드 수정 없이 추가할 때

1. 운영자가 `guard-web`의 **정책 → 모드 시맨틱 레이어** 패널에서 `[+ 모드 추가]`를 클릭해 `sec` 모드를 등록합니다.
   - `title`: `"보안 취약점 감사관"`
   - `role`: `"인증·권한·SQL 인젝션·경로 탈출 취약점 정적 감사"`
   - `routing_rules`: `"취약점 발견 → --to dev --type fix"`, `"보안 이상 없음 → --to review --type reply"`
2. 저장 즉시 `.guard/state.db`에 `v2`로 기록됩니다(Go 코드 수정 0줄).
3. **가용 모드 통합 인식 (`P0-1` 반영)**: 공유 Read-Only 헬퍼 **`handoff.ResolveKnownModes(workspaceRoot, ruleModes)`**가 `guard-policy.yaml` `rules:`와 활성 시맨틱(`mode_semantics_config` / YAML `modes:`)의 합집합을 반환하므로, 별도 `rules:` 등록 없이도 아래 4곳이 `sec` 모드를 즉시 정식 모드로 인식합니다:
   - `guard sec agy` 런처 (`cmd/guard/main.go`)
   - `guard handoff send --to sec` 타깃 파싱 (`cmd/guard/handoff.go` `knownModes` — `SessionID: "sec"` 오파싱 차단!)
   - `guard-web` 코디네이터 (`cmd/guard-web/main.go`)
   - `guard-web` Workflow Guard 매트릭스 및 TrustPolicy/Semantics `available_modes` (`workflow_repo.go`, `semantics_repo.go`, `trust_policy_repo.go`)
4. 이후 `PLAN`, `DEV`, `REVIEW`가 받는 모든 Envelope의 `워크스페이스 타 모드 요약`에 자동으로 아래 1줄이 추가됩니다:
   - `- sec (보안 취약점 감사관): 인증·권한·SQL 인젝션·경로 탈출 취약점 정적 감사`
5. 에이전트들은 `AGENTS.md`나 `guard-policy.yaml`을 수동 수정하지 않아도 `sec` 모드의 존재·호출 시점을 인지하고 `guard sec agy` / `guard handoff send --to sec`로 end-to-end 협업할 수 있습니다.

---

### 시나리오 3: 시맨틱 지시어와 `AG-17` Workflow Guard가 모순될 때 (자동 충돌 감지)

1. 운영자가 실수로 `test` 모드의 `routing_rules`에 `"테스트 완료 → --to plan --type review"`를 입력해 저장합니다.
2. 하지만 현재 활성화된 `AG-17` Workflow Guard(`standard-4mode`)는 **`TEST → PLAN`을 차단**하고 있습니다.
3. 만약 경고가 없다면, `AG-16` 프롬프트는 `TEST`에게 *"PLAN으로 보내라"*고 지시하고, `AG-17` 코드는 *"TEST → PLAN 차단!"*으로 막아 에이전트가 헛도는 모순이 생깁니다.
4. `AG-16`은 저장·조회 시 **`CheckSemanticsWorkflowConflicts`**를 자동 실행하여:
   - `guard-web` 해당 라우팅 행 옆에 **`⚠️ Workflow Guard 충돌: TEST → PLAN(review)이 현재 차단됨`** 경고 배지를 표시하고,
   - `guard semantics status`와 `guard doctor`에서도 동일한 충돌 경고를 즉시 출력합니다.

---

### 시나리오 4: 운영자가 "지금 어떤 지시어가 나가고 있지?"를 파일 없이 확인할 때

1. `guard-web`의 **정책 → 모드 시맨틱 레이어** 탭에서 `DEV` 모드를 선택하고 **`[프롬프트 미리보기]`**를 클릭합니다.
2. 화면에 위 `[2단계]`의 `<mode_semantics mode="dev">` 블록과 1줄 `[SEMANTICS(dev): ...]` 문자열이 **실제 에이전트가 받는 모습 그대로** 렌더링됩니다.
3. 터미널에서도 `guard semantics preview --mode dev` 한 줄로 동일하게 확인할 수 있습니다.
4. 수정이 잘못됐으면 **변경 이력(Revisions)** 탭에서 이전 버전(`v1`)으로 **1클릭 롤백**합니다.

---

## 2. 사용자 검토 및 결정 필요 사항 (User Review Required)

> [!IMPORTANT]
> **결정 1 — 실행 단위 선택 (확정: A안 — `AG-16` 내 2단계 체크포인트)**
> - **Stage 1 (DB Control Plane · 엔진 · `AG-17` 충돌 검증 · 가용 모드 통합 · 프롬프트 자동 주입 · `guard semantics` CLI · Dogfooding)**: SQLite 2테이블, `ModeSemanticsStore`/`ModeSemanticsClient` 포트(`AG-18` 대비), 프리셋(`off`/`standard-4mode`), `YAMLDrift`, `CheckSemanticsWorkflowConflicts`, `ResolveKnownModes` 통합, Envelope/Wakeup `<mode_semantics>` 주입(HOTL 중복 제거), `guard semantics` CLI, `guard doctor`.
> - **Stage 2 (`guard-web` REST API 9종 & 시각적 관리 UI)**: `/api/semantics/**` API 9종 + SSE + `PolicyCatalogPane` 내 `ModeSemanticsPane`(모드별 조회·편집 · 커스텀 모드 추가/삭제 · `AG-17` 충돌 경고 배지 · 실제 주입 프롬프트 미리보기 · 버전 롤백).

> [!IMPORTANT]
> **결정 2 — `AG-17` Workflow Guard 충돌 시 처리 방식 (권장: 소프트 경고)**
> - 시맨틱 라우팅(`when → to [type]`)이 활성 Workflow Guard와 충돌할 때, 저장을 차단하지 않고 **소프트 경고(Warning)**로 CLI·Doctor·UI에 표시하여 편집 순서 교착을 방지합니다.

> [!IMPORTANT]
> **결정 3 — 본 저장소 초기 활성화 (Dogfooding)**
> - Stage 1 완료 시 본 저장소의 `guard-policy.yaml`에도 `standard-4mode` `modes:` 섹션을 Export 반영할지 확인 부탁드립니다.

---

## 3. 내장 프리셋 (`standard-4mode`) 전체 정의

`off`(비활성, 빈 규칙) 외에 기본 제공하는 `standard-4mode` 프리셋은 `AG-17` `standard-4mode`와 충돌 0건으로 1:1 정합된다.

```yaml
modes:
  plan:
    title: "총괄 기획 · 계약 설계자"
    role: "요구사항 분석, 설계서 작성, PLAN 소유 계약(model.go/contract.go/contract/**) 동결, 최종 완료 보고 전담"
    responsibilities:
      - "설계 문서 작성 및 사전 리뷰 조율"
      - "계약 파일 동결 및 DEV 구현 위임"
      - "REVIEW 최종 승인 수신 후 사용자(--to human) 최종 완료 보고"
    exit_criteria:
      - "설계서·계약 파일 동결 및 구문/포맷 검증 완료"
    routing_rules:
      - when: "설계서 초안 또는 보완 완료 — 사전 설계 리뷰 필요"
        to: "review"
        type: "review"
      - when: "계약 동결 완료 — 프로덕션 구현 위임"
        to: "dev"
        type: "task"
      - when: "REVIEW 최종 승인 수신 완료 — 전 단계 최종 완료 보고"
        to: "human"
        type: "review"
    escalate_to_human_when:
      - "비즈니스 요구사항 모호·아키텍처 트레이드오프 판단 필요"
      - "단계별 커밋 체크포인트 승인 또는 외부 Blocker 발생"

  dev:
    title: "클린룸 프로덕션 구현자"
    role: "동결된 계약과 설계서 기준으로 프로덕션 코드 구현 및 빌드·정적 검증 통과"
    responsibilities:
      - "프로덕션 백엔드·프론트엔드·CLI 구현 (테스트·계약 파일 수정 금지)"
      - "make build / make gate-fast / make lint-frontend 통과 확인"
    exit_criteria:
      - "빌드·린트·프론트엔드 계약 검사 0 오류"
    routing_rules:
      - when: "구현 및 빌드·정적 검증 통과 — 단위·통합 테스트 검증 위임"
        to: "test"
        type: "verify"
      - when: "TEST 선행 중간 코드 리뷰 요청 필요"
        to: "review"
        type: "review"
      - when: "PLAN 소유 계약 파일 변경이 필요해 차단됨"
        to: "plan"
        type: "review"
      - when: "REVIEW의 코드 결함 수정 완료 또는 리뷰 질의 회신"
        to: "review"
        type: "reply"
    escalate_to_human_when:
      - "외부 의존성 장애·권한 문제 등 구현 불가 Blocker 발생"

  test:
    title: "블랙박스 품질 · 회귀 검증자"
    role: "설계서와 계약만 보고 정상·예외·경계·보안 테스트 작성 및 전체 테스트 게이트 실행"
    responsibilities:
      - "블랙박스 단위·통합·E2E·동시성(-race) 테스트 작성 및 실행"
      - "결함 발견 시 재현 절차·기대/실제 동작과 함께 DEV에 수정 요청"
    exit_criteria:
      - "신규 및 기존 회귀 테스트 100% 통과 (-race 포함)"
    routing_rules:
      - when: "전체 테스트 및 품질 게이트 통과 — 최종 코드·테스트 리뷰 요청"
        to: "review"
        type: "review"
      - when: "구현 결함 또는 계약 불일치 발견 — 수정 요청"
        to: "dev"
        type: "fix"
    escalate_to_human_when:
      - "테스트 실행 환경·인프라 자체의 외부 Blocker 발생"

  review:
    title: "독립 아키텍처 · 보안 · 테스트 감사관"
    role: "설계서·계약·구현·테스트를 읽기 전용으로 감사하고 결정론적 게이트를 최종 판정"
    responsibilities:
      - "P0/P1/P2 심각도 분류 리뷰 리포트 작성 (doc/review/**)"
      - "억지 통과·계약 우회·보안/격리 위반·오버엔지니어링 감사"
    exit_criteria:
      - "리뷰 리포트 작성 및 전 결정론적 게이트 확인 완료"
    routing_rules:
      - when: "DEV 요청 중간 코드 리뷰 승인(APPROVED) — TEST 진행을 위해 DEV로 회신"
        to: "dev"
        type: "review"
      - when: "TEST 포함 전 단계 최종 승인(APPROVED) — PLAN에 승인 회신 (직접 --to human 금지)"
        to: "plan"
        type: "review"
      - when: "설계서 보완·계약 수정 필요(CHANGES_REQUESTED)"
        to: "plan"
        type: "fix"
      - when: "프로덕션 코드 결함·린트/복잡도 위반 발견(CHANGES_REQUESTED)"
        to: "dev"
        type: "fix"
      - when: "테스트 누락·느슨한 단언·모범 사례 위반 발견(CHANGES_REQUESTED)"
        to: "test"
        type: "fix"
    escalate_to_human_when:
      - "비즈니스 트레이드오프 또는 운영자 정책 판단 필요(DECISION_NEEDED)"
```

---

## 4. 기술 상세 설계 (Stage 1 · Stage 2 계약 및 구현 범위)

### 4.1 SQLite 스키마 (`.guard/state.db`, 무중단 `CREATE TABLE IF NOT EXISTS`)
```sql
CREATE TABLE IF NOT EXISTS mode_semantics_config (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    preset_id      TEXT NOT NULL DEFAULT 'custom',
    version        INTEGER NOT NULL DEFAULT 1,
    semantics_json TEXT NOT NULL,
    updated_by     TEXT NOT NULL,
    note           TEXT NOT NULL DEFAULT '',
    updated_at     DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS mode_semantics_revisions (
    version        INTEGER PRIMARY KEY,
    preset_id      TEXT NOT NULL,
    semantics_json TEXT NOT NULL,
    actor          TEXT NOT NULL,
    note           TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL
);
```
- **우선순위**: `DB 활성 행` (`source="db"`, `off` 명시 저장 시 YAML 미폴백) > `guard-policy.yaml` `modes:` (`source="yaml"`) > `none` (100% 하위 호환).
- **드리프트 감지**: `Source == "db"`이고 `guard-policy.yaml` `modes:`와 다르면 `YAMLDrift = true` 경고(Git 오염 방지를 위해 자동 파일 덮어쓰기 제외).
- **Read-Only Vault 보호 (`AG-7`)**: 새 Vault 조회 시 `.guard/state.db` 미생성.

### 4.2 Stage 1 계약 및 구현 (`internal/hub/handoff/`, `cmd/guard/`, `internal/hub/setup/`)
- **PLAN 소유 계약 (`internal/hub/handoff/model.go`, `contract.go`)**:
  - 타입: `ModeRoutingGuidance`, `ModeSemanticSpec`, `ModeSemanticsPolicy`, `ModeSemanticsPresetInfo`, `ModeSemanticsConfigRecord`, `ModeSemanticsRevision`, `EffectiveModeSemantics`, `SemanticsWorkflowConflict`, `PeerModeSummary`, `ModeSemanticsPromptContext`.
  - 템플릿 데이터 확장: `EnvelopeTemplateData.Semantics`, `WakeupTemplateData.Semantics`.
  - `AG-18` 대비 독립 포트: `ModeSemanticsStore`, `ModeSemanticsClient` + `NewLocalModeSemanticsClient`, `MergeKnownModes`, `ResolveKnownModes`(Read-Only `.guard/state.db` 미생성 보호), `CheckSemanticsWorkflowConflicts`, `BuildModeSemanticsPromptContext` 등 컴파일 타임 락.
- **DEV 구현**:
  - `internal/hub/handoff/semantics.go` [NEW], `sqlite_store.go`, `coordinator.go`, `template_renderer.go`, `pusher.go`, `templates/envelope.default.md.tmpl`(HOTL 중복 제거 분기 포함), `templates/wakeup.default.md.tmpl`(HOTL 중복 제거 분기 포함).
  - `cmd/guard/semantics.go` [NEW] (`guard semantics <status|show|preview|preset|history|rollback|import|export>`), `cmd/guard/main.go`(`ResolveKnownModes` 런처 연동), `cmd/guard/handoff.go`(`knownModes` `ResolveKnownModes` 연동), `cmd/guard-web/main.go`(`openCoordinator` `ResolveKnownModes` 연동), `internal/hub/setup/doctor.go`.
  - (승인 시) `guard-policy.yaml`에 `standard-4mode` `modes:` 반영.

### 4.3 Stage 2 계약 및 구현 (`internal/adapters/web/`, `web/src/`)
- **REST API 9종** (`X-Guard-Vault` 격리):
  - `GET /api/semantics`, `PUT /api/semantics`, `DELETE /api/semantics`
  - `POST /api/semantics/preset`, `POST /api/semantics/import`, `GET /api/semantics/export`
  - `GET /api/semantics/preview?mode=<mode>`, `GET /api/semantics/revisions`, `POST /api/semantics/rollback`
- **가용 모드 연동**: `workflow_repo.go`, `trust_policy_repo.go`, `semantics_repo.go`의 `available_modes`가 모두 `handoff.ResolveKnownModes`를 사용해 커스텀 시맨틱 모드가 Workflow 매트릭스·TrustPolicy·Semantics UI 전 곳에 일관 노출되도록 통합.
- **Vue 3 UI** (`web/src/styles/tokens.css` 디자인 토큰 100% 준수):
  - `useSemanticsStore.ts` [NEW] (Vault 전환 시 초기화·재조회 보장), `ModeSemanticsPane.vue` [NEW], `PolicyCatalogPane.vue` / `App.vue` 연동.
  - 모드 탭 + 커스텀 모드 추가/삭제 + 상황별 라우팅(`When → To [Type]`) 에디터 + `AG-17` 충돌 경고 배지 + 실제 주입 프롬프트 미리보기 + 버전 이력/1클릭 롤백.

---

## 5. 보안·프롬프트 품질 불변식

| 불변식 | 보장 내용 |
| :--- | :--- |
| **100% 하위 호환** | DB 미설정 + YAML `modes:` 미정의 시 `Semantics.Enabled = false`, 기존 출력 100% 불변. |
| **토큰 버짓 상한** | 모드 ≤ 32개, `title ≤ 80자`, `role ≤ 240자`, `responsibilities/exit_criteria ≤ 8개`, `routing_rules ≤ 10개`, `escalate ≤ 6개`, Wakeup 1줄 요약 ≤ 240 runes. |
| **프롬프트 인젝션 방어** | `</mode_semantics>` 태그 및 `GUARD_HANDOFF_ENVELOPE:` 마커 이스케이프 + Wakeup 터미널 제어문자 정화(`sanitizeTerminalPrompt`). |
| **AG-17 정합성 오탐 방지** | `--to human` 라우팅 규칙은 `allowed_from`·`allowed_transitions` 위반만 충돌로 집계하고, 스레드 실행 전 미충족 `required_gates`는 정상 동작으로 처리. |

---

## 6. 실행 및 검증 로드맵

- **Stage 1**: PLAN 계약 동결 → DEV 구현(`make build`, `make gate-fast`) → TEST(`go test -race ./internal/hub/handoff/... ./internal/hub/setup/... ./cmd/guard/...`) → REVIEW 최종 승인 → 커밋 체크포인트.
- **Stage 2**: PLAN 웹 계약 동결 → DEV 구현(`make build-web-full`, `make lint-web`, `make lint-frontend`, `make contract-check-frontend`) → TEST(`make review-web`, `make test-frontend`) → REVIEW 최종 승인 → `AG-16` 최종 완료 보고.
