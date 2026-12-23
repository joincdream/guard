# AG-22: 단계별 Input/Output 비교 뷰, 가드레일 하단 분리 및 라이브 세션 출력 미리보기 (1단계) 설계서

- **이슈/작업 ID**: `AG-22` — `[Guard Web] 단계 상세 화면 좌/우 Handoff I/O 개편, 컴팩트 승인 바 통합, PTY 마지막 출력 미리보기 및 외부 레퍼런스(A안)`
- **작성일**: 2026-12-23
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/29_ag21_execution_step_trail_plan.md`](./29_ag21_execution_step_trail_plan.md), [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](./28_ag19_hotl_pipeline_ui_plan.md)

---

## 1. 배경 및 의사결정 확정 사항

`AG-21`로 시간순 실행 트레일(`#1 PLAN → #2 DEV → #3 TEST ...`)이 도입되었으나, 스레드 상세 화면의 정보 위계에 4가지 실사용 병목이 남아 있습니다.

1. **시선-중요도 역전**: `StageInspector`의 좌측 50%를 평시에도 대부분 `"적용됨"`인 가드레일 감사 카드가 차지하고, 우측 50%는 `outgoingMsg ?? incomingMsg` 단 1건의 Artifact만 노출해 *"무엇을 받아서 무엇을 넘겼는가"* 비교가 불가능합니다.
2. **승인 카드와 인스펙터 중복**: 승인 대기(`pending_approval`) 상태에서 상단 `DecisionSummaryCard`와 하단 `StageInspector`가 같은 핸드오프 내용을 중복 표시합니다.
3. **최초 단계(`#1`) 컨텍스트 공백 & 외부 레퍼런스 미지원**: `#1 PLAN`은 이전 핸드오프가 없으며, 작업계획서·Jira 티켓 키/URL 같은 외부 레퍼런스를 구분해 보여주지 못합니다.
4. **현재 세션 가시성 부재**: 활성 세션이 `WORKING`/`IDLE` 상태인지만 보일 뿐 마지막 터미널 출력 내용을 알 수 없어 로컬 터미널로 매번 전환해야 합니다.

### 확정된 설계 선택 (사용자 승인 완료)
1. **외부 레퍼런스(Jira 등) 처리 — A안**: 기존 `--ref` 필드에 워크스페이스 파일 경로뿐 아니라 외부 URL(`https://...`) 및 이슈 티켓 키(`AG-22`, `PROJ-123`)를 함께 허용(기존 백엔드 `HandoffItem.ValidateWithModes` 이미 허용)하고, 프론트엔드에서 자동 분류·안전 렌더링합니다.
2. **세션 출력/제어 범위 — 1단계**: 좌/우 Input·Output 개편 + 가드레일 하단 이동(예외 승격) + **Go PTY 링버퍼 기반 "마지막 출력 미리보기"** + **기존 Control Socket 기반 빠른 프롬프트 전송** (`xterm.js` 풀 터미널 드로어는 2단계로 분리).
3. **승인 대기 카드 통합**: 상단 `DecisionSummaryCard`를 **컴팩트 의사결정 액션 바**로 통합하고, 아래 **좌(요청 Input) ↔ 우(결과 Output)** 비교 뷰를 보며 즉시 승인/반려할 수 있게 결합합니다.

---

## 2. 목표 정보 위계 (Target IA) 및 시나리오별 레이아웃

