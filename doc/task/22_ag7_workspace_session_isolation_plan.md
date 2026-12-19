# [AG-7] Obsidian Vault 모델 기반 멀티 워크스페이스 세션 격리 및 통합 관제 아키텍처 작업 계획서

- **Jira 티켓**: `AG-7` (`https://joincdream.atlassian.net/browse/AG-7`) — `[Guard] 멀티 프로젝트(워크스페이스) 동시 실행 시 세션 격리 및 구분 기능`
- **작성일**: 2026-12-12
- **아키텍처 목표**: **Obsidian Vault 모델 완성** — 프로젝트 디렉토리 = 독립 Vault로 격리하고, **단일 `guard-web` 앱(포트 1개)**에서 여러 프로젝트의 핸드오프·세션·정책·Git Diff를 자유롭게 전환 관제
- **상태**: **Done (Stage 1~5 완료 · `main` 커밋 `f03343e` 반영)**

---

## 1. 배경 및 목표

### 1.1 현행(As-Is) 구조의 한계
Guard는 이미 프로젝트 디렉토리 자체가 **Vault** 역할을 하도록 설계되어 있다(`.guard/state.db`, `.guard/board/`, `guard-policy.yaml`, `.agents/`). 그러나 현재 두 가지 구조적 한계 때문에 멀티 프로젝트 동시 작업이 불편하고 위험하다.

1. **세션 격리 부재 (데이터 혼입 및 삭제 위험)**:
   - 세션 저장소(`~/.guard/sessions/*.json`, `*.sock`)가 전역 단일 경로를 공유하는데, 조회·집계·정리 계층(`session_repo.go`, `control_tower.go`, `guard status`, `guard clean`)에 `workspace` 필터가 없다.
   - 특히 **`guard clean --all`** 실행 시 타 프로젝트에서 실행 중인 활성 세션 JSON 및 PTY 제어 소켓(`*.sock`)까지 삭제된다.
2. **단일 워크스페이스 고정 서버 (`guard-web`)**:
   - `cmd/guard-web/main.go`와 `server.go`가 기동 시 단일 `wsRoot` 1개에만 바인딩되므로, 2개 이상의 프로젝트를 동시에 웹으로 관제하려면 프로젝트마다 포트를 달리해(`8787`, `8788`, ...) `guard-web`을 여러 번 띄워야 한다.
   - 이는 향후 **Wails 데스크탑 앱 전환** 방향과도 맞지 않는다.

### 1.2 목표 (Goals) — Obsidian Vault 모델 완성
| Obsidian 개념 | Guard Vault 모델 구현 |
| :--- | :--- |
| **Vault (프로젝트 디렉토리)** | 각 프로젝트 디렉토리(`.guard/state.db`, `.guard/board/`, `guard-policy.yaml`, `.agents/`)가 독립된 Vault 단위 |
| **전역 Vault 레지스트리 (`obsidian.json`)** | `~/.guard/workspaces.json` (등록/최근 Vault) + `~/.guard/sessions/*.json` (실행 중인 세션의 프로젝트 **자동 감지**) |
| **단일 앱 내 Vault 전환기** | **단일 `guard-web` 인스턴스(1포트)** 상단의 **Vault 스위처**로 여러 프로젝트를 클릭 한 번에 전환하고, 비활성 Vault의 `승인 대기`·`DENY` 배지를 실시간 감지 |
| **터미널 CLI/TUI 안전 격리** | `guard top`, `guard status`, `guard clean`은 기본적으로 현재 디렉토리(Vault)만 격리 처리하며, CLI는 `--all-workspaces` 전역 옵션 제공 |

### 1.3 핵심 아키텍처 결정 (ADR)

| # | 결정 항목 | 확정 내용 | 근거 |
| :-: | :--- | :--- | :--- |
| ADR-1 | **세션 저장소 경로 유지 (`~/.guard/sessions`)** | 세션 JSON·소켓은 `~/.guard/sessions`에 유지하고 `workspace` 필드로 논리 격리 | `<workspace>/.guard/sessions/*.sock` 이전 시 macOS/Linux Unix 도메인 소켓 경로 길이 제한(104/108B) 초과 위험 |
| ADR-2 | **Vault ID = 정규화 경로 결정적 해시** | `sha256(NormalizeWorkspace(path))[:12]` (12자 hex) | URL/쿼리 파라미터 안전성, 동일 경로 재등록 시 멱등성 보장, symlink 경로 정규화 일관성 |
| ADR-3 | **기존 `wsRoot` 바인딩 컴포넌트 100% 재사용 (`VaultRuntime` 풀)** | `HandoffRepo`, `SessionRepo(mgr, wsRoot)`, `FileReader`, `GitInspector`, `ThreadService`, `SessionService`, `EventBroker` 묶음을 `VaultRuntime`으로 캡슐화해 `VaultManager`가 `map[vaultID]*VaultRuntime`으로 관리 | 기존 5개 서비스/레포 인터페이스를 전면 재작성하지 않고도 완벽한 Vault 격리와 동적 전환 달성 |
| ADR-4 | **API 컨텍스트 전달 = `?vault=<id>` (+ 하위 호환)** | 모든 워크스페이스 스코프 REST/SSE 요청에 `?vault=<id>`(또는 `X-Guard-Vault` 헤더) 지원. 미지정 시 서버 기동 기본 Vault로 폴백 | 브라우저 `EventSource`(SSE)는 커스텀 헤더를 지원하지 않으므로 쿼리 파라미터가 REST·SSE 공통 정본으로 최적이며, 기존 API 호출과 100% 하위 호환 |
| ADR-5 | **비활성 Vault 실시간 알림** | `VaultManager`가 백그라운드 요약 폴러로 등록/활성 Vault의 `pending_approval_count`·`active_sessions`·`blocked_sessions`를 집계해 `vaults_updated` SSE 이벤트로 브로드캐스트 | 프로젝트 A를 관제 중에도 프로젝트 B에 승인 대기 핸드오프가 도착하면 상단 스위처 `+N` 배지가 즉시 점등되어 인지 가능 |
| ADR-6 | **비침투 초기화 (Lazy DB & Guard Root 탐색)** | `-workspace` 미지정 기동 시 유효 Guard 루트(`.guard/`, `.agents/`, `guard-policy.yaml`)를 탐색하며, 비-Guard 폴더(예: `$HOME`)는 `workspaces.json`에 자동 등록하지 않음. 요약 폴러는 `.guard/state.db` 미존재 시 DB를 생성하지 않음 | 홈 디렉토리 등에 빈 `.guard/state.db`가 자동 생성되거나 비-Guard 폴더가 레지스트리에 고착되는 디스크 오염 방지 |

