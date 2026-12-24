---
ticket: Markdown-Mermaid
thread: hnd-20261224-87d33f7b
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: 4/4 PASS (go vet · lint-frontend · contract-check-frontend · Vitest 28/28 · 248/248)
date: 2026-12-24
tags: [guard, hotl-review, markdown, mermaid]
---

# [Markdown / Mermaid] HOTL 리뷰 리포트 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: 4/4 PASS (`go vet`, `lint-frontend`, `contract-check-frontend`, Vitest 28/28 파일 · 248/248 테스트) · **범위 준수**: Targets 10/10 일치 · Zero Contract Change · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/33_markdown_mermaid_rendering_plan.md` 설계대로 4개 마크다운 뷰어(`FilePreviewDrawer`, `BoardViewer`, `StageArtifactCard`, `MessageCard`)의 중복 렌더러를 공용 `MarkdownContent.vue` + `utils/markdown.ts`로 통합하고, 동적 임포트(`import('mermaid')`) 기반 Mermaid 차트 렌더링을 구현했습니다.
- 운영자 중점 감사 결과, **예외·경계 케이스**(4-backtick 중첩·인용구/목록 중첩 울타리, 블록 이후 정의된 참조 링크, 20,000자 상한·빈 입력, 동시 렌더 직렬화 큐 및 중간 오류 비오염, `<foreignObject>` 라벨 보존과 동시 다층 SVG XSS 차단, `renderGen` 비동기 레이스, `showSource` 파일 전환 초기화 vs 테마 전환 보존, `MutationObserver` 해제)가 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 기존 테스트 수정·약화는 없으며(기존 26개 테스트 파일 무변경 전량 통과), 메인 엔트리 번들(`index-Bv4aigwP.js`, 570KB)이 오히려 감소해 Mermaid 지연 로드 코드 스플리팅이 정상 작동함을 확인했습니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경 없음 | Zero Contract Change — `web/src/contract/**` 및 Go 코드 변경 없음 |
| 보안 / 격리 / 정책 | 통과 | `securityLevel: 'strict'` + `suppressErrorRendering: true` + `MAX_MERMAID_SOURCE_LENGTH(20,000)` + `DOMPurify`(`HTML_INTEGRATION_POINTS: { foreignobject: true }` + `FORBID_TAGS` 12종)로 SVG·`<foreignObject>` XSS 전량 차단, 디자인 토큰 위반 0건 (36 Vue 파일 검증) |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴·타이머/Observer 누수 없음, 기존 26개 테스트 파일 무변경(248/248 PASS), 신규 15개 테스트가 정상·예외·비동기 레이스·XSS 경계 직접 검증 |

## 4. 검증 게이트 요약
`go vet ./internal/adapters/web/... ./cmd/guard-web/...` PASS · `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) PASS · `make contract-check-frontend` (36 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · Vitest **28/28 파일, 248/248 테스트** PASS · 코드 스플리팅 확인(`index-Bv4aigwP.js` 570KB 유지 + 지연 청크 분리)

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 커밋 시 `internal/adapters/web/dist/assets/` 지연 청크 강제 스테이징 주의 (비차단)
> - `make build-web-full`로 생성된 `internal/adapters/web/dist/index.html` 및 지연 로드 청크 201개(`11:10:01` 빌드 > 최종 소스 `11:09:50`)가 정상 동기화되었으나, `.gitignore`의 `dist/` 규칙으로 신규 해시 에셋이 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 에셋 삭제분과 함께 `git add -f internal/adapters/web/dist/assets/`를 포함해야 `go:embed dist` 정합성이 유지됩니다(설계서 §3에도 명시됨).
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `go vet ./internal/adapters/web/... ./cmd/guard-web/...`: **PASS** (0 오류, `guard-web` 24MB 빌드 확인)
> - `make lint-frontend`: **PASS** (`vue-tsc --noEmit` + `eslint .` 0 오류)
> - `make contract-check-frontend`: **PASS** (`36 Vue files, 189 PLAN contract symbols verified`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`28 passed (28)`, `248 passed (248)` — `markdown.test.ts` 9/9, `MarkdownContent.test.ts` 6/6)
> - 번들 코드 스플리팅 확인: 엔트리 `index-Bv4aigwP.js` **570KB** (변경 전 `index-DOpHUCQL.js` 579KB 대비 증가 없음), Mermaid 지연 청크 200개 분리 생성.

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