```text
┌─────────────────────────────────────────────────────────────────────────────┐
│ [스레드 제목]  #1 ✓PLAN → #2 ✓DEV → #3 ●TEST (선택됨)         [종료] [삭제]  │
│ 워크플로우 관문: ✓ test-verify · ○ review-approve             [최종 보고 잠김]│
├─────────────────────────────────────────────────────────────────────────────┤
│ (승인 대기 시 · 컴팩트 액션 바)                                              │
│ ⏸ 승인 대기: DEV → TEST (VERIFY) · 6 files · Scope Lock · DENY 0            │
│ [승인 지시어 입력 / 프리셋 ▾]                              [승인] [반려]      │
├─────────────────────────────────────────────────────────────────────────────┤
│ (현재 활성 단계 & 세션 연결 시 · 라이브 세션 출력 바)                         │
│ ● WORKING · session a1b2c3 · go test · 42s      [새로고침] [일시정지] [세션 ↗]│
│ ┌─ 마지막 터미널 출력 (PTY 링버퍼 스냅샷, 펼침/접기 토글) ─────────────────┐ │
│ │ PASS  guard/internal/core (0.14s)                                       │ │
│ │ RUN   TestPipelineBuilder_DualArtifacts                                 │ │
│ └─────────────────────────────────────────────────────────────────────────┘ │
│ [에이전트에게 빠른 프롬프트 전송... (Enter)                        ] [전송]  │
├─────────────────────────────────────┬───────────────────────────────────────┤
│ 📥 좌측 컬럼 (Input / 작업 기점)     │ 📤 우측 컬럼 (Output / 진행 현황)      │
│ • 받은 Handoff (또는 #1 작업 기점)   │ • 넘긴 Handoff (또는 진행 중 변경점)   │
│ • 요약 · 목표/체크리스트 · 본문      │ • 요약 · 변경/검증 내역 · 본문         │
│ • 참조: 파일 프리뷰 / 외부 링크 / 티켓│ • 참조 · Scope Lock · 승인/반려 상태  │
│ • Scope Lock · 운영자 승인 지시어    │ • 공유 보드 경로 & 메시지 ID           │
├─────────────────────────────────────┴───────────────────────────────────────┤
│ ▼ 세부 정보 & 심층 근거 (기본 접힘 · DENY/무효화 시 상단 헤더 경고 배지 승격) │
│ ▸ 🛡️ 적용된 가드레일 (결정론적 3/3 정상 · 시맨틱 2/2)                       │
│ ▸ 💬 메시지 타래 원문 (N건)                                                  │
│ ▸ 📄 변경 파일 & Git Diff (M files)                                          │
│ ▸ 📋 공유 보드 원문 (.guard/board/...)                                       │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 2.1 6가지 단계 상태별 좌/우 컬럼 매핑 규칙

| # | 선택된 단계 상태 | 좌측 컬럼 (`Input`) | 우측 컬럼 (`Output`) |
| :--- | :--- | :--- | :--- |
| **1** | **`#1` 최초 단계** (`step_index === 1 && !incoming_artifact`) | **🧭 작업 기점 & 레퍼런스 (Origin Context)**: 스레드 제목, 초기 목표(`details.goal`), 수용 기준/제외 범위, 분류된 **외부 티켓/링크(Jira 등)** + **작업계획서·참조 문서** (`outgoing_artifact` 기반 추출) | **📤 넘긴 작업 (`PLAN → DEV`)**: `outgoing_artifact` 전문(라우트, 타입, 요약, 본문 마크다운, Scope Lock 대상, 승인 상태/코멘트) |
| **2** | **완료된 중간 단계** (`incoming && outgoing`) | **📥 받은 작업 (`from → mode`)**: `incoming_artifact` (요약, 목표/요구사항, 본문, 참조, Scope Lock, 운영자 지시어) | **📤 넘긴 작업 (`mode → to`)**: `outgoing_artifact` (요약, 변경/검증 결과, 본문, 참조, 대상, 승인/반려 사유) |
| **3** | **승인 대기 수신 단계 (`paused`, `incoming.status === 'pending_approval' && !outgoing`)** | 직전 단계(`prevStage`)의 `incoming_artifact`가 있으면 **📥 이전 단계 요청 (`#N-1`이 받은 지시)** 표시; 없으면(`#1→#2` 최초 승인 대기) **📥 수신 예정 작업 (`incoming_artifact`)** 표시 | 직전 단계 `incoming_artifact`가 있으면 **📤 승인 대기 제출 결과 (`incoming_artifact`, 즉 `from → mode`)** 를 배치해 **좌(요청)↔우(결과) 1:1 비교** 완성; 최초 승인 대기(`#1→#2`)면 **📋 승인 전 실행 컨텍스트**(대상 세션 상태, Scope Lock 미리보기, Git Diff 파일 요약) 표시 |
| **4** | **현재 진행 중 단계 (`running`, `incoming && !outgoing`)** | **📥 받은 작업 (`from → mode`)**: `incoming_artifact` (운영자 지시어·Scope Lock 포함) | **⏳ 진행 중 작업 현황**: 연결 세션의 최근 도구 호출 요약(최대 5건) + 현재 워크스페이스 변경 파일(`git_diff_stat.files`) + `"다음 Handoff 작성 대기 중"` 안내 |
| **5** | **`HUMAN` 단계 (최종 보고 / 에스컬레이션)** | 직전 단계 `incoming_artifact` 또는 스레드 기점 요약 | **📨 최종 보고 / 에스컬레이션 내용 (`incoming_artifact`)**: 요약, 본문 마크다운, 참조 문서, 변경 파일 요약 (`DecisionSummaryCard`는 상단 컴팩트 액션 바 역할만 수행해 중복 제거) |
| **6** | **종료된 스레드 (`closed`)** | 위 1/2/5 규칙 동일 적용 (라이브 세션 출력 바는 미노출, `"실시간 세션 종료"` 배지 유지) | 위 1/2/5 규칙 동일 적용 |