### 1.4 사전 리뷰 적정성 조율 (Design Scope Guard)
사전 리뷰(`hnd-20261212-b2add351`) 지적 사항 중 아키텍처·빌드 게이트·세션 무결성과 직결된 항목은 전량 반영하고, 과잉 엔지니어링 및 전역 계약 파급이 큰 아래 4건은 기획/설계 단계에서 의도적으로 제외·단순화했다:
1. **전역 에러 코드 `'CONFLICT'` 신설 제외**: `AllErrorCodes()`/`ERROR_CODES`/`errorMapper.ts` 전역 에러 계약을 건드리지 않고, `workspaces.json` 등록 항목은 제거를 허용하되 비영구 기본 컨텍스트 제거 요청만 기존 `contract.ErrInvalidInput`(`400`)으로 처리한다.
2. **동명 폴더 자동 치환 및 빈 요약 OS Notification 제외**: 드롭다운 행의 전체 `Path`(툴팁 포함) 표시와 `PATCH` 별칭 편집으로 충분하며, 요약 카운트만으로 맥락(`from→to`, `summary`) 없는 OS 알림이나 토스트 클릭 라우팅을 추가하지 않는다(상단 `+N` 배지로 일관 유지).
3. **비-Guard 기동 시 기본 Vault 임의 대체 제외**: 기동 디렉토리의 `PersistDefaultVault: false` 및 Lazy DB만 적용하며, 서버 `defaultVaultId`를 타 Vault로 몰래 교체하지 않는다(프론트 `localStorage` 복원 규칙 유지).
4. **전 스토어 `vaultEpoch` 가드 제외**: 로컬 loopback 환경에서 전 스토어 액션에 세대 번호를 심는 대신 `selectVault()` 시 상태 초기화 + 재조회 + `eventSync.restart()`로 단순하게 유지한다.

### 1.4 제외 범위 (Out of Scope)
- Vault 목록에서 제거(`DELETE /api/vaults/{id}`) 시 디스크의 실제 프로젝트 파일이나 `.guard/` 삭제 (Obsidian과 동일하게 목록에서만 제거)
- 프로젝트 간 크로스-Vault 핸드오프 전송 (핸드오프는 동일 Vault 내부 모드/세션 간 프로토콜 유지)
- `guard doctor`의 `DOC-005` 전역 세션 저장소 진단 변경

---

## 2. 사용자 관점 변화 (Before / After 시나리오)

> **기준 상황**: 개발자가 동시에 2개의 프로젝트에서 AI 에이전트를 실행하고 있다.
> - **프로젝트 A (`/work/guard`)**: `DEV(a1b2c3d4)`, `TEST(e5f6g7h8)` 실행 중
> - **프로젝트 B (`/work/billing-api`)**: `DEV(99aa88bb)`, 커스텀 모드 `SEC(77cc66dd)` 실행 중

### 시나리오 1. 단일 `guard-web`으로 멀티 프로젝트 동시 관제 (핵심 UX 변화)
- **Before (현재)**
  - `guard-web`을 프로젝트 A에서 띄우면 프로젝트 B의 핸드오프·정책·Git Diff를 볼 수 없어 프로젝트 B용 `guard-web -addr 127.0.0.1:8788`을 또 띄워야 한다.
  - 반면 사이드바의 **활성 세션**에는 프로젝트 A와 B의 세션이 구분 없이 섞여 나오고, 프로젝트 A에 없는 `SEC` 모드 필터 칩이 끼어든다.
- **After (AG-7 Vault 완성 후)**
  - 개발자는 **`guard-web`을 딱 1번(`http://127.0.0.1:8787`)만 실행**한다.
  - 터미널에서 프로젝트 B(`/work/billing-api`)에 `guard dev agy`를 실행하면, 별도 등록 없이도 상단 **Vault 스위처**에 `billing-api`가 자동 감지되어 나타난다.
  - 상단 Vault 스위처에서 **`guard`** ↔ **`billing-api`**를 클릭 한 번으로 전환하면, 해당 프로젝트의 **핸드오프·활성 세션·가드레일 정책·Git Diff·참조 파일**이 즉시 해당 Vault 기준으로 전환된다.
  - **`guard`**를 보고 있는 도중 **`billing-api`**에 승인 대기 핸드오프가 도착하면, 상단 Vault 스위처에 **승인 대기 배지(`+1`)**가 즉시 표시되어 클릭 한 번으로 해당 Vault로 넘어가 승인할 수 있다.
  - 에이전트가 꺼져 있는 프로젝트라도 `+ Vault 추가`(`~/...` 홈 경로 확장 지원)로 경로를 등록해 두면 언제든 과거 핸드오프 보드와 `guard-policy.yaml`을 열람할 수 있으며, 미초기화 프로젝트 조회 시에도 빈 `.guard/state.db`를 강제 생성하지 않는다. 별칭 수정(`PATCH`)으로 동명 폴더도 사용자가 원하는 이름으로 구분 가능하다.

### 시나리오 2. `guard top` (TUI 관제탑)
- **Before**: `/work/guard`에서 `guard top` 실행 시 핸드오프 큐는 `/work/guard`만 보이지만 세션 패널에는 `/work/billing-api` 세션까지 혼입.
- **After**: 핸드오프 큐와 세션 패널 모두 현재 디렉토리(`/work/guard`) 소속만 일관되게 표시.

### 시나리오 3. `guard status` 터미널 상태 확인
- **Before**: 어느 프로젝트에서 실행하든 머신 전체의 모든 프로젝트 세션이 한꺼번에 출력.
- **After**:
  - `guard status`: 현재 워크스페이스 소속 세션만 출력 (+ 조회 범위 안내).
  - `guard status --all-workspaces`: 전체 워크스페이스 세션을 프로젝트 경로와 함께 출력.

### 시나리오 4. `guard clean --all` 실행 시 타 프로젝트 보호
- **Before (위험)**: `/work/guard`에서 `guard clean --all` 실행 시 `~/.guard/sessions/` 전체가 삭제되어, 옆 터미널에서 실행 중인 `/work/billing-api`의 활성 세션과 PTY 제어 소켓(`*.sock`)까지 파괴됨.
- **After (안전)**:
  - `guard clean --all`: **현재 워크스페이스(`/work/guard`)** 소속 세션·소켓만 삭제. `/work/billing-api` 활성 세션·소켓은 100% 보존.
  - `guard clean --all --all-workspaces`: 명시적으로 전역 옵션을 줄 때만 전체 삭제.

