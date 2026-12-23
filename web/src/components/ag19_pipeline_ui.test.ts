import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  OverviewResponse,
  PipelineStageNode,
  ThreadDetailResponse,
  ThreadSummary,
  TrustPolicyResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import AppShell from './layout/AppShell.vue';
import PipelineGraph from './thread/PipelineGraph.vue';
import ThreadListPane from './thread/ThreadListPane.vue';

function makeOverview(overrides: Partial<OverviewResponse> = {}): OverviewResponse {
  return {
    workspace_root: '/workspace/guard-ag19',
    active_sessions: 3,
    blocked_sessions: 1,
    pending_approval_count: 2,
    active_threads_count: 4,
    closed_threads_count: 1,
    status_counts: { pending_approval: 2, sent: 4 },
    workflow: {
      enabled: true,
      source: 'db',
      preset_id: 'standard-4mode',
      version: 2,
      yaml_drift: false,
      recent_deny_count: 0,
    },
    ...overrides,
  };
}

function makeTrustPolicy(overrides: Partial<TrustPolicyResponse> = {}): TrustPolicyResponse {
  return {
    workspace_root: '/workspace/guard-ag19',
    strict_hitl: false,
    has_override: false,
    effective: {
      default_approval: 'manual',
      auto_approve_rules: [
        { from: 'dev', to: 'test', type: 'verify' },
        { from: 'test', to: 'review', type: 'review' },
      ],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    },
    base: {
      default_approval: 'manual',
      auto_approve_rules: [{ from: 'dev', to: 'test', type: 'verify' }],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    },
    available_modes: ['plan', 'dev', 'test', 'review'],
    ...overrides,
  };
}

function makeThread(overrides: Partial<ThreadSummary> = {}): ThreadSummary {
  return {
    root_id: 'hnd-ag19-1',
    subject: 'AG-19 Pipeline Thread',
    thread_status: 'open',
    latest_message_id: 'msg-1',
    latest_type: 'task',
    latest_status: 'sent',
    latest_from: { mode: 'plan', session_id: 'plan-1' },
    latest_to: { mode: 'dev', session_id: 'dev-1' },
    has_pending_approval: false,
    has_waiting_response: false,
    message_count: 2,
    updated_at: '2026-12-21T10:00:00Z',
    ...overrides,
  };
}

function makeAppApi(threads: ThreadSummary[] = [], tp: TrustPolicyResponse = makeTrustPolicy()): {
  api: ApiClient;
  events: EventStreamClient;
} {
  const detailMap = new Map<string, ThreadDetailResponse>();
  for (const th of threads) {
    detailMap.set(th.root_id, {
      root_id: th.root_id,
      subject: th.subject,
      thread_status: th.thread_status,
      board_path: `.guard/board/${th.root_id}.md`,
      board_markdown: '# Board',
      git_diff_stat: { available: false },
      sender_violations: {},
      pipeline: th.pipeline,
      messages: [],
    });
  }

  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue(makeOverview()),
    listThreads: vi.fn().mockResolvedValue({ threads }),
    getThread: vi.fn().mockImplementation(async (rootId: string) => {
      return (
        detailMap.get(rootId) ?? {
          root_id: rootId,
          subject: rootId,
          thread_status: 'open',
          board_path: `.guard/board/${rootId}.md`,
          board_markdown: '',
          git_diff_stat: { available: false },
          sender_violations: {},
          messages: [],
        }
      );
    }),
    sendMessage: vi.fn(),
    approveMessage: vi.fn(),
    rejectMessage: vi.fn(),
    listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
    saveApprovePreset: vi.fn(),
    deleteApprovePreset: vi.fn(),
    closeThread: vi.fn(),
    reopenThread: vi.fn(),
    deleteThread: vi.fn(),
    deleteMessage: vi.fn(),
    listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
    getSessionPolicy: vi.fn(),
    getPolicies: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag19',
      policy_source: 'guard-policy.yaml',
      rules: [],
    }),
    getTrustPolicy: vi.fn().mockResolvedValue(tp),
    updateTrustPolicy: vi.fn().mockImplementation(async (req) => ({
      ...tp,
      strict_hitl: req.strict_hitl,
      has_override: true,
    })),
    resetTrustPolicyOverride: vi.fn().mockResolvedValue(tp),
    resetViolations: vi.fn(),
    updateSessionMode: vi.fn(),
    updateSessionScope: vi.fn(),
    pauseSession: vi.fn(),
    resumeSession: vi.fn(),
    readFile: vi.fn(),
    listVaults: vi.fn().mockResolvedValue({ default_vault_id: '', vaults: [] }),
    getVault: vi.fn(),
    registerVault: vi.fn(),
    updateVault: vi.fn(),
    unregisterVault: vi.fn(),
  };

  const events: EventStreamClient = { connect: vi.fn(() => vi.fn()) };
  return { api, events };
}

