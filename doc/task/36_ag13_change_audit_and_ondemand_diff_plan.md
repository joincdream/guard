# AG-13: Git Diff 탭을 HITL/HOTL 변경 감사(Change Audit) 및 On-Demand Diff 뷰로 개편 설계서

- **Jira 이슈**: `AG-13` — `[Guard Web] Git Diff 탭을 HITL/HOTL 변경 감사(Change Audit) 및 On-Demand Diff 뷰로 개편`
- **작성일**: 2026-12-24
- **작성 모드**: `PLAN`
- **선행 설계**: [`doc/task/28_ag19_hotl_pipeline_ui_plan.md`](./28_ag19_hotl_pipeline_ui_plan.md), [`doc/task/30_ag22_stage_io_and_live_output_plan.md`](./30_ag22_stage_io_and_live_output_plan.md)

---

## 1. 배경 및 목표

현재 `guard-web` 스레드 상세의 [GitDiffPanel.vue](../../web/src/components/thread/GitDiffPanel.vue)는 `git diff --stat` 결과(요약 1줄 + 파일명 평면 목록)만 출력합니다.

- **HITL/HOTL 감사 근거 부족**: 변경 파일이 핸드오프에서 약속한 `Targets` 범위 안인지, 계약·정책·의존성·테스트 삭제 같은 고위험 경계를 건드렸는지 한눈에 알 수 없습니다.
- **코드 변경 확인 불가**: 특정 파일의 실제 추가/삭제 라인(`+/-`)을 확인하려면 터미널이나 IDE로 전환해야 합니다.
- **미추적(Untracked)/스테이징 변경 누락**: 현재 `git diff --stat`은 unstaged tracked 파일만 보므로, 에이전트가 새로 생성한 파일이나 `git add`된 변경이 누락됩니다.

### 목표
1. **10초 감사(Change Audit)**: 상단 **Audit Signal Bar**에서 `Targets` 일치 여부 · 민감 경계 경고 · 검증 게이트 증거 요약을 즉시 확인.
2. **위험도·역할 기반 그룹핑**: `범위 외 변경` → `계약·정책·의존성 민감 경계` → `허용 범위 구현(프로덕션/테스트/문서/설정)` 순으로 우선순위 정렬.
3. **On-Demand Unified Diff 아코디언**: 기본은 파일별 1줄 요약으로 접어두고, 클릭한 파일만 `GET /api/git/diff?path=...(&base=...)`로 지연 로드해 인라인 Unified Diff 표시.

---

## 2. 아키텍처 및 백엔드 상세 설계

### 2.1 풍부한 Git 변경 메타데이터 수집 (`internal/adapters/web/internal/storage/git_inspector.go`)

기존 `GitInspector.DiffStat(ctx)`의 `Summary`·`Files` 하위 호환을 100% 유지하면서 파일별 상세 통계 `FileStats []GitDiffFileStat`를 함께 채웁니다.

- **수집 방식** (셸 미사용 `exec.CommandContext("git", ...)`, 타임아웃 `2s`):
  1. `HEAD` 존재 여부 확인(`git -C <root> rev-parse --verify HEAD`):
     - `HEAD` 존재 시: `git -C <root> diff HEAD --numstat -M` + `git -C <root> diff HEAD --name-status -M`으로 staged + unstaged 변경 전체(추가/수정/삭제/이름변경, `+N/-M`, 바이너리 여부 `- -`) 수집.
     - 초기 빈 저장소(`HEAD` 없음): `git -C <root> diff --numstat` + `git -C <root> diff --cached --numstat` 병합 폴백.
  2. 미추적 신규 파일: `git -C <root> ls-files --others --exclude-standard` (최대 200건 상한; `.gitignore` 자동 반영) → `Status: "?"`로 추가(소형 텍스트 파일 256KB 이하이면 줄 수를 `Additions`로 산정, 바이너리/초과 시 `Binary: true` 또는 `Additions: 0`).
  3. `Files`와 `Summary`는 **Tracked 변경(`Status != "?"`)만** 집계해 기존 `DecisionSummaryCard`·`SensitiveBoundary`·`StageInspector`에 비연관 미추적(untracked) 파일 노이즈가 유입되지 않도록 격리합니다. `FileStats`에는 Tracked + Untracked(`Status: "?"`, 최대 200건)를 모두 담아 `change_audit_builder.go`가 아래 §2.3 규칙으로 정밀 분리합니다.

