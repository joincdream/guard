# [AG-1] Go PTY + Unix 소켓 Push 설계·요구사항·Contract 사전 리뷰 리포트

- **대상 핸드오프**: `hnd-20261205-d644d3fb` (`PLAN` → `REVIEW`)
- **검토일**: 2026-12-05
- **검토 대상**:
  - `doc/task/16_ag1_reactive_wakeup_plan.md` (PTY + Unix 소켓 Push 개정안)
  - `internal/hub/session/model.go` (`Session.ControlSocketPath` 추가)
  - `internal/hub/handoff/model.go` (`ApproveResult.Pushed` 추가, 임시 `WatchOptions.Renderer` 원복)
  - 관련 현행 구현: `internal/adapters/launcher/launcher.go`, `internal/hub/session/manager.go`, `internal/hub/session/gc.go`, `internal/hub/handoff/coordinator.go`, `go.mod`
- **최종 판정**: **조건부 승인 (Conditional Approve)**
  - **아키텍처·3-Layer 의존성·Go 계약 변경은 모두 통과(PASS)**. 기존 `watch` 폴링 방식 대비 구조가 훨씬 단순하고 실전 안정성이 높습니다.
  - 다만 PTY Raw Mode 복구, TUI 제어 문자 주입 보안(Terminal Injection), 고아 `.sock` GC 등 **실전 구현 시 치명적 결함으로 이어질 수 있는 High 2건 / Medium 3건 / Low 1건**을 설계서에 보완한 뒤 DEV로 위임하는 것을 권장합니다.

---

## 1. 중점 리뷰 포인트 검증 요약

| 리뷰 포인트 | 판정 | 근거 |
| :--- | :--- | :--- |
| **아키텍처 & 3-Layer 경계** | **PASS** | `launcher`(adapter) → `session`/`handoff`(hub) → `core` 단방향 유지. `handoff`는 이미 `session`을 참조 중이므로 순환 참조 없음. |
| **계약 하위 호환성 (`model.go`)** | **PASS** | `Session.ControlSocketPath` (`omitempty`), `ApproveResult.Pushed` (`bool` zero value `false`) 모두 100% 하위 호환. |
| **비차단 안전 폴백 (`FR-04`)** | **PASS (세부 보완 권장)** | `Coordinator.Approve()` 흐름(`coordinator.go:165-253`)상 `.inbox` 기록 및 Scope Lock 완료 후 best-effort Push를 수행하면 기존 동작을 훼손하지 않음. 단, 소켓 Dial/Write에 `ctx` + 2초 타임아웃 연동 필요. |
| **보안 경계 (`4.3절`)** | **보완 필요** | 프롬프트 내 제어 문자(Terminal Injection) 새니타이징, 소켓 경로 `EvalSymlinks`+`ModeSocket` 검증, 세션 디렉토리 권한(`0700`) 보완 필요. |
| **리소스 생명주기 (`FR-01`, `FR-02`)** | **보완 필요** | 호스트 TTY Raw Mode 전환/복구(`MakeRaw`/`Restore`), JSON 없는 고아 `.sock` 파일 GC, `SIGHUP` 처리 보완 필요. |

---

## 2. 발견 사항 (Findings)

### [High-1] PTY 호스트 터미널 Raw Mode 전환 및 복구 명세 누락 (`FR-01`)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (FR-01)
- **현상 및 리스크**:
  - `creack/pty`로 자식 프로세스(`agy` TUI)를 감쌀 때 호스트 `os.Stdin`을 **Raw Mode**로 전환하지 않으면 방향키, `ESC`, `Tab`, `Ctrl+C`, 이중 에코(Double Echo)가 모두 깨집니다.
  - 반대로 Raw Mode 전환 후 정상 종료·시그널·오류 시 `defer term.Restore(...)`가 보장되지 않으면, 세션 종료 후 사용자 쉘 터미널이 망가진 채 남습니다.
