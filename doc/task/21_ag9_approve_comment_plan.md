# [AG-9] 핸드오프 승인(approve) 시 사용자 코멘트 추가 기능 설계 문서

- **Jira 티켓**: `AG-9` — `[Guard / Guard Web] 핸드오프 승인(approve) 시 사용자 코멘트 추가 기능`
- **작성일**: 2026-12-11
- **작성 모드**: `PLAN`
- **상태**: 설계 확정 대기 (구현 전 검토)

---

## 1. 배경 및 목표

### 1.1 문제 현황
현재 Guard의 핸드오프 프로토콜(v3 Fire-and-Forget 3-state)은 반려(`reject`) 시 사유(`RejectReason`)를 입력·저장·전달할 수 있으나, **승인(`approve`) 시에는 운영자 코멘트를 남길 수 있는 경로가 없다.**

- **Domain / Hub (`internal/hub/handoff/`)**: `Coordinator.Approve(ctx, id, actor)`에 코멘트 파라미터가 없고, `HandoffItem`에도 승인 코멘트 필드가 없다. `StatusTransition.Note`에는 `"approved and sent"` 고정 문자열만 기록된다.
- **CLI (`cmd/guard/handoff.go`)**: `guard handoff approve <id>`가 플래그 없이 위치 인자 1개만 받는다.
- **Web Backend (`internal/adapters/web/`)**: `POST /api/messages/{id}/approve`가 요청 본문을 파싱하지 않으며 `ThreadService.ApproveMessage(ctx, id)` 역시 코멘트를 받지 않는다.
- **Web Frontend (`web/src/`)**: `MessageCard.vue`의 `승인` 버튼 클릭 시 요청 본문 없이 즉시 `POST /api/messages/:id/approve`를 호출한다.

### 1.2 목표 (Goals)
1. 운영자(Human-in-the-loop)가 핸드오프 승인 시 **선택적 코멘트(조건부 승인 내용, 추가 지시사항, 우선순위 안내 등)**를 CLI와 Web UI 모두에서 입력할 수 있게 한다.
2. 입력된 승인 코멘트가 **SQLite 정본(`handoff_tickets`) → 감사 이력(`handoff_transitions`) → 공유 보드(`.guard/board/`) → 수신 세션 인박스(`GUARD_HANDOFF_ENVELOPE`) → PTY Wakeup 프롬프트 → Web UI 메시지 카드**까지 누락 없이 일관되게 전파되도록 한다.
3. 반복 사용하는 승인 지시사항을 **핸드오프 경로/대상별(`from_mode` → `to_mode`, `* → to_mode`, `* → *`) 프리셋**으로 로컬 영구 저장(`~/.guard/approve-presets.json`)하여, `ApproveModal`에서 원클릭으로 선택·조합할 수 있게 한다.
4. 기존 **원클릭 즉시 승인 UX**와 **본문 없는 `POST /api/messages/{id}/approve` 호출**의 하위 호환성을 100% 유지한다.

### 1.3 제외 범위 (Out of Scope)
- 자동 승인(`auto-approve`) 규칙에 정적 코멘트 템플릿을 설정하는 기능
- 승인 완료 후 코멘트를 사후 수정/삭제하는 기능 (불변 감사 기록 원칙 유지)
- TUI(`guard top`) 내 멀티라인 코멘트 입력 모달 (본 티켓은 Core/CLI/Web 대상; TUI는 기존 단축키 빈 코멘트 승인으로 호환 유지)

---

## 2. End-to-End 데이터 흐름

```mermaid
sequenceDiagram
    actor Human as 운영자 (CLI / Web UI)
    participant Adapter as CLI / Web API (thread_handler)
    participant Service as Web ThreadService / HandoffRepo
    participant Coord as handoff.Coordinator
    participant Store as SQLite Store (state.db)
    participant Deliver as Board / Inbox / PTY Wakeup

    Human->>Adapter: 승인 요청 (id, comment?)
    Adapter->>Service: ApproveMessage(ctx, id, {comment})
    Service->>Coord: Approve(ctx, id, comment, actor)
    Coord->>Coord: TrimSpace & 길이 검증 (최대 2000자)
    Coord->>Store: Transition(pending_approval -> sent)<br/>item.ApproveComment = comment<br/>transition.Note 기록
    Store-->>Coord: updated HandoffItem
    opt comment != ""
        Coord->>Deliver: BoardWriter.Append(APPROVED + comment)
    end
    Coord->>Deliver: deliverToInbox (Envelope에 승인 코멘트 섹션 포함)
    Coord->>Deliver: pushWakeupPrompt (단일 라인 요약에 코멘트 포함)
    Coord-->>Service: ApproveResult (updated Item 포함)
    Service-->>Adapter: ApproveMessageResponse
    Adapter-->>Human: 승인 완료 응답 및 UI 배너 렌더링
```

