# [AG-2] 파일 기반 핸드오프·기상 프롬프트 템플릿 작업 계획서 사전 리뷰

- **리뷰 대상**: [`doc/task/19_ag2_handoff_prompt_template_plan.md`](../task/19_ag2_handoff_prompt_template_plan.md)
- **관련 티켓**: `hnd-20261207-162ef329` (`PLAN(4115c4be) -> REVIEW(01ff69e6)`)
- **선행 참조**: [`doc/15_handoff_template_customization_design.md`](../15_handoff_template_customization_design.md), [`doc/task/16_ag1_reactive_wakeup_plan.md`](../task/16_ag1_reactive_wakeup_plan.md)
- **판정**: **승인 (Approved — 재확인 완료, Stage 0 계약 확정 진행 가능)**

---

## 0. 재확인 결과 (`hnd-20261207-98d1eec2`, 2026-12-07)

1차 사전 리뷰에서 제기한 5건(Critical 1, Major 2, Minor 2)이 [`doc/task/19_ag2_handoff_prompt_template_plan.md`](../task/19_ag2_handoff_prompt_template_plan.md)에 모두 빠짐없이 반영되었음을 확인했습니다.

| 항목 | 심각도 | 반영 확인 |
| :--- | :---: | :--- |
| 1. `cmd/guard-web/main.go` `TemplateRenderer` 연동 및 `DefaultTemplateSearchDirs` 공용화 | Critical | ✅ 1.2, 3.2, FR-01, 5.2, Stage 0/1/2, AC 반영 |
| 2. `DefaultTemplateFiles()` vs `PresetTemplateFiles()` 임베드·계약 분리 | Major | ✅ FR-03, 5.2 불변식, Stage 0/1/2, AC 반영 |
| 3. `RenderWakeupPrompt` 입력 검증(`ErrInvalidItem`)·빈 출력·64KB 초과 내장 폴백 | Major | ✅ 3.4, FR-01, Stage 1/2, AC 반영 |
| 4. `EnvelopeTemplateData.RootID` 추가 및 v3 `{{ .RootID }}` 통일 | Minor | ✅ FR-03 ②, 5.1, Stage 0 반영 |
| 5. `Validate()` 접두사 분기·빈 결과·unknown prefix 검증 및 섹션 번호 정정 | Minor | ✅ FR-04, 3.1~3.4 / 5.1~5.4 반영 |

> **Stage 0 진행 참고 (Non-blocking Note)**: `contract.go`에 `TemplateRenderer` 신규 메서드 및 `PresetTemplateFiles` / `DefaultTemplateSearchDirs` 컴파일 타임 락을 추가한 직후에는 Stage 1 DEV 구현 전까지 컴파일이 실패할 수 있으므로, Stage 0 완료 후 DEV 위임 → Stage 1 구현 완료 시점에 `make gate-fast`를 통과시키는 순서로 진행하십시오.

---

## 1. 1차 리뷰 기록 (History)

Prompt-as-Code(파일 기반 템플릿 + AI/CLI 관리) 방향성, Wails 전환을 고려한 웹 편집 UI 배제 결정, `from_to_to > to_<mode> > <type> > default > embedded` 계층 해석 및 PTY 단일 라인 새니타이징·폴백 안전망 설계가 전반적으로 매우 깔끔하고 기존 아키텍처와 잘 맞습니다.

다만 실제 코드베이스(`cmd/guard-web/main.go`, `internal/hub/handoff/template_renderer.go`, `model.go`, `contract.go`)와 대조한 결과, **Stage 0 계약 확정 및 Stage 1 DEV 착수 전에 반드시 보완해야 할 1건의 Critical 누락과 2건의 Major 계약/경계 미정 사항**이 확인되었습니다.

---

## 2. 발견사항 (심각도순)

### [Critical] 1. `cmd/guard-web/main.go`의 `TemplateRenderer` 미연동 — UC-3 불충족 및 Stage 1 대상 파일 누락

