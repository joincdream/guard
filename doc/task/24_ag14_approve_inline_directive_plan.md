# [AG-14] 핸드오프 승인 시 경로별 기본 지시어 인라인 프리필 및 1클릭 승인 UX 개선 계획

- **Jira 티켓**: `AG-14` — `[Guard Web] 핸드오프 승인 시 경로별 기본 지시어 인라인 프리필 및 1클릭 승인 UX 개선`
- **작성일**: 2026-12-16
- **작성 모드**: `PLAN`
- **상태**: 완료 (`DEV` → `TEST` → `REVIEW` `FINAL APPROVED`, 결함 0건)

---

## 1. 배경 및 목표

### 1.1 문제 현황
현재 `guard-web`의 핸드오프 승인 UX([MessageCard.vue](../../web/src/components/thread/MessageCard.vue), [ApproveModal.vue](../../web/src/components/thread/ApproveModal.vue))는 다음 구조적 불편을 가지고 있다.

1. **프리셋을 저장해도 매번 3~4클릭 반복**: 기본 `[승인]` 버튼은 저장된 경로별 프리셋(`ApprovePreset`)을 무시하고 빈 코멘트로 승인한다. `PLAN → REVIEW`처럼 거의 바뀌지 않는 운영자 지시어를 전달하려면 매번 `[코멘트 승인]` → 모달 → 프리셋 선택 → `[승인 확정]`을 반복해야 한다.
2. **가시성 부재 및 버튼 중복**: `[승인]` / `[코멘트 승인]` / `[반려]` 3개 버튼이 역할을 나누고 있으며, 승인 대기 카드 자체에는 이 경로에 어떤 기본 지시어가 등록되어 있는지 보이지 않는다.

### 1.2 목표 (Goals)
1. **WYSIWYG 인라인 프리필**: 승인 대기(`pending_approval`) 메시지 카드가 출력될 때 해당 경로(`from → to` > `* → to` > `* → *`)의 기본 운영자 지시어(`auto_apply: true`)를 카드 하단에 미리 표시한다.
2. **1클릭 승인 통합**: `[코멘트 승인]` 버튼을 제거하고 **`[승인]` + `[반려]` 2버튼**으로 단순화한다. 카드에 지시어가 채워져 있으면 버튼에 `승인 (지시어 포함)`을 표시하고, 1클릭으로 보이는 지시어 그대로 승인한다.
3. **클릭 시 인라인 편집 & 1회성 제어**:
   - 지시어 본문 또는 `[편집]` 클릭 시 모달 없이 카드 내부에서 즉시 `textarea` 인라인 편집.
   - `[×]` 버튼으로 이번 승인 건만 지시어 제외 가능(저장된 경로 기본 프리셋은 유지).
   - 인라인 편집 시 `이 경로(<FROM> → <TO>) 기본 지시어로 저장` 체크박스로 경로 기본 프리셋 즉시 갱신.
   - 동일 경로에 여러 프리셋이 있을 때 `[변경 ▾]` 드롭다운으로 1클릭 전환 및 `프리셋 관리...` 진입 지원.
4. **기존 프리셋 하위 호환**: 기존 `version: 1` 프리셋 파일(`~/.guard/approve-presets.json`)에 저장된 경로별(`from → to`, `* → to`) 최신 프리셋은 자동으로 `auto_apply: true`로 정규화하여 업데이트 직후 즉시 인라인 프리필이 동작하게 한다.

### 1.3 제외 범위 (Out of Scope)
- CLI(`guard handoff approve`)에서 `~/.guard/approve-presets.json` 자동 주입 (CLI는 명시적 `-m` 인자 모델 유지)
- TUI(`guard top`) 인라인 편집 UI
- 반려(`reject`) 사유 프리셋 기능

---

## 2. UI/UX 상태 설계

### 2.1 승인 대기 카드 3가지 상태
1. **기본 프리셋 매칭됨 (읽기 모드 — 평소 90% 케이스)**
   - 헤더: `운영자 지시어 · <FROM> → <TO> 기본` 뱃지 + 우측 액션 `[변경 ▾]` (매칭 프리셋 ≥ 2개 또는 전체 프리셋 ≥ 1개일 때), `[편집]`, `[×]`(이번 건 제외)
   - 본문: 지시어 원문(`whitespace-pre-wrap break-words`), 클릭 시 바로 인라인 편집 모드 전환
   - 하단 버튼: `[✓ 승인 (지시어 포함)]` + `[✕ 반려]`