### 시나리오 5. 심볼릭 링크(Symlink) 경로 일관성
- **Before**: `/mnt/data/project`와 심볼릭 링크 `~/project`로 각각 진입 시 동일 프로젝트임에도 세션 라우팅·격리가 어긋날 수 있음.
- **After**: `NormalizeWorkspace` 단일 정본으로 실경로 정규화하여 항상 동일 Vault로 인식.

---

## 3. End-to-End Obsidian Vault 아키텍처

```mermaid
flowchart TD
    subgraph STORAGE["로컬 파일시스템"]
        VREG["~/.guard/workspaces.json<br/>(등록 Vault 레지스트리)"]
        SESS["~/.guard/sessions/<br/>*.json, *.sock (전역 저장소 유지)"]
        VA["Vault A (/work/guard)<br/>.guard/state.db · board/ · guard-policy.yaml"]
        VB["Vault B (/work/billing-api)<br/>.guard/state.db · board/ · guard-policy.yaml"]
    end

    subgraph HUB["Hub 계층 (SSOT)"]
        SHUB["internal/hub/session<br/>NormalizeWorkspace / SameWorkspace<br/>ListByWorkspace / CleanAndListByWorkspace / DeleteByWorkspace"]
        VHUB["internal/hub/vault (신규)<br/>VaultID(path) / Registry (Load/Register/Unregister)"]
    end

    SESS --> SHUB
    VREG --> VHUB

    subgraph WEB["단일 guard-web 서버 (1 포트)"]
        VMGR["VaultManager<br/>- 활성 세션 자동 감지 + Registry 병합<br/>- map[vaultID]*VaultRuntime (DCL / Lazy Open / Clean Close)<br/>- 멀티 Vault 요약 폴러 -> vaults_updated SSE"]
        RTA["VaultRuntime A<br/>Coordinator(A) · SessionRepo(A)<br/>ThreadSvc · SessionSvc · FileSvc · Broker(A)"]
        RTB["VaultRuntime B<br/>Coordinator(B) · SessionRepo(B)<br/>ThreadSvc · SessionSvc · FileSvc · Broker(B)"]
        ROUTER["HTTP/SSE Router<br/>/api/vaults (글로벌)<br/>/api/*?vault=<id> (Vault 라우팅)"]
    end

    SHUB --> VMGR
    VHUB --> VMGR
    VMGR --> RTA
    VMGR --> RTB
    VA --> RTA
    VB --> RTB
    VMGR --> ROUTER

    subgraph UI["Web Frontend (Vue 3 + Pinia)"]
        VSTORE["useVaultStore (activeVaultId, vaults, switchVault)"]
        SW["VaultSwitcher + AddVaultModal (AppShell 상단)"]
        PANES["Thread / Session / Policy / File Panes<br/>(선택된 Vault 컨텍스트로 자동 동기화)"]
    end

    ROUTER <-->|"REST + SSE (?vault=<id>)"| VSTORE
    VSTORE --> SW
    VSTORE --> PANES
```

---

## 4. 계층별 상세 설계 및 계약 (Contract-First)

> **PLAN 소유 계약 파일**: 아래 명시된 `internal/adapters/web/contract/**`, `web/src/contract/**`는 PLAN 단계에서 먼저 동결(Freeze)한 뒤 DEV 단계로 인계한다.

### 4.1 Session Hub 격리 및 Handoff/Launcher 정합성 (`internal/hub/session/`, `internal/hub/handoff/`, `internal/adapters/launcher/`)
1. **정규화 단일 정본 (`internal/hub/session/workspace.go` 신규, Stage 2 DEV 구현)**:
   - `NormalizeWorkspace(path string) string`: `TrimSpace` → 선행 `~` / `~/`를 `os.UserHomeDir()`로 확장 → `filepath.Abs` → `filepath.EvalSymlinks`(best-effort) → `filepath.Clean`. 빈 문자열은 `""`.
   - `SameWorkspace(a, b string) bool`: 둘 다 비어 있지 않고 `NormalizeWorkspace(a) == NormalizeWorkspace(b)`일 때만 `true`.
2. **`Manager` 확장 (`manager.go`, `gc.go`, Stage 2 DEV 구현)**:
   - `Create(sess)`: `sess.Workspace`가 비어 있지 않으면 `NormalizeWorkspace`로 정규화 저장.
   - `FindActiveByMode(mode, workspace)`: `SameWorkspace` 비교로 통일.
   - `ListByWorkspace(workspace string) ([]*Session, error)`: 빈 값이면 `List()`, 비어 있지 않으면 `SameWorkspace` 필터링.
   - `CleanAndListByWorkspace(workspace string) ([]*Session, []string, error)`: 빈 값이면 `CleanAndList()`. 비어 있지 않으면 일치하는 워크스페이스의 죽은 PID만 삭제하고, **타 프로젝트의 활성/죽은 세션과 `*.sock` 파일은 절대 건드리지 않기 위해 전역 `cleanOrphanSockets`를 호출하지 않는다** (`cleanOrphanSockets`는 전역 `CleanAndList()` 전용 유지).
   - `CleanStaleSessionsByWorkspace(workspace string) ([]string, error)`: 위 메서드의 래퍼.
   - `DeleteByWorkspace(workspace string) (int, error)`: 빈 값이면 에러 반환(안전장치). 일치 세션만 `Delete(sess.ID)` 호출.
   - **인박스 고아 파일 정리 (`Delete`, `DeleteByWorkspace`, `DeleteAll`)**: 세션 삭제 시 `.json`, `.sock`, `.<id>.lock`뿐만 아니라 `launcher.go`/`coordinator.go`가 생성하는 **`<id>.inbox` 및 `.<id>.inbox.lock`**도 함께 삭제한다.
3. **크로스-워크스페이스 누수 차단 (`coordinator.go`, `launcher.go`, Stage 2 DEV 구현)**:
   - `handoff.Coordinator.Approve()`(`coordinator.go:188-192`): `it.To.SessionID != ""` 직접 지정 시에도 `c.sessMgr.Get(it.To.SessionID)` 결과에 대해 `c.workspaceRoot == "" || session.SameWorkspace(sess.Workspace, c.workspaceRoot)` 검증을 수행해 타 프로젝트 세션 인박스/PTY 주입을 차단한다.
   - `coordinator.reconcileWorkspaceScopes()`(`coordinator.go:555-575`): `CleanAndList()` → `CleanAndListByWorkspace(c.workspaceRoot)`로 교체하고 `SameWorkspace` 비교를 사용한다.
   - `launcher.Run()`(`launcher.go:75`): 기동 시 `CleanStaleSessions()` → `CleanStaleSessionsByWorkspace(workspace)`로 교체한다.

