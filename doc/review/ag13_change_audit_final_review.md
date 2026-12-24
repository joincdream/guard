---
ticket: AG-13
thread: hnd-20261224-9083a5c8
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: 6/6 PASS (vet · gofmt · lint-web · contract-check-web · lint-frontend · contract-check-frontend · Go -race + Vitest 31/31 · 281/281)
date: 2026-12-24
tags: [guard, hotl-review, AG-13]
---

# [AG-13] HOTL 리뷰 리포트 — 변경 감사·On-Demand Diff + 비연관 Untracked 분리 보완 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: 6/6 PASS (`go vet`, `gofmt`, `lint-web`, `contract-check-web`, `lint-frontend`, `contract-check-frontend`, Go `-race` + Vitest 31/31 · 281/281) · **범위 준수**: Targets 일치 · 순수 확장 계약 · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/36_ag13_change_audit_and_ondemand_diff_plan.md` 및 보완 지시(`hnd-20261224-e07578ab`)대로, `GitDiffStat.Files`/`Summary`에서 미추적(`?`) 노이즈를 격리하고, `ChangeAudit`에서 비연관 미추적 파일을 `UnrelatedUntrackedFiles`로 분리해 `GitDiffPanel.vue` 하단 기본 접힘 토글로 제공하도록 정확히 구현되었습니다.
- 운영자 중점 감사 결과, **예외·경계·보안 케이스**(1차 23종 보안 인젝션·절단·Multi-Vault + 보완 4종 분류: Tracked 범위 내/외 × Untracked 범위 내/외, 민감 경로 비연관 Untracked의 주 `RiskTags` 미오염, `HasTargets=false` 및 Untracked 전용 저장소, 비연관 Untracked의 On-Demand Diff·`HEAD~1`·`auditSignature` 캐시 무효화·`[원문]` 프리뷰·레거시 `diff`-only 폴백)가 전 계층에서 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 기존 테스트 약화는 전혀 없습니다(기존 테스트 단언 무변경, 전체 31/31 파일 · 281/281 테스트 + Go `-race` 전량 통과).

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경됨 (순수 확장) | `ChangeAuditSummary.UnrelatedUntrackedCount`/`UnrelatedUntrackedFiles` 순수 추가 확장, 기존 필드 100% 하위 호환 (`contract-check-web` / `contract-check-frontend` 200 심볼 통과) |
| 보안 / 격리 / 정책 | 통과 | 셸 미사용 `git` + `--` 분리, 경로/심볼릭 링크/`baseRef` 화이트리스트 검증, 512 KiB·4,000줄·200개 상한, Multi-Vault 격리, `UnifiedDiffView` 순수 텍스트 보간, 디자인 토큰 위반 0건 (39 Vue 파일) |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴 없음, 기존 테스트 단언 수정·삭제 0건, 보완 테스트가 Tracked/Untracked 경계·캐시 무효화·E2E 정합성 직접 검증 |

## 4. 검증 게이트 요약
`go vet ./...` PASS · `gofmt` 0건 · `make lint-web` 0 issues · `make contract-check-web` PASS · `make lint-frontend` (`vue-tsc` + `eslint`) PASS · `make contract-check-frontend` (39 Vue, 200 계약 심볼, 토큰 위반 0건) PASS · `go test -race -count=1` (`web/internal/...`, `web` AG-13 E2E) PASS · Vitest **31/31 파일, 281/281 테스트** PASS

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: Rename(`Status == "R"`) 파일의 `OldPath` 범위 외 이동 검토 (비차단)
> - `buildAuditFile`이 `Targets` 대조 시 목적지 `cleanPath`만 검사하므로 범위 외 파일(`OldPath`)을 범위 내(`Path`)로 이동한 경우에는 `in_targets`로 분류됩니다. 필요 시 후속 정리에서 `oldPath` 대조를 보강할 수 있습니다.
> - 관련 코드: [change_audit_builder.go:118 (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/internal/service/change_audit_builder.go:118)

> [!info]- P2-2: 커밋 시 `internal/adapters/web/dist/assets/` 신규 번들 강제 스테이징 주의 (비차단)
> - `internal/adapters/web/dist/index.html`(`17:33:07`)이 최종 소스(`17:32:48`) 이후 정상 동기화되었으나, `.gitignore`의 `dist/` 규칙으로 신규 해시 에셋이 일반 `git add`에서 무시됩니다.
> - 커밋 시 기존 에셋 삭제분과 함께 `git add -f internal/adapters/web/dist/assets/`를 포함해야 `go:embed dist` 정합성이 유지됩니다.
> - 관련 경로: [index.html (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/web/dist/index.html:1)

> [!note]- 세부 검증 실행 로그
> - `go vet ./...` & `gofmt -l <AG-13 보완 Go 파일 5건>`: **PASS** (출력 0건)
> - `make lint-web` (`0 issues.`) & `make contract-check-web`: **PASS**
> - `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) & `make contract-check-frontend` (`39 Vue files, 200 PLAN contract symbols verified`): **PASS**
> - `go test -race -count=1 ./internal/adapters/web/internal/...`: **PASS** (`middleware`, `service`, `storage` 전량 `ok`)
> - `go test -race -count=1 ./internal/adapters/web -run 'TestAG13'`: **PASS** (`TestAG13_API_ChangeAuditAndMultiVaultGitDiff`)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`31 passed (31)`, `281 passed (281)`)

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
