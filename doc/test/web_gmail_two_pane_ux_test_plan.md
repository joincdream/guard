# [web_gmail_two_pane_ux_test_plan.md] `guard-web` Gmail형 2단 레이아웃 및 라벨-세션 통합 UX 테스트 계획서

- **작성일**: 2026-12-05
- **연관 핸드오프**: `hnd-20261204-6e5f9dd9` (`root=hnd-20261204-9aaecd92`)
- **참조 설계서**: [web_gmail_two_pane_ux_plan.md](../task/web_gmail_two_pane_ux_plan.md)
- **참조 계약**: [components.ts](../../web/src/contract/components.ts)
- **테스트 대상 파일**:
  - `web/src/stores/stores.test.ts`
  - `web/src/App.test.ts`

---

## 1. 테스트 목적 및 전략

### 1.1 목적
기존 3단 레이아웃(`사이드바 | 360px 스레드 목록 | 스레드 상세`)과 좌측 `활성 세션` 중복 섹션을 제거하고 도입된 **Gmail형 2단 레이아웃(`사이드바 | 우측 단일 메인: list ↔ thread ↔ session`)** 및 **라벨-세션 통합 UX**가 설계서 5절 수용 기준과 컴포넌트 계약을 충족하는지 블랙박스 방식으로 검증한다.

### 1.2 단언 품질 원칙 (리뷰 회귀 방지)
1. **스코프 한정 단언**: `wrapper.text()` 전체 검색 대신 `aside`(좌측 사이드바), `h2` 및 인접 카운트 요소(뷰 헤더), `main`(우측 단일 메인) 등으로 DOM 스코프를 좁혀 허수 통과를 방지한다.
2. **에러 회피 금지**: `.catch(() => undefined)`로 예외를 삼키지 않고 `resolves.toBeUndefined()`와 구체적 오류 메시지(`toContain(...)`)를 검증한다.
3. **스테일 데이터 착시 방지**: API 실패 후 복구 테스트에서는 초기 fixture와 다른 제목의 신규 스레드를 반환하도록 모킹해 실제 목록 갱신을 검증한다.
4. **중복 요소 부재 검증**: 제거된 UI(3단 `.w-thread-list`, 좌측 `활성 세션` 섹션, 상단 가로 모드 바)가 DOM에 잔존하지 않음을 개수(`toHaveLength(1)` / `exists() === false`)로 검증한다.

---

## 2. 기존 테스트 영향도 분석

| 대상 파일 | 기존 TC | 상태 | 사유 및 조치 |
| :--- | :--- | :--- | :--- |
| `stores.test.ts` | `TC-FE-STR-01 ~ 06` | 유지 | 스토어 계약(`schema.ts`, `api.ts`, `store.ts`) 무변경 |
| `stores.test.ts` | `TC-FE-STR-01d` | **신규** | 상세 로드 실패(`selectThread`, `selectSession`) 시 로딩 복구·에러 기록 검증 |
| `App.test.ts` | `TC-FE-UI-01 ~ 04, 06 ~ 08` | 유지/소폭 보정 | 2단 전환 후에도 스레드 클릭→상세 액션 흐름 동일 (단, 목록 버튼 탐색 스코프 정합성 확인) |
| `App.test.ts` | `TC-FE-UI-05` | **보정** | 세션 진입점이 좌측 사이드바에서 목록 상단 세션 칩 스트립으로 이동 |
| `App.test.ts` | `TC-FE-UI-09` | **갱신** | 2단 구조, 좌측 `활성 세션` 미존재, 라벨 활성 점 3상태(비활성/활성/차단) + 세션 수 검증 |
| `App.test.ts` | `TC-FE-UI-10` | **보정** | 라벨 버튼에 세션 수가 함께 렌더링되므로 사이드바 스코프 탐색으로 보정 |
| `App.test.ts` | `TC-FE-UI-11` | **재설계** | 목록 상단 세션 칩 스트립 필터링(메일함=전체 / 라벨=해당 모드) + 세션 상세 전환 + `← <뷰 이름>` 복귀 |
| `App.test.ts` | `TC-FE-UI-12` | **재설계** | 좌측 `활성 세션` 접기/펼치기 삭제 → 1행 1스레드 상세 전환 + `이전`/`다음` 이동 + `← <뷰 이름>` 복귀로 교체 |
| `App.test.ts` | `TC-FE-UI-13` | 유지/보강 | 빈 목록(`threads: []`) 0건 헤더 표시 + 세션 스트립 일관성 확인 |
| `App.test.ts` | `TC-FE-UI-14` | **재설계** | 3-상태 단일 선택 규칙(상세→좌측 메일함/라벨 클릭 시 목록 복귀, 세션 상세→새 메시지 발송 시 스레드 상세 전환) |
| `App.test.ts` | `TC-FE-UI-15` | **재설계** | 활성 세션 0건 시 세션 칩 스트립 숨김, 모든 라벨 비활성 점·카운트 미표시, `승인 대기` 0건 비강조 |
| `App.test.ts` | `TC-FE-UI-16` | 유지/보정 | 라벨 전환 API 실패 후 `받은 편지함` 복귀 시 신규 스레드(`Recovered Thread`) 갱신 검증 |
| `App.test.ts` | `TC-FE-UI-17` | **신규** | 스레드/세션 상세 로드 실패 에러 배너, 로딩 상태 및 세션 미존재 안내 + `← <뷰 이름>` 복귀 |

