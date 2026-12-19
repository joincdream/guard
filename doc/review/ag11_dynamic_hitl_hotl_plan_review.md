# [AG-11] HITL↔HOTL 동적 제어 기획·설계 사용자 관점 사전 리뷰 리포트

- **Jira 티켓**: `AG-11` — `HITL↔HOTL 동적 제어 기능 개발`
- **스레드 ID**: `hnd-20261219-48b4746e`
- **대상 핸드오프**:
  - 1차 리뷰: `hnd-20261219-48b4746e` (`PLAN(d456b4d6)` → `REVIEW(895e75e1)`)
  - 2차 재리뷰: `hnd-20261219-0f9f3de9` (`PLAN(d456b4d6)` → `REVIEW(895e75e1)`)
  - 3차 최종 리뷰: `hnd-20261219-6f9642f5` (`PLAN(d456b4d6)` → `REVIEW(895e75e1)`)
- **검토 일시**: 2026-12-19
- **검토 대상 문서**: `doc/task/25_ag11_dynamic_hitl_hotl_control_plan.md` (v3 개정본)
- **운영자 지시어 (최우선 기준)**:
  > *"기획 및 설계 내용이 기능 사용자를 대상으로 합리적이고 정당하게 설계되었는지를 검토해야 합니다. 당신은 세부 개발을 리뷰하는게 아닙니다. 비즈니스 목표와 기능을 실제로 달성할 수 있도록 설계되었는지 검토하는게 목적입니다."*
- **실제 동작 대조 근거**:
  - 핸드오프 자동 승인·Scope 동기화·템플릿: `internal/hub/handoff/coordinator.go`, `internal/hub/handoff/rules.go`, `cmd/guard/handoff.go`, `internal/hub/handoff/templates/`
  - 코어 평가기·훅·런처: `internal/core/evaluator.go`, `internal/core/command.go`, `internal/adapters/hook/handler.go`, `internal/adapters/launcher/launcher.go`
  - 웹 관제 상태·UI: `internal/adapters/web/internal/service/session_service.go`, `internal/adapters/web/internal/service/thread_service.go`, `web/src/App.vue`, `web/src/components/policy/PolicyCatalogPane.vue`, `web/src/components/session/SessionDetailPane.vue`
- **종합 판정 (v1 → v2 → v3 최종 리뷰)**:
  - **v1 판정 (`hnd-20261219-48b4746e`)**: 보완 필요 (`CHANGES REQUESTED` — Critical 2 · High 2 · Medium 2)
  - **v2 재리뷰 판정 (`hnd-20261219-0f9f3de9`)**: 보완 필요 (`CHANGES REQUESTED` — High 2 · Medium 1 · Minor 2, 사용자 핸드오프 `--to human` 및 비선형 자율 라우팅 추가 요청)
  - **v3 최종 판정 (`hnd-20261219-6f9642f5`)**: **최종 승인 (`APPROVED` — Phase 1 계약 동결 및 개발 착수 승인)** — 1·2차 리뷰에서 도출된 모든 비즈니스 목표 및 사용자 관점 요구사항(런타임 HITL↔HOTL 제어, 수동 Scope Lock 보호, 세션 일시정지 관제 정합성, `--to human` 사용자 에스컬레이션 및 회신, 스레드 보드 맥락 기반 비선형 자율 라우팅, 스레드별 연속 자동 승인 Circuit Breaker)이 누락·충돌 없이 정합적으로 설계에 반영되었습니다.

---

## 1. 합리적이고 정당하게 설계된 요소 (Strengths)

1. **Exception-Only 개입을 위한 통제 축 선정 (§1.1, §1.2)**:
   - 반복 위임 구간의 승인 피로를 줄이면서(HOTL), 이상 징후 발생 시 서버·세션 재시작 없이 즉시 제동을 걸 수 있도록(`Strict HITL`, `Pause`, `Scope Lock`) 설계한 목표 설정이 운영자의 실제 관제 니즈와 부합합니다.
2. **Git 워킹트리를 오염시키지 않는 Vault별 오버라이드 구조 (§1.3, §3.2)**:
   - `guard-policy.yaml` 원본을 직접 덮어쓰지 않고 `<workspace>/.guard/trust-override.json`으로 분리해 AG-7 멀티 Vault 격리를 유지하고, `1클릭 YAML 기본값 복원`을 제공한 판단은 정당합니다.
3. **OS 시그널 동결(`SIGSTOP`) 배제 및 훅 기반 일시정지 (§1.3, §3.1)**:
   - LLM 스트리밍 연결 끊김을 유발하는 프로세스 시그널 대신 `PreToolUse` 차단과 선택적 PTY 재개 알림으로 설계한 점은 에이전트 런타임 특성에 비추어 합리적입니다.

---