2. **인라인 편집 모드**
   - `textarea` (최대 2000자 카운터 + 유효성 검증 메시지)
   - 하단 옵션: `[ ] 이 경로(<FROM> → <TO>) 기본 지시어로 저장` 체크박스 + `[취소]` / `[적용]`
   - 편집 중에도 바로 `[✓ 승인]` 클릭 시 현재 입력 중인 텍스트(+ 체크 시 프리셋 저장)로 즉시 승인 가능
3. **매칭 프리셋 없음 / 사용자가 `[×]`로 비운 상태**
   - 슬림 1줄 플레이스홀더 버튼: `+ 운영자 지시어 추가 (클릭하여 입력 · 승인 시 함께 전달)`
   - 비운 직후 프리셋이 존재하면 우측에 `기본 복원` 미니 링크 노출
   - 하단 버튼: `[✓ 승인]` + `[✕ 반려]`

### 2.2 승인 완료 후 시각적 연속성
- 승인 대기 카드에서 운영자 지시어 영역이 위치하던 자리에, 승인 완료(`sent`) 후 기존 `message.approve_comment` 녹색 배너가 그대로 렌더링되어 상태 전이가 자연스럽게 연결된다.

---

## 3. 계층별 상세 설계 및 계약 (Contract-First)

> **PLAN 소유 계약 파일**: `internal/adapters/web/contract/schema/preset.go`, `web/src/contract/schema.ts`, `web/src/contract/components.ts`는 PLAN 단계에서 먼저 동결한 뒤 DEV에 핸드오프한다.

### 3.1 Web 백엔드 (`internal/adapters/web/`)

#### 1) 프리셋 스키마 계약 (`internal/adapters/web/contract/schema/preset.go` — PLAN 소유)
`ApprovePreset`과 `SaveApprovePresetRequest`에 `AutoApply` 필드를 추가한다.