- **권고 조치**:
  - FR-01에 **`MakeRaw(os.Stdin)` + `defer Restore(...)`** 및 **`SIGWINCH` → `pty.InheritSize(os.Stdin, ptmx)`** 처리를 필수 요구사항으로 명시.
  - 참고: `go.mod`에 이미 `github.com/charmbracelet/x/term v0.2.2`가 간접 의존성으로 포함되어 있으므로 이를 승격하거나 `golang.org/x/term`을 추가해 구현 가능.

---

### [High-2] PTY 프롬프트 주입 시 제어 문자 보안(Terminal Injection) 및 TUI Enter(`\r`) 처리 (`FR-03`, `4.3절`)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (2.2절 8단계, FR-03, 4.3절)
- **현상 및 리스크**:
  1. **Terminal Injection**: 4.3절 예시처럼 `item.Summary`가 프롬프트 문자열에 포함되는데, 요약에 개행(`\r`/`\n`)이나 제어 문자(`\x03` Ctrl+C, `\x1b` ESC 시퀀스, `\x04` Ctrl+D 등)가 포함되면 PTY에 그대로 주입되어 의도치 않은 TUI 동작이나 프로세스 중단을 유발할 수 있습니다.
  2. **TUI Enter 처리**: Raw Mode TUI(`agy`)는 Enter로 `\r`(`0x0d`)을 기대하며, 본문 텍스트와 `\r`이 단일 `write()` 청크로 함께 들어오면 Bracketed Paste/멀티바이트 입력으로 오인해 submit되지 않는 경우가 있습니다.
  3. **동시 쓰기 경합**: `os.Stdin → ptmx` 복사 고루틴과 Unix 소켓 `Push → ptmx` 고루틴이 동시에 `ptmx.Write`를 호출하면 바이트가 뒤섞입니다.
- **권고 조치**:
  - 4.3절 보안 경계에 **송신/수신 양측 제어 문자 새니타이징** (`\r`, `\n`, `0x00~0x1f`, `0x7f` 제거 또는 공백 치환) 명시.
  - PTY 주입 시 **`sync.Mutex`로 `ptmx.Write` 직렬화**, 텍스트 write 후 짧은 간격(예: 50ms) 뒤 별도 `\r` write 적용(실환경 `agy` TUI에서 submit 동작을 Stage 2 수동 검증 항목에 포함).

---

### [Medium-1] 소켓 경로 검증 심볼릭 링크 우회 및 디렉토리 권한(`0755` → `0700`) (`4.3절`, `FR-02`)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (4.3절) / 현행 `internal/hub/session/manager.go:114`
- **현상 및 리스크**:
  1. 현행 `session.Manager`는 세션 디렉토리(`~/.guard/sessions`)를 `0o755`로 생성합니다. `net.Listen("unix", sockPath)` 직후 `os.Chmod(sockPath, 0o600)` 사이에 짧은 TOCTOU 창이 존재합니다.
  2. `ControlSocketPath`가 `sessMgr.Dir()` 하위인지 단순 문자열 prefix로만 검사하면, 심볼릭 링크를 통한 외부 소켓 연결 우회가 가능합니다.
  3. 또한 Linux/macOS Unix 소켓 `sun_path` 최대 길이(104~108바이트) 제한으로 인해 `t.TempDir()` 기반 단위 테스트에서 경로가 길어 `bind: invalid argument`가 발생할 수 있습니다.
- **권고 조치**:
  - 소켓 검증 시 `filepath.EvalSymlinks` + `filepath.Rel`로 실제 경로가 `sessMgr.Dir()` 하위인지 확인하고, `os.Lstat`으로 `os.ModeSocket` 타입 검증.
  - 소켓 생성 직후 `os.Chmod(sockPath, 0o600)` 적용(가능하면 세션 디렉토리 권한도 `0o700`으로 강화).
  - 소켓 `DialContext` 및 Read/Write 데드라인에 `ctx`와 2초 타임아웃 중 짧은 값을 적용해 `guard-web` 요청 취소 시 즉시 반환.

