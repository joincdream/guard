# [AG-1] Go PTY + Unix 소켓 Push Stage 1 구현 코드 리뷰 리포트

- **대상 핸드오프**: `hnd-20261205-abc72f2d` (`DEV` → `REVIEW`, Thread: `hnd-20261205-d644d3fb`)
- **검토일**: 2026-12-05
- **검토 대상**:
  - `go.mod`, `go.sum`
  - `internal/adapters/launcher/pty_control.go` (신규), `internal/adapters/launcher/launcher.go`
  - `internal/hub/handoff/pusher.go` (신규), `internal/hub/handoff/coordinator.go`
  - `internal/hub/session/manager.go`, `internal/hub/session/gc.go`
  - `cmd/guard/handoff.go`
- **결정론적 검증**:
  - `go test -race ./internal/adapters/launcher/... ./internal/hub/session/... ./internal/hub/handoff/... ./cmd/guard/...` → **PASS**
  - PLAN 계약 파일(`internal/hub/session/model.go`, `internal/hub/handoff/model.go`) DEV 임의 수정 없음 확인 → **PASS**
- **최종 판정**: **조건부 승인 (경미한 보완 3건 반영 후 TEST 위임 권장)**
  - Critical / High 결함 **0건**. 사전 리뷰(`ag1_pty_push_pre_review.md`)의 핵심 요구사항(Raw Mode, 제어 문자 새니타이징, 소켓 경로/권한 검증, 고아 `.sock` GC, 비차단 폴백)이 전반적으로 매우 깔끔하게 구현되었습니다.
  - 다만 실전 엣지 케이스 3건(**Medium 2건, Low 2건**)을 보완하면 완성도가 크게 높아집니다.

---

## 1. 사전 리뷰 체크리스트 반영 확인

| 항목 | 반영 여부 | 구현 근거 |
| :--- | :---: | :--- |
| **PTY Raw Mode 전환/복구 + `SIGWINCH`** | **PASS** | `launcher.go:258-262, 317-319, 353-367` (`term.MakeRaw`, `defer term.Restore`, `pty.InheritSize`) |
| **송·수신 제어 문자 새니타이징** | **PASS** | `pusher.go:187-198` (`sanitizeTerminalPrompt`), `pty_control.go:80-91` (`sanitizePromptText`) |
| **소켓 권한 `0o600` & `EvalSymlinks`/`ModeSocket` 검증** | **PASS** | `pty_control.go:108`, `pusher.go:136-167` (`os.Lstat` → `ModeSocket`, `EvalSymlinks` + `filepath.Rel`) |
| **`ctx` + 2초 타임아웃 & 비차단 폴백** | **PASS** | `pusher.go:96-132`, `coordinator.go:247` (실패 시 `false` 반환, `Approve()` 정상 완료) |
| **PID 생존 확인 및 고아 `.sock` GC** | **PASS** | `pusher.go:55`, `manager.go:187, 211`, `gc.go:70-108` (`cleanOrphanSockets`) |
| **종료 시그널(`SIGTERM`/`SIGHUP`) 및 정리 순서** | **PASS** | `launcher.go:307-338` (`listener.Close` → `.sock` 삭제 → `ptmx.Close` → `term.Restore`) |

---

## 2. 발견 사항 (Findings)

### [Medium-1] `isTerminalWriter(l.stdout)`가 `/dev/null`을 TTY로 오판할 수 있음
- **위치**: `internal/adapters/launcher/launcher.go:228, 439-449`
- **현상**:
  ```go
  func isTerminalWriter(w io.Writer) bool {
      ...
      return (info.Mode() & os.ModeCharDevice) != 0
  }
  ```
  `os.ModeCharDevice`는 `/dev/null`, `/dev/zero` 등 모든 문자 디바이스에 대해 `true`를 반환합니다. 예를 들어 `guard dev cmd >/dev/null`처럼 stdout이 `/dev/null`로 리다이렉트된 비대화형 실행에서도 `usePTY`가 `true`로 평가될 수 있습니다.
- **권고 조치**: 이미 직접 의존성으로 승격된 `github.com/charmbracelet/x/term`의 `term.IsTerminal(f.Fd())`를 사용하도록 `isTerminalWriter`를 교체.

---

### [Medium-2] `ptyWriter.WritePrompt`의 락 분리로 인한 동시 Push 프롬프트 겹침 가능성
- **위치**: `internal/adapters/launcher/pty_control.go:61-75`
- **현상**:
  - `WritePrompt`가 본문 `p.w.Write([]byte(clean))` 후 `p.mu.Unlock()` → `time.Sleep(50ms)` → `p.mu.Lock()` → `p.w.Write([]byte("\r"))` 순서로 락을 해제했다가 재획득합니다.
  - 운영자가 `guard-web`에서 2건의 핸드오프를 연속 승인하거나 사용자가 50ms 창에 키를 누르면, `본문A + 본문B + \r + \r` 형태로 두 프롬프트가 합쳐지거나 문자가 끼어들 수 있습니다.
- **권고 조치**: `WritePrompt`에서 본문 write + `submitDelay`(50ms) + `\r` write 전체를 단일 `p.mu.Lock()` / `defer p.mu.Unlock()`으로 보호하여 프롬프트 원자성 보장.

---

### [Low-1] `writeBootstrapInbox`의 세션 디렉토리 권한 `0o755` 잔존
- **위치**: `internal/adapters/launcher/launcher.go:452`
- **현상**:
  - `session/manager.go`와 `pty_control.go`는 세션 디렉토리를 `0o700`으로 생성하도록 강화되었으나, `launcher.go:203`에서 `sessionMgr.Create()`보다 먼저 호출되는 `writeBootstrapInbox`는 여전히 `os.MkdirAll(filepath.Dir(inboxPath), 0o755)`를 사용합니다.
  - `~/.guard/sessions`가 최초 생성되는 시점에 부트스트랩 인박스가 기록되면 디렉토리가 `0o755`로 생성됩니다.
- **권고 조치**: `launcher.go:452`의 디렉토리 권한을 `0o700`으로 통일.

---

### [Low-2] `defer` 등록 위치 및 `cleanOrphanSockets` 주석 정리
- **위치**: `internal/adapters/launcher/launcher.go:228-326`, `internal/hub/session/gc.go:70-72`
- **내용**:
  1. `launcher.go`에서 `defer` 정리 블록(307행)을 `if usePTY` 블록 직전(238행 부근)으로 올리면 `pty.Start`/`term.MakeRaw` 이후 예기치 않은 패닉 발생 시에도 터미널 복구(`term.Restore`)와 소켓 정리가 항상 보장됩니다.
  2. `gc.go:71-72` 주석의 `with a short grace period` 표현을 실제 구현(`net.DialTimeout` 프로브 방식)과 일치하도록 정리 권장.

---

## 3. 요약 (DEV 조치 후 TEST 진행)

- [ ] **Medium-1**: `launcher.go` `isTerminalWriter`에서 `term.IsTerminal(f.Fd())` 사용
- [ ] **Medium-2**: `pty_control.go` `WritePrompt`에서 본문 + `submitDelay` + `\r` 전체를 단일 뮤텍스로 보호
- [ ] **Low-1**: `launcher.go` `writeBootstrapInbox` 디렉토리 권한 `0o700` 통일
- [ ] **Low-2**: `launcher.go` 정리 `defer` 상단 배치 및 `gc.go` 주석 정합화
