import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App.vue';
import type { ApiClient, EventStreamClient } from './contract/api';
import type {
  FileContentResponse,
  Message,
  OverviewResponse,
  SessionPolicyResponse,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
} from './contract/schema';
import { resetStoreDependencies, setStoreDependencies } from './stores/registry';

function createUiFixtures() {
  const overview: OverviewResponse = {
    workspace_root: '/workspace/guard-demo',
    active_sessions: 2,
    blocked_sessions: 1,
    pending_approval_count: 1,
    active_threads_count: 2,
    status_counts: { pending_approval: 1, in_progress: 1 },
  };

  const pendingMsg: Message = {
    id: 'hnd-msg-1',
    root_id: 'hnd-root-1',
    board_path: '.guard/board/hnd-root-1.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-01' },
    to: { mode: 'dev', session_id: 'dev-01' },
    summary: 'Frontend Stage 4 Review',
    references: ['doc/spec.md'],
    targets: ['web/src/components/**'],
    status: 'pending_approval',
    created_at: '2026-12-02T10:00:00Z',
    updated_at: '2026-12-02T10:00:00Z',
  };

  const threads: ThreadSummary[] = [
    {
      root_id: 'hnd-root-1',
      subject: 'Frontend Stage 4 Review',
      latest_message_id: 'hnd-msg-1',
      latest_type: 'task',
      latest_status: 'pending_approval',
      latest_from: { mode: 'plan', session_id: 'plan-01' },
      latest_to: { mode: 'dev', session_id: 'dev-01' },
      has_pending_approval: true,
      has_waiting_response: false,
      message_count: 1,
      updated_at: '2026-12-02T10:00:00Z',
    },
  ];

  const threadDetail: ThreadDetailResponse = {
    root_id: 'hnd-root-1',
    subject: 'Frontend Stage 4 Review',
    board_path: '.guard/board/hnd-root-1.md',
    board_markdown: '# Shared Board\nSafe content',
    git_diff_stat: { available: true, summary: '2 files changed', files: ['web/src/App.vue'] },
    sender_violations: { 'plan-01': 0 },
    messages: [pendingMsg],
  };

  const sessions: SessionView[] = [
    {
      id: 'dev-01',
      mode: 'DEV',
      state: 'BLOCKED',
      pid: 4242,
      workspace: '/workspace/guard-demo',
      allowed_write_paths: ['web/src/components/**'],
      violation_count: 3,
      created_at: '2026-12-02T09:00:00Z',
      updated_at: '2026-12-02T10:00:00Z',
      events: [
        {
          timestamp: '2026-12-02T09:59:00Z',
          decision: 'deny',
          tool: 'edit_file',
          target: 'web/src/contract/schema.ts',
          rule_name: 'lock-contract',
          reason: 'read-only contract',
        },
      ],
    },
  ];

  const policy: SessionPolicyResponse = {
    session_id: 'dev-01',
    mode: 'DEV',
    policy_source: 'guard-policy.yaml',
    allowed_write_paths: ['web/src/components/**'],
    rules: [{ name: 'lock-contract', mode: 'DEV', type: 'write_deny', patterns: ['web/src/contract/**'] }],
  };

  const xssFile: FileContentResponse = {
    path: 'doc/spec.md',
    size_bytes: 120,
    content_type: 'text/markdown',
    content: '# Safe Title\n\n<script>window.__xss=1</script><img src="x" onerror="window.__xss=2" />\n[click](javascript:alert(1))',
  };

  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue(overview),
    listThreads: vi.fn().mockResolvedValue({ threads }),
    getThread: vi.fn().mockResolvedValue(threadDetail),
    sendMessage: vi.fn().mockResolvedValue(pendingMsg),
    askMessage: vi.fn().mockResolvedValue({ parent: pendingMsg, child: pendingMsg }),
    replyMessage: vi.fn().mockResolvedValue({ resolved: { ...pendingMsg, status: 'resolved' } }),
    resolveMessage: vi.fn().mockResolvedValue({ resolved: { ...pendingMsg, status: 'resolved' } }),
    approveMessage: vi.fn().mockResolvedValue({
      message: { ...pendingMsg, status: 'delivered' },
      session_id: 'dev-01',
      scope_locked: true,
      buffered: false,
    }),
    rejectMessage: vi.fn().mockResolvedValue({ ...pendingMsg, status: 'rejected', reject_reason: 'needs work' }),
    cancelMessage: vi.fn().mockResolvedValue({ ...pendingMsg, status: 'cancelled' }),
    listSessions: vi.fn().mockResolvedValue({ sessions }),
    getSessionPolicy: vi.fn().mockResolvedValue(policy),
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-01', violation_count: 0 }),
    readFile: vi.fn().mockResolvedValue(xssFile),
  };

  const disconnect = vi.fn<() => void>();
  const events: EventStreamClient = {
    connect: vi.fn(() => disconnect),
  };

  return { api, events, disconnect };
}

