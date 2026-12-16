# [AG-14] 핸드오프 승인 시 경로별 기본 지시어 인라인 프리필 및 1클릭 승인 UX 개선 계획

- **Jira 티켓**: `AG-14` — `[Guard Web] 핸드오프 승인 시 경로별 기본 지시어 인라인 프리필 및 1클릭 승인 UX 개선`
- **작성일**: 2026-12-16
- **작성 모드**: `PLAN`
- **1차 구현 상태**: 완료 (커밋 `49577c1` 반영, `AG-14` Jira 완료 처리)
- **v2 보완 상태**: **완료** (`PLAN` → `DEV` → `TEST` → `REVIEW` `FINAL APPROVED`, 결함 0건 · Frontend 114/114 PASS · `make review-web` / `make build-web-full` PASS)
- **리뷰 리포트**:
  - 기획·설계 리뷰: [`doc/review/ag14_approve_inline_directive_plan_review.md`](../review/ag14_approve_inline_directive_plan_review.md)
  - v2 최종 코드·테스트 리뷰: [`doc/review/ag14_v2_final_review.md`](../review/ag14_v2_final_review.md) (스레드 `hnd-20261216-f6595ee2`)

---

## 1. 배경 및 목표

### 1.1 문제 현황
기존 `guard-web`의 핸드오프 승인 UX([MessageCard.vue](../../web/src/components/thread/MessageCard.vue), [ApproveModal.vue](../../web/src/components/thread/ApproveModal.vue))는 다음 구조적 불편을 가지고 있었다.

1. **프리셋을 저장해도 매번 3~4클릭 반복**: 기본 `[승인]` 버튼은 저장된 경로별 프리셋(`ApprovePreset`)을 무시하고 빈 코멘트로 승인한다. `PLAN → REVIEW`처럼 거의 바뀌지 않는 운영자 지시어를 전달하려면 매번 `[코멘트 승인]` → 모달 → 프리셋 선택 → `[승인 확정]`을 반복해야 했다.
2. **가시성 부재 및 버튼 중복**: `[승인]` / `[코멘트 승인]` / `[반려]` 3개 버튼이 역할을 나누고 있으며, 승인 대기 카드 자체에는 이 경로에 어떤 기본 지시어가 등록되어 있는지 보이지 않았다.

### 1.2 목표 (Goals)
1. **WYSIWYG 인라인 프리필**: 승인 대기(`pending_approval`) 메시지 카드가 출력될 때 해당 경로(`from → to` > `* → to` > `* → *`)의 기본 운영자 지시어(`auto_apply: true`)를 카드 하단에 미리 표시한다.
2. **1클릭 승인 통합**: `[코멘트 승인]` 버튼을 제거하고 **`[승인]` + `[반려]` 2버튼**으로 단순화한다. 카드에 지시어가 채워져 있으면 버튼에 `승인 (지시어 포함)`을 표시하고, 1클릭으로 보이는 지시어 그대로 승인한다.
3. **클릭 시 인라인 편집 & 1회성 제어**:
   - 지시어 본문 또는 `[편집]` 클릭 시 모달 없이 카드 내부에서 즉시 `textarea` 인라인 편집.
   - `[×]` 버튼으로 이번 승인 건만 지시어 제외 가능(저장된 경로 기본 프리셋은 유지).
   - 인라인 편집 시 `승인 시 이 경로(<FROM> → <TO>) 기본 지시어로 함께 저장` 체크박스로 확정 경로의 기본 프리셋 갱신(미확정 `*` 경로는 방어).
   - `[변경 ▾]` / `[프리셋 ▾]` 드롭다운으로 섹션 구분(`현재 경로 매칭` / `다른 경로 프리셋`) 기반 1클릭 전환 및 `프리셋 관리...` 진입 지원.
4. **승인과 독립된 프리셋 관리 (v2 보완 — HIGH-1)**:
   - `프리셋 관리...` 모달에서 현재 티켓을 승인하지 않고도 **신규 프리셋 단독 저장**, **기존 프리셋의 기본값(`auto_apply`) 1클릭 지정/해제**, **프리셋 삭제**를 독립 수행할 수 있다.
5. **기존 프리셋 하위 호환**: 기존 `version: 1` 프리셋 파일(`~/.guard/approve-presets.json`)에 저장된 경로 지정(`from → to`, `* → to`) 최신 프리셋은 자동으로 `auto_apply: true`로 정규화하여 업데이트 직후 즉시 인라인 프리필이 동작하게 한다(`* → *`는 v1 일괄 오주입 방지를 위해 자동 승격 제외).

