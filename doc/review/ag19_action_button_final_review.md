# AG-19 ActionButton 대비·danger 톤 수정 최종 리뷰

- **티켓**: `hnd-20261222-31d0325e` (Thread: `hnd-20261221-33ef092f`)
- **검토 대상**: `web/src/components/ui/ActionButton.vue`, `web/src/components/ui/ActionButton.test.ts` (참조 정본: `web/src/styles/tokens.css`)
- **판정**: **APPROVED** (대상 범위 내 차단 결함 없음 · 범위 외 기존 결함 3건 후속 티켓 권고)

---

## 1. 결정론적 검증 결과

| 게이트 | 결과 | 비고 |
| :--- | :--- | :--- |
| `make contract-check-frontend` | PASS | 32 Vue files, 185 PLAN contract symbols verified |
| `make lint-frontend` | PASS | `vue-tsc --noEmit`, `eslint .` |
| `make test-frontend` | PASS | 21 test files, 180 tests passed (`ActionButton.test.ts` 10건 포함) |

> Go 백엔드 변경이 없으므로 프론트엔드 결정론적 검증 3종을 실행해 확인했습니다.

---

## 2. 구현·토큰 대비 감사 (`ActionButton.vue` / `tokens.css`)

- `tokens.css`에 `--color-fg-on-accent: #ffffff`가 라이트(L31)·다크(L120) 양 테마에 일관 추가되었습니다.
- `ActionButton.vue` variant별 토큰 조합 및 다크/라이트 대비:
  - `primary`(기본값, L35): `bg-action-primary` + `text-fg-inverse` (라이트 `#fff`/`#111827`, 다크 `#0d1117`/`#e6edf3`, 양쪽 모두 고대비)
  - `approve`(L29): `bg-action-approve` + `text-fg-on-accent` (다크 기본 `#fff`/`#238636` ≈ **4.63:1**, AA 충족)
  - `danger`(L31): 평상시 소프트 톤(`bg-status-blocked-bg text-status-blocked border-status-blocked-border`), 호버 시 `hover:bg-action-danger hover:text-fg-on-accent hover:border-transparent` (다크 호버 `#fff`/`#da3633` ≈ **4.61:1**, AA 충족)
  - `ghost`(L33): 무채색 quiet 톤 유지
- 원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`, `<style>` 블록, 계약 우회 없음.

### 비차단 참고 (ActionButton / tokens.css)
- **[P2]** `ActionButton.vue`의 `danger` 호버 클래스에 `enabled:` 가드(또는 `disabled:pointer-events-none`)가 없어 `disabled=true` 상태에서 호버 시 반투명 붉은 배경으로 전환될 수 있음(TEST 소견과 동일).
- **[P2]** `tokens.css:127`(기존 값) 다크 모드 `--color-action-approve-hover: #2ea043`과 `#ffffff` 대비가 약 **3.37:1**(일반 텍스트 AA 4.5:1 미만).

---

## 3. 테스트 품질·모범 사례 감사 (`ActionButton.test.ts`)

운영자 지시 기준(예외/경계 케이스 충실성, 에러 무시·하드코딩·임의 값 없음, 모범 사례 준수)으로 전수 점검했습니다.

### 양호 사항
- 에러 무시(`try/catch` 삼킴), `.skip`/`.only`, 하드코딩된 가짜 단언, 과도한 모킹 없음.
- 기본/명시 `primary`, `approve`, `danger`, `ghost`, 시맨틱 토큰·13px 하한·`rounded-control`·포커스 링, 기본 `type="button"` / 명시 `type="submit"`, `disabled`/`loading` 시 클릭 차단, 동적 `variant` 전환(클래스 잔류 없음), 미정의 런타임 `variant` 폴백, 소비자 6개 컴포넌트 통합 점검까지 폭넓게 검증됨.

### 비차단 보완 권고 (P2 — 테스트 완성도·위생)
1. **정상 클릭 방출 대조군 부재** (`L164-187`): `disabled=true`/`loading=true` 클릭 차단만 검증하고, 활성 상태에서 클릭 시 `click` 이벤트가 정확히 1회 방출되는 양성 케이스가 없음. `attrs: { onClick }` 대신 `wrapper.emitted('click')` 검증이 `@vue/test-utils` 관례에 더 부합함.
2. **`loading` 스피너·슬롯 렌더링 미검증** (`L176-186`): `loading=true`일 때 `Loader2`(`.animate-spin`) 렌더링 및 `loading=false`일 때 미렌더링, 슬롯 텍스트 유지 여부를 단언하지 않음.
3. **`ghost` 테스트가 부정 단언 위주** (`L112-126`): `bg-transparent`, `hover:bg-surface-hover`, `text-fg-secondary`, `hover:text-fg-primary`, `border-border-strong` 등 기대 클래스를 직접 단언하지 않음.
4. **통합 테스트 헬퍼·안정성 보완**:
   - `assertNoContrastTokenMismatch`(`L20-48`)가 `hover:bg-action-danger` / `hover:bg-action-primary` / `hover:bg-action-approve`와 `hover:text-*` 조합 불일치를 검사하지 않음.
   - `L242-311`에서 6개 컴포넌트를 단일 `it(...)` 안에서 `try/finally` 없이 마운트·언마운트하며, `L275-278`에서 존재 단언 없이 non-null 단언(`approveBtn!`, `rejectBtn!`)을 사용함.
   - `L128` 테스트명에는 `focus-visible ring`으로 표기되어 있으나 `ActionButton.vue`는 `focus:ring-2 focus:ring-focus-ring`을 사용하며 정규식(`L144`)도 둘 다 허용함.

---

## 4. 범위 외 기존 결함 발견 (후속 티켓 강력 권고)

`ActionButton` 외부에서 동일한 토큰 조합을 직접 작성한 버튼 3곳에서 실질적 대비 결함이 확인되었습니다. 본 티켓의 `Targets` 범위 밖이므로 이번 판정(`APPROVED`)은 차단하지 않으나, PLAN이 후속 수정 티켓 발행을 검토해 주시기 바랍니다.

| 심각도 | 위치 | 현재 클래스 | 문제 |
| :--- | :--- | :--- | :--- |
| **P1** | `web/src/components/thread/MessageCard.vue:556` | `bg-action-primary ... text-fg-primary hover:bg-action-primary-hover` | 라이트(`#111827`/`#111827`)·다크(`#e6edf3`/`#e6edf3`) **양 테마에서 텍스트 대비 1.0:1(안 보임)** |
| **P2** | `web/src/components/layout/AppShell.vue:229` | `bg-action-danger text-fg-inverse font-semibold` | 다크 모드 `#0d1117`/`#da3633` 대비 약 **4.1:1** (AA 4.5:1 미만). `text-fg-on-accent` 권장 |
| **P2** | `web/src/components/thread/ThreadListPane.vue:306-310`, `451-455` | `text-fg-inverse` + `bg-action-danger hover:bg-action-danger-hover` | 차단 스레드 CTA 버튼이 다크 모드에서 `#0d1117`/`#da3633` 대비 약 **4.1:1** |

- 참고: `internal/adapters/web/dist/index.html`은 새 해시 자산(`/assets/index-BT5r2n9i.js`, `/assets/index-VvQJMn_7.css`)을 가리키며 `.gitignore:6:dist/`로 새 자산이 추적 제외되는 기존 저장소 구성 특이점이 `git status`에 보입니다(본 작업 유입 결함 아님).