---

## 3. 기능별 상세 설계

### 3.1 A안: 레퍼런스 자동 분류 (`web/src/utils/references.ts`)

기존 `references: string[]` 필드를 그대로 유지하면서 프론트엔드 공용 순수 유틸 `classifyReference(raw: string)`로 항목을 3종으로 분류합니다.

1. **`url` (외부 링크)**: `^https?:\/\/\S+$` (대소문자 무시, `http:`/`https:` 스킴만 명시적 허용 — `javascript:`, `data:`, `file:` 등 위험 스킴은 절대 `<a href>`로 렌더링 금지).
   - 라벨: 호스트+경로 축약(Jira `/browse/PROJ-123` 패턴이면 `PROJ-123` 배지 병기).
   - 동작: `<a :href="safeUrl" target="_blank" rel="noopener noreferrer">` 새 탭 열기.
2. **`ticket` (이슈/Jira 티켓 키)**: `^[A-Z][A-Z0-9_]{1,9}-\d+$` (예: `AG-22`, `PROJ-123`, `AN-81`).
   - 동작: `openFile()`을 호출하지 않고(404 방지) 티켓 전용 칩으로 표시 + 클릭 시 클립보드 복사(토스트 안내).
3. **`file` (워크스페이스 파일 경로)**: 그 외 모든 항목.
   - 동작: 기존과 동일하게 `emit('openFile', path)`로 `FilePreviewDrawer` 오픈.

적용 범위: `StageInspector.vue`(Origin Context + 좌/우 Artifact), `DecisionSummaryCard.vue`, `MessageCard.vue`.

### 3.2 백엔드 듀얼 Artifact 확장 (`pipeline_builder.go`)

- `buildStepArtifact`를 확장해 스텝당 `IncomingArtifact`와 `OutgoingArtifact`를 모두 생성합니다(`IncludeDetail: true`일 때).
  - `IncomingArtifact`: `step.incomingMsg != nil`이면 `direction: "incoming"`으로 생성.
  - `OutgoingArtifact`: `step.outgoingMsg != nil`이면 `direction: "outgoing"`으로 생성.
  - `Artifact` (하위 호환 필드): `OutgoingArtifact != nil`이면 `OutgoingArtifact`, 아니면 `IncomingArtifact`를 그대로 유지(기존 AG-19/AG-21 호출자·테스트 100% 호환).
- 각 `StageArtifact`에 다음 필드를 채웁니다:
  - `Details`: `msg.Details` 복사 (goal, acceptance_criteria, out_of_scope, changes_summary, test_commands, verification_focus, defect_id, severity, expected, actual, questions, options, escalation).
  - `Payload`: `strings.TrimSpace(msg.Payload)` (응답 크기 보호를 위해 최대 16,000 runes로 안전 절단).
  - `CreatedAt`: `&msg.CreatedAt`.

### 3.3 Go PTY 출력 링버퍼 & Control Socket `tail` 프로토콜 (1단계)

