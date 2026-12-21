# AG-19: Guard Web HOTL 파이프라인 중심 3단계 드릴다운 관제 UI 개편 설계 및 구현 계획 (v2.2 · 사전 리뷰 반영 확정본)

- **Jira 이슈**: `AG-19` — `[Guard Web] HOTL 파이프라인 중심 3단계 드릴다운(핵심→상세→심층) 관제 UI 개편`
- **작성일**: 2026-12-21 (v2.2 개정: 사전 UI/UX 리뷰 P0 2건 · P1 4건 · P2 2건 반영 및 코드 대조 조정 완료)
- **결과물 미리보기 (HTML/CSS 프로토타입)**: [`doc/task/ag19_prototype/index.html`](./ag19_prototype/index.html)
  - 브라우저에서 열면 본 문서의 **시나리오 1~4, 3유형 CTA 분기, Stage 가드레일·Artifact 인스펙터**를 직접 클릭하며 확인할 수 있습니다.

---

## 1. 이 작업이 끝나면 운영자 경험이 어떻게 달라지는가?

지금 `guard-web`은 **이메일 받은편지함(Gmail)** 구조 위에 여러 기능(`AG-7` Vault, `AG-11` HITL/HOTL, `AG-14` 지시어, `AG-16` 시맨틱, `AG-17` Workflow Guard)이 겹겹이 쌓여 있습니다. 그래서 에이전트 여러 개가 동시에 일할 때 **"어느 작업이 잘 돌고 있고, 어느 작업이 내 결정을 기다리며, 승인해도 안전한지"**를 운영자가 직접 여러 화면을 클릭하며 조립해야 합니다.

`AG-19`는 `guard-web`을 **이메일함 → GitLab CI/CD 스타일 파이프라인 관제판**으로 전환합니다. 핵심 가치는 **"정상 흐름은 3초 만에 지나치고, 개입이 필요한 순간에만 10초 집중해서 결정 끝내기"**입니다.

### Before vs After — 운영자가 실제로 체감하는 4가지 변화

| 실제 운영 상황 | 지금 (`Before`) | 완료 후 (`After`) | 체감 효과 |
| :--- | :--- | :--- | :--- |
| **1. 대시보드를 열었을 때**<br/>"4개 작업 중 내가 봐야 할 게 뭐지?" | 상단 헤더에 배지 8개가 동시에 반짝임. 목록엔 `DEV → TEST` 화살표와 제목만 있어, 각 작업이 전체 공정 중 어디까지 왔는지·막혔는지 **스레드마다 클릭해서 열어봐야** 알 수 있음. | 상단은 조용해지고(`Calm Header`), 목록 최상단 **`개입 필요`** 그룹에만 색이 들어옴. 각 행의 1줄 파이프라인 `[✓ PLAN]──[✓ DEV]──[✓ TEST]──[✓ REVIEW]──[⏸ HUMAN]`을 보고 **클릭 0회, 3초 만에** 전체 상황 파악 끝. | 첫 화면 스캔<br/>**30~60초 → 3초** |
| **2. 승인 요청·단계별 작업 검토 시**<br/>"각 단계에서 어떤 가드레일이 적용됐고, 어떤 결과물이 다음 단계로 넘어갔나?" | 스레드 클릭 → 긴 마크다운 원문 스크롤 → `Git Diff` 탭 이동 → `메시지 타래` 복귀 → 세션 화면 이탈 후 복귀 (**화면/탭 이동 4~5회**). | 멈춘 **`[⏸ HUMAN]` 노드**는 **10초 의사결정 카드**를 열고, **`[✓ PLAN]`·`[✓ DEV]`·`[✓ TEST]`·`[✓ REVIEW]` 노드**를 클릭하면 **Stage Inspector**에서 ① 적용·실행된 **결정론적/비결정론적 가드레일**과 ② 다음 세션에 전달된 **Handoff Artifact(Context)**를 즉시 확인. | 승인·검토 소요<br/>**1~2분 → 10초**<br/>(탭 이동 **0회**) |
| **3. 세션에 `DENY`가 떴을 때**<br/>"에이전트가 뭘 하려다 막혔지?" | 세션 이벤트 테이블에 `read_file ALLOW`, `edit_file ALLOW` 수십 줄 사이에 `DENY`가 섞여 있어 스크롤하며 찾아야 함. | 정상 `ALLOW` 호출은 **`✓ 정상 도구 호출 11건 접힘`** 1줄 아코디언으로 자동 접히고, 빨간 **`DENY` 카드만 펼쳐져** 원인 파일·차단 규칙이 즉시 보임. 규칙명 클릭 시 정책 화면 해당 줄로 바로 이동. | 위반 원인 파악<br/>**스크롤 탐색 → 즉시 확인** |
| **4. 정책/워크플로우를 바꿀 때**<br/>"HITL 규칙만 잠깐 수정하고 싶은데" | `가드레일 정책` 화면에 Workflow + 모드 시맨틱 + HITL/HOTL + 접근 규칙 테이블이 세로로 4단 적층되어 끝없이 스크롤해야 함. | **`워크플로우 가드 \| 모드 시맨틱 \| 승인 모드(HITL/HOTL) \| 접근 규칙`** 4개 수평 탭으로 분리되어 필요한 설정만 1클릭으로 열어 집중 편집. | 설정 탐색 피로<br/>**4단 스크롤 → 1클릭 탭** |
| **5. 장시간 한글 관제·검토 시**<br/>"글자가 작고 어두워서 눈이 피곤해" | 순흑색(`#020617`) 다크모드 단일 고정 + `12px` 메타/코드·낮은 muted 명암비(`3.7:1`)로 한글 가독성과 영역 경계가 흐릿함. | **라이트 모드 기본**(`#F6F7F9` 캔버스 + `#FFFFFF` 카드 + 7:1+ 고대비) + **헤더 라이트/다크 토글**, **최소 `13px` 하한 · 본문 `15px`** 상향으로 한눈에 또렷하게 읽힘. | 가독성·시인성<br/>**WCAG AA+ · 13px 하한** |