---

## 3. 계층별 상세 설계 및 계약 (Contract-First)

> **PLAN 소유 계약 파일**: 아래 명시된 `model.go`, `contract.go`, `internal/adapters/web/contract/**`, `web/src/contract/**`는 PLAN 단계에서 먼저 동결(Freeze)한 뒤 DEV에 핸드오프한다.

### 3.1 Handoff 도메인 및 저장소 (`internal/hub/handoff/`)

#### 1) 도메인 모델 (`internal/hub/handoff/model.go`)
`HandoffItem`에 `ApproveComment` 필드를 추가한다(`RejectReason`과 대칭).

```go
type HandoffItem struct {
    // ... 기존 필드 ...
    Resolution     *HandoffResolution `json:"resolution,omitempty"`
    ApproveComment string             `json:"approve_comment,omitempty"`
    RejectReason   string             `json:"reject_reason,omitempty"`
    History        []StatusTransition `json:"history,omitempty"`
    // ...
}
```

- **검증 규칙**:
  - 선택 필드(빈 문자열 허용).
  - `strings.TrimSpace` 적용 후 길이가 **2,000자(rune 기준)**를 초과하면 `ErrInvalidItem` 반환.

#### 2) 코디네이터 계약 (`internal/hub/handoff/contract.go`)
`Reject(ctx, id, reason, actor)`와 시그니처 일관성을 맞추기 위해 `Coordinator.Approve`에 `comment` 인자를 추가한다.

```go
type Coordinator interface {
    Send(ctx context.Context, req SendRequest) (HandoffItem, error)
    Approve(ctx context.Context, id, comment, actor string) (ApproveResult, error)
    Reject(ctx context.Context, id, reason, actor string) (HandoffItem, error)
    // ...
}
```

- **영향 호출부 (컴파일 타임 체크)**:
  - `internal/hub/handoff/coordinator.go` (`Send` 내부 auto-approve 시 `""` 전달)
  - `cmd/guard/handoff.go` (`runHandoffApprove`)
  - `internal/adapters/tui/control_tower.go` (기존 승인 호출부에 `""` 전달)
  - `internal/adapters/web/internal/storage/handoff_repo.go` (`Approve`)

#### 3) SQLite 스키마 및 무중단 마이그레이션 (`internal/hub/handoff/sqlite_store.go`)
- 신규 DB: `handoff_tickets` DDL에 `approve_comment TEXT` 컬럼 추가.
- 기존 DB 호환 마이그레이션: `NewSQLiteStore` 초기화 시 `PRAGMA table_info(handoff_tickets)`로 `approve_comment` 컬럼 존재 여부를 확인하고, 없으면 `ALTER TABLE handoff_tickets ADD COLUMN approve_comment TEXT;`를 멱등(idempotent) 실행한다.
- `ticketSelectColumns`, `insertTicketTx`, `updateTicketTx`, `scanTicket`에 `approve_comment` 컬럼을 반영한다.

#### 4) 코디네이터 동작 (`internal/hub/handoff/coordinator.go`)
1. `comment = strings.TrimSpace(comment)` 정규화 및 최대 길이(2,000 rune) 검증.
2. `StatusTransition.Note` 포맷:
   - 코멘트 없음: 기존과 동일 (`"approved and sent"` 또는 `"approved and sent to <sid>"`)
   - 코멘트 있음: `"approved and sent to <sid> — <comment>"` (또는 targetSessionID 미지정 시 `"approved and sent — <comment>"`)
3. `store.Transition`의 `mutate` 콜백에서 `cur.ApproveComment = comment` 저장.
4. **공유 보드 기록 (`BoardWriter`)**:
   - `comment != ""`인 경우에만 `c.board.Append(BoardEntry{ Ticket: *updated, EventLabel: "APPROVED", Note: "", Timestamp: now })`를 호출해 공유 보드 타임라인에도 운영자의 승인 지시를 남긴다.
   - `board.default.md.tmpl`은 `Note`와 `ApproveComment`를 각각 출력하므로, 중복 출력(`승인 코멘트` + `메모`)을 방지하기 위해 `BoardEntry.Note`는 비워 두고 `updated.ApproveComment`만 1회 출력되도록 한다. (코멘트 없는 일반 승인 시 보드 노이즈를 늘리지 않음)
5. `deliverToInbox`와 `pushWakeupPrompt`에 `ApproveComment`가 채워진 `*updated`를 전달한다.

