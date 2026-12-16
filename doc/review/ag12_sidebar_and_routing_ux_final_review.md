# [AG-12] 사이드바 활성 세션 ID 정리 및 스레드 목록 `From → To` 시인성 개선 최종 리뷰 리포트 (Phase 4)

- **Jira 티켓**: `AG-12` — `[Guard Web] 사이드바 활성 세션 ID 정리 및 스레드 목록 핸드오프 라우팅(From→To) 시인성 개선`
- **스레드 ID**: `hnd-20261216-cca1e422`
- **대상 핸드오프**: `hnd-20261216-eec9258c` (`TEST(7716d21b)` → `REVIEW(15c856f0)`)
- **검토 일시**: 2026-12-16
- **기준 문서**: `doc/task/23_ag12_sidebar_session_and_thread_routing_ux_plan.md`, `doc/okf/contracts-and-design.md`, `.agents/rules/guard-review.md`
- **운영자 지시어**: *"정상케이스 뿐만 아니라 예외/경계 케이스도 충분히 테스트 했는지 검토해주세요. 테스트를 억지로 통과시키기 위한 에러무시, 하드코딩, 임의 값 사용 등이 없어야 합니다. 테스트 모범 사례에 따라서 이루어졌는지 확인해주세요."*
- **최종 판정**: **최종 승인 (`FINAL APPROVED` — 심각도별 결함 0건 · 전체 결정론적 게이트 및 126/126 테스트 통과)**

---

## 1. 결정론적 품질 게이트 검증 결과

| 검증 항목 | 실행 명령 | 결과 | 비고 |
| :--- | :--- | :---: | :--- |
| **Web 전체 결정론적 리뷰** | `make review-web` (`vet` + `lint-web` + `contract-check-web` + `go test -race` + `contract-check-frontend`) | **PASS** | `0 issues`, Go `-race` 전량 통과, 25개 Vue 파일 · 112개 PLAN 계약 심볼 · 디자인 토큰 위반 0건 |
| **Frontend 타입 · ESLint** | `make lint-frontend` (`vue-tsc --noEmit` + `eslint .`) | **PASS** | 오류·경고 0건 |
| **Frontend 단위 · 통합 테스트** | `make test-frontend` (`vitest --run`) | **PASS** | 15개 테스트 파일 / 126개 테스트 전량 통과 (`ag12_sidebar_and_routing_ux.test.ts` 12개 포함) |
| **SPA 임베드 번들 동기화** | `internal/adapters/web/dist/assets/` | **PASS** | 신규 빌드 산출물(`index-D1SMLT8H.css`, `index-rVWTqtlD.js`) 및 `index.html` 갱신 확인 |

---

## 2. 의미론적 코드 리뷰 (`git diff` ↔ 설계서 대조)

1. **순수 헬퍼 함수 (`web/src/utils/format.ts`)**:
   - `parseTimestampMs()`: 공백 트림·빈 문자열·`NaN`을 `null`로 안전 분기하며, Epoch 0(`1970-01-01T00:00:00Z`, `0`)을 누락 값으로 오인하지 않음.
   - `buildSidebarSessionLabels()`: 모드 공백·대소문자 정규화(`UNKNOWN` 폴백), 단일 세션 시 번호 생략, 복수 세션 시 원본 배열을 변이하지 않고 `[...group].sort(...)`로 `created_at` epoch ms 오름차순 → 파싱 불가 타임스탬프 후순위 → `id.localeCompare` 결정적 순번(`#1`, `#2`)을 부여함.
   - `formatSessionTooltip()`: `pid > 0`일 때만 `(PID <pid>)`를 붙이고, `pid <= 0` 또는 빈 `id`를 안전 처리함.
2. **사이드바 컴포넌트 (`web/src/components/layout/SidebarPane.vue`)**:
   - `sessionLabels` computed 조회로 hex 세션 ID 노이즈를 제거하고, `v-for="sess in sessions"` 렌더링 순서와 `DENY`/`WORKING`/`IDLE` 표시, `selectSession(sess.id)` 클릭 동작을 유지함.
   - 각 버튼에 `:title="formatSessionTooltip(sess)"`를 부착해 원본 ID·PID 접근성을 보존함.
3. **스레드 목록 컴포넌트 (`web/src/components/thread/ThreadListPane.vue`)**:
   - 행 DOM 순서를 `[상태 배지(w-20)] → [From → To 라우팅 필(w-36 sm:w-40, 항상 표시)] → [제목(flex-1 truncate)] → [메시지 수] → [root_id(hidden md:inline)]`로 설계서 §2.2와 1:1 일치하게 구현함.
   - `routingTargetClass(thread)`가 `StatusBadge` 조건 분기(`has_pending_approval` → `closed` → `open`)와 정확히 일치하여 3단계 시맨틱 톤(`text-status-wait` / `text-fg-secondary` / `text-status-info`) 정합성을 보장함.
   - 원시 색상, 인라인 `style=`, 임의 대괄호 값(`[...]`), `<style>` 블록 위반 0건.