## 2. 비즈니스 목표 달성 및 사용자 관점 기획·설계 결함

### [CRITICAL-1] 고정 파이프라인(`PLAN → DEV → TEST → REVIEW → PLAN`)의 `NextAutoMode` 강제 주입이 결함 수정 분기·종료 조건·표준 3-모드 프로젝트를 깨뜨림

- **설계서 근거**: §1.1(4), §1.2, §3.2(1)·(2) — 자동 승인(HOTL) 시 기본 파이프라인 `PLAN → DEV → TEST → REVIEW → PLAN` 기준으로 단일 `NextAutoMode`를 산출하여, 실제 Blocker가 없는 한 `NextAutoMode`로 `guard handoff send`까지 즉시 발행하도록 템플릿에 삽입.
- **실제 동작 대조**: `internal/hub/handoff/model.go:63-68`, `internal/core/evaluator.go:8-14`, `internal/adapters/hook/handler.go:167`, `internal/adapters/launcher/launcher.go:460`.
- **목표 달성 실패 사유 (사용자 관점 문제)**:
  1. **실패·반려 분기에서 잘못된 모드로 자동 전달 유도**: 실제 검증·리뷰는 단방향 직선이 아닙니다. `TEST`에서 테스트가 실패하거나 `REVIEW`에서 결함이 발견되면 다음 행선지는 **`DEV (--type fix)`**(또는 계약 변경 시 `PLAN`)여야 합니다. 그런데 `ToMode=TEST`일 때 `NextAutoMode=REVIEW`, `ToMode=REVIEW`일 때 `NextAutoMode=PLAN`을 일괄 지시하면 **테스트가 깨졌는데도 `REVIEW`로 넘기거나 결함을 `PLAN`으로 넘기는 오동작**이 발생합니다.
  2. **종료점(Human Checkpoint) 상실 및 무한 순환 위험**: §1.2 사용자 가치는 *"사용자는 최종 리뷰/계획 보고서 확인과 실제 Blocker 판단에만 집중"*한다고 정의했으나, `REVIEW` 통과 후에도 `NextAutoMode=PLAN`으로 자동 `handoff send`를 지시하면 **완료된 작업이 멈추지 않고 `PLAN → DEV → TEST → REVIEW → PLAN...`으로 재순환**할 위험이 큽니다. 어디서 자율 주행을 멈추고 운영자에게 완료 보고할지(Terminal Condition)가 빠져 있습니다.
  3. **`REVIEW` 모드가 없는 워크스페이스에서 즉시 에러 발생**: `guard`의 내장 기본 모드는 `PLAN`, `DEV`, `TEST`, `ALL`이며 `REVIEW`는 `guard-policy.yaml`에 정의된 경우에만 존재하는 커스텀 모드입니다. 표준 3-모드 프로젝트에서 `TEST`에게 `--to review` 발행을 지시하면 `unsupported target mode "review"`로 실패합니다.
  4. **오프라인 버퍼 세션 기동 시 자율 완결 지시 유실 & AG-14 프리셋과의 충돌**: 대상 세션이 꺼져 있어 버퍼링(`Buffered: true`)된 티켓은 이후 세션 시작(`Launcher`) 또는 `PreInvocation` 훅에서 `HandoffItem`만 읽어 Envelope를 다시 렌더링합니다. `HandoffItem`에 자동 승인 여부가 영속화되지 않으면 오프라인 전달 시 HOTL 지시가 사라집니다. 또한 기존 AG-14의 경로별 기본 승인 지시어(`ApprovePreset.auto_apply`)가 HOTL 자동 승인 시에도 적용되는지 여부가 정의되지 않아 사용자에게 지시어 관리 혼선을 줍니다.
- **권고 보완 방향**:
  - 단일 `NextAutoMode` 강제 대신 **결과 조건부 라우팅 원칙**(통과 시 다음 단계 진행 또는 최종 단계 완료 대기 / 결함 발견 시 `dev --type fix` / 설계·계약 이슈 시 `plan --type review`)을 **현재 Vault에 실제 존재하는 모드(`AvailableModes`)** 범위 내에서만 안내하도록 재설계하십시오.
  - 자율 파이프라인의 **종료 단계(최종 검증/리뷰 통과 시 추가 `send` 없이 운영자 확인 대기)**를 명시하고, 티켓의 `AutoApproved` 여부를 영속화하며, AG-14 `auto_apply` 프리셋과의 관계를 정의하십시오.

---

### [CRITICAL-2] 실시간 Scope Lock이 ① 핸드오프 이벤트마다 자동 초기화되어 증발하고, ② 셸 명령 쓰기 및 `ALL` 모드에서 우회되어 통제 목표를 달성하지 못함

