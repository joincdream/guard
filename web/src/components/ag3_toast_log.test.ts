import { flushPromises, mount, type VueWrapper } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import { createGuardApi } from '../api/guardApi';
import type { ApiClient, EventStreamClient, EventStreamHandlers } from '../contract/api';
import type {
  ApproveMessageResponse,
  Message,
  OverviewResponse,
  ThreadDetailResponse,
  ThreadSummary,
} from '../contract/schema';
import { createFrontendLogger } from '../logging/logger';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { useLogStore } from '../stores/useLogStore';

function makePendingMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'hnd-20261205-msg1',
    root_id: 'hnd-20261205-root1',
    board_path: '.guard/board/hnd-20261205-root1.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-1' },
    to: { mode: 'dev', session_id: 'dev-1' },
    summary: 'AG-3 approval test task',
    status: 'pending_approval',
    created_at: '2026-12-05T14:00:00Z',
    updated_at: '2026-12-05T14:00:00Z',
    ...overrides,
  };
}

function makeFixtures() {
  const msg = makePendingMessage();
  const overview: OverviewResponse = {
    workspace_root: '/workspace/guard-ag3',
    active_sessions: 1,
    blocked_sessions: 0,
    pending_approval_count: 1,
    active_threads_count: 1,
    closed_threads_count: 0,
    status_counts: { pending_approval: 1 },
  };
  const threadSummary: ThreadSummary = {
    root_id: msg.root_id,
    subject: msg.summary,
    thread_status: 'open',
    latest_message_id: msg.id,
    latest_type: msg.type,
    latest_status: msg.status,
    latest_from: msg.from,
    latest_to: msg.to,
    has_pending_approval: true,
    has_waiting_response: false,
    message_count: 1,
    updated_at: msg.updated_at,
  };
  const threadDetail: ThreadDetailResponse = {
    root_id: msg.root_id,
    subject: msg.summary,
    thread_status: 'open',
    board_path: msg.board_path,
    board_markdown: '# Board',
    git_diff_stat: { available: false },
    sender_violations: {},
    messages: [msg],
  };
  return { msg, overview, threadSummary, threadDetail };
}

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

