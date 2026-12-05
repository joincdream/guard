# [AG-1] Reactive Wakeup 설계·요구사항·Contract 사전 리뷰 리포트

- **대상 핸드오프**: `hnd-20261205-78ad72f3` (`PLAN` → `REVIEW`)
- **검토일**: 2026-12-05
- **검토 대상**:
  - `doc/task/16_ag1_reactive_wakeup_plan.md`
  - `internal/hub/handoff/model.go` (`WatchOptions.Renderer` 추가 diff)
  - `internal/hub/handoff/contract.go` (`Watcher` / `NewWatcher` 계약 락)
  - 관련 현행 구현: `internal/hub/handoff/watcher.go`, `coordinator.go`, `rules.go`, `envelope.go`, `templates/envelope.default.md.tmpl`, `cmd/guard/handoff.go`, `.agents/templates/handoff/envelope.review.md.tmpl`
- **최종 판정**: **조건부 승인 (Conditional Approve)**
  - Go Contract(`model.go`, `contract.go`)는 하위 호환성 및 설계 정합성 **통과**.
  - DEV 착수 전 설계서(`doc/task/16_ag1_reactive_wakeup_plan.md`)의 **High 2건** 및 **Medium 3건**을 보완·명확화한 뒤 Stage 1(DEV)로 진행하는 것을 권장합니다.

---

## 1. Contract 및 하위 호환성 검토 (PASS)

| 항목 | 검토 결과 | 근거 |
| :--- | :--- | :--- |
| `WatchOptions.Renderer TemplateRenderer` (`model.go:234`) | **PASS** | zero value(`nil`) 시 `FormatEnvelope` 폴백 계약으로 기존 호출부 100% 하위 호환. |
| `Watcher` 인터페이스 및 `NewWatcher` 락 (`contract.go:55,75`) | **PASS** | 시그니처 무변경 확인 (`func(Coordinator, string) (Watcher, error)`). |
| `envelope.default.md.tmpl` v2 명령 제거 영향 | **PASS** | 기존 테스트(`template_blackbox_test.go` 등)는 `<!-- GUARD_HANDOFF_ENVELOPE: START/END -->` 마커와 `Summary`를 검증하며, 폐기된 v2 명령 문자열(`start`/`ask`/`reply`/`resolve`)에 대한 assertion 없음. |

---

## 2. 발견 사항 (Findings)

### [High-1] 환경변수명 불일치 (`$GUARD_MODE` vs `$AGENT_MODE`)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (FR-04, 4.3절, 5.2절, 5.5절, 7장)
- **현상 및 근거**:
  - 계획서 전반에 `$GUARD_MODE` 환경변수로 기술되어 있으나, 실제 코드베이스(`cmd/`, `internal/`)에는 `GUARD_MODE`가 단 한 곳도 존재하지 않습니다.
  - 런처(`internal/adapters/launcher/launcher.go:194`), 정책 로더(`internal/hub/policy/loader.go:121`), `resolveSenderNode`(`cmd/guard/handoff.go:796`) 모두 **`AGENT_MODE`** (및 폴백 `AGENT_ROLE`)를 사용합니다.
- **리스크**: DEV가 계획서 문구대로 `os.Getenv("GUARD_MODE")`를 구현하거나 TEST가 `GUARD_MODE` 기준으로 테스트하면, 실제 런처 실행 환경(`AGENT_MODE` 주입)과 불일치하여 세션 파일이 없거나 세션 ID 미지정 상황에서 모드 자동 해석이 실패합니다.
- **권고 조치**: 계획서의 `$GUARD_MODE` 표기를 **`$AGENT_MODE`** 로 정정하고, `runHandoffWatch`가 `resolveSenderNode(a.knownModes())` 단일 경로를 사용하도록 명시.

---

### [High-2] 단일 영속 커서 파일(`.guard/watch_cursor.json`) 다중 프로세스 락 경합 (Lost Update)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (FR-02, 4.2절, 8장)
- **현상 및 근거**:
  - FR-02 및 4.2절은 모든 모드/세션의 커서를 단일 파일 `.guard/watch_cursor.json`에 저장하면서 `temp 파일 + os.Rename` 원자적 쓰기만 명시하고, **프로세스 간 파일 락(File Lock)** 이 누락되어 있습니다.
- **리스크**: 동일 워크스페이스에서 `PLAN`/`DEV`/`TEST`/`REVIEW` 세션이 동시에 `guard handoff watch`를 실행할 때, 두 프로세스가 동시에 JSON을 읽고 각자 키를 갱신한 뒤 `os.Rename`하면 **Read-Modify-Write Lost Update**가 발생하여 먼저 쓴 프로세스의 소비 기록이 유실되고 **중복 기상**이 재발합니다.
- **권고 조치**:
  - `internal/hub/handoff/coordinator.go:506`에서 이미 사용 중인 `withFileLock`(`.guard/.watch_cursor.lock`)으로 커서 파일의 **Read-Modify-Write 전체를 보호**한 뒤 `writeFileAtomic(..., 0o600)`으로 교체하도록 FR-02·4.2절에 명시.
  - 파일 생성/쓰기 권한을 `0o600`으로 제한하고, `dbPath`에 `filepath.Clean`을 적용해 경로 정규화.

---