### 1.3 제외 범위 및 설계 경계 (Out of Scope & Boundaries)
- CLI(`guard handoff approve`)에서 `~/.guard/approve-presets.json` 자동 주입 (CLI는 명시적 `-m` 인자 모델 유지)
- TUI(`guard top`) 인라인 편집 UI
- 반려(`reject`) 사유 프리셋 기능
- **멀티 Vault(AG-7) 프리셋 저장 범위 (v2 명시 — MEDIUM-1)**:
  - `~/.guard/approve-presets.json`은 **사용자 전역 단일 파일**로 모든 Vault(프로젝트)에 공통 적용된다.
  - **트레이드오프**: 여러 프로젝트에서 공통 워크플로우(`PLAN → REVIEW`, `DEV → TEST`) 지시어를 재사용할 수 있는 반면, 특정 프로젝트 전용 지시어를 기본값으로 저장하면 다른 Vault의 승인 카드에도 자동 프리필될 수 있다.
  - **완화 방침**: (1) 인라인 편집 체크박스 안내 및 프리셋 관리 모달에 **`모든 프로젝트(Vault) 공통 적용`** 문구를 명시하고, (2) WYSIWYG 카드 미리보기로 승인 전 원문 확인을 보장한다.
  - Vault별 오버라이드 프리셋(`.guard/approve-presets.json` 또는 Vault 스코프 분리)은 본 범위에서 제외하며, 필요 시 별도 후속 티켓으로 설계한다.

---

## 2. UI/UX 상태 설계

### 2.1 승인 대기 카드 3가지 상태
1. **기본 프리셋 매칭됨 (읽기 모드 — 평소 90% 케이스)**
   - 헤더: `운영자 지시어` + 스코프 배지(`<FROM> → <TO> 기본` / `<FROM> → <TO>` / `직접 입력` / `<FROM> → <TO> 기본 저장 예정`) + 우측 액션 `[변경 ▾]`, `[편집]`, `[×]`(이번 건 제외)
   - 본문: 지시어 원문(`whitespace-pre-wrap break-words`), 클릭 시 바로 인라인 편집 모드 전환
   - 하단 버튼: `[✓ 승인 (지시어 포함)]` + `[✕ 반려]`
2. **인라인 편집 모드 (v2 보완 — HIGH-2)**
   - `textarea` (최대 2000자 카운터 + 유효성 검증 메시지)
   - 하단 옵션:
     - **확정 경로(`fromMode !== '*' && toMode !== '*'`)**: `[ ] 승인 시 이 경로(<FROM> → <TO>) 기본 지시어로 함께 저장 (모든 Vault 공통)` 체크박스 활성화.
       - **지연 저장 시점 명시**: `[적용]`은 현재 카드 초안에만 반영하며, 실제 프리셋 저장은 최종 `[승인]` 클릭 시 실행된다(티켓 반려·페이지 이탈 시 미저장). 승인 없이 즉시 저장하거나 와일드카드(`* → TO`, `* → *`) 스코프로 저장하려면 `프리셋 관리...`를 사용한다.
     - **미확정 경로(`fromMode === '*'` 또는 `toMode === '*'`)**: 체크박스를 비활성화(`disabled`)하고 `"발신·수신 모드가 확정된 경로에서만 인라인 기본 저장을 지원합니다. 와일드카드 프리셋은 '프리셋 관리...'에서 등록하세요."` 안내를 표시하여 의도치 않은 와일드카드 기본값 오염을 차단한다.
   - 액션 버튼: `[취소]` / `[적용]`
     - **`[취소]` 원자적 복원**: 편집 진입 시 `{ draftComment, selectedPresetId, saveAsDefault, isDirty }` 전체 스냅샷을 저장하고, `[취소]` 클릭 시 4개 상태를 모두 원복한다.
   - 편집 중에도 바로 `[✓ 승인]` 클릭 시 현재 입력 중인 텍스트(+ 체크 시 프리셋 저장)로 즉시 승인 가능.