---

## 3. 상세 테스트 시나리오

### 3.1 Pinia Store 단위 테스트 (`web/src/stores/stores.test.ts`)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-STR-01d** | 예외 | `api.getThread` 및 `api.getSessionPolicy` 1회 reject 모킹 (500 에러, 메시지 포함) | 1. `threadStore.selectThread('root-1')` 호출<br>2. `sessionStore.selectSession('dev-1')` 호출 | 1. 예외 미전파(`resolves.toBeUndefined()`), `threadStore.loading === false`, `threadStore.error`에 오류 메시지 포함<br>2. 예외 미전파(`resolves.toBeUndefined()`), `sessionStore.loading === false`, `sessionStore.error`에 오류 메시지 포함 |

---

### 3.2 UI 통합 테스트 (`web/src/App.test.ts`)

#### A. 정상 케이스 (Happy Path)

| TC ID | 수용 기준 매핑 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-UI-09** | AC 1, 2, 3, 4 | `DEV`(BLOCKED, violation 3) 1건 + `TEST`(RUNNING, violation 0) 1건 세션, 스레드 1건으로 `App` 마운트 | 초기 DOM 구조, 좌측 사이드바, 우측 메인 뷰 헤더 검사 | - 3단 고정 리스트 패널(`.w-thread-list`) 미존재<br>- 좌측 `aside`에 `활성 세션` 섹션 미존재 (`메일함`, `라벨` 2개 섹션만 존재)<br>- 좌측 메일함 순서: `받은 편지함` → `승인 대기` → `진행 중`, `받은 편지함`만 `bg-surface-active`<br>- 좌측 라벨 인디케이터 3상태 검증:<br>  - `PLAN`, `REVIEW`: 비활성 점(`bg-fg-muted`), 카운트 미표시<br>  - `TEST`: 활성 점(`bg-status-active`), 카운트 `1` 표시<br>  - `DEV`: 경고 점(`bg-status-blocked`), 카운트 `1` 및 `text-status-blocked` 강조<br>- 우측 메인 뷰 헤더(`h2` 스코프) `받은 편지함` + 건수 `1` 표시, 상단 `ALL` 버튼 미존재 |
| **TC-FE-UI-10** | AC 3, 8 | 기본 fixture로 `App` 마운트 후 `listThreads` 호출 기록 초기화 | 1. 좌측 `라벨 > DEV` 클릭<br>2. 좌측 `메일함 > 승인 대기` 클릭<br>3. 좌측 `메일함 > 받은 편지함` 클릭 | 1. `listThreads({ box: 'all', to_mode: 'dev' })` **1회** 호출, 뷰 헤더 `라벨 · DEV`, `DEV` 라벨만 활성 강조<br>2. `listThreads({ box: 'pending_approval' })` **1회** 호출(`to_mode` 미포함), 뷰 헤더 `승인 대기`, `승인 대기`만 활성 강조<br>3. `listThreads({ box: 'all' })` **1회** 호출(`to_mode` 미포함), 뷰 헤더 `받은 편지함`, `받은 편지함`만 활성 강조 |
| **TC-FE-UI-11** | AC 7 | `DEV`(dev-01) + `TEST`(test-01) 활성 세션 2건으로 `App` 마운트 | 1. `받은 편지함` 뷰의 상단 세션 칩 스트립 확인<br>2. 좌측 `라벨 > DEV` 클릭 후 세션 칩 스트립 확인<br>3. `dev-01` 세션 칩 클릭<br>4. `← 라벨 · DEV` 버튼 클릭 | 1. `dev-01`, `test-01` 세션 칩 2건 모두 표시<br>2. `dev-01` 칩만 표시되고 `test-01` 칩은 숨겨짐<br>3. 우측 메인이 `SessionDetailPane`으로 전환(`getSessionPolicy('dev-01')` 호출, 정책 룰 `lock-contract` 표시, 스레드 목록 숨김)<br>4. `ThreadListPane` 목록 뷰로 복귀(`라벨 · DEV` 헤더 표시, `lock-contract` 미표시) |
| **TC-FE-UI-12** | AC 4, 5, 6 | 스레드 3건(`root-1`, `root-2`, `root-3`)으로 `App` 마운트 | 1. 2번째 스레드(`root-2`) 행 클릭<br>2. `이전` 버튼 클릭<br>3. `다음` 버튼 2회 클릭<br>4. `← 받은 편지함` 버튼 클릭 | 1. 우측 메인이 `ThreadDetailPane`으로 전환(목록 숨김), `getThread('root-2')` 호출, `이전`/`다음` 버튼 모두 활성화<br>2. `getThread('root-1')` 호출, `이전` 버튼 `disabled`, `다음` 버튼 활성화<br>3. `root-2` 거쳐 `getThread('root-3')` 호출, `다음` 버튼 `disabled`, `이전` 버튼 활성화<br>4. 목록 뷰(`받은 편지함` 헤더 + 3건)로 복귀 |
| **TC-FE-UI-14** | AC 8 + 3-상태 단일 선택 | 기본 fixture로 `App` 마운트 | 1. 스레드 행 클릭(상세 진입) → 좌측 `승인 대기` 클릭<br>2. 세션 칩 클릭(세션 상세 진입) → 좌측 `라벨 > TEST` 클릭<br>3. 세션 칩 클릭(세션 상세 진입) → `[ + 새 메시지 ]` 모달 작성·전송 | 1. 스레드 상세 닫힘, `승인 대기` 목록 뷰로 즉시 전환(`listThreads` 1회 호출)<br>2. 세션 상세 닫힘, `라벨 · TEST` 목록 뷰로 즉시 전환(`listThreads` 1회 호출)<br>3. `sendMessage` 호출 후 세션 상세가 닫히고 새로 생성된 스레드 상세(`ThreadDetailPane`)로 전환 |

