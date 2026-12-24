---
ticket: FilePreviewDrawer-UX
thread: hnd-20261224-993f1deb
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 1
gates: 3/3 PASS (lint-frontend · contract-check-frontend · Vitest 26/26 · 233/233)
date: 2026-12-24
tags: [guard, hotl-review, file-preview-drawer]
---

# [FilePreviewDrawer] HOTL 리뷰 리포트 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 1)
> **게이트**: 3/3 PASS (`lint-frontend`, `contract-check-frontend`, Vitest 26/26 파일 · 233/233 테스트) · **범위 준수**: Targets 2/2 일치 · Zero Contract Change · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/32_file_preview_drawer_ux_plan.md`의 3단계 뷰어 폭 프리셋(`기본`/`넓게`/`전체` + `localStorage` 영속화), 마크다운 타이포그래피·테이블 가로 스크롤(`overflow-x-auto`)·안전 외부 링크, `미리보기/원문(Raw)` 토글 및 `내용 복사` 기능이 계약 변경 없이 정확히 구현되었습니다.
- 운영자 중점 감사 결과, **예외·경계 케이스**(손상/프로토타입 `localStorage` 값 및 `SecurityError`/`QuotaExceededError`, 비동기 `clipboard.writeText` 2·3차 레이스 및 언마운트 후 잔류 타이머 `0건`, `javascript:`/`data:`/`vbscript:`/`http:///etc/passwd`/`http://%5Cevil.com`/`https://[invalid/x` XSS·URL 우회, 재마운트 테이블 이중 래핑 방지, `Escape`/백드롭/내부 클릭 경계)가 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 기존 테스트 수정·약화는 없으며(`FilePreviewDrawer.test.ts` 신규 8건 추가, 기존 25개 테스트 파일 무변경), `copyGen` 세대 카운터와 `new URL()` + `DOMPurify` 다층 방어가 깔끔하게 작동합니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경 없음 | Zero Contract Change — `FilePreviewDrawer` Props/Emits 100% 유지, `App.vue`·`useFileStore.ts` 무변경 |
| 보안 / 격리 / 정책 | 통과 | `MarkdownIt({ html: false })` + `new URL()`(`http:`/`https:`·비공백 호스트 화이트리스트) + `DOMPurify.sanitize(..., { ADD_ATTR: ['target', 'rel'] })` 다층 XSS 방어, Raw 모드 Vue 텍스트 이스케이프, 디자인 토큰 위반 0건 |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴·타이머 누수 없음, 기존 25개 테스트 파일 무변경, 신규 8개 테스트가 1~3차 비동기 레이스·보안 경계 직접 검증 |

## 4. 검증 게이트 요약
`make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) PASS · `make contract-check-frontend` (34 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · Vitest **26/26 파일, 233/233 테스트** PASS · `internal/adapters/web/dist/` 최신 SPA 빌드 동기화 확인

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 커밋 시 신규 `internal/adapters/web/dist/assets/` 번들 강제 스테이징 주의 (비차단)
> - `internal/adapters/web/dist/index.html`과 신규 번들(`index-DaF9zJ6H.css`, `index-DOpHUCQL.js`)이 최종 소스(`10:18:04`) 이후(`10:18:13`) 정상 빌드되었으나, `.gitignore`의 `dist/` 규칙으로 신규 해시 에셋이 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 에셋 삭제분과 함께 `git add -f internal/adapters/web/dist/assets/index-DaF9zJ6H.css internal/adapters/web/dist/assets/index-DOpHUCQL.js`를 포함해야 `go:embed dist` 정합성이 유지됩니다.
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `make lint-frontend`: **PASS** (`vue-tsc --noEmit` + `eslint .` 0 오류)
> - `make contract-check-frontend`: **PASS** (`34 Vue files, 189 PLAN contract symbols verified`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`26 passed (26)`, `233 passed (233)`, `FilePreviewDrawer.test.ts` 8/8 PASS)
> - `internal/adapters/web/dist/` 타임스탬프(`10:18:13`) > `FilePreviewDrawer.vue`(`10:18:04`) 동기화 확인.

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