### 4.2 Vault 레지스트리 (`internal/hub/vault/` 신규)
- **파일 경로**: `~/.guard/workspaces.json` (원자적 임시 파일 + `os.Rename` 쓰기, `0600`).
- **계약 및 모델 (Stage 1 PLAN 소유 — `internal/hub/vault/model.go`, `contract.go`)**:
  ```go
  var ErrInvalidVaultPath = errors.New("invalid vault path")

  type VaultRecord struct {
      ID           string    `json:"id"`             // sha256(canonicalPath)[:12]
      Name         string    `json:"name"`           // 기본: filepath.Base(path), 사용자 별칭 허용
      Path         string    `json:"path"`           // NormalizeWorkspace(path) (불변)
      Pinned       bool      `json:"pinned"`         // 스위처 상단 고정 여부
      AddedAt      time.Time `json:"added_at"`
      LastOpenedAt time.Time `json:"last_opened_at"`
  }

  type VaultPatch struct {
      Name   *string // non-nil 시 별칭 갱신 (TrimSpace 후 비어 있으면 filepath.Base(Path)로 복원)
      Pinned *bool   // non-nil 시 상단 고정 여부 갱신
  }

  type VaultRegistry interface {
      List() ([]VaultRecord, error)
      Get(id string) (*VaultRecord, error)
      Register(path, name string, pinned bool) (record VaultRecord, created bool, err error)
      Update(id string, patch VaultPatch) (VaultRecord, error)
      Unregister(id string) (bool, error)
      Touch(id string) error
  }
  ```
- **연산 및 검증 규칙 (`internal/hub/vault/registry.go`, Stage 2 DEV 구현)**:
  - `VaultID(path string) string`: `session.NormalizeWorkspace(path)` → `sha256` 앞 12자 hex.
  - `NewRegistry(filePath string) *Registry` (빈 경로면 `~/.guard/workspaces.json`).
  - `List()`: 없으면 빈 슬라이스 반환; `Pinned` 우선 → `LastOpenedAt DESC` 정렬.
  - `Get(id)`: 단건 조회, 미존재 시 `os.ErrNotExist`.
  - `Register(path, name, pinned)`: `NormalizeWorkspace`(~ 확장 포함) 적용 후 시스템 루트(`/`, Windows 드라이브 루트 등) 등록 거부(`ErrInvalidVaultPath`), 경로 존재 및 디렉토리 여부 검증(`os.Stat`), 이미 등록된 `ID`면 `Name`/`Pinned`/`LastOpenedAt` 갱신(`created=false` 멱등 반환), 신규면 `created=true` 반환.
  - `Update(id, patch)`: `Name` / `Pinned` 부분 수정 (`Path`는 ID 해시 원천이므로 불변).
  - `Unregister(id)`: 목록에서만 제거(디스크 무수정).
  - `Touch(id)`: `LastOpenedAt` 갱신.

### 4.3 CLI & TUI 격리 (`cmd/guard/main.go`, `internal/adapters/tui/control_tower.go`)
- **`guard top`**: `controlTower.reloadSessions()` → `m.sessMgr.CleanAndListByWorkspace(m.workspaceRoot)`.
- **`guard status [--all-workspaces]`**:
  - 기본: `CleanAndListByWorkspace(a.workspaceRoot)` + 조회 범위 표시.
  - `--all-workspaces`: `CleanAndList()`.
- **`guard clean [--all] [--all-workspaces]`**:
  - 기본: `CleanStaleSessionsByWorkspace(ws)`
  - `--all`: `DeleteByWorkspace(ws)` (타 프로젝트 활성 세션·소켓 보호)
  - `--all-workspaces`: `CleanStaleSessions()`
  - `--all --all-workspaces`: `DeleteAll()`
- **`internal/i18n/locales/{ko,en}.json`**: `cli.help`, `cli.status.scope_*`, `cli.clean.ws_*` 메시지 추가.

### 4.4 Web Backend 멀티 Vault 허브 (`internal/adapters/web/`)

#### 1) 스키마 계약 (`internal/adapters/web/contract/schema/vault.go` 신규)
```go
type VaultSource string

const (
    VaultSourceDefault       VaultSource = "default"        // guard-web 기동 기본 워크스페이스
    VaultSourceRegistered    VaultSource = "registered"     // ~/.guard/workspaces.json 등록
    VaultSourceActiveSession VaultSource = "active_session" // 실행 중인 세션에서 자동 감지
)

type VaultSummary struct {
    ID                   string      `json:"id"`
    Name                 string      `json:"name"`
    Path                 string      `json:"path"`
    Source               VaultSource `json:"source"`
    Pinned               bool        `json:"pinned"`
    IsDefault            bool        `json:"is_default"`
    Removable            bool        `json:"removable"` // registered이고 default가 아닐 때 true
    ActiveSessions       int         `json:"active_sessions"`
    BlockedSessions      int         `json:"blocked_sessions"`
    PendingApprovalCount int         `json:"pending_approval_count"`
    LastOpenedAt         *time.Time  `json:"last_opened_at,omitempty"`
}

type VaultListResponse struct {
    DefaultVaultID string         `json:"default_vault_id"`
    Vaults         []VaultSummary `json:"vaults"`
}

type RegisterVaultRequest struct {
    Path   string `json:"path"`
    Name   string `json:"name,omitempty"`
    Pinned bool   `json:"pinned,omitempty"`
}

type UpdateVaultRequest struct {
    Name   *string `json:"name,omitempty"`
    Pinned *bool   `json:"pinned,omitempty"`
}
```
- SSE 이벤트 및 에러 매핑 동기화 (`internal/adapters/web/contract/schema/event.go`):
  - `SSEEventVaultsUpdated SSEEventType = "vaults_updated"` (payload: `VaultListResponse`, 기존 `snake_case` 규칙 준수) + `AllSSEEventTypes()` 동기화
  - `vault.ErrInvalidVaultPath`는 `storage.vaultRepo`에서 기존 `contract.ErrInvalidInput`(`400 Bad Request`)으로 매핑 (전역 에러 코드 enum 변경 없음)