---

## 2. 결과물 미리보기 — 4가지 실전 운영 시나리오

이 작업이 끝나면 실제 화면이 어떤 모습으로 동작하는지, 운영자의 시선 이동 순서대로 4가지 시나리오로 정리합니다.

---

### 시나리오 1: 대시보드 첫 화면 — "3초 만에 전체 공정 스캔" (Level 1)

**상황**: 워크스페이스(`kms/guard`)에서 AI 세션 4개(`PLAN`, `DEV`, `TEST`, `REVIEW`)가 4개의 스레드를 동시에 처리 중입니다. 그중 1건은 최종 승인 대기, 1건은 계약 파일 수정 시도로 `DENY` + 에스컬레이션, 나머지 2건은 HOTL 자동 승인으로 정상 진행 중입니다.

**결과물 화면 구성 (`doc/task/ag19_prototype/index.html` → `Level 1: 파이프라인 보드`):**

- **상단 Calm Header (완전 무채색 베이스)**: `Guard` · `● kms/guard ▾` (SSE 정상 도트 및 타 Vault 대기 배지 `otherVaultsPendingCount` 통합) · `[HOTL · 4 | Strict HITL]` 통합 세그먼트 *(잠금 1클릭 즉시 / 해제 경량 인라인 2단계 확인)* · `WF v2` *(정상 시 무채색 텍스트, `yaml_drift` 또는 `recent_deny_count > 0` 시에만 호박/장미 도트+카운트 점등)* · `● 개입 3` · `로그` · `[알림 허용]` *(권한 `default`일 때만)* · `[다크 / 라이트]` 테마 토글
- **본문 파이프라인 보드 — 형태 자체가 다른 2그룹 분리** *(중복 경고 가로 배너 제거)*:
  - **상단 `개입 필요`**: 여유 있는 **독립 2단 액션 카드** (좌측 3px 상태 바 · 그라데이션 없음 · 1행 제목/예외태그/Primary 버튼 · 2행 파이프라인 스텝 트랙). 통과 완료 단계(`✓`)는 무채색 칩 + 초록 체크 점으로 눌러 **멈춘 노드(`⏸ DEV`, `⏸ HUMAN`, `✕ DEV`) 한 점에만 시선이 집중**됨.
  - **중간 단계 승인 대기 표기 규칙**: 에이전트 간 승인 대기(`PLAN → DEV`, `DEV → TEST` 등)는 대기 중인 **수신 모드 노드(`⏸ DEV`)**에 `paused`를 부여하고, `HUMAN` 노드는 `to=human`(최종 보고·에스컬레이션)일 때만 활성화함.
  - **하단 `자율 진행 중`**: 카드 남발 대신 **단일 흰 패널 안의 1px 구분선 리스트**로 묶어 배경 레이어로 확실히 분리.

| 그룹 | 작업 제목 & 예외 신호 | 1줄 파이프라인 그래프 | 우측 액션 |
| :--- | :--- | :--- | :--- |
| **개입 필요** *(상단 고정 · 컬러 바)* | **AG-19 Stage 1 구현** `최종 보고` | `✓ PLAN` → `✓ DEV` → `✓ TEST` → `✓ REVIEW` → **`⏸ HUMAN`** | `[확인 · 종료 →]` |
| **개입 필요** *(상단 고정 · 컬러 바)* | **AG-19 Stage 2 계약 위임** `승인 대기 · Scope Lock` | `✓ PLAN` → **`⏸ DEV`** → `○ TEST` → `○ REVIEW` → `○ HUMAN` | `[검토 · 전달 →]` |
| **개입 필요** *(상단 고정 · 컬러 바)* | **AG-13 Diff 계약 변경** `ESCALATION` `DENY 2` | `✓ PLAN` → **`✕ DEV`** → **`↺ TEST`** → `○ REVIEW` → **`! HUMAN`** | `[판단 · 회신 →]` |
| **자율 진행 중** *(하단 · 저채도 Calm)* | AG-18 데몬 헬스체크 테스트 | `✓ PLAN` → `✓ DEV` → `● TEST` → `○ REVIEW` → `○ HUMAN` | `상세 ›` |
| **자율 진행 중** *(하단 · 저채도 Calm)* | OKF 인덱스 문서 최신화 | `✓ PLAN` → `● DEV` → `○ TEST` → `○ REVIEW` → `○ HUMAN` | `상세 ›` |

**사용자 입장에서 달라지는 핵심 포인트**:
1. **헤더가 조용해짐**: 정상 SSE 연결은 Vault 옆 작은 초록 점(`●`) 하나로 흡수되고, Workflow 배지도 정상일 땐 회색 텍스트 링크로 물러납니다. **`[⏸ 개입 2]`**와 비상 잠금인 **`Strict HITL`**만 눈에 들어옵니다.
2. **읽지 않고 본다**: 스레드 제목 옆 1줄 파이프라인만 훑어도 **"어디까지 끝났고(`✓`), 누가 지금 일하고 있고(`●`), 어디서 멈췄는지(`⏸`/`✕`/`↺`)"**가 글을 읽지 않아도 바로 보입니다.
3. **개입 필요한 작업만 위로**: 정상 자율 진행 2건은 하단 그룹에 차분한 회색 톤으로 내려가고, 내 결정이 필요한 2건만 상단 그룹에 좌측 컬러 바(호박색/장미색)로 강조됩니다.

---

### 시나리오 2: 10초 의사결정 카드 (3유형 CTA 분기) + Stage 가드레일·Artifact 인스펙터 (Level 2 → Level 3)

**상황**: 시나리오 1에서 스레드의 멈춘 노드(`⏸ HUMAN`, `⏸ DEV`, `✕ DEV`) 또는 임의의 단계 칩(`PLAN`/`DEV`/`TEST`/`REVIEW`)을 클릭했습니다.

**결과물 화면 구성 (`doc/task/ag19_prototype/index.html` → `Level 2`):**

