# [AG-14 v2] Phase 4 최종 코드 · 테스트 품질 리뷰 리포트

- **Jira 티켓**: `AG-14` (v2 후속 UX 보완 트랙)
- **스레드 ID**: `hnd-20261216-f6595ee2`
- **대상 핸드오프**: `hnd-20261216-532688cf` (1차) → `hnd-20261216-6d29c1fc` (재리뷰, `TEST(7716d21b)` → `REVIEW(15c856f0)`)
- **검토 일시**: 2026-12-16
- **기준 문서**:
  - `doc/task/24_ag14_approve_inline_directive_plan.md` (v2)
  - `doc/review/ag14_approve_inline_directive_plan_review.md`
  - `.agents/rules/guard-review.md`
- **운영자 지시어**: *"정상케이스 뿐만 아니라 예외/경계 케이스도 충분히 테스트 했는지 검토해주세요. 테스트를 억지로 통과시키기 위한 에러무시, 하드코딩, 임의 값 사용 등이 없어야 합니다. 테스트 모범 사례에 따라서 이루어졌는지 확인해주세요."*
- **최종 판정**: **최종 승인 (`FINAL APPROVED` — 프로덕션 · 테스트 결함 0건 · 전체 결정론적 게이트 및 114/114 테스트 통과)**
  - **1차 리뷰 (`hnd-20261216-532688cf`)**: 프로덕션 코드 0건 승인, 테스트 코드 보완 요청 (Medium 2 · Low 2)
  - **재리뷰 (`hnd-20261216-6d29c1fc`)**: 테스트 보완 4건 전량 해소 검증 완료 → **최종 승인**

---

## 1. 결정론적 품질 게이트 검증 결과