```go
type ApprovePreset struct {
	ID        string    `json:"id"`
	FromMode  string    `json:"from_mode"`
	ToMode    string    `json:"to_mode"`
	Comment   string    `json:"comment"`
	AutoApply bool      `json:"auto_apply"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SaveApprovePresetRequest struct {
	FromMode  string `json:"from_mode,omitempty"`
	ToMode    string `json:"to_mode,omitempty"`
	Comment   string `json:"comment"`
	AutoApply *bool  `json:"auto_apply,omitempty"` // nil defaults to true
}
```

#### 2) 프리셋 저장소 로직 (`internal/adapters/web/internal/storage/preset_repo.go` — DEV 구현)
- `approvePresetFileVersion = 2`로 상향.
- **v1 → v2 읽기 시 하위 호환 정규화 (`loadLocked`)**:
  - `file.Version < 2`인 기존 파일 로드 시, 전역(`* → *`)을 제외한 각 `(from_mode, to_mode)` 스코프별로 `AutoApply == true`인 항목이 없으면 가장 최신(`UpdatedAt` 내림차순 1순위) 항목에 `AutoApply = true`를 부여한다.
- **경로당 배타적 기본값 보장 (`Save`)**:
  - `autoApply := true; if req.AutoApply != nil { autoApply = *req.AutoApply }`
  - `autoApply == true`로 저장할 때, 동일한 `(fromMode, toMode)` 스코프를 가진 다른 프리셋의 `AutoApply`를 모두 `false`로 설정하여 **경로당 최대 1개의 기본 자동 적용 프리셋**만 유지한다.
  - 기존 동일 `(fromMode, toMode, comment)` 항목이 있으면 `AutoApply`와 `UpdatedAt`을 갱신한다.

---

### 3.2 Web 프론트엔드 (`web/src/`)

#### 1) 프론트엔드 계약 (`web/src/contract/` — PLAN 소유)
- **`web/src/contract/schema.ts`**:
  ```ts
  export interface ApprovePreset {
    id: string;
    from_mode: string;
    to_mode: string;
    comment: string;
    auto_apply: boolean;
    updated_at: string;
  }

  export interface SaveApprovePresetRequest {
    from_mode?: string;
    to_mode?: string;
    comment: string;
    auto_apply?: boolean;
  }
  ```
- **`web/src/contract/components.ts`**:
  - `ThreadDetailPaneProps`에 `sessions: SessionView[]`, `presets: ApprovePreset[]` 추가.
  - `ThreadDetailPaneEmits` 갱신:
    ```ts
    export interface ThreadDetailPaneEmits {
      back: [];
      navigate: [rootId: string];
      approve: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest];
      managePresets: [message: Message];
      reject: [message: Message];
      closeThread: [rootId: string];
      reopenThread: [rootId: string];
      deleteThread: [rootId: string];
      deleteMessage: [message: Message];
      openFile: [path: string];
      openSession: [sessionId: string];
    }
    ```
  - `ApproveModalEmits`에 기본값 토글 지원(또는 기존 `submitApprove` / `deletePreset` 유지 + `savePreset?: SaveApprovePresetRequest`로 기본값 지정 가능).

#### 2) 공용 프리셋 매칭 유틸 (`web/src/utils/presetMatcher.ts` — DEV 신규)
`ApproveModal.vue`에 내장되어 있던 매칭 로직을 순수 함수로 추출하여 `MessageCard.vue`와 `ApproveModal.vue`가 공유한다.
- `resolveMessageModes(message: Message, sessions: SessionView[]): { fromMode: string; toMode: string }`
- `presetMatchRank(preset: ApprovePreset, fromMode: string, toMode: string): number` (`0: exact`, `1: *->to`, `2: *->*`, `3: unmatched`)
- `findAutoApplyPreset(presets: ApprovePreset[], fromMode: string, toMode: string): ApprovePreset | null`
  - `auto_apply === true`인 프리셋 중 `rank < 3`인 최우선(가장 낮은 rank, 동률 시 최신 `updated_at`) 1건을 반환.
- `sortPresetsForRoute(presets: ApprovePreset[], fromMode: string, toMode: string): ApprovePreset[]`
- `formatPresetBadge(preset: ApprovePreset): string`

#### 3) 컴포넌트 구현 (`web/src/components/thread/` & `web/src/App.vue` — DEV 구현)
- **`MessageCard.vue`**:
  - Props: `message`, `actionPendingId`, `sessions?: SessionView[]`, `presets?: ApprovePreset[]`
  - Emits: `approve: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest]`, `managePresets: [message: Message]`, `reject`, `deleteMessage`, `openFile`
  - 상태 관리:
    - `draftComment`, `isEditing`, `isDirty` (사용자 편집/비우기 여부), `saveAsDefault`, `pickerOpen`, `validationError`
    - `watch([() => props.message.id, autoApplyPreset])`: 메시지 ID가 바뀌면 상태 리셋; 같은 메시지에서 `presets`가 비동기 로드될 때 `!isDirty`이면 `draftComment = autoApplyPreset?.comment ?? ''` 자동 동기화.
  - 하단 푸터: `[✓ 승인]` (지시어 비어있음) / `[✓ 승인 (지시어 포함)]` (지시어 있음) + `[✕ 반려]` 2버튼.
  - **디자인 토큰 준수**: `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰만 사용 (`#hex`, `rgb()`, `bg-slate-*`, 인라인 `style=`, `<style>` 금지).
- **`ThreadDetailPane.vue`**:
  - `sessions`, `presets`를 `MessageCard`로 전달하고 `@approve` / `@manage-presets`를 상위로 중계.
- **`ApproveModal.vue`**:
  - `managePresets` 진입 시 프리셋 조회·기본값(`auto_apply`) 지정 저장·삭제 및 필요 시 모달 승인을 지원하는 프리셋 관리 모달로 유지.