#### 2) 서비스·저장소·서버 계약 (`internal/adapters/web/contract/` & `contract_check_test.go`)
> **`.golangci.yml` `depguard` (`web-service-isolation`) 준수**: `internal/adapters/web/internal/service/**`는 `guard/internal/hub/**` 및 `guard/internal/adapters/web/internal/storage` import가 금지된다. 따라서 `internal/hub/vault`·`session`·`handoff`는 `storage` 및 루트 조립 계층(`web/server.go`)에만 격리하고, `service/vault_manager.go`는 순수 `contract` 인터페이스만 의존한다.

- **`storage.go`**:
  - `NewSessionRepoFunc`: `func(mgr *session.Manager, workspaceRoot string) SessionRepo`
  - `storage.sessionRepo`: `ListActive` → `CleanAndListByWorkspace`, `Get` / `ResetViolations` → 타 워크스페이스 세션이면 `contract.ErrNotFound` 반환.
  - `VaultEntry` 모델(ID, Name, Path, Pinned, AddedAt, LastOpenedAt) 및 `VaultRepo` 인터페이스 + `NewVaultRepoFunc` 추가:
    ```go
    type VaultRepo interface {
        VaultID(path string) string
        NormalizePath(path string) string
        HasHandoffStore(workspaceRoot string) bool // <ws>/.guard/state.db 존재 여부만 확인 (Lazy DB)
        List(ctx context.Context) ([]VaultEntry, error)
        Get(ctx context.Context, id string) (*VaultEntry, error)
        Register(ctx context.Context, path, name string, pinned bool) (entry VaultEntry, created bool, err error)
        Update(ctx context.Context, id string, name *string, pinned *bool) (VaultEntry, error)
        Unregister(ctx context.Context, id string) (bool, error)
        Touch(ctx context.Context, id string) error
    }

    type NewVaultRepoFunc func(registryPath string) VaultRepo
    ```
  - `storage/vault_repo.go`: `internal/hub/vault`·`internal/hub/session`을 감싸고, `vault.ErrInvalidVaultPath` → `contract.ErrInvalidInput`, `os.ErrNotExist` → `contract.ErrNotFound`로 매핑.
- **`server.go`**:
  - `ServerConfig`:
    - `WorkspaceRoot string` (기본 Vault 경로; 유효 Guard 프로젝트가 아니어도 폴백 컨텍스트로 사용 가능)
    - `HasValidWorkspace bool` (선택; 유효 Guard 워크스페이스 여부. `false`이면 기본 경로를 `workspaces.json`에 자동 영구 등록하지 않음)
    - `VaultRegistryPath string` (선택; 기본 `~/.guard/workspaces.json`, 테스트 격리용)
    - `CoordinatorFactory func(workspaceRoot string) (handoff.Coordinator, func(), error)` (선택; `cmd/guard-web/main.go`에서 주입하여 동적 Vault 생성 시 각 Vault의 `state.db`/`board/`/`renderer`를 열어줌. 미지정 시 기존 단일 `Coordinator`로 하위 호환 동작)
  - `web/server.go`에서 `storage.NewVaultRepo`, `storage.NewSessionRepo(cfg.SessionManager, "")`, 그리고 `OpenVaultRepos` 클로저(`CoordinatorFactory` 또는 기본 `cfg.Coordinator` + `storage.NewHandoffRepo`/`NewSessionRepo`/`NewPolicyRepo`/`NewFileReader`/`NewGitInspector`)를 조립해 `service.NewVaultManager`에 주입한다.
- **`service.go`**:
  - `VaultRepos` 묶음 및 `VaultRuntime` 인터페이스(확정):
    ```go
    type VaultRepos struct {
        Handoffs HandoffRepo
        Sessions SessionRepo
        Policies PolicyRepo
        Files    FileReader
        Git      GitInspector
    }

    type VaultRuntime interface {
        VaultID() string
        WorkspaceRoot() string
        Threads() ThreadService
        Sessions() SessionService
        Files() FileService
        Events() EventBroker
    }
    ```
  - `VaultManagerConfig` 구조체 및 `NewVaultManagerFunc` 생성자 계약 (`internal/hub` 타입 참조 없음 → `depguard` 위반 0건):
    ```go
    type VaultManagerConfig struct {
        DefaultWorkspaceRoot string
        PersistDefaultVault  bool // 유효 Guard 워크스페이스일 때만 true
        Vaults               VaultRepo
        GlobalSessions       SessionRepo
        OpenVaultRepos       func(workspaceRoot string) (VaultRepos, func(), error)
        PollInterval         time.Duration
        Logger               *slog.Logger
    }

    type NewVaultManagerFunc func(cfg VaultManagerConfig) (VaultManager, error)
    ```
  - `VaultManager` 인터페이스:
    - `DefaultVaultID() string`
    - `ListVaults(ctx context.Context) (schema.VaultListResponse, error)`
    - `GetVault(ctx context.Context, vaultID string) (schema.VaultSummary, error)`
    - `RegisterVault(ctx context.Context, req schema.RegisterVaultRequest) (summary schema.VaultSummary, created bool, err error)`
    - `UpdateVault(ctx context.Context, vaultID string, req schema.UpdateVaultRequest) (schema.VaultSummary, error)`
    - `UnregisterVault(ctx context.Context, vaultID string) (schema.DeleteResponse, error)` (비영구 기본/세션 전용 컨텍스트 제거 시 `ErrInvalidInput` 반환)
    - `Resolve(ctx context.Context, vaultID string) (VaultRuntime, error)` (빈 `vaultID`면 기본 Vault 반환)
    - `SubscribeVaultUpdates() (<-chan schema.SSEEvent, func())`
    - `Start(ctx context.Context)` / `Close()` (백그라운드 요약 폴링 및 모든 열린 `SQLiteStore`·`EventBroker` 정리)
- **`api.go`**:
  - `RouterConfig`에 `Vaults VaultManager` 추가 (단일 테스트에서 `Vaults == nil`이면 기존 단일 `Threads`/`Sessions`/`Files`/`Events`로 폴백해 기존 핸들러 단위 테스트 100% 하위 호환).
- **`contract_check_test.go`**:
  - 컴파일 타임 락 추가:
    - `_ contract.NewVaultRepoFunc = storage.NewVaultRepo`
    - `_ contract.NewVaultManagerFunc = service.NewVaultManager`
  - AST 화이트리스트 추가:
    - `allowedExports["storage"]["NewVaultRepo"] = true`
    - `allowedExports["service"]["NewVaultManager"] = true`