### 2.3-보완: 비연관 Untracked(`?`) 파일 분리 규칙
- **`Status == "?"` (Untracked 신규 파일)** 판정:
  - `HasTargets == true`이고 스레드 `Targets` 패턴에 매칭되는 경우에만 주 변경 감사 목록(`ChangeAuditSummary.Files`, `TotalFiles`, `TotalAdditions`)에 포함합니다.
  - `HasTargets == false`이거나 `Targets`에 매칭되지 않는 비연관 Untracked 파일은 주 합계·`OutOfTargetsCount`·`RiskTags`에서 제외하고 `UnrelatedUntrackedFiles` / `UnrelatedUntrackedCount`로 분리합니다.
- **프론트엔드(`GitDiffPanel.vue`, `ThreadDetailPane.vue`)**:
  - `ThreadDetailPane.vue`의 `diffFilesCount`는 `change_audit?.available`일 때 `change_audit.total_files`를 우선 사용합니다.
  - `GitDiffPanel.vue`는 주 목록 하단에 `unrelated_untracked_count > 0`일 때 기본 접힘 토글(`비연관 미추적(Untracked) 파일 N건`)을 제공해 필요 시 On-Demand Diff를 열람할 수 있게 합니다.

### 2.2 On-Demand 파일 Unified Diff API (`GET /api/git/diff`)

신규 서비스/생성자를 늘리지 않고 기존 `GitInspector` + `ThreadService` + `threadHandler`에 자연스럽게 확장합니다(멀티 Vault `X-Guard-Vault` 자동 격리).

- **엔드포인트**: `GET /api/git/diff?path=<relPath>&base=<optionalRef>`
- **보안 및 방어 규칙 (필수)**:
  1. **경로 검증**: 공백/NUL/절대경로/`..` 탈출/선두 `-`(git 플래그 인젝션 차단) 즉시 `400 INVALID_INPUT` 또는 `403 PATH_OUTSIDE_WORKSPACE`.
  2. **심볼릭 링크 탈출 차단**: 파일이 존재하면 `EvalSymlinks`로 `workspaceRoot` 내부 검증; 삭제된 파일(`Status == "D"`)은 존재하는 가장 가까운 상위 디렉토리를 `EvalSymlinks`로 검증해 워크스페이스 내부임을 확인.
  3. **`base` 레퍼런스 화이트리스트 검증**:
     - 미지정(`""`): `HEAD` 대비 워킹 트리 변경(미추적 신규 파일이면 워크스페이스 경계 검증 후 최대 512KB 범위에서 `--- /dev/null` / `+++ b/<path>` 합성 Unified Diff 생성).
     - 지정 시(예: `HEAD~1`, `main`, 커밋 SHA): 정규식 `^[A-Za-z0-9][A-Za-z0-9._/~^-]{0,127}$` 통과 필수(`..`·`:`·공백·선두 `-` 거부 → `400 INVALID_INPUT`), 반드시 `--` 구분자 앞쪽 인자로 전달(`git -C <root> diff --no-ext-diff --unified=3 <base> -- <cleanPath>`).
  4. **크기·바이너리 보호**:
     - Diff 출력 최대 상한 **512 KiB** (또는 **4,000줄**): 초과 시 안전 절단하고 `Truncated: true` 반환.
     - 바이너리 파일 감지(`Binary files ... differ` 또는 NUL 바이트): `Binary: true`, `Diff: ""` 반환.

### 2.3 결정론적 변경 감사 엔진 (`internal/adapters/web/internal/service/change_audit_builder.go`)

`ThreadService.GetThread`에서 `ThreadDetailResponse.ChangeAudit`를 계산해 내려줍니다.

1. **`Targets` 글롭 대조 (엔진 정합성 100%)**:
   - 스레드 내 메시지의 비어 있지 않은 `Targets` 패턴을 중복 제거해 수집(`TargetPatterns`).
   - `TargetPatterns`가 1건 이상이면 `HasTargets = true`, 각 변경 파일에 대해 `guard/internal/core`의 정규화 글롭 매처로 일치 여부 판정(`InTargets`). (`HasTargets == false`이면 모든 파일을 `InTargets = true`로 처리해 오경보 방지.)
   - 이름변경(`Status == "R"`) 파일은 `Path` 또는 `OldPath`가 `Targets`에 포함되는지 확인(이동 대상이 범위 밖이면 `InTargets = false`).
