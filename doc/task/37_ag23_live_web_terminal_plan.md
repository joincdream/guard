# AG-23: Go PTY 기반 실시간 웹 터미널 확인 및 양방향 제어 (`xterm.js` 드로어) 설계서

- **Jira 이슈**: `AG-23` — `[Guard / Guard Web] Go PTY 기반 실시간 웹 터미널 확인 및 양방향 제어 (xterm.js 드로어)`
- **작성일**: 2026-12-24
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/30_ag22_stage_io_and_live_output_plan.md`](./30_ag22_stage_io_and_live_output_plan.md)

---

## 1. 배경 및 목표

현재 `guard-web`의 1단계 PTY 출력 미리보기(`GET /api/sessions/{id}/output`)는 ANSI 커서 이동 시퀀스(`ESC[row;colH`, `ESC[nA/B/C/D`)를 제거한 1차원 줄 버퍼 방식이라, `agy` 같은 풀스크린/부분 패치 TUI 출력이 조각나 깨집니다. 또한 인터랙티브 메뉴 선택·`Ctrl+C` 중단·직접 대화 입력이 필요할 때마다 로컬 OS 터미널로 창을 전환해야 합니다.

`guard` 런처(`internal/adapters/launcher`)가 이미 `creack/pty` 마스터(`ptmx`)와 세션별 `0600` Unix 도메인 제어 소켓(`~/.guard/sessions/<id>.sock`)을 소유하고 있으므로, 이를 **WebSocket + `xterm.js` 하단 슬라이드 드로어**로 연결해 `guard-web` 안에서 각 세션의 실제 터미널 화면을 원본 그대로 확인하고 안전하게 제어할 수 있게 합니다.

---

## 2. UI/UX 설계 방안

### 2.1 핵심 UX 원칙
1. **스레드 작업과 병행 가능한 하단 도킹 드로어 (Bottom Slide-Up Drawer)**:
   - 터미널은 가로 폭이 넓어야(80~140 cols) TUI·로그·테이블이 줄바꿈 없이 읽힙니다.
   - 문서는 우측 드로어(`FilePreviewDrawer`), 터미널은 **하단 전체 폭 도킹 드로어(`TerminalDrawer`)** 로 역할을 분리해, 상단에서 스레드 Input/Output·승인 카드를 보면서 하단에서 에이전트 터미널을 동시에 확인할 수 있습니다.
2. **안전 우선 기본값 — `관전 모드` + `호스트 크기 유지`**:
   - **입력 잠금(기본 `관전 모드`)**: 웹에서 실수로 키를 눌러 실행 중인 에이전트를 방해하지 않도록 기본은 읽기 전용 관전으로 열고, 사용자가 **`[직접 제어]`** 토글을 켤 때만 키보드 입력을 PTY로 전송합니다.
   - **크기 충돌 방지(기본 `호스트 크기 유지`)**: 로컬 터미널과 동시 연결 시 `SIGWINCH` 레이아웃 깨짐을 막기 위해 기본은 호스트 PTY의 `(cols × rows)` 그대로 미러링하고, 웹 단독 작업 시에만 **`[웹 크기에 맞추기]`** 토글로 리사이즈합니다.
3. **어디서나 1클릭 진입 + 드로어 내 세션 전환**:
   - **진입점 3곳**:
     1. **`StageInspector.vue`** (현재 활성 단계 라이브 바): `[터미널 열기]` 버튼
     2. **`SessionDetailPane.vue`** (세션 상세 헤더/출력 바): `[라이브 터미널 열기]` 버튼
     3. **`SidebarPane.vue`** (좌측 사이드바 각 활성 세션 행 우측): 소형 `Terminal` 아이콘 버튼(`@click.stop`) — **현재 스레드 화면을 벗어나지 않고** 다른 모드 세션 터미널을 즉시 확인 가능
   - **드로어 상단 세션 탭 바**: 드로어를 닫지 않고 실행 중인 다른 세션(`PLAN` · `DEV` · `TEST` · `REVIEW`)을 1클릭으로 전환.

### 2.2 터미널 드로어 와이어프레임

```text
┌──────────────────────────────────────────────────────────────────────────────────────┐
│ [● DEV a1b2c3] [○ TEST d4e5f6] [○ PLAN cc2e83]     ● 연결됨 · 120×34 (호스트 크기)    │
│ [👁 관전 모드 | ⌨️ 직접 제어] [↔ 웹 크기 맞춤] [Ctrl+C]  │ [작게|보통|전체] [재연결] [✕] │
├──────────────────────────────────────────────────────────────────────────────────────┤
│                                                                                      │
│   (xterm.js 실시간 캔버스 — Light/Dark 디자인 토큰 자동 연동)                          │
│   • 관전 모드: 스크롤·드래그 복사 가능 / 키 입력 차단 안내 배지 표시                   │
│   • 직접 제어: 상단 status-info 강조선 + 일반 입력·한글·방향키·Esc·Ctrl+C 즉시 전달     │
│                                                                                      │
├──────────────────────────────────────────────────────────────────────────────────────┤
│ (연결 끊김/구버전 세션 시 하단 상태 배너 — 마지막 화면 유지 + 재연결/재시작 안내)       │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

### 2.3 높이 프리셋·키보드·예외 상태 UX
- **3단계 높이 프리셋** (`localStorage` 키: `guard-web-terminal-height`, `contract-check.mjs` 준수 — 인라인 `style=` 없이 표준 Tailwind 클래스만 사용):
  - `작게`: `h-72` (288px, 상단 스레드 병행 모니터링)
  - `보통` (기본값): `h-96` (384px, 일반 확인·대화)
  - `전체`: `inset-0 h-full` (집중 풀스크린 제어)
- **키보드 단축키 충돌 방지**:
  - `직접 제어` 모드에서 `Escape`는 TUI 취소 키(`agy` 등)로 PTY에 전달되어야 하므로 드로어를 닫지 않습니다.
  - `관전 모드`에서만 `Escape`로 드로어 닫기를 허용하고, `✕` 버튼은 언제든 닫기 가능.
- **예외 상태 UX**:
  - **연결 중**: `세션 터미널에 연결하는 중...` 상태 표시.
  - **구버전 런처(`unsupported_launcher`)**: `"구버전 guard 런처로 실행된 세션입니다. 세션을 재시작하면 실시간 웹 터미널을 사용할 수 있습니다."` 명확 안내.
  - **연결 종료/세션 종료**: `xterm.js`의 마지막 화면을 지우지 않고 유지한 채 상단 배너에 `연결이 종료되었습니다` + `[재연결]` 버튼 표시.
- **Light / Dark 테마 연동**:
  - `document.documentElement`의 `data-theme` 변화를 `MutationObserver`로 감지해 `web/src/styles/tokens.css`의 시맨틱 CSS 변수(`--color-code-bg`, `--color-fg-primary`, `--color-status-active`, `--color-status-blocked`, `--color-status-wait`, `--color-status-info`)를 읽어 `xterm.js` `ITheme`에 동적 반영 (Vue 파일 내 raw 색상 0건 유지).

---

## 3. 백엔드 및 프로토콜 상세 설계

### 3.1 Launcher PTY 브로드캐스트 허브 (`internal/adapters/launcher/pty_hub.go` 신설)

- **`ptyStreamHub`**:
  - `launcher.go`의 PTY 읽기 파이프를 `io.Copy(io.MultiWriter(l.stdout, outputBuf, streamHub), ptmx)`로 연결.
  - **Raw Replay 링버퍼**: 최근 최대 **128 KiB** raw 바이트를 원형 버퍼에 보관해 뒤늦게 웹 터미널에 접속해도 최근 화면 상태가 즉시 재현되도록 함.
  - **비차단 팬아웃 (핵심 불변식)**:
    - 최대 동시 구독자: `8`명 (초과 시 `too_many_clients` 오류 반환).
    - 구독자별 유한 채널 버퍼(예: `64` 청크). 소비자가 느려 버퍼가 가득 차면 **로컬 터미널 `l.stdout`을 절대 블로킹하지 않고** 해당 느린 웹 구독자 연결만 정리(`drop`/close).
  - **크기 변경 브로드캐스트**: `SIGWINCH` 수신 시 호스트 `pty.Getsize(ptmx)`의 `(cols, rows)`를 구독자에게 알림.
  - **종료 정리**: 세션 종료(`doneCh` close) 시 모든 활성 구독자에게 `exit` 알림 후 채널 일괄 정리(`-race` 무결함).

### 3.2 Control Socket 양방향 `attach` 프로토콜 (`internal/adapters/launcher/pty_control.go`)

기존 단발성 `{"type":"prompt"}` 및 `{"type":"tail"}`을 100% 하위 호환 유지하면서 `{"type":"attach"}` 스트림 모드를 추가합니다.

- **업그레이드 핸드셰이크**:
  1. 클라이언트가 `{"type":"attach"}\n` 전송.
  2. 서버가 `conn.SetDeadline(time.Time{})`로 단발성 2초 타임아웃을 해제하고 양방향 NDJSON 스트림 모드로 전환.
  3. 서버 즉시 응답:
     - `{"type":"ready","cols":120,"rows":34}\n`
     - Replay 버퍼가 비어 있지 않으면 `{"type":"output","data":"<base64>"}\n` 1회 전송.
- **이후 양방향 프레임**:
  - **Launcher → Web**:
    - `{"type":"output","data":"<base64>"}\n` (최대 32 KiB/프레임 분할)
    - `{"type":"size","cols":120,"rows":34}\n`
    - `{"type":"exit","reason":"session_closed"}\n`
  - **Web → Launcher**:
    - `{"type":"input","data":"<base64>"}\n` (디코딩 후 최대 16 KiB 상한 → `pw.WriteRaw(bytes)`)
    - `{"type":"resize","cols":120,"rows":34}\n` (`cols` 20..500, `rows` 5..200 검증 → `pty.Setsize(ptmx, &pty.Winsize{Rows, Cols})`)

### 3.3 `guard-web` WebSocket 브리지 & 보안 (`internal/adapters/web`)

- **의존성 추가**: Go 모듈에 **`github.com/coder/websocket`** (경량·순수 Go·Context 네이티브·전이 의존성 0) 추가.
- **엔드포인트**: `GET /api/sessions/{id}/terminal` (`session_handler.go` 등록, 멀티 Vault 쿼리 파라미터 `?vault=<id>` 지원 — 브라우저 `WebSocket` API는 커스텀 헤더를 못 보내므로 **`?vault=<id>` 쿼리 파라미터**로 Vault를 지정!).
  - **중요 설계 포인트**: 브라우저 표준 `new WebSocket(url)`은 `X-Guard-Vault` 헤더를 보낼 수 없으므로, `extractVaultID(r)`가 헤더(`X-Guard-Vault`)가 없을 때 쿼리 파라미터 `vault`도 함께 확인하도록 `internal/adapters/web/internal/api/`를 보완합니다(기존 SSE `event_handler.go`와 동일 패턴 확인 및 통일).
- **보안 경계 (필수 — CSWSH & 탈출 원천 차단)**:
  1. **Origin 검증 (`middleware/origin.go`)**: 기존 `isMutatingMethod`뿐 아니라 **`strings.EqualFold(r.Header.Get("Upgrade"), "websocket")`** 요청에도 `isAllowedLoopbackOrigin` 검증을 강제 적용! (비허용 Origin 시 `403 FORBIDDEN_ORIGIN`)
  2. **HTTP Hijacker 지원 (`middleware/logging.go`)**: `statusRecorder`에 `Hijack() (net.Conn, *bufio.ReadWriter, error)` 명시 구현(`Unwrap()`과 병행)해 WebSocket 업그레이드가 미들웨어 체인에서 실패하지 않도록 보장.
  3. **워크스페이스 격리 & 소켓 검증**: `sessionRepo.DialTerminal(ctx, id)`가 `ensureWorkspaceSession(id)`(타 Vault 404) + `handoff.DialControlSocket(ctx, mgr, sess)`(`0600`·심볼릭 링크 차단·세션 디렉토리 경계·PID 생존 검증)를 통과한 `net.Conn`만 반환.
  4. **연결 정리**: 클라이언트 끊김, 서버 종료(`ctx.Done()`), 또는 Launcher 종료 시 양쪽 고루틴·소켓·WebSocket을 누수 없이 즉시 종료.

---

## 4. 계약 변경 명세 (Stage 0 — PLAN 소유, 순수 확장)

### 4.1 Go 계약
- [`internal/adapters/web/contract/storage.go`](../../internal/adapters/web/contract/storage.go):
  - `SessionRepo`: `+ DialTerminal(ctx context.Context, id string) (net.Conn, error)`
- [`internal/adapters/web/contract/service.go`](../../internal/adapters/web/contract/service.go):
  - `SessionService`: `+ DialTerminal(ctx context.Context, sessionID string) (net.Conn, error)`
- *(기존 DTO 및 생성자 시그니처 변경 없음)*

### 4.2 TypeScript 계약
- [`web/src/contract/components.ts`](../../web/src/contract/components.ts):
  - `+ TerminalDrawerProps` (`open`, `sessionId`, `sessions`, `vaultId?`, `theme?`) & `TerminalDrawerEmits` (`close`, `selectSession`, `openSessionDetail`)
  - `SidebarPaneEmits`: `+ openTerminal: [sessionId: string]`
  - `StageInspectorEmits`: `+ openTerminal: [sessionId: string]`
  - `ThreadDetailPaneEmits`: `+ openTerminal: [sessionId: string]`
  - `SessionDetailPaneEmits`: `+ openTerminal: [sessionId: string]`

---

## 5. 프론트엔드 모듈 구성 (`web/src`)

- **의존성 추가**: `web/package.json`에 `@xterm/xterm`, `@xterm/addon-fit` 추가.
- **신규 파일**:
  1. **`web/src/utils/terminalClient.ts`**:
     - `buildTerminalWebSocketUrl(sessionId, vaultId)` (현재 `window.location` 프로토콜 `http→ws` / `https→wss` + `?vault=...`)
     - `import('@xterm/xterm')`, `import('@xterm/addon-fit')`, `import('@xterm/xterm/css/xterm.css')` **동적 지연 로드** (초기 대시보드 번들 증가 0)
     - Base64 UTF-8 안전 인코딩/디코딩 헬퍼 + CSS 변수 기반 `readTerminalTheme()` 헬퍼.
  2. **`web/src/components/session/TerminalDrawer.vue`**:
     - 하단 도킹 슬라이드 드로어, 상단 멀티 세션 전환 탭, 연결 상태·해상도(`cols×rows`) 표시, `관전 모드`/`직접 제어` 토글, `웹 크기 맞춤` 토글, `Ctrl+C` 버튼, 3단계 높이 프리셋(`localStorage`), 재연결·구버전 안내·오류 배너, 언마운트 시 `WebSocket.close()`·`Terminal.dispose()`·`ResizeObserver`/`MutationObserver` 완전 해제.
- **연동 수정**:
  - `App.vue`: 전역 `terminalDrawerOpen` / `terminalSessionId` 상태 관리 및 `<TerminalDrawer>` 마운트.
  - `SidebarPane.vue`, `StageInspector.vue`, `ThreadDetailPane.vue`, `SessionDetailPane.vue`: `[터미널 열기]` 진입 버튼 연결.
- **디자인 토큰 준수 (`contract-check.mjs`)**: 모든 `.vue` 파일에서 `<style>` 블록·인라인 `style=`·raw 색상·임의 대괄호 치수 금지.

---

## 6. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/37_ag23_live_web_terminal_plan.md`) 승인 후 Go/TS 계약 동결 및 DEV 위임 | `gofmt`, `go build ./internal/adapters/web/contract/...`, `node web/scripts/contract-check.mjs` PASS |
| **Stage 1** | `DEV` | `go.mod`(`coder/websocket`), `launcher`(`pty_hub.go`, `pty_control.go`, `launcher.go`), `handoff`(`pusher.go` `DialControlSocket`), `web` 백엔드(`middleware/origin.go`, `logging.go`, `storage/session_repo.go`, `service/session_service.go`, `api/session_handler.go`), 프론트엔드(`@xterm/xterm`, `terminalClient.ts`, `TerminalDrawer.vue`, `App.vue` 및 진입점 4곳) + `make build-web-full` | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 백엔드/프론트엔드 블랙박스·보안·`-race` 테스트:<br>1) Launcher: `ptyStreamHub` 128 KiB Replay·다중 구독자 팬아웃·느린 소비자 비차단 드롭·8명 상한·`attach` 양방향 입출력·`resize` 클램핑·세션 종료 시 `exit` 브로드캐스트·기존 `prompt`/`tail` 하위 호환(`-race`)<br>2) WebSocket API 보안: 비허용 `Origin` 403(CSWSH 차단), 타 Vault 세션 404 격리, 존재하지 않는 세션 404, 구버전 런처 `unsupported_launcher` 처리, 실 PTY+WebSocket E2E 양방향 입출력 검증(`-race`)<br>3) Frontend: `TerminalDrawer` 열기/닫기, 세션 탭 전환, 기본 `관전 모드`(입력 차단) ↔ `직접 제어`(입력 전달), `Ctrl+C` 전송, `웹 크기 맞춤` 토글, 3단계 높이 `localStorage` 영속화, `Escape` 키 분기, 언마운트 리소스 해제, 기존 31개 테스트 파일 100% 회귀 | `make review-web`, `make test-frontend`, `go test -race ./...` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + WebSocket CSWSH/Hijack 보안·고루틴/채널 누수(`-race`)·번들 코드 스플리팅·디자인 토큰 감사 | `doc/review/ag23_live_web_terminal_final_review.md` 작성 후 `PLAN` 승인 회신 |