#### 5) 템플릿 렌더링 (`internal/hub/handoff/templates/`, `template_renderer.go`)
기존 `EnvelopeTemplateData`, `WakeupTemplateData`, `BoardTemplateData`는 모두 `Item HandoffItem`을 포함하므로 추가 필드 없이 `.Item.ApproveComment`로 바로 접근 가능하다.

전달 채널별 소비자(AI vs 사람)를 분리하여 **Inbox Envelope와 PTY Wakeup은 100% AI 인지·지시 준수율에 최적화된 4-Zone + XML 구조**로 설계하고, 공유 보드(`board.default.md.tmpl`)는 `guard-web` BoardViewer 열람용 마크다운 리스트 형식을 유지한다.

- **`envelope.default.md.tmpl`** (인박스 전달 — AI 전용 4-Zone 구조, 전문 포함):
  1. **Zone 1 (Header)**: 티켓 제목, 요약 및 구조화 메타 라인(`Thread`, `Scope-Lock`, `Operator-Directive`)
  2. **Zone 2 (Operator Directive)**: 발신 에이전트 원문(Body)보다 **최상단**에 순수 XML 태그(`<operator_directive>`)로 배치하여 권한 계층과 구조적 경계를 명확히 분리
  3. **Zone 3 (Body)**: 발신 에이전트 원문(`DetailLines`, `Resolution`, `References`, `Targets`, `Payload`) 불변 보존
  4. **Zone 4 (Tail)**: 다음 액션 명령어 안내

  ```gotemplate
  {{- if ne .ToLabel "UNKNOWN" -}}
  ### 🎫 [Ticket: {{ .Item.ID }}] {{ upper (printf "%s" .Item.Type) }} | {{ .FromLabel }} → {{ .ToLabel }}
  {{- else -}}
  ### 🎫 [Ticket: {{ .Item.ID }}] {{ upper (printf "%s" .Item.Type) }} | from {{ .FromLabel }}
  {{- end }}
  - **Meta**: `thread={{ .RootID }}` | `scope_lock={{ if .ScopeLocked }}active{{ else }}none{{ end }}` | `operator_directive={{ if trim .Item.ApproveComment }}present{{ else }}none{{ end }}`

  **요약**: {{ trim .Item.Summary }}
  {{- if trim .Item.ApproveComment }}

  <operator_directive priority="high" actor="human">
  {{ escapeDirectiveBody (trim .Item.ApproveComment) }}
  (아래 발신 에이전트 원문과 충돌할 경우 본 운영자 지시를 최우선으로 적용하십시오.)
  </operator_directive>
  {{- end }}
  ```
  *(이후 기존 Zone 3: 구조화 상세 / 완료 결과 / 참조 문서 / 작업 대상 / Payload, Zone 4: 다음 액션 유지)*

- **`wakeup.default.md.tmpl` + 내장 모드 전환 프리셋 5종 + 폴백 빌더** (PTY 표준 입력 푸시 — 단일 라인 안전 요약):
  ```gotemplate
  [GUARD HANDOFF {{ .Item.ID }} | Thread: {{ .RootID }}] {{ .FromLabel }} -> {{ .ToLabel }}: {{ trim .Item.Summary }}.{{ if trim .Item.ApproveComment }} [OPERATOR DIRECTIVE: "{{ truncate (sanitizeDirectiveInline .Item.ApproveComment) 200 }}"]{{ end }} `guard handoff show {{ .Item.ID }}`와 인박스를 확인하고 즉시 작업을 진행하세요.
  ```
  - **적용 대상 누락 방지**: `template_renderer.go`가 `wakeup.<from>_to_<to>.md.tmpl`을 `wakeup.default.md.tmpl`보다 우선 선택하므로, 아래 모든 경로에 동일 `[OPERATOR DIRECTIVE: "..."]` 블록을 반영한다:
    1. `internal/hub/handoff/templates/wakeup.default.md.tmpl`
    2. `internal/hub/handoff/templates/presets/wakeup.{plan_to_dev,dev_to_review,dev_to_test,review_to_dev,test_to_dev}.md.tmpl` (5종 전부)
    3. `internal/hub/handoff/pusher.go`의 폴백 `buildWakeupPrompt`
  - **경계 보호 및 인젝션 방지 헬퍼 (`template_renderer.go` FuncMap)**:
    - `escapeDirectiveBody(s string) string`: 코멘트 본문 내 `</operator_directive>`(대소문자 무시) → `&lt;/operator_directive&gt;`, `GUARD_HANDOFF_ENVELOPE:` → `[GUARD_HANDOFF_ENVELOPE]:`로 치환하여 Envelope XML/마커 경계 탈출을 차단.
    - `sanitizeDirectiveInline(s string) string`: 개행·제어문자 공백 정규화 및 큰따옴표(`"`) → 작은따옴표(`'`) 치환.
    - `truncate(s string, maxRunes int) string`: UTF-8 rune 안전 말줄임(200자 초과 시 `…`).
    - 기존 `sanitizeTerminalPrompt`가 최종 출력의 개행(`\r`, `\n`) 및 제어문자를 재차 제거하므로 터미널 명령 인젝션을 이중 차단한다.