// =============================================================================
// 1. PipelineGraph.vue: 6 states, HUMAN blocked glyph, aria-label, focus-visible, custom modes, XSS
// =============================================================================

describe('AG-19 PipelineGraph.vue', () => {
  const allSixStages: PipelineStageNode[] = [
    { mode: 'plan', state: 'passed', reason: '완료' },
    { mode: 'dev', state: 'blocked', deny_count: 2, reason: '정책 위반 DENY 2건' },
    { mode: 'test', state: 'invalidated', gate_invalidated: true, reason: '관문 무효화' },
    { mode: 'review', state: 'paused', reason: '승인 대기' },
    { mode: 'qa', state: 'running', active_tool: 'run_command', reason: '도구 실행 중' },
    { mode: 'sec', state: 'idle' },
    { mode: 'human', state: 'blocked', reason: '에스컬레이션' },
  ];

  it('renders all 6 pipeline states with distinct visual glyphs, aria-labels, and emits selectStage on click', async () => {
    const wrapper = mount(PipelineGraph, {
      props: {
        stages: allSixStages,
        focusedStage: 'dev',
        interactive: true,
      },
    });

    const buttons = wrapper.findAll('button');
    expect(buttons).toHaveLength(7);

    // Every stage button must carry an accessible aria-label describing mode and state
    for (const btn of buttons) {
      const aria = btn.attributes('aria-label') ?? '';
      expect(aria.length).toBeGreaterThan(0);
    }

    const byMode = (mode: string) =>
      buttons.find((b) => b.text().toUpperCase().includes(mode.toUpperCase()))!;

    expect(byMode('plan').text()).toContain('✓');
    expect(byMode('dev').text()).toContain('✕');
    expect(byMode('test').text()).toContain('↺');
    expect(byMode('review').text()).toContain('⏸');
    expect(byMode('qa').text()).toContain('●');
    expect(byMode('sec').text()).toContain('○');
    // Spec §4: HUMAN blocked uses '!' glyph (! HUMAN), distinct from non-human '✕'
    expect(byMode('human').text()).toContain('!');

    // Click emits selectStage with exact stage mode
    await byMode('test').trigger('click');
    await byMode('human').trigger('click');
    expect(wrapper.emitted('selectStage')).toEqual([['test'], ['human']]);

    wrapper.unmount();
  });

  it('does not emit selectStage when interactive=false and handles empty stages or XSS safely', async () => {
    const emptyWrapper = mount(PipelineGraph, {
      props: { stages: [], interactive: true },
    });
    expect(emptyWrapper.findAll('button')).toHaveLength(0);
    emptyWrapper.unmount();

    const xssStages: PipelineStageNode[] = [
      {
        mode: '<img src=x onerror="window.__xss=1">',
        state: 'blocked',
        reason: '<script>alert(1)</script>',
      },
    ];
    const nonInteractive = mount(PipelineGraph, {
      props: { stages: xssStages, interactive: false },
    });
    expect(nonInteractive.element.querySelector('script')).toBeNull();
    expect(nonInteractive.element.querySelector('img[onerror]')).toBeNull();
    const clickTarget = nonInteractive.find('button');
    if (clickTarget.exists()) {
      await clickTarget.trigger('click');
    }
    expect(nonInteractive.emitted('selectStage')).toBeUndefined();
    nonInteractive.unmount();
  });
});

// =============================================================================
// 2. ThreadListPane.vue: 2-Group Board, Node Click Stop-Propagation, Pending Box Parity, Closed/Legacy Edge Cases
// =============================================================================