#### 3) HTTP / SSE 라우팅 및 런타임 수명주기 (`internal/adapters/web/internal/`)
- **신규 `vault_handler.go` (완전한 Vault CRUD API)**:

| 동작 | Endpoint | 요청 / 응답 | 오류 및 동작 규칙 |
| :--- | :--- | :--- | :--- |
| **List** | `GET /api/vaults` | `200 OK` · `VaultListResponse` | 등록 + 활성 세션 + 기본 Vault 병합 (`pinned` 우선 → 최근순) |
| **Create** | `POST /api/vaults` | `RegisterVaultRequest` → `201 Created`(신규) / `200 OK`(기존 멱등 갱신) · `VaultSummary` | 경로 미존재·비-디렉토리·시스템 루트(`/`)면 `400 Bad Request` |
| **Read** | `GET /api/vaults/{id}` | `200 OK` · `VaultSummary` | 미존재 `id`면 `404 Not Found` |
| **Update** | `PATCH /api/vaults/{id}` | `UpdateVaultRequest` → `200 OK` · `VaultSummary` | `name`/`pinned` 부분 수정(`path` 불변). `active_session` 전용 Vault 수정 시 레지스트리에 자동 등록 승격. 미존재 시 `404`, 빈 패치 시 `400` |
| **Delete** | `DELETE /api/vaults/{id}` | `200 OK` · `DeleteResponse` | 레지스트리에서만 제거(디스크 파일·`.guard/` 무수정). 레지스트리에 등록되지 않은 비영구 컨텍스트(`default`/`active_session` 전용)는 `400 Bad Request`, 미존재 시 `404` |

- **동시성·리소스 안전성 (`vault_manager.go`)**:
  - **Lazy DB Creation (디스크 무오염)**: 백그라운드 요약 폴러(`ListVaults`)는 `<vault>/.guard/state.db`가 디스크에 존재하는지 `os.Stat`으로 먼저 확인하며, 존재하지 않으면 `NewSQLiteStore`를 호출하지 않고 `pending_approval_count = 0`으로 집계한다.
  - **Double-Checked Locking**: `Resolve(ctx, vaultID)`는 `sync.Mutex`로 동일 `vaultID`에 대한 `VaultRuntime`(`SQLiteStore` + `EventBroker` 고루틴) 중복 초기화를 방지한다.
  - **런타임 안전 종료**: `UnregisterVault` 호출 시 또는 세션이 모두 종료된 미등록 `active_session` Vault 정리 시, 해당 `VaultRuntime`의 `brokerCancel()` 호출 → `<-brokerDone` 대기 → `closeStore()` 순으로 누수 없이 회수한다. `VaultManager.Close()`는 모든 활성 런타임에 동일 절차를 수행한다.
- **기존 핸들러의 Vault 해석 (`resolveVault(r)`)**:
  - `r.URL.Query().Get("vault")` 또는 `r.Header.Get("X-Guard-Vault")`에서 `vaultID` 추출 → `VaultManager.Resolve(r.Context(), vaultID)`로 해당 Vault의 `ThreadService` / `SessionService` / `FileService` / `EventBroker`에 위임.
  - 잘못된/미등록 `vaultID` 전달 시 `404 Not Found` 반환.
- **SSE 멀티플렉싱 (`event_handler.go`)**:
  - `GET /api/events?vault=<id>` 연결 시:
    1. 해당 `VaultRuntime.Events().Subscribe()` 구독 (선택된 Vault의 `snapshot`, `handoffs_updated`, `approval_required`, `sessions_updated`, `system_log`)
    2. 동시에 `VaultManager.SubscribeVaultUpdates()` 구독 (전체 Vault 요약 변경 시 `vaults_updated` 이벤트 전달)
    3. 두 채널을 `select`로 병합해 단일 `EventSource` 연결로 스트리밍 → **브라우저 SSE 연결 수 1개 유지**

#### 4) `cmd/guard-web/main.go`
- **유효 Guard 워크스페이스 탐색**: `-workspace` 미지정 시 `os.Getwd()`를 그대로 고정하지 않고 `cmd/guard`와 동일한 규칙으로 상위 `.guard/` · `.agents/` · `guard-policy.yaml` 존재 여부를 탐색한다. 유효 Guard 프로젝트가 아닌 경로(예: `$HOME`)에서 기동된 경우 `PersistDefaultVault: false`로 전달해 `workspaces.json`에 영구 등록하거나 `.guard/state.db`를 자동 생성하지 않는다.
- **레거시 큐 이관 금지 (중요)**: `CoordinatorFactory` 내부에서는 `cmd/guard/handoff.go`와 달리 **`~/.guard/handoff/queue.json` 자동 마이그레이션을 절대 호출하지 않는다** (신규/빈 Vault 오픈 시 레거시 티켓 복제 사고 방지).

### 4.5 Web Frontend Vault Switcher UX (`web/src/`)

#### 1) 계약 (`web/src/contract/`)
- `schema.ts`: `SSE_EVENT_TYPES`에 `'vaults_updated'` 추가(`SSEEventType` 동기화), `VaultSource`, `VaultSummary`, `VaultListResponse`, `RegisterVaultRequest`, `UpdateVaultRequest` 추가.
- `api.ts`:
  - `ApiClient`에 `listVaults()`, `getVault(id)`, `registerVault(req)`, `updateVault(id, req)`, `unregisterVault(id)` 추가.
  - `EventStreamHandlers`에 `onVaultsUpdated?: (data: VaultListResponse) => void` 추가.
- `store.ts`:
  - `VaultStoreContract` 추가 (`vaults`, `activeVaultId`, `defaultVaultId`, `otherVaultsPendingCount`, `fetchVaults`, `selectVault`, `registerVault`, `updateVault`, `unregisterVault`, `applyVaultsSnapshot`).
  - `EventSyncContract`에 **`restart(): void`** 메서드 추가.
- `components.ts`: `AppShellProps`/`Emits`에 Vault 스위처 상태 전달 및 `VaultSwitcherProps`/`AddVaultModalProps` 정의.

