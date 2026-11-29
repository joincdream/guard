# [13_handoff_v2_ticket_design.md] Handoff v2 상세 설계서: 티켓 상태 머신, 구조화 메시지 규격 및 자동화

> **상태**: Contract-Ready (FR & Go 계약 명세 완료)  
> **기반 문서**: [08_handoff_protocol.md](./08_handoff_protocol.md), [12_custom_mode_plan.md](./12_custom_mode_plan.md), [14_plan_dev_contract_boundary_design.md](./14_plan_dev_contract_boundary_design.md), [02_tui_handoff_ux_contract.md](./contract/02_tui_handoff_ux_contract.md)  
> **관련 코드**: `internal/hub/handoff/`, `cmd/guard/handoff.go`, `internal/adapters/hook/handler.go`, `internal/adapters/tui/handoff_modal.go`

---

## 1. 배경 및 현행(As-Is) 한계 분석

현행 `guard handoff` (v1)는 파일 기반 큐(`~/.guard/handoff/queue.json`), TUI 승인 모달(`guard top`), 조건부 Scope Lock의 뼈대를 갖추고 있으나, 실제 멀티 에이전트 협업에서 다음 세 가지 구조적 마찰이 확인됩니다.

### 1.1 수동 개입 과다 (Manual Friction)
1. **수신 자동화 미구현**:
   - `internal/adapters/hook/handler.go`는 현재 `PreToolUse` 이벤트만 처리하며, `SessionStart` / `PreInvocation` 훅을 통한 `injectSteps` 자동 주입이 구현되어 있지 않습니다.
   - `cmd/guard/handoff.go`에도 `watch` 서브커맨드가 아직 존재하지 않습니다.
   - 결과적으로 사용자가 `guard top`에서 승인하더라도, 수신 세션 창으로 이동해 *"인박스 확인해줘"*라고 수동 프롬프트를 입력해야 합니다.
2. **발신·응답 절차의 분절**:
   - 에이전트가 작업 완료 후 결과를 돌려주려면 `guard handoff ack <id>`와 `guard handoff send --parent <id> --to ... --type ... -m ...`를 매번 별도로 조합해 실행해야 합니다.
   - 커스텀 모드(`12_custom_mode_plan.md`) 지원 과정에서도 `queue.go`의 `ConsumePendingForMode`가 여전히 기본 4개 모드(`ValidAgentMode`)만 허용하는 제약이 남아 있습니다.

### 1.2 모드 간 메시지 규격 부재 (Unstructured Messages)
- 현행 `HandoffItem`은 `Summary`(단문), `References`, `Targets`, `Payload`(자유 텍스트)만 가지며, `FormatEnvelope`도 `task`/`verify`/`fix`/`review` 모두 동일한 템플릿으로 렌더링합니다.
- 이로 인해 다음과 같은 정보가 매번 에이전트의 프롬프트 작성 품질에 따라 누락됩니다:
  - `PLAN → DEV` (`task`): 완료 기준(Acceptance Criteria), 제외 범위
  - `DEV → TEST` (`verify`): 실행할 테스트 명령, 검증 포인트, 변경 요약
  - `TEST → DEV` (`fix`): 결함 심각도(Severity), 재현 절차, 기대 vs 실제 결과
  - `DEV → PLAN/REVIEW` (`review`): 명확한 의사결정 질문과 선택지
  - **완료 회신(`ack`)**: `ack` 명령에 결과 요약·산출물·상태를 담을 수 없어 원 티켓만 봐서는 어떻게 해결되었는지 알 수 없습니다.

### 1.3 거친 4단계 상태 모델의 가시성 부족
- 현행 `HandoffStatus`는 `pending`, `approved`, `rejected`, `acked` 4가지만 존재합니다.
- **전달 단계 / 수신·처리 단계 / 응답 대기 단계**가 구분되지 않아 다음 상황을 판별할 수 없습니다:
  - `approved` 상태가 *"수신 세션 미실행으로 버퍼링 중"*인지, *"인박스에 전달됐으나 에이전트가 아직 읽지 않음"*인지, *"에이전트가 실제 작업 중"*인지 구분 불가.
  - 작업 도중 타 모드에 질의·재검증을 요청하고 **응답을 기다리는 상태**를 표현할 수 없음.
  - 티켓의 상태 변화 이력(언제 승인·전달·착수·대기·완료되었는지)을 추적할 수 없음.

---

## 2. 티켓 상태 기반 라이프사이클 (Ticket State Machine)

`guard`의 경량 파일 기반 아키텍처를 유지하면서도 이슈 트래커(Jira/Linear) 수준의 명확한 진행 가시성을 제공하기 위해, 핸드오프 티켓을 **4개 대단계(Phase) · 8개 상태(Status)**로 재설계합니다.

### 2.1 상태 정의 (4 Phase / 8 Status)

| 단계 (Phase) | 상태 (`HandoffStatus`) | 의미 | 주요 주체 |
| :--- | :--- | :--- | :--- |
| **1. 전달 단계 (Dispatch)** | `pending_approval` | 티켓이 생성되어 사용자 승인 게이트 대기 중 *(v1 `pending` 호환)* | 발신 에이전트 → 사용자 |
| | `queued` | 사용자 승인 완료. 대상 모드의 활성 세션이 없어 오프라인 버퍼 대기 중 | 시스템(Hub) |
| | `delivered` | 활성 수신 세션에 배정 및 인박스 전달 완료. 아직 착수 전 | 시스템(Hub/Launcher) |
| **2. 처리 단계 (Processing)** | `in_progress` | 수신 에이전트가 티켓을 수령(`start` 또는 훅 자동 주입)하여 실제 작업 수행 중 | 수신 에이전트 |
| **3. 응답 대기 단계 (Waiting)** | `waiting_response` | 처리 중 발신자/타 모드/사용자에게 질의·검토·재검증(자식 티켓)을 보내고 회신을 대기 중 | 수신 에이전트 ↔ 타 노드 |
| **4. 종료 단계 (Terminal)** | `resolved` | 작업 완료 및 결과(`Resolution`) 기록 완료 *(v1 `acked` 호환)* | 수신 에이전트 |
| | `rejected` | 승인 단계 또는 수신 검토 단계에서 반려됨 (사유 필수/권장) | 사용자 / 수신 에이전트 |
| | `cancelled` | 발신자 또는 사용자가 진행 중이던 티켓을 취소함 | 발신자 / 사용자 |

### 2.2 상태 전이 다이어그램

```mermaid
stateDiagram-v2
    [*] --> pending_approval : send (티켓 생성)
    pending_approval --> queued : approve (활성 세션 없음)
    pending_approval --> delivered : approve (활성 세션 존재)
    pending_approval --> rejected : reject (사용자 반려)
    pending_approval --> cancelled : cancel

    queued --> delivered : 수신 세션 기동 (Consume)
    queued --> cancelled : cancel

    delivered --> in_progress : start / 훅 자동 주입
    delivered --> rejected : reject (수신 측 반려)
    delivered --> cancelled : cancel

    in_progress --> waiting_response : ask / 자식 티켓 발행 (--parent)
    in_progress --> resolved : resolve / reply (작업 완료)
    in_progress --> cancelled : cancel

    waiting_response --> delivered : 자식 티켓 resolved (회신 도착)
    waiting_response --> in_progress : resume (수동 재개)
    waiting_response --> cancelled : cancel

    resolved --> [*]
    rejected --> [*]
    cancelled --> [*]
```

### 2.3 상태 전이 규칙 및 부수 효과 (Side Effects)