| 검증 항목 | 실행 명령 | 결과 | 비고 |
| :--- | :--- | :---: | :--- |
| **Web 전체 결정론적 리뷰** | `make review-web` (`vet` + `lint-web` + `contract-check-web` + `go test -race` + `contract-check-frontend`) | **PASS** | `0 issues`, Go `-race` 전량 통과, 25개 Vue 파일 · 112개 PLAN 계약 심볼 · 디자인 토큰 위반 0건 |
| **Frontend 타입 · ESLint** | `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) | **PASS** | 오류·경고 0건 |
| **Frontend 단위 · 통합 테스트** | `make test-frontend` (`vitest --run`) | **PASS** | 14개 테스트 파일 / 114개 테스트 전량 통과 |

---

## 2. 의미론적 코드 리뷰 (프로덕션 구현 — 결함 0건)

- **계약 정합성 (`web/src/contract/components.ts`)**: `ApproveModalProps.savingPreset?`, `ApproveModalEmits.savePreset`이 v2 설계서 §3.2(1)과 1:1 일치함.
- **HIGH-1 (`ApproveModal.vue`, `App.vue`, `useThreadStore.ts`)**:
  - 모달 정체성(`승인 지시어 프리셋 관리`), 행별 `[기본 지정]`/`[기본 해제]` 1클릭 토글, 하단 단일 `[프리셋만 저장]` CTA, 조건부 `[이 지시어로 승인]`(`canApproveTarget`)이 정확히 구현됨.
  - `useThreadStore.saveApprovePreset()`의 로컬 동일 스코프 `auto_apply` 즉시 강등 + `App.vue` `handleSavePresetOnly()`의 `fetchApprovePresets()` 재조회 + 중복 클릭 방지(`presetSaving`)가 누락 없이 반영됨.
  - `DEF-AG14v2-01` 수정(`defaultScopeChoice`, `concreteRoute`/`resolvedToMode` 조건부 옵션 렌더링, `buildSavePresetRequest` 이중 방어, `watch([concreteRoute, resolvedToMode])` 동적 보정)이 깔끔하게 구현됨.
- **HIGH-2 (`MessageCard.vue`, `presetMatcher.ts`)**:
  - `EditSnapshot` 4개 필드(`draftComment`, `selectedPresetId`, `saveAsDefault`, `isDirty`)의 원자적 스냅샷 저장·복원이 정확함.
  - `isConcreteRoute` 기반 `*` 경로 체크박스 비활성화·안내 문구·이중 방어(`applyEditing`, `handleApproveClick`)와 지연 저장 + 전역 공유 라벨이 명세와 일치함.
- **MEDIUM-1 · MEDIUM-2**:
  - 전역 공유 안내(인라인·모달), 프리셋 0건 `[프리셋 관리]` 상시 노출, 2-섹션(`현재 경로 매칭` / `다른 경로 프리셋`) 드롭다운이 일관되게 구현됨.
- **에러 삼킴 · 하드코딩 · 보안**: 테스트 통과를 위한 임의 우회·하드코딩·에러 삼킴이 없으며, XSS 텍스트 보간 및 유니코드 코드포인트 기준 2000자 제한이 일관되게 적용됨.

---

## 3. 테스트 품질 및 모범 사례 감사 (운영자 지시어 집중 점검)

### 3.1 긍정적 평가 (강점)
- **예외·경계 케이스 커버리지 우수**:
  - `presetMatcher.test.ts`: 대소문자·공백·빈 문자열·와일드카드(`plan→*`, `*→review`, `*→*`)·`'all'` 모드 구분·동률 타이브레이크 등 경계 케이스를 빠짐없이 검증.
  - `stores.test.ts` (`TC-FE-STR-AG14v2`): 대소문자 혼용 스코프 승격·신규 추가·강등(`auto_apply: false`)·빈 문자열 전역 정규화·API 500 실패 시 상태 무결성 보존까지 철저히 검증.
  - `ag14_inline_approve.test.ts`: 유니코드 서로게이트 페어(이모지 2000/2001자), 공백 패딩 2000자, 4가지 경로 형태, 동적 prop 전환, XSS 이스케이프, SSE 편집 보호, `EditSnapshot` 4가지 시나리오 복원 등 정상·예외·경계 시나리오를 폭넓게 포괄함.
  - 테스트를 억지로 통과시키기 위한 `try/catch` 에러 무시, 프로덕션 하드코딩, 임의 값 우회 없음.
  - `ag3_toast_log.test.ts` / `ag9_approve_comment.test.ts` 수정 역시 v2 UI 라벨·계약 변화에 맞춘 정당한 정비임.

### 3.2 발견된 테스트 결함 (수정 대상: `web/src/components/ag14_inline_approve.test.ts`)

#### [MEDIUM-1] `QA-PROBE-9`: 거짓 양성(False-Positive) 단언 — 실제 존재하지 않는 에러 문구 검사 (`L1414`)
- **위치**: `web/src/components/ag14_inline_approve.test.ts:1414`
  ```ts
  expect(document.body.textContent).not.toContain('2000자 이하');
  ```
- **문제**: `ApproveModal.vue:160`의 실제 2000자 초과 검증 에러 메시지는 `"승인 코멘트는 최대 2000자까지 입력할 수 있습니다."`입니다. `'2000자 이하'`라는 문자열은 에러가 표시된 상태에서도 존재하지 않으므로, 모달 재오픈 시 `validationError` 초기화가 실패하더라도 이 단언은 **항상 통과하는 거짓 양성** 테스트가 됩니다.
- **권고 수정**: 실제 에러 메시지(`'최대 2000자까지 입력할 수 있습니다'`)가 에러 발생 시 표시되었다가 재오픈 후 사라졌음을 명시적으로 검증하십시오.

#### [MEDIUM-2] `QA-PROBE-13`: `listApprovePresets` Mock 호출 순번 불일치로 인한 우연한 실패 (`L1657-1661`)
- **위치**: `web/src/components/ag14_inline_approve.test.ts:1657-1722`
  ```ts
  listApprovePresets: vi
    .fn()
    .mockResolvedValueOnce({ presets: [] })
    .mockRejectedValueOnce(new Error('transient list failure')),
  ```
- **문제**: 이 테스트 흐름에서 `listApprovePresets`는 총 **3회** 호출됩니다.
  1. `App.vue` `onMounted` (`mockResolvedValueOnce` 소비)
  2. `[프리셋 관리]` 클릭 시 `openApproveModal()` 내부의 `fetchApprovePresets()` (**`mockRejectedValueOnce`가 여기서 의도치 않게 소비됨**)
  3. `resolveFirstSave` 직후 `handleSavePresetOnly()` 내부의 `await threadStore.fetchApprovePresets()` (mock 큐가 이미 고갈되어 `undefined` 반환 → `res.presets` 접근 시 우연히 `TypeError`가 발생해 `fetchApprovePresets`의 `catch`에 잡힘)
- 결과적으로 테스트가 검증하려던 "저장 직후 재조회 실패"가 명시적 Mock Rejection이 아닌 **Mock 고갈(`undefined`)에 따른 우연한 런타임 에러**로 통과하고 있습니다.
- **권고 수정**: 1회차(`onMounted`)·2회차(`openApproveModal`)는 정상 응답(`mockResolvedValueOnce({ presets: [] })` 2회), 3회차(`handleSavePresetOnly` 후속 재조회)에 `mockRejectedValueOnce(new Error('transient list failure'))`를 배치하고 `expect(api.listApprovePresets).toHaveBeenCalledTimes(3)`로 호출 순번까지 명시 검증하십시오.

#### [LOW-1] `QA-PROBE-12`: 주석에 명시된 `[이 지시어로 승인]` 비활성화 단언 누락 (`L1601-1605`)
- **위치**: `web/src/components/ag14_inline_approve.test.ts:1601-1605`
  ```ts
  // When savingPreset=true, [이 지시어로 승인] should also be disabled or blocked
  await wrapper.setProps({ submitting: false, savingPreset: true });
  await flushPromises();
  expect(saveBtn()!.disabled).toBe(true);
  ```
- **문제**: 주석은 `savingPreset=true`일 때 `[이 지시어로 승인]` 비활성화를 검증한다고 기술했으나 실제 단언은 `saveBtn()`만 검사하고 `expect(approveBtn()!.disabled).toBe(true)`가 빠져 있습니다(`ApproveModal.vue:366` 구현은 정상).
- **권고 수정**: `expect(approveBtn()!.disabled).toBe(true);` 단언을 추가하십시오.

#### [LOW-2] 테스트 모범 사례(DRY · 명확한 셀렉터 · 상태 단언) 정비
- **위치**: `web/src/components/ag14_inline_approve.test.ts`
  1. `App.vue` 통합 테스트 픽스처(`overview`, `threadSummary`, `detail`, `api: ApiClient`, 약 70줄)가 5곳(`L230-301`, `L746-837`, `L1208-1277`, `L1616-1677`, `L1731-1792`)에 반복 복붙되어 파일이 2,103줄로 비대해졌습니다. 공용 `createAppFixture(overrides)` 헬퍼로 추출하십시오.
  2. `QA-PROBE-5`(`L1106-1132`)와 `QA-PROBE-11b`(`L1522-1532`)의 `select`/`radio`/`button` 3중 폴백 분기는 확정된 `<select>` 계약을 직접 단언하도록 단순화하십시오.
  3. `L685-693` 공백 입력 검증 시 `expect((saveOnlyBtn as HTMLButtonElement).disabled).toBe(true)` 단언을 함께 추가하여 비활성화 이유를 명시하십시오.

---

## 4. 재리뷰 검증 결과 (`hnd-20261216-6d29c1fc`) — 전량 해소 확인

| 항목 | 심각도 | 해소 여부 | 검증 근거 (`web/src/components/ag14_inline_approve.test.ts`) |
| :--- | :---: | :---: | :--- |
| **MEDIUM-1**: `QA-PROBE-9` 거짓 양성 단언 수정 | Medium | **해소** | `L1287`, `L1297` — 실제 `ApproveModal.vue:160` 문구(`'최대 2000자까지 입력할 수 있습니다'`)의 노출 후 재오픈 시 제거를 명시 검증 |
| **MEDIUM-2**: `QA-PROBE-13` Mock 호출 순번 정렬 | Medium | **해소** | `L1496-1500`, `L1514`, `L1545` — 1·2회차 정상 응답 후 3회차(저장 직후 재조회) 명시 reject 및 `toHaveBeenCalledTimes(2)` → `toHaveBeenCalledTimes(3)` 검증 |
| **LOW-1**: `QA-PROBE-12` `[이 지시어로 승인]` 비활성화 단언 보완 | Low | **해소** | `L1481-1482` — `savingPreset=true` 시 `saveBtn()`과 `approveBtn()` 모두 `disabled === true` 단언 추가 |
| **LOW-2**: 테스트 모범 사례 정비 | Low | **해소** | `createAppFixture()` 헬퍼 추출(`L64-139`, 5개 통합 테스트 재사용), `QA-PROBE-5`(`L1064-1071`)·`QA-PROBE-11b`(`L1405-1409`) `<select>` 직접 조회 단순화, `L708` 공백 입력 시 `saveOnlyBtn.disabled === true` 단언 추가 |

- **재검증 게이트**: `make review-web` PASS · `make lint-frontend` PASS · `make test-frontend` (14 test files / 114 tests) PASS.
- **잔여 결함**: Critical / High / Medium / Low **0건**.

---

## 5. 운영자 후속 조치 안내

1. **프론트엔드 번들 포함 `guard-web` 재빌드 확인** (필요 시):
   ```bash
   make build-web-full
   ```
2. **핸드오프 스레드 종료** (운영자 전용 명령 또는 `guard-web` UI):
   ```bash
   guard handoff close hnd-20261216-f6595ee2
   ```
