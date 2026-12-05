# [AG-1] guard-web 승인 시 대상 Agent 세션 자동 기상(PTY Push) 작업 계획서

- **Jira 티켓**: `AG-1` (`https://joincdream.atlassian.net/browse/AG-1`)
- **작성일**: 2026-12-05
- **선행 참조 문서**: [14_handoff_fire_and_forget_simplification_plan.md](./14_handoff_fire_and_forget_simplification_plan.md)
- **목적**: `guard-web`(및 `guard handoff approve` / `guard top`)에서 핸드오프를 승인(`sent`)하면, `guard <mode> agy` 런처가 소유한 **PTY + Unix 도메인 소켓**으로 작업 지시 프롬프트를 직접 Push하여 대상 Agent 세션이 별도 수동 입력 없이 즉시 작업을 개시하도록 자동화한다.

---

## 1. 배경 및 아키텍처 결정

### 1.1 기존 `guard handoff watch` 방식의 구조적 한계
- 에이전트(LLM) 스스로 백그라운드 `watch`를 매 턴 끝마다 유지해야 하므로, 방금 켠 세션(`guard review agy` 직후), `ESC` 중단 세션, 에이전트의 `watch` 호출 누락 시 자동 기상 루프가 단절된다.
- 단발성 재실행 구조 때문에 중복 기상 방지용 영속 커서와 `WATCHING` 상태 추적 등 부수 상태가 계속 증가한다.

### 1.2 확정 아키텍처: Go PTY 래퍼 + Unix 도메인 소켓 Push
- `guard`는 이미 모든 에이전트 세션을 감싸는 런처(`internal/adapters/launcher/`)와 세션 허브(`~/.guard/sessions/`)를 소유하고 있다.
- 런처가 `github.com/creack/pty`로 자식 프로세스(`agy`)를 PTY 안에서 실행하고 세션 전용 Unix 소켓(`~/.guard/sessions/<session-id>.sock`)을 열어 두면, 승인 시점에 `Coordinator.Approve()`가 대상 세션의 소켓으로 짧은 작업 지시 프롬프트를 Push하여 **사용자가 직접 타이핑하고 엔터를 친 것과 동일하게 즉시 기상**시킬 수 있다.
- **구조적 이점**:
  - `tmux`, 별도 데몬, 웹 콘솔 UI 없이 기존 `guard` 3-Layer 아키텍처 안에서 완결된다.
  - 방금 켠 세션, `ESC`로 중단된 세션 모두 예외 없이 즉시 기상하며, `watch`·영속 커서·LLM 자가 루프가 불필요하다.
  - Linux / macOS / Windows(WSL) 환경에서 동일하게 동작한다.

---

## 2. 아키텍처 및 동작 흐름

### 2.1 High-Level 컴포넌트 다이어그램

```mermaid
flowchart LR
    subgraph Control["Control Plane (HOTL)"]
        Sender["발신 Agent 세션 - PLAN / DEV / TEST"]
        Approver["승인 주체 - guard-web / guard top / CLI approve"]
    end

    subgraph Hub["Guard Hub (internal/hub/)"]
        Coord["Coordinator - Send / Approve"]
        SessMgr["Session Manager - ~/.guard/sessions/*.json"]
        Pusher["Session Pusher - Unix Socket Client"]
        DB[("SQLite WAL - .guard/state.db")]
    end

    subgraph TargetLauncher["대상 세션 실행 환경 (guard <mode> agy)"]
        Sock["Unix Domain Socket - <session-id>.sock"]
        Launcher["Guard Launcher - PTY Wrapper"]
        Target["대상 Agent TUI - agy"]
    end

    Sender -->|"guard handoff send"| Coord
    Approver -->|"Approve (pending -> sent)"| Coord
    Coord --> DB
    Coord -->|"활성 세션 조회"| SessMgr
    Coord -->|"Push 요청"| Pusher

    Pusher -->|"프롬프트 Push"| Sock
    Sock --> Launcher
    Launcher -->|"PTY Master Write"| Target
    Target -.->|"guard handoff inbox / show"| DB
```