| From | To | 트리거 | 허용 주체 | 자동 부수 효과 |
| :--- | :--- | :--- | :--- | :--- |
| `pending_approval` | `queued` | `approve` (활성 세션 없음) | 사용자(TUI/CLI) 또는 자동 승인 정책 | `ApprovedAt` 기록, 모드 대기열 유지 |
| `pending_approval` | `delivered` | `approve` (활성 세션 있음) | 사용자(TUI/CLI) 또는 자동 승인 정책 | `To.SessionID` 바인딩, 인박스 기록, **조건부 Scope Lock 적용** |
| `pending_approval` | `rejected` | `reject -m "..."` | 사용자(TUI/CLI) | `RejectReason` 기록, 발신 세션 알림 |
| `queued` | `delivered` | 세션 런처 기동 / `watch` | 시스템(Launcher/Hub) | `To.SessionID` 바인딩, 인박스 기록, **조건부 Scope Lock 적용** |
| `delivered` | `in_progress` | `handoff start <id>` 또는 `PreInvocation`/`SessionStart` 주입 | 수신 에이전트 / Hook | `StartedAt` 기록, 세션 `ActiveHandoffID` 설정 |
| `in_progress` | `waiting_response` | `handoff ask <parent> --to ...` 또는 `--parent <id>` 발행 | 수신 에이전트 | `WaitingForID`(자식 티켓 ID) 연결 |
| `waiting_response` | `delivered` | 연결된 자식 티켓이 `resolved` 됨 | 시스템(Hub) | 자식 티켓의 `Resolution`을 부모 세션 인박스에 자동 전달 |
| `in_progress` / `delivered` | `resolved` | `handoff resolve <id>` / `handoff reply <id>` | 수신 에이전트 | `Resolution` 기록, **Scope Lock 자동 해제**, 부모 티켓 자동 기상 |
| 비종료 상태 전체 | `cancelled` | `handoff cancel <id> -m "..."` | 발신자 / 사용자 | **Scope Lock 자동 해제**, 대기 중인 자식 티켓 알림 |

### 2.4 Parent-Child 스레드 자동 연동 (응답 대기 흐름)

`DEV`가 `PLAN`의 작업 티켓(`T-1`)을 처리하다가 스펙 확인이 필요해 `PLAN`에 질의(`T-2`)를 보내는 경우의 상태 흐름입니다.

```mermaid
sequenceDiagram
    participant PLAN as PLAN 세션
    participant Hub as Handoff Hub
    participant DEV as DEV 세션

    Note over Hub: T-1: delivered -> in_progress (DEV 작업 착수)
    DEV->>Hub: guard handoff ask T-1 --to plan -m "동시성 락 스펙 확인"
    Note over Hub: T-2 생성 (pending_approval -> delivered to PLAN)<br/>T-1 자동 전이: in_progress -> waiting_response (WaitingFor: T-2)
    PLAN->>Hub: guard handoff reply T-2 -m "Redis 분산 락 대신 파일 Flock 사용"
    Note over Hub: T-2 전이: in_progress -> resolved<br/>T-1 자동 전이: waiting_response -> delivered (회신 Envelope 주입)
    Hub-->>DEV: 훅/watch 통해 T-2 회신 내용 자동 전달
    Note over Hub: T-1 전이: delivered -> in_progress (DEV 작업 재개)
    DEV->>Hub: guard handoff resolve T-1 -m "구현 및 단위 테스트 완료"
    Note over Hub: T-1 전이: in_progress -> resolved + Scope Lock 해제
```

### 2.5 v1 하위 호환성 매핑
기존 `queue.json` 데이터 및 CLI(`ack`)와의 호환성을 유지합니다.
- JSON 역직렬화 시 레거시 상태 자동 정규화:
  - `pending` → `pending_approval`
  - `approved` + `To.SessionID == ""` → `queued`
  - `approved` + `To.SessionID != ""` → `delivered`
  - `acked` → `resolved`
- CLI `guard handoff ack <id>`는 `guard handoff resolve <id>`의 별칭(Alias)으로 유지합니다.

---

## 3. 모드 간 표준 메시지 규격 (Structured Message Catalog)

모드 간 전달 메시지가 자유 텍스트에 의존하지 않도록 **공통 헤더(Envelope Metadata)**와 **유형별 구조화 본문(Typed Payload)**을 정의합니다.

### 3.1 표준 메시지 유형 (5종)

| Type | 대표 흐름 | 목적 | Scope Lock 적용 |
| :--- | :--- | :--- | :---: |
| `task` | `PLAN → DEV`, `TEST → DEV/ALL` | 신규 구현, 리팩토링, 커밋/PR 등 작업 위임 | 조건부 적용 (`Targets` + 쓰기 모드) |
| `verify` | `DEV → TEST` | 구현/수정 완료 후 블랙박스·회귀 검증 요청 | 미적용 |
| `fix` | `TEST → DEV`, `REVIEW → DEV` | 결함 또는 리뷰 지적 사항 수정 요청 | 조건부 적용 (`Targets` + 쓰기 모드) |
| `review` | `DEV → PLAN`, `DEV → REVIEW` | 설계 질의, 코드/보안 리뷰, 의사결정 요청 | 미적용 |
| `reply` | 임의 노드 → 원 발신 노드 | `review`/`verify`/`fix` 등에 대한 공식 회신 및 결론 전달 | 미적용 |

> 커스텀 모드(`guard-policy.yaml`에 정의된 `REVIEW`, `SECURITY`, `DOCS` 등) 역시 위 5종 유형을 그대로 조합해 사용합니다.

### 3.2 유형별 필수/권장 구조화 필드 (`StructuredFields`)

모든 티켓은 공통 필드(`ID`, `ParentID`, `Type`, `From`, `To`, `Summary`, `References`, `Targets`)를 가지며, `Type`에 따라 아래 구조화 필드(`Details`)를 포함합니다.

#### 1) `task` (작업 위임: `PLAN → DEV`)
```yaml
goal: "커스텀 모드 동적 라우팅 구현"
acceptance_criteria:
  - "guard-policy.yaml에 REVIEW 모드 추가 시 guard review 실행 가능"
  - "go test ./... 전체 통과"
out_of_scope:
  - "TUI 테마 색상 변경 제외"
```

#### 2) `verify` (검증 요청: `DEV → TEST`)
```yaml
changes_summary: "internal/core/evaluator.go 및 cmd/guard/main.go 동적 모드 추출 반영"
test_commands:
  - "go test ./internal/core/... ./cmd/guard/..."
verification_focus:
  - "존재하지 않는 모드 입력 시 오타 차단 동작 확인"
  - "세션 ID와 커스텀 모드명 충돌 여부 확인"
```

#### 3) `fix` (결함 수정 요청: `TEST/REVIEW → DEV`)
```yaml
defect_id: "DEF-005"
severity: "high" # critical | high | medium | low
repro_steps:
  - "LANG=fr_FR.UTF-8 환경에서 guard status 실행"
expected: "지원하지 않는 언어는 en으로 폴백"
actual: "빈 문자열 반환"
```

#### 4) `review` (설계 질의 / 코드 리뷰: `DEV → PLAN/REVIEW`)
```yaml
questions:
  - "ConsumePendingForMode에서 커스텀 모드의 Scope Lock 여부를 정책 필드로 제어할까요?"
options:
  - "A: 정책에 writable 플래그 추가"
  - "B: 허용된 write 규칙 존재 여부로 자동 판별"
```

#### 5) `reply` / `Resolution` (작업 완료 및 회신)
티켓이 `resolved` 될 때 티켓 자체에 기록되며, 부모 티켓이 있는 경우 부모 세션 인박스로 전달됩니다.
```yaml
outcome: "completed" # completed | answered | fixed | verified_pass | verified_fail | blocked
summary: "옵션 B(정책 write 규칙 기반 자동 판별)로 확정"
artifacts:
  - "doc/13_handoff_v2_ticket_design.md"
next_recommended_action: "DEV 세션에서 ShouldApplyScopeLock 수정 진행"
```

### 3.3 Markdown Envelope v2 포맷