- **`board.default.md.tmpl`** (공유 보드 — `guard-web` BoardViewer 열람용):
  `RejectReason` 블록 바로 위에 추가한다:
  ```gotemplate
  {{- if trim .Item.ApproveComment }}
  - **승인 코멘트**: {{ trim .Item.ApproveComment }}
  {{- end }}
  ```
- **`dummyHandoffItem()` (`template_renderer.go`)**:
  `Validate()` 검증 시 코멘트 분기가 실행되도록 샘플 `ApproveComment` 값을 채운다.

---

### 3.2 CLI (`cmd/guard/handoff.go`)

#### 1) `guard handoff approve`
`runHandoffReject`와 동일한 `flag.NewFlagSet` + `reorderPositionalFirst` 패턴을 적용한다.

- **사용법**:
  ```bash
  guard handoff approve <id> [-m "<comment>" | --comment "<comment>"]
  ```
- `<id> -m "코멘트"`와 `-m "코멘트" <id>` 두 순서 모두 지원한다.
- 코멘트가 전달된 경우 성공 출력에 요약 표시(예: `[Comment attached]`).

#### 2) `guard handoff show <id>`
`it.ApproveComment != ""`인 경우 출력에 다음 라인을 추가한다:
```text
Approve: <it.ApproveComment>
```
(`--json` 출력은 `HandoffItem` 직렬화로 자동 포함)

---

### 3.3 Web 백엔드 계약 및 구현 (`internal/adapters/web/`)

#### 1) 스키마 계약 (`internal/adapters/web/contract/schema/thread.go`)
- `Message` 구조체에 필드 추가:
  ```go
  ApproveComment string `json:"approve_comment,omitempty"`
  ```
- `ApproveMessageRequest` 추가:
  ```go
  // ApproveMessageRequest is the optional payload for POST /api/messages/{id}/approve.
  type ApproveMessageRequest struct {
      Comment string `json:"comment,omitempty"`
  }

  // Validate checks optional comment constraints on ApproveMessageRequest.
  func (r ApproveMessageRequest) Validate() error {
      if len([]rune(strings.TrimSpace(r.Comment))) > 2000 {
          return errors.New("comment must be at most 2000 characters")
      }
      return nil
  }
  ```
- **경로/대상별 승인 코멘트 프리셋 스키마** (`internal/adapters/web/contract/schema/preset.go`):
  ```go
  // ApprovePreset represents a reusable operator approve comment scoped by handoff route.
  // FromMode and ToMode accept lowercase safe mode identifiers or "*" (wildcard).
  type ApprovePreset struct {
      ID        string    `json:"id"`
      FromMode  string    `json:"from_mode"` // e.g. "plan" | "*"
      ToMode    string    `json:"to_mode"`   // e.g. "dev" | "review" | "test" | "*"
      Comment   string    `json:"comment"`
      UpdatedAt time.Time `json:"updated_at"`
  }

  // ApprovePresetFile is the on-disk JSON envelope serialized directly by storage.presetRepo
  // (reused from contract/schema to satisfy TestWebInternalContractSurface no-shadow-DTO rule).
  type ApprovePresetFile struct {
      Version int             `json:"version"`
      Presets []ApprovePreset `json:"presets"`
  }

  type ApprovePresetListResponse struct {
      Presets []ApprovePreset `json:"presets"`
  }

  type SaveApprovePresetRequest struct {
      FromMode string `json:"from_mode,omitempty"` // default "*"
      ToMode   string `json:"to_mode,omitempty"`   // default "*"
      Comment  string `json:"comment"`
  }
  ```
  - `SaveApprovePresetRequest.Validate()`:
    - `Comment`: 트림 후 1~2,000 rune 필수.
    - `FromMode` / `ToMode`: 빈 문자열은 `"*"`로 정규화. `"*"` 외의 값은 소문자 안전 모드 식별자(`^[a-z0-9][a-z0-9_-]{0,31}$`)만 허용(공백·슬래시·제어문자 차단).

