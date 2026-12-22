# AG-21 Stage 1 최종 리뷰 (코드 · DEF-AG21-1/2 · 테스트 감사)

- **티켓**: `hnd-20261222-ff31d870` (Thread: `hnd-20261222-066bb03b`)
- **판정**: **APPROVED** (전 단계 구현·결함 수정·회귀 및 경계 검증 통과)
- **선행 문서**:
  - [`doc/task/29_ag21_execution_step_trail_plan.md`](../task/29_ag21_execution_step_trail_plan.md)
  - [`doc/review/ag21_stage0_pre_review.md`](./ag21_stage0_pre_review.md)
  - [`doc/review/ag21_stage1_code_review.md`](./ag21_stage1_code_review.md)

---

## 1. 결정론적 검증 결과 (`make review-web` + Frontend)

| 게이트 | 결과 | 비고 |
| :--- | :--- | :--- |
| `make lint-web` | PASS | `0 issues.` |
| `make contract-check-web` | PASS | `contract_lock` 통과 |
| `go test -race ./internal/adapters/web/...` | PASS | `web`(5.289s), `middleware`(1.028s), `service`(1.477s), `storage`(1.258s) 전 패키지 통과 |
| `make lint-frontend` | PASS | `vue-tsc --noEmit`, `eslint .` |
| `make contract-check-frontend` | PASS | 32 Vue files, 185 PLAN contract symbols verified |
| `make test-frontend` | PASS | **22 test files, 191 tests passed** (`ag21_execution_trail.test.ts` 8건 포함) |

---

## 2. QA 발견 결함(`DEF-AG21-1/2`) 수정 감사

1. **`DEF-AG21-1` (`pipeline_builder.go:270-311`, `findGateMatchedByTicket`)**:
   - 기존에는 동일 모드(`in.HasGate && in.Gate.Applicable`)일 때만 티켓 단위 관문 귀속이 동작했으나, `findGateMatchedByTicket`으로 전 관문 중 `g.Applicable == true`인 항목의 `InvalidatedByTicketID`(우선) → `SatisfiedByTicketID`를 매칭하도록 개선.
   - 비적용(`Applicable: false`) 관문의 오탐을 차단하고, `REVIEW` 등 크로스-모드 무효화 티켓을 정확히 귀속시킴.
2. **`DEF-AG21-2` (`ThreadDetailPane.vue:82`)**:
   - 기존 `watch(() => [props.thread?.root_id, props.initialFocusStage] as const, ...)`가 매 렌더마다 새 배열 참조를 반환해 SSE 갱신 시 `focusedStepKey`와 Level 3 아코디언 상태를 불필요하게 초기화하던 버그를 `watch([() => props.thread?.root_id, () => props.initialFocusStage], ...)`로 정확히 수정.

---

## 3. 테스트 품질 · 모범 사례 감사

운영자 지시 기준(예외/경계 케이스 충실성, 에러 무시·하드코딩·임의 값 없음, 모범 사례 준수) 점검 결과:

- **무결성**:
  - `ag21_execution_trail_test.go`: 에러 무시, `t.Skip`, 하드코딩 우회 없음. 실패 시 `t.Fatalf`/`t.Errorf`와 간결한 헬퍼(`getDetailOrFail`, `assertStepMeta`, `assertWindowBounds`)로 구성됨.
  - `ag21_execution_trail.test.ts`: `try/catch` 삼킴, `.skip`/`.only`/`.todo`, 과도한 모킹 없음. 전 테스트 `try/finally` 언마운트 정리, `scrollIntoView` 원복 보장, non-null 단언 전 존재 단언/길이 단언 준수.
  - `ag19_pipeline_api_test.go` · `ag19_pipeline_service_test.go`: AG-21 시간순 트레일 계약에 맞게 정직하게 갱신됨(최신 스텝 조회, 미실행 `idle` 슬롯 미생성, 멀티 Vault 격리 유지, 활성 vs 과거 세션 분리).
- **경계·예외 케이스 커버리지**:
  - 12스텝 왕복 루프 + 동일 `CreatedAt` 시 `ID ASC` 정렬 타이브레이크
  - 브로드캐스트(`ALL`/`all`/`""`) `pending_approval` · `Escalation` · `sent` · 과거 미승인 `step-1` 포커스 유지
  - 반려 4분기(미해소 `blocked`+`RejectReason`, 동일 모드 재시도 `"반려 후 재시도됨"`, 타 모드 후속 진행 `"반려됨 (후속 진행)"`, 종료 `"반려됨 (종료)"`)
  - 과거 스텝 실시간 세션 비누출(`unobserved`), 크로스-모드 관문 무효화 귀속, 비적용 관문 오탐 방지
  - `ListThreads` 20스텝 윈도우링 경계(`20` / `21` / `25`) vs `GetThread` 전체 반환 및 경량화 누출 없음
  - `HUMAN` 이후 재오픈 트레일(`[plan, human, plan, dev]`), 미지 발신 세션 `unknown` 폴백
  - 프론트엔드: 동일 모드 `step_id` 충돌 방지, `totalSteps=25` + `maxVisibleSteps=5` → `+20` `expandTrail`, `hasHiddenAttention`(숨김 `blocked`/숨김 `wait`/노출 `blocked` 대조군), jsdom `scrollIntoView` 미정의 가드·호출 스파이, `ThreadListPane` 5/4 축약 및 구형 1~2스텝 폴백, `ThreadDetailPane` 과거 `HUMAN` 인스펙션·SSE 과거 포커스 유지·삭제 시 복구, `StageInspector` `#N`/배지/`incoming`-`outgoing`/`reject_reason`.

---

## 4. 비차단 참고 사항 (P2 — 본 판정 비차단)

- `pipeline_builder.go`: `findGateMatchedByTicket`이 `stepPrimaryMessage` 기준이므로, 무효화를 유발한 최신 메시지(`m4`)가 tail 수신 스텝(`#5 DEV`, `outgoingMsg == nil`)에도 `incoming`으로 공유될 때 `#4 REVIEW`와 `#5 DEV` 양쪽에 동일 `GateInvalidated` 표시 가능.
- `ag21_execution_trail.test.ts`: 과거 스텝 포커스 유지 및 삭제 복구는 검증되었으나, 최신 스텝(`step-4`) 열람 중 새 스텝(`step-5`) 추가 시 자동 추적(`wasViewingLatest`) 단언은 미포함(초소규모 참고).
- 선행 코드 리뷰 이월 참고: 과거 `HUMAN` 에스컬레이션과 현재 `DENY` 공존 시 `attention_reason`/`focus_step_id` 불일치 가능, `hasLaterRetryBySameMode`의 타겟 모드 미구분.

> **결론**: `AG-21` Stage 0~Stage 1 전 단계 구현·결함 수정·회귀 및 경계 검증이 완료되었습니다. `PLAN`에서 최종 완료 보고 및 티켓 종료 승인을 진행해 주십시오.
