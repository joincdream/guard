# AG-19 Stage 1 최종 리뷰 리포트 (코드 · 테스트 품질 감사)

- **검토 대상 티켓**: `hnd-20261221-aa09fd31` (`TEST → REVIEW`, Thread: `hnd-20261221-33ef092f`)
- **검토 기준**: [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](../task/28_ag19_hotl_pipeline_ui_plan.md) (v2.2), [`doc/review/ag19_stage1_code_review.md`](./ag19_stage1_code_review.md)
- **검토 일시**: 2026-12-22
- **최종 판정**: **`APPROVED`** (Stage 1 구현 · QA 8건 결함 수정 · 회귀/경계 테스트 전량 통과 — PLAN 최종 보고 또는 Stage 2 진행 가능)

---

## 1. 결정론적 품질 게이트 검증 결과

| 게이트 / 명령 | 결과 | 상세 |
| :--- | :---: | :--- |
| `make review-web` | **PASS** | `lint-web` 0 issues · `contract-check-web` PASS · `go test -race ./internal/adapters/web/...` PASS · `contract-check-frontend` (29 Vue files, 185 PLAN contract symbols, 토큰 위반 0건) |
| `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint` 0 errors |
| `make test-frontend` | **PASS** | **19/19 파일 · 157/157 테스트 전량 통과** (신규 `ag19_pipeline_ui.test.ts` 15건 포함) |

---

## 2. 테스트 품질 · 모범 사례 감사 결과

### 2.1 정상 · 예외 · 경계 케이스 커버리지 (충분)
- **Go 서비스 단위 테스트** ([`ag19_pipeline_service_test.go`](../../internal/adapters/web/internal/service/ag19_pipeline_service_test.go)):
  - 6단계 상태 우선순위(`blocked > invalidated > paused > running > passed > idle`), 중간 승인 대기(`PLAN→DEV`), 에스컬레이션 생애주기(활성 vs 해결), 종료 스레드(`closed`) 라이브 상태 억제, 반려 단계 복구/고정, `ListThreads` 경량성 vs `GetThread` 상세(`unobserved`·`AttemptCount`·`SensitiveBoundary`), Open 정렬, 에러 전파(`sessions.ListActive` 및 `buildSessionMsgRootMap`의 `ErrNotFound` vs DB 오류) 전량 검증.
  - 적대적·2차 경계 테스트로 실제 결함 8건(`DEF-1~8`)을 도출·고정: `closed` 스레드 `HasEscalation` 정리(DEF-1), `To.Mode="all"`·`SessionID` 전용 승인 대기 노출(DEF-2), `!Applicable && Satisfied` 관문 거짓 충족 방지(DEF-3), 미바인딩 수신 세션 과거 `ViolationCount` 격리 + 바인딩 세션 역방향 회귀 검증(DEF-4), 전체 메시지 `Targets` 민감 경계 누적 및 `./` 정규화 중복 제거(DEF-5·8), `To.SessionID` 유래 커스텀 모드 삽입(DEF-7).
- **Go HTTP/SQLite 통합 테스트** ([`ag19_pipeline_api_test.go`](../../internal/adapters/web/ag19_pipeline_api_test.go)):
  - 실제 SQLite WAL · `SessionManager` · `Coordinator` · HTTP 핸들러 기반 파이프라인 생애주기 및 멀티 Vault 격리(Vault A 커스텀 모드 `sec`의 Vault B 비누출) 검증.
  - `t.TempDir()`, `t.Setenv("HOME", t.TempDir())`, `t.Cleanup(store.Close)`로 완전 격리.
- **프론트엔드 UI 테스트** ([`ag19_pipeline_ui.test.ts`](../../web/src/components/ag19_pipeline_ui.test.ts)):
  - `PipelineGraph` 6상태·`! HUMAN` vs `✕ DEV`·`aria-label`·`interactive=false`·빈 배열·XSS 무해화, `ThreadListPane` 2그룹 분리·노드 클릭 이벤트 전파 차단(1회 발행)·레거시 `pipeline` 누락 폴백·`승인 대기` 박스 일관성·필터 전환, `AppShell` 비대칭 1클릭 잠금 / 3초 2단계 해제(`vi.useFakeTimers`)·외부 SSE 해제 동기화·언마운트 타이머 정리·`strict_hitl=true` 시 `HOTL` 라벨 유지(DEF-6)·`trustPolicy=null`, `App.vue` 라이트 기본/다크 영속화 및 노드 클릭 드릴다운 전량 검증.

### 2.2 억지 통과 · 에러 무시 · 하드코딩 점검 (이상 없음)
- **레거시 테스트 수정분 감사** (`App.test.ts`, `ag11_hitl_hotl.test.ts`, `ag12_sidebar_and_routing_ux.test.ts`, `ag6_ia_redesign.test.ts`):
  - 모든 수정은 AG-19 Stage 1의 의도된 UI 스펙 변화(2그룹 카운트 헤더, 2단계 `Strict HITL` 해제, `개입 N` 점프 버튼, 파이프라인 보드)에 맞춘 정당한 단언 갱신이며, 핵심 동작 검증을 약화시키거나 에러를 무시한 사례 없음.
- **QA 결함 수정 프로덕션 코드 감사** (`pipeline_builder.go`, `AppShell.vue`, `ThreadListPane.vue`):
  - `DEF-1~8` 수정 모두 최소·정석 변경으로 반영되었고 하드코딩 우회·에러 삼킴·동시성/타이머 누수·멀티 Vault 격리 결함 없음.

---

## 3. 결론 및 다음 단계
- AG-19 Stage 1 구현·QA·회귀 검증이 설계서(v2.2) 및 계약을 100% 충족하므로 **최종 승인(`APPROVED`)**합니다.
- `PLAN`은 Stage 1 완료 보고 또는 Stage 2 위임을 진행하십시오.
