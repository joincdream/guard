import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiClient, ApiErrorShape, EventStreamClient, EventStreamHandlers } from '../contract/api';
import type {
  FileContentResponse,
  Message,
  OverviewResponse,
  SessionPolicyResponse,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
  WorkspacePoliciesResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from './registry';
import { useEventSync } from './useEventSync';
import { useFileStore } from './useFileStore';
import { usePolicyStore } from './usePolicyStore';
import { useSessionStore } from './useSessionStore';
import { useThreadStore } from './useThreadStore';

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-1',
    root_id: 'root-1',
    board_path: '.guard/board/root-1.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-1' },
    to: { mode: 'dev', session_id: 'dev-1' },
    summary: 'Implement frontend',
    status: 'pending_approval',
    created_at: '2026-12-02T10:00:00Z',
    updated_at: '2026-12-02T10:00:00Z',
    ...overrides,
  };
}

function makeThreadSummary(overrides: Partial<ThreadSummary> = {}): ThreadSummary {
  return {
    root_id: 'root-1',
    subject: 'Implement frontend',
    thread_status: 'open',
    latest_message_id: 'msg-1',
    latest_type: 'task',
    latest_status: 'pending_approval',
    latest_from: { mode: 'plan', session_id: 'plan-1' },
    latest_to: { mode: 'dev', session_id: 'dev-1' },
    has_pending_approval: true,
    has_waiting_response: false,
    message_count: 1,
    updated_at: '2026-12-02T10:00:00Z',
    ...overrides,
  };
}

function makeThreadDetail(overrides: Partial<ThreadDetailResponse> = {}): ThreadDetailResponse {
  return {
    root_id: 'root-1',
    subject: 'Implement frontend',
    thread_status: 'open',
    board_path: '.guard/board/root-1.md',
    board_markdown: '# Board',
    git_diff_stat: { available: true, summary: '1 file changed', files: ['a.ts'] },
    sender_violations: { 'plan-1': 0 },
    messages: [makeMessage()],
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-1',
    mode: 'DEV',
    state: 'BLOCKED',
    pid: 1234,
    workspace: '/ws',
    violation_count: 2,
    created_at: '2026-12-02T09:00:00Z',
    updated_at: '2026-12-02T10:00:00Z',
    events: [],
    ...overrides,
  };
}

function makeApiError(status: number, code: ApiErrorShape['code'], message: string): Error & ApiErrorShape {
  return Object.assign(new Error(message), { status, code, message });
}

interface MockDeps {
  api: ApiClient;
  events: EventStreamClient;
  getCapturedHandlers: () => EventStreamHandlers | null;
  disconnectSpy: ReturnType<typeof vi.fn<() => void>>;
}