#### 2) 서비스·저장소·서버·계약 락 (`contract/{storage,service,server,api}.go`, `contract_check_test.go`)
기존 `ThreadService` 시그니처와 `NewThreadServiceFunc`의 불필요한 변경을 피하고 SRP를 유지하기 위해 프리셋은 **`PresetRepo` + `PresetService`로 독립 분리**한다.

- `contract/storage.go`:
  - `HandoffRepo.Approve(ctx context.Context, id, comment, actor string) (schema.ApproveMessageResponse, error)`
  - `PresetRepo` 인터페이스 (`List(ctx)`, `Save(ctx, req)`, `Delete(ctx, id)`) + `NewPresetRepoFunc func(filePath string) PresetRepo`
- `contract/service.go`:
  - `ThreadService.ApproveMessage(ctx context.Context, id string, req schema.ApproveMessageRequest) (schema.ApproveMessageResponse, error)`
  - `PresetService` 인터페이스 (`ListPresets(ctx)`, `SavePreset(ctx, req)`, `DeletePreset(ctx, id)`) + `NewPresetServiceFunc func(presets PresetRepo) PresetService`
- `contract/server.go`:
  - `ServerConfig.ApprovePresetsPath string` (선택 필드): 미지정 시 `web/server.go`에서 `os.UserHomeDir()` 기반 `filepath.Join(home, ".guard", "approve-presets.json")`을 기본값으로 설정한다(하드코딩 경로 리터럴 금지; 테스트에서는 `t.TempDir()` 경로 주입).
- `contract/api.go`:
  - `RouterConfig.Presets PresetService` 필드 추가.
- `internal/adapters/web/contract_check_test.go` (PLAN 소유):
  - `allowedExports`에 `NewPresetRepo`, `NewPresetService` 등록 및 컴파일 타임 생성자 락(`var _ contract.NewPresetRepoFunc = storage.NewPresetRepo`, `var _ contract.NewPresetServiceFunc = service.NewPresetService`) 추가.
  - `web/internal/storage/preset_repo.go`는 `json:` 태그가 붙은 자체 구조체(Shadow DTO)를 선언하지 않고 `schema.ApprovePresetFile`을 직접 사용한다.

#### 3) 프리셋 저장소 동작 규약 (`internal/adapters/web/internal/storage/preset_repo.go`)
- **Silent Fallback 금지**:
  - `errors.Is(err, os.ErrNotExist)`인 경우에만 non-nil 빈 슬라이스(`[]schema.ApprovePreset{}` → JSON `[]`)를 반환한다.
  - 파일이 존재하는데 JSON 파싱 오류나 권한/I/O 오류가 발생하면 **빈 배열로 무시하거나 다음 저장 시 기존 파일을 덮어쓰지 말고 즉시 에러(`HTTP 500`)를 반환**한다.
- **원자적 쓰기 & 권한 (`EXDEV` 방지)**:
  - `sync.Mutex`로 동시 접근 직렬화.
  - 대상 디렉토리(`filepath.Dir(filePath)`)를 `0o700`으로 생성하고, **동일 디렉토리**에 `os.CreateTemp(dir, ".approve-presets-*.tmp")` 생성 → `Chmod(0o600)` → 쓰기 → `Sync()` → `Close()` → `os.Rename(tmpPath, filePath)` 수행(실패 시 tmp 파일 정리).
- **중복 및 용량 정책**:
  - 동일한 `(from_mode, to_mode, trimmed comment)` 저장 시 새 항목을 만들지 않고 기존 항목의 `updated_at`만 갱신.
  - 최대 50개 보관(초과 시 `updated_at`이 가장 오래된 항목부터 정리).
- **REST API 엔드포인트 (`internal/api/router.go`, `internal/api/preset_handler.go`)**:
  - `GET /api/approve-presets` — 전체 프리셋 목록 조회 (`updated_at` 내림차순, 빈 경우 `{"presets":[]}`)
  - `POST /api/approve-presets` — 프리셋 저장/갱신 (`200 OK` / `201 Created`, 검증 실패 시 `400 INVALID_INPUT`)
  - `DELETE /api/approve-presets/{id}` — 개별 프리셋 삭제 (`200 OK`, 없는 ID는 `404 NOT_FOUND`)

#### 3) HTTP 핸들러 및 서비스 구현 (`internal/api/thread_handler.go`, `internal/service/thread_service.go`, `internal/storage/handoff_repo.go`)
- `thread_handler.go` (`handleApproveMessage`):
  - `decodeJSONBody(w, r, &req, true)` (`allowEmpty = true`)로 디코딩하여 **본문이 비어 있거나 `Content-Type`이 없는 기존 클라이언트 요청도 100% 하위 호환**되도록 처리한다.
  - 잘못된 JSON 문법은 기존과 동일하게 `HTTP 400 (INVALID_INPUT)` 반환.