- **근거**: `cmd/guard-web/main.go:139-149`의 `openCoordinator()`는 현재 `handoff.NewMarkdownBoardWriter(boardDir)`와 `handoff.NewCoordinator(...)`만 호출합니다. 반면 `cmd/guard/handoff.go:157-178`은 `resolveTemplateSearchDirs("")` → `NewTemplateRenderer` → `NewMarkdownBoardWriterWithRenderer` → `NewCoordinatorWithRenderer`를 구성합니다.
- **영향**: 이 상태에서는 UC-3(*"운영자가 `guard-web`에서 승인을 클릭한다 → `wakeup.dev_to_review.md.tmpl`을 선택해 렌더링하고 PTY 소켓으로 Push한다"*)가 동작하지 않고 항상 바이너리 내장 기본 템플릿만 사용됩니다.
- **계획서 불일치**: 1.2절(*"본 티켓의 모든 변경은 `internal/hub/handoff/`와 `cmd/guard/`에 집중"*)과 6절 Stage 1 대상 파일 목록에서 `cmd/guard-web/main.go`가 누락되어 있습니다.
- **권고 수정**:
  1. Stage 1 대상 파일 및 완료 기준(AC)에 `cmd/guard-web/main.go` 연동을 명시하십시오.
  2. `cmd/guard/handoff.go`와 `cmd/guard-web/main.go`에서 검색 디렉토리 해석 로직(`policy.TemplateDir` → `.agents/templates/handoff` → `~/.guard/templates/handoff`)이 중복되지 않도록, `internal/hub/handoff/`에 공용 순수 함수(예: `DefaultTemplateSearchDirs(workspaceRoot, policyTemplateDir, overrideDir string) []string`)를 Stage 0 계약으로 추가하는 것을 권장합니다.

---

### [Major] 2. `DefaultTemplateFiles()`와 `--presets` 프리셋 스캐폴딩 간 임베드·계약 경계 미정의

- **근거**: 현재 `internal/hub/handoff/template_renderer.go:16-48`의 `DefaultTemplateFiles()`는 `//go:embed templates/*.md.tmpl` 디렉토리의 **모든** `.md.tmpl` 파일을 반환합니다.
- **영향**:
  - FR-03 ③은 *"기본 `init`은 `default` 3종(`wakeup`, `envelope`, `board`)을 생성하고, `--presets` 지정 시 전환 프리셋 5종을 함께 생성한다"*고 규정합니다.
  - 프리셋 5종을 `internal/hub/handoff/templates/`에 그대로 추가하면 `DefaultTemplateFiles()`가 8종을 반환하게 되어, 기본 `init`, `guard doc --templates`의 "Built-in Default Templates" 출력, 기존 계약이 의도와 어긋납니다.
  - 계획서 5절(Go 계약 확장 명세)에는 프리셋 조회 계약 함수나 임베드 경로 분리 기준이 정의되어 있지 않습니다.
- **권고 수정**:
  - Stage 0 `contract.go`에 `PresetTemplateFiles() map[string]string` 시그니처 락을 추가하고, 임베드 경로를 `templates/*.md.tmpl`(default 3종 전용)과 `templates/presets/*.md.tmpl`(전환 프리셋 5종 전용)로 분리한다는 불변식을 5절에 명시하십시오.

---

### [Major] 3. `RenderWakeupPrompt` 입력 검증 및 64KB 초과·빈 출력 시 폴백 경계 구체화

- **근거**:
  - `RenderEnvelope`은 `ID`, `Type`, `Summary` 필수 필드 누락 시 `ErrInvalidItem`을 반환합니다(`template_renderer.go:90-99`).
  - `pusher.go:78-94`의 `marshalPromptPayload`는 최종 JSON 페이로드가 `pushMaxPayloadSize`(64KB)를 초과하면 `false`를 반환해 Push를 포기합니다.