function findButtonByText(wrapper: ReturnType<typeof mount>, pattern: RegExp) {
  const buttons = wrapper.findAll('button');
  return buttons.find((btn) => pattern.test(btn.text()));
}

function findListViewHeader(wrapper: ReturnType<typeof mount>, expectedTitle: string) {
  const heading = wrapper.findAll('h2').find((h) => h.text().trim() === expectedTitle);
  const containerText = heading?.element.parentElement?.textContent ?? '';
  return { heading, containerText };
}

describe('App.vue (UI Integration Blackbox)', () => {
  let api: ApiClient;
  let events: EventStreamClient;

  beforeEach(() => {
    const fixtures = createUiFixtures();
    api = fixtures.api;
    events = fixtures.events;
    setStoreDependencies({ api, events });
  });

  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
  });

  it('TC-FE-UI-01 & 02: renders 3-pane shell, initial data, and triggers mailbox filter', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    expect(api.getOverview).toHaveBeenCalled();
    expect(api.listThreads).toHaveBeenCalled();
    expect(api.listSessions).toHaveBeenCalled();
    expect(events.connect).toHaveBeenCalled();

    const text = wrapper.text();
    expect(text).toContain('/workspace/guard-demo');
    expect(text).toContain('Frontend Stage 4 Review');
    expect(text).toContain('dev-01');

    // Click pending approval filter in sidebar
    const pendingFilterBtn = findButtonByText(wrapper, /승인 대기|Pending/i);
    expect(pendingFilterBtn).toBeDefined();
    await pendingFilterBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'pending_approval' }),
    );
    wrapper.unmount();
  });

  it('TC-FE-UI-03 & 04: selects thread, executes one-click approve, and submits reject modal', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Select thread
    const threadBtn = findButtonByText(wrapper, /Frontend Stage 4 Review/);
    expect(threadBtn).toBeDefined();
    await threadBtn?.trigger('click');
    await flushPromises();

    expect(api.getThread).toHaveBeenCalledWith('hnd-root-1');
    expect(wrapper.text()).toContain('web/src/components/**');

    // Approve message (exact match to avoid sidebar "승인 대기" filter button)
    const approveBtn = findButtonByText(wrapper, /^\s*(승인|Approve)\s*$/i);
    expect(approveBtn).toBeDefined();
    await approveBtn?.trigger('click');
    await flushPromises();
    expect(api.approveMessage).toHaveBeenCalledWith('hnd-msg-1');

    // Open Reject modal & submit reason (modal may teleport to document.body)
    const rejectBtn = findButtonByText(wrapper, /^\s*(반려|Reject)\s*$/i);
    expect(rejectBtn).toBeDefined();
    await rejectBtn?.trigger('click');
    await flushPromises();

    const textareaEl = document.body.querySelector('textarea');
    expect(textareaEl).not.toBeNull();
    if (textareaEl) {
      textareaEl.value = 'needs more tests';
      textareaEl.dispatchEvent(new Event('input', { bubbles: true }));
    }
    await flushPromises();

    const bodyButtons = Array.from(document.body.querySelectorAll('button'));
    const modalSubmit = [...bodyButtons].reverse().find((b) => /반려|Reject|확인|전송|Submit/i.test(b.textContent ?? ''));
    expect(modalSubmit).toBeDefined();
    modalSubmit?.click();
    await flushPromises();

    expect(api.rejectMessage).toHaveBeenCalledWith('hnd-msg-1', { reason: 'needs more tests' });
    wrapper.unmount();
  });

  it('TC-FE-UI-05: selects active session, displays policy, and resets violations', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const sessionBtn = findButtonByText(wrapper, /dev-01/);
    expect(sessionBtn).toBeDefined();
    await sessionBtn?.trigger('click');
    await flushPromises();

    expect(api.getSessionPolicy).toHaveBeenCalledWith('dev-01');
    expect(wrapper.text()).toContain('lock-contract');

    const resetBtn = findButtonByText(wrapper, /위반 초기화|Reset/i);
    expect(resetBtn).toBeDefined();
    await resetBtn?.trigger('click');
    await flushPromises();

    expect(api.resetViolations).toHaveBeenCalledWith('dev-01');
    wrapper.unmount();
  });

  it('TC-FE-UI-06: opens FilePreviewDrawer on References click and sanitizes XSS in markdown', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const threadBtn = findButtonByText(wrapper, /Frontend Stage 4 Review/);
    await threadBtn?.trigger('click');
    await flushPromises();

    const refBtn = findButtonByText(wrapper, /doc\/spec\.md/);
    expect(refBtn).toBeDefined();
    await refBtn?.trigger('click');
    await flushPromises();

    expect(api.readFile).toHaveBeenCalledWith('doc/spec.md');
    const combinedText = `${wrapper.text()}\n${document.body.textContent ?? ''}`;
    expect(combinedText).toContain('Safe Title');

    expect(document.body.querySelector('script')).toBeNull();
    expect(document.body.querySelector('[onerror]')).toBeNull();
    expect(document.body.querySelector('a[href^="javascript:"]')).toBeNull();
    wrapper.unmount();
  });

  it('TC-FE-UI-07: renders status-specific message actions without Ask/Reply buttons', async () => {
    const makeMsg = (id: string, status: Message['status'], parentId?: string): Message => ({
      id,
      root_id: 'hnd-root-1',
      parent_id: parentId,
      board_path: '.guard/board/hnd-root-1.md',
      type: 'task',
      from: { mode: 'plan', session_id: 'plan-01' },
      to: { mode: 'dev', session_id: 'dev-01' },
      summary: `msg-${id}`,
      status,
      created_at: '2026-12-03T10:00:00Z',
      updated_at: '2026-12-03T10:00:00Z',
    });

    const cases: Array<{
      name: string;
      msg: Message;
      wantButtons: string[];
      forbidButtons: string[];
    }> = [
      {
        name: 'delivered root',
        msg: makeMsg('m-del-root', 'delivered'),
        wantButtons: ['완료 처리', '작업 취소'],
        forbidButtons: ['완료 및 회신', '답장', '질문', '승인', '반려'],
      },
      {
        name: 'delivered child',
        msg: makeMsg('m-del-child', 'delivered', 'hnd-root-1'),
        wantButtons: ['완료 및 회신', '작업 취소'],
        forbidButtons: ['완료 처리', '답장', '질문'],
      },
      {
        name: 'in_progress root',
        msg: makeMsg('m-ip-root', 'in_progress'),
        wantButtons: ['완료 처리', '작업 취소'],
        forbidButtons: ['완료 및 회신', '답장', '질문'],
      },
      {
        name: 'in_progress child',
        msg: makeMsg('m-ip-child', 'in_progress', 'hnd-root-1'),
        wantButtons: ['완료 및 회신', '작업 취소'],
        forbidButtons: ['완료 처리', '답장', '질문'],
      },
      {
        name: 'waiting_response',
        msg: makeMsg('m-wait', 'waiting_response'),
        wantButtons: ['작업 취소'],
        forbidButtons: ['완료 처리', '완료 및 회신', '답장', '질문'],
      },
      {
        name: 'queued',
        msg: makeMsg('m-queued', 'queued'),
        wantButtons: ['작업 취소'],
        forbidButtons: ['완료 처리', '답장', '질문', '승인', '반려'],
      },
      {
        name: 'resolved terminal',
        msg: makeMsg('m-resolved', 'resolved'),
        wantButtons: [],
        forbidButtons: ['완료 처리', '완료 및 회신', '작업 취소', '답장', '질문', '승인', '반려'],
      },
    ];

    for (const tc of cases) {
      vi.mocked(api.getThread).mockResolvedValueOnce({
        root_id: 'hnd-root-1',
        subject: 'Frontend Stage 4 Review',
        board_path: '.guard/board/hnd-root-1.md',
        board_markdown: '# Board',
        git_diff_stat: { available: false },
        sender_violations: {},
        messages: [tc.msg],
      });

      const wrapper = mount(App, { global: { plugins: [createPinia()] } });
      await flushPromises();

      const threadBtn = findButtonByText(wrapper, /Frontend Stage 4 Review/);
      await threadBtn?.trigger('click');
      await flushPromises();

      const btnTexts = wrapper.findAll('button').map((b) => b.text().trim());
      for (const want of tc.wantButtons) {
        expect(btnTexts, `${tc.name}: expected button "${want}"`).toContain(want);
      }
      for (const forbid of tc.forbidButtons) {
        expect(btnTexts, `${tc.name}: forbidden button "${forbid}"`).not.toContain(forbid);
      }

      if (tc.wantButtons.includes('작업 취소')) {
        const cancelBtn = findButtonByText(wrapper, /^\s*작업 취소\s*$/);
        const title = cancelBtn?.attributes('title') ?? '';
        expect(title, `${tc.name}: cancel tooltip should mention Scope Lock`).toContain('Scope Lock');
      }

      wrapper.unmount();
    }
  });

  it('TC-FE-UI-08: submits ResolveModal without summary for root ticket and shows reply notice for child ticket', async () => {
    const deliveredRoot: Message = {
      id: 'hnd-del-root',
      root_id: 'hnd-root-1',
      board_path: '.guard/board/hnd-root-1.md',
      type: 'task',
      from: { mode: 'plan', session_id: 'plan-01' },
      to: { mode: 'dev', session_id: 'dev-01' },
      summary: 'Root delivered task',
      status: 'delivered',
      created_at: '2026-12-03T10:00:00Z',
      updated_at: '2026-12-03T10:00:00Z',
    };
    const inProgressChild: Message = {
      id: 'hnd-ip-child',
      root_id: 'hnd-root-1',
      parent_id: 'hnd-del-root',
      board_path: '.guard/board/hnd-root-1.md',
      type: 'review',
      from: { mode: 'dev', session_id: 'dev-01' },
      to: { mode: 'plan', session_id: 'plan-01' },
      summary: 'Child question',
      status: 'in_progress',
      created_at: '2026-12-03T10:05:00Z',
      updated_at: '2026-12-03T10:05:00Z',
    };

    vi.mocked(api.getThread).mockResolvedValue({
      root_id: 'hnd-root-1',
      subject: 'Frontend Stage 4 Review',
      board_path: '.guard/board/hnd-root-1.md',
      board_markdown: '# Board',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [deliveredRoot, inProgressChild],
    });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const threadBtn = findButtonByText(wrapper, /Frontend Stage 4 Review/);
    await threadBtn?.trigger('click');
    await flushPromises();

    // 1. 일반 루트 티켓: 완료 처리 클릭 -> 요약 입력 없이 바로 제출
    const resolveRootBtn = findButtonByText(wrapper, /^\s*완료 처리\s*$/);
    expect(resolveRootBtn).toBeDefined();
    await resolveRootBtn?.trigger('click');
    await flushPromises();

    expect(document.body.textContent ?? '').not.toContain('상위 티켓에 회신 알림이 전달됩니다');

    const rootModalButtons = Array.from(document.body.querySelectorAll('button'));
    const rootSubmit = [...rootModalButtons].reverse().find((b) => /완료 처리|확인|제출/i.test(b.textContent ?? ''));
    expect(rootSubmit).toBeDefined();
    rootSubmit?.click();
    await flushPromises();

    expect(api.resolveMessage).toHaveBeenCalledWith(
      'hnd-del-root',
      expect.objectContaining({ outcome: 'completed' }),
    );

    // 2. 하위 질문 티켓: 완료 및 회신 클릭 -> 안내 배너 노출 및 선택 요약 제출
    vi.mocked(api.resolveMessage).mockClear();
    const resolveChildBtn = findButtonByText(wrapper, /^\s*완료 및 회신\s*$/);
    expect(resolveChildBtn).toBeDefined();
    await resolveChildBtn?.trigger('click');
    await flushPromises();

    expect(document.body.textContent ?? '').toContain('상위 티켓에 회신 알림이 전달됩니다');

    const textareaEl = document.body.querySelector('textarea');
    expect(textareaEl).not.toBeNull();
    if (textareaEl) {
      textareaEl.value = '확인 후 회신합니다';
      textareaEl.dispatchEvent(new Event('input', { bubbles: true }));
    }
    await flushPromises();

    const childModalButtons = Array.from(document.body.querySelectorAll('button'));
    const childSubmit = [...childModalButtons].reverse().find((b) => /완료 및 회신|완료 처리|확인|제출/i.test(b.textContent ?? ''));
    expect(childSubmit).toBeDefined();
    childSubmit?.click();
    await flushPromises();

    expect(api.resolveMessage).toHaveBeenCalledWith(
      'hnd-ip-child',
      expect.objectContaining({ outcome: 'completed', summary: '확인 후 회신합니다' }),
    );

    wrapper.unmount();
  });

  it('TC-FE-UI-09: renders Gmail-style mailbox order, labels section, and list header without top mode bar', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const buttonTexts = wrapper.findAll('button').map((b) => b.text().trim());
    const inboxIdx = buttonTexts.findIndex((t) => t.startsWith('받은 편지함'));
    const pendingIdx = buttonTexts.findIndex((t) => t.startsWith('승인 대기'));
    const activeIdx = buttonTexts.findIndex((t) => t.startsWith('진행 중'));

    expect(inboxIdx).toBeGreaterThanOrEqual(0);
    expect(pendingIdx).toBeGreaterThan(inboxIdx);
    expect(activeIdx).toBeGreaterThan(pendingIdx);

    const inboxBtn = findButtonByText(wrapper, /^\s*받은 편지함/);
    const pendingBtn = findButtonByText(wrapper, /^\s*승인 대기/);
    const activeBtn = findButtonByText(wrapper, /^\s*진행 중/);
    expect(inboxBtn?.classes()).toContain('bg-surface-active');
    expect(pendingBtn?.classes()).not.toContain('bg-surface-active');
    expect(activeBtn?.classes()).not.toContain('bg-surface-active');

    for (const label of ['PLAN', 'DEV', 'TEST', 'REVIEW']) {
      const pattern = new RegExp(`^\\s*${label}\\s*$`);
      const matched = wrapper.findAll('button').filter((btn) => pattern.test(btn.text()));
      expect(matched, `label button ${label} should appear exactly once (sidebar only)`).toHaveLength(1);
      expect(matched[0]?.classes()).not.toContain('bg-surface-active');
    }

    // Top horizontal ALL mode filter button must be removed
    expect(findButtonByText(wrapper, /^\s*ALL\s*$/i)).toBeUndefined();

    // Thread list header (scoped to h2 + adjacent count) shows view title and thread count
    const { heading, containerText } = findListViewHeader(wrapper, '받은 편지함');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/받은 편지함\s*1\b/);

    wrapper.unmount();
  });

  it('TC-FE-UI-10: switches to label view with single API call and returns to mailbox cleanly', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    vi.mocked(api.listThreads).mockClear();
    const devLabelBtn = findButtonByText(wrapper, /^\s*DEV\s*$/);
    expect(devLabelBtn).toBeDefined();
    await devLabelBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'all', to_mode: 'dev' }),
    );
    expect(wrapper.text()).toContain('라벨 · DEV');
    expect(devLabelBtn?.classes()).toContain('bg-surface-active');
    expect(findButtonByText(wrapper, /^\s*받은 편지함/)?.classes()).not.toContain('bg-surface-active');

    // Return from label to mailbox
    vi.mocked(api.listThreads).mockClear();
    const pendingBtn = findButtonByText(wrapper, /^\s*승인 대기/);
    expect(pendingBtn).toBeDefined();
    await pendingBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const pendingCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(pendingCall?.box).toBe('pending_approval');
    expect(pendingCall?.to_mode).toBeUndefined();
    expect(pendingBtn?.classes()).toContain('bg-surface-active');
    expect(devLabelBtn?.classes()).not.toContain('bg-surface-active');
    expect(wrapper.text()).not.toContain('라벨 · DEV');

    // Return to Inbox
    vi.mocked(api.listThreads).mockClear();
    const inboxBtn = findButtonByText(wrapper, /^\s*받은 편지함/);
    await inboxBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const inboxCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(inboxCall?.box).toBe('all');
    expect(inboxCall?.to_mode).toBeUndefined();
    expect(inboxBtn?.classes()).toContain('bg-surface-active');

    wrapper.unmount();
  });

  it('TC-FE-UI-11: clears mailbox/label highlight on session selection and restores label view on label click', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const sessionBtn = findButtonByText(wrapper, /dev-01/);
    expect(sessionBtn).toBeDefined();
    await sessionBtn?.trigger('click');
    await flushPromises();

    expect(api.getSessionPolicy).toHaveBeenCalledWith('dev-01');
    expect(wrapper.text()).toContain('lock-contract');
    expect(sessionBtn?.classes()).toContain('bg-surface-active');
    expect(findButtonByText(wrapper, /^\s*받은 편지함/)?.classes()).not.toContain('bg-surface-active');

    vi.mocked(api.listThreads).mockClear();
    const reviewLabelBtn = findButtonByText(wrapper, /^\s*REVIEW\s*$/);
    expect(reviewLabelBtn).toBeDefined();
    await reviewLabelBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'all', to_mode: 'review' }),
    );
    expect(wrapper.text()).toContain('라벨 · REVIEW');
    expect(wrapper.text()).not.toContain('lock-contract');
    expect(reviewLabelBtn?.classes()).toContain('bg-surface-active');
    expect(findButtonByText(wrapper, /dev-01/)?.classes()).not.toContain('bg-surface-active');

    wrapper.unmount();
  });

  it('TC-FE-UI-12: collapses and expands active sessions section on header toggle', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const sessionPattern = /dev-01[\s\S]*BLOCKED|BLOCKED[\s\S]*dev-01/i;
    expect(findButtonByText(wrapper, sessionPattern)).toBeDefined();

    const sessionsToggleBtn = findButtonByText(wrapper, /활성 세션/);
    expect(sessionsToggleBtn).toBeDefined();

    await sessionsToggleBtn?.trigger('click');
    await flushPromises();
    expect(findButtonByText(wrapper, sessionPattern)).toBeUndefined();

    await sessionsToggleBtn?.trigger('click');
    await flushPromises();
    expect(findButtonByText(wrapper, sessionPattern)).toBeDefined();

    wrapper.unmount();
  });

  it('TC-FE-UI-13: renders empty thread list with zero count when label returns no threads', async () => {
    vi.mocked(api.listThreads).mockResolvedValueOnce({
      threads: [
        {
          root_id: 'hnd-root-1',
          subject: 'Initial Thread',
          latest_message_id: 'hnd-msg-1',
          latest_type: 'task',
          latest_status: 'pending_approval',
          latest_from: { mode: 'plan', session_id: 'plan-01' },
          latest_to: { mode: 'dev', session_id: 'dev-01' },
          has_pending_approval: true,
          has_waiting_response: false,
          message_count: 1,
          updated_at: '2026-12-02T10:00:00Z',
        },
      ],
    });
    vi.mocked(api.listThreads).mockResolvedValueOnce({ threads: [] });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const testLabelBtn = findButtonByText(wrapper, /^\s*TEST\s*$/);
    expect(testLabelBtn).toBeDefined();
    await testLabelBtn?.trigger('click');
    await flushPromises();

    const { heading, containerText } = findListViewHeader(wrapper, '라벨 · TEST');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/라벨 · TEST\s*0\b/);
    expect(wrapper.text()).not.toContain('Initial Thread');
    expect(testLabelBtn?.classes()).toContain('bg-surface-active');

    wrapper.unmount();
  });

  it('TC-FE-UI-14: preserves single-active highlight across consecutive label switches and session-to-mailbox return', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const devLabelBtn = findButtonByText(wrapper, /^\s*DEV\s*$/);
    const testLabelBtn = findButtonByText(wrapper, /^\s*TEST\s*$/);
    await devLabelBtn?.trigger('click');
    await flushPromises();
    expect(devLabelBtn?.classes()).toContain('bg-surface-active');

    await testLabelBtn?.trigger('click');
    await flushPromises();
    expect(devLabelBtn?.classes()).not.toContain('bg-surface-active');
    expect(testLabelBtn?.classes()).toContain('bg-surface-active');
    expect(wrapper.text()).toContain('라벨 · TEST');

    // Select session, then return via mailbox ("진행 중")
    const sessionBtn = findButtonByText(wrapper, /dev-01/);
    await sessionBtn?.trigger('click');
    await flushPromises();
    expect(testLabelBtn?.classes()).not.toContain('bg-surface-active');
    expect(sessionBtn?.classes()).toContain('bg-surface-active');

    vi.mocked(api.listThreads).mockClear();
    const activeBoxBtn = findButtonByText(wrapper, /^\s*진행 중/);
    expect(activeBoxBtn).toBeDefined();
    await activeBoxBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const activeCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(activeCall?.box).toBe('active');
    expect(activeCall?.to_mode).toBeUndefined();
    expect(activeBoxBtn?.classes()).toContain('bg-surface-active');
    expect(findButtonByText(wrapper, /dev-01/)?.classes()).not.toContain('bg-surface-active');
    expect(wrapper.text()).not.toContain('lock-contract');

    wrapper.unmount();
  });

  it('TC-FE-UI-15: handles zero active sessions and zero overview counts without error on toggle', async () => {
    vi.mocked(api.getOverview).mockResolvedValueOnce({
      workspace_root: '/workspace/guard-demo',
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 0,
      active_threads_count: 0,
      status_counts: {},
    });
    vi.mocked(api.listSessions).mockResolvedValueOnce({ sessions: [] });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const pendingBtn = findButtonByText(wrapper, /^\s*승인 대기/);
    expect(findButtonByText(wrapper, /^\s*받은 편지함/)).toBeDefined();
    expect(pendingBtn).toBeDefined();
    const pendingCountEl = pendingBtn?.findAll('span').find((s) => s.text().trim() === '0');
    expect(pendingCountEl).toBeDefined();
    expect(pendingCountEl?.classes()).not.toContain('text-status-wait');
    expect(findButtonByText(wrapper, /^\s*진행 중/)).toBeDefined();
    expect(findButtonByText(wrapper, /dev-01[\s\S]*BLOCKED|BLOCKED[\s\S]*dev-01/i)).toBeUndefined();

    const sessionsToggleBtn = findButtonByText(wrapper, /활성 세션/);
    expect(sessionsToggleBtn).toBeDefined();
    expect(sessionsToggleBtn?.attributes('aria-expanded')).toBe('true');
    expect(wrapper.text()).toContain('활성 세션 없음');

    await sessionsToggleBtn?.trigger('click');
    await flushPromises();
    expect(sessionsToggleBtn?.attributes('aria-expanded')).toBe('false');
    expect(wrapper.text()).not.toContain('활성 세션 없음');

    await sessionsToggleBtn?.trigger('click');
    await flushPromises();
    expect(sessionsToggleBtn?.attributes('aria-expanded')).toBe('true');
    expect(wrapper.text()).toContain('활성 세션 없음');

    wrapper.unmount();
  });

  it('TC-FE-UI-16: recovers gracefully when label switch API fails and subsequent mailbox click succeeds', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    vi.mocked(api.listThreads).mockRejectedValueOnce(new Error('network timeout'));
    const planLabelBtn = findButtonByText(wrapper, /^\s*PLAN\s*$/);
    expect(planLabelBtn).toBeDefined();
    await planLabelBtn?.trigger('click');
    await flushPromises();

    expect(findListViewHeader(wrapper, '라벨 · PLAN').heading).toBeDefined();

    vi.mocked(api.listThreads).mockClear();
    vi.mocked(api.listThreads).mockResolvedValueOnce({
      threads: [
        {
          root_id: 'hnd-root-recovered',
          subject: 'Recovered Thread',
          latest_message_id: 'hnd-msg-recovered',
          latest_type: 'task',
          latest_status: 'in_progress',
          latest_from: { mode: 'plan', session_id: 'plan-01' },
          latest_to: { mode: 'dev', session_id: 'dev-01' },
          has_pending_approval: false,
          has_waiting_response: false,
          message_count: 1,
          updated_at: '2026-12-04T10:00:00Z',
        },
      ],
    });
    const inboxBtn = findButtonByText(wrapper, /^\s*받은 편지함/);
    await inboxBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const { heading, containerText } = findListViewHeader(wrapper, '받은 편지함');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/받은 편지함\s*1\b/);
    expect(wrapper.text()).toContain('Recovered Thread');
    expect(wrapper.text()).not.toContain('Frontend Stage 4 Review');

    wrapper.unmount();
  });
});
