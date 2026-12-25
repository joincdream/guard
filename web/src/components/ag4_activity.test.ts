import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type { OverviewResponse, SessionPolicyResponse, SessionView } from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';

function createActivityApi(sessions: SessionView[]): { api: ApiClient; events: EventStreamClient } {
  const overview: OverviewResponse = {
    workspace_root: '/workspace/guard-ag4',
    active_sessions: sessions.length,
    blocked_sessions: sessions.filter((s) => s.state === 'BLOCKED').length,
    pending_approval_count: 0,
    active_threads_count: 0,
    closed_threads_count: 0,
    status_counts: {},
  };

  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue(overview),
    listThreads: vi.fn().mockResolvedValue({ threads: [] }),
    getThread: vi.fn(),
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
    listSessions: vi.fn().mockResolvedValue({ sessions }),
    getSessionPolicy: vi.fn().mockImplementation(
      async (id: string): Promise<SessionPolicyResponse> => ({
        session_id: id,
        mode: sessions.find((s) => s.id === id)?.mode ?? 'DEV',
        policy_source: 'guard-policy.yaml',
        rules: [],
      }),
    ),
    getPolicies: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag4',
      policy_source: 'guard-policy.yaml',
      rules: [],
    }),
    getTrustPolicy: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag4',
      strict_hitl: false,
      has_override: false,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      available_modes: ['plan', 'dev', 'test', 'review'],
    }),
    updateTrustPolicy: vi.fn(),
    resetTrustPolicyOverride: vi.fn(),
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-blocked', violation_count: 0 }),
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

  const events: EventStreamClient = {
    connect: vi.fn(() => vi.fn()),
  };

  return { api, events };
}

function findSidebarSessionButton(wrapper: ReturnType<typeof mount>, sessionId: string) {
  return wrapper
    .find('aside')
    .findAll('button')
    .find((btn) => (btn.attributes('title') ?? '').includes(sessionId));
}

function findSidebarAllSessionsButton(wrapper: ReturnType<typeof mount>) {
  return wrapper
    .find('aside')
    .findAll('button')
    .find((btn) => btn.text().includes('전체 세션'));
}

function findSessionCard(wrapper: ReturnType<typeof mount>, sessionId: string) {
  return wrapper
    .find('main')
    .findAll('[role="button"]')
    .find((card) => card.text().includes(sessionId));
}

