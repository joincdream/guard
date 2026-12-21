/*
 * AG-19 Prototype v3 Controller
 * Quiet Base / High Signal HOTL 3-Level Drilldown Interactions
 */

(function () {
  const THREADS = {
    'hnd-20261221-ag19': {
      rootId: 'hnd-20261221-ag19',
      subject: 'AG-19 Stage 1: 파이프라인 요약 API 및 Calm Header 구현',
      decisionKind: 'final_report', // 'agent_handoff' | 'final_report' | 'escalation'
      hasPendingApproval: true,
      fromMode: 'PLAN',
      toMode: 'HUMAN',
      tone: 'wait',
      badge: '최종 보고',
      route: 'PLAN → HUMAN · review',
      msgId: 'msg-05',
      headline: 'Stage 1 구현·테스트·리뷰 전량 통과 — 최종 완료 보고 및 종료 승인 요청',
      gateOk: true,
      gateStatus: '필수 관문 통과 (test-verify · review-approve) — 최종 보고 가능',
      filesCount: '워크스페이스 미커밋 8 files',
      diffStat: '워크스페이스 미커밋 기준',
      boundaries: [
        { label: 'contract/schema 접촉', cls: 'tag-neutral' },
        { label: '토큰 위반 0', cls: 'tag-pass' },
      ],
      scopeList: [
        'guard-policy.yaml 미변경 (미커밋 기준)',
        '※ 타 동시 스레드 미커밋 파일 포함 가능',
      ],
      quickRefs: [
        'doc/task/28_ag19_hotl_pipeline_ui_plan.md',
        'doc/review/ag19_stage1_review.md',
      ],
      safetyBadge: 'SAFE',
      reviewVerdict: '관문 통과 · DENY 0 (AI: APPROVED)',
      evidenceList: [
        '<span class="track-pill is-det">결정론적</span> 관문 <code>test-verify</code> · <code>review-approve</code> 통과 (SQLite 영속)',
        '<span class="track-pill is-det">결정론적</span> 활성 세션 정책 위반 <strong>DENY 0건</strong> · Scope Lock 준수',
        '<span class="track-pill is-ai">AI 보고</span> REVIEW APPROVED (P0: 0 · P1: 0) · <code>make review-web</code> 통과 보고',
      ],
      decisionTitle: '최종 확인 후 티켓 종료 가능',
      decisionList: [
        '기존 ThreadSummary API 하위 호환 유지',
        '빈 확인 시 에이전트 재호출 없이 종료 처리',
        '추가 지시 입력 시 발신 세션(PLAN)으로 회신 가능',
      ],
      stages: [
        {
          mode: 'plan',
          label: 'PLAN',
          icon: '✓',
          state: 'passed',
          title: '총괄 기획 · 계약 설계',
          guardrails: [
            { kind: 'deterministic', label: 'PLAN 쓰기 경계 샌드박스', status: 'applied', detail: '계약 파일 외 구현 코드 쓰기 차단 활성 · DENY 0건', ruleName: 'guard-source-code-write' },
            { kind: 'deterministic', label: '워크플로우 전이 검증 (AG-17)', status: 'applied', detail: 'plan → dev (task) 허용 전이 확인 (SQLite 영속)' },
            { kind: 'deterministic', label: 'HOTL 자동 승인 게이트 (AG-11)', status: 'applied', detail: 'Rule #1 매칭 자동 승인 (Hop 1/6)' },
            { kind: 'semantic', label: '모드 시맨틱 주입 (AG-16)', status: 'applied', detail: '종료 기준: 설계서·계약 동결 및 구문 검증 완료' },
            { kind: 'semantic', label: 'AI 완료 보고', status: 'applied', detail: 'Stage 1 스키마 계약(thread.go / schema.ts) 동결 및 구현 위임' },
          ],
          artifact: {
            route: 'PLAN → DEV · task',
            approvalMode: 'HOTL 자동 승인',
            attemptCount: 1,
            description: 'AG-19 Stage 1 파이프라인 요약 API 및 Calm Header 구현 위임',
            detailsSummary: 'ThreadSummary optional 확장점(pipeline)과 Level 1 2그룹 보드 구현 요청.',
            references: ['doc/task/28_ag19_hotl_pipeline_ui_plan.md', 'internal/adapters/web/contract/schema/thread.go'],
            targets: ['internal/adapters/web/internal/service/pipeline_builder.go', 'web/src/components/layout/AppShell.vue', 'web/src/components/thread/PipelineGraph.vue'],
            approveComment: '기존 ThreadSummary JSON 하위 호환을 유지해 주세요.',
            boardPath: '.guard/board/hnd-20261221-ag19.md',
          },
        },
        {
          mode: 'dev',
          label: 'DEV',
          icon: '✓',
          state: 'passed',
          title: '클린룸 프로덕션 구현',
          guardrails: [
            { kind: 'deterministic', label: '클린룸 정책 샌드박스', status: 'applied', detail: '테스트 열람·수정·실행 차단, 계약 잠금 활성 · DENY 0건', ruleName: 'guard-contract-files-write' },
            { kind: 'deterministic', label: 'Scope Lock 경로 강제', status: 'applied', detail: 'PLAN 전달 targets 3개 경로 범위 설정 적용됨' },
            { kind: 'deterministic', label: '세션 명령 관측 (최근 50건 참고)', status: 'unobserved', detail: '활성 세션 링버퍼(50건) 회전으로 초기 빌드 이벤트 미보존 — AI 보고 참조' },
            { kind: 'semantic', label: '모드 시맨틱 + 운영자 지시어 (AG-14/16)', status: 'applied', detail: '종료 기준 및 "하위 호환 유지" 지시어 컨텍스트 주입됨' },
            { kind: 'semantic', label: 'AI 구현 보고', status: 'applied', detail: '8파일 구현 및 make build-web-full · lint 0 오류 보고' },
          ],
          artifact: {
            route: 'DEV → TEST · verify',
            approvalMode: 'HOTL 자동 승인',
            attemptCount: 2,
            description: 'Stage 1 백엔드 파이프라인 빌더 및 Level 1 보드 구현 완료 — 테스트 검증 요청',
            detailsSummary: 'buildThreadPipeline 순수 함수와 Calm Header / PipelineGraph 컴포넌트 구현 완료.',
            references: ['doc/task/28_ag19_hotl_pipeline_ui_plan.md'],
            targets: ['internal/adapters/web/internal/service/ag19_pipeline_api_test.go', 'web/src/components/thread/ag19_pipeline_ui.test.ts'],
            boardPath: '.guard/board/hnd-20261221-ag19.md',
          },
        },
        {
          mode: 'test',
          label: 'TEST',
          icon: '✓',
          state: 'passed',
          title: '블랙박스 품질 · 회귀 검증',
          guardrails: [
            { kind: 'deterministic', label: '블랙박스 열람 경계 샌드박스', status: 'unobserved', detail: 'TEST 세션 종료/전환 — 실시간 DENY 기록 미보존 (현재 정책 기준)' },
            { kind: 'deterministic', label: '필수 관문 충족 (AG-17)', status: 'applied', detail: 'test-verify 관문 충족 (test → review · SQLite 영속)' },
            { kind: 'semantic', label: '모드 시맨틱 주입 (AG-16)', status: 'applied', detail: '종료 기준: 신규 및 기존 회귀 테스트 100% 통과 (-race 포함)' },
            { kind: 'semantic', label: 'AI 검증 보고', status: 'applied', detail: '단위·계약·UI 테스트 42/42 전량 통과 보고' },
          ],
          artifact: {
            route: 'TEST → REVIEW · review',
            approvalMode: 'HOTL 자동 승인',
            attemptCount: 1,
            description: 'Stage 1 단위·계약·프론트엔드 테스트 42/42 통과 — 최종 리뷰 요청',
            detailsSummary: '상태 우선순위, 커스텀 모드 삽입, Calm Header 토글, 2그룹 정렬 회귀 테스트 통과.',
            references: ['internal/adapters/web/internal/service/ag19_pipeline_api_test.go', 'web/src/components/thread/ag19_pipeline_ui.test.ts'],
            targets: ['doc/review/ag19_stage1_review.md'],
            boardPath: '.guard/board/hnd-20261221-ag19.md',
          },
        },
        {
          mode: 'review',
          label: 'REVIEW',
          icon: '✓',
          state: 'passed',
          title: '독립 아키텍처 · 보안 · 토큰 감사',
          guardrails: [
            { kind: 'deterministic', label: 'Read-Only 리뷰 샌드박스', status: 'applied', detail: 'doc/review/** 외 쓰기·저장소 변경 명령 차단 · DENY 0건', ruleName: 'guard-review-mode-write' },
            { kind: 'deterministic', label: '필수 관문 충족 (AG-17)', status: 'applied', detail: 'review-approve 관문 충족 (review → plan · SQLite 영속)' },
            { kind: 'semantic', label: '모드 시맨틱 주입 (AG-16)', status: 'applied', detail: 'P0/P1/P2 심각도 분류·억지 통과·토큰 계약 감사 기준 주입' },
            { kind: 'semantic', label: 'AI 감사 판정', status: 'applied', detail: 'APPROVED (P0: 0 · P1: 0 · 토큰 위반 0건)' },
          ],
          artifact: {
            route: 'REVIEW → PLAN · review',
            approvalMode: 'HOTL 자동 승인',
            attemptCount: 1,
            description: 'APPROVED — P0/P1 결함 0건, 디자인 토큰·하위 호환 계약 준수 확인',
            detailsSummary: '결정론적 게이트 및 시맨틱 감사 모두 이상 없어 PLAN 최종 보고 가능 판정.',
            references: ['doc/review/ag19_stage1_review.md'],
            targets: [],
            boardPath: '.guard/board/hnd-20261221-ag19.md',
          },
        },
        {
          mode: 'human',
          label: 'HUMAN',
          icon: '⏸',
          state: 'paused',
          title: '운영자 최종 승인 대기',
          guardrails: [],
          artifact: null,
        },
      ],
    },
    'hnd-20261221-mid': {
      rootId: 'hnd-20261221-mid',
      subject: 'AG-19 Stage 2: 의사결정 카드 및 Stage Inspector 위임',
      decisionKind: 'agent_handoff',
      hasPendingApproval: true,
      fromMode: 'PLAN',
      toMode: 'DEV',
      tone: 'wait',
      badge: '승인 대기 · Scope Lock',
      route: 'PLAN → DEV · task',
      msgId: 'msg-01',
      headline: 'Stage 2 프론트엔드 컴포넌트(DecisionSummaryCard · StageInspector) 구현 위임',
      gateOk: true,
      gateStatus: '진행 중 — Scope Lock 적용으로 수동 승인 대기 (require_manual_if_scope_lock)',
      filesCount: '허용 대상 4 files',
      diffStat: 'Scope Lock 적용 예정',
      boundaries: [
        { label: 'Scope Lock 4 files', cls: 'tag-neutral' },
        { label: '계약 파일 보호됨', cls: 'tag-pass' },
      ],
      scopeList: [
        'DEV 세션 쓰기 범위를 targets 4개 파일로 제한',
        'PLAN 소유 contract/** 및 tokens.css 자동 차단',
      ],
      quickRefs: [
        'doc/task/28_ag19_hotl_pipeline_ui_plan.md',
        'web/src/contract/components.ts',
      ],
      safetyBadge: 'SCOPED',
      reviewVerdict: 'PLAN → DEV 허용 전이 · 수동 확인',
      evidenceList: [
        '<span class="track-pill is-det">결정론적</span> AG-17 허용 전이 확인 (<code>plan → dev · task</code>)',
        '<span class="track-pill is-det">결정론적</span> Scope Lock 적용으로 수동 승인 전환 (AG-11)',
        '<span class="track-pill is-ai">AI 보고</span> Stage 2 UI 컴포넌트 계약 동결 완료',
      ],
      decisionTitle: '승인 시 DEV 세션으로 즉시 전달',
      decisionList: [
        '지시어 프리셋(PLAN→DEV)을 함께 전달 가능',
        '승인 즉시 DEV 세션 Scope Lock 적용 및 Wakeup Push',
        '아래 PLAN 칩 클릭 시 전달될 Artifact 상세 확인 가능',
      ],
      stages: [
        {
          mode: 'plan',
          label: 'PLAN',
          icon: '✓',
          state: 'passed',
          title: '총괄 기획 · 계약 설계',
          guardrails: [
            { kind: 'deterministic', label: 'PLAN 쓰기 경계 샌드박스', status: 'applied', detail: '계약 파일 외 쓰기 차단 활성 · DENY 0건', ruleName: 'guard-source-code-write' },
            { kind: 'deterministic', label: '수동 승인 게이트 (AG-11)', status: 'pending', detail: 'Scope Lock 대상 포함으로 수동 승인 대기 중' },
            { kind: 'semantic', label: '모드 시맨틱 주입 (AG-16)', status: 'applied', detail: '계약 동결 및 구현 위임 기준 적용' },
          ],
          artifact: {
            route: 'PLAN → DEV · task',
            approvalMode: '수동 승인 대기',
            attemptCount: 1,
            description: 'Stage 2 의사결정 카드 및 Stage Inspector 프론트엔드 구현 위임',
            detailsSummary: '3유형 CTA 분기, AG-14 프리셋 유지, StageInspector 2-Track 가드레일 렌더링 구현.',
            references: ['doc/task/28_ag19_hotl_pipeline_ui_plan.md', 'web/src/contract/components.ts'],
            targets: [
              'web/src/components/thread/DecisionSummaryCard.vue',
              'web/src/components/thread/StageInspector.vue',
              'web/src/components/thread/ThreadDetailPane.vue',
              'web/src/components/session/SessionEventAccordion.vue',
            ],
            boardPath: '.guard/board/hnd-20261221-mid.md',
          },
        },
        {
          mode: 'dev',
          label: 'DEV',
          icon: '⏸',
          state: 'paused',
          title: '클린룸 프로덕션 구현 (전달 승인 대기)',
          guardrails: [
            { kind: 'deterministic', label: '전달 승인 대기 (AG-11)', status: 'pending', detail: '상단 카드에서 [승인 및 DEV로 전달] 시 Scope Lock 적용 후 시작' },
          ],
          artifact: null,
        },
        { mode: 'test', label: 'TEST', icon: '○', state: 'idle', title: '블랙박스 검증 (미도달)', guardrails: [], artifact: null },
        { mode: 'review', label: 'REVIEW', icon: '○', state: 'idle', title: '독립 리뷰 (미도달)', guardrails: [], artifact: null },
        { mode: 'human', label: 'HUMAN', icon: '○', state: 'idle', title: '운영자 최종 확인 (미도달)', guardrails: [], artifact: null },
      ],
    },
    'hnd-20261221-esc': {
      rootId: 'hnd-20261221-esc',
      subject: 'AG-13 파일 Diff 스키마 계약 변경 요청',
      decisionKind: 'escalation',
      hasPendingApproval: true,
      fromMode: 'DEV',
      toMode: 'HUMAN',
      tone: 'blocked',
      badge: 'ESCALATION · DENY 2',
      route: 'DEV → HUMAN · review (escalate)',
      msgId: 'msg-03',
      headline: 'PLAN 소유 계약 파일(thread.go) 확장 없이는 파일별 Unified Diff 반환 불가 — 방향 결정 요청',
      gateOk: false,
      gateStatus: '최종 보고 잠김 (test-verify 무효화 · review-approve 미충족)',
      filesCount: '워크스페이스 미커밋 3 files',
      diffStat: '워크스페이스 미커밋 기준',
      boundaries: [
        { label: 'PLAN 계약 접촉 시도', cls: 'tag-blocked' },
        { label: '세션 DENY 2건', cls: 'tag-blocked' },
      ],
      scopeList: [
        '차단 파일: internal/adapters/web/contract/schema/thread.go',
        '규칙: guard-contract-files-write (DEV 쓰기 차단)',
      ],
      quickRefs: ['internal/adapters/web/contract/schema/thread.go'],
      safetyBadge: 'BLOCKED',
      reviewVerdict: '정책 차단 DENY 2 · 관문 무효화',
      evidenceList: [
        '<span class="track-pill is-det">결정론적</span> DEV 활성 세션 <strong>DENY 2건</strong> (계약 수정 + go test 실행 차단)',
        '<span class="track-pill is-det">결정론적</span> 이전 fix 발행으로 <code>test-verify</code> 관문 무효화(↺)',
        '<span class="track-pill is-ai">AI 보고</span> 계약 변경 없이는 Unified Diff 반환 불가 — 에스컬레이션 요청',
      ],
      decisionTitle: '판단 회신 시 DEV 세션 즉시 재개',
      decisionList: [
        '옵션 A: PLAN으로 되돌려 계약 스키마 추가 후 재구현',
        '옵션 B: 이번 티켓은 DiffStat 요약만 유지 (AG-13 이관)',
        '결정 내용 입력 후 회신 시 DEV 세션에 Wakeup Push 전달',
      ],
      stages: [
        {
          mode: 'plan',
          label: 'PLAN',
          icon: '✓',
          state: 'passed',
          title: '기획 · 계약 설계',
          guardrails: [
            { kind: 'deterministic', label: 'PLAN 쓰기 경계 샌드박스', status: 'applied', detail: '계약 파일 외 쓰기 차단 활성 · DENY 0건' },
            { kind: 'semantic', label: '모드 시맨틱 주입 (AG-16)', status: 'applied', detail: '설계서·계약 동결 기준 적용' },
          ],
          artifact: {
            route: 'PLAN → DEV · task',
            approvalMode: 'HOTL 자동 승인',
            attemptCount: 1,
            description: 'DiffStat 요약 필드 기반 스레드 상세 화면 개선 위임',
            detailsSummary: '기존 GitDiffStat 계약 범위 안에서 변경 파일 목록 렌더링 구현 요청.',
            references: ['internal/adapters/web/contract/schema/thread.go'],
            targets: ['internal/adapters/web/internal/service/thread_service.go'],
            boardPath: '.guard/board/hnd-20261221-esc.md',
          },
        },
        {
          mode: 'dev',
          label: 'DEV',
          icon: '✕',
          state: 'blocked',
          title: '클린룸 프로덕션 구현 (차단됨)',
          guardrails: [
            { kind: 'deterministic', label: '계약 잠금 규칙 위반', status: 'violated', detail: 'thread.go 쓰기 시도 차단 (DENY 1)', ruleName: 'guard-contract-files-write' },
            { kind: 'deterministic', label: '테스트 명령 실행 차단', status: 'violated', detail: 'go test 실행 시도 차단 (DENY 1)', ruleName: 'guard-test-command-exec' },
            { kind: 'deterministic', label: '에스컬레이션 경로 허용 (AG-17)', status: 'applied', detail: 'allow_escalation_from="*" 규칙으로 HUMAN 에스컬레이션 허용' },
            { kind: 'semantic', label: 'AI 에스컬레이션 보고', status: 'applied', detail: '옵션 A(PLAN 계약 확장) vs 옵션 B(DiffStat 유지) 판단 요청' },
          ],
          artifact: {
            route: 'DEV → HUMAN · review (escalate)',
            approvalMode: '수동 판단 대기',
            attemptCount: 1,
            description: 'PLAN 소유 계약 파일(thread.go) 확장 없이는 파일별 Unified Diff 반환 불가',
            detailsSummary: '가드레일에 의해 우회 구현이 차단되어 운영자 방향 결정을 요청함.',
            references: ['internal/adapters/web/contract/schema/thread.go'],
            targets: ['internal/adapters/web/internal/service/thread_service.go'],
            boardPath: '.guard/board/hnd-20261221-esc.md',
          },
        },
        {
          mode: 'test',
          label: 'TEST',
          icon: '↺',
          state: 'invalidated',
          title: '블랙박스 검증 (관문 무효화)',
          guardrails: [
            { kind: 'deterministic', label: '관문 무효화 감지 (AG-17)', status: 'violated', detail: '이후 fix 발행으로 기존 test-verify 관문 무효화됨 — 재검증 필요' },
          ],
          artifact: null,
        },
        {
          mode: 'review',
          label: 'REVIEW',
          icon: '○',
          state: 'idle',
          title: '독립 리뷰 (미도달)',
          guardrails: [
            { kind: 'deterministic', label: 'Read-Only 리뷰 샌드박스', status: 'pending', detail: '아직 REVIEW 단계에 도달하지 않음' },
          ],
          artifact: null,
        },
        {
          mode: 'human',
          label: 'HUMAN',
          icon: '!',
          state: 'blocked',
          title: '운영자 에스컬레이션 판단 필요',
          guardrails: [],
          artifact: null,
        },
      ],
    },
  };

  let activeThreadId = 'hnd-20261221-ag19';
  let activeFocusStage = 'human';
  let toastTimer = null;

  function showToast(message) {
    const el = document.getElementById('toast');
    if (!el) return;
    el.textContent = message;
    el.classList.add('is-shown');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.remove('is-shown'), 2600);
  }

  function showView(viewId) {
    document.querySelectorAll('.view-panel').forEach((panel) => {
      panel.classList.toggle('is-visible', panel.id === `view-${viewId}`);
    });
    document.querySelectorAll('.nav-item').forEach((btn) => {
      btn.classList.toggle('is-active', btn.dataset.nav === viewId && (!btn.dataset.filter || btn.dataset.filter === 'all'));
    });
    document.querySelectorAll('.proto-tab').forEach((tab) => {
      tab.classList.toggle('is-active', tab.dataset.jumpView === viewId);
    });
  }

  const STAGE_STATE_META = {
    passed: { label: '통과', cls: 'tag-pass' },
    running: { label: '실행 중', cls: 'tag-neutral' },
    paused: { label: '승인 대기', cls: 'tag-wait' },
    invalidated: { label: '재검증 필요', cls: 'tag-wait' },
    blocked: { label: '차단 · 에스컬레이션', cls: 'tag-blocked' },
    idle: { label: '대기', cls: 'tag-neutral' },
  };

  function renderGuardrailRows(list) {
    if (!list || list.length === 0) {
      return '<li class="guardrail-row"><span class="text-meta text-muted">적용 기록 없음</span></li>';
    }
    return list
      .map((item) => {
        const icon =
          item.status === 'violated'
            ? '✕'
            : item.status === 'pending'
              ? '⏸'
              : item.status === 'unobserved'
                ? '–'
                : '✓';
        const rowCls =
          item.status === 'violated'
            ? ' is-violated'
            : item.status === 'unobserved'
              ? ' is-unobserved'
              : '';
        const ruleBtn = item.ruleName
          ? `<button type="button" class="rule-link" data-jump-policy-rule="${item.ruleName}">${item.ruleName}</button>`
          : '';
        return `<li class="guardrail-row${rowCls}">
          <div class="guardrail-row-main">
            <span class="guardrail-icon is-${item.status}">${icon}</span>
            <div>
              <div class="guardrail-label">${item.label}</div>
              <div class="guardrail-detail">${item.detail || ''}</div>
            </div>
          </div>
          ${ruleBtn}
        </li>`;
      })
      .join('');
  }

  function configureDecisionCTA(data) {
    const primaryBtn = document.getElementById('btn-approve-now');
    const secondaryAckBtn = document.getElementById('btn-secondary-ack');
    const rejectBtn = document.getElementById('btn-reject-now');
    const directiveBar = document.getElementById('directive-bar');
    const directiveLabel = document.getElementById('directive-label');
    const directiveInput = document.getElementById('inline-directive-input');
    const directiveTools = document.getElementById('directive-tools');

    if (data.decisionKind === 'final_report') {
      primaryBtn.textContent = '✓ 확인 및 스레드 종료';
      secondaryAckBtn.textContent = '확인만 처리';
      secondaryAckBtn.classList.remove('is-hidden');
      rejectBtn.textContent = `반려 → ${data.fromMode}`;
      directiveBar.classList.remove('is-hidden');
      directiveLabel.textContent = `추가 지시 회신 (비우면 ${data.fromMode} 재호출 없음)`;
      directiveInput.value = '';
      directiveInput.placeholder = `비워두면 확인 완료(human_ack_only). 입력 시 ${data.fromMode} 세션으로 회신...`;
      directiveTools.classList.add('is-hidden');
    } else if (data.decisionKind === 'escalation') {
      primaryBtn.textContent = `✓ ${data.fromMode}에게 결정 회신`;
      secondaryAckBtn.textContent = '확인 완료(수동 조치)';
      secondaryAckBtn.classList.remove('is-hidden');
      rejectBtn.textContent = '반려';
      directiveBar.classList.remove('is-hidden');
      directiveLabel.textContent = `판단 · 지시 내용 (${data.fromMode} 회신 시 필수)`;
      directiveInput.value = '옵션 A로 진행 — PLAN에 계약 확장 요청을 보내고 대기해 주세요.';
      directiveInput.placeholder = `${data.fromMode} 세션에 전달할 판단 및 진행 방향을 입력하세요...`;
      directiveTools.classList.add('is-hidden');
    } else {
      primaryBtn.textContent = `✓ 승인 및 ${data.toMode}로 전달`;
      secondaryAckBtn.classList.add('is-hidden');
      rejectBtn.textContent = '반려';
      directiveBar.classList.remove('is-hidden');
      directiveLabel.textContent = `승인 지시어 (선택 · AG-14 · ${data.fromMode}→${data.toMode})`;
      directiveInput.value = '기존 API 하위 호환 및 tokens.css 시맨틱 토큰만 사용해 주세요.';
      directiveInput.placeholder = '승인 시 대상 에이전트에 함께 전달할 운영자 지시어...';
      directiveTools.classList.remove('is-hidden');
    }
  }

  function renderStageInspector(data, focusStage) {
    const stage = data.stages.find((s) => s.mode === focusStage) || data.stages[0];
    const isHumanFocus = stage.mode === 'human';
    const decisionCard = document.getElementById('decision-card');
    const inspector = document.getElementById('stage-inspector');
    const backBtn = document.getElementById('btn-focus-human');

    // P1-1: Keep Decision Card visible whenever pending approval exists (even when inspecting PLAN/DEV/TEST/REVIEW)
    if (decisionCard) {
      decisionCard.classList.toggle('is-hidden', !data.hasPendingApproval);
    }
    // P1-2: Hide duplicate StageInspector when focusing HUMAN (Decision Card covers HUMAN summary + quick refs)
    if (inspector) {
      inspector.classList.toggle('is-hidden', isHumanFocus);
    }
    if (backBtn) {
      backBtn.classList.add('is-hidden');
    }
    if (isHumanFocus) {
      return;
    }

    const stateMeta = STAGE_STATE_META[stage.state] || STAGE_STATE_META.idle;
    document.getElementById('inspector-mode-badge').textContent = stage.label;
    const stateBadge = document.getElementById('inspector-state-badge');
    stateBadge.textContent = stateMeta.label;
    stateBadge.className = `tag ${stateMeta.cls}`;
    document.getElementById('inspector-title').textContent = stage.title || `${stage.label} 단계`;

    const detList = (stage.guardrails || []).filter((g) => g.kind === 'deterministic');
    const aiList = (stage.guardrails || []).filter((g) => g.kind === 'semantic');
    document.getElementById('inspector-guardrail-summary').textContent =
      `결정론적 ${detList.length} · 비결정론적 ${aiList.length}`;
    document.getElementById('inspector-det-list').innerHTML = renderGuardrailRows(detList);
    document.getElementById('inspector-ai-list').innerHTML = renderGuardrailRows(aiList);

    const artRoute = document.getElementById('inspector-artifact-route');
    const artBody = document.getElementById('inspector-artifact-body');

    if (!stage.artifact) {
      artRoute.textContent = '전달된 Artifact 없음';
      artBody.innerHTML =
        '<p class="artifact-empty">이 단계에서 다음 세션으로 전달된 Handoff Artifact가 아직 없습니다.</p>';
    } else {
      const a = stage.artifact;
      const attemptLabel = a.attemptCount && a.attemptCount > 1 ? ` · ${a.attemptCount}차 전달` : '';
      artRoute.textContent = `${a.route} · ${a.approvalMode}${attemptLabel}`;
      const attemptNotice =
        a.attemptCount && a.attemptCount > 1
          ? `<div class="text-meta text-muted">↺ 반복 사이클: ${a.attemptCount}차 전달 (이전 ${a.attemptCount - 1}건은 하단 메시지 타래 참조)</div>`
          : '';
      const refsHtml =
        a.references && a.references.length
          ? `<div class="artifact-field">
              <span class="artifact-field-label">설계 문서 · References (클릭 시 프리뷰)</span>
              <div class="artifact-chips">
                ${a.references
                  .map(
                    (ref) =>
                      `<button type="button" class="artifact-chip" data-preview-file="${ref}">📄 ${ref}</button>`
                  )
                  .join('')}
              </div>
            </div>`
          : '';
      const targetsHtml =
        a.targets && a.targets.length
          ? `<div class="artifact-field">
              <span class="artifact-field-label">Scope Lock Targets (${a.targets.length}건 · 다음 세션 쓰기 허용 범위)</span>
              <div class="artifact-chips">
                ${a.targets
                  .map(
                    (t) =>
                      `<button type="button" class="artifact-chip" data-preview-file="${t}">🔒 ${t}</button>`
                  )
                  .join('')}
              </div>
            </div>`
          : '';
      const directiveHtml = a.approveComment
        ? `<div class="artifact-field">
            <span class="artifact-field-label">운영자 승인 지시어 (AG-14)</span>
            <div class="artifact-directive">${a.approveComment}</div>
          </div>`
        : '';
      const boardHtml = a.boardPath
        ? `<div class="artifact-field">
            <span class="artifact-field-label">공유 컨텍스트 보드</span>
            <div class="artifact-chips">
              <button type="button" class="artifact-chip" data-preview-file="${a.boardPath}">📋 ${a.boardPath}</button>
            </div>
          </div>`
        : '';

      artBody.innerHTML = `
        <div class="artifact-field">
          <span class="artifact-field-label">Description (전달 요약)</span>
          <p class="artifact-desc">${a.description}</p>
          ${a.detailsSummary ? `<p class="artifact-subdesc">${a.detailsSummary}</p>` : ''}
          ${attemptNotice}
        </div>
        ${refsHtml}
        ${targetsHtml}
        ${directiveHtml}
        ${boardHtml}
      `;
    }

    inspector.querySelectorAll('[data-jump-policy-rule]').forEach((btn) => {
      btn.addEventListener('click', () => {
        showView('policy-catalog');
        document.querySelectorAll('[data-policy-tab]').forEach((b) => {
          b.classList.toggle('is-active', b.dataset.policyTab === 'rules');
        });
        document.querySelectorAll('.policy-panel').forEach((panel) => {
          panel.classList.toggle('is-visible', panel.id === 'policy-tab-rules');
        });
        showToast(`접근 규칙 '${btn.dataset.jumpPolicyRule}'로 이동했습니다`);
      });
    });

    inspector.querySelectorAll('[data-preview-file]').forEach((btn) => {
      btn.addEventListener('click', () => {
        showToast(`Artifact 파일 프리뷰: ${btn.dataset.previewFile}`);
      });
    });
  }

  function renderThreadDetail(threadId, focusStage) {
    const data = THREADS[threadId] || THREADS['hnd-20261221-ag19'];
    activeThreadId = data.rootId;
    activeFocusStage = focusStage || data.stages[data.stages.length - 1].mode;

    document.getElementById('detail-subject').textContent = data.subject;
    document.getElementById('detail-root-id').textContent = data.rootId;
    document.getElementById('detail-gate-status').innerHTML =
      `<span class="status-dot ${data.gateOk ? 'pass' : 'blocked'}"></span><span>${data.gateStatus}</span>`;

    const card = document.getElementById('decision-card');
    card.classList.remove('tone-blocked', 'tone-done');
    if (data.tone === 'blocked') card.classList.add('tone-blocked');

    const badge = document.getElementById('decision-badge');
    badge.textContent = data.badge;
    badge.className = `tag ${data.tone === 'blocked' ? 'tag-blocked' : 'tag-wait'}`;

    document.getElementById('decision-route-text').textContent = data.route;
    document.getElementById('decision-msg-id').textContent = data.msgId;
    document.getElementById('decision-headline').textContent = data.headline;

    document.getElementById('pillar-files-count').textContent = data.filesCount;
    document.getElementById('pillar-diff-stat').textContent = data.diffStat;
    document.getElementById('pillar-boundaries').innerHTML = data.boundaries
      .map((b) => `<span class="tag ${b.cls}">${b.label}</span>`)
      .join('');
    document.getElementById('pillar-scope-list').innerHTML = data.scopeList
      .map((item) => `<li>${item}</li>`)
      .join('');

    const quickRefsEl = document.getElementById('pillar-quick-refs');
    if (quickRefsEl) {
      quickRefsEl.innerHTML = (data.quickRefs || [])
        .map((ref) => `<button type="button" class="artifact-chip" data-quick-preview="${ref}">📄 ${ref.split('/').pop()}</button>`)
        .join('');
      quickRefsEl.querySelectorAll('[data-quick-preview]').forEach((btn) => {
        btn.addEventListener('click', () => showToast(`파일 프리뷰: ${btn.dataset.quickPreview}`));
      });
    }

    configureDecisionCTA(data);

    document.getElementById('pillar-safety-badge').textContent = data.safetyBadge;
    document.getElementById('pillar-review-verdict').textContent = data.reviewVerdict;
    document.getElementById('pillar-evidence-list').innerHTML = data.evidenceList
      .map((item) => `<li>${item}</li>`)
      .join('');

    document.getElementById('pillar-decision-title').textContent = data.decisionTitle;
    document.getElementById('pillar-decision-list').innerHTML = data.decisionList
      .map((item) => `<li>${item}</li>`)
      .join('');

    const stepper = document.getElementById('detail-stepper');
    stepper.innerHTML = data.stages
      .map((st, idx) => {
        const focused = st.mode === activeFocusStage ? ' is-focused' : '';
        const line =
          idx < data.stages.length - 1
            ? `<span class="step-line${st.state === 'passed' ? ' is-passed' : ''}"></span>`
            : '';
        return `<button type="button" class="step-chip state-${st.state}${focused}" data-stepper-stage="${st.mode}">
            <span class="step-icon">${st.icon}</span><span>${st.label}</span>
          </button>${line}`;
      })
      .join('');

    stepper.querySelectorAll('[data-stepper-stage]').forEach((btn) => {
      btn.addEventListener('click', () => {
        activeFocusStage = btn.dataset.stepperStage;
        renderThreadDetail(activeThreadId, activeFocusStage);
      });
    });

    renderStageInspector(data, activeFocusStage);

    // Collapse Level 3 by default
    document.querySelectorAll('[data-disclosure]').forEach((el) => el.classList.remove('is-open'));
    const toggleBtn = document.getElementById('btn-toggle-all-deep');
    if (toggleBtn) toggleBtn.textContent = '모두 펼치기';

    showView('thread-detail');
    document.querySelectorAll('.proto-tab').forEach((tab) => {
      tab.classList.toggle('is-active', tab.dataset.jumpThread === data.rootId);
    });
  }

  function applyBoardFilter(filter) {
    document.querySelectorAll('[data-board-filter]').forEach((btn) => {
      btn.classList.toggle('is-active', btn.dataset.boardFilter === filter);
    });
    const att = document.getElementById('group-attention');
    const auto = document.getElementById('group-autonomous');
    att.style.display = filter === 'autonomous' ? 'none' : 'flex';
    auto.style.display = filter === 'attention' ? 'none' : 'flex';
  }

  // Navigation
  document.querySelectorAll('[data-jump-view]').forEach((el) => {
    el.addEventListener('click', () => showView(el.dataset.jumpView));
  });

  document.querySelectorAll('[data-nav]').forEach((btn) => {
    btn.addEventListener('click', () => {
      showView(btn.dataset.nav);
      if (btn.dataset.nav === 'pipeline-board' && btn.dataset.filter) {
        applyBoardFilter(btn.dataset.filter === 'closed' ? 'all' : btn.dataset.filter);
      }
    });
  });

  document.querySelectorAll('[data-jump-thread]').forEach((btn) => {
    btn.addEventListener('click', () => renderThreadDetail(btn.dataset.jumpThread));
  });

  document.querySelectorAll('[data-open-thread]').forEach((el) => {
    el.addEventListener('click', (e) => {
      e.stopPropagation();
      renderThreadDetail(el.dataset.openThread, el.dataset.focusStage);
    });
  });

  document.querySelectorAll('[data-board-filter]').forEach((btn) => {
    btn.addEventListener('click', () => applyBoardFilter(btn.dataset.boardFilter));
  });

  // HOTL / Strict HITL segment (Asymmetric Safety: 1-click lock, 2-step unlock)
  const btnHotl = document.getElementById('btn-mode-hotl');
  const btnStrict = document.getElementById('btn-mode-strict');
  let hotlUnlockConfirmTimer = null;
  let awaitingHotlConfirm = false;

  btnHotl.addEventListener('click', () => {
    if (btnStrict.classList.contains('is-active-strict') && !awaitingHotlConfirm) {
      awaitingHotlConfirm = true;
      btnHotl.textContent = '해제 확인?';
      showToast('Strict HITL 해제: 한 번 더 클릭하면 HOTL 자동 승인이 재개됩니다');
      clearTimeout(hotlUnlockConfirmTimer);
      hotlUnlockConfirmTimer = setTimeout(() => {
        awaitingHotlConfirm = false;
        btnHotl.textContent = 'HOTL · 4';
      }, 3000);
      return;
    }
    clearTimeout(hotlUnlockConfirmTimer);
    awaitingHotlConfirm = false;
    btnHotl.textContent = 'HOTL · 4';
    btnHotl.classList.add('is-active-hotl');
    btnStrict.classList.remove('is-active-strict');
    showToast('HOTL 모드 활성화 (자동 승인 4규칙)');
  });
  btnStrict.addEventListener('click', () => {
    clearTimeout(hotlUnlockConfirmTimer);
    awaitingHotlConfirm = false;
    btnHotl.textContent = 'HOTL · 4';
    btnStrict.classList.add('is-active-strict');
    btnHotl.classList.remove('is-active-hotl');
    showToast('Strict HITL 잠금 활성화 — 모든 핸드오프 수동 승인');
  });

  // Level 2 Approve / Secondary Ack / Reject (3-Kind Semantic Behavior)
  document.getElementById('btn-approve-now').addEventListener('click', () => {
    const data = THREADS[activeThreadId];
    const directive = document.getElementById('inline-directive-input').value.trim();
    if (data.decisionKind === 'escalation' && !directive) {
      showToast(`${data.fromMode}에게 전달할 판단·지시 내용을 입력해 주세요`);
      document.getElementById('inline-directive-input').focus();
      return;
    }
    const card = document.getElementById('decision-card');
    card.classList.remove('tone-blocked');
    card.classList.add('tone-done');
    const badge = document.getElementById('decision-badge');
    badge.className = 'tag tag-pass';
    if (data.decisionKind === 'final_report') {
      badge.textContent = directive ? `${data.fromMode} 회신 완료` : '확인 및 종료 완료';
      showToast(directive ? `추가 지시어를 ${data.fromMode} 세션으로 회신했습니다` : '최종 확인 및 스레드 종료 완료 (에이전트 재호출 없음)');
    } else if (data.decisionKind === 'escalation') {
      badge.textContent = `${data.fromMode} 결정 회신 완료`;
      showToast(`결정 내용을 ${data.fromMode} 세션으로 Wakeup Push 전달했습니다`);
    } else {
      badge.textContent = `${data.toMode} 전달 완료`;
      showToast(`승인 및 ${data.toMode} 세션 전달 완료 (Scope Lock 적용)`);
    }
  });

  const btnSecondaryAck = document.getElementById('btn-secondary-ack');
  if (btnSecondaryAck) {
    btnSecondaryAck.addEventListener('click', () => {
      const card = document.getElementById('decision-card');
      card.classList.remove('tone-blocked');
      card.classList.add('tone-done');
      const badge = document.getElementById('decision-badge');
      badge.className = 'tag tag-pass';
      badge.textContent = '확인 처리됨';
      showToast('확인 완료 처리 (human_ack_only · 에이전트 재호출 없음)');
    });
  }

  const threadOrder = ['hnd-20261221-ag19', 'hnd-20261221-mid', 'hnd-20261221-esc'];
  const btnPrevThread = document.getElementById('btn-prev-thread');
  const btnNextThread = document.getElementById('btn-next-thread');
  if (btnPrevThread) {
    btnPrevThread.addEventListener('click', () => {
      const idx = threadOrder.indexOf(activeThreadId);
      const prev = threadOrder[(idx - 1 + threadOrder.length) % threadOrder.length];
      renderThreadDetail(prev);
    });
  }
  if (btnNextThread) {
    btnNextThread.addEventListener('click', () => {
      const idx = threadOrder.indexOf(activeThreadId);
      const next = threadOrder[(idx + 1) % threadOrder.length];
      renderThreadDetail(next);
    });
  }

  const btnPresetPicker = document.getElementById('btn-preset-picker');
  if (btnPresetPicker) {
    btnPresetPicker.addEventListener('click', () => {
      showToast('AG-14 승인 지시어 프리셋 피커 열기 (경로별 기본값 선택·관리)');
    });
  }

  document.getElementById('btn-reject-now').addEventListener('click', () => {
    showToast('반려 사유 입력 → 대상 세션 Wakeup Push 실행 (시뮬레이션)');
  });

  document.getElementById('btn-close-thread').addEventListener('click', () => {
    showToast('스레드를 종료됨(closed)으로 전환했습니다');
    showView('pipeline-board');
  });

  const btnFocusHuman = document.getElementById('btn-focus-human');
  if (btnFocusHuman) {
    btnFocusHuman.addEventListener('click', () => {
      renderThreadDetail(activeThreadId, 'human');
    });
  }

  // Level 3 Disclosures
  document.querySelectorAll('[data-disclosure] .disclosure-trigger').forEach((trigger) => {
    trigger.addEventListener('click', () => {
      trigger.closest('[data-disclosure]').classList.toggle('is-open');
    });
  });

  document.querySelectorAll('[data-msg-row] .msg-row-head').forEach((head) => {
    head.addEventListener('click', () => {
      head.closest('[data-msg-row]').classList.toggle('is-open');
    });
  });

  const btnToggleAllDeep = document.getElementById('btn-toggle-all-deep');
  btnToggleAllDeep.addEventListener('click', () => {
    const items = Array.from(document.querySelectorAll('[data-disclosure]'));
    const anyClosed = items.some((c) => !c.classList.contains('is-open'));
    items.forEach((c) => c.classList.toggle('is-open', anyClosed));
    btnToggleAllDeep.textContent = anyClosed ? '모두 접기' : '모두 펼치기';
  });

  // Session ALLOW groups
  document.querySelectorAll('[data-allow-group] .allow-trigger').forEach((trigger) => {
    trigger.addEventListener('click', () => {
      trigger.closest('[data-allow-group]').classList.toggle('is-open');
    });
  });

  document.getElementById('btn-pause-session').addEventListener('click', () => {
    showToast('DEV #1 세션 일시정지 (PAUSED)');
  });
  document.getElementById('btn-reset-deny').addEventListener('click', () => {
    showToast('DEV #1 위반 카운트 초기화 완료');
  });
  document.getElementById('btn-log-toast').addEventListener('click', () => {
    showToast('이벤트 로그 드로어 토글 (미확인 알림 0건)');
  });

  // Policy 4 Sub-tabs
  document.querySelectorAll('[data-policy-tab]').forEach((tabBtn) => {
    tabBtn.addEventListener('click', () => {
      const target = tabBtn.dataset.policyTab;
      document.querySelectorAll('[data-policy-tab]').forEach((b) => {
        b.classList.toggle('is-active', b.dataset.policyTab === target);
      });
      document.querySelectorAll('.policy-panel').forEach((panel) => {
        panel.classList.toggle('is-visible', panel.id === `policy-tab-${target}`);
      });
    });
  });

  // Theme Toggle (Light Default / Balanced Charcoal Dark)
  const THEME_KEY = 'guard_ag19_proto_theme';
  const rootEl = document.documentElement;
  const themeBtn = document.getElementById('btn-theme-toggle');
  const themeLabel = document.getElementById('theme-toggle-label');

  function applyTheme(theme) {
    const norm = theme === 'dark' ? 'dark' : 'light';
    rootEl.setAttribute('data-theme', norm);
    if (themeLabel) {
      themeLabel.textContent = norm === 'dark' ? '라이트' : '다크';
    }
    try {
      localStorage.setItem(THEME_KEY, norm);
    } catch {
      // ignore
    }
  }

  let initial = 'light';
  try {
    const saved = localStorage.getItem(THEME_KEY);
    if (saved === 'dark' || saved === 'light') initial = saved;
  } catch {
    // ignore
  }
  applyTheme(initial);

  if (themeBtn) {
    themeBtn.addEventListener('click', () => {
      const next = rootEl.getAttribute('data-theme') === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      showToast(next === 'dark' ? '다크 모드로 전환했습니다' : '라이트 모드로 전환했습니다');
    });
  }
})();