#### B. 예외 및 엣지 케이스 (Edge & Error Cases)

| TC ID | 분류 | 사전 조건 | 실행 단계 | 기대 결과 |
| :--- | :--- | :--- | :--- | :--- |
| **TC-FE-UI-13** | 엣지 (빈 목록 0건) | 라벨 클릭 시 `listThreads`가 `{ threads: [] }` 반환하도록 모킹 | 좌측 `라벨 > TEST` 클릭 | - 뷰 헤더(`h2` 스코프)에 `라벨 · TEST` 및 건수 `0` 표시<br>- 기존 스레드 제목 미표시, 크래시 없이 빈 상태 렌더링 |
| **TC-FE-UI-15** | 엣지 (세션 0건·카운트 0) | `listSessions` → `{ sessions: [] }`, `overview` 카운트 모두 `0` | `App` 마운트 후 사이드바 및 목록 상단 검사 | - 목록 상단 세션 칩 스트립 영역 자체가 미표시<br>- `PLAN`/`DEV`/`TEST`/`REVIEW` 모두 비활성 점(`bg-fg-muted`) 및 카운트 미표시<br>- `승인 대기` 카운트 `0` 요소에 `text-status-wait` 미적용 |
| **TC-FE-UI-16** | 예외 (목록 API 실패 복구) | `라벨 > PLAN` 클릭 시 `listThreads` reject, 이후 `받은 편지함` 클릭 시 신규 스레드(`Recovered Thread`) 반환 모킹 | 1. 좌측 `라벨 > PLAN` 클릭<br>2. 좌측 `메일함 > 받은 편지함` 클릭 | 1. 크래시 없이 유지, 뷰 헤더 `라벨 · PLAN` 표시<br>2. `listThreads` 1회 호출, 신규 `'Recovered Thread'` 표시 및 이전 `'Frontend Stage 4 Review'` 미표시 |
| **TC-FE-UI-17** | 예외 (상세 로드 실패·세션 미존재) | 1. `getThread` reject 모킹<br>2. `getSessionPolicy` reject 모킹<br>3. 세션 상세 진입 후 SSE `sessions_updated`로 `listSessions`가 빈 배열 반환 | 1. 스레드 행 클릭 → 에러 배너 확인 → `← 받은 편지함` 클릭<br>2. 세션 칩 클릭 → 에러 배너 확인 → `← 받은 편지함` 클릭<br>3. 세션 칩 클릭 후 세션 목록에서 해당 세션 제거 시 화면 확인 → `← 받은 편지함` 클릭 | 1. `ThreadDetailPane`에 에러 메시지 배너 노출, `← 받은 편지함`으로 목록 정상 복귀<br>2. `SessionDetailPane`에 에러 메시지 배너 노출, `← 받은 편지함`으로 목록 정상 복귀<br>3. 크래시 없이 세션 미존재 안내 표시 및 `← 받은 편지함`으로 목록 정상 복귀 |

---

## 4. 완료 기준 (Exit Criteria)
1. `web/src/stores/stores.test.ts` 및 `web/src/App.test.ts`에 위 모든 시나리오 반영 완료.
2. `make test-frontend` 실행 시 전체 테스트 파일 및 테스트 케이스 **100% 통과**.
3. PLAN 소유 계약 파일(`web/src/contract/**`) 및 프로덕션 소스(`web/src/**/*.vue`, `web/src/stores/*.ts`) 무변경 확인.