1. **상단 헤더 & 통합 스테퍼**:
   - 헤더: `← 보드` · 제목 · `이전 / 다음` 스레드 빠른 순회 · `스레드 종료`(또는 종료 스레드일 때 `다시 열기`) · `삭제`
   - 스테퍼: `✓ PLAN` → `✓ DEV` → `✓ TEST` → `✓ REVIEW` → **`⏸ HUMAN`** · 상태라인: `모든 필수 관문 통과 (test-verify · review-approve) — 최종 보고 가능`
2. **Level 2-A · 10초 의사결정 요약 카드 — 실제 핸드오프 3유형별 CTA 분기**:
   - 실제 백엔드(`internal/hub/handoff/coordinator.go:approveHumanTarget`)는 `to=human` 승인 시 **`comment == ""`이면 `human_ack_only`(확인 처리)**, **`comment != ""`이면 발신 세션(`FROM`)으로 인박스 전달 + Wakeup Push 회신**을 수행합니다. 이를 UI에 정직하게 반영해 3유형으로 CTA와 지시어 바를 분기합니다:

| 대상 유형 | 판별 기준 | 주 CTA / 보조 CTA | 지시어(AG-14) 입력창 동작 |
| :--- | :--- | :--- | :--- |
| **1. 에이전트 간 전달 승인** | `to.mode != human` & `pending_approval` | **`[✓ 승인 및 {TO}로 전달]`** / `[반려]` | 상시 노출 + **`[프리셋 ▾]` 피커 · `[기본값 저장]` 체크박스 · 관리 진입점** 유지 |
| **2. 최종 완료 보고 확인** | `to.mode == human` & `!escalation` | **`[✓ 확인 및 스레드 종료]`** *(빈 `approve` + `close`)* / `[확인만 처리]` *(빈 `approve`)* / `[반려 → {FROM}]` | 기본 접힘(빈 값 유지, 실수로 `PLAN` 재호출 방지). 필요 시 `[+ PLAN에 추가 지시 회신]` 토글로 `comment` 입력 후 발신자 회신 |
| **3. 에스컬레이션 판단** | `to.mode == human` & `escalation == true` | **`[{FROM}에게 결정 회신]`** *(`approve` with comment → `{FROM}` Wakeup Push)* / `[확인 완료(수동 조치)]` *(빈 `approve`)* / `[반려]` | **"판단·지시 내용 (필수)"** 입력창으로 역할 전환 (미입력 시 주 버튼 비활성화로 교착 방지) |

   - **다중 `pending_approval` 처리**: 스레드에 승인 대기 메시지가 2건 이상일 때 Decision Card는 최신 1건을 표시하고 상단에 `+N건 추가 대기 (하단 메시지 타래에서 확인)` 1줄 배지만 표기합니다(별도 페이지네이션 UI 미신설).
   - **중단 3신호 근거 스트립 (거짓 확실성 제거 · 결정론적/비결정론적 분리)**:

| ① 변경 범위 · 민감 경계 *(워크스페이스 미커밋 기준)* | ② 검증 · 관문 · 안전 근거 *(결정론적 / AI 보고 분리)* | ③ 핵심 판단 포인트 · 빠른 참조 |
| :--- | :--- | :--- |
| `워크스페이스 미커밋 8 files` *(커밋 완료 시 `미커밋 0 · 커밋됨` 안내)*<br/>• 태그: `contract/schema` 접촉 감지<br/>• `guard-policy.yaml` 미변경 *(미커밋 기준)*<br/>• 핵심 참조 칩: `📄 설계서`, `📄 리뷰 리포트` *(클릭 프리뷰)* | **🔒 결정론적(영속 기록 · 활성 세션)**<br/>• 관문: `test-verify`, `review-approve` 통과 *(SQLite 영속)*<br/>• 활성 세션 정책 위반: **`DENY 0건`** *(세션 종료/타 스레드 전환 시 중립 `미관측(세션 종료)` 표기)*<br/>**✨ 비결정론적(AI 보고)**<br/>• **REVIEW APPROVED** (`P0: 0 · P1: 0`)<br/>• `make review-web` 통과 보고 | **최종 확인 후 티켓 종료 가능**<br/>• 기존 `ThreadSummary` API 하위 호환 유지<br/>• AG-13 Diff 필드는 optional 확장점 예약<br/>• 빈 확인 시 에이전트 재호출 없이 종료 |

3. **Level 2-B · Stage Inspector — 실행 단계(`PLAN`/`DEV`/`TEST`/`REVIEW`) 전용 가드레일·Artifact 탐색**:
   - **중복 제거 규칙**: `HUMAN` 포커스 시에는 상단 `DecisionSummaryCard`에 핵심 `References` 칩을 통합하고 중복되는 `StageInspector(HUMAN)`는 숨깁니다.
   - **승인 동선 유지 규칙**: 스레드에 `has_pending_approval === true`인 항목이 있으면, 운영자가 `PLAN`·`DEV`·`TEST`·`REVIEW` 중 어느 단계를 클릭해 검사하더라도 **상단 `DecisionSummaryCard`가 숨겨지지 않고 유지**되며 그 아래 `StageInspector`만 선택 단계로 전환됩니다.
   - **좌측 — 적용·실행된 가드레일 (2-Track 분리 · 안 A)**:
     - **🔒 결정론적 가드레일**: 영속 기록인 **`AG-17` 워크플로우 전이·관문**, **`AG-11` 승인 게이트**, **`Scope Lock` 경로 설정**, 그리고 **활성 세션 정책 샌드박스 (`DENY` 건수)**를 표시합니다. 발신 세션이 종료되었거나 타 스레드로 전환된 경우 초록 `DENY 0건` 대신 중립 **`미관측 (세션 종료/전환)`** (`unobserved`)로 정직하게 표기합니다. 50건 링버퍼 기반 `PreToolUse` 명령 관측은 필수 결정론 항목에서 제외하고 활성 세션 최근 50건 내 참고 정보로만 표기합니다. 종료된 스레드(`closed`)에는 `"현재 워크스페이스 정책 기준 · 실시간 세션 종료"`를 명시합니다.
     - **✨ 비결정론적 가드레일**: 주입된 `AG-16` 모드 시맨틱(`exit_criteria`), `AG-14` 운영자 지시어, 해당 단계 AI의 실행·감사 보고 요약.
   - **우측 — 다음 단계 전달 Handoff Artifact (= Agent Context)**:
     - 각 실행 단계가 다음 단계로 넘긴 핸드오프 데이터를 **Description · 설계문서/References(클릭 프리뷰) · Scope Lock Targets · 운영자 지시어 · 공유 보드** 카드로 표시합니다.
     - 반복 사이클(`fix` 재수행)로 동일 단계가 2회 이상 발행된 경우 `2차 전달 · 이전 1건은 하단 메시지 타래 참조` (`AttemptCount`)를 1줄로 드러냅니다.