---

### [Medium-2] JSON 없이 남은 고아 `.sock` 파일 GC 누락 가능성 (`FR-02`)
- **위치**: `doc/task/16_ag1_reactive_wakeup_plan.md` (FR-02) / 현행 `internal/hub/session/gc.go:32-55`
- **현상 및 리스크**:
  - `session.Manager.CleanAndList()`는 `.json` 파일 목록(`m.List()`)을 기준으로만 Stale 세션을 탐지합니다.
  - `SIGKILL`이나 세션 파일 생성 직전 크래시로 `.json` 없이 `.sock` 파일만 남은 경우 영원히 정리되지 않습니다.
- **권고 조치**:
  - `session.Manager.Delete(id)`에서 `<id>.json`과 함께 `<id>.sock`을 제거.
  - `CleanAndList()`에서 대응하는 활성 `.json`이 없는 고아 `*.sock` 파일도 스캔해 정리(생성 직후 레이스 방지를 위해 `DialTimeout` 실패 또는 일정 mtime 경과 확인 후 삭제).

---

### [Medium-3] `Approve()` 시 직접 지정된 `SessionID`의 Stale 여부 및 `ModeAll` 동작 확인 (`FR-03`, `FR-04`)
- **위치**: `internal/hub/handoff/coordinator.go:182-196`
- **현상 및 리스크**:
  - `it.To.SessionID != ""`인 경우 `c.sessMgr.Get(it.To.SessionID)`는 `IsProcessAlive`를 확인하지 않고 반환하므로, 죽은 세션의 `ControlSocketPath`에 연결을 시도하게 됩니다. (FR-04에 따라 에러는 비차단 폴백되지만, `targetSess.PID` 생존 확인 또는 빠른 실패(`ECONNREFUSED`) 처리로 불필요한 지연을 피해야 합니다.)
  - `guard-web` 등 웹 API 응답에 `Pushed` 필드를 노출할지 여부(예: UI 토스트 안내)는 이번 범위 외인지 Stage 1 대상에 명확히 해두면 DEV 혼선을 줄일 수 있습니다.

---

### [Low-1] PTY 모드 시그널(`SIGHUP`, `SIGTERM`) 정리 및 `os.Stdin` 복사 고루틴 종료 (`FR-01`, `FR-02`)
- **위치**: `internal/adapters/launcher/launcher.go:248-264`
- **내용**:
  - PTY + Raw Mode에서는 `Ctrl+C`가 `\x03` 바이트로 자식 PTY에 전달되므로, 런처는 `SIGTERM`·`SIGHUP` 수신 시 자식 프로세스에 전달하고 종료 `defer`에서 소켓 리스너 닫기 → `.sock` 삭제 → `ptmx.Close()` → `term.Restore()` 순으로 정리하는 생명주기 순서를 명시하는 것이 안전합니다.

---

## 3. 요약 체크리스트 (PLAN 반영 후 DEV 위임 권장)

- [ ] **High-1**: FR-01에 호스트 `os.Stdin` Raw Mode 전환/복구(`MakeRaw`/`Restore`) 및 `SIGWINCH` 창 크기 동기화 명시
- [ ] **High-2**: 4.3절에 프롬프트 제어 문자 새니타이징, `ptmx.Write` 뮤텍스 직렬화, 텍스트 + 지연 `\r` 주입 명시
- [ ] **Medium-1**: 4.3절에 소켓 경로 `EvalSymlinks` + `ModeSocket` 검증, `0600` 권한, `ctx`+2초 타임아웃 연동 명시
- [ ] **Medium-2**: FR-02에 `Manager.Delete()`의 `.sock` 동시 삭제 및 `CleanAndList()`의 고아 `*.sock` 스캔 정리 명시
- [ ] **Low-1**: PTY 종료 시그널(`SIGTERM`/`SIGHUP`) 및 정리 순서(`listener.Close` → `.sock` 삭제 → `ptmx.Close` → `term.Restore`) 명시