describe('AG-3 Toast & EventLogDrawer UI Integration (TC-FE-UI-AG3-01 ~ 04)', () => {
  let activeWrappers: VueWrapper[] = [];

  beforeEach(() => {
    vi.useFakeTimers();
    activeWrappers = [];
  });

  afterEach(() => {
    for (const w of activeWrappers) {
      w.unmount();
    }
    activeWrappers = [];
    resetStoreDependencies();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  function mountAppWithDeps(api: ApiClient, onConnect?: (handlers: EventStreamHandlers) => void) {
    const logger = createFrontendLogger();
    const events: EventStreamClient = {
      connect: vi.fn((handlers) => {
        onConnect?.(handlers);
        return vi.fn();
      }),
    };
    setStoreDependencies({ api, events, logger });

    const pinia = createPinia();
    const logStore = useLogStore(pinia);
    logStore.attachToLogger(logger);

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [pinia] },
    });
    activeWrappers.push(wrapper);
    return { wrapper, logger, logStore };
  }

  it('TC-FE-UI-AG3-01: renders success, warning, and info toasts for 3-way approveMessage results', async () => {
    const cases: Array<{
      label: string;
      resp: ApproveMessageResponse;
      wantLevel: 'success' | 'warning' | 'info';
      wantReason?: string;
    }> = [
      {
        label: 'pushed=true -> success',
        resp: { message: makePendingMessage({ status: 'sent' }), scope_locked: false, buffered: false, pushed: true },
        wantLevel: 'success',
      },
      {
        label: 'buffered=true -> warning',
        resp: {
          message: makePendingMessage({ status: 'sent' }),
          scope_locked: false,
          buffered: true,
          pushed: false,
          push_reason: 'offline_buffered',
        },
        wantLevel: 'warning',
      },
      {
        label: 'pushed=false & buffered=false -> info with push_reason',
        resp: {
          message: makePendingMessage({ status: 'sent' }),
          scope_locked: false,
          buffered: false,
          pushed: false,
          push_reason: 'no_active_session',
        },
        wantLevel: 'info',
        wantReason: 'no_active_session',
      },
    ];

    for (const tc of cases) {
      const { overview, threadSummary, threadDetail } = makeFixtures();
      const api: ApiClient = {
        getOverview: vi.fn().mockResolvedValue(overview),
        listThreads: vi.fn().mockResolvedValue({ threads: [threadSummary] }),
        getThread: vi.fn().mockResolvedValue(threadDetail),
        sendMessage: vi.fn(),
        approveMessage: vi.fn().mockResolvedValue(tc.resp),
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
        getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/workspace/guard-ag3', policy_source: 'guard-policy.yaml', rules: [] }),
        getTrustPolicy: vi.fn().mockResolvedValue({
          workspace_root: '/workspace/guard-ag3',
          strict_hitl: false,
          has_override: false,
          effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
          base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
          available_modes: ['plan', 'dev', 'test', 'review'],
        }),
        updateTrustPolicy: vi.fn(),
        resetTrustPolicyOverride: vi.fn(),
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

      const { wrapper, logStore } = mountAppWithDeps(api);
      await flushPromises();

      // Open thread detail
      const threadRow = wrapper.find('main').findAll('button').find((b) => b.text().includes(threadSummary.subject));
      expect(threadRow, tc.label).toBeDefined();
      await threadRow!.trigger('click');
      await flushPromises();

      // Click approve button
    const approveBtn = wrapper
      .find('main')
      .findAll('button')
      .find((b) => /승인 및 .*전달|^\s*승인(\s*\(지시어 포함\))?\s*$/.test(b.text()));
      expect(approveBtn, tc.label).toBeDefined();
      await approveBtn!.trigger('click');
      await flushPromises();

      expect(logStore.toasts, tc.label).toHaveLength(1);
      expect(logStore.toasts[0]?.level, tc.label).toBe(tc.wantLevel);
      if (tc.wantReason) {
        expect(`${logStore.toasts[0]?.title} ${logStore.toasts[0]?.detail ?? ''}`, tc.label).toContain(tc.wantReason);
      }

      wrapper.unmount();
      activeWrappers = activeWrappers.filter((w) => w !== wrapper);
    }
  });

  it('TC-FE-UI-AG3-02: prevents duplicate toasts on API error and exposes request_id badge in EventLogDrawer', async () => {
    const { overview, threadSummary, threadDetail } = makeFixtures();
    const logger = createFrontendLogger();

    const fetchMock = vi.fn<typeof fetch>().mockImplementation(async (input) => {
      const url = String(input);
      if (url.endsWith('/api/vaults')) return jsonResponse({ default_vault_id: '', vaults: [] });
      if (url.endsWith('/api/overview')) return jsonResponse(overview);
      if (url.includes('/api/threads?')) return jsonResponse({ threads: [threadSummary] });
      if (url.endsWith(`/api/threads/${threadSummary.root_id}`)) return jsonResponse(threadDetail);
      if (url.endsWith('/api/sessions')) return jsonResponse({ sessions: [] });
      if (url.endsWith('/api/policies')) {
        return jsonResponse({ workspace_root: '/workspace/guard-ag3', policy_source: 'guard-policy.yaml', rules: [] });
      }
      if (url.endsWith('/api/approve-presets')) {
        return jsonResponse({ presets: [] });
      }
      if (url.endsWith(`/api/messages/${threadSummary.latest_message_id}/approve`)) {
        return jsonResponse(
          {
            error: {
              code: 'INVALID_TRANSITION',
              message: 'already processed',
              request_id: 'req-deadbeef12345678',
            },
          },
          409,
          { 'X-Request-Id': 'req-deadbeef12345678' },
        );
      }
      return jsonResponse({ error: { code: 'NOT_FOUND', message: 'not found' } }, 404);
    });

    const api = createGuardApi({ fetchImpl: fetchMock, logger });
    const events: EventStreamClient = { connect: vi.fn(() => vi.fn()) };
    setStoreDependencies({ api, events, logger });

    const pinia = createPinia();
    const logStore = useLogStore(pinia);
    logStore.attachToLogger(logger);

    const wrapper = mount(App, { attachTo: document.body, global: { plugins: [pinia] } });
    activeWrappers.push(wrapper);
    await flushPromises();

    const threadRow = wrapper.find('main').findAll('button').find((b) => b.text().includes(threadSummary.subject));
    await threadRow!.trigger('click');
    await flushPromises();

    const approveBtn = wrapper
      .find('main')
      .findAll('button')
      .find((b) => /승인 및 .*전달|^\s*승인(\s*\(지시어 포함\))?\s*$/.test(b.text()));
    await approveBtn!.trigger('click');
    await flushPromises();

    // httpClient logs category='api', toast=false; App.vue emits single user-facing toast with dedupeKey.
    expect(logStore.toasts).toHaveLength(1);
    expect(logStore.toasts[0]?.dedupeKey).toBe('api:req-deadbeef12345678');

    // Open EventLogDrawer and verify request_id badge is rendered inside drawer DOM (Review Low-2).
    logStore.openDrawer();
    await flushPromises();
    expect(document.body.textContent).toContain('req-deadbeef12345678');
  });

  it('TC-FE-UI-AG3-03: routes SSE system_log (info log-only vs warning toast) and SSE reconnect events', async () => {
    const { overview } = makeFixtures();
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
      listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/workspace/guard-ag3', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/guard-ag3',
        strict_hitl: false,
        has_override: false,
        effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
        base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
        available_modes: ['plan', 'dev', 'test', 'review'],
      }),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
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

    let capturedHandlers: EventStreamHandlers | undefined;
    const { logStore } = mountAppWithDeps(api, (h) => {
      capturedHandlers = h;
    });
    await flushPromises();
    expect(capturedHandlers).toBeDefined();

    // 1. SSE system_log info -> log only, category='backend', meta.backend_category preserved, no toast.
    capturedHandlers!.onSystemLog?.({
      level: 'info',
      category: 'handoff',
      title: 'Push fallback info',
      timestamp: '2026-12-05T14:00:00Z',
    });
    expect(logStore.toasts).toHaveLength(0);
    const infoEntry = logStore.logs.find((l) => l.title === 'Push fallback info');
    expect(infoEntry).toBeDefined();
    expect(infoEntry?.category).toBe('backend');
    expect(infoEntry?.meta?.backend_category).toBe('handoff');

    // 2. SSE system_log warning -> toast + log + unreadAlertCount incremented.
    capturedHandlers!.onSystemLog?.({
      level: 'warning',
      category: 'session',
      title: 'Policy warning detected',
      timestamp: '2026-12-05T14:00:01Z',
    });
    expect(logStore.toasts.some((t) => t.title === 'Policy warning detected')).toBe(true);
    expect(logStore.unreadAlertCount).toBeGreaterThanOrEqual(1);

    // 3. SSE reconnecting -> connected logged under category='sse'.
    capturedHandlers!.onStateChange?.('reconnecting');
    capturedHandlers!.onStateChange?.('connected');
    expect(logStore.logs.some((l) => l.category === 'sse')).toBe(true);
  });

  it('TC-FE-UI-AG3-04: toggles EventLogDrawer, filters with aria-pressed, clears logs, closes on Escape, and preserves ToastContainer ARIA', async () => {
    const { overview } = makeFixtures();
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
      listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/workspace/guard-ag3', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/guard-ag3',
        strict_hitl: false,
        has_override: false,
        effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
        base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
        available_modes: ['plan', 'dev', 'test', 'review'],
      }),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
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

    const { wrapper, logger, logStore } = mountAppWithDeps(api);
    await flushPromises();

    logger.error('backend', 'Backend failure event');
    logger.warn('sse', 'SSE warning event');
    logger.info('system', 'System info event');
    await flushPromises();

    // Unread alert badge reflects warning + error (2).
    expect(logStore.unreadAlertCount).toBe(2);

    // ToastContainer ARIA attributes (role="alert" for error, role="status" for warning, aria-live region).
    const toastRegion = document.body.querySelector('[aria-live]');
    expect(toastRegion).not.toBeNull();
    expect(document.body.querySelector('[role="alert"]')).not.toBeNull();
    expect(document.body.querySelector('[role="status"]')).not.toBeNull();

    // Click AppShell log toggle button to open drawer -> resets unreadAlertCount to 0.
    const logToggleBtn = wrapper
      .find('header')
      .findAll('button')
      .find((b) => b.text().includes('로그'));
    expect(logToggleBtn).toBeDefined();
    await logToggleBtn!.trigger('click');
    await flushPromises();

    expect(logStore.drawerOpen).toBe(true);
    expect(logStore.unreadAlertCount).toBe(0);

    // Drawer filter buttons use aria-pressed (Review Low-1).
    const drawerDialog = document.body.querySelector('[role="dialog"]');
    expect(drawerDialog).not.toBeNull();

    const filterButtons = Array.from(drawerDialog!.querySelectorAll('button[aria-pressed]')) as HTMLButtonElement[];
    const errorFilterBtn = filterButtons.find((b) => b.textContent?.trim().toLowerCase() === 'error');
    const backendFilterBtn = filterButtons.find((b) => b.textContent?.trim().toLowerCase() === 'backend');
    expect(errorFilterBtn).toBeDefined();
    expect(backendFilterBtn).toBeDefined();

    errorFilterBtn!.click();
    backendFilterBtn!.click();
    await flushPromises();

    expect(errorFilterBtn!.getAttribute('aria-pressed')).toBe('true');
    expect(backendFilterBtn!.getAttribute('aria-pressed')).toBe('true');
    expect(drawerDialog!.textContent).toContain('Backend failure event');
    expect(drawerDialog!.textContent).not.toContain('SSE warning event');

    // Clear logs button empties logs.
    const clearBtn = Array.from(drawerDialog!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('초기화'),
    );
    expect(clearBtn).toBeDefined();
    clearBtn!.click();
    await flushPromises();
    expect(logStore.logs).toHaveLength(0);

    // Escape key closes EventLogDrawer.
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await flushPromises();
    expect(logStore.drawerOpen).toBe(false);
  });
});