4. **Level 3 · 심층 데이터 (기본 접힘 아코디언 — 필요 시에만 클릭해 펼침)**:
   - `▸ 메시지 타래 원문 (5건)` — 각 메시지도 1줄 요약 행으로 접혀 있음
   - `▸ 변경 파일 & Unified Diff (8 files · +412 / -118)` — 향후 AG-13 인라인 Diff 슬롯
   - `▸ 공유 보드 원문 (.guard/board/hnd-20261221-ag19.md)` — 원시 마크다운

```mermaid
flowchart LR
    A["Level 1: ⏸ HUMAN 노드 클릭"] --> B["Level 2: 10초 요약 카드 확인<br/>(범위·검증·판단 3요소)"]
    B -- "이상 없음 (90% 케이스)" --> C["카드 하단에서 즉시 승인<br/>(탭 이동 0회)"]
    B -- "의심/확인 필요 (10% 케이스)" --> D["Level 3: 하단 아코디언 펼침<br/>(원문·Diff·공유 보드)"]
    D --> C
```

**사용자 입장에서 달라지는 핵심 포인트**:
1. **승인 판단 3요소가 카드 1장에 완결**: "뭘 얼마나 바꿨나(민감 파일 건드렸나?) · 테스트/리뷰/위반은 깨끗한가 · 내가 뭘 결정하면 되나"를 3칸으로 압축해 **10초 안에 `OK` 판단**을 내릴 수 있습니다.
2. **원문과 로그는 방해하지 않게 접어둠**: 문제가 없으면 아래 Level 3 아코디언은 열 필요도 없습니다. 평소에는 바로 `[✓ 승인 및 전달]`을 누르고 끝내고, **수상한 점(예: 민감 파일 접촉, DENY 발생)이 있을 때만** `▸ 변경 파일 & Diff`나 `▸ 메시지 타래 원문`을 펼쳐 깊게 들여다봅니다.
3. **기존 `AG-14` 지시어 프리셋 그대로 유지**: 승인 버튼 바로 위에 인라인 지시어 입력창이 통합되어 있어 모달을 띄우거나 탭을 옮길 필요가 없습니다.

---

### 시나리오 3: 에스컬레이션 & 정책 위반 — "왜 막혔는지 1클릭 추적" (Level 2 + 세션 Level 3)

**상황**: 두 번째 작업에서 `DEV`가 `PLAN` 소유 계약 파일(`thread.go`)을 수정하려다 가드레일에 막혔고(`DENY 2`), 이전 `fix`로 `TEST` 관문이 무효화(`↺`)된 상태에서 사용자에게 에스컬레이션을 보냈습니다.

**동선과 결과물**:
1. **Level 1**: 카드가 장미색(`blocked`) 액센트로 최상단에 표시되고, `[✓ PLAN]──[✕ DEV]──[↺ TEST]──[○ REVIEW]──[! HUMAN]` 그래프만 봐도 **"DEV가 막혔고 TEST는 재검증이 필요하구나"**를 즉시 인지합니다.
2. **Level 2 (`[✕ DEV]` 클릭)**: 요약 카드가 붉은 경고 톤으로 열리며,
   - ① 민감 경계: `PLAN 소유 계약 접촉 시도`, 차단 규칙 `guard-contract-files-write` 표시
   - ② 안전 근거: `DEV 세션 DENY 2건` (클릭 시 세션 로그로 바로 점프) + `test_passed 무효화(↺)` 표시
   - ③ 판단 포인트: `옵션 A: PLAN으로 되돌려 계약 스키마 추가` / `옵션 B: DiffStat만 유지하고 AG-13 이관`
3. **Level 3 (세션 로그 화면)**: `DEV 세션 DENY 2건`을 클릭해 들어가면,
   - 정상 호출 `ALLOW 11건`은 **`▸ ✓ 정상 도구 호출 11건 접힘 (read_file 7 · edit_file 3 · run_command 1)`** 1줄로 접혀 있고,
   - **`DENY` 2건만 빨간 카드로 펼쳐져** 정확한 명령/파일과 위반 규칙 링크를 보여줍니다.

---

### 시나리오 4: 정책·거버넌스 설정 — "4단 스크롤 제거 & 1클릭 비상 브레이크" (Level 3)

**상황**: 운영 중 에이전트들이 너무 빠르게 자동 승인(`HOTL`)으로 도는 것 같아 즉시 수동 승인으로 잠그거나, `Workflow Guard` 전이 규칙만 수정하고 싶습니다.

**동선과 결과물**:
1. **비대칭 비상 브레이크**: 어느 화면에 있든 상단 헤더 우측 통합 세그먼트 `[ HOTL · 4 | Strict HITL ]`에서 **`HOTL → Strict HITL` 잠금은 1클릭 즉시** 실행되며, 반대로 **`Strict HITL → HOTL` 해제는 실수 방지를 위한 경량 인라인 2단계 확인**(버튼이 3초간 `해제 확인`으로 전환)을 거칩니다.
2. **4개 서브 탭 정책 관리**: 좌측 `가드레일 정책` 클릭 시 더 이상 세로로 긴 4단 화면이 나오지 않고, 상단 탭 바에서 원하는 영역만 깔끔하게 열어 작업합니다:
   - `워크플로우 가드 (v2)` — AG-17 전이 그래프·관문·시뮬레이터
   - `모드 시맨틱 (4 modes)` — AG-16 역할·책임·라우팅 가이드
   - `승인 모드 (HITL/HOTL)` — AG-11 자동 승인 화이트리스트·`max_auto_hops`
   - `접근 규칙 카탈로그 (19 rules)` — `guard-policy.yaml` 모드별 규칙 (세션 `DENY`에서 규칙 클릭 시 이 탭으로 자동 이동)