describe('AG-19 ThreadListPane.vue Level 1 Pipeline Board', () => {
  it('separates open box into 개입 필요 (blocked/wait) and 자율 진행 중 (none), and emits selectThread(rootId, focusStage) without duplicate event', async () => {
    const blockedEscalation = makeThread({
      root_id: 'r-esc',
      subject: 'AG-13 Diff 계약 변경',
      has_pending_approval: true,
      pipeline: {
        attention_level: 'blocked',
        attention_reason: '에스컬레이션 판단 필요',
        has_escalation: true,
        total_deny_count: 2,
        focus_stage: 'dev',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'blocked', deny_count: 2 },
          { mode: 'test', state: 'invalidated' },
          { mode: 'review', state: 'idle' },
          { mode: 'human', state: 'blocked' },
        ],
      },
    });
    const waitThread = makeThread({
      root_id: 'r-wait',
      subject: 'AG-19 Stage 1 최종 보고',
      has_pending_approval: true,
      pipeline: {
        attention_level: 'wait',
        attention_reason: '최종 완료 보고 확인 대기',
        focus_stage: 'human',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'passed' },
          { mode: 'test', state: 'passed' },
          { mode: 'review', state: 'passed' },
          { mode: 'human', state: 'paused' },
        ],
      },
    });
    const autonomousThread = makeThread({
      root_id: 'r-auto',
      subject: 'OKF 인덱스 문서 최신화',
      has_pending_approval: false,
      pipeline: {
        attention_level: 'none',
        focus_stage: 'dev',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'running' },
          { mode: 'test', state: 'idle' },
          { mode: 'review', state: 'idle' },
          { mode: 'human', state: 'idle' },
        ],
      },
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [blockedEscalation, waitThread, autonomousThread],
        loading: false,
        modeFilter: '',
      },
    });

    const text = wrapper.text();
    expect(text).toContain('개입 필요');
    expect(text).toContain('자율 진행 중');
    expect(text).toContain('ESCALATION');
    expect(text).not.toContain('DENY 2');
    // Order: intervention threads appear BEFORE autonomous group
    expect(text.indexOf('AG-13 Diff 계약 변경')).toBeLessThan(text.indexOf('OKF 인덱스 문서 최신화'));
    expect(text.indexOf('AG-19 Stage 1 최종 보고')).toBeLessThan(text.indexOf('OKF 인덱스 문서 최신화'));

    // Clicking a specific pipeline node inside a card MUST emit selectThread(rootId, stageMode) ONCE (no bubbling double-emit!)
    const testStageBtn = wrapper
      .findAll('button')
      .find((b) => (b.attributes('aria-label') ?? '').toUpperCase().includes('TEST') && b.text().includes('↺'));
    expect(testStageBtn).toBeDefined();
    await testStageBtn!.trigger('click');

    const emitted = wrapper.emitted('selectThread') ?? [];
    expect(emitted).toHaveLength(1);
    expect(emitted[0]).toEqual(['r-esc', 'test']);

    wrapper.unmount();
  });

  it('EDGE CASE: places open thread with has_pending_approval=true into 개입 필요 even if pipeline is missing or reports attention_level=none', () => {
    const legacyPending = makeThread({
      root_id: 'r-leg-pend',
      subject: 'Legacy Pending Without Pipeline',
      has_pending_approval: true,
      pipeline: undefined,
    });
    const toAllPending = makeThread({
      root_id: 'r-all-pend',
      subject: 'To-All Pending With AttentionNone',
      has_pending_approval: true,
      pipeline: {
        attention_level: 'none',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'idle' },
          { mode: 'human', state: 'idle' },
        ],
      },
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [legacyPending, toAllPending],
        loading: false,
        modeFilter: '',
      },
    });

    // Both must be counted under 개입 필요 (2건), NOT 자율 진행 (0건)!
    expect(wrapper.text()).toMatch(/개입 필요\s*2건/);
    expect(wrapper.text()).toMatch(/자율 진행\s*0건/);

    wrapper.unmount();
  });

  it('renders ESCALATION, DENY N, and blocked styling consistently in 승인 대기 dedicated box (P2-1 parity)', () => {
    const blockedPending = makeThread({
      root_id: 'r-pend-blocked',
      subject: '차단된 승인 대기 작업',
      has_pending_approval: true,
      pipeline: {
        attention_level: 'blocked',
        attention_reason: '에스컬레이션 판단 필요',
        has_escalation: true,
        total_deny_count: 3,
        focus_stage: 'human',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'blocked', deny_count: 3 },
          { mode: 'human', state: 'blocked' },
        ],
      },
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '승인 대기',
        threads: [blockedPending],
        loading: false,
        modeFilter: '',
      },
    });

    expect(wrapper.text()).toContain('ESCALATION');
    expect(wrapper.text()).not.toContain('DENY 3');
    // Blocked tone class must be used instead of wait-only tone
    expect(wrapper.html()).toContain('text-status-blocked');
    wrapper.unmount();
  });

  it('EDGE CASE: closed box does not show intervention/ESCALATION chrome even if stale pending/escalation flags exist', () => {
    const staleClosed = makeThread({
      root_id: 'r-closed-stale',
      subject: '종료된 과거 에스컬레이션',
      thread_status: 'closed',
      has_pending_approval: true,
      pipeline: {
        attention_level: 'none',
        has_escalation: true, // simulates backend bug or stale payload
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'passed' },
          { mode: 'human', state: 'passed' },
        ],
      },
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '종료됨',
        threads: [staleClosed],
        loading: false,
        modeFilter: '',
      },
    });

    expect(wrapper.text()).toContain('종료된 과거 에스컬레이션');
    expect(wrapper.text()).not.toContain('개입 필요');
    expect(wrapper.text()).not.toContain('자율 진행 중');
    expect(wrapper.text()).not.toContain('ESCALATION');
    wrapper.unmount();
  });

  it('filters between 전체 / 개입 필요 / 자율 진행 tabs and resets cleanly when viewTitle changes', async () => {
    const waitTh = makeThread({
      root_id: 'r-tab-wait',
      subject: 'Tab Wait Thread',
      has_pending_approval: true,
      pipeline: { attention_level: 'wait', focus_stage: 'dev', stages: [{ mode: 'dev', state: 'paused' }] },
    });
    const autoTh = makeThread({
      root_id: 'r-tab-auto',
      subject: 'Tab Auto Thread',
      has_pending_approval: false,
      pipeline: { attention_level: 'none', focus_stage: 'dev', stages: [{ mode: 'dev', state: 'running' }] },
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [waitTh, autoTh],
        loading: false,
        modeFilter: '',
      },
    });

    const findTab = (label: RegExp) => wrapper.findAll('button').find((b) => label.test(b.text().trim()));
    // Click 개입 필요 filter tab -> hides autonomous thread
    await findTab(/^개입 필요/)!.trigger('click');
    expect(wrapper.text()).toContain('Tab Wait Thread');
    expect(wrapper.text()).not.toContain('Tab Auto Thread');

    // Click 자율 진행 filter tab -> hides intervention thread
    await findTab(/^자율 진행/)!.trigger('click');
    expect(wrapper.text()).not.toContain('Tab Wait Thread');
    expect(wrapper.text()).toContain('Tab Auto Thread');

    // Click autonomous row CTA / card -> emits selectThread once
    const rowBtn = wrapper.findAll('button').find((b) => b.text().includes('Tab Auto Thread'));
    expect(rowBtn).toBeDefined();
    await rowBtn!.trigger('click');
    expect(wrapper.emitted('selectThread')).toHaveLength(1);
    expect(wrapper.emitted('selectThread')![0]![0]).toBe('r-tab-auto');

    // Switch viewTitle to 종료됨 while 자율 진행 tab was selected -> closed threads must still render!
    await wrapper.setProps({
      viewTitle: '종료됨',
      threads: [makeThread({ root_id: 'r-tab-closed', subject: 'Closed After Tab', thread_status: 'closed' })],
    });
    expect(wrapper.text()).toContain('Closed After Tab');

    wrapper.unmount();
  });
});