- **설계서 근거**: §1.1(2), §3.1(3), §3.3, §3.4(2), §4 — 실행 중인 세션의 `AllowedWritePaths`를 `guard-web`에서 즉시 수정해 쓰기 범위를 제한하고, `EvaluateRequest`에서 `!IsBypassMode(req.Mode)`일 때 `TargetPath` 일치 여부를 검사.
- **실제 동작 대조**: `internal/hub/handoff/coordinator.go:307, 414-429, 438, 541-560` (`reconcileWorkspaceScopes` / `SyncSessionScope`), `internal/core/evaluator.go:165-189`, `internal/core/command.go:536, 868-915`, `internal/hub/handoff/rules.go:258`.
- **목표 달성 실패 사유 (사용자 관점 문제)**:
  1. **운영자가 웹에서 설정한 Scope Lock이 다음 핸드오프 이벤트 직후 증발**: 현재 `Coordinator`는 티켓 `Approve`(HOTL 자동 승인 포함)나 스레드 `Close`/`Reopen`/`Delete`가 일어날 때마다 워크스페이스의 **모든 활성 세션**에 `SyncSessionScope`를 실행해 인박스 티켓의 `Targets`로 `AllowedWritePaths`를 통째로 덮어씁니다(티켓 `Targets`가 없거나 `PLAN`/`TEST`/`REVIEW` 모드면 `nil`로 해제). 결과적으로 운영자가 웹 UI에서 특정 세션의 쓰기 경로를 조여 놓아도, **몇 초 뒤 다른 세션 간 핸드오프가 한 번만 발생하면 운영자의 수동 Scope Lock이 자동으로 풀려버립니다**.
  2. **셸 명령어(`run_command`)를 통한 파일 쓰기 100% 우회**: `EvaluateRequest`에서 `TargetPath`는 `write_file`/`edit_file` 도구에만 존재하며, 셸 명령 도구는 `TargetPath`가 비어 있고 `CommandLine`으로만 평가됩니다. `TargetPath`만 검사하면 에이전트가 `write_file` 차단 직후 `sed -i`, `tee`, `cat <<EOF > ...`, `python3 -c` 등 셸 명령으로 잠금 범위 밖 파일을 수정하는 것을 전혀 막지 못합니다.
  3. **`ALL` 모드 세션에서의 보안 착시(False Sense of Security)**: UI에서는 `ALL` 모드 세션에도 Scope Lock 칩을 추가해 잠금 상태처럼 보여주지만, 평가기에서 `!IsBypassMode(req.Mode)`로 건너뛰면 실제로는 아무 파일이나 쓸 수 있습니다(기존 `ShouldApplyScopeLock`은 `ALL` 모드를 Scope Lock 적용 대상으로 보고 있어 기존 규칙과도 모순됩니다).
- **권고 보완 방향**:
  - **운영자 수동 Scope Lock(Manual Override)**과 **티켓 `Targets` 기반 자동 Scope**의 상태를 구분하여, 운영자가 수동 지정한 Scope Lock은 명시적으로 해제하기 전까지 `reconcileWorkspaceScopes`가 덮어쓰거나 초기화하지 않도록 보호하십시오.
  - Scope Lock 검사를 파일 도구(`TargetPath`)뿐 아니라 **셸 명령 쓰기 대상 경로 추출(`command.go`의 리다이렉션, `tee`, `sed -i`, 인라인 스크립트 쓰기 등)**에도 동일하게 적용하고, 운영자가 명시적으로 건 Scope Lock은 `ALL` 모드를 포함한 모든 모드에서 일관되게 강제(또는 강제 불가 모드는 UI에서 설정 자체를 차단)하십시오.

---

### [HIGH-1] `RequireManualIfScopeLock`(기본 `true`)와의 충돌로 인해 `PLAN → DEV` / `TEST → DEV` HOTL 스위치를 켜도 작동하지 않는 UX 함정 및 5개 고정 경로·접근성 한계