### 2.2 승인 → PTY Push 자동 기상 시퀀스 다이어그램

```mermaid
sequenceDiagram
    autonumber
    participant Target as 대상 Agent (예: REVIEW)
    participant Launcher as guard review agy (PTY + Socket)
    participant Sess as Session Hub (~/.guard/sessions/)
    participant Approver as guard-web (운영자)
    participant Coord as Handoff Coordinator

    Note over Target,Sess: 1. 세션 기동
    Launcher->>Target: PTY 생성 후 agy 실행 (입출력 투명 중계)
    Launcher->>Launcher: ~/.guard/sessions/<id>.sock 리슨 시작
    Launcher->>Sess: 세션 JSON 저장 (controlSocketPath 포함)

    Note over Approver,Coord: 2. 핸드오프 승인 및 Push
    Approver->>Coord: Approve(ticketID)
    Coord->>Coord: status=sent 전이 + Scope Lock 바인딩 + .inbox 기록
    Coord->>Sess: 대상 모드/세션 조회 (controlSocketPath 확인)
    Coord->>Launcher: Unix 소켓으로 기상 프롬프트 전송
    Launcher->>Target: PTY stdin으로 프롬프트 + Enter 주입

    Note over Target: 3. 즉시 작업 개시
    Target->>Target: 프롬프트 수신 즉시 작업 수행 및 다음 모드 send 발행

    Note over Launcher,Sess: 4. 세션 종료 시 정리
    Target-->>Launcher: 프로세스 종료
    Launcher->>Sess: .sock 및 세션 JSON 정리
```

---

## 3. 기능 요구사항 (Functional Requirements)

| ID | 구분 | 요구사항 |
| :--- | :--- | :--- |
| **FR-01** | **Launcher PTY 래핑 및 터미널 생명주기** | `guard <mode> <cmd>` 실행 시, **`isTerminal(os.Stdin) && isTerminalWriter(l.stdout)`** 둘 다 TTY인 대화형 실행일 때만 `creack/pty`로 자식 프로세스를 감싸 입출력을 투명 중계한다.<br>- 호스트 `os.Stdin`을 **Raw Mode**(`MakeRaw`, `go.mod`의 `github.com/charmbracelet/x/term v0.2.2` 직접 의존성 승격 사용)로 전환하고 종료 시 **`defer term.Restore(...)`**를 보장한다.<br>- `SIGWINCH` 수신 시 `pty.InheritSize(os.Stdin, ptmx)`로 창 크기를 동기화한다.<br>- `SIGTERM`/`SIGHUP` 수신 시 자식 프로세스에 전달하고, 종료 시 `listener.Close()` → `.sock` 삭제 → `ptmx.Close()` → `term.Restore()` 순으로 정리한다.<br>- 비-TTY(파이프/`bytes.Buffer` 테스트 등) 실행에서는 기존 `os/exec` 직결 방식으로 폴백한다. |
| **FR-02** | **세션 제어 소켓 등록 및 고아 `.sock` GC** | PTY 모드로 기동된 런처는 `~/.guard/sessions/<session-id>.sock`(파일 권한 `0600`, 세션 디렉토리 `0700` 권장)을 열고 `Session.ControlSocketPath`에 경로를 기록한다. 권한 오류나 `sun_path` 길이 제한 등으로 소켓 바인드에 실패하면 경고를 출력하고 `ControlSocketPath=""` 상태로 세션을 정상 유지(비차단 폴백)한다.<br>- `session.Manager.Delete(id)` 및 `DeleteAll()` 호출 시 `.json`과 함께 `.sock` 파일을 제거한다.<br>- `session.Manager.CleanAndList()`에서 대응하는 활성 `.json`이 없는 고아 `*.sock` 파일도 스캔하여 정리한다(생성 직후 레이스 방지를 위해 `DialTimeout` 실패 또는 mtime 경과 확인 후 삭제). |
| **FR-03** | **승인 시 자동 기상 Push** | `Coordinator.Approve()`가 활성 대상 세션(`targetSess`)에 `sent` 메시지를 전달할 때, 대상 세션의 `PID` 생존 여부와 `ControlSocketPath`를 확인한 뒤 Unix 소켓으로 기상 프롬프트(티켓 ID, 스레드 `RootID`, `guard handoff show <id>` / `inbox` 확인 및 작업 개시 지시)를 전송하고 `ApproveResult.Pushed = true`를 반환한다. `To.Mode == "all"`인 경우에도 현행 `ApproveResult` 계약에 맞춰 단일 `targetSess`에만 Push한다(브로드캐스트 Push 범위 외). |
| **FR-04** | **비차단 안전 폴백** | 대상 세션의 소켓이 없거나, 직접 지정된 `SessionID`가 Stale(`!IsProcessAlive`)이거나, 연결/전송에 실패(타임아웃·`ctx` 취소 등)하더라도 `Approve()` 자체는 실패하지 않는다. 메시지는 정상적으로 `sent` 전이·`.inbox` 기록·Scope Lock 바인딩을 완료하며 `ApproveResult.Pushed = false`로 반환한다. |
| **FR-05** | **에이전트 규칙 정리 및 범위 경계** | `.agents/rules/guard-workflow.md`는 기존의 단순한 2단계 워크플로우(`inbox` 확인 → 작업 수행 → `send` 발행)를 유지하며, 별도의 수동 `watch` 루프 의무 없이 승인 시 자동 전달된 지시를 즉시 처리하도록 안내한다. (`guard-web` UI 토스트/로그 알림 노출은 본 티켓 범위 외이며 후속 프론트엔드 로그 관리 시스템 티켓에서 다룬다.) |