2. **민감 경계 자동 태깅 (`RiskTags`)**:
   - `contract`: `/contract/`, `contract/`, `web/src/contract/`, `model.go`, `contract.go`, `contract_check_test.go`
   - `policy`: `guard-policy.yaml`, `.agents/**`, `.claude/**`, `.gemini/**`
   - `tokens`: `web/src/styles/tokens.css`, `tokens.css`
   - `dependency`: `go.mod`, `go.sum`, `package.json`, `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`
   - `test_deleted`: 테스트 파일(`*_test.go`, `*.test.ts`, `*.spec.ts`, `*.test.js`, `*.spec.js`, `test/**`)이면서 `Status == "D"`
   - `mass_deletion`: `Deletions >= 100 && Deletions > Additions*2` 또는 `(Status == "D" && Deletions >= 50)`
3. **3단 우선순위 그룹핑 (`Group`)**:
   - ① `out_of_targets`: `HasTargets && !InTargets`
   - ② `high_risk`: `len(RiskTags) > 0` (①에 해당하지 않는 민감 경계 파일)
   - ③ `in_targets`: 나머지 허용 범위 파일 (역할 `Role`: `production` / `test` / `docs` / `config`)
4. **검증 증거(Verification Evidence) 요약**:
   - 스레드 내 `verify`/`review` 메시지의 `details.test_commands`·본문/요약 및 바인딩 활성 세션의 `Events`(허용된 셸 명령)에서 표준 품질 게이트(`build`, `lint`, `contract`, `test`, `gate`) 실행·보고 흔적을 추출해 중복 제거 요약(`source: "session_log" | "handoff_report"`, `status: "passed" | "observed"`).

---

## 3. 계약 변경 명세 (Stage 0 — PLAN 소유, 순수 확장)

기존 필드를 100% 보존하는 **순수 확장(Additive)** 입니다.

### 3.1 Go 계약
- [`internal/adapters/web/contract/schema/thread.go`](../../internal/adapters/web/contract/schema/thread.go):
  - `+ GitDiffFileStat`
  - `GitDiffStat`: `+ FileStats []GitDiffFileStat \`json:"file_stats,omitempty"\``
  - `+ ChangeAuditRiskTag`, `ChangeAuditGroup`, `ChangeAuditRole`, `ChangeAuditFile`, `VerificationEvidenceItem`, `ChangeAuditSummary`
  - `ThreadDetailResponse`: `+ ChangeAudit *ChangeAuditSummary \`json:"change_audit,omitempty"\``
  - `+ GitFileDiffResponse`
- [`internal/adapters/web/contract/storage.go`](../../internal/adapters/web/contract/storage.go):
  - `GitInspector`: `+ FileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error)`
- [`internal/adapters/web/contract/service.go`](../../internal/adapters/web/contract/service.go):
  - `ThreadService`: `+ GetFileDiff(ctx context.Context, relPath, baseRef string) (schema.GitFileDiffResponse, error)`
- *(생성자 시그니처·`VaultRuntime`·`RouterConfig` 변경 없음)*

### 3.2 TypeScript 계약
- [`web/src/contract/schema.ts`](../../web/src/contract/schema.ts): Go 스키마 1:1 미러링 (`GitDiffFileStat`, `ChangeAuditSummary`, `GitFileDiffResponse` 등).
- [`web/src/contract/api.ts`](../../web/src/contract/api.ts): `+ GitDiffApiClient { getGitFileDiff(path: string, baseRef?: string): Promise<GitFileDiffResponse> }` (`ApiClient extends Partial<GitDiffApiClient>`).
- [`web/src/contract/store.ts`](../../web/src/contract/store.ts): `ThreadStoreContract`에 `fetchGitFileDiff(path: string, baseRef?: string): Promise<GitFileDiffResponse>` 추가.
- [`web/src/contract/components.ts`](../../web/src/contract/components.ts): `GitDiffPanelProps` / `GitDiffPanelEmits` 정의(선택적 `audit`, `loadFileDiff`, `openFile` 지원) 및 `ThreadDetailPaneProps`에 `loadFileDiff?: (path: string, baseRef?: string) => Promise<GitFileDiffResponse>` 추가.

---

## 4. 프론트엔드 UI/UX 설계

### 4.1 `ThreadDetailPane.vue`
- Level 3 아코디언 2 제목을 **`변경 감사 & Diff ({{ diffFilesCount }} files)`** 로 개편.
- 아코디언 헤더 우측에 핵심 시그널 미리보기 배지 노출:
  - `out_of_targets_count > 0` → `범위 외 {{ count }}건` (`status-blocked`)
  - `high_risk_count > 0` → `민감 경계 {{ count }}건` (`status-wait`)
  - 둘 다 0이고 `has_targets && total_files > 0` → `범위 내 {{ in_targets_count }}/{{ total_files }}` (`status-active`)

