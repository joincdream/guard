---
ticket: AG-22
thread: hnd-20261223-103482b4
review_target: test
verdict: APPROVED
p0: 0
p1: 0
p2: 2
gates: 6/6 PASS (vet · lint-web · contract-check-web · lint-frontend · contract-check-frontend · Go -race + Vitest 219/219)
date: 2026-12-23
tags: [guard, hotl-review, AG-22]
---

# [AG-22] HOTL 리뷰 리포트 (TEST · 최종 리뷰)

> [!success] 판정: APPROVED (P0: 0 · P1: 0 · P2: 2)
> **게이트**: 6/6 PASS (`go vet`, `lint-web`, `contract-check-web`, `lint-frontend`, `contract-check-frontend`, Go `-race` + Vitest 24/24 · 219/219) · **범위 준수**: PLAN 설계서 및 계약 일치 · **예상 검토 시간**: ~30초

## 1. 핵심 요약 (3줄 이내)
- `doc/task/30_ag22_stage_io_and_live_output_plan.md`의 6가지 단계 I/O 비교 뷰, 컴팩트 승인 바 통합, 외부 레퍼런스 3종 분류(A안), 가드레일 하단 분리·예외 승격, PTY 링버퍼 출력 미리보기 및 빠른 프롬프트 전송 요구사항이 모두 충족되었습니다.
- 운영자 중점 지시사항 감사 결과, **예외·경계 케이스**(미종결 OSC/CSI, 분할 UTF-8/CRLF, 1024 runes/200행/64KB 상한, dead PID/심볼릭 링크 탈출, CSRF Origin, cross-workspace 404, `javascript:`/`http:///no-host`/`http://\evil` XSS 우회, 세션 전환 초안 잔류, 2001자 검증 등)가 백엔드·프론트엔드 전 계층에서 충분히 검증되었습니다.
- 테스트를 억지로 통과시키기 위한 우회 코드나 기존 테스트 약화는 없으며, `ag19_stage2_ui.test.ts`·`ag21_execution_trail.test.ts` 수정은 AG-22 설계서(§3.4, §6.4)에 명시된 UI 라벨 및 `HUMAN` 단계 인스펙터 노출 변경에 따른 정당한 단언 정렬로 확인되었습니다.

## 2. 운영자 판단 필요 (`P0 · P1`)
- 없음 — 바로 승인 및 `PLAN` 최종 완료 보고 단계로 진행 가능합니다.

## 3. 위험 경계 요약 (Risk Radar)
| 영역 | 상태 | 요약 |
| :--- | :---: | :--- |
| 계약 / 스키마 | 변경됨 (순수 확장) | `StageArtifact`·`PipelineStageNode`·`SessionOutputResponse`·`SendSessionPromptRequest/Response` 순수 추가 확장, 레거시 `artifact` 및 `DecisionSummaryCard(compact=false)` 하위 호환 유지 |
| 보안 / 격리 / 정책 | 통과 | 소켓 심볼릭 링크·경로 탈출·dead PID 차단, `http:`/`https:` 화이트리스트(XSS·호스트리스·백슬래시 차단), `DOMPurify`+`html:false`, 워크스페이스 격리 404, CSRF Origin 403, `PushRawPrompt` 제어문자 정제, 200행/1024 runes/64KB 상한 준수 |
| 테스트 약화 / 우회 코드 | 통과 | 프로덕션 우회·에러 삼킴·하드코딩 없음, 기존 테스트 행동 단언 100% 보존, 실 PTY+Unix 소켓 `-race` E2E 검증 통과 |

## 4. 검증 게이트 요약
`go vet ./...` PASS · `gofmt` 0건 · `make lint-web` 0 issues · `make contract-check-web` PASS · `make lint-frontend` (`vue-tsc` + `eslint`) PASS · `make contract-check-frontend` (34 Vue, 189 계약 심볼, 토큰 위반 0건) PASS · `go test -race` AG-22 전 패키지 PASS · Vitest 24/24 파일 219/219 PASS · `internal/adapters/web/dist/` 최신 빌드 동기화 확인