- **설계서 근거**: §1.1(1), §1.2, §3.4(2) — `PolicyCatalogPane.vue` 내에 5개 주요 경로(`plan → dev`, `dev → test`, `test → dev`, `dev → review`, `test → review`) 스위치와 `RequireManualIfScopeLock` 체크박스 및 `Strict HITL` 마스터 토글 배치.
- **실제 동작 대조**: `cmd/guard/handoff.go:57-62`, `internal/hub/handoff/coordinator.go:500-502`, `internal/hub/handoff/rules.go:236-259`, `web/src/App.vue`, `web/src/components/policy/PolicyCatalogPane.vue`.
- **목표 달성 실패 사유 (사용자 관점 문제)**:
  1. **"자동 승인 스위치를 켰는데 계속 수동 승인에 멈추는" 함정**: `guard`의 기본값은 `RequireManualIfScopeLock = true`이며, 표준 워크플로우에서 `DEV`로 가는 `task`(`plan → dev`)와 `fix`(`test → dev`, `review → dev`) 티켓은 대부분 `--targets`를 포함해 `ShouldApplyScopeLock == true`가 됩니다. 이 상태에서 운영자가 UI의 `plan → dev` 또는 `test → dev` HOTL 스위치를 `ON`으로 켜더라도, `RequireManualIfScopeLock`이 먼저 가로채 **사실상 거의 모든 `→ dev` 티켓이 자동 승인되지 않고 `pending_approval`에 멈춥니다**. 사용자 입장에서는 토글이 작동하지 않는 버그로 받아들여집니다.
  2. **고정 5개 경로 외 실제 사용 경로 제어 불가 및 기존 YAML 규칙 유실 위험**: 당장 본 리뷰에 사용된 `plan → review`를 비롯해 `review → dev`, `review → plan`, 커스텀 모드 경로를 UI에서 제어할 수 없으며, `guard-policy.yaml`에 정의된 세부 규칙(`type` 조건 포함 규칙 등)이 UI 토글 저장 시 덮어써져 유실될 수 있습니다.
  3. **긴급 제어(`Strict HITL`) 스위치의 낮은 접근성·가시성**: 운영자는 평소 스레드함(`ThreadList`/`ThreadDetail`)이나 세션 화면을 보며 관제합니다. 긴급 브레이크인 `Strict HITL`이 읽기 전용 정책 조회 탭(`PolicyCatalogPane`) 안에만 숨어 있으면 이상 징후 시 즉각적인 1클릭 전환이 어렵고, 현재 Vault가 `HOTL 자동 승인 활성` 상태인지 상단 헤더/사이드바에서 상시 인지할 수도 없습니다.
- **권고 보완 방향**:
  - `RequireManualIfScopeLock`과 `→ dev` 경로 토글 간의 우선순위를 UI에서 즉시 인지·조정할 수 있도록 설계(예: `RequireManualIfScopeLock` 활성 시 영향받는 경로에 경고/예외 안내 표시 또는 경로 규칙 단위로 명시적 제어)하십시오.
  - 하드코딩된 5개 경로 대신 현재 Vault의 `AvailableModes` 및 기존 `Base`/`Effective` 규칙(`type` 필터 보존 포함)을 기반으로 경로를 표시·편집하도록 확장하십시오.
  - 글로벌 상단 바(`AppShell`) 또는 사이드바 상단에 현재 Vault의 **HITL/HOTL 상태 배지 및 `Strict HITL` 1클릭 전환 진입점**을 배치하십시오.

---

### [HIGH-2] 세션 `Pause` 시 정책 위반(`BLOCKED`) 오탐 경보, 에이전트 재시도 폭주, 일시정지 세션에 대한 HOTL 자동 Wakeup Push 충돌

- **설계서 근거**: §1.1(3), §3.1(2)·(4), §3.3, §3.4 — `Paused == true`이면 `AppendEvent(..., RuleName: "session-paused", Decision: "deny")` 기록(`ViolationCount` 미증가).
- **실제 동작 대조**: `internal/adapters/web/internal/service/session_service.go:255-265` (`deriveSessionState`), `internal/adapters/web/internal/service/thread_service.go:93-98`, `internal/hub/handoff/coordinator.go:309-313`, `internal/hub/session/model.go:6` (`MaxEvents = 50`).
- **목표 달성 실패 사유 (사용자 관점 문제)**:
  1. **운영자의 의도적 일시정지가 정책 위반 장애(`BLOCKED`)로 오탐됨**: `ViolationCount`를 올리지 않더라도 `Events`에 `Decision: "deny"`가 2번 기록되면 `deriveSessionState`의 `countTrailingDenies >= 2` 규칙에 의해 세션 상태가 `BLOCKED`로 변하고 대시보드 `BlockedSessions` 경고 수치가 올라갑니다. 반대로 도구 호출 전에는 일시정지 세션임에도 `State`가 `IDLE`/`ACTIVE`로 남아 관제 상태가 왜곡됩니다.
  2. **일시정지해 둔 세션을 HOTL 자동 승인이 다시 깨움**: 운영자가 문제 세션을 `Pause`로 멈춰 놓았는데, 다른 세션이 보낸 티켓이 HOTL 자동 승인되면 `Coordinator.Approve()`가 일시정지된 세션의 PTY 소켓으로 Wakeup 프롬프트를 그대로 Push하여 에이전트를 강제로 깨우고 `deny`를 유발합니다.
  3. **에이전트 재시도 폭주(Retry Storm)로 인한 최근 작업 로그 유실**: `[GUARD PAUSED]` 차단 사유에 *"재시도·우회하지 말고 즉시 현재 턴을 종료하고 재개 안내를 대기하라"*는 지시가 없으면, 에이전트가 연속 재시도하며 `MaxEvents(50)` 버퍼를 `session-paused` 이벤트로 가득 채워 운영자가 확인해야 할 직전 작업 이력을 밀어냅니다.