#### (1) `internal/adapters/launcher/pty_output_buffer.go` (신규)
- `launcher.go`의 PTY 읽기 고루틴(`io.Copy(l.stdout, ptmx)`)을 `io.Copy(io.MultiWriter(l.stdout, outputBuf), ptmx)`로 확장합니다.
- **스레드 안전성**: `sync.Mutex`로 `Write([]byte)`와 `Tail(n int)` 보호 (`-race` 무결함).
- **ANSI/제어문자 정제 (TUI 깨짐 방지)**:
  - CSI 시퀀스(`\x1b\[[0-9;?]*[ -/]*[@-~]`), OSC 시퀀스(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`), 2바이트 ESC(`\x1b[@-Z\\-_]`) 제거.
  - `\r`(Carriage Return, `\n` 미동반): 현재 작성 중인 행 버퍼를 0번 인덱스로 리셋해 스피너/진행률 갱신이 수십 줄로 복제되는 현상 방지.
  - `\b`(Backspace): 현재 행의 마지막 rune 삭제.
  - `\x00-\x08`, `\x0b-\x0c`, `\x0e-\x1f`, `\x7f` 제거(`\t`는 공백 2칸으로 치환).
- **메모리 상한**:
  - 최대 보관 행 수: `200`행 (원형 링버퍼).
  - 단일 행 최대 길이: `1024` runes.
  - `Tail(n int)`: `n`을 `1..100` 범위로 클램핑(기본 `20`), 연속 빈 줄을 1줄로 축약하고 후행 빈 줄 제거 후 최신 `n`행 + 마지막 쓰기 시각(`UpdatedAt`) 반환.

#### (2) `internal/adapters/launcher/pty_control.go` 프로토콜 확장
기존 `{"type":"prompt","text":"..."}`를 100% 유지하면서 읽기 전용 `tail` 요청을 추가합니다.

- 요청: `{"type":"tail","lines":20}\n`
- 응답: `{"ok":true,"lines":["..."],"updated_at":"2026-12-23T05:30:00Z"}\n`
- 보안/상한:
  - 기존 `0600` 권한 Unix 도메인 소켓(`~/.guard/sessions/<id>.sock`), `controlSocketTimeout = 2s`, 응답 크기 `<= 64KB`(초과 시 오래된 앞 줄부터 절단해 64KB 이내 보장).
  - 하위 호환: `startControlSocket`은 기존 시그니처를 유지하거나 `startControlSocketWithTail(sockPath, onPrompt, onTail)`를 추가해 기존 테스트 호출을 깨지 않습니다.

#### (3) `internal/hub/handoff/pusher.go` 소켓 조회 함수 추가
- `ReadSessionOutput(ctx context.Context, sessMgr *session.Manager, targetSess *session.Session, lines int) (linesOut []string, updatedAt time.Time, available bool, canPrompt bool, reason string)` (또는 구조체 반환) 추가.
- 기존 `resolveLiveControlSocket` + `validateControlSocketPath`(심볼릭 링크 차단, 세션 디렉토리 탈출 차단, `PID` 생존 확인)를 그대로 재사용합니다.
- **구버전 런처 하위 호환**:
  - 소켓 자체가 없거나 PID 종료 → `available=false, canPrompt=false, reason="socket_unavailable"`.
  - 소켓 응답이 `{"ok":false,"error":"unsupported type"}` → 구버전 `guard` 바이너리로 실행된 세션이므로 **`available=false, canPrompt=true, reason="unsupported_launcher"`** 반환 (UI에서 최근 도구 이벤트 폴백 + 빠른 프롬프트는 정상 허용!).
  - 정상 응답 → `available=true, canPrompt=true, lines=resp.Lines, updatedAt=resp.UpdatedAt`.

#### (4) `guard-web` API / Service / Storage 확장
- **`GET /api/sessions/{id}/output?lines=20`**:
  - `lines` 쿼리 미지정 시 기본 `20`, 정수가 아니거나 `<= 0`이면 `400 INVALID_INPUT`, `> 100`이면 `100`으로 클램핑.
  - 워크스페이스 격리: `sessionRepo.ensureWorkspaceSession(id)`로 다른 Vault 세션 접근 차단 (`404 NOT_FOUND`).
  - 응답 DTO: `schema.SessionOutputResponse`.
- **`POST /api/sessions/{id}/prompt`**:
  - 요청 DTO: `schema.SendSessionPromptRequest { Text string }` (`Validate()`: 공백 불가, 최대 2000자).
  - 동작: 워크스페이스 세션 검증 → `handoff.PushRawPrompt` 재사용(제어문자 sanitization 적용) → 시스템 로그(`SystemLogCategorySession`) 발행 + `events.Notify()`.
  - 응답 DTO: `schema.SendSessionPromptResponse { SessionID, Pushed, PushReason }`.

### 3.4 프론트엔드 컴포넌트 개편

#### (1) `DecisionSummaryCard.vue` — 컴팩트 액션 바 모드 (`compact?: boolean`)
- `compact === true`일 때:
  - 기존 대형 카드의 본문/상세/참조/타겟 블록을 생략하고, **1~2행 컴팩트 의사결정 바**로 렌더링합니다:
    - 상단 1행: 상태 아이콘 + 라우트(`DEV → TEST · VERIFY`) + 핵심 3-시그널 요약 배지(`N files`, 민감 경계 태그, `Scope Lock`, `DENY N`, `extraPendingCount`).
    - 하단 1행: 인라인 승인 지시어 입력창 + 프리셋 선택/관리 버튼 + 주요 액션 버튼(`승인`/`반려`, 최종 보고 시 `승인 후 종료`/`확인만`/`추가 지시`, 에스컬레이션 시 `회신`/`반려`).
- `compact === false` (미지정 포함): 기존 전체 카드 렌더링을 유지해 독립 사용처·기존 테스트와 호환됩니다.

#### (2) `StageInspector.vue` — 라이브 출력 바 + 좌/우 I/O + 하단 가드레일
1. **헤더**:
   - `#<step_index> <MODE>` + `현재 단계`/`과거 단계` 배지 + 사유(`stage.reason`).
   - **예외 승격(Exception Promotion)**: 가드레일 중 `status === 'violated'`가 1건 이상이거나 `stage.deny_count > 0` 또는 `stage.gate_invalidated`이면 헤더 우측에 경고 칩(`🛡️ 가드레일 경고 N건`)을 노출하고, 클릭 시 하단 가드레일 섹션을 펼치고 스크롤합니다.
   - 세션 이동 버튼(`세션 <shortId> ↗`).
2. **라이브 세션 출력 & 빠른 프롬프트 바** (`stage.is_current && threadStatus !== 'closed' && boundSession`일 때만 노출):
   - 상태 라인: `WORKING / IDLE / PAUSED` + `current_tool` + 경과 시간 + `[새로고침]` + `[일시정지]`(미정지 시).
   - 출력 박스(`bg-code-bg border-border-subtle font-mono text-code`):
     - `sessionOutput?.available === true`: 최근 출력 라인 렌더링 (기본 6줄 표시, 라인 수가 더 많으면 `[전체 펼치기 (N줄)]` 토글, 출력 비어 있으면 `"아직 캡처된 터미널 출력이 없습니다."`).
     - `sessionOutput?.available === false`:
       - `boundSession.events` 최근 3건 도구 호출을 깔끔한 폴백 타임라인으로 표시하고, 사유 안내(`unsupported_launcher`: `"구버전 런처 세션 · 재시작 시 실시간 PTY 출력 활성화"`, `socket_unavailable`: `"PTY 제어 소켓 미연결"`).
   - 빠른 프롬프트 바 (`sessionOutput?.can_prompt !== false`이고 세션 활성 시):
     - 텍스트 입력(`maxlength="2000"`, `Enter`로 전송) + `[전송]` 버튼 → `emit('sendPrompt', boundSession.id, text)`.
3. **좌/우 2컬럼 I/O 비교 그리드 (`grid-cols-1 gap-4 lg:grid-cols-2`)**:
   - §2.1 표의 6가지 상태에 따라 좌(`Input` / `Origin Context`)·우(`Output` / `In Progress` / `Pre-Approval Context`) 렌더링.
   - 각 Artifact 카드 구성: 라우트·타입·승인 방식 배지 → `description`(제목) → 구조화 `details`(goal/acceptance_criteria/changes_summary/verification_focus/test_commands/questions 등) → `payload` 본문(600자 초과 시 `[본문 펼치기]` 접이식) → 분류된 `references`(파일 프리뷰 / 외부 링크 / 티켓 키) → `targets`(Scope Lock) → `approve_comment` / `reject_reason` → `board_path` & `message_id`.
4. **하단 접이식 가드레일 섹션**:
   - 기본 상태: **접힘** (단, `violated` 건수가 1건 이상이면 자동 펼침).
   - 접힌 요약 바: `🛡️ 적용된 가드레일 · 결정론적 X건 · 시맨틱 Y건 · [정상 | 경고 Z건]  [펼치기 ▾]`.
   - 펼쳤을 때: 기존 결정론적/비결정론적 2-Track 카드 그대로 렌더링 (`openPolicyRule` 링크 유지).

#### (3) `ThreadDetailPane.vue` & `App.vue` & `SessionDetailPane.vue`
- `ThreadDetailPane.vue`:
  - `selectedStageNode`: 기존에 pending `HUMAN` 스텝일 때 숨기던 분기를 제거하고, 모든 스텝에 `StageInspector`를 표시합니다. 대신 `DecisionSummaryCard`에 `:compact="Boolean(selectedStageNode)"`를 전달해 승인 대기 시 상단 컴팩트 액션 바 + 하단 좌/우 I/O 비교가 중복 없이 결합되도록 합니다.
  - `prevStage` 계산: `pipelineStages`에서 현재 포커스 스텝 바로 이전(`idx - 1`) 노드를 `StageInspector`에 전달합니다.
  - `boundSession` 계산: `stage.session_id`에 일치하는 `sessions` 항목을 찾아 `StageInspector`에 전달합니다.
  - 현재 활성 스텝 포커스 시(및 수동 새로고침 클릭 시) `emit('refreshSessionOutput', boundSession.id)` 호출.
- `App.vue`:
  - `useSessionStore`의 `sessionOutputs`, `fetchSessionOutput`, `sendSessionPrompt`를 `ThreadDetailPane`과 `SessionDetailPane`에 연결합니다.
  - SSE `sessions_updated` 수신 시 현재 보고 있는 활성 스텝(또는 세션 상세)의 `sessionId`에 대해 출력을 갱신합니다.
- `SessionDetailPane.vue`:
  - `실시간 세션 제어` 아래(도구 호출 로그 위)에 동일한 **최근 PTY 터미널 출력 미리보기 + 빠른 프롬프트 전송 바** 섹션을 추가해 세션 상세 화면에서도 터미널 이동 없이 상태를 확인·개입할 수 있게 합니다.

#### (4) 디자인 토큰 준수 (`web/src/styles/tokens.css`)
- 신규 raw 색상 추가 없이 기존 `@theme` 시맨틱 토큰(`bg-canvas`, `bg-surface`, `bg-surface-subtle`, `bg-code-bg`, `text-fg-*`, `border-border-*`, `status-*`)만 사용합니다.
- `<style>` 블록, 인라인 `style=`, raw Tailwind 팔레트(`bg-slate-*` 등), 임의 대괄호 값(`[...]`) 금지.

---

## 4. 계약 변경 명세 (Stage 0 — PLAN 동결)

모든 계약 변경은 기존 필드를 깨지 않는 **순수 확장(Additive)** 입니다.

### 4.1 Go 계약
- [`internal/adapters/web/contract/schema/thread.go`](../../internal/adapters/web/contract/schema/thread.go):
  - `StageArtifact`: `+ Details *MessageDetails`, `+ Payload string`, `+ CreatedAt *time.Time`
  - `PipelineStageNode`: `+ IncomingArtifact *StageArtifact`, `+ OutgoingArtifact *StageArtifact` (`Artifact` 유지)
- [`internal/adapters/web/contract/schema/session.go`](../../internal/adapters/web/contract/schema/session.go):
  - `+ SessionOutputResponse`
  - `+ SendSessionPromptRequest` (with `Validate()`)
  - `+ SendSessionPromptResponse`
- [`internal/adapters/web/contract/service.go`](../../internal/adapters/web/contract/service.go):
  - `SessionService`: `+ GetOutput(ctx, sessionID, lines)`, `+ SendPrompt(ctx, sessionID, req)`
- [`internal/adapters/web/contract/storage.go`](../../internal/adapters/web/contract/storage.go):
  - `SessionRepo`: `+ ReadOutput(ctx, id, lines)`, `+ PushPrompt(ctx, id, prompt)`

### 4.2 TypeScript 계약
- [`web/src/contract/schema.ts`](../../web/src/contract/schema.ts): Go 스키마 1:1 미러링 (`StageArtifact`, `PipelineStageNode`, `SessionOutputResponse`, `SendSessionPromptRequest`, `SendSessionPromptResponse`).
- [`web/src/contract/api.ts`](../../web/src/contract/api.ts): `+ SessionLiveApiClient` (`getSessionOutput`, `sendSessionPrompt`), `ApiClient`에 `Partial<SessionLiveApiClient>` 확장.
- [`web/src/contract/store.ts`](../../web/src/contract/store.ts): `SessionStoreContract`에 `sessionOutputs`, `fetchSessionOutput`, `sendSessionPrompt` 추가.
- [`web/src/contract/components.ts`](../../web/src/contract/components.ts): `DecisionSummaryCardProps.compact`, `StageInspectorProps/Emits`, `ThreadDetailPaneProps/Emits`, `SessionDetailPaneProps/Emits` 확장.

---

## 5. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서 작성 + Go/TS 계약 파일 동결 | `gofmt` 확인, DEV 구현 핸드오프 발행 |
| **Stage 1** | `DEV` | `launcher`(PTY 링버퍼·`tail` 소켓), `handoff/pusher`(소켓 조회), `web` 백엔드(듀얼 Artifact·output/prompt API), `web/src`(레퍼런스 분류·컴팩트 승인 바·좌/우 `StageInspector`·하단 가드레일·라이브 출력 미리보기·`SessionDetailPane` 연동) 구현 + `make build-web-full` SPA 빌드 | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | Go 단위·동시성(`-race`) 테스트(PTY 링버퍼 ANSI/`\r` 정제, `tail` 소켓, 구버전 `unsupported_launcher` 폴백, 워크스페이스 격리, `pipeline_builder` 듀얼 Artifact) + Frontend Vitest 테스트(레퍼런스 3종 분류/XSS 방어, 6가지 단계 I/O 매핑, 가드레일 기본 접힘 및 위반 시 자동 펼침/경고 승격, 컴팩트 승인 바 통합, 라이브 출력/프롬프트) + 기존 회귀 전량 검증 | `make review-web`, `make test-frontend`, `go test -race ./...` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + 보안(소켓 경로 검증, `http/https` 스킴 화이트리스트, 워크스페이스 격리)·동시성·UX 중복 제거 감사 | `doc/review/` 리포트 작성 후 `PLAN` 승인 회신 |

---

## 6. 보안·회귀 주의사항

1. **외부 링크 XSS 방지**: `classifyReference`에서 `javascript:`, `vbscript:`, `data:` 등은 절대 `url`로 분류하지 않고 일반 문자열/파일 취급합니다.
2. **프롬프트 인젝션 방지**: `POST /api/sessions/{id}/prompt`는 기존 `PushRawPrompt`의 제어문자 제거(`sanitizeTerminalPrompt`)와 `ptyWriter` 뮤텍스 직렬화를 반드시 통과합니다.
3. **PTY 출력 민감/과대 데이터 방어**: 링버퍼는 200행·행당 1024 runes, 소켓 응답은 64KB 상한을 강제합니다.
4. **기존 테스트 호환성**:
   - `StageArtifact` 기존 `artifact` 필드와 `DecisionSummaryCard` 기본(`compact=false`) 모드를 유지해 기존 `AG-14`/`AG-19`/`AG-21` 테스트의 파괴를 최소화합니다.
   - `ThreadDetailPane`에서 `HUMAN` 스텝에 `StageInspector`를 표시하고 `DecisionSummaryCard`를 `compact` 모드로 전환하는 변경에 해당하는 기존 테스트 단언은 `TEST` 단계에서 `AG-22` 스펙에 맞춰 갱신합니다.