// =============================================================================
// 3. AppShell.vue Calm Header: Asymmetric Strict HITL Lock/Unlock (3s), WF Alert, SSE Dot, Theme Toggle
// =============================================================================

describe('AG-19 AppShell.vue Calm Header & Asymmetric Emergency Brake', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('locks Strict HITL in 1 click, requires 2-step confirmation within 3s to unlock, and cancels after 3s timeout', async () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview(),
        connectionState: 'connected',
        notificationPermission: 'default',
        trustPolicy: makeTrustPolicy({ strict_hitl: false }),
        togglingStrictHitl: false,
        theme: 'light',
      },
    });

    // 1. HOTL active -> clicking already-active HOTL button must NOT emit toggleStrictHitl
    const hotlBtn = () => wrapper.findAll('button').find((b) => /HOTL/.test(b.text()));
    const strictBtn = () => wrapper.findAll('button').find((b) => /Strict HITL|해제 확인/.test(b.text()));
    expect(hotlBtn()).toBeDefined();
    expect(strictBtn()).toBeDefined();

    await hotlBtn()!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toBeUndefined();

    // 2. Clicking Strict HITL -> 1-click immediate lock!
    await strictBtn()!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toHaveLength(1);

    // 3. Switch prop to strict_hitl=true (locked)
    await wrapper.setProps({ trustPolicy: makeTrustPolicy({ strict_hitl: true }) });

    // Clicking HOTL (to unlock) ONCE -> must NOT emit yet, enters inline confirmation ("해제 확인")
    await hotlBtn()!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toHaveLength(1);
    expect(wrapper.text()).toContain('해제 확인');

    // Wait > 3 seconds -> confirmation expires!
    vi.advanceTimersByTime(3100);
    await flushPromises();
    expect(wrapper.text()).not.toContain('해제 확인');

    // Clicking HOTL again after expiry -> only re-arms (still does NOT emit!)
    await hotlBtn()!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toHaveLength(1);
    expect(wrapper.text()).toContain('해제 확인');

    // Clicking confirm within 3s -> emits 2nd toggleStrictHitl to unlock!
    const confirmBtn = wrapper.findAll('button').find((b) => b.text().includes('해제 확인'));
    expect(confirmBtn).toBeDefined();
    await confirmBtn!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toHaveLength(2);

    wrapper.unmount();
  });

  it('EDGE CASE: clicking Strict HITL while already locked is a no-op and togglingStrictHitl=true blocks duplicate emits', async () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview(),
        connectionState: 'connected',
        notificationPermission: 'granted',
        trustPolicy: makeTrustPolicy({ strict_hitl: true }),
        togglingStrictHitl: false,
        theme: 'light',
      },
    });

    // Notification button hidden when permission !== 'default'
    expect(wrapper.text()).not.toContain('알림 허용');

    // Clicking Strict HITL while already locked must NOT emit or arm unlock
    const strictBtn = wrapper.findAll('button').find((b) => b.text().includes('Strict HITL'));
    expect(strictBtn).toBeDefined();
    await strictBtn!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toBeUndefined();
    expect(wrapper.text()).not.toContain('해제 확인');

    // While togglingStrictHitl=true, HOTL click must be disabled
    await wrapper.setProps({ togglingStrictHitl: true });
    const hotlBtn = wrapper.findAll('button').find((b) => /HOTL/.test(b.text()));
    await hotlBtn!.trigger('click');
    expect(wrapper.emitted('toggleStrictHitl')).toBeUndefined();

    wrapper.unmount();
  });

  it('lights up WF badge only on yaml_drift or recent_deny_count > 0, shows calm WF v2 otherwise, and emits jumpPending/jumpWorkflow/toggleTheme', async () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview({
          pending_approval_count: 3,
          workflow: { enabled: true, source: 'db', version: 2, yaml_drift: false, recent_deny_count: 0 },
        }),
        connectionState: 'connected',
        notificationPermission: 'default',
        trustPolicy: makeTrustPolicy(),
        theme: 'light',
      },
    });

    const wfBtn = () => wrapper.findAll('button').find((b) => /WF\s*v2/.test(b.text()));
    expect(wfBtn()).toBeDefined();
    // Normal state: calm muted styling, no wait/blocked dot inside WF button
    expect(wfBtn()!.html()).not.toContain('bg-status-blocked');
    expect(wfBtn()!.html()).not.toContain('bg-status-wait');

    // Drift state: amber signal dot lit
    await wrapper.setProps({
      overview: makeOverview({
        workflow: { enabled: true, source: 'db', version: 2, yaml_drift: true, recent_deny_count: 0 },
      }),
    });
    expect(wfBtn()!.html()).toMatch(/status-wait/);

    // Deny state: rose signal dot + count lit
    await wrapper.setProps({
      overview: makeOverview({
        workflow: { enabled: true, source: 'db', version: 2, yaml_drift: false, recent_deny_count: 4 },
      }),
    });
    expect(wfBtn()!.html()).toMatch(/status-blocked/);
    expect(wfBtn()!.text()).toContain('4');

    // Click WF -> jumpWorkflow
    await wfBtn()!.trigger('click');
    expect(wrapper.emitted('jumpWorkflow')).toHaveLength(1);

    // Click 개입 N -> jumpPending
    const interveneBtn = wrapper.findAll('button').find((b) => /개입\s*2/.test(b.text()));
    expect(interveneBtn).toBeDefined();
    await interveneBtn!.trigger('click');
    expect(wrapper.emitted('jumpPending')).toHaveLength(1);

    // Click theme toggle -> toggleTheme
    const themeBtn = wrapper
      .findAll('button')
      .find((b) => /다크|라이트/.test(b.text()) || /테마/.test(b.attributes('aria-label') ?? '') || /테마/.test(b.attributes('title') ?? ''));
    expect(themeBtn).toBeDefined();
    await themeBtn!.trigger('click');
    expect(wrapper.emitted('toggleTheme')).toHaveLength(1);

    wrapper.unmount();
  });

  it('EDGE CASE: resets armed Strict HITL unlock confirmation on external SSE unlock, cleans up timer on unmount, and surfaces disconnected SSE & otherVaultsPendingCount', async () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview({ pending_approval_count: 0 }),
        connectionState: 'disconnected',
        notificationPermission: 'granted',
        otherVaultsPendingCount: 3,
        trustPolicy: makeTrustPolicy({ strict_hitl: true }),
        theme: 'light',
      },
    });

    // Disconnected SSE must show blocked/error visual indicator
    expect(wrapper.html()).toMatch(/status-blocked/);
    // pending_approval_count=0 renders calm neutral muted button (NO urgent amber status-wait!)
    const interveneBtn = wrapper.findAll('button').find((b) => /개입\s*0/.test(b.text()));
    expect(interveneBtn).toBeDefined();
    expect(interveneBtn!.html()).not.toContain('status-wait');
    expect(interveneBtn!.html()).not.toContain('status-blocked');

    // Arm unlock confirmation
    const hotlBtn = wrapper.findAll('button').find((b) => /HOTL/.test(b.text()));
    await hotlBtn!.trigger('click');
    expect(wrapper.text()).toContain('해제 확인');

    // External SSE unlocks Strict HITL while armed -> confirmation MUST clear immediately
    await wrapper.setProps({ trustPolicy: makeTrustPolicy({ strict_hitl: false }) });
    await flushPromises();
    expect(wrapper.text()).not.toContain('해제 확인');

    // Re-lock and arm again, then unmount before timer fires -> advancing timer must not throw
    await wrapper.setProps({ trustPolicy: makeTrustPolicy({ strict_hitl: true }) });
    await wrapper.findAll('button').find((b) => /HOTL/.test(b.text()))!.trigger('click');
    expect(wrapper.text()).toContain('해제 확인');
    wrapper.unmount();
    expect(() => vi.advanceTimersByTime(5000)).not.toThrow();
  });

  it('DEF-6 UX EDGE CASE: preserves HOTL segment label when Strict HITL locks and effective.auto_approve_rules becomes empty', () => {
    // Real backend returns effective.auto_approve_rules=[] while strict_hitl=true (base still holds rules)
    const lockedTp = makeTrustPolicy({
      strict_hitl: true,
      has_override: true,
      effective: {
        default_approval: 'manual',
        auto_approve_rules: [],
        require_manual_if_scope_lock: true,
        max_auto_hops: 6,
      },
    });
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview(),
        connectionState: 'connected',
        notificationPermission: 'granted',
        trustPolicy: lockedTp,
        theme: 'light',
      },
    });

    const leftSeg = wrapper
      .findAll('button')
      .find((b) => /\b(HOTL|HITL)\b/.test(b.text()) && !b.text().includes('Strict HITL'));
    expect(leftSeg).toBeDefined();
    // Left recovery segment must read 'HOTL' (not confusing '[ HITL | Strict HITL ]')
    expect(leftSeg!.text()).toContain('HOTL');
    wrapper.unmount();
  });

  it('2ND-ORDER EDGE CASE: AppShell renders cleanly with strict_hitl=true & 0 base rules, and with trustPolicy=null', async () => {
    const emptyBaseLocked = makeTrustPolicy({
      strict_hitl: true,
      has_override: true,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
    });
    const wLocked = mount(AppShell, {
      props: {
        overview: makeOverview(),
        connectionState: 'connected',
        notificationPermission: 'granted',
        trustPolicy: emptyBaseLocked,
        theme: 'light',
      },
    });
    const leftSeg = wLocked
      .findAll('button')
      .find((b) => /\b(HOTL|HITL)\b/.test(b.text()) && !b.text().includes('Strict HITL'));
    expect(leftSeg).toBeDefined();
    expect(leftSeg!.text()).toContain('HOTL');
    // 2-step unlock still works
    await leftSeg!.trigger('click');
    const confirmBtn = wLocked.findAll('button').find((b) => b.text().includes('해제 확인'));
    expect(confirmBtn).toBeDefined();
    await confirmBtn!.trigger('click');
    expect(wLocked.emitted('toggleStrictHitl')).toHaveLength(1);
    wLocked.unmount();

    // Null trustPolicy before initial fetch completes
    const wNull = mount(AppShell, {
      props: {
        overview: null,
        connectionState: 'reconnecting',
        notificationPermission: 'denied',
        trustPolicy: null,
        theme: 'dark',
      },
    });
    expect(wNull.exists()).toBe(true);
    wNull.unmount();
  });
});