- **`App.vue`**:
  - `ThreadDetailPane`에 `:sessions="sessionStore.sessions"`, `:presets="threadStore.approvePresets"` 전달.
  - `@approve="(id, comment, savePreset) => handleSubmitApprove(id, comment, savePreset)"` 연결 (기존 `handleSubmitApprove` 재사용: `savePreset` 저장 시도 후 실패해도 승인은 정상 진행, `handleApprove` 호출).
  - `@manage-presets="openApproveModal"` 연결.

---

## 4. 불변식 및 엣지 케이스

| 항목 | 보장 규칙 |
| :--- | :--- |
| **경로당 기본값 단일성** | 동일 `(from_mode, to_mode)` 스코프에는 `auto_apply: true` 프리셋이 최대 1개만 존재한다. |
| **기존 프리셋 하위 호환** | `version: 1` JSON 파일 로드 시 경로 지정 프리셋(`* → *` 제외) 중 스코프별 최신 1건이 자동으로 `auto_apply: true`로 동작한다. |
| **사용자 편집 보호** | 사용자가 카드에서 지시어를 수정하거나 `[×]`로 비운 뒤 SSE 갱신으로 `presets`가 재조회되더라도 `isDirty` 상태이므로 사용자 입력을 덮어쓰지 않는다. |
| **최대 길이 검증** | 인라인 편집 입력도 백엔드와 동일하게 최대 2000자(`Array.from(trimmed).length <= 2000`)를 검증한다. |
| **프리셋 저장 실패 비차단** | `이 경로 기본 지시어로 저장` 체크 상태로 승인할 때 프리셋 저장 API가 실패해도 경고 토스트만 표시하고 핸드오프 승인은 정상 진행한다. |
| **디자인 토큰 계약** | 모든 Vue 컴포넌트는 `make contract-check-frontend`를 통과해야 한다. |

---

## 5. 실행 로드맵 (PLAN → DEV → TEST → REVIEW)

### Phase 1: PLAN (계약 동결)
- 수정 대상:
  - `internal/adapters/web/contract/schema/preset.go`
  - `web/src/contract/schema.ts`
  - `web/src/contract/components.ts`
- 완료 후 `DEV` 모드로 구현 핸드오프 발행.

### Phase 2: DEV (구현 및 정적 검증)
- 수정 대상:
  - `internal/adapters/web/internal/storage/preset_repo.go`
  - `web/src/utils/presetMatcher.ts` (신규)
  - `web/src/components/thread/MessageCard.vue`
  - `web/src/components/thread/ThreadDetailPane.vue`
  - `web/src/components/thread/ApproveModal.vue`
  - `web/src/App.vue`
- 검증: `make gate-fast`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend` 통과 후 `TEST` 핸드오프 발행.

### Phase 3: TEST (단위·통합·계약 테스트)
- **Go Backend (`preset_repo` / `api_contract_test.go`)**:
  1. `auto_apply` 기본값(`nil` → `true`) 및 동일 경로 배타적 단일 기본값 보장 검증
  2. `auto_apply: false` 명시 저장 시 기존 기본값 유지 검증
  3. `version: 1` 레거시 프리셋 파일 로드 시 경로별 최신 항목 `auto_apply: true` 자동 정규화 검증 (`* → *` 제외)
- **Frontend (`vitest`)**:
  1. `presetMatcher.ts` 단위 테스트: 우선순위(`exact` > `*->to` > `*->*`), `auto_apply: false` 제외 검증
  2. `MessageCard.vue` / `App.test.ts`:
     - 매칭 기본 프리셋 존재 시 카드에 지시어 자동 출력 + `[승인 (지시어 포함)]` 1클릭 시 해당 코멘트 전달 확인
     - `[×]` 클릭 시 1회성 비우기 후 `[승인]` 클릭 시 코멘트 없이 승인 확인
     - 인라인 편집 + `이 경로 기본 지시어로 저장` 체크 시 `saveApprovePreset` + `approveMessage` 동시 호출 확인
     - `[변경 ▾]` 드롭다운으로 동일 경로 다른 프리셋 교체 후 승인 확인
- 검증: `go test -race ./...`, `npm --prefix web test -- --run`, `make review-web`.

### Phase 4: REVIEW
- 최종 코드·계약·디자인 토큰 리뷰 및 `AG-14` 마감 보고.