- **권고 보완 방향**:
  - `SessionState`에 `PAUSED`를 최우선 상태로 반영(및 `countTrailingDenies`에서 `session-paused` 제외)하여 정책 위반 `BLOCKED`와 명확히 분리하고, 연속 `session-paused` 이벤트 중복 적재를 제한하십시오.
  - 수신 세션이 `Paused == true`인 경우 핸드오프 승인 시 **PTY Wakeup Push를 보류**(인박스 적재만 수행 후 `Resume` 시 전달)하도록 보호 규칙을 추가하십시오.
  - `Pause` 차단 응답 메시지에 에이전트의 즉시 턴 종료·재시도 금지 지침을 명시하십시오.

---

### [MEDIUM-1] 실행 중 세션의 실시간 모드 전환(`UpdateMode`) 시 에이전트 무자각으로 인한 연속 `DENY` 유발 및 인박스·Scope 재동기화 미정의

- **설계서 근거**: §1.1(2), §3.3(4) — `PATCH /api/sessions/{id}/mode`로 세션 모드 변경 및 `PreToolUse` 즉시 평가.
- **실제 동작 대조**: `internal/adapters/launcher/launcher.go:196-205`, `internal/adapters/hook/handler.go:108-180`, `internal/hub/handoff/coordinator.go:404-431`.
- **사용자 관점 문제**:
  - 세션 파일의 `Mode`만 변경하면 훅 차단 규칙은 즉시 바뀌지만, **실행 중인 에이전트(LLM)는 자신의 역할 모드가 바뀌었다는 사실을 전혀 인지하지 못해** 기존 모드의 작업 방식을 계속 시도하다 연속 `POLICY VIOLATION`에 걸리게 됩니다. 또한 모드 변경에 따른 모드별 인박스 티켓 및 Scope 재동기화 동작도 정의되어 있지 않습니다.
- **권고 보완 방향**:
  - `UpdateMode`(및 `UpdateScope`) 시 Scope/인박스 재동기화 규칙을 명시하고, 다음 훅(`PreInvocation` `InjectSteps` 등) 또는 선택적 PTY 알림을 통해 에이전트에게 변경된 모드와 권한 범위를 즉시 인지시키는 흐름을 포함하십시오.

---

### [MEDIUM-2] 터미널(`guard handoff` CLI / `guard top` TUI) 병행 사용 시 런타임 오버라이드·일시정지 상태 가시성 부족

- **설계서 근거**: §1.1, §1.3 — `guard-web` 제어 설정(`.guard/trust-override.json`)이 CLI `guard handoff send`에 즉시 반영됨.
- **사용자 관점 문제**:
  - 웹에서 켠 오버라이드가 터미널 CLI에도 적용되므로, 터미널을 함께 보는 운영자가 `guard-policy.yaml` 설정과 다른 승인 동작이 일어났을 때 원인(`trust-override.json` 활성 여부)을 구분하기 어렵고 `guard top` TUI에서의 지원/제외 범위가 모호합니다.
- **권고 보완 방향**:
  - 티켓 전이 이력(`StatusTransition.Note` 등)과 CLI 출력에 자동 승인 근거(`guard-policy.yaml` 기본값 vs `runtime trust-override`)를 구분 기록하고, `guard top` TUI의 범위 포함 여부(또는 §1.3 Out of Scope 명시)를 계획서에 확정하십시오.

---

## 3. PLAN 개정 체크리스트 요약 (Phase 1 착수 조건)

| 심각도 | 항목 | 핵심 보완 요구사항 |
| :---: | :--- | :--- |
| **Critical** | HOTL 자율 완결 파이프라인 (§1.1, §3.2) | 고정 `NextAutoMode` 제거 → 결과 조건부 라우팅 + 종료점(Human Checkpoint) 명시 + Vault 실제 모드 검증 + 오프라인 전달 시 `AutoApproved` 영속화 + AG-14 프리셋 관계 정의 |
| **Critical** | 실시간 Scope Lock 실효성 (§3.1, §3.3, §4) | 운영자 수동 Scope Lock이 `reconcileWorkspaceScopes`에 덮어써지지 않도록 분리 보호 + 셸 명령 쓰기(`command.go`) Scope Lock 강제 + `ALL` 모드 동작/UI 정합성 확보 |
| **High** | HITL↔HOTL 스위치 UX (§3.4) | `RequireManualIfScopeLock`으로 인해 `→ dev` 토글이 무력화되는 UX 함정 해소 + 5개 고정 경로 대신 Vault 모드/기존 규칙 동적 지원 + 상단/사이드바 `Strict HITL` 상시 가시성·긴급 접근성 확보 |
| **High** | 세션 `Pause` 관제 정합성 (§3.1, §3.3) | `PAUSED` 세션의 `BLOCKED` 오탐 방지 + 일시정지 세션 대상 HOTL PTY 자동 Push 보류 + 에이전트 재시도 폭주 방지 차단 문구 및 로그 도배 방어 |
| **Medium** | 실시간 모드 변경 연속성 (§3.3) | `UpdateMode`/`UpdateScope` 시 에이전트 모드 변경 인지(훅 주입 또는 선택적 알림) 및 인박스/Scope 동기화 규칙 명시 |
| **Medium** | 멀티 인터페이스 가시성 (§1.3, §3.2) | 티켓 히스토리·CLI 출력에 오버라이드 적용 출처 기록 및 `guard top` TUI 범위 명시 |