- **모호 지점**:
  1. `RenderWakeupPrompt(item, scopeLocked)`가 `ID`/`Summary` 누락 시 `ErrInvalidItem`을 반환하는지 여부.
  2. 사용자 템플릿이 파싱·실행에는 성공했으나 `sanitizeTerminalPrompt` 적용 후 **빈 문자열(`""`)**이 되었을 때의 처리(계획서 2.4절대로 내장 `wakeup.default.md.tmpl` 폴백인지, `Validate()`에서는 오류로 잡는지).
  3. 사용자 템플릿이 실수로 `{{ .Item.Payload }}` 등을 포함해 **최종 JSON 페이로드가 64KB를 초과**한 경우: Push를 포기(`Pushed=false`)할지, 아니면 경고 로그를 남기고 내장 `wakeup.default.md.tmpl`로 폴백해 기상을 보장할지.
- **권고 수정**:
  - 2.4절 및 5절에 위 3가지 경계 동작을 명시하십시오. 특히 64KB 초과 시 내장 `wakeup.default.md.tmpl`로 폴백(및 stderr 경고)하면 대용량 `Payload`가 포함된 티켓에서도 에이전트 자동 기상이 깨지지 않습니다.

---

### [Minor] 4. `EnvelopeTemplateData.RootID` 일관성 및 기존 테스트 영향 확인

- **근거**:
  - `WakeupTemplateData`에는 `RootID`(빈 경우 `item.ID` 폴백)와 `FromMode`/`ToMode`가 추가되었으나, `EnvelopeTemplateData`(`model.go:261`)에는 `RootID`가 없습니다.
  - FR-03 ②에서 `envelope.default.md.tmpl`의 *"다음 액션"*을 `guard handoff send --thread <root-id>`로 현행화해야 합니다.
  - 참고로 현재 코드베이스의 테스트(`internal/hub/handoff/*_test.go`, `cmd/guard/*_test.go`)에는 v2 레거시 명령어(`guard handoff start`/`ask`/`reply`) 문자열 단언이 없음을 확인했으므로, `envelope.default.md.tmpl` 현행화 자체는 기존 테스트와 충돌하지 않습니다.
- **권고 수정**:
  - `EnvelopeTemplateData`에도 `RootID` 필드를 추가할지(권장: 템플릿 작성 시 `{{ .RootID }}`로 `WakeupTemplateData`와 문법 통일), 아니면 `{{ or .Item.RootID .Item.ID }}`를 사용할지 Stage 0에서 확정하십시오.

---

### [Minor] 5. `Validate()` 파일 분류·빈 결과 검사 기준 및 문서 번호 오타

- **근거**: 현재 `template_renderer.go:164-167`의 `Validate()`는 `strings.HasPrefix(name, "board.")` 외 모든 `.md.tmpl`을 `EnvelopeTemplateData` 더미로 실행합니다.
- **권고 수정**:
  1. `Validate()`가 `wakeup.` 접두사 파일은 `WakeupTemplateData` 더미로 실행하고, `sanitizeTerminalPrompt(buf.String()) == ""`이면 `TemplateIssue`를 반환하도록 명시하십시오.
  2. `wakeup.` / `envelope.` / `board.` 외의 알 수 없는 접두사 `.md.tmpl` 파일 처리 정책(무시 vs 경고/오류)을 1줄 명시해 DEV 구현 모호성을 제거하십시오.
  3. 계획서 내 하위 섹션 번호 오타 정리: 섹션 3 하위가 `2.1`~`2.4`로, 섹션 5 하위가 `4.1`~`4.4`로 밀려 있습니다.

---

## 3. 다음 액션 (PLAN)

1. 위 발견사항(특히 **#1 `cmd/guard-web/main.go` 연동**, **#2 `PresetTemplateFiles` 계약 분리**, **#3 `RenderWakeupPrompt` 폴백 경계**)을 `doc/task/19_ag2_handoff_prompt_template_plan.md`에 반영합니다.
2. Stage 0 계약 파일(`internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go`)을 확정하고 `make gate-fast` 통과 후 DEV에 Stage 1을 위임하십시오.