### [Medium-1] `--mode` 명시 시 `--session` 환경변수 기본값 오염 (`cmd/guard/handoff.go:611`)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (FR-04, 5.2절, 5.5절) / 현행 `cmd/guard/handoff.go:611`
- **현상 및 근거**:
  - 현행 `runHandoffWatch`는 `fs.StringVar(&sessionID, "session", os.Getenv("GUARD_SESSION_ID"), ...)`로 기본값을 채우고 있습니다(반면 `runHandoffInbox`는 `""` 기본값 사용).
- **리스크**:
  - DEV 세션 터미널(`$GUARD_SESSION_ID` 설정 상태)에서 다른 모드를 감시하려 `guard handoff watch --mode test`를 실행하면, `sessionID`에 DEV 세션 ID가 자동 주입되어 `Coordinator.Inbox("test", "<dev-session-id>")`가 호출되고 커서 키도 `"session:<dev-session-id>"`로 기록되어 교차 오염됩니다.
- **권고 조치**: `runHandoffWatch`의 `--session` 기본값을 `""`로 통일하고, 아래 분기 규칙을 FR-04에 명시:
  1. `--mode == "" && --session == ""`: `resolveSenderNode(a.knownModes())`로 `Mode`, `SessionID` 동시 해석.
  2. `--mode != "" && --session == ""`: 명시된 모드만 감시 (`SessionID = ""`, 커서 키 `"mode:<mode>"`).
  3. `--mode == "" && --session != ""`: 명시된 세션 ID 감시 (세션 레지스트리에서 해당 세션의 `Mode`가 조회되면 함께 반영).

---

### [Medium-2] `--to <sessionID>` 직통 메시지에서 `ScopeLocked` 표기 누락 가능성
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (5.1절) / 현행 `internal/hub/handoff/watcher.go:77`
- **현상 및 근거**:
  - 현행 `watcher.go:77`은 `ShouldApplyScopeLock(it, it.To.Mode, nil)`을 호출합니다.
  - `rules.go:254-256`에서 `targetMode == ""`이면 즉시 `false`를 반환하므로, `--to <sessionID>`로 발송되어 `it.To.Mode == ""`인 `task`/`fix` 메시지는 실제로 Scope Lock이 걸려 있어도 Envelope에 `(Scope Locked)`가 표시되지 않습니다.
- **권고 조치**: `targetMode := it.To.Mode; if targetMode == "" { targetMode = mode }` 폴백을 적용하도록 5.1절에 추가.

---

### [Medium-3] 워크스페이스 오버라이드 템플릿(`.agents/templates/handoff/envelope.review.md.tmpl`)의 v2 명령 잔존
- **위치**: `.agents/templates/handoff/envelope.review.md.tmpl` (FR-03, FR-05, 6장 Stage 1 대상 파일)
- **현상 및 근거**:
  - 워크스페이스에 `.agents/templates/handoff/envelope.review.md.tmpl`이 이미 존재하며, 42행에 폐기된 v2 명령(`guard handoff ack {{ .Item.ID }}`, `--parent`)이 남아 있고 `RootID`가 표시되지 않습니다.
- **리스크**: FR-03으로 `TemplateRenderer`가 `Watcher`에 연동되면 `REVIEW` 티켓은 `envelope.default.md.tmpl`이 아닌 이 오버라이드 템플릿으로 렌더링되므로, `REVIEW` 세션만 계속 폐기된 v2 명령 안내를 받게 됩니다.
- **권고 조치**: Stage 1(DEV) 대상 파일에 `.agents/templates/handoff/envelope.review.md.tmpl`을 추가해 `RootID` 노출 및 v3 명령(`guard handoff send --thread {{ .Item.RootID }}`)으로 함께 정합화.

---

### [Low-1] 설계서 내부 미확정 문구 정리 및 워크플로우 가이드 보완
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (5.1절 1항, 5.4절)
- **내용**:
  1. 5.1절 1항에 `(.guard/watch_cursor.json 또는 SQLite 경량 테이블 ... Stage 0/1에서 확정)`이라는 미확정 문구가 남아 있어, 이미 확정된 FR-02/4.2절(`.guard/watch_cursor.json`)과 표현이 충돌합니다. 단일 스펙으로 통일 권장.
  2. `.agents/rules/guard-workflow.md` 추가 가이드(5.4절)에 **백그라운드 실행 직후 턴 종료(폴링/`sleep` 금지)**와 **필요 시 `--timeout` 지정** 지침을 명시하면 운영 안전성이 높아집니다.

---

## 3. 요약 체크리스트 (PLAN 반영 후 DEV 위임 권장)

- [ ] **High-1**: 계획서 내 `$GUARD_MODE` → `$AGENT_MODE` 정정
- [ ] **High-2**: FR-02 / 4.2절에 `withFileLock` 기반 Read-Modify-Write 락 보호 및 `0o600` 권한·`filepath.Clean` 명시
- [ ] **Medium-1**: FR-04에 `--session` 기본값 `""` 통일 및 `--mode`/`--session` 3가지 조합 분기 규칙 명시
- [ ] **Medium-2**: 5.1절에 `ShouldApplyScopeLock`의 `it.To.Mode` 빈 값 시 `opts.Mode` 폴백 명시
- [ ] **Medium-3**: Stage 1 대상 파일에 `.agents/templates/handoff/envelope.review.md.tmpl` v3 정합화 포함
- [ ] **Low-1**: 5.1절 미확정 문구 제거 및 `.guard/watch_cursor.json` 단일 확정 표현 통일