function createMockDeps(): MockDeps {
  const overview: OverviewResponse = {
    workspace_root: '/ws',
    active_sessions: 1,
    blocked_sessions: 1,
    pending_approval_count: 1,
    active_threads_count: 1,
    closed_threads_count: 0,
    status_counts: { pending_approval: 1 },
  };
  const policy: SessionPolicyResponse = {
    session_id: 'dev-1',
    mode: 'DEV',
    policy_source: 'guard-policy.yaml',
    allowed_write_paths: ['web/src/**'],
    rules: [{ name: 'deny-contract', mode: 'DEV', type: 'write_deny', patterns: ['web/src/contract/**'] }],
  };
  const workspacePolicies: WorkspacePoliciesResponse = {
    workspace_root: '/ws',
    policy_source: 'guard-policy.yaml',
    rules: [
      { name: 'deny-contract', mode: 'DEV', type: 'write', patterns: ['web/src/contract/**'] },
      { name: 'plan-no-prod', mode: 'PLAN', type: 'write', patterns: ['internal/**'] },
    ],
  };
  const fileResp: FileContentResponse = {
    path: 'doc/a.md',
    size_bytes: 6,
    content_type: 'text/markdown',
    content: '# Doc\n',
  };

  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue(overview),
    listThreads: vi.fn().mockResolvedValue({ threads: [makeThreadSummary()] }),
    getThread: vi.fn().mockResolvedValue(makeThreadDetail()),
    sendMessage: vi.fn().mockResolvedValue(makeMessage({ id: 'msg-new', root_id: 'msg-new' })),
    approveMessage: vi.fn().mockResolvedValue({ message: makeMessage({ status: 'sent' }), scope_locked: true, buffered: false }),
    rejectMessage: vi.fn().mockResolvedValue({
      message: makeMessage({ status: 'rejected', reject_reason: 'bad' }),
      session_id: 'plan-1',
      pushed: true,
    }),
    listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
    saveApprovePreset: vi.fn().mockResolvedValue({
      id: 'preset-1',
      from_mode: 'plan',
      to_mode: 'dev',
      comment: 'saved',
      updated_at: '2026-12-11T00:00:00Z',
    }),
    deleteApprovePreset: vi.fn().mockResolvedValue({ deleted_id: 'preset-1' }),
    closeThread: vi.fn().mockResolvedValue({ root_id: 'root-1', status: 'closed', closed_by: 'human', updated_at: '2026-12-05T00:00:00Z' }),
    reopenThread: vi.fn().mockResolvedValue({ root_id: 'root-1', status: 'open', updated_at: '2026-12-05T00:01:00Z' }),
    deleteThread: vi.fn().mockResolvedValue({ deleted_id: 'root-1', root_id: 'root-1' }),
    deleteMessage: vi.fn().mockResolvedValue({ deleted_id: 'msg-1', root_id: 'root-1' }),
    listSessions: vi.fn().mockResolvedValue({ sessions: [makeSession()] }),
    getSessionPolicy: vi.fn().mockResolvedValue(policy),
    getPolicies: vi.fn().mockResolvedValue(workspacePolicies),
    getTrustPolicy: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard',
      strict_hitl: false,
      has_override: false,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      available_modes: ['plan', 'dev', 'test', 'review'],
    }),
    updateTrustPolicy: vi.fn(),
    resetTrustPolicyOverride: vi.fn(),
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-1', violation_count: 0 }),
    updateSessionMode: vi.fn(),
    updateSessionScope: vi.fn(),
    pauseSession: vi.fn(),
    resumeSession: vi.fn(),
    readFile: vi.fn().mockResolvedValue(fileResp),
    listVaults: vi.fn().mockResolvedValue({ default_vault_id: '', vaults: [] }),
    getVault: vi.fn(),
    registerVault: vi.fn(),
    updateVault: vi.fn(),
    unregisterVault: vi.fn(),
  };

  let captured: EventStreamHandlers | null = null;
  const disconnectSpy = vi.fn<() => void>();
  const events: EventStreamClient = {
    connect: vi.fn((handlers: EventStreamHandlers) => {
      captured = handlers;
      return disconnectSpy;
    }),
  };

  return { api, events, getCapturedHandlers: () => captured, disconnectSpy };
}