- `thread_service.go` (`ApproveMessage`):
  - `req.Validate()` 실패 시 `fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)` 반환.
  - `handoffs.Approve(ctx, id, strings.TrimSpace(req.Comment), "human")` 호출.
- `handoff_repo.go`:
  - `toSchemaMessage` 매핑에 `ApproveComment: it.ApproveComment` 추가.
  - `Approve`에서 `r.coord.Approve(ctx, id, comment, actor)` 호출.

---

### 3.4 Web 프론트엔드 계약 및 UX (`web/src/`)

#### 1) 프론트엔드 계약 (`web/src/contract/`)
- **`schema.ts`**:
  - `Message`에 `approve_comment?: string;` 추가
  - `export interface ApproveMessageRequest { comment?: string; }` 추가
  - `ApprovePreset`, `ApprovePresetListResponse`, `SaveApprovePresetRequest` 타입 추가 (`schema/*.go`와 1:1 미러링)
- **`api.ts`**:
  - `approveMessage(id: string, req?: ApproveMessageRequest): Promise<ApproveMessageResponse>;`
  - `listApprovePresets(): Promise<ApprovePresetListResponse>;`
  - `saveApprovePreset(req: SaveApprovePresetRequest): Promise<ApprovePreset>;`
  - `deleteApprovePreset(id: string): Promise<DeleteResponse>;`
- **`store.ts`**:
  - `approveMessage(id: string, req?: ApproveMessageRequest): Promise<ApproveMessageResponse>;`
  - 프리셋 상태·액션 (`approvePresets: ApprovePreset[]`, `fetchApprovePresets()`, `saveApprovePreset(req)`, `deleteApprovePreset(id)`)
- **`components.ts`**:
  - `ThreadDetailPaneEmits`:
    - `approve: [id: string];` (기존 원클릭 즉시 승인 유지)
    - `approveWithComment: [message: Message];` (코멘트 승인 모달 오픈)
  - `ApproveModalProps` / `ApproveModalEmits` 계약 추가 (Stage 1에서 동결):
    - `ApproveModalProps`: `open: boolean`, `targetMessage: Message | null`, `sessions: SessionView[]`, `presets: ApprovePreset[]`, `submitting: boolean`, `submitError?: string | null`
    - `ApproveModalEmits`: `close: []`, `submitApprove: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest]`, `deletePreset: [id: string]`

#### 2) API 클라이언트 및 스토어 (`web/src/api/guardApi.ts`, `web/src/stores/useThreadStore.ts`)
- `guardApi.approveMessage(id, req)`: `req?.comment?.trim()`이 있을 때 `{ comment }` JSON body 전송(없으면 빈 body 또는 `{}` 전송).
- `guardApi.listApprovePresets` / `saveApprovePreset` / `deleteApprovePreset`: `/api/approve-presets` 연동.
- `useThreadStore.approveMessage(id, req)`: `api.approveMessage(id, req)` 호출 후 기존과 동일하게 스레드 상세·목록·개요 갱신.

#### 3) UI/UX 설계 (`MessageCard.vue`, `ApproveModal.vue`, `ThreadDetailPane.vue`, `App.vue`)
기존 **원클릭 즉시 승인 속도**를 해치지 않으면서 코멘트 입력 및 경로별 프리셋 재사용 동선을 명확히 분리한다.

1. **액션 버튼 배치 (`MessageCard.vue` footer)**:
   - `[승인]` (`variant="approve"`): 클릭 시 즉시 승인 (기존 동작 유지)
   - `[코멘트 승인]` (`variant="ghost"`, 아이콘 `MessageSquarePlus` — `ActionButton.vue` 허용 variant `'primary' | 'approve' | 'danger' | 'ghost'` 준수): 클릭 시 `ApproveModal` 오픈
   - `[반려]` (`variant="danger"`): 기존 `RejectModal` 오픈
