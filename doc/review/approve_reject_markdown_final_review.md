---
ticket: Approve-Reject-Markdown
thread: hnd-20261224-ee76d9c4
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: 4/4 PASS (go vet · lint-frontend · contract-check-frontend · Vitest 29/29 · 252/252)
date: 2026-12-24
tags: [guard, hotl-review, markdown, approve-comment, reject-reason]
---

# [승인 지시어 · 반려 사유 마크다운 렌더링] HOTL 리뷰 리포트 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: 4/4 PASS (`go vet`, `lint-frontend`, `contract-check-frontend`, Vitest 29/29 파일 · 252/252 테스트) · **범위 준수**: Targets 3/3 일치 · Zero Contract Change · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `StageArtifactCard.vue`와 `MessageCard.vue`의 `approve_comment` / `reject_reason` 출력을 중복 렌더러 없이 공용 `<MarkdownContent compact />`로 정확히 전환하고 공백 문자열 방어(`trim() !== ''`)를 적용했습니다.
- 운영자 중점 감사 결과, **예외·경계 케이스**(목록·표·인용구·외부 링크 등 정상 마크다운, `javascript:`/`data:`/`http:///etc/passwd`/`http://\...` 및 `<script>`/`<img onerror>`/`<iframe>`/`<svg onload>` XSS 차단, 공백·개행·탭 문자열 숨김 및 동적 prop 전환, `StageInspector`·`MessageCard` 내 Mermaid 블록 렌더링)가 모두 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 기존 테스트 수정·약화는 전혀 없습니다(기존 28개 테스트 파일 무변경, 전체 29/29 파일 · 252/252 테스트 100% 통과).

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경 없음 | Zero Contract Change — 컴포넌트 Props/Emits 및 백엔드 스키마 무변경 |
| 보안 / 격리 / 정책 | 통과 | 공용 `MarkdownContent.vue` (`MarkdownIt({ html: false })` + `new URL()` + `DOMPurify`) 재사용으로 승인 지시어·반려 사유 XSS 전량 차단, 디자인 토큰 위반 0건 (36 Vue 파일 검증) |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴·중복 렌더러 없음, 기존 28개 테스트 파일 무변경(252/252 PASS), 신규 4개 테스트가 정상·공백·XSS·Mermaid 경계 직접 검증 |

## 4. 검증 게이트 요약
`go vet ./internal/adapters/web/... ./cmd/guard-web/...` PASS · `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) PASS · `make contract-check-frontend` (36 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · Vitest **29/29 파일, 252/252 테스트** PASS · `internal/adapters/web/dist/` 최신 SPA 빌드 동기화 확인

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 커밋 시 `internal/adapters/web/dist/assets/` 신규 번들 강제 스테이징 주의 (비차단)
> - `internal/adapters/web/dist/index.html`(`12:00:52`)이 최종 소스(`12:00:41`) 이후 정상 동기화되었으나, `.gitignore`의 `dist/` 규칙으로 신규 해시 에셋이 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 에셋 삭제분과 함께 `git add -f internal/adapters/web/dist/assets/`를 포함해야 `go:embed dist` 정합성이 유지됩니다.
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `go vet ./internal/adapters/web/... ./cmd/guard-web/...`: **PASS** (0 오류)
> - `make lint-frontend`: **PASS** (`vue-tsc --noEmit` + `eslint .` 0 오류)
> - `make contract-check-frontend`: **PASS** (`36 Vue files, 189 PLAN contract symbols verified`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`29 passed (29)`, `252 passed (252)` — `approve_reject_markdown.test.ts` 4/4 PASS)

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
