import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  OverviewResponse,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
  WorkspacePoliciesResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import PolicyCatalogPane from './policy/PolicyCatalogPane.vue';
import SessionListPane from './session/SessionListPane.vue';

function createAg6Api(options: {
  sessions?: SessionView[];
  policies?: WorkspacePoliciesResponse;
  overview?: Partial<OverviewResponse>;
  threads?: ThreadSummary[];
  threadDetail?: ThreadDetailResponse;
} = {}): { api: ApiClient; events: EventStreamClient } {
  const sessions = options.sessions ?? [];
  const policies: WorkspacePoliciesResponse = options.policies ?? {
    workspace_root: '/workspace/guard-ag6',
    policy_source: 'guard-policy.yaml',
    rules: [
      {
        name: 'dev-deny-tests',
        mode: 'DEV',
        type: 'write',
        patterns: ['**/*_test.go'],
        message: 'DEV cannot edit tests',
      },
      {
        name: 'custom-qa-rule',
        mode: 'SEC',
        type: 'read',
        patterns: ['secrets/**'],
        message: 'SEC mode rule',
      },
    ],
  };

  const overview: OverviewResponse = {
    workspace_root: '/workspace/guard-ag6',
    active_sessions: sessions.length,
    blocked_sessions: 0,
    pending_approval_count: 2,
    active_threads_count: 1,
    closed_threads_count: 0,
    status_counts: { pending_approval: 2 },
    ...options.overview,
  };

  const defaultThreadDetail: ThreadDetailResponse = options.threadDetail ?? {
    root_id: 'root-ag6',
    subject: 'AG-6 Cross Jump Thread',
    thread_status: 'open',
    board_path: '.guard/board/root-ag6.md',
    board_markdown: '# Board',
    git_diff_stat: { available: false },
    sender_violations: { 'dev-01': 1, 'plan-01': 0 },
    messages: [],
  };

  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue(overview),
    listThreads: vi.fn().mockResolvedValue({
      threads: options.threads ?? [
        {
          root_id: 'root-ag6',
          subject: 'AG-6 Cross Jump Thread',
          thread_status: 'open',
          latest_message_id: 'msg-ag6',
          latest_type: 'task',
          latest_status: 'pending_approval',
          latest_from: { mode: 'plan', session_id: 'plan-01' },
          latest_to: { mode: 'dev', session_id: 'dev-01' },
          has_pending_approval: true,
          has_waiting_response: false,
          message_count: 1,
          updated_at: '2026-12-10T10:00:00Z',
        },
      ],
    }),
    getThread: vi.fn().mockResolvedValue(defaultThreadDetail),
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
    getSessionPolicy: vi.fn(),
    getPolicies: vi.fn().mockResolvedValue(policies),
    getTrustPolicy: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag6',
      strict_hitl: false,
      has_override: false,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      available_modes: ['plan', 'dev', 'test', 'review'],
    }),
    updateTrustPolicy: vi.fn(),
    resetTrustPolicyOverride: vi.fn(),
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-01', violation_count: 0 }),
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