3. **매칭 프리셋 없음 / 사용자가 `[×]`로 비운 상태 (v2 보완 — MEDIUM-2)**
   - 슬림 1줄 영역:
     - 좌측 플레이스홀더 버튼: `+ 운영자 지시어 추가 (클릭하여 입력 · 승인 시 함께 전달)`
     - 우측 액션:
       - 비운 직후 기본 프리셋이 존재하면 `[기본 복원]` 미니 버튼 노출
       - 저장된 프리셋이 1건 이상이면 `[프리셋 ▾]` 드롭다운 버튼 노출
       - **신규 사용자(프리셋 0건) 발견성 보장**: 저장된 프리셋이 0건인 경우에도 우측에 `[프리셋 관리]` 미니 버튼을 항상 노출하여, 초기 사용자가 경로별 기본 지시어 및 와일드카드 스코프 기능을 즉시 발견·등록할 수 있게 한다.
   - 하단 버튼: `[✓ 승인]` + `[✕ 반려]`

### 2.2 드롭다운 항목 표시 정책 (v2 명문화 — MEDIUM-2)
`[변경 ▾]` 및 `[프리셋 ▾]` 드롭다운 내부는 매칭 프리셋 유무와 무관하게 **일관된 2-섹션 구조**로 표시한다(기존의 매칭 유무에 따른 타 경로 숨김/노출 비대칭 제거):
1. **`현재 경로 매칭`** 섹션: `presetMatchRank(p, fromMode, toMode) < 3` 항목을 우선순위(`exact` → `* → to` → `* → *`) 및 최신순으로 노출.
2. **`다른 경로 프리셋`** 섹션: `presetMatchRank === 3` 항목이 1건 이상 존재할 때 구분선과 소제목 아래 최신순으로 노출(접근성 유지, 기본값 배지는 원래 스코프 기준으로 표시).
3. **하단 고정 액션**: `[⚙ 프리셋 관리...]` 버튼 항상 노출.

### 2.3 프리셋 관리 모달 UX (`ApproveModal.vue` v2 재설계 — HIGH-1)
`"프리셋 관리..."` 진입 시 모달 정체성을 **티켓 승인과 분리된 프리셋 관리 중심 모달**로 재정의한다.
- **모달 제목**: `승인 지시어 프리셋 관리` (상단 안내: *"저장된 프리셋은 모든 프로젝트(Vault)에 공통 적용됩니다."*)
- **저장된 프리셋 목록 영역**:
  - 각 프리셋 행에 `[스코프 배지]` + `[기본]` 뱃지(해당 시) + `[본문 요약]` + 우측 액션 **`[기본 지정]` / `[기본 해제]` 1클릭 토글** + `[삭제(×)]` 제공.
  - `[기본 지정]` / `[기본 해제]` 클릭 시 티켓 승인 없이 즉시 `savePreset` API를 호출하여 해당 프리셋의 `auto_apply`를 전환(`true` ↔ `false`)하고, 동일 `(from_mode, to_mode)` 스코프 내 단일 기본값 불변식을 유지한다.
  - 목록 행 본문 클릭 시 아래 편집 입력창으로 내용을 복사하여 수정/재저장 또는 즉시 승인에 활용 가능.
- **프리셋 추가 / 편집 영역**:
  - 스코프 선택: `현재 경로 (<FROM> → <TO>)` / `수신 대상 (* → <TO>)` / `공통 (* → *)` (미확정 경로에서 매칭 불가 스코프는 제외하고 `공통 (* → *)` 기본 선택)
  - 체크박스: `[v] 이 경로의 기본 지시어로 자동 프리필`
- **하단 푸터 CTA 분리 (단일 저장 CTA)**:
  - `[닫기]` (ghost)
  - `[프리셋만 저장]` (primary — 입력 텍스트가 있을 때 활성, 티켓을 승인하지 않고 프리셋만 즉시 저장 후 목록 갱신·모달 유지)
  - `[이 지시어로 승인]` (approve — `targetMessage`가 `pending_approval`일 때만 선택적 표시, 모달에서 곧바로 승인하고 싶은 경우 지원)

### 2.4 승인 완료 후 시각적 연속성
- 승인 대기 카드에서 운영자 지시어 영역이 위치하던 자리에, 승인 완료(`sent`) 후 기존 `message.approve_comment` 녹색 배너가 그대로 렌더링되어 상태 전이가 자연스럽게 연결된다.

---

## 3. 계층별 상세 설계 및 계약 (Contract-First)