수신 세션의 `~/.guard/sessions/<session-id>.inbox` 및 훅 `injectSteps`로 전달되는 표준 포맷입니다. 에이전트가 상태를 오인하지 않고 즉시 다음 행동으로 이어갈 수 있도록 **메타 헤더 + 구조화 본문 + 완료 명령 힌트**를 포함합니다.

```markdown
<!-- GUARD_HANDOFF_ENVELOPE: START (ID: hnd-20261129-a1b2c3d4, Type: fix, Status: delivered, Parent: hnd-20261129-00001111) -->
### 🎫 [Ticket: hnd-20261129-a1b2c3d4] FIX | TEST(sess-qa) → DEV(sess-dev)

**요약**: DEF-005 언어 폴백 결함 1건 수정 요청

**구조화 상세**:
- **Defect ID**: `DEF-005` (`high`)
- **재현 절차**: `LANG=fr_FR.UTF-8` 환경에서 `guard status` 실행
- **기대 동작**: 미지원 언어 시 `en` 폴백
- **실제 동작**: 빈 문자열 반환

**참조 문서 (Read-Only)**:
- @.guard/board/hnd-20261129-00001111.md *(전체 핑퐁 작업 로그 보드)*
- @doc/test/qa-phase4-report.md

**수정 허용 대상 (Scope Locked)**:
- `internal/i18n/detect.go`

> **다음 액션**:
> - 작업 착수: `guard handoff start hnd-20261129-a1b2c3d4` *(훅 자동 주입 시 생략)*
> - 질의 필요 시: `guard handoff ask hnd-20261129-a1b2c3d4 --to plan -m "<질의>"`
> - 완료 및 회신: `guard handoff reply hnd-20261129-a1b2c3d4 --outcome fixed -m "<수정 요약>" --to test --type verify`
<!-- GUARD_HANDOFF_ENVELOPE: END -->
```

---

## 4. 수동 작업 제거: 자동화 및 UX 개선 설계

### 4.1 수신 자동화 (Zero-Prompt Auto-Receive)
기존 `08_handoff_protocol.md` 6.3절의 2계층 모델을 **실제 코드 구현 범위까지 구체화**하고 티켓 상태 전이와 결합합니다.

1. **계층 1 — `SessionStart` / `PreInvocation` 훅 자동 주입 (`internal/adapters/hook`)**:
   - `EnsureWorkspaceHook`이 `.agents/hooks.json`에 `PreToolUse` 외 `SessionStart`, `PreInvocation` 훅(`guard hook --event <event>`)을 함께 등록합니다.
   - `Handler.Handle`이 `SessionStart` 또는 `PreInvocation` 이벤트를 받으면:
     1. 현재 세션(`sessionID`) 앞으로 `Status == delivered`이면서 아직 주입되지 않은(`!DeliveredHandoffIDs[id]`) 티켓을 조회합니다.
     2. 해당 티켓들의 Markdown Envelope v2를 `injectSteps[].systemMessage`로 반환합니다.
     3. 주입과 동시에 티켓 상태를 `delivered → in_progress`로 자동 전이하고, 세션의 `DeliveredHandoffIDs` 및 `ActiveHandoffID`를 갱신합니다.
   - **효과**: 사용자가 `guard top`에서 승인하면, 수신 에이전트 창에서는 별도의 *"인박스 확인해줘"* 프롬프트 없이 다음 턴 시작(또는 새 세션 기동)과 동시에 티켓이 주입되고 상태가 `in_progress`로 자동 전환됩니다.

2. **계층 2 — `guard handoff watch` + Reactive Wakeup**:
   - 유휴(Idle) 상태의 수신 세션이 백그라운드로 `guard handoff watch --session $GUARD_SESSION_ID`를 실행해 두면, `state.db` 변경 감지(WAL 변경 감시 또는 경량 폴링) 시 신규 `delivered` 티켓을 감지합니다.
   - 티켓을 `in_progress`로 전이한 뒤 Markdown Envelope v2(공유 보드 경로 포함)를 stdout에 출력하고 즉시 종료(Exit 0)하여 Antigravity의 Reactive Wakeup으로 에이전트를 자동 기상시킵니다.
3. **계층 3 (선택적 확장) — Stateless Worker 자동 기동 (`guard <mode> agy -p`)**:
   - 수신 모드의 활성 세션이 꺼져 있을 때 사용자가 `guard top` 모달에서 즉시 처리를 원하면, `guard <mode> agy -p "<Envelope>"`로 임시 워커 세션을 기동할 수 있습니다.
   - 새 대화로 열려도 **공유 작업 로그 보드(`.guard/board/<root-handoff-id>.md`)**를 통해 이전 핑퐁 맥락이 100% 복원되며, 처리 완료 시 임시 세션은 자동 종료·정리됩니다.

### 4.2 발신·응답 원스텝 자동화 (Single-Command Handoff)
에이전트와 사용자의 명령 입력 부담을 줄이기 위해 고수준 워크플로우 서브커맨드를 도입합니다.

| 목적 | 기존(v1) 수동 절차 | 개선(v2) 단일 명령 |
| :--- | :--- | :--- |
| 작업 완료 + 결과 회신 | `ack <id>` 후 별도로 `send --parent <id> ...` 실행 | `guard handoff reply <id> --outcome fixed -m "요약" [--forward-to test --type verify]` |
| 처리 중 질의 (응답 대기) | `send --parent <id> --to plan --type review ...` (부모 상태 미변경) | `guard handoff ask <id> --to plan -m "질의" --q "..."` *(부모 자동 `waiting_response`)* |
| 단순 완료 (후속 없음) | `guard handoff ack <id>` (결과 기록 불가) | `guard handoff resolve <id> --outcome completed -m "요약" --ref <산출물>` |
| 수정 파일 대상 지정 | 매번 `--targets` 수동 나열 | `--targets-from-git` 플래그로 `git diff --name-only` 자동 수집 |

### 4.3 정책 기반 승인 게이트 (Trust Policy: Manual vs Opt-in Auto-Approve)
기본값은 기존과 동일하게 **Human-in-the-loop (`manual`)**을 유지하되, 반복적인 내부 왕복(예: 단순 `reply`나 신뢰된 모드 간 전환)의 수동 승인 피로를 줄이기 위해 `guard-policy.yaml`에 선택적 `handoff` 섹션을 지원합니다.

```yaml
handoff:
  default_approval: manual # manual (기본값) | auto
  auto_approve_rules:
    - type: reply          # 질의에 대한 회신은 사용자 승인 없이 즉시 부모 세션으로 전달
    - from: dev
      to: test
      type: verify         # DEV -> TEST 검증 요청은 읽기 전용 세션이므로 자동 승인 허용
  require_manual_if_scope_lock: true # Scope Lock이 수반되는 task/fix는 항상 수동 승인 강제
```

> **보안 불변식**: `guard handoff approve` 명령어 자체는 여전히 `internal/core/command.go`에서 에이전트의 직접 실행을 차단합니다. 자동 승인은 오직 사용자가 직접 작성한 `guard-policy.yaml`의 규칙에 의해 `guard` 바이너리 내부에서만 평가됩니다.

### 4.4 Scope Lock 자동 라이프사이클 연동
- **적용(Lock)**: 티켓이 `delivered` 될 때 `ShouldApplyScopeLock`이 참이면 대상 세션의 `AllowedWritePaths`에 `Targets`를 바인딩합니다.
  - 개선 사항: `ShouldApplyScopeLock`이 하드코딩된 `ModeDev`/`ModeAll` 대신 정책의 쓰기 가능 모드(커스텀 모드 포함)를 판별하도록 확장합니다.
- **해제(Release)**: 티켓이 `resolved` 또는 `cancelled` 되면 해당 티켓으로 바인딩된 `AllowedWritePaths`를 자동 해제합니다(동일 세션에 다른 활성 `in_progress` 티켓이 있으면 그 티켓의 `Targets`로 재계산).

