# [AG-6] Stage 4 최종 시니어 코드·계약·디자인 토큰 감사 리뷰

- **리뷰 대상 티켓**: `hnd-20261210-7514e098` (`TEST(e3ab42a7) -> REVIEW(8edfe69a)`, Thread: `hnd-20261210-bb72eae6`)
- **기준 설계서 및 선행 리뷰**:
  - [`doc/task/20_ag6_web_ia_redesign_plan.md`](../task/20_ag6_web_ia_redesign_plan.md)
  - [`doc/task/20_ag6_web_ia_prototype.html`](../task/20_ag6_web_ia_prototype.html)
  - [`doc/review/ag6_web_ia_redesign_pre_review.md`](./ag6_web_ia_redesign_pre_review.md)
- **감사 대상 파일**:
  - **Backend (`internal/adapters/web/`)**: `contract/schema/{session,thread}.go`, `contract/service.go`, `internal/api/{session,thread}_handler.go`, `internal/service/{session,thread}_service.go`, `api_contract_test.go`, `internal/service/service_test.go`
  - **Frontend (`web/src/`)**: `contract/{schema,api,store,components}.ts`, `api/guardApi.ts`, `stores/{usePolicyStore,useThreadStore,useSessionStore,useEventSync}.ts`, `App.vue`, `components/layout/{AppShell,SidebarPane}.vue`, `components/session/{SessionListPane,SessionDetailPane}.vue`, `components/policy/PolicyCatalogPane.vue`, `components/thread/{ThreadListPane,ThreadDetailPane,MessageCard}.vue`, `components/ui/StatusBadge.vue`, 삭제 파일 2건(`ComposeModal.vue`, `PolicyRuleList.vue`), `components/ag6_ia_redesign.test.ts` 외 갱신 테스트
- **판정**: **최종 승인 (Approved — Critical/High/Medium/Low 결함 0건, 스레드 종료 가능)**

---

## 1. 결정론적 검증 결과 (Quality Gates)

| 검증 게이트 | 결과 | 세부 내용 |
| :--- | :---: | :--- |
| `make review-web` | ✅ PASS | `go vet` · `make lint-web` (`0 issues`) · `make contract-check-web` (`TestWebInternalContractSurface` AST/생성자 락 통과) · `go test -race` 전체 통과 |
| `make contract-check-frontend` | ✅ PASS | `vue-tsc --noEmit` + `web/scripts/contract-check.mjs` (`22 Vue files, 95 PLAN contract symbols verified`, 디자인 토큰·그림자 계약 위반 0건) |
| `make lint-frontend` | ✅ PASS | `vue-tsc --noEmit` + `eslint .` 경고/오류 0건 |
| `make test-frontend` | ✅ PASS | `vitest --run` 10개 테스트 파일, 66개 테스트 전량 통과 (`ag6_ia_redesign.test.ts` 신규 5개 시나리오 포함) |
| 폐지 용어 전수 스캔 (`rg`) | ✅ PASS | 프로덕션 UI 코드(`web/src/`, 비테스트) 내 `Blocked`, `차단 세션`, `Violations`, `위반`, `받은 편지함`, `스레드 닫기`, `새 메시지`, `라벨`, `ComposeModal`, `PolicyRuleList` 잔존 0건 |

---

## 2. 의미론적 코드 리뷰 및 계약 대조 감사

### 2.1 `.agents/rules/guard-review.md` 4대 감사 항목 점검

1. **임의 폴백 (Silent Fallback) 금지 — 이상 없음**
   - `session_service.go:135-153` (`GetWorkspacePolicies`): `s.policies == nil`일 때 `contract.ErrInvalidInput`을 반환하며, `LoadForWorkspace(ws)`의 결과(`Source`, `Warnings`, non-nil `Rules`)를 변조 없이 그대로 전달합니다.
   - `session_service.go:84-87` (`ListSessions`): `ActiveHandoffID`가 자식 메시지 ID인 경우 `effectiveRootID(msg)`로 `ActiveRootID`를 정확히 해석하고, 대상 메시지가 삭제·유실된 경우에는 `ActiveRootID`를 빈 문자열로 두어 프론트엔드(`SessionDetailPane.vue:163-173`)가 `404` 깨진 링크 대신 정적 텍스트만 표시하도록 처리했습니다.
   - `usePolicyStore.ts:12-23`: `api.getPolicies()` 오류를 삼키지 않고 `error` 상태에 기록하며 `PolicyCatalogPane.vue:116-121`에서 에러 배너로 노출합니다.
2. **에러 삼킴 및 규약 이탈 — 이상 없음**
   - `session_handler.go:53-67` (`handleGetWorkspacePolicies`) 및 `thread_handler.go:51-57`: `withRequestTimeout(r)`, `writeDomainError`, `writeJSON(http.StatusOK)` 패턴을 기존 핸들러와 100% 일관되게 준수합니다.
   - `App.vue:232-381`: 모든 사용자 액션 실패 시 `logActionError`를 통해 토스트와 `EventLogDrawer`에 구조화 로그가 남으며, 초기화 액션 로그도 `'세션 DENY 횟수를 초기화했습니다'`로 단일 용어 체계와 일치합니다.
