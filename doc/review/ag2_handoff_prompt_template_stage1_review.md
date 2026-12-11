# [AG-2] Stage 1 구현 시니어 코드 감사 리뷰

- **리뷰 대상 티켓**: `hnd-20261207-6217694d` (`DEV(3f493f06) -> REVIEW(01ff69e6)`, Thread: `hnd-20261207-162ef329`)
- **기준 설계서**: [`doc/task/19_ag2_handoff_prompt_template_plan.md`](../task/19_ag2_handoff_prompt_template_plan.md), [`doc/review/ag2_handoff_prompt_template_pre_review.md`](./ag2_handoff_prompt_template_pre_review.md)
- **감사 대상 파일**:
  - `internal/hub/handoff/model.go`, `internal/hub/handoff/contract.go`
  - `internal/hub/handoff/template_renderer.go`, `internal/hub/handoff/pusher.go`, `internal/hub/handoff/coordinator.go`
  - `internal/hub/handoff/templates/wakeup.default.md.tmpl`, `internal/hub/handoff/templates/envelope.default.md.tmpl`, `internal/hub/handoff/templates/presets/*.md.tmpl`
  - `cmd/guard/handoff.go`, `cmd/guard/template_doc.go`, `cmd/guard-web/main.go`
- **판정**: **승인 (Approved — Stage 2 TEST 진입 가능)**

---

## 1. 결정론적 검증 결과

| 검증 항목 | 결과 | 비고 |
| :--- | :---: | :--- |
| `gofmt` (`fmt-check`) | ✅ PASS | 신규/수정 파일 포맷 정상 |
| `go vet ./...` | ✅ PASS | 경고 0건 |
| `go build ./cmd/guard ./cmd/guard-web` | ✅ PASS | CLI·Web 바이너리 정상 컴파일 |
| `go test -race ./internal/hub/handoff/... ./cmd/guard/... ./cmd/guard-web/...` | ✅ PASS | 기존 단위·블랙박스 테스트 회귀 없음 |
| `golangci-lint` (AG-2 변경 파일 한정) | ✅ PASS | `template_renderer.go`, `cmd/guard-web/main.go` 신규 경고 0건 (저장소 전체 `make lint`는 기존 `errcheck`/`revive` 및 `web/node_modules` 이슈로 실패 — 본 변경과 무관) |

---

## 2. 요구사항 및 계약 대조 감사

| 항목 | 점검 결과 | 근거 |
| :--- | :---: | :--- |
| **Stage 0 계약 준수** | ✅ | `EnvelopeTemplateData.RootID`, `WakeupTemplateData`, `TemplateResolution`, `TemplateRenderer` 2개 신규 메서드, `PresetTemplateFiles` / `DefaultTemplateSearchDirs` 컴파일 타임 락 일치 |
| **임베드 경로 분리** | ✅ | `templates/*.md.tmpl`(default 3종)과 `templates/presets/*.md.tmpl`(프리셋 5종) 별도 `embed.FS` 분리, `readEmbeddedTemplates` 매 호출 방어적 맵 복사 |
| **계층적 매칭 우선순위** | ✅ | `buildTemplateCandidates`가 `from_to_to` → `to_<to>` → `<type>` → `default` 순으로 구성, `ValidSafeID` 검증 후 조합, 상위 디렉토리 우선 탐색 유지 |
| **PTY 안전 불변식 & 폴백** | ✅ | `RenderWakeupPrompt` 필수 필드 검증(`ErrInvalidItem`), `sanitizeTerminalPrompt` 강제 적용, 파싱/실행 오류·빈 출력 시 stderr 경고 + 내장 폴백, `pushWakeupPrompt` 64KB 초과 시 내장 `wakeup.default.md.tmpl` 1회 폴백 |
| **`guard-web` 연동** | ✅ | `cmd/guard-web/main.go` `openCoordinator()`가 `DefaultTemplateSearchDirs` → `NewTemplateRenderer`(실패 시 내장 폴백) → `NewMarkdownBoardWriterWithRenderer` → `NewCoordinatorWithRenderer` 연동 완료 |
| **CLI (`init`/`list`/`preview`/`validate`)** | ✅ | `init --presets` 기존 파일 보호, `list`의 `KIND/SCOPE/SOURCE/PATH` 분류, `preview` 플래그 검증 및 UC-2 출력 형식 일치, `validate` 접두사 분기·빈 결과·unknown prefix 검출 |
| **v3 현행화 & `guard doc --templates`** | ✅ | `envelope.default.md.tmpl`의 v2 레거시 명령 제거 및 `show` / `send --thread {{ .RootID }}` 반영, `cmd/guard/template_doc.go` 최신 스펙·샘플 동기화 |

---

## 3. Non-Blocking 개선 권고 (Minor / Observations)

Critical 및 Major 결함은 발견되지 않았습니다. 아래 2건은 향후 방어적 심화(Defense-in-Depth) 차원에서 참고할 경계 사항입니다.

1. **`ResolveTemplate(kind, item)`의 `kind` 방어 검증 (`internal/hub/handoff/template_renderer.go:222`)**
   - `ResolveTemplate`은 공개 인터페이스 메서드이지만 `normKind`에 `ValidSafeID` 또는 허용 목록(`wakeup`|`envelope`|`board`) 검사가 없습니다. 현재 내부 호출과 CLI는 허용된 값만 전달하므로 즉시 취약점은 없으나, 향후 외부 호출자가 임의 문자열을 넘길 경우를 대비해 `ValidSafeID(normKind)` 검증을 추가하면 경로 조합 안전성이 더 견고해집니다.
2. **`DefaultTemplateSearchDirs`의 상대 경로 `..` 처리 (`internal/hub/handoff/template_renderer.go:78-81`)**
   - `policyTemplateDir` 또는 `overrideDir`에 상대 경로 `..`가 포함되면 `filepath.Join(ws, resolved)`가 `..`를 해소한 절대 경로를 반환해 `NewTemplateRenderer`의 `hasPathTraversal()` 검사를 통과하게 됩니다. (기존 `cmd/guard/handoff.go` 로직을 그대로 공용화한 것으로 회귀는 아닙니다.) `guard-policy.yaml`이 신뢰 가능한 로컬 파일이더라도, 의도치 않은 상위 디렉토리 탈출을 막으려면 `DefaultTemplateSearchDirs` 단계에서 `hasPathTraversal`을 사전에 필터링하거나 보존하는 방안을 추후 고려할 수 있습니다.

---

## 4. 다음 액션 (Stage 2 TEST)

계획서 6절에 따라 **Stage 2 (TEST)**에서 아래 항목의 테스트를 작성·검증하십시오:
1. 계층적 매칭 우선순위(`from_to_to` > `to_<mode>` > `type` > `default` > `embedded`) 및 디렉토리 우선순위 단위 테스트
2. `RenderWakeupPrompt` 입력 검증(`ErrInvalidItem`), 제어문자 새니타이징, 빈 출력·문법 오류·64KB 초과 시 내장 폴백, Path Traversal(`ValidSafeID`) 차단 테스트
3. `Approve()`(CLI 및 `guard-web` 코디네이터 경로) 시 커스텀 `wakeup.dev_to_review.md.tmpl`이 실제 PTY 소켓 페이로드로 전달되는 통합 테스트
4. `DefaultTemplateFiles()`(3종) vs `PresetTemplateFiles()`(5종) 분리 및 `templates init --presets`, `list`, `preview`, `validate`(unknown prefix·빈 wakeup 포함) CLI 테스트