#### 2) API / SSE 클라이언트 (`web/src/api/`)
- `httpClient.ts`: `patch<T>(path, body)` 메서드 추가 및 `HttpClientOptions`에 `getVaultId?: () => string | null` 추가. `/api/vaults`와 `/api/approve-presets`를 제외한 `/api/*` 요청에 자동으로 `?vault=<id>`(또는 `&vault=<id>`) 쿼리 파라미터 부착.
- `sseClient.ts`: `EventStreamOptions`에 `getVaultId?: () => string | null` 추가 및 `vaults_updated` 이벤트 리스너 추가. `openConnection()` 시 현재 `activeVaultId`로 `/api/events?vault=<id>` 연결.
- `main.ts` 지연 평가 바인딩: `createGuardApi` / `createEventStreamClient`가 `createPinia()` 이전에 생성되므로, `getVaultId` 콜백이 요청/연결 시점에 `useVaultStore(pinia).activeVaultId`를 동적으로 읽도록 구성한다.

#### 3) 상태 관리 (`web/src/stores/useVaultStore.ts` 신규 + `useEventSync.ts` + `App.vue`)
- `useVaultStore`:
  - `vaults: Ref<VaultSummary[]>`, `activeVaultId: Ref<string | null>`, `defaultVaultId: Ref<string | null>`
  - `otherVaultsPendingCount`: 현재 선택되지 않은 타 Vault들의 `pending_approval_count` 합계
  - `fetchVaults()`: `GET /api/vaults` 호출, `localStorage`의 마지막 선택 Vault가 목록에 있으면 복원, 없으면 `default_vault_id` 선택.
  - `selectVault(id)`:
    1. `activeVaultId` 갱신 + `localStorage` 저장.
    2. `App.vue` 로컬 UI 상태(열려 있는 `approveOpen`/`rejectOpen`/`deleteConfirmOpen` 모달, `activeView` 상세 뷰 → 목록 뷰 복귀), `fileStore.close()`, `threadStore`/`sessionStore` 선택값 및 `threadStore.modeFilter` 초기화.
    3. `eventSync.restart()` 호출 + 새 Vault 데이터 일괄 재조회.
  - `registerVault(req)` / `updateVault(id, req)` / `unregisterVault(id)`:
    - 현재 보고 있는 Vault를 `unregisterVault`할 때는 **삭제 전 즉시 `defaultVaultId`로 먼저 `selectVault` 전환**하여 삭제된 `?vault=<id>`로 SSE `404` 재연결 루프에 빠지지 않게 한다.
  - `applyVaultsSnapshot(data)`: `vaults` 요약 목록 갱신(상단 `+N` 승인 대기 배지 실시간 반영).
- `useEventSync`: `onVaultsUpdated` 수신 시 `vaultStore.applyVaultsSnapshot(data)` 호출 + `restart()`(`stop()` 후 `start()`) 구현.
- `App.vue` `onMounted` 부트스트랩 순서: 반드시 **`await vaultStore.fetchVaults()` 완료 후** `Promise.all([fetchOverview, fetchThreads, fetchApprovePresets, fetchSessions, fetchPolicies])` 및 `eventSync.start()`를 호출해 초기 이중 요청을 방지한다.

#### 4) UI 컴포넌트 (`web/src/components/layout/`, 디자인 토큰 100% 준수)
- **`VaultSwitcher.vue` (신규)**:
  - `AppShell.vue` 상단 바의 기존 정적 `overview.workspace_root` 배지를 대체.
  - 버튼 표시: 폴더 아이콘 + 현재 Vault 표시명 + (타 Vault에 승인 대기가 있으면 `status-wait` 배지로 `+N` 표시) + `ChevronDown`.
  - 드롭다운 패널:
    - 각 Vault 행: 핀 아이콘(고정 토글) · 이름(인라인 별칭 편집) · 전체 경로(말줄임 + `title` 툴팁) · `활성 세션 N` · `승인 대기 N` · `DENY N` 배지 · (등록 항목일 경우) 목록 제거 버튼.
    - 하단 액션: `+ 프로젝트(Vault) 추가` 버튼 → `AddVaultModal.vue` 오픈.
- **`AddVaultModal.vue` (신규)**:
  - 프로젝트 경로(`path`, placeholder에 `~/work/my-project` 안내) 및 표시 이름(`name`, 선택) 입력 폼, 백엔드 검증 오류(존재하지 않는 경로·시스템 루트 등) 인라인 표시.