---

## 4. Contract 명세 (PLAN 확정 — DEV 수정 금지)

### 4.1 세션 계약 (`internal/hub/session/model.go` 반영 완료)
```go
type Session struct {
	ID                  string    `json:"id"`
	Mode                string    `json:"mode"` // DEV, TEST, PLAN, ALL
	PID                 int       `json:"pid"`
	Workspace           string    `json:"workspace"`
	ControlSocketPath   string    `json:"controlSocketPath,omitempty"` // PTY push Unix domain socket (~/.guard/sessions/<id>.sock)
	AllowedWritePaths   []string  `json:"allowedWritePaths,omitempty"`
	ActiveHandoffID     string    `json:"activeHandoffId,omitempty"`
	DeliveredHandoffIDs []string  `json:"deliveredHandoffIds,omitempty"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
	ViolationCount      int       `json:"violationCount"`
	Events              []Event   `json:"events"`
}
```

### 4.2 핸드오프 계약 (`internal/hub/handoff/model.go` 반영 완료)
```go
type ApproveResult struct {
	Item        HandoffItem
	SessionID   string
	InboxPath   string
	ScopeLocked bool
	Buffered    bool // true when queued for offline mode buffering
	Pushed      bool // true when wakeup prompt was pushed to target session PTY socket
}
```

### 4.3 Unix 도메인 소켓 프로토콜 및 보안 경계 (`~/.guard/sessions/<session-id>.sock`)
- **전송 형식**: 단일 JSON 라인 (`NDJSON`, 최대 64KB, `DialContext` 및 Read/Write 데드라인에 `ctx`와 2초 타임아웃 중 짧은 값 적용)
  ```json
  {"type":"prompt","text":"[GUARD HANDOFF hnd-20261205-a1b2c3d4 | Thread: hnd-20261205-a1b2c3d4] PLAN -> DEV: 요약 내용. `guard handoff show hnd-20261205-a1b2c3d4`와 인박스를 확인하고 즉시 작업을 진행하세요."}
  ```
- **응답 형식**:
  ```json
  {"ok":true}
  ```
- **Terminal Injection 방지 및 PTY 쓰기 직렬화**:
  - 송신(`Coordinator`)·수신(`Launcher`) 양측에서 프롬프트 문자열의 제어 문자(`\r`, `\n`, `0x00~0x1f`, `0x7f`)를 제거 또는 단일 공백으로 새니타이징한다.
  - `os.Stdin → ptmx` 복사와 소켓 `Push → ptmx` 간 바이트 혼선을 막기 위해 `sync.Mutex`로 `ptmx.Write`를 직렬화한다.
  - Raw Mode TUI(`agy`)에서 정상 submit되도록 본문 텍스트를 쓴 뒤 짧은 간격(예: 50ms) 후 별도로 `\r`을 전송한다.
- **소켓 경로·권한 보안 경계**:
  - 소켓 생성 직후 `os.Chmod(sockPath, 0o600)` 적용 (세션 디렉토리 권한 `0o700` 권장).
  - `Coordinator`는 연결 전 `filepath.EvalSymlinks` + `filepath.Rel`로 실제 경로가 `sessMgr.Dir()` 하위인지 검증하고, `os.Lstat`으로 `os.ModeSocket` 타입을 확인한다.

---

## 5. 단계별 실행 계획 (Guard 모드별 역할 분담)

| 단계 | 담당 모드 | 대상 파일 | 작업 내용 | 검증 게이트 |
| :--- | :--- | :--- | :--- | :--- |
| **Stage 0** | **PLAN** | `internal/hub/session/model.go`, `internal/hub/handoff/model.go`, `doc/task/16_ag1_reactive_wakeup_plan.md` | PTY Push 아키텍처 확정 및 계약 필드(`Session.ControlSocketPath`, `ApproveResult.Pushed`) 반영 완료 | `make gate-fast` |
| **Stage 1** | **DEV** | `go.mod`/`go.sum`, `internal/adapters/launcher/`, `internal/hub/session/`, `internal/hub/handoff/`, `cmd/guard/handoff.go` | ① `creack/pty` 기반 Launcher PTY 래퍼 + Unix 소켓 리스너 구현 및 종료 시 소켓 정리<br>② `session.Manager` Stale GC 시 고아 `.sock` 파일 정리<br>③ `Coordinator.Approve()`에 소켓 Push 연동 및 비차단 폴백 처리<br>④ `guard handoff approve` 출력에 `[Pushed]` 여부 표시 | `make build`, `make build-web-full`, `make gate-fast` |
| **Stage 2** | **TEST** | `internal/adapters/launcher/*_test.go`, `internal/hub/handoff/*_test.go`, `internal/hub/session/*_test.go` | ① Unix 소켓 Push → PTY 입력 전달 단위 테스트<br>② 소켓 부재/오류 시 `Approve()` 비차단 정상 완료(`Pushed=false`) 테스트<br>③ 세션 종료 및 Stale GC 시 `.sock` 파일 정리 및 경로 경계 검증 테스트<br>④ 실환경 수동 검증: `guard review agy` 실행 직후 / `ESC` 중단 후 `guard-web` 승인 클릭 → 즉시 자동 기상 확인 | `go test -race ./...` |
| **Stage 3** | **REVIEW** | `doc/review/` | 소켓 권한/경로 보안, 리소스 누수(goroutine/fd/sock), 비-TTY 폴백 안정성 최종 리뷰 | `make gate-fast`, `go test -race ./...` |

---

## 6. 완료 기준 (Acceptance Criteria)

- [ ] `guard <mode> agy` 실행 직후(아무 입력도 하지 않은 상태)에서 `guard-web` 승인 클릭 시 대상 세션이 즉시 기상하여 작업을 개시한다.
- [ ] 사용자가 `ESC`로 작업을 중단한 세션에서도 후속 승인 시 즉시 다시 기상한다.
- [ ] `tmux` 없이 일반 터미널 및 WSL 환경에서 동일하게 동작한다.
- [ ] 소켓이 없거나 비-TTY 세션인 경우에도 `Approve()`가 실패하지 않고 기존 `.inbox` 전달 및 Scope Lock이 정상 동작한다.
- [ ] 세션 종료 및 GC 후 `~/.guard/sessions/*.sock` 파일이 남지 않는다.
- [ ] `go test -race ./...` 및 `make gate-fast` 통과.