> **PLAN 소유 계약 파일**: `internal/adapters/web/contract/schema/preset.go`, `web/src/contract/schema.ts`, `web/src/contract/components.ts`는 PLAN 단계에서 먼저 동결한 뒤 DEV에 핸드오프한다.

### 3.1 Web 백엔드 (`internal/adapters/web/`)

#### 1) 프리셋 스키마 계약 (`internal/adapters/web/contract/schema/preset.go` — 1차 구현 완료, v2 변경 없음)
`ApprovePreset`과 `SaveApprovePresetRequest`에 `AutoApply` 필드를 포함한다.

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

#### 2) 프리셋 저장소 로직 (`internal/adapters/web/internal/storage/preset_repo.go` — 1차 구현 완료, v2 근거 명문화)
- `approvePresetFileVersion = 2`.
- **v1 → v2 읽기 시 하위 호환 정규화 (`loadLocked` / `normalizeLegacyAutoApply`)** (MEDIUM-3 근거 명문화):
  - `file.Version < 2`인 기존 파일 로드 시, **메모리 상에서** 전역(`* → *`)을 제외한 각 `(from_mode, to_mode)` 스코프별로 `AutoApply == true`인 항목이 없으면 가장 최신(`UpdatedAt` 내림차순 1순위) 항목에 `AutoApply = true`를 부여한다.
  - **`* → *` 자동 승격 제외 근거**: v1에는 `auto_apply` 개념이 없어 사용자가 범용 참고 문구로 저장한 `* → *` 프리셋이 존재할 수 있다. 업그레이드 직후 전역(`* → *`) 프리셋이 모든 승인 카드에 일괄 주입되는 오주입 충격을 방지하기 위해 v1 자동 승격에서는 `* → *`를 제외한다. 반면 v2에서 사용자가 모달을 통해 `* → *` + `기본 지시어로 자동 프리필`을 명시적으로 선택 저장한 경우에는 의도된 전역 기본값(`rank 2`)으로 허용한다.
  - **디스크 영속화 시점**: `loadLocked`는 읽기 전용(side-effect 없음)이며, 이후 최초 `Save` 또는 `Delete` 시 `version: 2`로 디스크에 영속화된다. 사용자가 v1 자동 승격을 원치 않는 경우 프리셋 관리 모달의 `[기본 해제]`(HIGH-1)로 즉시 `auto_apply: false` 저장하여 해제할 수 있다.
- **경로당 배타적 기본값 보장 (`Save`)**:
  - `autoApply := true; if req.AutoApply != nil { autoApply = *req.AutoApply }`
  - `autoApply == true`로 저장할 때, 동일한 `(fromMode, toMode)` 스코프를 가진 다른 프리셋의 `AutoApply`를 모두 `false`로 설정하여 **경로당 최대 1개의 기본 자동 적용 프리셋**만 유지한다.
  - 기존 동일 `(fromMode, toMode, comment)` 항목이 있으면 `AutoApply`와 `UpdatedAt`을 갱신한다(따라서 프론트엔드의 `[기본 지정]` / `[기본 해제]` 1클릭 토글은 별도 백엔드 엔드포인트 추가 없이 기존 `POST /api/approve-presets`로 처리 가능).

---

### 3.2 Web 프론트엔드 (`web/src/`)

#### 1) 프론트엔드 계약 (`web/src/contract/` — PLAN 소유, v2 확장 필요)
- **`web/src/contract/schema.ts`** (1차 구현 완료, 변경 없음):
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
- **`web/src/contract/components.ts`** (v2 확장 대상 — HIGH-1):
  - `ThreadDetailPaneProps` / `ThreadDetailPaneEmits`는 1차 계약 유지.
  - **`ApproveModalProps` / `ApproveModalEmits` 확장**:
    ```ts
    export interface ApproveModalProps {
      open: boolean;
      targetMessage: Message | null;
      sessions: SessionView[];
      presets: ApprovePreset[];
      submitting: boolean;
      savingPreset?: boolean;
      submitError?: string | null;
    }

    export interface ApproveModalEmits {
      close: [];
      savePreset: [req: SaveApprovePresetRequest];
      submitApprove: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest];
      deletePreset: [id: string];
    }
    ```