---

## 3. 무엇이 바뀌고, 무엇은 그대로 유지되는가?

| 구분 | 항목 | 상세 내용 |
| :--- | :--- | :--- |
| **새롭게 바뀌는 UX** | 첫 화면 (Level 1) | Gmail형 1구간 목록 → **2그룹(개입 필요 / 자율 진행) + 1줄 파이프라인 보드** (중간 단계 대기는 수신 노드 `⏸ DEV` 등에 표기) |
| | 상단 헤더 | 8~9개 상시 배지 → **예외 중심 Calm Header** (SSE 도트 통합, HOTL/Strict HITL 비대칭 세그먼트, `WF` 이상 시에만 점등) |
| | 스레드 상세 (Level 2/3) | 원문 전체 노출 + 3탭 분산 → **3유형 CTA 분기 10초 의사결정 카드 + 실행 단계 전용 Stage Inspector(가드레일·Artifact) + 하단 Level 3 기본 접힘 아코디언** |
| | 세션 로그 | 평면 이벤트 테이블 → **`DENY` 상시 펼침 + 연속 `ALLOW` 1줄 그룹 아코디언** |
| | 가드레일 정책 | 4단 세로 적층 → **4개 수평 서브 탭 분리** |
| | 테마 · 타이포그래피 | 다크모드 고정 · 12px 소형 텍스트 → **라이트 모드 기본(`#F6F7F9`) + 헤더 라이트/다크 토글(`localStorage`), 최소 `13px` 하한 · 본문 `15px` 상향** |
| **100% 유지되는 기존 기능 (복원 위치 명시)** | `AG-14` 승인 지시어 프리셋 | `DecisionSummaryCard` 인라인 지시어 바 우측에 **`[프리셋 ▾]` 피커 · `[기본값 저장]` 체크박스 · 프리셋 관리 모달 진입점** 유지 |
| | 스레드 순회 · 관리 액션 | Level 2 헤더에 **`이전 / 다음` 스레드 순회**, **`스레드 종료 / 다시 열기(Reopen)`**, **`삭제(Delete)`**, **`반려(Reject)` 사유 입력 모달** 유지 |
| | 멀티 Vault · 알림 · 세션 목록 | 헤더 Vault 스위처에 **`otherVaultsPendingCount` 배지**, 권한 `default` 시 **`알림 허용` 버튼**, 사이드바 `활성 세션 (N)` 클릭 → **`SessionListPane`**, `완료됨(closed)` **모드 필터** 유지 |
| | CLI · DB · 보드 · API 하위 호환 | `guard handoff` CLI, SQLite 스키마, `.guard/board/*.md` 불변; 기존 `ThreadSummary` / `ThreadDetailResponse` 필드는 건드리지 않고 신규 필드만 `omitempty` 추가 |

---

## 4. 파이프라인 시각 언어 규약 (노드 6종)

운영자가 글을 읽지 않고 아이콘과 색만으로 상태를 판별할 수 있도록 6종 상태를 통일합니다.

| 노드 표시 | 상태명 | 언제 이 모양이 되는가? | 운영자가 해야 할 일 |
| :---: | :--- | :--- | :--- |
| **`✓ PLAN`** (저채도 초록) | `passed` | 해당 모드가 작업을 마치고 다음 단계로 넘겼거나, AG-17 관문 충족 | 없음 (조용히 통과) |
| **`● DEV`** (파랑 pulse) | `running` | 해당 모드 세션이 현재 도구 실행 중(`working`)이거나 최신 수신 진행 중 | 없음 (지켜보기) |
| **`⏸ HUMAN`** (호박색 강조) | `paused` | 승인 대기(`pending_approval`) 또는 해당 모드 세션 일시정지(`PAUSED`) | **노드 클릭 → 10초 검토 후 승인/재개** |
| **`↺ TEST`** (호박색 점선) | `invalidated` | 이전 `fix` 발행으로 기존 테스트/리뷰 관문이 무효화됨(AG-17) | 재검증 완료 여부 확인 |
| **`✕ DEV`** / **`! HUMAN`** (장미색 강조) | `blocked` | 에스컬레이션(`--escalate`), 반려(`rejected`), 또는 세션 `DENY` 차단 발생 | **노드 클릭 → 원인 확인 후 방향 결정** |
| **`○ REVIEW`** (회색 투명) | `idle` | 아직 도달하지 않았거나 비코드 작업으로 해당 없음(`!applicable`) | 없음 |

---

## 5. 기술 설계 및 Contract-First 스키마 (구현 정본)

> 아래 섹션은 위 1~4장의 사용자 경험을 구현하기 위한 백엔드·프론트엔드 계약 및 단계별 실행 명세입니다.

### 5.1 Go 백엔드 계약 확장 (`internal/adapters/web/contract/schema/thread.go`)

N+1 API 호출 없이 목록(`GET /api/threads`) 1회 조회만으로 Level 1 파이프라인 보드를 렌더링할 수 있도록 `ThreadSummary`와 `ThreadDetailResponse`에 optional 필드를 추가합니다.