---

## 4. 2차 개정(`hnd-20261219-0f9f3de9`) 재리뷰 및 운영자 피드백 반영 추가 보완 사항 (`CHANGES REQUESTED`)

### 4.1 v1 지적 항목 해소 확인

| 항목 | 반영 상태 | 확인 요약 |
| :--- | :---: | :--- |
| **수동 Scope Lock 보호 및 범위 확정** | **해소** | `ManualScopeLock`으로 핸드오프 이벤트(`reconcileWorkspaceScopes`) 시 덮어쓰기 방지, `ALL` 모드 포함 파일 쓰기 도구 일관 강제, 임의 셸 파싱 Out of Scope(§1.3) 명시. |
| **HITL↔HOTL 스위치 UX · 긴급 접근성** | **해소** | 상단/사이드바 `Strict HITL` 1클릭 스위치, `AvailableModes` 기반 동적 경로 편집, `RequireManualIfScopeLock` 충돌 인라인 경고 반영. |
| **세션 `Pause` 관제 정합성** | **해소** | `SessionState = PAUSED` 분리(`BLOCKED` 오탐 해소), 일시정지 세션 PTY Wakeup Push 보류, 즉시 턴 종료 지침 및 중복 이벤트 병합 반영. |
| **실시간 모드 변경 및 출처 가시성** | **해소** | `UpdateMode` 조건부 Scope 재동기화·모드 변경 인지, `StatusTransition.Note` 자동 승인 출처 기록, `guard top` 제외 명시. |

---

### 4.2 자율 추론 기반 핸드오프 및 사용자(`human`) 에스컬레이션 달성을 위한 추가 필수 보완 사항

운영자가 AG-11을 통해 달성하고자 하는 상위 비즈니스 목표는 **물리적 가드레일(`PLAN`/`DEV`/`TEST`/`REVIEW` 권한 경계) 안에서 에이전트들이 스스로 맥락을 추론해 비선형으로 협력(`DEV ↔ REVIEW`, `DEV ↔ PLAN`, `DEV ↔ TEST`)하되, 설계·비즈니스 트레이드오프나 최종 완료 시에는 사용자(`human`)에게 명시적으로 핸드오프하는 자율 개발 환경**입니다. 현행 2차 개정본에는 아래 3가지 공백이 남아 있어 보완이 필요합니다.

#### 1) `[HIGH-A]` 명시적 사용자 핸드오프 타겟(`--to human`) 계약 및 운영자 응답(회신/완료) 라우팅 부재

- **현행 2차 설계의 한계**:
  - §3.2(2) 162행은 Blocker/의사결정 필요 시 *"중단하고 보고할 것"*(터미널 로컬 정지)으로만 설계되어 있으며, 현재 `rules.go:53-112`는 `plan|dev|test|all`(+정책 커스텀 모드)만 모드로 인식하므로 `--to human`(또는 `--to user`) 실행 시 `"human"`이라는 세션 ID로 오인합니다.
  - 터미널에서만 멈추면 **`guard-web`의 `승인 대기(pending_approval)` 함에 티켓이 생성되지 않고 알림도 울리지 않으며**, 특히 `DEV ↔ PLAN`까지 HOTL로 열어둔 완전 자율 모드에서는 에이전트가 자동 승인을 강제 우회해 운영자 판단을 요청할 공식 경로가 없습니다.
  - 또한 단순히 `ModeHuman = "human"`만 허용할 경우, 운영자가 `guard-web`에서 해당 티켓에 지시어(`ApproveComment`)를 적어 `[승인]`을 누를 때 기존 `Coordinator.Approve()`가 `FindActiveByMode("human")`을 찾다 실패해 **오프라인 버퍼(`Buffered: true`)에 갇히고 정작 질문을 올린 발신 에이전트(`From`)는 깨어나지 못하는 결함**이 발생합니다.