#### 2) 공용 프리셋 매칭 유틸 (`web/src/utils/presetMatcher.ts` — 1차 구현 완료)
- `resolveMessageModes(message: Message, sessions: SessionView[]): { fromMode: string; toMode: string }`
- `presetMatchRank(preset: ApprovePreset, fromMode: string, toMode: string): number` (`0: exact`, `1: *->to`, `2: *->*`, `3: unmatched`)
- `findAutoApplyPreset(presets: ApprovePreset[], fromMode: string, toMode: string): ApprovePreset | null`
- `sortPresetsForRoute(presets: ApprovePreset[], fromMode: string, toMode: string): ApprovePreset[]`
- `formatPresetBadge(preset: ApprovePreset): string`
- `formatRouteLabel(fromMode: string, toMode: string): string`
- *(v2 추가 헬퍼)* `isConcreteRoute(fromMode: string, toMode: string): boolean` (`fromMode !== '*' && toMode !== '*'`)

#### 3) 컴포넌트 구현 (`web/src/components/thread/` & `web/src/App.vue` — v2 보완 대상)
- **`MessageCard.vue`**:
  - **HIGH-2 수정**:
    - `EditSnapshot` 구조체(`{ draftComment: string; selectedPresetId: string | null; saveAsDefault: boolean; isDirty: boolean }`)로 `startEditing()` 시 전체 스냅샷 저장, `cancelEditing()` 시 전체 상태 원자적 복원.
    - `isConcreteRoute`가 `false`인 미확정 경로(`*` 포함)에서는 인라인 기본 저장 체크박스 `disabled` 처리 및 와일드카드 저장 안내 문구 노출.
    - 체크박스 라벨을 `승인 시 이 경로(<FROM> → <TO>) 기본 지시어로 함께 저장 (모든 Vault 공통)`으로 명확화.
  - **MEDIUM-2 수정**:
    - 드롭다운을 `matchedPresets` (`현재 경로 매칭`) + `otherPresets` (`다른 경로 프리셋`) 2-섹션으로 일관되게 분리 표시.
    - 프리셋 0건 상태에서도 빈 상태 바 우측에 `[프리셋 관리]` 버튼 노출(`openPresetManager()`).
  - **디자인 토큰 준수**: `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰만 사용 (`#hex`, `rgb()`, `bg-slate-*`, 인라인 `style=`, `<style>` 금지).
- **`ApproveModal.vue`**:
  - **HIGH-1 / MEDIUM-1 수정**:
    - 제목을 `승인 지시어 프리셋 관리`로 변경하고 `모든 프로젝트(Vault) 공통 적용` 안내 배너/문구 추가.
    - 저장된 프리셋 목록 각 행에 `[기본 지정]` / `[기본 해제]` 버튼 추가 → `emit('savePreset', { from_mode, to_mode, comment, auto_apply: !preset.auto_apply })`.
    - 하단 푸터에 `[닫기]`, `[프리셋만 저장]` (`emit('savePreset', ...)`), `[이 지시어로 승인]` (선택적) 분리 제공.
- **`App.vue`**:
  - `ApproveModal`에 `:saving-preset="presetSaving"`, `@save-preset="handleSavePresetOnly"` 연결.
  - `handleSavePresetOnly(req)`: `threadStore.saveApprovePreset(req)` 호출 후 성공/실패 토스트 표시(모달 유지, 티켓 미승인).

---

## 4. 불변식 및 엣지 케이스