### 4.5 `guard top` TUI 티켓 보드 UX 개선
기존 `02_tui_handoff_ux_contract.md`의 요약 모달을 유지하면서, 하단 `Handoff Queue` 패널을 **티켓 상태 보드**로 고도화합니다.

- **상태별 컬러 배지**:
  - `pending_approval`: 노란색 `[APPROVAL]` (승인 모달 자동 팝업)
  - `queued`: 회색 `[QUEUED]` (세션 미실행 대기)
  - `delivered`: 하늘색 `[DELIVERED]` (전달 완료, 미착수)
  - `in_progress`: 초록색 `[WORKING]` (처리 중)
  - `waiting_response`: 보라색 `[WAITING]` (응답 대기 중, `↳ T-2` 표시)
  - `resolved` / `rejected` / `cancelled`: 흐린 회색 (필터 토글 가능)
- **스레드 트리 표시**: `ParentID`가 있는 자식 티켓은 부모 아래 `└─`로 들여쓰기하여 *"어떤 티켓이 어떤 질의의 응답을 기다리는지"* 한눈에 파악합니다.
- **티켓 상세 오버레이 (`[D]` 키)**: 선택한 티켓의 구조화 필드(`Details`), 결과(`Resolution`), 그리고 상태 전이 타임라인(`History`)을 표시합니다.

---

## 5. 하이브리드 로컬 스토리지 아키텍처 (SQLite + Append-Only Markdown 보드)

v2의 8단계 상태 머신, Parent-Child 동시 전이, 장기 핑퐁 맥락 복원을 단일 `queue.json`(전역 `Flock`, 200건 초과 시 삭제, 워크스페이스 혼재)으로 처리하는 한계를 해결하기 위해 **Control Plane(SQLite)과 Data Plane(Markdown 공유 보드)**을 분리한 하이브리드 스토리지를 채택합니다.

### 5.1 스토리지 컴포넌트 아키텍처 및 세션 간 정보 교환

스토리지는 **상태 관리(State DB)**와 **작업 맥락 공유(Shared Board)**를 중심으로 하되, 멀티 세션 라우팅과 안전한 동시 쓰기를 보장하기 위해 **Session & Scope Registry**, **Handoff Coordinator (Single Writer)**, **Delivery & Wakeup Bridge** 컴포넌트를 함께 구성합니다.

```mermaid
flowchart TB
    subgraph Agents["에이전트 세션 (PLAN / DEV / TEST / Custom)"]
        Sender["발신 세션 (Mode A)"]
        Receiver["수신 세션 (Mode B)"]
    end

    subgraph Control["관제 및 승인 게이트"]
        Top["guard top (TUI 관제탑)\n사용자 승인 · 티켓 모니터링"]
    end

    subgraph Gateway["Single Writer 계층"]
        Hub["Handoff Coordinator\n(CLI / Router / State Machine)\n상태 전이 · 보드 Append · Lock 원자 처리"]
    end

    subgraph Storage["Hybrid Local Storage (.guard/)"]
        StateDB[("State DB\n(state.db, SQLite WAL)\n티켓 상태 · 스레드 트리 · 전이 이력")]
        Board[("Shared Work Board\n(board/<root-id>.md)\nAppend-Only 핑퐁 작업 로그")]
        SessReg[("Session & Scope Registry\n(sessions/<id>.json + .inbox)\n활성 세션 · Scope Lock · 인박스")]
    end

    subgraph Delivery["수신 전달 계층"]
        Bridge["Delivery & Wakeup Bridge\n(guard hook / handoff watch)\n경량 Envelope + 보드 경로 주입"]
    end

    %% 1. 발신 흐름
    Sender -->|"1. send / ask / reply / resolve\n(요약 · 구조화 필드 · 참조)"| Hub

    %% 2. 사용자 승인 흐름
    StateDB -.->|"2. pending_approval 조회"| Top
    Board -.->|"원문 로그 열람 [V]"| Top
    Top -->|"3. approve / reject [Enter]"| Hub

    %% 3. Single Writer 원자적 저장
    Hub -->|"4a. 상태 전이 트랜잭션\n(부모-자식 상태 동시 갱신)"| StateDB
    Hub -->|"4b. 라운드 로그 Append\n(불변 작업 이력 누적)"| Board
    Hub -->|"4c. 세션 매칭 · Scope Lock 적용/해제\n· 인박스 기록"| SessReg

    %% 4. 수신 및 맥락 복원 흐름
    StateDB -.->|"5a. delivered 티켓 감지"| Bridge
    SessReg -.->|"5b. 인박스 및 주입 이력 확인"| Bridge
    Bridge -->|"6. Envelope 주입 & 자동 기상\n(티켓 메타 + @board/<root-id>.md)"| Receiver
    Board -.->|"7. Read-Only 맥락 열람\n(전체 핑퐁 로그 복원)"| Receiver
    Receiver -->|"8. 결과 회신 / 다음 핑퐁\n(reply / ask / resolve)"| Hub
```

#### 스토리지 구성 컴포넌트 및 추가 필요 컴포넌트 역할

| 컴포넌트 | 구분 | 역할 | 세션 간 교환 데이터 |
| :--- | :--- | :--- | :--- |
| **State DB** (`state.db`, SQLite WAL) | 핵심 스토리지 (Control Plane) | 8단계 티켓 상태 머신, `root_id`/`parent_id` 스레드 트리, 전이 이력 관리 | 티켓 상태, 대기 관계(`waiting_for_id`), 승인/완료 타임스탬프 |
| **Shared Work Board** (`board/<root-id>.md`) | 핵심 스토리지 (Data Plane) | 루트 티켓 단위 순수 Append-Only 공유 작업 로그 (에이전트는 Read-Only) | 라운드별 작업 지시, 질의·결정(`Resolution`), 결함 재현 절차, 참조 산출물 |
| **Session & Scope Registry** (`sessions/*.json`, `.inbox`) | **필수 보조 스토리지** | 활성 세션(PID·모드) 조회, 조건부 `AllowedWritePaths`(Scope Lock) 바인딩, 중복 주입 방지(`DeliveredHandoffIDs`) | 라우팅 대상 세션 ID, 파일 쓰기 허용 범위, 미주입 인박스 큐 |
| **Handoff Coordinator** (`internal/hub/handoff`) | **필수 게이트웨이 (Single Writer)** | 에이전트/TUI의 모든 쓰기 요청을 단일 진입점으로 받아 DB 전이 + 보드 Append + Scope Lock을 원자적으로 동기화 | CLI 입력(`send`/`ask`/`reply`/`resolve`) → 정규화된 상태 및 로그 |
| **Delivery & Wakeup Bridge** (`hook` / `watch`) | **필수 전달 브리지** | `delivered` 티켓을 감지해 `SessionStart`/`PreInvocation` 훅 주입 또는 `watch` Reactive Wakeup 수행 | 경량 Markdown Envelope (티켓 ID + 상태 + `@board/<root-id>.md` 포인터) |

### 5.2 역할 분리 요약 (Control Plane vs Data Plane)

| 계층 | 저장소 | 담당 역할 | 핵심 이점 |
| :--- | :--- | :--- | :--- |
| **Control Plane** | **SQLite (`state.db`, WAL 모드)** | 티켓 상태 머신, `root_id`/`parent_id` 스레드 관계, 전이 이력, Scope Lock 연동, `guard top` 쿼리 | ACID 트랜잭션(부모-자식 동시 전이), WAL 기반 비차단 동시 읽기, Pure-Go(`modernc.org/sqlite`) 단일 바이너리 유지 |
| **Data Plane** | **Append-Only Markdown 보드** (`board/<root-handoff-id>.md`) | 핑퐁 라운드별 작업 지시, 질의·회신, 결함 리포트, 결정 사항(`Resolution`) 누적 기록 | **LLM과 사람이 가장 잘 읽는 공유 작업 로그**, 새 대화(`agy -p`) 기동 시에도 파일 1개로 전체 맥락 100% 복원 |

