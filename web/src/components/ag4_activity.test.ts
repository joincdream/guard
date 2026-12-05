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
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-blocked', violation_count: 0 }),
    readFile: vi.fn(),
  };

  const events: EventStreamClient = {
    connect: vi.fn(() => vi.fn()),
  };

  return { api, events };
}

function findSidebarLabelButton(wrapper: ReturnType<typeof mount>, label: string) {
  const aside = wrapper.find('aside');
  const pattern = new RegExp(`^\\s*${label}(\\s*\\d+)?\\s*$`);
  return aside.findAll('button').find((btn) => pattern.test(btn.text()));
}

function findSessionChip(wrapper: ReturnType<typeof mount>, sessionId: string) {
  return wrapper
    .find('main')
    .findAll('button')
    .find((btn) => btn.text().includes(sessionId));
}

describe('AG-4 Session Activity UI (SidebarPane, ThreadListPane, SessionDetailPane, StatusBadge)', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-05T10:00:30Z'));
  });

  afterEach(() => {
    resetStoreDependencies();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('renders 4-tier SidebarPane label indicators and ThreadListPane SessionStrip dots/labels', async () => {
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
        id: 'dev-wt1',
        mode: 'DEV',
        state: 'WAIT',
        activity_state: 'idle',
        last_activity_at: '2026-12-05T09:59:00Z',
        pid: 1004,
        workspace: '/workspace/guard-ag4',
        violation_count: 0,
        created_at: '2026-12-05T09:50:00Z',
        updated_at: '2026-12-05T09:59:00Z',
        events: [],
      },
    ];

    const deps = createActivityApi(sessions);
    setStoreDependencies(deps);

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. SidebarPane 4-tier dot priority:
    // - REVIEW (no session) -> bg-fg-muted
    // - PLAN (idle only) -> bg-status-idle (not pulsing)
    // - DEV (working + wait, not blocked) -> bg-status-active + animate-pulse
    // - TEST (blocked + working) -> bg-status-blocked (beats working)
    const reviewLabel = findSidebarLabelButton(wrapper, 'REVIEW');
    const planLabel = findSidebarLabelButton(wrapper, 'PLAN');
    const devLabel = findSidebarLabelButton(wrapper, 'DEV');
    const testLabel = findSidebarLabelButton(wrapper, 'TEST');

    expect(reviewLabel?.find('.bg-fg-muted').exists()).toBe(true);
    expect(planLabel?.find('.bg-status-idle').exists()).toBe(true);
    expect(planLabel?.find('.animate-pulse').exists()).toBe(false);
    expect(devLabel?.find('.bg-status-active.animate-pulse').exists()).toBe(true);
    expect(testLabel?.find('.bg-status-blocked').exists()).toBe(true);

    // 2. ThreadListPane SessionStrip chips:
    const devWorkChip = findSessionChip(wrapper, 'dev-w1');
    expect(devWorkChip).toBeDefined();
    expect(devWorkChip?.find('.bg-status-active.animate-pulse').exists()).toBe(true);
    expect(devWorkChip?.text()).toContain('WORKING');
    expect(devWorkChip?.text()).toContain('edit_file');
    expect(devWorkChip?.text()).toContain('12s');

    const planIdleChip = findSessionChip(wrapper, 'plan-i1');
    expect(planIdleChip).toBeDefined();
    expect(planIdleChip?.find('.bg-status-idle').exists()).toBe(true);
    expect(planIdleChip?.text()).toContain('IDLE');

    // BLOCKED chip preserves BLOCKED HOTL label alongside WORKING + tool
    const testBlockedChip = findSessionChip(wrapper, 'test-b1');
    expect(testBlockedChip).toBeDefined();
    expect(testBlockedChip?.find('.bg-status-blocked').exists()).toBe(true);
    expect(testBlockedChip?.text()).toContain('BLOCKED');
    expect(testBlockedChip?.text()).toContain('WORKING');
    expect(testBlockedChip?.text()).toContain('run_command');

    // WAIT chip preserves WAIT HOTL label alongside IDLE
    const devWaitChip = findSessionChip(wrapper, 'dev-wt1');
    expect(devWaitChip).toBeDefined();
    expect(devWaitChip?.text()).toContain('WAIT');
    expect(devWaitChip?.text()).toContain('IDLE');

    // Advance timer by 3 seconds -> elapsed time updates reactively (12s -> 15s)
    vi.advanceTimersByTime(3000);
    await flushPromises();
    expect(devWorkChip?.text()).toContain('15s');

    wrapper.unmount();
  });

  it('renders SessionDetailPane badges without duplicate IDLE and keeps HOTL WAIT/BLOCKED alongside activity', async () => {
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
        id: 'test-wt1',
        mode: 'TEST',
        state: 'WAIT',
        activity_state: 'working',
        current_tool: 'run_command',
        last_activity_at: '2026-12-05T10:00:25Z',
        pid: 2003,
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

    // 1. IDLE session: exactly one IDLE StatusBadge (no duplicate IDLE badge — Low-1 regression check)
    const idleChip = findSessionChip(wrapper, 'plan-i1');
    expect(idleChip).toBeDefined();
    await idleChip?.trigger('click');
    await flushPromises();
    const idleBadges = wrapper
      .find('main')
      .findAll('span')
      .filter((el) => el.text().trim() === 'IDLE' && el.classes().includes('border'));
    expect(idleBadges.length).toBe(1);

    // Return to list
    const backBtn1 = wrapper.find('main').findAll('button').find((b) => b.text().includes('받은 편지함'));
    await backBtn1?.trigger('click');
    await flushPromises();

    // 2. WORKING (ACTIVE) session: StatusBadge 'WORKING' uses active tone + tool + elapsed time
    const workChip = findSessionChip(wrapper, 'dev-w1');
    expect(workChip).toBeDefined();
    await workChip?.trigger('click');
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

    // Return to list
    const backBtn2 = wrapper.find('main').findAll('button').find((b) => b.text().includes('받은 편지함'));
    await backBtn2?.trigger('click');
    await flushPromises();

    // 3. WAIT + WORKING session: both WAIT and WORKING badges shown
    const waitChip = findSessionChip(wrapper, 'test-wt1');
    expect(waitChip).toBeDefined();
    await waitChip?.trigger('click');
    await flushPromises();
    const waitMainText = wrapper.find('main').text();
    expect(waitMainText).toContain('WAIT');
    expect(waitMainText).toContain('WORKING');
    expect(waitMainText).toContain('run_command');

    wrapper.unmount();
  });

  it('clears elapsed-time intervals on unmount for both ThreadListPane and SessionDetailPane', async () => {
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

    // ThreadListPane mounted -> at least 1 interval registered.
    const intervalsAfterList = setIntervalSpy.mock.calls.length;
    expect(intervalsAfterList).toBeGreaterThanOrEqual(1);

    // Switch to SessionDetailPane -> ThreadListPane unmounts (clears its interval) and SessionDetailPane registers its own.
    const tmrChip = findSessionChip(wrapper, 'dev-tmr');
    expect(tmrChip).toBeDefined();
    await tmrChip?.trigger('click');
    await flushPromises();

    const totalSetIntervals = setIntervalSpy.mock.calls.length;
    expect(totalSetIntervals).toBeGreaterThan(intervalsAfterList);

    // Unmount App -> SessionDetailPane clears its interval too.
    wrapper.unmount();
    expect(clearIntervalSpy.mock.calls.length).toBeGreaterThanOrEqual(totalSetIntervals);
  });
});