| 항목 | 보장 규칙 |
| :--- | :--- |
| **경로당 기본값 단일성** | 동일 `(from_mode, to_mode)` 스코프에는 `auto_apply: true` 프리셋이 최대 1개만 존재한다. |
| **승인-프리셋 관리 분리 (v2)** | 프리셋 추가·삭제 및 `auto_apply` 지정/해제는 티켓 승인과 완전히 독립적으로 수행할 수 있어야 한다. |
| **편집 취소 원자성 (v2)** | `cancelEditing()` 호출 시 `{ draftComment, selectedPresetId, saveAsDefault, isDirty }` 전체가 편집 진입 시점 스냅샷으로 원복되어, 취소된 기본값 저장 의도가 이후 승인에 누수되지 않는다. |
| **미확정 경로 저장 방어 (v2)** | `fromMode === '*'` 또는 `toMode === '*'`일 때 인라인 체크박스로 와일드카드 기본 프리셋이 의도치 않게 저장되지 않도록 차단한다. |
| **기존 프리셋 하위 호환** | `version: 1` JSON 로드 시 전역(`* → *`) 오주입을 막기 위해 경로 지정 프리셋(`from → to`, `* → to`)만 스코프별 최신 1건을 메모리에서 `auto_apply: true` 정규화하며, 최초 저장/삭제 시 `version: 2`로 영속화한다. 사용자는 `[기본 해제]`로 언제든 해제 가능하다. |
| **멀티 Vault 전역 공유 고지 (v2)** | `~/.guard/approve-presets.json` 전역 공유 사실을 인라인 편집 및 프리셋 관리 모달에 명시하여 프로젝트 간 지시어 오주입을 예방한다. |
| **사용자 편집 보호** | 사용자가 카드에서 지시어를 수정하거나 `[×]`로 비운 뒤 SSE 갱신으로 `presets`가 재조회되더라도 `isDirty` 상태이므로 사용자 입력을 덮어쓰지 않는다. |
| **최대 길이 검증** | 인라인 편집·프리셋 관리 모달 입력 모두 백엔드와 동일하게 최대 2000자(`Array.from(trimmed).length <= 2000`)를 검증한다. |
| **프리셋 저장 실패 비차단** | `승인 시 기본 지시어로 함께 저장` 체크 상태로 승인할 때 프리셋 저장 API가 실패해도 경고 토스트만 표시하고 핸드오프 승인은 정상 진행한다. |
| **디자인 토큰 계약** | 모든 Vue 컴포넌트는 `make contract-check-frontend`를 통과해야 한다. |

---

## 5. 실행 로드맵

### 5.1 1차 구현 완료 이력 (커밋 `49577c1` · 완료)
- **Phase 1 (PLAN)**: `preset.go`, `schema.ts`, `components.ts` 1차 계약 동결 완료.
- **Phase 2 (DEV)**: `preset_repo.go` (v2 스키마 및 배타적 기본값), `presetMatcher.ts`, `MessageCard.vue` 인라인 프리필/편집/2버튼 통합, `ThreadDetailPane.vue`, `ApproveModal.vue`, `App.vue` 구현 완료.
- **Phase 3 (TEST)**: Go 백엔드 단위/계약 테스트 + Vitest 프론트엔드 테스트 통과.
- **Phase 4 (REVIEW)**: 1차 코드·계약·디자인 토큰 리뷰 통과 및 `AG-14` 마감.

### 5.2 v2 후속 보완 완료 이력 (기획·설계 리뷰 `hnd-20261216-f75efe2b` · **완료**)

- **Phase 1 (PLAN — 완료)**:
  - `web/src/contract/components.ts`: `ApproveModalProps.savingPreset?`, `ApproveModalEmits.savePreset` 계약 동결 완료.
- **Phase 2 (DEV — 완료)**:
  - `web/src/utils/presetMatcher.ts`: `isConcreteRoute` 헬퍼 추가.
  - `web/src/components/thread/MessageCard.vue`: `EditSnapshot` 4필드 원자적 복원, 미확정(`*`) 경로 체크박스 비활성화·이중 방어, 지연 저장·전역 공유 라벨 명확화, 2-섹션 드롭다운 및 프리셋 0건 `[프리셋 관리]` 버튼 구현.
  - `web/src/components/thread/ApproveModal.vue`: 제목·전역 공유 안내 정리, 행별 `[기본 지정]`/`[기본 해제]` 토글, 하단 푸터 단일 `[프리셋만 저장]` CTA 구현 및 `DEF-AG14v2-01`(미확정 경로 스코프 선택 방어) 수정 완료.
  - `web/src/stores/useThreadStore.ts` & `web/src/App.vue`: `saveApprovePreset()` 로컬 동일 스코프 `auto_apply` 즉시 동기화 + `presetSaving`/`handleSavePresetOnly` 연결 완료.
- **Phase 3 (TEST — 완료)**:
  - `npm --prefix web test -- --run`: **14 files / 114 passed (0 failed)** (`presetMatcher.test.ts` 8, `stores.test.ts` 12, `ag14_inline_approve.test.ts` 32 포함, `DEF-AG14v2-01` 및 리뷰 테스트 보완 4건 검증 완료).
  - `make lint-frontend`, `make review-web`, `make build-web-full`: 전량 **PASS**.
- **Phase 4 (REVIEW — 완료)**:
  - 최종 코드·계약·디자인 토큰·테스트 품질 리뷰 **FINAL APPROVED (결함 0건)** — [`doc/review/ag14_v2_final_review.md`](../review/ag14_v2_final_review.md).