```go
type PipelineStageState string

const (
	PipelineStagePassed      PipelineStageState = "passed"
	PipelineStageRunning     PipelineStageState = "running"
	PipelineStagePaused      PipelineStageState = "paused"
	PipelineStageInvalidated PipelineStageState = "invalidated"
	PipelineStageBlocked     PipelineStageState = "blocked"
	PipelineStageIdle        PipelineStageState = "idle"
)

type AttentionLevel string

const (
	AttentionNone    AttentionLevel = "none"
	AttentionWait    AttentionLevel = "wait"
	AttentionBlocked AttentionLevel = "blocked"
)

type GuardrailKind string

const (
	GuardrailDeterministic GuardrailKind = "deterministic" // 엔진 강제 (정책 규칙, Scope Lock, Workflow Gate, HOTL/HITL, 명령 관측)
	GuardrailSemantic      GuardrailKind = "semantic"      // 비결정론적 (주입 시맨틱, 운영자 지시어, AI 보고)
)

type GuardrailCheckStatus string

const (
	GuardrailCheckApplied    GuardrailCheckStatus = "applied"    // 적용·실행됨 (이상 없음)
	GuardrailCheckViolated   GuardrailCheckStatus = "violated"   // 차단/위반 또는 무효화 발생
	GuardrailCheckPending    GuardrailCheckStatus = "pending"    // 대기 중 (수동 승인/미도달)
	GuardrailCheckUnobserved GuardrailCheckStatus = "unobserved" // 세션 종료/타 스레드 전환 등으로 실시간 관측 불가 (거짓 확실성 방지)
)

// StageGuardrailCheck represents one deterministic or semantic guardrail applied in a stage.
// Focuses on whether the guardrail was enforced/executed rather than deep tool exit-code parsing (Option A).
type StageGuardrailCheck struct {
	Kind     GuardrailKind        `json:"kind"`               // "deterministic" | "semantic"
	Category string               `json:"category"`           // "policy" | "scope_lock" | "workflow_gate" | "trust_approval" | "tool_exec_hint" | "mode_semantics" | "directive" | "ai_report"
	Label    string               `json:"label"`              // 사람이 읽는 짧은 제목 (예: "클린룸 정책 샌드박스")
	Status   GuardrailCheckStatus `json:"status"`             // "applied" | "violated" | "pending" | "unobserved"
	Detail   string               `json:"detail,omitempty"`   // 핵심 1줄 요약 (예: "규칙 5건 활성 · DENY 0" 또는 "세션 종료 — 실시간 기록 미보존")
	RuleName string               `json:"rule_name,omitempty"` // 정책 화면 딥링크용 (선택)
}

// StageArtifact represents the handoff context produced by a stage and passed to the next stage/agent.
type StageArtifact struct {
	MessageID      string   `json:"message_id"`
	FromMode       string   `json:"from_mode"`
	ToMode         string   `json:"to_mode"`
	HandoffType    string   `json:"handoff_type"`
	Status         string   `json:"status"`
	AttemptCount   int      `json:"attempt_count,omitempty"`   // 해당 단계 발신 총 횟수 (2 이상 시 반복 사이클 안내)
	Description    string   `json:"description"`               // 사람이 쉽게 읽는 요약 (Summary)
	DetailsSummary string   `json:"details_summary,omitempty"` // 핵심 내용 1~2줄 발췌
	References     []string `json:"references,omitempty"`      // 설계문서·리뷰리포트 등 참조 파일
	Targets        []string `json:"targets,omitempty"`         // 다음 세션 Scope Lock 대상 경로
	ApproveComment string   `json:"approve_comment,omitempty"` // 운영자 승인 지시어 (AG-14)
	ApprovalMode   string   `json:"approval_mode,omitempty"`   // "auto" | "manual" | "pending" | "rejected"
	BoardPath      string   `json:"board_path,omitempty"`      // 공유 보드 경로
}

type PipelineStageNode struct {
	Mode            string                `json:"mode"`
	State           PipelineStageState    `json:"state"`
	SessionID       string                `json:"session_id,omitempty"`
	ActiveTool      string                `json:"active_tool,omitempty"`
	GateName        string                `json:"gate_name,omitempty"`
	GateInvalidated bool                  `json:"gate_invalidated,omitempty"`
	DenyCount       int                   `json:"deny_count,omitempty"`
	LatestMessageID string                `json:"latest_message_id,omitempty"`
	Reason          string                `json:"reason,omitempty"`
	Guardrails      []StageGuardrailCheck `json:"guardrails,omitempty"` // GetThread 상세 응답에 포함 (목록은 경량 유지)
	Artifact        *StageArtifact        `json:"artifact,omitempty"`   // 해당 스테이지가 다음 단계로 전달한 Handoff Artifact
}

type ThreadPipelineSummary struct {
	AttentionLevel  AttentionLevel      `json:"attention_level"`
	AttentionReason string              `json:"attention_reason,omitempty"`
	HasEscalation   bool                `json:"has_escalation,omitempty"`
	TotalDenyCount  int                 `json:"total_deny_count,omitempty"`
	FocusStage      string              `json:"focus_stage,omitempty"`
	Stages          []PipelineStageNode `json:"stages"`
}

type SensitiveBoundarySummary struct {
	TouchedFilesCount int      `json:"touched_files_count"`
	BoundaryTags      []string `json:"boundary_tags,omitempty"` // "contract" | "policy" | "tokens"
	SensitivePaths    []string `json:"sensitive_paths,omitempty"`
}
```

- `ThreadSummary.Pipeline *ThreadPipelineSummary` (`json:"pipeline,omitempty"`)
- `ThreadDetailResponse.Pipeline *ThreadPipelineSummary` (`json:"pipeline,omitempty"`)
- `ThreadDetailResponse.SensitiveBoundary *SensitiveBoundarySummary` (`json:"sensitive_boundary,omitempty"`)

### 5.2 백엔드 파이프라인 상태 도출 규칙 (`internal/adapters/web/internal/service/pipeline_builder.go`)

`ListThreads`와 `GetThread`가 동일한 순수 함수 `buildThreadPipeline(group, sessions, gates, orderedModes)`를 사용하며, `GetThread` 상세 조회 시에만 각 스테이지의 `Guardrails`와 `Artifact`를 채워 목록 API 페이로드를 경량으로 유지합니다.