// =============================================================================
// 4. App.vue Integration: Light Default, Dark Toggle + localStorage Persistence, Stage Click Navigation
// =============================================================================

describe('AG-19 App.vue Theme Persistence & Pipeline Stage Navigation', () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute('data-theme');
  });

  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
    localStorage.clear();
    document.documentElement.removeAttribute('data-theme');
  });

  it('defaults to light mode, toggles dark mode with data-theme + localStorage, and restores on remount', async () => {
    const { api, events } = makeAppApi();
    setStoreDependencies({ api, events });

    const w1 = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Default must be light (data-theme !== 'dark')
    expect(document.documentElement.getAttribute('data-theme')).not.toBe('dark');

    const themeBtn = w1
      .find('header')
      .findAll('button')
      .find((b) => /다크|라이트/.test(b.text()) || /테마/.test(b.attributes('aria-label') ?? '') || /테마/.test(b.attributes('title') ?? ''));
    expect(themeBtn).toBeDefined();
    await themeBtn!.trigger('click');
    await flushPromises();

    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    // Remount new App -> must restore dark theme from localStorage
    w1.unmount();
    document.documentElement.removeAttribute('data-theme');

    const w2 = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
    w2.unmount();
  });

  it('navigates to ThreadDetailPane when clicking a pipeline stage node on the Level 1 board', async () => {
    const th = makeThread({
      root_id: 'r-stage-nav',
      subject: 'Stage Nav Thread',
      has_pending_approval: true,
      pipeline: {
        attention_level: 'wait',
        focus_stage: 'dev',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'paused' },
          { mode: 'human', state: 'idle' },
        ],
      },
    });
    const { api, events } = makeAppApi([th]);
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const devStageBtn = wrapper
      .find('main')
      .findAll('button')
      .find((b) => (b.attributes('aria-label') ?? '').toUpperCase().includes('DEV') && b.text().includes('⏸'));
    expect(devStageBtn).toBeDefined();
    await devStageBtn!.trigger('click');
    await flushPromises();

    expect(api.getThread).toHaveBeenCalledWith('r-stage-nav');
    expect(wrapper.find('main').text()).toContain('Stage Nav Thread');
    wrapper.unmount();
  });
});