- **권고 설계 보완**:
  - 예약 타겟 **`human`**(`guard handoff send --to human --type <review|task|reply> ...`)을 공식 지원하십시오(필요 시 `--manual` 플래그 병행 가능).
  - **HOTL 강제 우회 불변식**: `To.Mode == "human"` 티켓은 어떤 `AutoApproveRules`나 `DefaultApproval == "auto"`가 켜져 있어도 **무조건 `pending_approval`로 고정**하여 `guard-web` 승인 대기함 및 알림으로 직행시켜야 합니다.
  - **운영자 응답(Approve) 시 발신자 회신 또는 완료 처리**: 운영자가 `To.Mode == "human"` 티켓을 승인할 때:
    - 운영자 지시어(`ApproveComment`)가 입력되었거나 질문/에스컬레이션(`type: review` 등)에 대한 응답인 경우, 존재하지 않는 `human` 세션 대신 **발신 세션(`From` — `resolveSenderSession(it.From)`)**(또는 운영자가 지정한 대상 모드)으로 인박스 전달 및 PTY Wakeup Push를 수행해 에이전트가 즉시 결정을 받아 재개하도록 연결하십시오.
    - 최종 작업 완료 보고용 `--to human` 티켓인 경우, 운영자가 불필요한 에이전트 재깨움 없이 확인 종료(예: 승인 확인 또는 스레드 `Close` 연동)할 수 있도록 UX 흐름을 정의하십시오.

#### 2) `[HIGH-B]` "`REVIEW` 통과 = 무조건 종료" 선형 가정 제거 → 스레드 보드 맥락 기반 에이전트 자율 추론 라우팅

- **현행 2차 설계의 한계**:
  - §1.1(4) 및 §3.2(2) 160행에 *"단, 최종 단계(예: `REVIEW` 통과...)이면 추가 `send` 없이 완료 보고 후 운영자 확인 대기"*라는 선형 파이프라인 가정이 남아 있습니다.
  - 이로 인해 실제 자율 개발에서 빈번한 비선형 흐름 — 예: **`DEV`가 `TEST` 전에 먼저 `REVIEW`에 중간 코드 리뷰 요청 → `REVIEW` 결함 수정 요청(`DEV`) → 수정 중 계약 변경이 필요해 `DEV`가 `PLAN`에 계약 수정 요청(`PLAN`) → `PLAN`이 계약 수정 후 `DEV` 재위임 → `DEV` 재리뷰 요청(`REVIEW`) → `REVIEW` 통과 회신(`DEV`) → `DEV`가 `TEST` 검증 요청(`TEST`)** — 에서 `REVIEW`가 통과하는 순간 스스로 최종 단계라 오판해 멈춰버리므로 후속 `DEV → TEST` 연쇄가 끊깁니다.
- **권고 설계 보완**:
  - 특정 모드를 "최종 단계"로 고정하지 말고, HOTL 자율 완결 지시를 **스레드 보드 맥락 기반 자율 추론 원칙**으로 개정하십시오:
    1. **자율 라우팅**: 스레드 보드(`@.guard/board/<root-id>.md`)의 요청 목적·직전 발신자(`From`)·미완료 검증 단계와 현재 Vault의 `AvailableModes` 및 물리적 가드레일 경계를 확인하여 다음 대상(`plan`/`dev`/`test`/`review` 등)과 타입(`task`/`verify`/`fix`/`review`/`reply`)을 에이전트가 스스로 판단해 `guard handoff send` 실행(중간 리뷰/질의 통과 시 요청자에게 `--type reply` 회신 포함; CLI `--type` 도움말에도 기존 도메인 모델의 `reply` 정식 노출).
    2. **계약 경계 협력**: `DEV`/`TEST` 작업 중 `PLAN` 소유 계약 변경이 필요하면 우회하지 않고 `--to plan --type review`로 요청하며, `PLAN`은 설계 의도 내 보완이면 계약 수정 후 `--to dev --type task`로 재위임하고 비즈니스 목표·트레이드오프 변경이면 `--to human`으로 에스컬레이션.
    3. **최종 완료 및 에스컬레이션**: 요구된 구현·테스트·리뷰가 모두 충족되었거나, 명백한 설계 트레이드오프·외부 Blocker로 사람 판단이 필요한 경우 **`guard handoff send --to human`**을 발행해 운영자 게이트로 인계.

#### 3) `[MEDIUM-A]` 자율 추론 루프 폭주 방지 안전장치 (Per-Thread Auto-Approve Circuit Breaker)

- **현행 2차 설계의 한계**:
  - 라우팅을 에이전트 자율 추론에 위임하면 `DEV ↔ REVIEW`, `DEV ↔ TEST`, `DEV ↔ PLAN` 간 의견 불일치나 반복 실패 시 사람 개입 없이 무한 왕복하며 토큰과 컨텍스트를 소진할 위험이 있습니다.
