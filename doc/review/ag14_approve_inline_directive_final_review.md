# [AG-14] 경로별 기본 지시어 인라인 프리필 및 1클릭 승인 UX 최종 리뷰 리포트 (Phase 4)

- **Jira 티켓**: `AG-14` — `[Guard Web] 핸드오프 승인 시 경로별 기본 지시어 인라인 프리필 및 1클릭 승인 UX 개선`
- **스레드 ID**: `hnd-20261216-c7b1c188`
- **대상 핸드오프**: `hnd-20261216-977b1931` (`TEST(0189599b)` → `REVIEW(e4c6054b)`)
- **검토 완료 일시**: 2026-12-16
- **기준 문서**: `doc/task/24_ag14_approve_inline_directive_plan.md`, `doc/okf/contracts-and-design.md`, `.agents/rules/guard-review.md`
- **최종 판정**: **최종 승인 (`FINAL APPROVED` — 심각도별 결함 0건 · 전체 계약·정적·토큰·단위/통합 테스트 게이트 통과)**

---

## 1. 결정론적 품질 게이트 검증 결과

| 검증 항목 | 실행 명령 | 결과 | 비고 |
| :--- | :--- | :---: | :--- |
| **Go 정적 분석 (`vet`)** | `make vet` (`go vet ./...`) | **PASS** | 경고·오류 0건 |
| **Web 엄격 정적 린트** | `make lint-web` | **PASS** | `0 issues` (`errcheck`, `nilerr`, `depguard`, `gosec`, `unused` 등) |
| **Web 백엔드 계약 락** | `make contract-check-web` | **PASS** | `-tags=contract_lock` + AST 비계약 Exported 심볼·그림자 DTO·하드코딩 검사 통과 |
| **변경 Go 파일 포맷 (`gofmt`)** | `gofmt -l <AG-14 Go 파일 3개>` | **PASS** | 포맷 위반 0건 |
| **Go `-race` 단위·계약 테스트** | `go test -race -count=1 ./internal/adapters/web/internal/...` 및 `-run "TestAPI_AG9\|TestAPI_AG14"` | **PASS** | AG-9 / AG-14 API 계약 및 저장소 동시성 테스트 전량 통과 |
| **Frontend 타입 · ESLint** | `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint .` 오류 0건 |
| **Frontend 계약 · 디자인 토큰** | `make contract-check-frontend` | **PASS** | 25개 Vue 파일, 112개 PLAN 계약 심볼 검증 통과, 원시 색상·인라인 스타일·그림자 계약 위반 0건 |
| **Frontend 단위·통합 테스트** | `vitest --run` (`presetMatcher`, `ag14_inline_approve`, `ag9_approve_comment`, `App`, `stores`, `guardApi`) | **PASS** | 6개 테스트 파일 / 50개 테스트 전량 통과 |
| **Web 바이너리 컴파일** | `go build ./cmd/guard-web` | **PASS** | 정상 빌드 확인 |

---

## 2. 의미론적 코드 리뷰 (`git diff` ↔ 설계서 대조)

### 2.1 계약 정합성 (Contract-First)
- **Web 백엔드 계약** (`internal/adapters/web/contract/schema/preset.go`): `ApprovePreset.AutoApply` (`bool`) 및 `SaveApprovePresetRequest.AutoApply` (`*bool`, `omitempty`)가 설계서 §3.1과 정확히 일치함.
- **Web 프론트엔드 계약** (`web/src/contract/schema.ts`, `web/src/contract/components.ts`): `ApprovePreset.auto_apply`, `SaveApprovePresetRequest.auto_apply`, `ThreadDetailPaneProps`(`sessions`, `presets`), `ThreadDetailPaneEmits`(`approve`, `managePresets`)가 설계서 §3.2와 1:1 일치하며 컴포넌트 내 그림자 계약 선언이 없음.

### 2.2 저장소 무결성 · 하위 호환 · 동시성 점검 (`preset_repo.go`)
- **경로당 배타적 단일 기본값 보장**: `Save()`에서 `req.AutoApply == nil`일 때 `true`로 기본 적용하며, `autoApply == true` 저장 시 `clearScopeAutoApply(presets, fromMode, toMode)`로 동일 스코프 기존 프리셋의 `AutoApply`를 해제하여 스코프당 단일 기본값 불변식을 유지함 (`TestAPI_AG14_AutoApplyDefaultAndExclusivePerRoute` 검증 완료).
- **레거시 `version: 1` 자동 정규화**: `loadLocked()`에서 `file.Version < 2`인 경우 `normalizeLegacyAutoApply`가 `* → *` 전역을 제외한 각 `(from_mode, to_mode)` 스코프별 최신(`UpdatedAt` 내림차순 1순위) 프리셋 1건에만 `AutoApply = true`를 부여함 (`TestAPI_AG14_LegacyV1PresetsNormalizedOnLoad` 검증 완료).
- **에러 전파 및 원자적 파일 쓰기**: 파일 읽기/JSON 파싱 에러를 더미 데이터로 삼키지 않고(`os.ErrNotExist`만 빈 슬라이스 초기화), `req.Validate()` 실패를 `contract.ErrInvalidInput`으로 래핑하며, `sync.Mutex` 보호 아래 `0o700` 디렉토리 / `0o600` 임시 파일 `Sync` + `Rename` 원자적 저장을 유지함.

### 2.3 프론트엔드 상태 전이 · 보안 · 디자인 토큰 점검
- **초기 로드 및 동기화 (`App.vue`, `MessageCard.vue`)**: `App.vue` `onMounted`에서 `threadStore.fetchApprovePresets()`를 선제 호출하고, `MessageCard.vue`는 `watch(autoApplyPreset)`에서 `!isDirty && !isEditing`일 때만 자동 동기화하여 비동기 로드와 사용자 편집 보호(`isDirty`)를 동시에 충족함.
- **프리셋 저장 실패 비차단 불변식 (`App.vue:296-311`)**: 인라인 편집 후 `이 경로 기본 지시어로 저장` 체크 승인 시 `saveApprovePreset`이 실패하더라도 `logger?.warn` 토스트만 발행하고 `handleApprove`를 정상 진행함 (`ag14_inline_approve.test.ts` 검증 완료).
- **XSS 및 입력 검증**: 지시어 본문과 프리셋 목록은 Vue 텍스트 보간(`{{ draftComment }}`, `{{ preset.comment }}`)으로만 렌더링되어 스크립트 인젝션이 불가능하며, 유니코드 코드포인트 기준 2000자 제한(`Array.from(trimmedDraft.value).length <= 2000`)이 클라이언트와 백엔드(`len([]rune(comment)) <= 2000`) 양쪽에 일관되게 적용됨.
- **디자인 토큰 준수**: `MessageCard.vue`, `ThreadDetailPane.vue`, `ApproveModal.vue` 모두 `tokens.css` 시맨틱 토큰만 사용함.

---

## 3. 발견된 결함

- **Critical / High / Medium / Low**: **0건**

---

## 4. 운영자 후속 조치 안내

1. **프론트엔드 번들 임베드 포함 `guard-web` 재빌드**:
   ```bash
   make build-web-full
   ```
2. **핸드오프 스레드 종료** (운영자 전용 명령 또는 `guard-web` UI에서 종료):
   ```bash
   guard handoff close hnd-20261216-c7b1c188
   ```