4. **에러 무시 · 하드코딩 · 계약 우회**:
   - `web/src/contract/**` 및 백엔드 변경 없음(설계서 Out of Scope 준수). 임의 폴백·에러 삼킴·테스트 전용 하드코딩 0건.

---

## 3. 테스트 품질 및 모범 사례 감사 (운영자 지시어 집중 점검)

### 3.1 정상 · 예외 · 경계 케이스 커버리지 (`web/src/components/ag12_sidebar_and_routing_ux.test.ts`, 12개 테스트)
- **순수 함수 (6건)**:
  - 정상: 모드당 단일 세션(`plan`/`DEV`/` test `/`Review`), 빈 배열 `[]`, 복수 세션 3종 입력 순서(`original`/`reversed`/`rotated`) 불변성 및 원본 배열 비변이(`in-place mutation` 없음) 검증.
  - 경계/예외: 타임존 오프셋(`+09:00` vs `Z`) + 소수점 초 자릿수(`.123Z`/`.5Z`/`.999Z`) 혼재, 동일 epoch ms 타이브레이크(`id` 오름차순), 파싱 불가(`'not-a-timestamp'`)·공백(`'   '`) 타임스탬프 후순위, 전체 파싱 불가 정렬, **Epoch 0 (`1970-01-01T00:00:00Z`) falsy 오인 방지**, 빈 모드(`UNKNOWN`, `UNKNOWN #1/#2`) 및 커스텀 모드(`SEC`), `formatSessionTooltip`의 `pid > 0` / `pid === 0` / `pid < 0` / 빈 `id` / 빈 `mode`.
- **`SidebarPane.vue` (3건)**:
  - 단일 모드 hex ID 미노출 + `title` 원본 ID·PID 검증 + 클릭 시 전체 ID emit.
  - 동일 모드 복수 세션: 신규→구순 역순 입력 시 DOM 순서 보존(`DEV #2` → `DEV #1`), SSE 재정렬 시 번호 고정, `selectedSessionId` 단일 하이라이트, 세션 1개 종료 시 `#` 접미사 제거(`DEV`), `DENY`/`WORKING`/`IDLE` 유지.
  - 보안/예외: 세션 ID에 `<img src=x onerror=...>` XSS 페이로드 주입 시 텍스트 이스케이프 및 `UNKNOWN` 안전 렌더링 검증.
- **`ThreadListPane.vue` (3건)**:
  - 행 직접 자식 DOM 순서 5단계 검증, 라우팅 필 비숨김(`hidden: false`) 및 디자인 토큰 클래스·툴팁·`selectThread` emit 검증.
  - 3단계 시맨틱 수신 톤(`pending=wait`, `open=info`, `closed=secondary`) + 경계 케이스 **`closed + has_pending_approval=true`**에서 상태 배지·수신 톤 1:1 정합성 검증.
  - 노드 모드 누락 시 `session_id` 8자 폴백 + 전체 툴팁, 빈 노드(`{}`) 폴백 시 레이아웃 유지 검증.

### 3.2 기존 회귀 테스트 정비 적절성 (`App.test.ts`, `ag4_activity.test.ts`, `ag6_ia_redesign.test.ts`)
- 사이드바 hex 세션 ID 제거에 따라 버튼 탐색 기준을 `btn.text().includes(sessionId)`에서 `(btn.attributes('title') ?? '').includes(sessionId)`로 정당하게 정비했으며, `App.test.ts`에서는 추가로 버튼 본문에 `'DEV'`만 표시되고 `'dev-01'`은 미노출됨을 명시 단언함.

### 3.3 테스트 무결성 및 모범 사례 준수 여부
- **에러 무시 / 하드코딩 / 임의 값 우회**: 0건 (`try/catch` 무시, 거짓 양성 단언, 테스트 스킵 없음).
- **모범 사례**: 공용 팩토리(`makeSession`, `makeOverview`, `makeThread`)로 중복 최소화, 모든 마운트 테스트에서 `wrapper.unmount()` 수행, 명확한 Arrange-Act-Assert 구조.

---

## 4. 발견된 결함

- **Critical / High / Medium / Low**: **0건**

---

## 5. 운영자 후속 조치 안내

- 핸드오프 스레드 종료 (운영자 전용 명령 또는 `guard-web` UI):
  ```bash
  guard handoff close hnd-20261216-cca1e422
  ```