2. **코멘트 입력 및 경로별 프리셋 모달 (`web/src/components/thread/ApproveModal.vue`)**:
   - 기존 `ModalDialog.vue`와 `RejectModal.vue`의 레이아웃·디자인 토큰을 그대로 따름.
   - **`--to <sessionId>` 티켓의 `to.mode` 역해석**:
     - `guard handoff send --to <sessionId>`로 발송된 `pending_approval` 메시지는 `to.mode`가 `""`이고 `to.session_id`만 존재한다.
     - `ApproveModal.vue`는 전달받은 `sessions` 목록에서 `targetMessage.to.session_id`의 활성 세션 `mode`를 역해석해 매칭 및 `현재 경로` 스코프 기본값에 사용한다(세션을 찾지 못하면 `"*"` 폴백).
   - **상단 — 경로별 저장된 프리셋 목록**:
     - 해석된 `fromMode` → `toMode`를 기준으로 자동 매칭·우선 정렬하여 표시:
       1. **정확한 경로 일치** (`from_mode == msg.from.mode && to_mode == msg.to.mode`, 예: `PLAN → DEV`)
       2. **수신 대상 일치** (`from_mode == "*" && to_mode == msg.to.mode`, 예: `* → DEV`)
       3. **전체 공통** (`from_mode == "*" && to_mode == "*"`, 예: `ALL`)
     - 필요 시 `전체 프리셋 보기` 토글로 다른 경로의 프리셋도 열람 가능.
     - 프리셋 클릭 시: 입력창이 비어 있으면 즉시 채우고, 이미 텍스트가 있으면 줄바꿈(`\n`) 후 이어 붙여 여러 지시를 조합 가능. 각 항목 우측 `×` 버튼으로 개별 삭제.
   - **중앙 — 코멘트 입력 `<textarea>`**:
     - 선택 입력(`placeholder="다음 에이전트에게 전달할 추가 지시사항이나 조건부 승인 내용을 입력하세요 (선택)"`, 글자 수 카운터 `N / 2000`).
     - 빈 상태로 `[승인 확정]`을 눌러도 일반 승인으로 정상 동작(강제 입력 아님).
   - **하단 — 프리셋 저장 옵션**:
     - `[✓] 이 코멘트를 프리셋으로 저장` 체크박스(기본 해제) + 스코프 선택기(기본값: 현재 메시지 경로 `PLAN → DEV`, 선택지: `현재 경로 (FROM → TO)` / `수신 대상 (* → TO)` / `공통 (* → *)`).
     - 체크 상태에서 `[승인 확정]` 시 `saveApprovePreset` 호출 후 승인 실행.
3. **승인 코멘트 표시 배너 (`MessageCard.vue`)**:
   - `v-if="message.approve_comment"`일 때 `reject_reason` 배너 바로 위(또는 동일 위치)에 표시:
     ```html
     <div
       v-if="message.approve_comment"
       class="rounded-control border border-status-active-border bg-status-active-bg px-3 py-2 text-meta text-status-active"
     >
       <span class="font-semibold">승인 코멘트:</span>
       <span class="whitespace-pre-wrap break-words">{{ message.approve_comment }}</span>
     </div>
     ```
   - `web/src/styles/tokens.css`의 시맨틱 토큰만 사용(원시 색상, 인라인 스타일, `<style>` 블록 금지).

---

## 4. 단계별 실행 및 핸드오프 계획