> **핫 패스 격리 원칙**: 매 툴 호출마다 실행되는 `PreToolUse` 정책 판정 경로는 기존처럼 저지연 파일/메모리 기반으로 유지하며, SQLite는 Handoff 티켓·스레드 관리 계층에만 적용합니다.

### 5.3 워크스페이스 단위 디렉토리 레이아웃

```text
<workspace>/.guard/                 # .gitignore에 등록 (로컬 런타임 저장소)
├── state.db                        # SQLite (WAL): 티켓 상태·전이·스레드 메타데이터
├── state.db-wal
├── state.db-shm
└── board/
    ├── hnd-20261129-a1b2.md        # 루트 handoff_id 단위 Append-Only 작업 로그 보드
    └── hnd-20261129-c3d4.md
```

- **워크스페이스 격리**: 기존 `~/.guard/handoff/queue.json` 전역 공유 문제를 해소해 프로젝트 간 티켓 혼재를 원천 차단합니다.
- **루트 `handoff_id` 1:1 매핑**: 별도의 `thread_id` 체계 없이 최초 발행된 티켓의 ID(`RootID`)를 보드 파일명으로 사용합니다.
  - 단발성 티켓: 자기 자신이 루트 → `board/<handoff-id>.md` 1개 생성.
  - 핑퐁 티켓(`--parent` / `ask` / `reply`): 자식 티켓이 생성되어도 **루트 티켓의 보드 파일 끝에 시간순으로 Append**합니다.

### 5.4 Append-Only 작업 로그 보드 규칙 및 포맷

1. **Single Writer 원칙 (에이전트는 Read-Only)**:
   - 에이전트가 보드 파일을 직접 `edit_file`로 편집하면 동시성 충돌 및 이전 기록 손실 위험이 있습니다.
   - 에이전트는 보드를 **읽기 전용(`read_file`)**으로만 참조하고, 모든 기록은 `guard handoff send / ask / reply / resolve` CLI를 통해 **`guard`가 SQLite 상태 전이와 마크다운 Append를 원자적으로 수행**합니다.
2. **순수 Append-Only 로그 포맷 (`board/hnd-20261129-a1b2.md`)**:

```markdown
# Ticket Board: hnd-20261129-a1b2

---
## [2026-11-29 10:10] TASK | PLAN -> DEV (`hnd-20261129-a1b2`)
- **요약**: 커스텀 모드 동적 라우팅 구현
- **참조**: `@doc/12_custom_mode_plan.md`
- **대상**: `internal/core/evaluator.go`, `cmd/guard/main.go`
- **완료 기준**: `go test ./...` 통과

---
## [2026-11-29 10:18] REVIEW (ASK) | DEV -> PLAN (`hnd-20261129-c3d4`, parent: `hnd-20261129-a1b2`)
- **질의**: `ConsumePendingForMode`에서 커스텀 모드 검증을 `IsKnownMode`로 통일할까요?

---
## [2026-11-29 10:21] REPLY | PLAN -> DEV (`hnd-20261129-c3d4`, outcome: `answered`)
- **결정**: `IsKnownMode`로 통일 확정. 기본 4모드 하드코딩 제거.

---
## [2026-11-29 10:35] VERIFY | DEV -> TEST (`hnd-20261129-e5f6`, parent: `hnd-20261129-a1b2`)
- **요약**: 구현 완료, 블랙박스 검증 요청
- **테스트 명령**: `go test ./internal/core/... ./cmd/guard/...`
```

### 5.5 SQLite 스키마 및 `Store` 인터페이스 초안

```sql
CREATE TABLE IF NOT EXISTS handoff_tickets (
    id              TEXT PRIMARY KEY,
    root_id         TEXT NOT NULL,          -- 최초 루트 티켓 ID (보드 파일명 기준)
    parent_id       TEXT,
    waiting_for_id  TEXT,
    type            TEXT NOT NULL,          -- task | verify | fix | review | reply
    status          TEXT NOT NULL,          -- 8종 상태
    from_mode       TEXT,
    from_session_id TEXT,
    to_mode         TEXT,
    to_session_id   TEXT,
    summary         TEXT NOT NULL,
    details_json    TEXT,                   -- HandoffDetails JSON
    references_json TEXT,
    targets_json    TEXT,
    resolution_json TEXT,                   -- HandoffResolution JSON
    reject_reason   TEXT,
    board_path      TEXT NOT NULL,          -- .guard/board/<root_id>.md
    created_at      DATETIME NOT NULL,
    updated_at      DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tickets_status    ON handoff_tickets(status);
CREATE INDEX IF NOT EXISTS idx_tickets_root_id   ON handoff_tickets(root_id);
CREATE INDEX IF NOT EXISTS idx_tickets_to_target ON handoff_tickets(to_mode, to_session_id, status);

CREATE TABLE IF NOT EXISTS handoff_transitions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ticket_id   TEXT NOT NULL REFERENCES handoff_tickets(id),
    from_status TEXT,
    to_status   TEXT NOT NULL,
    actor       TEXT NOT NULL,
    note        TEXT,
    created_at  DATETIME NOT NULL
);
```

- `internal/hub/handoff/store.go`에 `Store` 인터페이스를 정의하여 비즈니스 로직(라우터·상태 머신·CLI·TUI)과 저장소 구현(SQLite WAL + Markdown Board Writer)을 분리합니다.

---

## 6. 상세 기능 요구사항 (Functional Requirements & Invariants)

`DEV` 구현과 `TEST` 블랙박스 검증의 단일 기준(Single Source of Truth)이 되는 상세 기능 요구사항입니다.

### 6.1 기능 요구사항 (FR-1 ~ FR-10)