### 4.2 `GitDiffPanel.vue` (변경 감사 패널)
1. **상단 Audit Signal Bar**:
   - `Targets` 대조 상태 배지 (`범위 내 N/N` / `범위 외 K건` / `Targets 미지정`) + 전체 증감(`+A / -D`) + 민감 경계 태그 요약 + 기준 범위 토글(`현재 작업(HEAD)` / `직전 커밋 포함(HEAD~1)`).
   - **검증 증거 스트립**: `VerificationEvidence`가 있을 때 `빌드`·`린트`·`계약 검사`·`테스트` 실행/보고 배지를 한 줄로 표시.
2. **3단 그룹 파일 리스트**:
   - ① `범위 외 변경 (Out of Targets)` · ② `민감 경계 (High-Risk Boundaries)` · ③ `허용 범위 구현 (In Targets)` (비어 있는 그룹은 자동 숨김).
   - 각 파일 행은 기본 접힘 1줄 요약: `[A/M/D/R/?]` 배지 · 경로(rename 시 `old → new`) · 역할 태그 · 위험 태그 · `+N/-M` · `[원문]` 버튼(`openFile`) · 펼침 화살표.
3. **On-Demand Unified Diff 아코디언 (`web/src/components/thread/UnifiedDiffView.vue` 신설)**:
   - 파일 행 클릭 시 `loadFileDiff(path, baseRef)`를 최초 1회 지연 호출하고 `(baseRef, path)` 키로 캐시(`baseRef` 변경 시 캐시 무효화/재조회).
   - 라인 타입별 시맨틱 토큰 스타일링(`web/src/styles/tokens.css` 전용):
     - `+` 추가 라인: `bg-status-active-bg text-status-active`
     - `-` 삭제 라인: `bg-status-blocked-bg text-status-blocked`
     - `@@` Hunk 헤더: `bg-status-info-bg text-status-info font-semibold`
     - `---`/`+++` 메타 라인: `text-fg-muted`
     - 문맥 라인: `text-fg-secondary`
   - 바이너리 안내, 512KB/4,000줄 절단(`Truncated`) 경고, 로드 오류 + `[재시도]` 버튼 지원.
   - 디자인 토큰 제약(`contract-check.mjs`) 100% 준수: `<style>` 블록·인라인 `style=`·raw 색상·임의 대괄호 치수 금지.

---

## 5. 단계별 실행 계획 및 검증 기준

| 단계 | 담당 모드 | 범위 | 완료 게이트 |
| :--- | :--- | :--- | :--- |
| **Stage 0** | `PLAN` | 본 설계서(`doc/task/36_ag13_change_audit_and_ondemand_diff_plan.md`) 승인 후 Go/TS 계약 동결 및 DEV 위임 | `gofmt`, `go build ./internal/adapters/web/contract/...`, `node web/scripts/contract-check.mjs` PASS |
| **Stage 1** | `DEV` | `git_inspector.go`(numstat+name-status+untracked+`FileDiff` 보안 검증), `change_audit_builder.go`, `thread_service.go`, `thread_handler.go`, `guardApi.ts`, `useThreadStore.ts`, `UnifiedDiffView.vue`, `GitDiffPanel.vue`, `ThreadDetailPane.vue`, `App.vue` 구현 + `make build-web-full` | `make build`, `make build-web-full`, `make lint-frontend`, `make contract-check-frontend`, `make gate-fast` 0 오류 |
| **Stage 2** | `TEST` | 백엔드/프론트엔드 블랙박스·보안·`-race` 테스트:<br>1) `GitInspector`: staged/unstaged/untracked/rename/deleted/binary/512KB 절단/unborn HEAD + 경로 탈출(`..`, 절대경로, 심볼릭 링크)·플래그 인젝션(`--output=...`, `-p`)·잘못된 `base` ref 차단<br>2) `ChangeAudit`: `Targets` 글롭 대조, 6종 위험 태그(`contract`/`policy`/`tokens`/`dependency`/`test_deleted`/`mass_deletion`), 3단 그룹 정렬, 검증 증거 추출<br>3) `GET /api/git/diff` API & 멀티 Vault 격리<br>4) Frontend: Audit Signal Bar, 3단 그룹핑, On-Demand 지연 로드·캐싱·`baseRef` 전환·에러 재시도·`UnifiedDiffView` 렌더링·기존 회귀 전량 | `make review-web`, `make test-frontend`, `go test -race ./...` 100% PASS |
| **Stage 3** | `REVIEW` | 결정론적 게이트 재검증 + Git 플래그/경로 인젝션 보안·대용량 방어·디자인 토큰 감사 | `doc/review/ag13_change_audit_final_review.md` 작성 후 `PLAN` 승인 회신 |