- 모든 스타일은 `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰만 사용(`make contract-check-frontend` 0 위반).

---

## 5. 단계별 작업 계획 (Roadmap & Milestones, `guard-policy.yaml` 모드 경계 준수)

### Stage 1: 계약 동결 및 OKF 정본 선반영 (PLAN 전용 — 완료)
- [x] **Vault 모델·계약 (`PLAN`)**: `internal/hub/vault/model.go`, `internal/hub/vault/contract.go` (`VaultRecord`, `VaultPatch`, `VaultRegistry`, `ErrInvalidVaultPath`)
- [x] **Backend 웹 계약 (`PLAN`)**: `internal/adapters/web/contract/{schema/vault.go, schema/event.go, storage.go, service.go, server.go, api.go}` + `internal/adapters/web/contract_check_test.go` (`NewVaultRepoFunc`·`NewVaultManagerFunc` 락 + 화이트리스트)
- [x] **Frontend 계약 (`PLAN`)**: `web/src/contract/{schema.ts, api.ts, store.ts, components.ts}`
- [x] **OKF 번들 갱신 (`PLAN`)**: `doc/okf/{architecture.md, routing-map.md, contracts-and-design.md, log.md}`에 신규 Vault/세션 격리 파일 및 계약 목록 반영

### Stage 2: Hub · CLI · TUI · Web Backend 구현 (DEV — Go — 완료)
- [x] **Session Hub 격리 (`DEV`)**: `internal/hub/session/{workspace.go, manager.go, gc.go}` (`NormalizeWorkspace`, `SameWorkspace`, `ListByWorkspace`, `CleanAndListByWorkspace`, `CleanStaleSessionsByWorkspace`, `DeleteByWorkspace`, `.inbox`/`.inbox.lock` 정리)
- [x] **Vault 레지스트리 구현 (`DEV`)**: `internal/hub/vault/registry.go` (`VaultID`, `~/.guard/workspaces.json` CRUD, `~/` 확장 및 시스템 루트 차단)
- [x] **Handoff / Launcher 격리 보완 (`DEV`)**: `internal/hub/handoff/coordinator.go`(`Approve` 워크스페이스 검증 + `reconcileWorkspaceScopes`), `internal/adapters/launcher/launcher.go`(`CleanStaleSessionsByWorkspace`)
- [x] **Web Storage 격리 (`DEV`)**: `internal/adapters/web/internal/storage/{session_repo.go, vault_repo.go}` (`NewSessionRepo(mgr, workspaceRoot)`, `Get`/`ResetViolations` 404 격리, `NewVaultRepo` + 에러 매핑)
- [x] **VaultManager & Runtime Pool (`DEV`)**: `internal/adapters/web/internal/service/vault_manager.go` (`depguard` 준수 순수 계약 기반 + DCL `VaultRuntime` 풀 + `HasHandoffStore` Lazy DB + 안전 종료 + 요약 폴러 `vaults_updated` SSE)
- [x] **Web API & Server 와이어링 (`DEV`)**: `internal/adapters/web/internal/api/{vault_handler.go, router.go, thread_handler.go, session_handler.go, file_handler.go, event_handler.go}`, `internal/adapters/web/server.go` (`OpenVaultRepos` 조립), `cmd/guard-web/main.go` (유효 Guard 루트 탐색 + 레거시 `queue.json` 이관 금지)
- [x] **TUI 격리 (`DEV`)**: `internal/adapters/tui/control_tower.go` (`CleanAndListByWorkspace`)
- [x] **CLI 격리 & i18n (`DEV`)**: `cmd/guard/main.go` (`guard status [--all-workspaces]`, `guard clean [--all] [--all-workspaces]`), `internal/i18n/locales/{ko,en}.json`

### Stage 3: Web Frontend Vault Switcher 구현 (DEV — Vue/TS — 완료)
- [x] **API/SSE 클라이언트**: `web/src/api/{httpClient.ts, guardApi.ts, sseClient.ts}` (`patch`, `?vault=<id>` 주입, `vaults` CRUD API, `vaults_updated` SSE)
- [x] **Pinia 스토어**: `web/src/stores/{useVaultStore.ts, useEventSync.ts, registry.ts}` (`restart()`, 활성 Vault 삭제 폴백, 요약 배지 갱신)
- [x] **UI 컴포넌트**: `web/src/components/layout/{VaultSwitcher.vue, AddVaultModal.vue, AppShell.vue}`, `web/src/App.vue`, `web/src/main.ts`

### Stage 4: 테스트 작성 및 검증 (TEST — 완료)
- [x] `internal/hub/session/` 단위 테스트: `~/`·symlink 정규화, `ListByWorkspace`, `CleanAndListByWorkspace`(타 프로젝트 세션·`*.sock` 보존), `DeleteByWorkspace`(타 프로젝트 세션·소켓 보존 및 대상 `.inbox`/`.inbox.lock` 정리)
- [x] `internal/hub/vault/` 단위 테스트: `VaultID` 결정성, `Register`/`Get`/`Update`/`Unregister`/멱등성/시스템 루트 및 비-디렉토리 에러
- [x] `internal/hub/handoff/` 테스트: `Approve` 타 워크스페이스 `To.SessionID` 차단 및 `reconcileWorkspaceScopes` 격리
- [x] `internal/adapters/web/` 통합 테스트 (`-race`):
  - 단일 `guard-web` 서버에서 프로젝트 A·B 동시 등록/자동 감지, `GET /api/vaults` 배지 집계, 미초기화 Vault `.guard/state.db` 무생성
  - `?vault=A` vs `?vault=B`의 스레드·세션·정책·파일 완전 격리 및 동시 `Resolve` 레이스 없음
  - `?vault=A`로 프로젝트 B 세션 ID 조회/리셋 시 HTTP 404 차단
  - `GET/POST /api/vaults`, `GET/PATCH/DELETE /api/vaults/{id}` 전체 CRUD 동작(`201`/`200`/`400`/`404`) 및 런타임/서버 종료 시 열린 SQLite 스토어 클린업
  - `GET /api/events?vault=A`에서 `vaults_updated` 이벤트 수신 검증
- [x] `internal/adapters/tui/` & `cmd/guard/` 테스트: TUI 격리, `guard status [--all-workspaces]`, `guard clean --all` 타 프로젝트 보호
- [x] `web/` Vitest 단위 테스트: `useVaultStore` 전환/폴백, `VaultSwitcher` 배지·별칭 렌더링, `httpClient` `?vault=` 부착

### Stage 5: 최종 리뷰 및 품질 게이트 (REVIEW — 완료)
- [x] `make gate-fast` 통과
- [x] `make review-web` 통과 (`go vet` + `lint-web` + `contract-check-web` + `go test -race` + `contract-check-frontend`)
- [x] `make test-frontend` 및 `make build-web-full` 통과
- [x] `go test -race ./internal/hub/session/... ./internal/hub/vault/... ./internal/hub/handoff/... ./internal/adapters/tui/... ./cmd/guard/...` 통과

---

## 6. 완료 기준 (Acceptance Criteria)

- [x] **단일 `guard-web`(포트 1개)**으로 프로젝트 A·B를 동시에 관제할 수 있으며, 실행 중인 세션의 프로젝트가 Vault 스위처에 자동 감지된다.
- [x] Vault 스위처에서 프로젝트 A ↔ B 전환 시 핸드오프·세션·정책·Git Diff·참조 파일이 즉시 전환되며 타 프로젝트 데이터가 혼입되지 않는다.
- [x] 프로젝트 A를 보고 있을 때 프로젝트 B에 승인 대기 핸드오프가 발생하면 Vault 스위처 배지(`+N`)에 실시간 반영된다.
- [x] 사용자가 `+ Vault 추가`(`~/` 홈 경로 확장 지원, 시스템 루트 `/` 차단)로 임의의 프로젝트 디렉토리를 등록·수정(별칭/고정)·제거할 수 있으며, 제거 시 디스크 파일은 건드리지 않는다.
- [x] 비-Guard 디렉토리(`$HOME` 등) 기동 및 미초기화 Vault 요약 폴링 시 빈 `.guard/state.db`를 디스크에 자동 생성하지 않으며, 레거시 `~/.guard/handoff/queue.json` 이관을 수행하지 않는다.
- [x] 프로젝트 A에서 `guard clean --all` 실행 시 프로젝트 B의 활성 세션 JSON 및 PTY 소켓(`*.sock`)이 삭제되지 않는다.
- [x] `guard status`·`guard top`은 기본 현재 워크스페이스만 표시하며, `guard status --all-workspaces`·`guard clean [--all] --all-workspaces`로 전역 관리가 가능하다.
- [x] `make gate-fast`, `make review-web`, `make test-frontend`, `make build-web-full` 모두 결함 0건으로 통과한다.