describe('AG-6 3-Axis IA, Cross-Axis Jumps & New Panes', () => {
  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
  });

  it('SessionListPane renders empty guard run guide when 0 sessions and emits selectSession on card click', async () => {
    const emptyWrapper = mount(SessionListPane, {
      props: { sessions: [], loading: false },
    });
    expect(emptyWrapper.text()).toContain('guard run');
    emptyWrapper.unmount();

    const sess: SessionView = {
      id: 'dev-99',
      mode: 'DEV',
      state: 'ACTIVE',
      activity_state: 'working',
      current_tool: 'edit_file',
      active_task_summary: 'Implement AG-6',
      pid: 9999,
      workspace: '/ws',
      violation_count: 1,
      created_at: '2026-12-10T09:00:00Z',
      updated_at: '2026-12-10T10:00:00Z',
      events: [],
    };
    const listWrapper = mount(SessionListPane, {
      props: { sessions: [sess], loading: false },
    });
    expect(listWrapper.text()).toContain('dev-99');
    expect(listWrapper.text()).toContain('Implement AG-6');
    expect(listWrapper.text()).toContain('DENY 1');
    const cardBtn = listWrapper.findAll('[role="button"]').find((b) => b.text().includes('dev-99'));
    expect(cardBtn).toBeDefined();
    await cardBtn?.trigger('click');
    expect(listWrapper.emitted('selectSession')).toEqual([['dev-99']]);
    listWrapper.unmount();
  });

  it('PolicyCatalogPane merges custom modes, highlights matching rule, and shows built-in rule notice banner', async () => {
    const policies: WorkspacePoliciesResponse = {
      workspace_root: '/ws',
      policy_source: 'guard-policy.yaml',
      rules: [
        { name: 'dev-deny-tests', mode: 'DEV', type: 'write', patterns: ['**/*_test.go'] },
        { name: 'sec-rule', mode: 'SEC', type: 'read', patterns: ['secrets/**'] },
      ],
    };

    // 1. Defined rule highlighted + custom mode tab 'SEC' merged
    const w1 = mount(PolicyCatalogPane, {
      props: {
        policies,
        activeMode: 'dev',
        highlightRuleName: 'dev-deny-tests',
        loading: false,
        error: null,
      },
    });
    expect(w1.text()).toContain('dev-deny-tests');
    const secTab = w1.findAll('button').find((b) => b.text().trim().startsWith('SEC'));
    expect(secTab).toBeDefined();
    await secTab?.trigger('click');
    expect(w1.emitted('selectMode')).toEqual([['sec']]);
    w1.unmount();

    // 2. Built-in rule not in guard-policy.yaml -> renders notice banner
    const w2 = mount(PolicyCatalogPane, {
      props: {
        policies,
        activeMode: 'dev',
        highlightRuleName: 'ruleHandoffSelfApproveBlock',
        loading: false,
        error: null,
      },
    });
    expect(w2.text()).toContain('ruleHandoffSelfApproveBlock');
    expect(w2.text()).toMatch(/내장|정의되지/);
    w2.unmount();
  });

  it('Topbar omits DENY 세션 button (AG-8) while keeping 승인 대기 quick jump', async () => {
    const sessions: SessionView[] = [
      {
        id: 'dev-01',
        mode: 'DEV',
        state: 'ACTIVE',
        activity_state: 'idle',
        pid: 1001,
        workspace: '/workspace/guard-ag6',
        violation_count: 1,
        created_at: '2026-12-10T09:00:00Z',
        updated_at: '2026-12-10T10:00:00Z',
        events: [],
      },
    ];
    const { api, events } = createAg6Api({ sessions, overview: { blocked_sessions: 1, pending_approval_count: 2 } });
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const header = wrapper.find('header');
    const denyBtn = header.findAll('button').find((b) => /DENY 세션/.test(b.text()));
    // AG-19 Calm Header: quick jump pill renamed from "승인 대기: 2" to "개입 2"
    const pendingBtn = header.findAll('button').find((b) => /개입.*2/.test(b.text()));
    expect(denyBtn).toBeUndefined();
    expect(header.text()).not.toContain('DENY 세션');
    expect(pendingBtn).toBeDefined();

    // Click 개입 2 -> jumps to ThreadListPane (box=pending_approval)
    vi.mocked(api.listThreads).mockClear();
    await pendingBtn?.trigger('click');
    await flushPromises();
    expect(api.listThreads).toHaveBeenLastCalledWith(expect.objectContaining({ box: 'pending_approval' }));

    wrapper.unmount();
  });

  it('supports cross-axis jumps: ThreadDetail DENY sender -> SessionDetail -> Active thread & DENY rule -> PolicyCatalog (ALLOW has no rule jump)', async () => {
    const sessions: SessionView[] = [
      {
        id: 'dev-01',
        mode: 'DEV',
        state: 'ACTIVE',
        activity_state: 'working',
        current_tool: 'edit_file',
        active_handoff_id: 'msg-ag6',
        active_root_id: 'root-ag6',
        pid: 1001,
        workspace: '/workspace/guard-ag6',
        allowed_write_paths: ['web/src/**'],
        violation_count: 1,
        created_at: '2026-12-10T09:00:00Z',
        updated_at: '2026-12-10T10:00:00Z',
        events: [
          {
            timestamp: '2026-12-10T10:01:00Z',
            decision: 'deny',
            tool: 'edit_file',
            target: 'internal/foo_test.go',
            rule_name: 'dev-deny-tests',
            reason: 'DEV cannot edit tests',
          },
          {
            timestamp: '2026-12-10T10:02:00Z',
            decision: 'allow',
            tool: 'read_file',
            target: 'doc/spec.md',
            rule_name: 'allow-doc-read',
          },
        ],
      },
    ];
    const { api, events } = createAg6Api({
      sessions,
      threadDetail: {
        root_id: 'root-ag6',
        subject: 'AG-6 Cross Jump Thread',
        thread_status: 'open',
        board_path: '.guard/board/root-ag6.md',
        board_markdown: '# Board',
        git_diff_stat: { available: false },
        sender_violations: { 'dev-01': 1, 'plan-01': 0 },
        messages: [
          {
            id: 'msg-ag6',
            root_id: 'root-ag6',
            board_path: '.guard/board/root-ag6.md',
            type: 'verify',
            from: { mode: 'dev', session_id: 'dev-01' },
            to: { mode: 'test' },
            summary: 'AG-6 cross jump verify',
            status: 'pending_approval',
            created_at: '2026-12-10T10:00:00Z',
            updated_at: '2026-12-10T10:00:00Z',
          },
        ],
      },
    });
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. Open ThreadDetailPane
    const threadRow = wrapper.find('main').findAll('button').find((b) => b.text().includes('AG-6 Cross Jump Thread'));
    await threadRow?.trigger('click');
    await flushPromises();

    // AG-22 DENY demotion: red header DENY badge is removed; DecisionSummaryCard provides muted "정책 차단 1건" audit jump for dev-01
    expect(wrapper.find('main').text()).not.toContain('DENY: 1');
    const senderAuditBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('정책 차단 1건'));
    const zeroDenyBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('plan-01') && b.text().includes('DENY'));
    expect(senderAuditBtn).toBeDefined();
    expect(zeroDenyBtn).toBeUndefined();

    // 2. Click muted sender policy-block audit link -> jumps to SessionDetailPane for dev-01
    await senderAuditBtn?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('web/src/**');

    // ALLOW event rule_name must NOT be a clickable button; DENY event rule_name MUST be clickable
    const denyRuleBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('dev-deny-tests'));
    const allowRuleBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('allow-doc-read'));
    expect(denyRuleBtn).toBeDefined();
    expect(allowRuleBtn).toBeUndefined();

    // 3. Click Active handoff link -> jumps to ThreadDetailPane using active_root_id ('root-ag6')
    vi.mocked(api.getThread).mockClear();
    const activeLinkBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('msg-ag6'));
    expect(activeLinkBtn).toBeDefined();
    await activeLinkBtn?.trigger('click');
    await flushPromises();
    expect(api.getThread).toHaveBeenCalledWith('root-ag6');

    // 4. Jump back to SessionDetailPane and click DENY [dev-deny-tests] -> jumps to PolicyCatalogPane
    await wrapper
      .find('aside')
      .findAll('button')
      .find((b) => (b.attributes('title') ?? '').includes('dev-01'))
      ?.trigger('click');
    await flushPromises();
    const denyRuleBtn2 = wrapper.find('main').findAll('button').find((b) => b.text().includes('dev-deny-tests'));
    await denyRuleBtn2?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('guard-policy.yaml');
    expect(wrapper.find('main').text()).toContain('dev-deny-tests');

    wrapper.unmount();
  });

  it('PolicyCatalogPane is accessible via sidebar even when active sessions count is 0', async () => {
    const { api, events } = createAg6Api({ sessions: [] });
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const policyBtn = wrapper.find('aside').findAll('button').find((b) => b.text().includes('가드레일 정책'));
    expect(policyBtn).toBeDefined();
    await policyBtn?.trigger('click');
    await flushPromises();

    expect(api.getPolicies).toHaveBeenCalled();
    expect(wrapper.find('main').text()).toContain('guard-policy.yaml');
    // Stage 2: switch to 접근 규칙 sub-tab to verify workspace rules are accessible with 0 active sessions
    const rulesTab = wrapper.find('main').findAll('button').find((b) => b.text().includes('접근 규칙'));
    expect(rulesTab).toBeDefined();
    await rulesTab!.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('dev-deny-tests');

    wrapper.unmount();
  });
});