describe('Pinia Stores (Blackbox)', () => {
  let deps: MockDeps;

  beforeEach(() => {
    setActivePinia(createPinia());
    deps = createMockDeps();
    setStoreDependencies({ api: deps.api, events: deps.events });
  });

  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
  });

  it('TC-FE-STR-01: useThreadStore fetches overview/threads, combines box and bidirectional modeFilter, and manages selection', async () => {
    const store = useThreadStore();

    await store.fetchOverview();
    expect(store.overview?.workspace_root).toBe('/ws');

    await store.fetchThreads();
    expect(store.threads).toHaveLength(1);

    vi.mocked(deps.api.listThreads).mockClear();
    await store.setBoxFilter('pending_approval');
    expect(store.boxFilter).toBe('pending_approval');
    expect(store.modeFilter).toBe('');
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
    expect(deps.api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'pending_approval' }),
    );
    expect(vi.mocked(deps.api.listThreads).mock.calls[0]?.[0]?.mode).toBeUndefined();

    // AG-6: setModeFilter preserves current boxFilter ('pending_approval')
    vi.mocked(deps.api.listThreads).mockClear();
    await store.setModeFilter('dev');
    expect(store.boxFilter).toBe('pending_approval');
    expect(store.modeFilter).toBe('dev');
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
    expect(deps.api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'pending_approval', mode: 'dev' }),
    );

    vi.mocked(deps.api.listThreads).mockClear();
    await store.setBoxFilter('closed');
    expect(store.boxFilter).toBe('closed');
    expect(store.modeFilter).toBe('');
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
    expect(deps.api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'closed' }),
    );
    expect(vi.mocked(deps.api.listThreads).mock.calls[0]?.[0]?.mode).toBeUndefined();

    await store.selectThread('root-1');
    expect(store.selectedRootId).toBe('root-1');
    expect(store.selectedThread?.root_id).toBe('root-1');

    store.clearSelection();
    expect(store.selectedRootId).toBeNull();
    expect(store.selectedThread).toBeNull();
  });

  it('TC-FE-STR-01b: useThreadStore handles consecutive mode filter switches and empty reset', async () => {
    const store = useThreadStore();

    vi.mocked(deps.api.listThreads).mockClear();
    await store.setModeFilter('dev');
    expect(store.boxFilter).toBe('open');
    expect(store.modeFilter).toBe('dev');
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
    expect(deps.api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'open', mode: 'dev' }),
    );

    vi.mocked(deps.api.listThreads).mockClear();
    await store.setModeFilter('review');
    expect(store.boxFilter).toBe('open');
    expect(store.modeFilter).toBe('review');
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
    expect(deps.api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'open', mode: 'review' }),
    );

    vi.mocked(deps.api.listThreads).mockClear();
    await store.setModeFilter('');
    expect(store.boxFilter).toBe('open');
    expect(store.modeFilter).toBe('');
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
    const resetArg = vi.mocked(deps.api.listThreads).mock.calls[0]?.[0];
    expect(resetArg?.box).toBe('open');
    expect(resetArg?.mode).toBeUndefined();
  });

  it('TC-FE-STR-01c: useThreadStore records error and resets loading when filter fetch fails', async () => {
    const store = useThreadStore();
    await store.setBoxFilter('pending_approval');

    vi.mocked(deps.api.listThreads).mockRejectedValueOnce(
      makeApiError(500, 'INTERNAL_ERROR', 'server unavailable'),
    );
    await expect(store.setModeFilter('dev')).resolves.toBeUndefined();

    expect(store.boxFilter).toBe('pending_approval');
    expect(store.modeFilter).toBe('dev');
    expect(store.loading).toBe(false);
    expect(store.error).toContain('server unavailable');

    vi.mocked(deps.api.listThreads).mockClear();
    await store.setBoxFilter('pending_approval');
    expect(store.boxFilter).toBe('pending_approval');
    expect(store.modeFilter).toBe('');
    expect(store.loading).toBe(false);
    expect(store.error).toBeNull();
    expect(deps.api.listThreads).toHaveBeenCalledTimes(1);
  });

  it('TC-FE-STR-01d: selectThread records error on API failure and selectSession does not call getSessionPolicy', async () => {
    const threadStore = useThreadStore();
    vi.mocked(deps.api.getThread).mockRejectedValueOnce(
      makeApiError(500, 'INTERNAL_ERROR', 'thread load failed'),
    );
    await expect(threadStore.selectThread('root-1')).resolves.toBeUndefined();
    expect(threadStore.selectedRootId).toBe('root-1');
    expect(threadStore.loading).toBe(false);
    expect(threadStore.error).toContain('thread load failed');

    const sessionStore = useSessionStore();
    await expect(sessionStore.selectSession('dev-1')).resolves.toBeUndefined();
    expect(sessionStore.selectedSessionId).toBe('dev-1');
    expect(sessionStore.loading).toBe(false);
    expect(sessionStore.error).toBeNull();
    expect(deps.api.getSessionPolicy).not.toHaveBeenCalled();
  });

  it('TC-FE-STR-02: useThreadStore executes v3 message and thread actions and clears actionPendingId', async () => {
    const store = useThreadStore();
    await store.selectThread('root-1');

    await store.sendMessage({ type: 'task', from: { mode: 'plan' }, to: { mode: 'dev' }, summary: 'new' });
    expect(deps.api.sendMessage).toHaveBeenCalledTimes(1);
    expect(store.actionPendingId).toBeNull();

    await store.approveMessage('msg-1');
    expect(deps.api.approveMessage).toHaveBeenCalledWith('msg-1', undefined);
    expect(store.actionPendingId).toBeNull();

    vi.mocked(deps.api.getThread).mockClear();
    const rejRes = await store.rejectMessage('msg-1', { reason: 'bad' });
    expect(deps.api.rejectMessage).toHaveBeenCalledWith('msg-1', { reason: 'bad' });
    expect(rejRes).toMatchObject({
      message: { id: 'msg-1', root_id: 'root-1', status: 'rejected', reject_reason: 'bad' },
      session_id: 'plan-1',
      pushed: true,
    });
    expect(deps.api.getThread).toHaveBeenCalledWith('root-1');
    expect(store.actionPendingId).toBeNull();

    await store.closeThread('root-1');
    expect(deps.api.closeThread).toHaveBeenCalledWith('root-1');
    expect(store.actionPendingId).toBeNull();

    await store.reopenThread('root-1');
    expect(deps.api.reopenThread).toHaveBeenCalledWith('root-1');
    expect(store.actionPendingId).toBeNull();

    await store.deleteThread('root-1');
    expect(deps.api.deleteThread).toHaveBeenCalledWith('root-1');
    expect(store.selectedRootId).toBeNull();
    expect(store.selectedThread).toBeNull();
    expect(store.actionPendingId).toBeNull();
  });

  it('TC-FE-STR-02b: useThreadStore deleteMessage handles normal delete, last-message 404 without error, and API failure', async () => {
    const store = useThreadStore();
    await store.selectThread('root-1');
    vi.mocked(deps.api.getOverview).mockClear();
    vi.mocked(deps.api.listThreads).mockClear();
    vi.mocked(deps.api.getThread).mockClear();

    await store.deleteMessage('msg-1');
    expect(deps.api.deleteMessage).toHaveBeenCalledWith('msg-1');
    expect(store.actionPendingId).toBeNull();
    expect(deps.api.getOverview).toHaveBeenCalled();
    expect(deps.api.listThreads).toHaveBeenCalled();
    expect(deps.api.getThread).toHaveBeenCalledWith('root-1');

    // FE-ST-04: 마지막 메시지 삭제 후 getThread 404 -> 선택 해제 & store.error === null (에러 배너 미노출)
    vi.mocked(deps.api.getThread).mockRejectedValueOnce(makeApiError(404, 'NOT_FOUND', 'thread deleted'));
    await store.deleteMessage('msg-last');
    expect(store.selectedRootId).toBeNull();
    expect(store.selectedThread).toBeNull();
    expect(store.error).toBeNull();
    expect(store.actionPendingId).toBeNull();

    // FE-ST-05: API reject 시 error 설정 및 actionPendingId 복구
    vi.mocked(deps.api.deleteMessage).mockRejectedValueOnce(
      makeApiError(500, 'INTERNAL_ERROR', 'delete failed'),
    );
    await expect(store.deleteMessage('msg-err')).rejects.toThrow();
    expect(store.error).toContain('delete failed');
    expect(store.actionPendingId).toBeNull();
  });

  it('TC-FE-STR-03: useThreadStore resyncs thread & mailbox on 409 INVALID_TRANSITION', async () => {
    const store = useThreadStore();
    await store.selectThread('root-1');
    vi.mocked(deps.api.getThread).mockClear();
    vi.mocked(deps.api.listThreads).mockClear();

    vi.mocked(deps.api.approveMessage).mockRejectedValueOnce(
      makeApiError(409, 'INVALID_TRANSITION', 'already approved'),
    );

    await expect(store.approveMessage('msg-1')).rejects.toThrow();
    expect(store.error).toBeTruthy();
    expect(store.actionPendingId).toBeNull();
    expect(deps.api.getThread).toHaveBeenCalledWith('root-1');
    expect(deps.api.listThreads).toHaveBeenCalled();
  });

  it('TC-FE-STR-04: useSessionStore fetches sessions, selects without /policy fetch, and resets violations', async () => {
    const store = useSessionStore();

    await store.fetchSessions();
    expect(store.sessions).toHaveLength(1);

    await store.selectSession('dev-1');
    expect(store.selectedSessionId).toBe('dev-1');
    expect(deps.api.getSessionPolicy).not.toHaveBeenCalled();

    const res = await store.resetViolations('dev-1');
    expect(res.violation_count).toBe(0);
    expect(deps.api.resetViolations).toHaveBeenCalledWith('dev-1');
    expect(vi.mocked(deps.api.listSessions).mock.calls.length).toBeGreaterThanOrEqual(2);

    store.clearSelection();
    expect(store.selectedSessionId).toBeNull();
  });

  it('TC-FE-STR-AG6: usePolicyStore fetches workspace policies and records API errors', async () => {
    const store = usePolicyStore();
    expect(store.policies).toBeNull();

    await store.fetchPolicies();
    expect(deps.api.getPolicies).toHaveBeenCalledTimes(1);
    expect(store.policies?.workspace_root).toBe('/ws');
    expect(store.policies?.rules).toHaveLength(2);
    expect(store.loading).toBe(false);
    expect(store.error).toBeNull();

    vi.mocked(deps.api.getPolicies).mockRejectedValueOnce(
      makeApiError(500, 'INTERNAL_ERROR', 'policy catalog unavailable'),
    );
    await store.fetchPolicies();
    expect(store.loading).toBe(false);
    expect(store.error).toContain('policy catalog unavailable');
  });

  it('TC-FE-STR-05: useFileStore handles openFile success, error, and close', async () => {
    const store = useFileStore();

    await store.openFile('doc/a.md');
    expect(store.isOpen).toBe(true);
    expect(store.currentPath).toBe('doc/a.md');
    expect(store.file?.content).toBe('# Doc\n');
    expect(store.error).toBeNull();

    store.close();
    expect(store.isOpen).toBe(false);
    expect(store.file).toBeNull();

    vi.mocked(deps.api.readFile).mockRejectedValueOnce(
      makeApiError(403, 'PATH_OUTSIDE_WORKSPACE', 'outside root'),
    );
    await store.openFile('../secret');
    expect(store.isOpen).toBe(true);
    expect(store.error).toBeTruthy();
  });

  it('TC-FE-STR-06: useEventSync syncs stores on all 4 SSE events and safely invokes Notification API', async () => {
    const threadStore = useThreadStore();
    const sessionStore = useSessionStore();
    const sync = useEventSync();

    await threadStore.selectThread('root-1');
    await sessionStore.selectSession('dev-1');
    vi.mocked(deps.api.getOverview).mockClear();
    vi.mocked(deps.api.listThreads).mockClear();
    vi.mocked(deps.api.getThread).mockClear();
    vi.mocked(deps.api.listSessions).mockClear();

    sync.start();
    const handlers = deps.getCapturedHandlers();
    expect(handlers).not.toBeNull();

    // 1. snapshot
    handlers?.onStateChange?.('connected');
    handlers?.onSnapshot?.({ pending_approval_count: 2, active_sessions: 1, timestamp: '2026-12-02T10:00:00Z' });
    expect(sync.connectionState).toBe('connected');

    // 2. handoffs_updated with unrelated root -> should not refetch selectedThread
    handlers?.onHandoffsUpdated?.({ pending_approval_count: 2, updated_root_ids: ['other-root'], timestamp: '2026-12-02T10:01:00Z' });
    await Promise.resolve();
    expect(deps.api.getOverview).toHaveBeenCalled();
    expect(deps.api.listThreads).toHaveBeenCalled();
    expect(deps.api.getThread).not.toHaveBeenCalled();

    // 3. handoffs_updated with selected root -> must refetch selectedThread
    handlers?.onHandoffsUpdated?.({ pending_approval_count: 1, updated_root_ids: ['root-1'], timestamp: '2026-12-02T10:02:00Z' });
    await Promise.resolve();
    expect(deps.api.getThread).toHaveBeenCalledWith('root-1');

    // 4. sessions_updated -> refreshes sessions & overview without calling /policy
    handlers?.onSessionsUpdated?.({ active_sessions: 1, blocked_session_ids: ['dev-1'], timestamp: '2026-12-02T10:03:00Z' });
    await Promise.resolve();
    expect(deps.api.listSessions).toHaveBeenCalled();
    expect(deps.api.getSessionPolicy).not.toHaveBeenCalled();

    // 5. approval_required with Notification granted
    const notifSpy = vi.fn();
    class FakeNotification {
      static permission: NotificationPermission = 'granted';
      constructor(title: string, options?: NotificationOptions) {
        notifSpy(title, options);
      }
    }
    vi.stubGlobal('Notification', FakeNotification);

    handlers?.onApprovalRequired?.({
      message_id: 'm-99',
      root_id: 'root-99',
      from: 'dev',
      to: 'test',
      type: 'verify',
      summary: 'Ready for QA',
      timestamp: '2026-12-02T10:04:00Z',
    });
    await Promise.resolve();
    expect(notifSpy).toHaveBeenCalledTimes(1);

    // 6. approval_required when Notification is undefined -> must not throw
    vi.stubGlobal('Notification', undefined);
    expect(() =>
      handlers?.onApprovalRequired?.({
        message_id: 'm-100',
        root_id: 'root-100',
        from: 'dev',
        to: 'test',
        type: 'verify',
        summary: 'No Notification API',
        timestamp: '2026-12-02T10:05:00Z',
      }),
    ).not.toThrow();

    sync.stop();
    expect(deps.disconnectSpy).toHaveBeenCalledTimes(1);
    vi.unstubAllGlobals();
  });

  it('TC-FE-STR-AG14v2: saveApprovePreset immediately demotes same-scope auto_apply siblings locally without affecting other scopes', async () => {
    const store = useThreadStore();
    vi.mocked(deps.api.listApprovePresets).mockResolvedValueOnce({
      presets: [
        {
          id: 'p-1',
          from_mode: 'PLAN',
          to_mode: 'DEV',
          comment: '기존 기본',
          auto_apply: true,
          updated_at: '2026-12-16T01:00:00Z',
        },
        {
          id: 'p-2',
          from_mode: 'plan',
          to_mode: 'dev',
          comment: '후보 프리셋',
          auto_apply: false,
          updated_at: '2026-12-16T02:00:00Z',
        },
        {
          id: 'p-other',
          from_mode: 'dev',
          to_mode: 'test',
          comment: '타 경로 기본',
          auto_apply: true,
          updated_at: '2026-12-16T02:00:00Z',
        },
      ],
    });
    await store.fetchApprovePresets();
    expect(store.approvePresets).toHaveLength(3);

    // 1. Promote p-2 to auto_apply=true -> p-1 (even uppercase 'PLAN'->'DEV') must immediately become false; p-other stays true
    vi.mocked(deps.api.saveApprovePreset).mockResolvedValueOnce({
      id: 'p-2',
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '후보 프리셋',
      auto_apply: true,
      updated_at: '2026-12-16T03:00:00Z',
    });
    await store.saveApprovePreset({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '후보 프리셋',
      auto_apply: true,
    });

    const p1AfterPromote = store.approvePresets.find((p) => p.id === 'p-1');
    const p2AfterPromote = store.approvePresets.find((p) => p.id === 'p-2');
    const pOtherAfterPromote = store.approvePresets.find((p) => p.id === 'p-other');
    expect(p1AfterPromote?.auto_apply).toBe(false);
    expect(p2AfterPromote?.auto_apply).toBe(true);
    expect(pOtherAfterPromote?.auto_apply).toBe(true);

    // 2. Insert a brand-new preset p-new in same scope with auto_apply=true -> demotes p-2, keeps p-other
    vi.mocked(deps.api.saveApprovePreset).mockResolvedValueOnce({
      id: 'p-new',
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '신규 기본',
      auto_apply: true,
      updated_at: '2026-12-16T04:00:00Z',
    });
    await store.saveApprovePreset({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '신규 기본',
      auto_apply: true,
    });
    expect(store.approvePresets.filter((p) => p.from_mode.toLowerCase() === 'plan' && p.to_mode.toLowerCase() === 'dev' && p.auto_apply)).toHaveLength(1);
    expect(store.approvePresets.find((p) => p.id === 'p-new')?.auto_apply).toBe(true);
    expect(store.approvePresets.find((p) => p.id === 'p-2')?.auto_apply).toBe(false);
    expect(store.approvePresets.find((p) => p.id === 'p-other')?.auto_apply).toBe(true);

    // 3. Demote p-new (auto_apply=false) -> no other same-scope preset becomes true
    vi.mocked(deps.api.saveApprovePreset).mockResolvedValueOnce({
      id: 'p-new',
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '신규 기본',
      auto_apply: false,
      updated_at: '2026-12-16T05:00:00Z',
    });
    await store.saveApprovePreset({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '신규 기본',
      auto_apply: false,
    });
    expect(store.approvePresets.filter((p) => p.from_mode.toLowerCase() === 'plan' && p.to_mode.toLowerCase() === 'dev' && p.auto_apply)).toHaveLength(0);
    expect(store.approvePresets.find((p) => p.id === 'p-other')?.auto_apply).toBe(true);

    // 4. Wildcard/empty mode normalization: existing {from_mode:'', to_mode:''} must be demoted when saving {'*','*'}
    vi.mocked(deps.api.listApprovePresets).mockResolvedValueOnce({
      presets: [
        {
          id: 'p-empty-global',
          from_mode: '',
          to_mode: '',
          comment: '구 전역 기본',
          auto_apply: true,
          updated_at: '2026-12-16T01:00:00Z',
        },
      ],
    });
    await store.fetchApprovePresets();
    vi.mocked(deps.api.saveApprovePreset).mockResolvedValueOnce({
      id: 'p-star-global',
      from_mode: '*',
      to_mode: '*',
      comment: '신 전역 기본',
      auto_apply: true,
      updated_at: '2026-12-16T06:00:00Z',
    });
    await store.saveApprovePreset({ from_mode: '*', to_mode: '*', comment: '신 전역 기본', auto_apply: true });
    expect(store.approvePresets.find((p) => p.id === 'p-empty-global')?.auto_apply).toBe(false);
    expect(store.approvePresets.find((p) => p.id === 'p-star-global')?.auto_apply).toBe(true);

    // 5. API rejection must not corrupt existing approvePresets
    const snapshotBeforeErr = store.approvePresets.map((p) => ({ ...p }));
    vi.mocked(deps.api.saveApprovePreset).mockRejectedValueOnce(
      makeApiError(500, 'INTERNAL_ERROR', 'save failed'),
    );
    await expect(
      store.saveApprovePreset({ from_mode: 'plan', to_mode: 'dev', comment: 'fail', auto_apply: true }),
    ).rejects.toThrow();
    expect(store.approvePresets).toEqual(snapshotBeforeErr);
  });
});