1. **스테이지 순서**: 기본 `["plan", "dev", "test", "review", "human"]`을 기준으로, 워크플로우/시맨틱 설정 또는 스레드에 실제 참여한 커스텀 모드(`qa`, `sec` 등)를 `human` 직전에 동적 삽입.
2. **상태 우선순위**: `blocked` > `invalidated` > `paused` > `running` > `passed` > `idle` 순으로 판정해 중요한 예외 신호가 절대 묻히지 않도록 보장.
3. **목록 정렬 (`open` 박스)**: `AttentionLevel (blocked > wait > none)` 우선 → 동일 그룹 내 `UpdatedAt DESC`.
4. **민감 경계 자동 감지**: `git_diff_stat.Files` 및 최신 `targets`에서 `contract/**`, `model.go`, `contract.go`, `contract_check_test.go`, `guard-policy.yaml`, `web/src/styles/tokens.css` 경로 포함 여부를 자동 태깅. (향후 `AG-13` 파일별 Unified Diff가 도입되면 동일한 요약 카드·Level 3 슬롯에 바로 결합 가능)
5. **Stage 가드레일 & Handoff Artifact 조립 (`GetThread`, 안 A — 거짓 확실성 방지)**:
   - **중간 승인 대기 노드 매핑**: `pending_approval` 메시지의 `To.Mode != "human"`이면 수신 모드 노드(`To.Mode`)에 `paused`를 부여하고, `To.Mode == "human"`일 때만 `human` 노드를 활성화(`paused` 또는 `blocked`).
   - **결정론적 가드레일 (`deterministic`)**: 영구 보존되는 **`AG-17` 전이·관문 상태(`GateEvaluationStatus`)**, **`AG-11` 승인 이력(`auto`/`manual`)**, **`Scope Lock`(`Targets`/`AllowedWritePaths`)**, 그리고 **활성 세션 정책 샌드박스(`guard-policy.yaml` 활성 규칙 + `DENY` 건수)**를 조립합니다. 단, 발신 세션이 종료되었거나 `ActiveRootID != rootID`로 전환된 경우 초록 `applied` 대신 **`unobserved` ("세션 종료/전환 — 실시간 기록 미보존")**로 표기하며, 종료 스레드(`closed`)는 `"현재 워크스페이스 정책 기준 (실시간 세션 종료)"`을 명시합니다. `PreToolUse` 50건 링버퍼 기반 명령 관측은 필수 결정론 항목에서 제외하고 활성 세션 최근 50건 내 참고 정보(`tool_exec_hint`)로만 표기합니다.
   - **비결정론적 가드레일 (`semantic`)**: 해당 모드에 활성화된 `AG-16` 시맨틱(`title`/`exit_criteria`), `AG-14` 운영자 승인 지시어(`ApproveComment`), 해당 단계 발신 메시지의 AI 보고 요약(`Summary`/`Payload` 첫 핵심 문장).
   - **Handoff Artifact (`artifact`)**: 해당 스테이지(`From.Mode == stage.Mode`)가 발신한 최신 `HandoffItem`을 `StageArtifact`(`AttemptCount`, `Description`, `References`, `Targets`, `ApproveComment`, `BoardPath`)로 매핑합니다. 동일 단계 발신 건수가 2건 이상이면 `AttemptCount`를 세팅해 반복 사이클(`fix` 재수행) 맥락을 드러냅니다.
   - **민감 경계 범위 정직화**: `SensitiveBoundarySummary`는 `GitDiffStat.Files`(워크스페이스 전체 미커밋 기준) 기반임을 UI에 명시하며, 커밋 완료(`0 files`) 시 정상 처리하고 동시 스레드 환경에서 과도한 `targets 8/8 일치` 확정 문구를 사용하지 않습니다.

### 5.3 프론트엔드 계약 및 디자인 토큰 (`web/src/contract/`, `web/src/styles/tokens.css`)

- `web/src/contract/schema.ts`: Go 신규 타입 1:1 미러링 (`StageGuardrailCheck`, `StageArtifact`, `PipelineStageNode` 포함).
- `web/src/contract/components.ts`: `PolicyCatalogTab = 'workflow' | 'semantics' | 'trust' | 'rules'`, `ThemeMode = 'light' | 'dark'`, `PipelineGraphProps`, `DecisionSummaryCardProps`, `StageInspectorProps`, `SessionEventAccordionProps` 추가.
- `web/src/styles/tokens.css` 시인성·테마 전면 개편 (컴포넌트 코드 변경 없이 토큰 레벨에서 라이트/다크 전환):
  - **90% 무채색 베이스 + 10% 절제된 신호색**:
    - **기본 테마 (`:root` / `@theme`) = 중립 고대비 라이트 모드**: 캔버스 `#F6F7F9`, 카드 `#FFFFFF`, 구분선 `#E5E7EB`/`#D1D5DB`, 주 텍스트 `#111827`, 보조 `#374151`/`#6B7280`. 그라데이션과 고채도 파스텔 남발을 금지하고, 통과 단계(`✓`)는 무채색 칩 + 작은 에메랄드 체크 점(`#15803D`)만 사용해 멈춘 노드(`#B45309`/`#BE123C`)에 시선을 집중.
    - **선택 테마 (`[data-theme="dark"]`) = 중립 차콜 다크 모드**: `#0D1117` 캔버스 + `#161B22` 카드 + `#29303A` 구분선, 텍스트 `#E6EDF3`/`#8B949E`(WCAG AA+ 보정). `localStorage` 영속화 및 `AppShell` 헤더 토글 제공.
  - **형태 문법 분리 (Shape Grammar)**: 파이프라인 스텝 = `6px` 칩, 예외 태그 = `4px` 컴팩트 태그(정상 상태 미사용), 버튼 = `6px` 사각 CTA, 상태 표시 = `7px` 원형 점(Dot) + 텍스트.
  - **타이포그래피 스케일 상향 (`10~12.5px` 전면 퇴출, `13px` 엄격 하한)**:
    - `--text-page-title: 1.25rem` (`20px`)
    - `--text-section-title: 1rem` (`16px`)
    - `--text-body: 0.9375rem` (`15px`, 행간 `1.55`)
    - `--text-meta` / `--text-code` / 예외 태그(`.tag`): `0.8125rem` (`13px` 하한선 고정)
  - **반응형 & 접근성 기준**:
    - 커스텀 모드(`QA`, `SEC` 등 6~7노드) 대응을 위해 `<= 1180px` 뷰포트에서 `.calm-row`를 2행 전환하고 파이프라인 트랙 컴팩트 패딩 적용.
    - 모든 파이프라인 스텝 칩·헤더 컨트롤에 일관된 `focus-visible` 링과 상태 설명 `aria-label`(예: `DEV 단계 · 차단됨`) 필수 적용.
  - **파이프라인·개입 전용 시맨틱 토큰**: `--color-pipeline-connector`, `--color-pipeline-connector-passed`, `--color-step-passed-bg`, `--color-step-passed-border`.