| 단계 | 담당 모드 | 산출물 / 대상 파일 | 완료 기준 |
| :--- | :--- | :--- | :--- |
| **Stage 1 (계약 동결)** | `PLAN` | `internal/hub/handoff/model.go`<br>`internal/hub/handoff/contract.go`<br>`internal/adapters/web/contract/schema/{thread,preset}.go`<br>`internal/adapters/web/contract/{service,storage,server,api}.go`<br>`internal/adapters/web/contract_check_test.go`<br>`web/src/contract/{schema,api,store,components}.ts` | 계약 타입·시그니처·생성자 락 확정 및 DEV 핸드오프 |
| **Stage 2 (구현)** | `DEV` | `internal/hub/handoff/{sqlite_store,coordinator,template_renderer,pusher}.go`<br>`internal/hub/handoff/templates/*.md.tmpl`<br>`internal/hub/handoff/templates/presets/wakeup.*.md.tmpl` (5종)<br>`cmd/guard/handoff.go`, `internal/adapters/tui/control_tower.go`<br>`internal/adapters/web/server.go`<br>`internal/adapters/web/internal/{api/{router,thread_handler,preset_handler},service/{thread_service,preset_service},storage/{handoff_repo,preset_repo}}.go`<br>`web/src/{api/guardApi,stores/useThreadStore,App.vue}`<br>`web/src/components/thread/{MessageCard,ThreadDetailPane,ApproveModal}.vue` | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend` 통과 |
| **Stage 3 (코드 리뷰)** | `REVIEW` | 변경된 Go/Vue 프로덕션 코드 전체 | `make review-web` 통과, 결함 0건 |
| **Stage 4 (테스트)** | `TEST` | `internal/hub/handoff/*_test.go`<br>`internal/adapters/web/**/*_test.go`<br>`cmd/guard/handoff_test.go`<br>`web/src/**/*.test.ts` | 백엔드/CLI/프론트엔드 단위·계약·마이그레이션 테스트 전부 통과 |

---

## 5. 핵심 테스트 시나리오 체크리스트

### 5.1 백엔드 & CLI (Go)
1. **SQLite 마이그레이션**: `approve_comment` 컬럼이 없는 구버전 DB를 `NewSQLiteStore`로 열었을 때 자동 `ALTER TABLE` 후 기존 레코드 조회 및 신규 코멘트 저장이 정상 동작한다.
2. **코멘트 포함 승인 전파**: `Coordinator.Approve(ctx, id, "테스트 커버리지 보완 후 회신", "human")` 실행 시:
   - `HandoffItem.ApproveComment` 저장
   - `StatusTransition.Note`에 코멘트 포함
   - 공유 보드에 `APPROVED` 엔트리 및 승인 코멘트 기록
   - 인박스 Envelope에 Header 메타 라인(`operator_directive=present`)과 Body 최상단 `<operator_directive priority="high" actor="human">...</operator_directive>` 블록 포함
   - PTY Wakeup 프롬프트에 `[OPERATOR DIRECTIVE: "..."]`가 단일 라인으로 sanitize되어 포함되며 200자 초과 시 말줄임 처리
3. **빈 코멘트 하위 호환**: 코멘트가 `""` 또는 공백 문자열일 때 기존 `Note` 포맷 유지, 보드 중복 append 없음, Envelope/Wakeup에 코멘트 블록 미노출.
4. **길이 초과 거부**: 2,001자 이상 코멘트 입력 시 `ErrInvalidItem` / HTTP `400 INVALID_INPUT` 반환.
5. **CLI 플래그**: `guard handoff approve <id> -m "메모"`, `guard handoff approve --comment "메모" <id>`, `guard handoff approve <id>` 모두 정상 동작하고 `guard handoff show <id>`에 코멘트가 출력된다.
6. **Web API 하위 호환**: 본문 없는 `POST /api/messages/{id}/approve`, `{}`, `{"comment":"지시"}` 모두 `200 OK`를 반환하고, 잘못된 JSON은 `400`을 반환한다.
7. **경로별 프리셋 저장소 및 API**: `GET/POST/DELETE /api/approve-presets`가 `ServerConfig.ApprovePresetsPath`(테스트 시 `t.TempDir()`)에 동일 디렉토리 atomic write(`0o600`)로 영구 저장되며, 파일 미존재 시 빈 배열 `[]`, 파일 손상(잘못된 JSON) 시 덮어쓰지 않고 `HTTP 500` 반환, 동일 `(from_mode, to_mode, comment)` 중복 저장 시 `updated_at`만 갱신, 잘못된 모드명/빈/2001자 초과 코멘트는 `400` 반환.
8. **경계 이스케이프 & 보드 중복 방지 & 프리셋 Wakeup 5종**: 코멘트에 `</operator_directive>`, `GUARD_HANDOFF_ENVELOPE:`, 큰따옴표(`"`)가 포함되어도 Envelope/Wakeup 경계가 깨지지 않고, 공유 보드에 `승인 코멘트`가 `메모`와 중복 출력되지 않으며, 5종 내장 `wakeup.<from>_to_<to>.md.tmpl` 및 `pusher.go` 폴백 모두 `[OPERATOR DIRECTIVE: "..."]`를 포함한다.

### 5.2 프론트엔드 (Vitest)
1. `MessageCard.vue`: `pending_approval` 상태에서 `승인`, `코멘트 승인`(`variant="ghost"`), `반려` 버튼이 렌더링되고, `승인` 클릭 시 즉시 `approve` emit, `코멘트 승인` 클릭 시 `approveWithComment` emit.
2. `MessageCard.vue`: `message.approve_comment`가 있으면 승인 코멘트 배너가 표시되고, 없으면 미표시.
3. `ApproveModal.vue`: 코멘트 입력 후 제출 시 trimmed 문자열 전달, 빈 값 제출 시 `undefined` 전달, 2,000자 초과 시 클라이언트 검증 에러 표시.
4. `ApproveModal.vue` 프리셋 매칭·세션 모드 역해석·저장: `PLAN → DEV` 메시지 및 `--to <sessionId>` (`to.mode=""`) 메시지 오픈 시 활성 `sessions`에서 `to.mode`를 역해석해 `FROM → TO` > `* → TO` > `* → *` 순으로 우선 표시하고, 클릭 시 입력창 삽입/이어붙이기 및 `프리셋으로 저장` 체크 시 선택한 스코프로 `saveApprovePreset` 호출 검증.
5. `App.vue` / `useThreadStore`: 코멘트 포함 승인 시 `api.approveMessage(id, { comment })`가 호출되고 스레드 상세에 반영된다.