3. **하드코딩 · 계약 우회 · 디자인 토큰 불변식 — 이상 없음**
   - 모든 신규/수정 Vue 컴포넌트가 `web/src/contract/components.ts`의 Props/Emits 타입을 직접 import해 `defineProps<...>()` / `defineEmits<...>()`로 소비하며, 신규 `usePolicyStore.ts`도 `AssertPolicyStoreContract` 컴파일 타임 락을 포함합니다.
   - 프로토타입 HTML에 있던 인라인 `style=` 및 `rgba()` 값이 Vue 구현에서는 모두 `web/src/styles/tokens.css`의 `@theme` 시맨틱 토큰 클래스(예: `PolicyCatalogPane.vue:182` `border-status-wait bg-status-wait-bg ring-1 ring-status-wait-border`)로 치환되었습니다.
4. **동시성 및 보안 — 이상 없음**
   - `GetWorkspacePolicies`의 경고 중복 제거(`emitPolicyWarningsIfChanged`)가 `s.warnMu` 뮤텍스로 보호되며 `go test -race`를 통과했습니다.
   - `NewRouter`의 `RequestID -> Recover -> Logging -> OriginCheck` 미들웨어 체인이 `GET /api/policies`에도 동일하게 적용됩니다.

### 2.2 AG-6 Acceptance Criteria 및 사전 리뷰 5건 반영 확인

| 검증 항목 | 결과 | 코드 근거 |
| :--- | :---: | :--- |
| **3-Axis 사이드바 & Compose/PolicyRuleList 제거** | ✅ | `SidebarPane.vue` (`핸드오프` / `활성 세션` / `설정 > 가드레일 정책`), `ComposeModal.vue`·`PolicyRuleList.vue` 삭제 완료 |
| **인라인 양방향 모드 필터 (`boxFilter` 유지)** | ✅ | `thread_service.go:523-542` (`groupHasMode`), `useThreadStore.ts:94-97` (`setModeFilter`), `ThreadListPane.vue:34-61` |
| **`SessionListPane` 및 0 세션 `guard run` 안내** | ✅ | `SessionListPane.vue:73-77`, 카드 클릭 시 `selectSession` → `SessionDetailPane` 전환 |
| **`SessionDetailPane` 로그 집중 & `DENY` 한정 `[rule_name]` 점프** | ✅ | `SessionDetailPane.vue:179-193` (`session.allowed_write_paths` 직접 표시), `263-271` (`isDenyDecision(ev.decision) && ev.rule_name`일 때만 정책 점프 버튼 노출) |
| **0 세션 상태 `GET /api/policies` & 내장 규칙·커스텀 모드 대응** | ✅ | `PolicyCatalogPane.vue:17-43` (커스텀 모드 동적 병합), `135-144` (`isMissingHighlightedRule` 내장 보호 규칙 안내 배너), `api_contract_test.go:716-755` |
| **상단 바 `승인 대기: N` / `DENY 세션: N` 정본 & 퀵 점프** | ✅ | `App.vue:48-50` (`violation_count > 0` 정본), `AppShell.vue:31-56` (`jumpPending`, `jumpDenySessions`) |
| **단일 용어 체계 전 화면 일괄 통일** | ✅ | `MessageCard.vue:44-55` (`승인 대기`/`전달 완료`/`반려됨`), `StatusBadge.vue:17-54`, `ThreadDetailPane.vue:45,63,86` (`진행 중`/`종료됨`/`종료`, `sender_violations > 0` 한정 노출), `SessionDetailPane.vue` (`DENY N`, `DENY 초기화`, `WORKING`/`IDLE`) |

---

## 3. 커밋·배포 참고 사항 (Non-Blocking Operational Note)

- 코드 결함은 **0건**입니다.
- `make build-web-full` 실행으로 `internal/adapters/web/dist/` 내 이전 해시 에셋(`index-Bq53Aox_.css`, `index-kBLgr_1z.js`)이 삭제되고 신규 빌드 에셋(`index-3DWP6zc5.css`, `index-BaAKr1JI.js`)으로 교체되었습니다. 저장소 `.gitignore` 설정에 따라 `internal/adapters/web/dist/assets/*`가 ignore 처리되어 있으므로, 커밋 시점에 임베딩 에셋 추적 정책에 맞춰 스테이징 여부만 확인하시면 됩니다.

---

## 4. 최종 결론

AG-6 Guard Web 3-Axis IA 재설계의 계약(Stage 1), 백엔드·프론트엔드 구현(Stage 2), 단위·통합 테스트(Stage 3)가 모두 설계 명세 및 Contract-First·디자인 토큰 불변식을 100% 충족합니다. 운영자께서 `hnd-20261210-bb72eae6` 스레드를 종료(`guard handoff close hnd-20261210-bb72eae6` 또는 웹 대시보드 `종료`)하셔도 됩니다.