- **토큰 준수 불변식**: 모든 Vue 컴포넌트는 `@theme` 시맨틱 토큰 클래스만 사용하며 원시 색상(`#hex`, `rgb()`, `bg-slate-*`), 인라인 `style=`, 임의 대괄호 값(`[...]`), `<style>` 블록을 금지합니다.

---

## 6. 단계별 구현 계획 및 검증 기준

### Stage 1: 백엔드 파이프라인 요약 + Level 1 (Calm Header & 파이프라인 보드)
- **계약(PLAN)**: Go/TS 스키마(`ThreadPipelineSummary`, `StageGuardrailCheck`, `StageArtifact`, `SensitiveBoundarySummary`), 컴포넌트 계약, `tokens.css` 토큰 추가.
- **구현(DEV)**:
  - `internal/adapters/web/internal/service/pipeline_builder.go` + `thread_service.go` 통합 (중간 단계 `paused` 매핑, `unobserved` 판정, `AttemptCount` 계산 포함)
  - `web/src/components/layout/AppShell.vue` Calm Header 개편 (`otherVaultsPendingCount` 유지, `Strict HITL` 해제 인라인 2단계 확인, `WF` 이상 상태 점등 조건, 알림 허용 진입점, 헤더 라이트/다크 테마 토글)
  - `web/src/components/thread/PipelineGraph.vue` 신규 구현 (`focus-visible`, `aria-label`, 커스텀 모드 반응형 포함)
  - `web/src/components/thread/ThreadListPane.vue` 2그룹 파이프라인 보드 구현 (**Stage 1 과도기 동작**: 노드 클릭 시 Stage 2 구현 전까지 기존 `ThreadDetailPane`으로 자연스럽게 폴백 이동)
- **검증(TEST & REVIEW)**: 백엔드 파이프라인 상태 도출·중간 대기·`unobserved`·커스텀 모드·우선순위 테스트(`ag19_pipeline_api_test.go`), 프론트엔드 Level 1 보드·Calm Header 테스트(`ag19_pipeline_ui.test.ts`), `make review-web` 통과.

### Stage 2: Level 2 (3유형 CTA 의사결정 카드 + Stage 가드레일·Artifact 인스펙터) + Level 3 (심층 접힘 · 세션 아코디언 · 정책 4-서브탭)
- **구현(DEV)**:
  - `web/src/components/thread/DecisionSummaryCard.vue` 신규 구현 (3유형 CTA 분기 · `AG-14` 프리셋 피커/저장/관리 유지 · 핵심 Reference 칩 통합 · 결정론적/AI 보고 근거 분리 · 다중 대기 `+N건` 배지)
  - `web/src/components/thread/StageInspector.vue` 신규 구현 (실행 단계 전용 — `HUMAN` 중복 노출 없음, 결정론적/비결정론적 가드레일 + `unobserved` + Handoff Artifact/AttemptCount 표시, `References` 클릭 시 파일 프리뷰 드로어 직행)
  - `web/src/components/thread/ThreadDetailPane.vue` 개편 (헤더 `이전/다음`·`종료/다시 열기`·`삭제` 유지 + 통합 스테퍼 + 승인 대기 시 상단 `DecisionSummaryCard` 유지 + 하단 `StageInspector` 및 Level 3 기본 접힘 아코디언)
  - `web/src/components/session/SessionEventAccordion.vue` 신규 구현 + `SessionDetailPane.vue` 적용 (`ALLOW` 그룹 접힘, `DENY` 상시 강조 및 정책 규칙 직행 링크)
  - `web/src/components/policy/PolicyCatalogPane.vue` 4개 서브 탭(`workflow` / `semantics` / `trust` / `rules`) 분리
  - `make build-web-full` SPA 임베드 에셋 동기화
- **검증(TEST & REVIEW)**:
  - Level 2 10초 카드 내 승인/반려·인라인 지시어 동작, Level 3 기본 접힘/펼침, 세션 `ALLOW` 그룹 접힘, 정책 4-서브탭 전환 단위 테스트 전량 통과
  - `make review-web`, `make test-frontend`, `make contract-check-frontend` 전량 0 오류 통과

---

## 7. 프로토타입 검토 가이드

[`doc/task/ag19_prototype/index.html`](./ag19_prototype/index.html)을 브라우저에서 열고 상단 데모 바 또는 화면 요소를 직접 클릭해 아래 항목이 기대한 결과물과 일치하는지 확인해 주세요.

1. **Level 1 (`파이프라인 보드`)**: `개입 필요`와 `자율 진행 중`의 시각 대비가 3초 스캔에 충분한지, 상단 Calm Header의 `HOTL | Strict HITL` 세그먼트가 직관적인지
2. **Level 2 (`[⏸ HUMAN]` / `[✕ DEV]` 클릭)**: 단일 10초 의사결정 카드의 3개 기둥(① 변경 범위·민감 경계 / ② 검증·관문·안전 / ③ 핵심 판단 포인트)과 하단 즉시 승인 바의 정보 밀도가 적절한지
3. **Level 3 (`하단 아코디언` / `세션 로그` / `정책 서브탭`)**: 기본 접힘 정책과 4개 서브탭 구성이 일상 관제 시선을 방해하지 않으면서 필요한 심층 정보에 빠르게 닿는지