## 5. 참고 사항 (`P2 이하 · 세부 정보`) — 클릭하여 펼치기

> [!info]- P2-1: 스레드 전환 시 `promptError` 초기화 누락 및 `SessionDetailPane` 전송 실패 시 초안 유지 미지원 (비차단)
> - `App.vue`의 `handleSelectSession`과 `resetVaultScopedUiState`는 `promptError.value = null`을 초기화하지만 `handleSelectThread`에는 빠져 있어, 스레드 A에서 빠른 프롬프트 전송 실패 직후 스레드 B로 이동하면 직전 오류 문구가 다음 전송 전까지 잠시 노출될 수 있습니다.
> - `SessionDetailPane.vue`는 `SessionDetailPaneProps` 계약에 `promptError`가 없어 `sendingPrompt` 종료 시 실패 여부와 무관하게 `quickPrompt`를 비웁니다(단, `App.vue`에서 실패 토스트를 즉시 노출하므로 사용자 인지에는 문제 없음).
> - 관련 코드: [App.vue:260-266 (IDE 열기)](vscode://file//Users/stagefive/kms/guard/web/src/App.vue:260), [SessionDetailPane.vue:72-79 (IDE 열기)](vscode://file//Users/stagefive/kms/guard/web/src/components/session/SessionDetailPane.vue:72)

> [!info]- P2-2: `ag22_pty_output_test.go` 조기 실패 시 `withMockHostTTY` 정리 순서 (비차단 · 테스트 전용)
> - `TestAG22_PTYOutput_SplitUTF8AndSplitANSI` 등 `l.Run` 고루틴 테스트에서 소켓 연결 단계(`waitForTailMarker`)가 `t.Fatalf`로 조기 종료될 경우, `l.Run` 종료 대기 없이 `withMockHostTTY`의 `t.Cleanup`이 `os.Stdin`을 복원하면서 테스트 전용 `-race` 경고가 발생할 수 있습니다(정상 실행 시에는 `sendSocketPrompt` → `<-done` 대기 후 정리되므로 `-race` 100% 무결함).
> - 관련 코드: [ag22_pty_output_test.go:428-438 (IDE 열기)](vscode://file//Users/stagefive/kms/guard/internal/adapters/launcher/ag22_pty_output_test.go:428)

> [!note]- 세부 검증 실행 로그
> - `go vet ./...` & `gofmt -l <AG-22 Go 파일 12건>`: **PASS** (출력 0건)
> - `make lint-web`: **PASS** (`0 issues.`)
> - `make contract-check-web`: **PASS**
> - `make lint-frontend`: **PASS** (`vue-tsc --noEmit` + `eslint .` 0 오류)
> - `make contract-check-frontend`: **PASS** (`34 Vue files, 189 PLAN contract symbols verified`)
> - `go test -race ./internal/adapters/launcher/... ./internal/hub/handoff/... ./internal/adapters/web/... -run 'TestAG22|TestAPI_AG22|TestPTY|TestControl|TestPush'`: **PASS** (전 패키지 `ok`, data race 0건)
> - `cd web && NODE_OPTIONS='--localstorage-file=/tmp/vitest-ls.json' npx vitest run --pool=forks --poolOptions.forks.singleFork`: **PASS** (`24 passed (24)`, `219 passed (219)`)
> - `internal/adapters/web/dist/assets/index-WYyo4moG.js` 타임스탬프(`15:45:36`)가 최종 소스 수정(`15:45:26`) 이후임을 확인.

## 6. 다음 액션
- `PLAN`으로 최종 리뷰 승인 회신(`--to plan --type review`)을 발행합니다. `PLAN`에서 최종 완료 보고서 작성 및 운영자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