| ID | 영역 | 상세 요구사항 | 예외 및 경계 조건 |
| :--- | :--- | :--- | :--- |
| **FR-1** | **티켓 발행 (`Send`)** | 발신 노드가 `SendRequest`로 티켓을 생성한다. `ParentID`가 비어 있으면 `RootID = ID`, `ParentID`가 있으면 부모 티켓의 `RootID`를 상속한다. 생성 즉시 `board/<root_id>.md`에 로그를 Append한다. | `Summary` 공백, 잘못된 `Type`, 미등록 모드/안전하지 않은 ID는 `ErrInvalidItem` 반환. `ParentID`가 존재하지 않으면 `ErrNotFound`. |
| **FR-2** | **승인 및 라우팅 (`Approve`)** | `pending_approval` 티켓을 승인한다. 대상 모드의 활성 세션이 있으면 `delivered`로 전이 + 인박스 기록 + 조건부 Scope Lock 적용. 활성 세션이 없으면 `queued`로 전이(오프라인 버퍼). | `pending_approval` 외 상태에서 호출 시 `ErrInvalidTransition`. 에이전트의 `guard handoff approve` 직접 실행은 Core에서 차단. |
| **FR-3** | **정책 기반 자동 승인** | `guard-policy.yaml`의 `handoff.auto_approve_rules`에 매칭되면 `Send`/`Ask` 직후 자동으로 `Approve` 라우팅을 수행한다. 단 `require_manual_if_scope_lock: true`(기본값)이고 Scope Lock 대상이면 수동 승인(`pending_approval`)을 강제한다. | 정책 미설정 시 기본값은 전량 `manual`(`pending_approval`). |
| **FR-4** | **오프라인 버퍼 소비 (`ConsumeQueuedForMode`)** | 런처가 새 세션을 시작할 때 해당 모드의 `queued` 티켓들을 원자적으로 `delivered`로 전이하고 `To.SessionID` 바인딩 + 인박스 전달 + 조건부 Scope Lock을 적용한다. | 커스텀 모드 포함(`IsKnownMode(mode, knownModes)`). 동시 기동 시 SQLite 트랜잭션으로 중복 소비 방지. |
| **FR-5** | **작업 착수 (`Start`)** | 수신 세션이 `delivered` 티켓을 `in_progress`로 전이하고 `Session.ActiveHandoffID`를 갱신한다. `SessionStart`/`PreInvocation` 훅 주입 또는 `watch` 수신 시 자동 호출된다. | 이미 `in_progress`인 동일 세션의 재호출은 멱등(idempotent) 처리 또는 `ErrInvalidTransition` 정책 일관 유지. |
| **FR-6** | **질의 및 응답 대기 (`Ask`)** | `in_progress` 상태의 부모 티켓 처리 중 타 모드에 질의(`TypeReview`) 자식 티켓을 발행한다. **단일 SQLite 트랜잭션**으로 자식 생성 + 부모 `in_progress → waiting_response`(`WaitingForID = child.ID`) 전이 + 공유 보드 Append를 원자적으로 수행한다. | 부모가 `in_progress`가 아니면 `ErrParentNotActive` 반환. |
| **FR-7** | **완료 및 회신 (`Resolve` / `Reply`)** | 티켓을 `resolved`로 전이하고 `HandoffResolution`을 기록하며 공유 보드에 Append한다. 해당 티켓으로 바인딩된 Scope Lock을 자동 해제(또는 잔여 활성 티켓 기준으로 재계산)한다. 부모 티켓이 `waiting_response`이고 `WaitingForID == child.ID`이면 **부모를 자동으로 `delivered`로 복귀**시키고 부모 인박스에 회신 Envelope을 전달한다. `Reply`에 `ForwardTo`가 지정되면 후속 티켓 발행까지 원스텝으로 처리한다. | `resolved`/`rejected`/`cancelled` 상태에서 재호출 시 `ErrInvalidTransition`. |
| **FR-8** | **반려 및 취소 (`Reject` / `Cancel`)** | `Reject`는 `pending_approval` 또는 `delivered` 티켓을 `rejected`로 전이(`RejectReason` 기록). `Cancel`은 비종료 상태 티켓을 `cancelled`로 전이하고 Scope Lock을 해제한다. | 종료 상태(`resolved`/`rejected`/`cancelled`) 티켓은 반려/취소 불가(`ErrInvalidTransition`). |
| **FR-9** | **무프롬프트 수신 (`Hook` & `Watch`)** | (1) `SessionStart`/`PreInvocation` 훅 호출 시 해당 세션의 미주입 `delivered` 티켓을 `injectSteps`로 반환하고 `DeliveredHandoffIDs` 기록 + `in_progress` 전이. (2) `Watch`는 `delivered` 티켓 도착까지 블로킹 대기 후 `in_progress` 전이 및 Envelope stdout 출력 후 Exit 0 종료. | `Watch` 타임아웃 도달 시 에러 코드(예: Exit 2 / `ErrWatchTimeout`) 반환. `pending_approval` 티켓에는 절대 반응하지 않음. |
| **FR-10** | **v1 호환 및 마이그레이션** | 기존 `~/.guard/handoff/queue.json`이 존재하고 `state.db`가 비어 있으면 최초 초기화 시 레거시 상태를 매핑(`pending→pending_approval`, `approved→queued/delivered`, `acked→resolved`)해 1회 자동 이관한다. CLI `ack`는 `resolve` 별칭으로 유지한다. | 마이그레이션 실패 시 기존 `queue.json`을 훼손하지 않는다. |

### 6.2 핵심 불변식 (Invariants)
1. **Single Writer 일관성**: `state.db` 상태 전이와 `board/<root_id>.md` Append는 반드시 `Coordinator`를 통해서만 수행되며, 에이전트가 보드 파일을 직접 수정하지 않는다.
2. **Board Append-Only**: `board/<root_id>.md`는 생성 이후 기존 내용을 덮어쓰거나 삭제하지 않고 오직 파일 끝에만 로그 블록을 추가한다.
3. **워크스페이스 격리**: 모든 스토리지(`state.db`, `board/*.md`)는 `<workspace>/.guard/` 하위에 격리되며, 타 프로젝트 티켓과 섞이지 않는다.
4. **핫 패스 격리**: `PreToolUse` 정책 판정 경로는 `state.db`에 의존하지 않으며 기존 저지연 경로를 유지한다.
5. **경계 불침범**: [14_plan_dev_contract_boundary_design.md](./14_plan_dev_contract_boundary_design.md)에 따라 `DEV`는 아래 7절의 계약 파일(`model.go`, `contract.go`, `contract_check_test.go`)을 수정하거나 계약 외 Exported 심볼·그림자 DTO를 신설할 수 없다.

---

## 7. Go 계약 명세 (PLAN 소유 / DEV Read-Only Contract)

본 절의 모든 타입, 상수, 에러, 인터페이스, 생성자 및 함수 시그니처는 `PLAN`이 확정하는 **공식 Go 계약**입니다. `DEV`는 별도 구현 파일(`sqlite_store.go`, `board_writer.go`, `coordinator.go`, `watcher.go`, `envelope.go`)에서 본 계약을 구현합니다.

### 7.1 데이터 모델 및 DTO (`internal/hub/handoff/model.go`)

```go
package handoff

import (
	"errors"
	"time"
)

// --- Status & Type ---

type HandoffStatus string

const (
	StatusPendingApproval HandoffStatus = "pending_approval" // v1 "pending" 호환
	StatusQueued          HandoffStatus = "queued"           // 승인됨, 오프라인 버퍼 대기
	StatusDelivered       HandoffStatus = "delivered"        // 수신 세션 인박스 전달 완료
	StatusInProgress      HandoffStatus = "in_progress"      // 수신 세션 작업 착수
	StatusWaitingResponse HandoffStatus = "waiting_response" // 자식 티켓/질의 회신 대기
	StatusResolved        HandoffStatus = "resolved"         // v1 "acked" 호환
	StatusRejected        HandoffStatus = "rejected"         // 반려
	StatusCancelled       HandoffStatus = "cancelled"        // 취소

	// v1 레거시 별칭 (JSON 마이그레이션 및 하위 호환용)
	StatusPending  HandoffStatus = "pending"
	StatusApproved HandoffStatus = "approved"
	StatusAcked    HandoffStatus = "acked"
)

type HandoffType string

const (
	TypeTask   HandoffType = "task"
	TypeVerify HandoffType = "verify"
	TypeFix    HandoffType = "fix"
	TypeReview HandoffType = "review"
	TypeReply  HandoffType = "reply"
)

// --- Sentinel Errors ---

var (
	ErrNotFound          = errors.New("handoff item not found")
	ErrInvalidItem       = errors.New("invalid handoff item")
	ErrInvalidTransition = errors.New("invalid handoff status transition")
	ErrInvalidSessionID  = errors.New("invalid session ID")
	ErrParentNotActive   = errors.New("parent handoff is not in progress")
	ErrBoardWriteFailed  = errors.New("append to handoff board failed")
	ErrWatchTimeout      = errors.New("handoff watch timed out")
)

// --- Core Entities ---

type HandoffNode struct {
	Mode      string `json:"mode,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

type StatusTransition struct {
	From      HandoffStatus `json:"from,omitempty"`
	To        HandoffStatus `json:"to"`
	Actor     string        `json:"actor"` // "user", "system", "dev(sess-01)" 등
	Note      string        `json:"note,omitempty"`
	Timestamp time.Time     `json:"timestamp"`
}