- **권고 설계 보완**:
  - 별도 DB 테이블 추가 없이 기존 스레드 전이 이력을 기준으로 **동일 스레드 내 마지막 인간(수동) 승인 이후 연속 자동 승인(`system(auto-approve)`) 횟수가 상한(예: 기본 6~8회, 또는 `TrustPolicy`/`TrustOverride`의 `MaxAutoHops`)에 도달하면 자동으로 `pending_approval`로 전환**하고 사유(`auto-approve hop limit reached`)를 표시해 운영자가 개입할 수 있게 하십시오.

---

### 4.3 Phase 1 계약 동결 시 함께 정리할 경미 메모 (Minor Notes)

1. **프론트엔드 `schema.ts` 미러링 누락 방지 (§3.4(1))**: 백엔드 §3.3(2)에 추가된 `SessionState`의 `'PAUSED'` 리터럴과 `SessionView`의 `manual_scope_lock` 필드(및 `human` 타겟 관련 UI 표시 규칙)를 `web/src/contract/schema.ts` 미러링 대상에 함께 명시하십시오.
2. **잔여 구버전 문구 정리 (§5, §3.4(2))**: §5 Phase 3 테스트 케이스 1번(271행)의 `+ NextAutoMode 주입` 문구를 정리하고, `SessionDetailPane` Scope Lock 안내에 파일 쓰기/편집 도구 기준 잠금임을 짧게 표기하십시오.

---

## 5. 3차 개정(`hnd-20261219-6f9642f5`) 최종 리뷰 검증 결과 (`APPROVED`)

### 5.1 핵심 시나리오 및 목표 달성 검증

| 비즈니스 목표 / 사용자 시나리오 | 반영 여부 | 검증 확인 (`doc/task/25_ag11_dynamic_hitl_hotl_control_plan.md` v3) |
| :--- | :---: | :--- |
| **명시적 사용자 핸드오프 (`--to human`) 및 회신/종료 분기** | **달성** | `ModeHuman = "human"`(`human`/`user` 정규화) 예약 타겟 추가, 모든 HOTL 설정을 우회하는 `pending_approval` 강제 불변식, 운영자 `ApproveComment` 유무에 따른 발신 세션(`resolveSenderSession(it.From)`) 회신 Push vs 재깨움 없는 완료 확인(`human_ack_only`) 분기가 완결되게 설계됨 (§1.1(4), §3.2(2), §4). |
| **비선형 자율 추론 핸드오프 (`DEV ↔ REVIEW ↔ TEST`, `DEV ↔ PLAN`)** | **달성** | 고정 최종 단계 가정을 제거하고 스레드 보드 맥락·직전 발신자·미완료 검증 조건·`AvailableModes` 기반 자율 라우팅(`--type reply` 중간 회신 및 `DEV → PLAN` 계약 변경 요청 포함) → 최종 완료/트레이드오프 시 `--to human` 인계로 일원화됨 (§1.1(4), §3.2(2)). |
| **추론 루프 폭주 방지 (Per-Thread Circuit Breaker)** | **달성** | `TrustPolicy`/`TrustOverride` 및 웹 DTO에 `MaxAutoHops`(기본 6회)가 반영되었고, 마지막 수동 승인 이후 연속 자동 승인 상한 도달 시 `pending_approval`(`auto-approve hop limit reached`)로 자동 전환됨 (§3.2, §3.3(2), §4). |
| **프론트엔드 계약 미러링 및 잔여 문구 정리** | **달성** | §3.4(1) `schema.ts`에 `'PAUSED'`, `manual_scope_lock`, `MaxAutoHops` 미러링이 명시되었고, §3.4(2) Scope Lock 도구 적용 범위 안내 및 §5 Phase 3 테스트 항목 문구까지 모두 정리됨. |

### 5.2 구현 단계(Phase 2 DEV) 참고 메모 (Non-Blocking)

1. **`PolicyCatalogPane.vue`의 `MaxAutoHops` 편집 및 타겟 필터**: DTO(`UpdateTrustPolicyRequest.max_auto_hops`)에 맞춰 UI 패널에서도 `MaxAutoHops`(연속 자동 승인 상한) 값을 조회·수정할 수 있게 노출하고, 자동 승인 규칙 추가 드롭다운의 `To` 후보에서는 항상 수동 승인 대상인 `human`을 제외하면 UX 혼선을 예방할 수 있습니다.
2. **`--to human` 회신 승인 시 발신 세션 오프라인 폴백**: 운영자가 `ApproveComment`를 달아 `--to human` 티켓을 승인할 때 발신 세션 프로세스가 이미 종료된 경우(`resolveSenderSession` 미존재)에도, 차기 동일 모드(`it.From.Mode`) 세션 기동 시 인박스에서 운영자 지시어를 수신할 수 있도록 수신 노드 갱신/폴백을 함께 고려하십시오.
