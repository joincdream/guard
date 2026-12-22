# AG-19 외부 버튼 3곳 대비 수정 및 전수 QA 최종 리뷰

- **티켓**: `hnd-20261222-7a3ef122` (Thread: `hnd-20261221-33ef092f`)
- **검토 대상**: `web/src/components/thread/MessageCard.vue`, `web/src/components/layout/AppShell.vue`, `web/src/components/thread/ThreadListPane.vue`, `web/src/components/ui/ActionButton.test.ts`
- **이전 리뷰**: [`ag19_action_button_final_review.md`](./ag19_action_button_final_review.md)
- **판정**: **APPROVED** (대상 범위 내 차단 결함 없음 · 이전 P1/P2 3건 및 테스트 보완 권고 전량 해소 확인)

---

## 1. 결정론적 검증 결과

| 게이트 | 결과 | 비고 |
| :--- | :--- | :--- |
| `make contract-check-frontend` | PASS | 32 Vue files, 185 PLAN contract symbols verified |
| `make lint-frontend` | PASS | `vue-tsc --noEmit`, `eslint .` |
| `make test-frontend` | PASS | 21 test files, 183 tests passed (`ActionButton.test.ts` 13건 포함) |
| 정적 토큰 전수 점검 (`grep`) | PASS | `web/src/**/*.{vue,ts}` 내 `bg-action-*`/`text-fg-inverse`/`text-fg-on-accent` 9개소 전수 정합, 불일치 **0건** |

---

## 2. 외부 버튼 3곳 수정 감사

| 이전 항목 | 위치 | 변경 내용 | 검증 |
| :--- | :--- | :--- | :--- |
| **P1** | `web/src/components/thread/MessageCard.vue:556` | `text-fg-primary` → `text-fg-inverse` | 라이트(`#fff`/`#111827`)·다크(`#0d1117`/`#e6edf3`) 고대비 해소 |
| **P2** | `web/src/components/layout/AppShell.vue:229` | `text-fg-inverse` → `text-fg-on-accent` | 다크 `#fff`/`#da3633` ≈ **4.61:1** (WCAG AA 충족) |
| **P2** | `web/src/components/thread/ThreadListPane.vue:306-310`, `451-455` | 공통 `text-fg-inverse` 제거 후 분기별 지정(`blocked`: `text-fg-on-accent`, 일반: `text-fg-inverse`) | `진행 중`·`승인 대기` 양쪽 CTA 정합 및 상태 전환 잔류 없음 |

- `web/src/` 전체에서 `ActionButton.vue` 포함 액션 토큰 사용처 9곳이 모두 정본 대비 규칙을 준수함을 정적 검색으로 확인했습니다.

---

## 3. 테스트 품질·모범 사례 감사 (`ActionButton.test.ts`, 13개 케이스)

운영자 지시 기준(예외/경계 케이스 충실성, 에러 무시·하드코딩·임의 값 없음, 모범 사례 준수) 점검 결과:

- **무결성**: 에러 무시(`try/catch` 삼킴), `.skip`/`.only`/`.todo`, 하드코딩 우회, 과도한 모킹 없음.
- **이전 리뷰 P2 보완 권고 전량 반영 확인**:
  1. 활성 상태 `click` 1회 방출 양성 대조군 추가 및 `wrapper.emitted('click')` 사용.
  2. `loading=true`/`false` 시 `.animate-spin` 스피너 토글 및 슬롯 텍스트 유지 단언.
  3. `ghost` 변형 기대 클래스(`bg-transparent`, `hover:bg-surface-hover`, `text-fg-secondary`, `hover:text-fg-primary`, `border-border-strong`) 명시 단언.
  4. `assertNoContrastTokenMismatch`의 `bg-action-primary`+`text-fg-primary` 및 `hover:bg-action-*`+`hover:text-*` 불일치 검사 확장.
  5. 전 테스트 `try/finally` 언마운트 정리, non-null 단언(`!`) 전 `expect(...).toBeDefined()` 선행, 테스트명(`focus ring`) 정합성 수정.
- **회귀·경계 케이스**: `MessageCard`(지시어 신규 추가/프리셋 편집 양 경로), `AppShell`(`strict_hitl=true` → 해제 확인 → `false` 복귀), `ThreadListPane`(`진행 중`/`승인 대기` 양 뷰 + `blocked`→`wait` 강등 전환) 및 추가 12개 컴포넌트 전수 점검 통과.

---

## 4. 이월 비차단 참고 사항 (본 판정 비차단)

- **[P2]** `web/src/styles/tokens.css:127` 다크 모드 `--color-action-approve-hover: #2ea043`과 `#ffffff` 대비 ≈ **3.37:1** (기존 토큰 값, 필요 시 별도 조정 검토).
- **[P2]** `web/src/components/ui/ActionButton.vue` `disabled` 상태의 `hover:` 클래스에 `enabled:` 가드 미적용.
- **[위생]** `ActionButton.test.ts` `FIX #2`에서 `hotlBtn` 클릭 후 `해제 확인` 텍스트 전환 단언은 생략됨(초소규모 참고).
- **[위생]** `internal/adapters/web/dist/index.html`은 새 해시 자산을 가리키나 `.gitignore:6:dist/`로 새 자산이 추적 제외되고 구 추적 자산이 삭제 상태로 남는 기존 저장소 구성 특이점.