type HandoffDetails struct {
	// task
	Goal               string   `json:"goal,omitempty"`
	AcceptanceCriteria []string `json:"acceptance_criteria,omitempty"`
	OutOfScope         []string `json:"out_of_scope,omitempty"`
	// verify
	ChangesSummary    string   `json:"changes_summary,omitempty"`
	TestCommands      []string `json:"test_commands,omitempty"`
	VerificationFocus []string `json:"verification_focus,omitempty"`
	// fix
	DefectID   string   `json:"defect_id,omitempty"`
	Severity   string   `json:"severity,omitempty"` // critical|high|medium|low
	ReproSteps []string `json:"repro_steps,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	Actual     string   `json:"actual,omitempty"`
	// review
	Questions []string `json:"questions,omitempty"`
	Options   []string `json:"options,omitempty"`
}

type HandoffResolution struct {
	Outcome               string    `json:"outcome"` // completed|answered|fixed|verified_pass|verified_fail|blocked
	Summary               string    `json:"summary"`
	Artifacts             []string  `json:"artifacts,omitempty"`
	NextRecommendedAction string    `json:"next_recommended_action,omitempty"`
	ResolvedBy            string    `json:"resolved_by,omitempty"`
	ResolvedAt            time.Time `json:"resolved_at"`
}

type HandoffItem struct {
	ID           string             `json:"id"`
	RootID       string             `json:"root_id"`                 // 최초 루트 티켓 ID (단발성 티켓은 ID와 동일)
	ParentID     string             `json:"parent_id,omitempty"`
	WaitingForID string             `json:"waiting_for_id,omitempty"`
	BoardPath    string             `json:"board_path"`              // .guard/board/<root_id>.md
	Type         HandoffType        `json:"type"`
	From         HandoffNode        `json:"from"`
	To           HandoffNode        `json:"to"`
	Summary      string             `json:"summary"`
	Details      *HandoffDetails    `json:"details,omitempty"`
	References   []string           `json:"references,omitempty"`
	Targets      []string           `json:"targets,omitempty"`
	Payload      string             `json:"payload,omitempty"` // 자유 텍스트 하위 호환 유지
	Status       HandoffStatus      `json:"status"`
	Resolution   *HandoffResolution `json:"resolution,omitempty"`
	RejectReason string             `json:"reject_reason,omitempty"`
	History      []StatusTransition `json:"history,omitempty"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

// --- Request / Response DTOs ---

type ListFilter struct {
	Status      HandoffStatus
	RootID      string
	ParentID    string
	ToMode      string
	ToSessionID string
	OnlyActive  bool // pending_approval | queued | delivered | in_progress | waiting_response
}

type SendRequest struct {
	ParentID   string
	Type       HandoffType
	From       HandoffNode
	To         HandoffNode
	Summary    string
	Details    *HandoffDetails
	References []string
	Targets    []string
	Payload    string
	Actor      string
}

type AskRequest struct {
	ParentID   string
	From       HandoffNode
	To         HandoffNode
	Summary    string
	Questions  []string
	Options    []string
	References []string
	Actor      string
}

type ResolveRequest struct {
	TicketID              string
	Outcome               string
	Summary               string
	Artifacts             []string
	NextRecommendedAction string
	Actor                 string
}

type ReplyRequest struct {
	ResolveRequest
	ForwardTo      *HandoffNode    // 선택: 완료와 동시에 후속 모드로 티켓 전달
	ForwardType    HandoffType     // ForwardTo 설정 시 사용
	ForwardTargets []string        // ForwardTo 설정 시 사용
	ForwardDetails *HandoffDetails // ForwardTo 설정 시 사용
}

type ApproveResult struct {
	Item        HandoffItem
	SessionID   string
	InboxPath   string
	ScopeLocked bool
	Buffered    bool // true면 queued 상태로 오프라인 대기
}

type AskResult struct {
	Parent HandoffItem // waiting_response 상태로 전이된 부모
	Child  HandoffItem // 신규 생성된 질의 자식 티켓
}

type ReplyResult struct {
	Resolved     HandoffItem  // resolved 처리된 원 티켓
	WokenParent  *HandoffItem // waiting_response에서 delivered로 복귀한 부모 (있는 경우)
	Forwarded    *HandoffItem // ForwardTo로 생성된 후속 티켓 (있는 경우)
}

type WatchOptions struct {
	SessionID    string
	Mode         string
	Timeout      time.Duration
	PollInterval time.Duration // 0이면 기본값(300ms) 사용
}

type BoardEntry struct {
	Ticket     HandoffItem
	EventLabel string // 예: "TASK", "REVIEW (ASK)", "REPLY", "RESOLVED"
	Note       string
	Timestamp  time.Time
}

type AutoApproveRule struct {
	From string      `yaml:"from,omitempty"`
	To   string      `yaml:"to,omitempty"`
	Type HandoffType `yaml:"type,omitempty"`
}

type TrustPolicy struct {
	DefaultApproval          string            `yaml:"default_approval,omitempty"` // "manual" (default) | "auto"
	AutoApproveRules         []AutoApproveRule `yaml:"auto_approve_rules,omitempty"`
	RequireManualIfScopeLock bool              `yaml:"require_manual_if_scope_lock,omitempty"`
}
```

### 7.2 핵심 인터페이스 및 생성자 계약 (`internal/hub/handoff/contract.go`)

```go
package handoff

import (
	"context"

	"guard/internal/hub/session"
)

// Store는 SQLite(WAL) 기반 티켓 상태·전이 이력 저장소 계약입니다. (Control Plane)
type Store interface {
	Create(ctx context.Context, item HandoffItem, initTransition StatusTransition) (HandoffItem, error)
	Get(ctx context.Context, id string) (*HandoffItem, error)
	List(ctx context.Context, filter ListFilter) ([]HandoffItem, error)
	ListThread(ctx context.Context, rootID string) ([]HandoffItem, error)
	Transition(ctx context.Context, id string, to HandoffStatus, tr StatusTransition, mutate func(*HandoffItem) error) (*HandoffItem, error)
	CreateChildAndWaitParent(ctx context.Context, parentID string, child HandoffItem, parentTr, childTr StatusTransition) (AskResult, error)
	ResolveAndWakeParent(ctx context.Context, id string, res HandoffResolution, childTr, parentTr StatusTransition) (resolved HandoffItem, wokenParent *HandoffItem, err error)
	ClaimQueuedForMode(ctx context.Context, mode, sessionID string, tr StatusTransition) ([]HandoffItem, error)
	Close() error
}

// BoardWriter는 루트 handoff_id 단위 순수 Append-Only 마크다운 보드 계약입니다. (Data Plane)
type BoardWriter interface {
	BoardPath(rootID string) (string, error)
	Append(entry BoardEntry) (string, error)
}

// Coordinator는 모든 쓰기 요청을 단일 진입점으로 받아 State DB + Board + Session/Scope Lock을
// 원자적으로 동기화하는 Single Writer 게이트웨이 계약입니다.
type Coordinator interface {
	Send(ctx context.Context, req SendRequest) (HandoffItem, error)
	Approve(ctx context.Context, id, actor string) (ApproveResult, error)
	Reject(ctx context.Context, id, reason, actor string) (HandoffItem, error)
	Cancel(ctx context.Context, id, reason, actor string) (HandoffItem, error)
	Start(ctx context.Context, id, sessionID, actor string) (HandoffItem, error)
	Ask(ctx context.Context, req AskRequest) (AskResult, error)
	Resolve(ctx context.Context, req ResolveRequest) (ReplyResult, error)
	Reply(ctx context.Context, req ReplyRequest) (ReplyResult, error)
	ConsumeQueuedForMode(ctx context.Context, mode, sessionID string) ([]HandoffItem, error)
	Get(ctx context.Context, id string) (*HandoffItem, error)
	List(ctx context.Context, filter ListFilter) ([]HandoffItem, error)
}

// Watcher는 delivered 티켓 도착을 감시해 Reactive Wakeup을 지원하는 계약입니다.
type Watcher interface {
	Watch(ctx context.Context, opts WatchOptions) (HandoffItem, string, error) // item, renderedEnvelope, err
}

// --- 구현체 생성자 시그니처 (DEV 구현 대상: 구현체 struct는 unexported로 숨기고 interface 반환) ---
// NewSQLiteStore(dbPath string) (Store, error)
// NewMarkdownBoardWriter(boardDir string) (BoardWriter, error)
// NewCoordinator(store Store, board BoardWriter, sessMgr *session.Manager, workspaceRoot string, knownModes []string, trust TrustPolicy) (Coordinator, error)
// NewWatcher(coord Coordinator, dbPath string) (Watcher, error)

// --- 패키지 레벨 순수 함수 시그니처 (DEV 구현 대상) ---
// ValidateStatusTransition(from, to HandoffStatus) error
// NormalizeLegacyStatus(raw HandoffStatus, hasAssignedSession bool) HandoffStatus
// FormatEnvelope(item HandoffItem, scopeLocked bool) (string, error)
// ShouldApplyScopeLock(item HandoffItem, targetMode string, writableModes []string) bool
// MigrateLegacyQueue(ctx context.Context, legacyQueuePath string, store Store, board BoardWriter) (int, error)
```

> **인터페이스 기반 구현 원칙**: `Store`, `BoardWriter`, `Coordinator`, `Watcher`의 구체 구현체(`sqliteStore`, `markdownBoardWriter`, `coordinator`, `watcher`)는 모두 소문자(`unexported`)로 숨기고, 생성자가 인터페이스를 반환하도록 설계합니다. 이로써 `DEV` 구현 파일에는 **신규 Exported `struct`가 0개**가 되며, Java식 `DefaultXxx` 타입 오염 없이 `guard audit --contract`의 공개 API 동결 규칙과 100% 정합을 이룹니다.

### 7.3 `Session` 및 `Hook` 경계 계약

- **`internal/hub/session/model.go` 확장**:
```go
type Session struct {
	// ... 기존 필드 유지 ...
	ActiveHandoffID     string   `json:"activeHandoffId,omitempty"`     // 현재 처리 중인 티켓 ID
	DeliveredHandoffIDs []string `json:"deliveredHandoffIds,omitempty"` // 훅 중복 주입 방지 목록
}
```
- **`internal/hub/session/manager.go` 추가 메서드 계약**:
  - `MarkHandoffDelivered(sessionID, handoffID string) (*Session, error)`
  - `SetActiveHandoff(sessionID, handoffID string) (*Session, error)`
- **`internal/adapters/hook/handler.go` 확장 계약**:
  - `HandleEvent(event string, r io.Reader) error` — `"PreToolUse"`는 기존 정책 판정 핫 패스 유지, `"SessionStart"` / `"PreInvocation"`은 미주입 `delivered` 티켓을 조회해 `injectSteps` 반환 후 `Coordinator.Start` + `MarkHandoffDelivered` 수행.

### 7.4 `contract_check_test.go` 잠금 대상 목록 (PLAN 소유)
`PLAN`은 아래 심볼을 `internal/hub/handoff/contract_check_test.go`에 컴파일 타임 단언으로 고정하며, 각 구현 파일(`DEV` 소유) 내부에도 `var _ Store = (*sqliteStore)(nil)` 형태로 `go build` 시점 검증을 둡니다:
- 생성자 시그니처 단언 (반환 인터페이스 포함): `NewSQLiteStore`, `NewMarkdownBoardWriter`, `NewCoordinator`, `NewWatcher`
- 순수 함수 시그니처 단언: `ValidateStatusTransition`, `NormalizeLegacyStatus`, `FormatEnvelope`, `ShouldApplyScopeLock`, `MigrateLegacyQueue`

### 7.5 CLI 서브커맨드 전체 체계 (`cmd/guard/handoff.go`)

```text
guard handoff send     --to <mode|sessionId> --type <task|verify|fix|review> -m "<summary>"
                       [--ref <file>...] [--targets <glob>...] [--targets-from-git]
                       [--parent <id>] [--criteria "<text>"...] [--test-cmd "<cmd>"...]
                       [--defect <id>] [--severity <level>] [--question "<text>"...]
guard handoff start    <id>                                    # delivered -> in_progress
guard handoff ask      <parent-id> --to <mode|sessionId> -m "<summary>" [--question "<text>"...]
                                                               # 자식 review 티켓 발행 + 부모 waiting_response 전이
guard handoff reply    <id> --outcome <outcome> -m "<summary>" [--ref <file>...]
                       [--forward-to <mode> --type <type>]     # resolve + (선택) 후속 티켓 발행 원스텝
guard handoff resolve  <id> [--outcome <outcome>] [-m "<summary>"] [--ref <file>...]
guard handoff ack      <id>                                    # resolve 별칭 (하위 호환)
guard handoff cancel   <id> [-m "<reason>"]                    # 티켓 취소 + Scope Lock 해제
guard handoff approve  <id>                                    # 사용자 전용 승인 (에이전트 실행 차단)
guard handoff reject   <id> [-m "<reason>"]                    # 반려
guard handoff inbox    [--all] [--status <status>] [--mode <mode>] [--session <id>] [--json]
guard handoff show     <id> [--json]                           # 티켓 상세 + 구조화 필드 + 상태 이력 타임라인 조회
guard handoff watch    [--session <id>] [--mode <mode>] [--timeout <dur>]
                                                               # delivered 티켓 대기 후 Envelope 출력 (Reactive Wakeup)
```

---

## 8. 단계별 구현 로드맵

### Phase 1. 하이브리드 스토리지 & 티켓 상태 머신 v2 (`internal/hub/handoff`, `internal/hub/session`)
- `Store` 인터페이스 분리 및 **SQLite WAL(`state.db`) + Append-Only Markdown 보드(`board/<root-id>.md`)** 구현 (워크스페이스 단위 격리, `.gitignore` 자동 등록).
- `HandoffStatus` 8종, `RootID`/`BoardPath`, `StatusTransition` 이력, `HandoffDetails`, `HandoffResolution` 추가 및 기존 v1 `queue.json` 데이터 마이그레이션/하위 호환 구현.
- `ValidateStatusTransition` 확장 및 Parent-Child 자동 상태 연동(`waiting_response` 진입/복귀)을 SQLite 트랜잭션으로 원자적 처리.
- `ConsumePendingForMode`의 `ValidAgentMode` 하드코딩을 `IsKnownMode(normMode, m.knownModes)`로 수정하여 커스텀 모드 오프라인 버퍼링 완전 지원.
- `ShouldApplyScopeLock` 커스텀 모드 대응 및 `resolved`/`cancelled` 시 Scope Lock 자동 해제 구현.

### Phase 2. 구조화 메시지 규격 & 고수준 CLI (`cmd/guard/handoff.go`, `envelope.go`)
- `FormatEnvelope` v2 구현 (유형별 구조화 섹션 + 다음 권장 CLI 액션 출력).
- `start`, `ask`, `reply`, `resolve`, `cancel`, `show` 서브커맨드 및 `--targets-from-git` 옵션 추가.
- `guard-policy.yaml`의 `handoff.auto_approve_rules` 파싱 및 `Enqueue` 단계 자동 승인 평가 연동.

### Phase 3. 무프롬프트 수신 자동화 (`internal/adapters/hook`, `internal/adapters/launcher`, `cmd/guard`)
- `SessionStart` / `PreInvocation` 훅 이벤트 처리 및 `injectSteps` 자동 주입 + `delivered → in_progress` 자동 전이 구현.
- `EnsureWorkspaceHook` 및 `.agents/rules/guard-workflow.md` 템플릿을 v2 워크플로우(`ask`/`reply`/`resolve`)에 맞게 갱신.
- `guard handoff watch` 구현 (유휴 세션 Reactive Wakeup 지원).

### Phase 4. `guard top` 티켓 상태 보드 UI (`internal/adapters/tui`)
- 8종 상태 배지, Parent-Child 스레드 트리 렌더링, 상태 필터링 추가.
- 티켓 상세/타임라인 오버레이(`[D]`) 및 `waiting_response` / `in_progress` 진행 현황 표시.