describe('AG-4 & AG-6 Session Activity UI (SidebarPane, SessionListPane, SessionDetailPane, StatusBadge)', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-05T10:00:30Z'));
  });

  afterEach(() => {
    resetStoreDependencies();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('renders 3-tier SidebarPane session indicators and SessionListPane cards with WORKING/IDLE/DENY', async () => {
    const sessions: SessionView[] = [
      {
        id: 'dev-w1',
        mode: 'DEV',
        state: 'ACTIVE',
        activity_state: 'working',
        current_tool: 'edit_file',
        last_activity_at: '2026-12-05T10:00:18Z', // 12s ago
        pid: 1001,
        workspace: '/workspace/guard-ag4',
        violation_count: 0,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T10:00:18Z',
        events: [],
      },
      {
        id: 'plan-i1',
        mode: 'PLAN',
        state: 'IDLE',
        activity_state: 'idle',
        last_activity_at: '2026-12-05T09:58:00Z',
        pid: 1002,
        workspace: '/workspace/guard-ag4',
        violation_count: 0,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T09:58:00Z',
        events: [],
      },
      {
        id: 'test-b1',
        mode: 'TEST',
        state: 'BLOCKED',
        activity_state: 'working',
        current_tool: 'run_command',
        last_activity_at: '2026-12-05T10:00:25Z', // 5s ago
        pid: 1003,
        workspace: '/workspace/guard-ag4',
        violation_count: 3,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T10:00:25Z',
        events: [],
      },
      {
        id: 'rev-i2',
        mode: 'REVIEW',
        state: 'BLOCKED',
        activity_state: 'idle',
        last_activity_at: '2026-12-05T09:59:00Z',
        pid: 1004,
        workspace: '/workspace/guard-ag4',
        violation_count: 2,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T09:59:00Z',
        events: [],
      },
    ];

    const deps = createActivityApi(sessions);
    setStoreDependencies(deps);

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. SidebarPane individual session indicators (AG-8):
    // - Status dot always reflects real-time WORKING (bg-status-active + animate-pulse) / IDLE (bg-status-idle)
    // - violation_count > 0 keeps the real-time WORKING/IDLE dot and shows DENY N as a separate auxiliary badge
    const devSessBtn = findSidebarSessionButton(wrapper, 'dev-w1');
    const planSessBtn = findSidebarSessionButton(wrapper, 'plan-i1');
    const testSessBtn = findSidebarSessionButton(wrapper, 'test-b1');
    const reviewSessBtn = findSidebarSessionButton(wrapper, 'rev-i2');

    expect(devSessBtn?.find('.bg-status-active.animate-pulse').exists()).toBe(true);
    expect(planSessBtn?.find('.bg-status-idle').exists()).toBe(true);
    expect(planSessBtn?.find('.animate-pulse').exists()).toBe(false);
    expect(testSessBtn?.find('.bg-status-active.animate-pulse').exists()).toBe(true);
    expect(testSessBtn?.find('.bg-status-blocked').exists()).toBe(false);
    expect(testSessBtn?.text()).toContain('WORKING');
    expect(testSessBtn?.text()).not.toContain('DENY 3');
    expect(reviewSessBtn?.find('.bg-status-idle').exists()).toBe(true);
    expect(reviewSessBtn?.find('.animate-pulse').exists()).toBe(false);
    expect(reviewSessBtn?.find('.bg-status-blocked').exists()).toBe(false);
    expect(reviewSessBtn?.text()).toContain('IDLE');
    expect(reviewSessBtn?.text()).not.toContain('DENY 2');

    // 2. Navigate to SessionListPane ("전체 세션")
    const allSessionsBtn = findSidebarAllSessionsButton(wrapper);
    expect(allSessionsBtn).toBeDefined();
    await allSessionsBtn?.trigger('click');
    await flushPromises();

    const devWorkCard = findSessionCard(wrapper, 'dev-w1');
    expect(devWorkCard).toBeDefined();
    expect(devWorkCard?.find('.bg-status-active.animate-pulse').exists()).toBe(true);
    expect(devWorkCard?.text()).toContain('WORKING');
    expect(devWorkCard?.text()).toContain('edit_file');
    expect(devWorkCard?.text()).toContain('12s');

    const planIdleCard = findSessionCard(wrapper, 'plan-i1');
    expect(planIdleCard).toBeDefined();
    expect(planIdleCard?.find('.bg-status-idle').exists()).toBe(true);
    expect(planIdleCard?.text()).toContain('IDLE');

    // AG-6 unified glossary: DENY 3 alongside WORKING + tool, no legacy BLOCKED
    const testDenyCard = findSessionCard(wrapper, 'test-b1');
    expect(testDenyCard).toBeDefined();
    expect(testDenyCard?.find('.bg-status-blocked').exists()).toBe(true);
    expect(testDenyCard?.text()).toContain('DENY 3');
    expect(testDenyCard?.text()).toContain('WORKING');
    expect(testDenyCard?.text()).toContain('run_command');
    expect(testDenyCard?.text()).not.toContain('BLOCKED');

    // Advance timer by 3 seconds -> elapsed time updates reactively (12s -> 15s)
    vi.advanceTimersByTime(3000);
    await flushPromises();
    expect(devWorkCard?.text()).toContain('15s');

    wrapper.unmount();
  });

  it('renders SessionDetailPane badges with unified WORKING/IDLE/DENY glossary and without WAIT/BLOCKED', async () => {
    const sessions: SessionView[] = [
      {
        id: 'plan-i1',
        mode: 'PLAN',
        state: 'IDLE',
        activity_state: 'idle',
        last_activity_at: '2026-12-05T09:58:00Z',
        pid: 2001,
        workspace: '/workspace/guard-ag4',
        violation_count: 0,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T09:58:00Z',
        events: [],
      },
      {
        id: 'dev-w1',
        mode: 'DEV',
        state: 'ACTIVE',
        activity_state: 'working',
        current_tool: 'wakeup',
        last_activity_at: '2026-12-05T10:00:20Z', // 10s ago
        pid: 2002,
        workspace: '/workspace/guard-ag4',
        violation_count: 0,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T10:00:20Z',
        events: [],
      },
      {
        id: 'test-d1',
        mode: 'TEST',
        state: 'BLOCKED',
        activity_state: 'working',
        current_tool: 'run_command',
        last_activity_at: '2026-12-05T10:00:25Z',
        pid: 2003,
        workspace: '/workspace/guard-ag4',
        violation_count: 2,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T10:00:25Z',
        events: [],
      },
    ];

    setStoreDependencies(createActivityApi(sessions));
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. IDLE session: exactly one IDLE StatusBadge
    await findSidebarSessionButton(wrapper, 'plan-i1')?.trigger('click');
    await flushPromises();
    const idleBadges = wrapper
      .find('main')
      .findAll('span')
      .filter((el) => el.text().trim() === 'IDLE' && el.classes().includes('border'));
    expect(idleBadges.length).toBe(1);

    // 2. WORKING session: StatusBadge 'WORKING' uses active tone + tool + elapsed time
    await findSidebarSessionButton(wrapper, 'dev-w1')?.trigger('click');
    await flushPromises();
    const workingBadge = wrapper
      .find('main')
      .findAll('span')
      .find((el) => el.text().trim() === 'WORKING');
    expect(workingBadge).toBeDefined();
    expect(workingBadge?.classes()).toContain('bg-status-active-bg');
    expect(workingBadge?.classes()).toContain('text-status-active');
    expect(workingBadge?.classes()).toContain('border-status-active-border');
    expect(wrapper.find('main').text()).toContain('wakeup');
    expect(wrapper.find('main').text()).toContain('10s');

    // 3. DENY + WORKING session: DENY 2 and WORKING badges shown, no WAIT/BLOCKED
    await findSidebarSessionButton(wrapper, 'test-d1')?.trigger('click');
    await flushPromises();
    const denyMainText = wrapper.find('main').text();
    expect(denyMainText).toContain('DENY 2');
    expect(denyMainText).toContain('WORKING');
    expect(denyMainText).toContain('run_command');
    expect(denyMainText).not.toContain('BLOCKED');
    expect(denyMainText).not.toContain('WAIT');

    wrapper.unmount();
  });

  it('clears elapsed-time intervals on unmount for both SessionListPane and SessionDetailPane', async () => {
    const setIntervalSpy = vi.spyOn(globalThis, 'setInterval');
    const clearIntervalSpy = vi.spyOn(globalThis, 'clearInterval');

    const sessions: SessionView[] = [
      {
        id: 'dev-tmr',
        mode: 'DEV',
        state: 'ACTIVE',
        activity_state: 'working',
        current_tool: 'read_file',
        last_activity_at: '2026-12-05T10:00:25Z',
        pid: 3001,
        workspace: '/workspace/guard-ag4',
        violation_count: 0,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T10:00:25Z',
        events: [],
      },
    ];

    setStoreDependencies(createActivityApi(sessions));
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Open SessionListPane -> at least 1 interval registered.
    await findSidebarAllSessionsButton(wrapper)?.trigger('click');
    await flushPromises();
    const intervalsAfterList = setIntervalSpy.mock.calls.length;
    expect(intervalsAfterList).toBeGreaterThanOrEqual(1);

    // Switch to SessionDetailPane -> SessionListPane unmounts (clears its interval) and SessionDetailPane registers its own.
    const tmrCard = findSessionCard(wrapper, 'dev-tmr');
    expect(tmrCard).toBeDefined();
    await tmrCard?.trigger('click');
    await flushPromises();

    const totalSetIntervals = setIntervalSpy.mock.calls.length;
    expect(totalSetIntervals).toBeGreaterThan(intervalsAfterList);

    // Unmount App -> SessionDetailPane clears its interval too.
    wrapper.unmount();
    expect(clearIntervalSpy.mock.calls.length).toBeGreaterThanOrEqual(totalSetIntervals);
  });
});
