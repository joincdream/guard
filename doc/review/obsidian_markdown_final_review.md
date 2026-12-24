---
ticket: Obsidian-Markdown
thread: hnd-20261224-cc014532
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: 4/4 PASS (go vet · lint-frontend · contract-check-frontend · Vitest 29/29 · 270/270)
date: 2026-12-24
tags: [guard, hotl-review, obsidian, callouts, frontmatter]
---

# [Obsidian Callouts · YAML Frontmatter] HOTL 리뷰 리포트 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: 4/4 PASS (`go vet`, `lint-frontend`, `contract-check-frontend`, Vitest 29/29 파일 · 270/270 테스트) · **범위 준수**: Targets 6/6 일치 · Zero Contract Change · 외부 의존성 추가 0건 · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/34_obsidian_callouts_and_frontmatter_plan.md` 설계대로 외부 라이브러리 없이 `web/src/utils/markdown.ts`에 YAML Frontmatter 및 Obsidian Callouts(`+`/`-`/비접이식, 6종 시맨틱 톤) 세그먼트 파서를 확장하고, `FrontmatterCard.vue`·`CalloutBlock.vue`를 `MarkdownContent.vue`에 통합해 4개 뷰어 전체에 자동 적용했습니다.
- 운영자 중점 감사 결과, **예외·경계 케이스**(BOM·CRLF·`...` 종결자·ISO 타임스탬프·따옴표 내 콤마·멀티라인 리스트·200줄/16KB DoS 상한·수평선/미종결/본문 혼재 안전 폴백·프로토타입 키, 6종 톤·잘못된/이스케이프 마커·중첩 blockquote·리스트/인용문 내 비추출·블록 이후 참조 링크·제목/본문 양측 다층 XSS 차단·`verdict`/`p0` 비정상 값·content 전환 시 접힘 초기화)가 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 기존 테스트 수정·약화는 전혀 없습니다(기존 테스트 1줄도 삭제·변경 없이 순수 +18건 추가, 전체 29/29 파일 · 270/270 테스트 100% 통과).

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경 없음 | Zero Contract Change — `web/src/contract/**` 및 Go 코드 무변경 |
| 보안 / 격리 / 정책 | 통과 | Frontmatter 키/값 100% Vue 텍스트 보간(무 `v-html`), Callout `titleHtml`/`bodyHtml` 모두 `MarkdownIt({ html: false })` + `new URL()` + `DOMPurify` 통과, Frontmatter 200줄/16KB DoS 상한 적용, 디자인 토큰 위반 0건 (38 Vue 파일 검증) |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴·외부 의존성 추가 없음, 기존 테스트 삭제·수정 0줄, 신규 18개 테스트가 정상·오파싱 폴백·DoS·XSS·컴포넌트 통합 경계 직접 검증 |

## 4. 검증 게이트 요약
`go vet ./internal/adapters/web/... ./cmd/guard-web/...` PASS · `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) PASS · `make contract-check-frontend` (38 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · Vitest **29/29 파일, 270/270 테스트** PASS · `internal/adapters/web/dist/` 최신 SPA 빌드 동기화 확인

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: `resolveCalloutTone` 평문 객체 조회 시 `[!constructor]` 프로토타입 속성 누수 (비차단)
> - `CALLOUT_TONE_MAP[calloutType.trim().toLowerCase()] ?? 'note'`가 일반 객체 리터럴 조회를 사용하므로, 소문자 `> [!constructor]` 입력 시 `Object.prototype.constructor`(`Function Object`)가 truthy로 반환됩니다.
> - `CalloutBlock.vue`의 `switch`는 `default`(`note` 톤)로 안전 폴백해 크래시나 XSS는 없으나, `:data-callout-tone` 속성에 `"function Object() { [native code] }"`가 출력됩니다. 후속 정리 시 `Object.hasOwn(CALLOUT_TONE_MAP, key)` 또는 `Map` 사용을 권장합니다.
> - 관련 코드: [markdown.ts:67-69 (IDE 열기)](vscode://file//Users/stagefive/kms/guard/web/src/utils/markdown.ts:67)

> [!info]- P2-2: 커밋 시 `internal/adapters/web/dist/assets/` 신규 번들 강제 스테이징 주의 (비차단)
> - `internal/adapters/web/dist/index.html`(`14:00:36`)이 최종 소스(`14:00:19`) 이후 정상 동기화되었으나, `.gitignore`의 `dist/` 규칙으로 신규 해시 에셋이 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 에셋 삭제분과 함께 `git add -f internal/adapters/web/dist/assets/`를 포함해야 `go:embed dist` 정합성이 유지됩니다.
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `go vet ./internal/adapters/web/... ./cmd/guard-web/...`: **PASS** (0 오류)
> - `make lint-frontend`: **PASS** (`vue-tsc --noEmit` + `eslint .` 0 오류)
> - `make contract-check-frontend`: **PASS** (`38 Vue files, 189 PLAN contract symbols verified`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`29 passed (29)`, `270 passed (270)` — `markdown.test.ts` 23/23, `MarkdownContent.test.ts` 10/10)

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
