# AG-19 Stage 2 최종 리뷰 리포트 (코드 · 테스트 품질 감사)

- **검토 대상 티켓**: `hnd-20261221-8aa90389` (`TEST → REVIEW`, Thread: `hnd-20261221-33ef092f`)
- **검토 기준**: [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](../task/28_ag19_hotl_pipeline_ui_plan.md) (v2.2), [`doc/review/ag19_stage2_code_review.md`](./ag19_stage2_code_review.md)
- **검토 일시**: 2026-12-22
- **최종 판정**: **`APPROVED`** (AG-19 Stage 1·2 전 단계 구현 · QA · 회귀 검증 전량 통과 — PLAN 최종 완료 보고 진행 가능)

---

## 1. 결정론적 품질 게이트 검증 결과

| 게이트 / 명령 | 결과 | 상세 |
| :--- | :---: | :--- |
| `make review-web` | **PASS** | `lint-web` 0 issues · `contract-check-web` PASS · `go test -race ./internal/adapters/web/...` PASS · `contract-check-frontend` (32 Vue files, 185 PLAN contract symbols, 토큰 위반 0건) |
| `make lint-frontend` | **PASS** | `vue-tsc --noEmit` + `eslint` 0 errors |
| `make test-frontend` | **PASS** | **20/20 파일 · 170/170 테스트 전량 통과** (Stage 1 15건 + Stage 2 13건 + 기존 18개 회귀 스위트 전량 통과) |

---

## 2. 테스트 품질 · 모범 사례 감사 결과

### 2.1 정상 · 예외 · 경계 케이스 커버리지 (충분)
- **Stage 2 UI 단위·통합 테스트** ([`ag19_stage2_ui.test.ts`](../../web/src/components/ag19_stage2_ui.test.ts), 928줄 · 13개 스위트):
  - **3유형 CTA 분기 (`DecisionSummaryCard.vue`)**:
    - Type 1(`agent_handoff`): `auto_apply` 프리셋 자동 채움, `isDirty` 기반 SSE/프리셋 갱신 덮어쓰기 방지, 공백 + `saveAsDefault` 빈 프리셋 저장 차단, 2001-rune 이모지 경계 차단, `targetMessage.id` 전환 리셋, 비구체 경로(`to=all/ALL/*`, 모드 누락) `saveAsDefault` 비활성화(**S2-DEF-1** 고정).
    - Type 2(`final_report`): 지시어 기본 접힘, 전역 와일드카드(`*->*`) `auto_apply` 무시(오작동 Wakeup 방지), `+N건 추가 대기` 배지, `approveAndClose` vs 빈 `확인만 처리`, 추가 지시 토글 및 2001-rune 검증, 메시지 전환 시 재접힘.
    - Type 3(`escalation` · `USER` 대문자 별칭 포함): 와일드카드 무시, 공백 시 주 버튼 비활성화, 수동 확인 빈 코멘트 전달, 2001-rune 차단, 결정 입력 후 회신 검증.
    - 거짓 확실성 방지: 타 스레드(`root-B`)로 전환된 발신 세션에서 `DENY 0건` / 타 스레드 `DENY 3` 대신 `미관측` 표기 확인.
  - **`StageInspector` & `ThreadDetailPane`**: 2-Track 가드레일(`unobserved`, `rule_name` 딥링크), `AttemptCount > 1`, `References` 프리뷰, `HUMAN` 포커스 중복 제거, 타 단계 탐색 중 `DecisionSummaryCard` 유지, Level 3 기본 접힘/모두 펼치기/스레드 전환 리셋, 종료 스레드 승인 카드 억제, 다중 `pending_approval`의 입력 순서 무관 최신 선택(`created_at DESC` → `updated_at DESC` 동점 처리, **S2-DEF-2** 고정).
  - **복합 액션 오류 복구 (`App.vue:handleApproveAndClose`)**: `approveMessage` 실패 시 `closeThread` 미호출 및 `approveMessage` 성공 후 `closeThread` 실패 시 안전한 복구 양방향 검증.
  - **`SessionEventAccordion` & `PolicyCatalogPane`**: 연속 `ALLOW` 독립 그룹 접힘 vs 대소문자 무관 `DENY` 상시 펼침·규칙 딥링크(`ALLOW` 규칙 비클릭), 세션 전환 시 `:key="session.id"` 아코디언 초기화, 정책 4탭 분리 및 `highlightRuleName` / 헤더 `WF v2` 동일 탭 재점프 검증.

### 2.2 억지 통과 · 에러 무시 · 하드코딩 점검 (이상 없음)
- **레거시 테스트 5개 파일 갱신 감사** (`App.test.ts`, `ag14_inline_approve.test.ts`, `ag3_toast_log.test.ts`, `ag6_ia_redesign.test.ts`, `ag9_approve_comment.test.ts`):
  - 모든 수정은 Stage 2 의도된 UI 변화(Level 3 `메시지 타래 원문` 펼침, `접근 규칙` 서브탭 전환, `DecisionSummaryCard` 인라인 textarea 및 `승인 및 DEV로 전달` CTA)에 맞춘 정당한 셀렉터 갱신이며, 핵심 동작 단언 약화나 에러 무시 없음.
- **QA 결함 수정분 감사** (`S2-DEF-1` `DecisionSummaryCard.vue`, `S2-DEF-2` `ThreadDetailPane.vue`):
  - 최소·정석 변경으로 반영되었고, 하드코딩 우회·에러 삼킴·동시성/상태 누수·토큰 계약 위반 없음, SPA 임베드 에셋(`internal/adapters/web/dist/`) 동기화 완료.

---

## 3. 결론 및 다음 단계
- **AG-19 Stage 1 및 Stage 2 전 단계가 설계서(v2.2)·계약·품질 게이트를 100% 충족하므로 최종 승인(`APPROVED`)**합니다.
- 총괄 기획자인 `PLAN`으로 회신하여 최종 완료 보고서 작성 및 사용자 종료 승인 요청(`--to human --type review`)을 진행하십시오.
