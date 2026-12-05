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
    closed_threads_count: 1,
    status_counts: { pending_approval: 1, sent: 1 },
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
      thread_status: 'open',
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
    thread_status: 'open',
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
    approveMessage: vi.fn().mockResolvedValue({
      message: { ...pendingMsg, status: 'sent' },
      session_id: 'dev-01',
      scope_locked: true,
      buffered: false,
    }),
    rejectMessage: vi.fn().mockResolvedValue({ ...pendingMsg, status: 'rejected', reject_reason: 'needs work' }),
    closeThread: vi.fn().mockResolvedValue({
      root_id: 'hnd-root-1',
      status: 'closed',
      closed_by: 'human',
      closed_at: '2026-12-05T00:00:00Z',
      updated_at: '2026-12-05T00:00:00Z',
    }),
    reopenThread: vi.fn().mockResolvedValue({
      root_id: 'hnd-root-1',
      status: 'open',
      updated_at: '2026-12-05T00:01:00Z',
    }),
    deleteThread: vi.fn().mockResolvedValue({ deleted_id: 'hnd-root-1', root_id: 'hnd-root-1' }),
    deleteMessage: vi.fn().mockResolvedValue({ deleted_id: 'hnd-msg-1', root_id: 'hnd-root-1' }),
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

function findSidebarButton(wrapper: ReturnType<typeof mount>, pattern: RegExp) {
  const aside = wrapper.find('aside');
  if (!aside.exists()) return undefined;
  return aside.findAll('button').find((btn) => pattern.test(btn.text()));
}

function findSidebarLabelButton(wrapper: ReturnType<typeof mount>, label: string) {
  const pattern = new RegExp(`^\\s*${label}(\\s*\\d+)?\\s*$`);
  return findSidebarButton(wrapper, pattern);
}

function findMainButton(wrapper: ReturnType<typeof mount>, pattern: RegExp) {
  const main = wrapper.find('main');
  if (!main.exists()) return undefined;
  return main.findAll('button').find((btn) => pattern.test(btn.text()));
}

function findSessionChip(wrapper: ReturnType<typeof mount>, sessionId: string) {
  const main = wrapper.find('main');
  if (!main.exists()) return undefined;
  return main
    .findAll('button')
    .find((btn) => btn.text().includes(sessionId) && !btn.text().includes('hnd-root-'));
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

  it('TC-FE-UI-05: selects active session from list strip, displays policy, and resets violations', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const sessionBtn = findSessionChip(wrapper, 'dev-01');
    expect(sessionBtn).toBeDefined();
    await sessionBtn?.trigger('click');
    await flushPromises();

    expect(api.getSessionPolicy).toHaveBeenCalledWith('dev-01');
    expect(wrapper.text()).toContain('lock-contract');

    const resetBtn = findButtonByText(wrapper, /위반 초기화|초기화|Reset/i);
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
      wantBadge?: RegExp;
    }> = [
      {
        name: 'pending_approval message',
        msg: makeMsg('m-pending', 'pending_approval'),
        wantButtons: ['승인', '반려', '삭제'],
        forbidButtons: ['완료 처리', '완료 및 회신', '작업 취소', '답장', '질문'],
        wantBadge: /pending_approval/i,
      },
      {
        name: 'sent message',
        msg: makeMsg('m-sent', 'sent'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소', '답장', '질문'],
        wantBadge: /sent/i,
      },
      {
        name: 'rejected message',
        msg: makeMsg('m-rejected', 'rejected'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소', '답장', '질문'],
        wantBadge: /rejected/i,
      },
      {
        name: 'legacy delivered normalized to sent',
        msg: makeMsg('m-leg-del', 'delivered'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /sent/i,
      },
      {
        name: 'legacy queued normalized to sent',
        msg: makeMsg('m-leg-q', 'queued'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /sent/i,
      },
      {
        name: 'legacy in_progress normalized to sent',
        msg: makeMsg('m-leg-ip', 'in_progress'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /sent/i,
      },
      {
        name: 'legacy resolved normalized to sent',
        msg: makeMsg('m-leg-res', 'resolved'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /sent/i,
      },
    ];

    for (const tc of cases) {
      vi.mocked(api.getThread).mockResolvedValueOnce({
        root_id: 'hnd-root-1',
        subject: 'Frontend Stage 4 Review',
        thread_status: 'open',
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
      if (tc.wantBadge) {
        expect(wrapper.find('main').text(), `${tc.name}: badge normalization`).toMatch(tc.wantBadge);
      }

      wrapper.unmount();
    }
  });

  it('TC-FE-UI-08: supports v3 thread close/reopen/delete modals, message delete cancel/confirm, mode-only labels & latest-first order', async () => {
    const latestPending: Message = {
      id: 'hnd-msg-latest',
      root_id: 'hnd-root-1',
      board_path: '.guard/board/hnd-root-1.md',
      type: 'verify',
      from: { mode: 'review', session_id: 'a363ec6d' },
      to: { mode: 'plan', session_id: '2f9511e3' },
      summary: 'Latest Pending Message',
      status: 'pending_approval',
      created_at: '2026-12-05T10:05:00Z',
      updated_at: '2026-12-05T10:05:00Z',
    };
    const olderSentFallback: Message = {
      id: 'hnd-msg-older',
      root_id: 'hnd-root-1',
      board_path: '.guard/board/hnd-root-1.md',
      type: 'task',
      from: { session_id: 'sess-99' },
      to: { mode: 'dev', session_id: 'dev-01' },
      summary: 'Older Sent Message',
      status: 'sent',
      created_at: '2026-12-05T10:00:00Z',
      updated_at: '2026-12-05T10:00:00Z',
    };

    vi.mocked(api.getThread).mockResolvedValue({
      root_id: 'hnd-root-1',
      subject: 'Frontend Stage 4 Review',
      thread_status: 'open',
      board_path: '.guard/board/hnd-root-1.md',
      board_markdown: '# Board',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [latestPending, olderSentFallback],
    });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();

    const mainText = wrapper.find('main').text();
    // FE-UI-07: 최신 메시지 상단 렌더링
    expect(mainText.indexOf('Latest Pending Message')).toBeGreaterThanOrEqual(0);
    expect(mainText.indexOf('Older Sent Message')).toBeGreaterThan(mainText.indexOf('Latest Pending Message'));

    // FE-UI-02: 모드명 단독 표기(괄호 세션 ID 미노출) + mode 누락 시 session_id 폴백
    expect(mainText).toContain('REVIEW');
    expect(mainText).toContain('PLAN');
    expect(mainText).not.toContain('REVIEW(a363ec6d)');
    expect(mainText).toContain('sess-99');

    // FE-UI-03: 스레드 닫기 -> closeThread 호출
    const closeBtn = findMainButton(wrapper, /스레드 닫기/);
    expect(closeBtn).toBeDefined();
    await closeBtn?.trigger('click');
    await flushPromises();
    expect(api.closeThread).toHaveBeenCalledWith('hnd-root-1');

    // closed 상태 스레드 진입 -> 다시 열기 -> reopenThread 호출
    vi.mocked(api.getThread).mockResolvedValueOnce({
      root_id: 'hnd-root-1',
      subject: 'Frontend Stage 4 Review',
      thread_status: 'closed',
      board_path: '.guard/board/hnd-root-1.md',
      board_markdown: '# Board',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [latestPending, olderSentFallback],
    });
    await findMainButton(wrapper, /받은 편지함/)?.trigger('click');
    await flushPromises();
    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();

    const reopenBtn = findMainButton(wrapper, /다시 열기/);
    expect(reopenBtn).toBeDefined();
    await reopenBtn?.trigger('click');
    await flushPromises();
    expect(api.reopenThread).toHaveBeenCalledWith('hnd-root-1');

    // FE-UI-06: 개별 메시지 삭제 모달 취소 -> deleteMessage 미호출 / 확인 -> deleteMessage 호출
    const deleteBtns = wrapper.find('main').findAll('button').filter((b) => /^\s*삭제\s*$/.test(b.text()));
    // deleteBtns[0]은 상단 툴바 스레드 삭제, deleteBtns[1]은 첫 번째 메시지 카드 삭제
    expect(deleteBtns.length).toBeGreaterThanOrEqual(2);
    await deleteBtns[1]?.trigger('click');
    await flushPromises();

    const cancelModalBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /^\s*취소\s*$/.test(b.textContent ?? ''),
    );
    expect(cancelModalBtn).toBeDefined();
    cancelModalBtn?.click();
    await flushPromises();
    expect(api.deleteMessage).not.toHaveBeenCalled();

    await deleteBtns[1]?.trigger('click');
    await flushPromises();
    const confirmMsgDelBtn = [...Array.from(document.body.querySelectorAll('button'))]
      .reverse()
      .find((b) => /삭제/.test(b.textContent ?? ''));
    confirmMsgDelBtn?.click();
    await flushPromises();
    expect(api.deleteMessage).toHaveBeenCalledWith('hnd-msg-latest');

    // FE-UI-04: 스레드 삭제 모달 취소 -> 미호출 / 확인 -> deleteThread 호출
    await deleteBtns[0]?.trigger('click');
    await flushPromises();
    const cancelThreadDelBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /^\s*취소\s*$/.test(b.textContent ?? ''),
    );
    cancelThreadDelBtn?.click();
    await flushPromises();
    expect(api.deleteThread).not.toHaveBeenCalled();

    await deleteBtns[0]?.trigger('click');
    await flushPromises();
    const confirmThreadDelBtn = [...Array.from(document.body.querySelectorAll('button'))]
      .reverse()
      .find((b) => /삭제/.test(b.textContent ?? ''));
    confirmThreadDelBtn?.click();
    await flushPromises();
    expect(api.deleteThread).toHaveBeenCalledWith('hnd-root-1');

    wrapper.unmount();
  });

  it('TC-FE-UI-09: renders 2-pane shell without sidebar sessions section and shows 3-state label indicators', async () => {
    vi.mocked(api.listSessions).mockResolvedValueOnce({
      sessions: [
        {
          id: 'dev-01',
          mode: 'DEV',
          state: 'BLOCKED',
          pid: 4242,
          workspace: '/workspace/guard-demo',
          violation_count: 3,
          created_at: '2026-12-02T09:00:00Z',
          updated_at: '2026-12-02T10:00:00Z',
          events: [],
        },
        {
          id: 'test-01',
          mode: 'TEST',
          state: 'ACTIVE',
          pid: 4243,
          workspace: '/workspace/guard-demo',
          violation_count: 0,
          created_at: '2026-12-02T09:05:00Z',
          updated_at: '2026-12-02T10:00:00Z',
          events: [],
        },
      ],
    });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 2-pane layout: 3rd fixed thread-list section must not exist
    expect(wrapper.find('.w-thread-list').exists()).toBe(false);

    // Sidebar has only Mailbox + Labels (no Active Sessions section)
    const aside = wrapper.find('aside');
    expect(aside.exists()).toBe(true);
    expect(aside.text()).not.toContain('활성 세션');

    const sidebarTexts = aside.findAll('button').map((b) => b.text().trim());
    const inboxIdx = sidebarTexts.findIndex((t) => t.startsWith('받은 편지함'));
    const pendingIdx = sidebarTexts.findIndex((t) => t.startsWith('승인 대기'));
    const closedIdx = sidebarTexts.findIndex((t) => t.startsWith('종료됨'));
    expect(inboxIdx).toBeGreaterThanOrEqual(0);
    expect(pendingIdx).toBeGreaterThan(inboxIdx);
    expect(closedIdx).toBeGreaterThan(pendingIdx);

    const inboxBtn = findSidebarButton(wrapper, /^\s*받은 편지함/);
    const pendingBtn = findSidebarButton(wrapper, /^\s*승인 대기/);
    const closedBtn = findSidebarButton(wrapper, /^\s*종료됨/);
    expect(inboxBtn?.classes()).toContain('bg-surface-active');
    expect(pendingBtn?.classes()).not.toContain('bg-surface-active');
    expect(closedBtn?.classes()).not.toContain('bg-surface-active');

    // Label 3-state indicators
    const planLabel = findSidebarLabelButton(wrapper, 'PLAN');
    const reviewLabel = findSidebarLabelButton(wrapper, 'REVIEW');
    const testLabel = findSidebarLabelButton(wrapper, 'TEST');
    const devLabel = findSidebarLabelButton(wrapper, 'DEV');
    expect(planLabel).toBeDefined();
    expect(reviewLabel).toBeDefined();
    expect(testLabel).toBeDefined();
    expect(devLabel).toBeDefined();

    // Inactive labels (PLAN, REVIEW): muted dot, no count
    expect(planLabel?.find('.bg-fg-muted').exists()).toBe(true);
    expect(planLabel?.text().trim()).toBe('PLAN');
    expect(reviewLabel?.find('.bg-fg-muted').exists()).toBe(true);
    expect(reviewLabel?.text().trim()).toBe('REVIEW');

    // Active non-blocked label (TEST): active dot + count 1
    expect(testLabel?.find('.bg-status-active').exists()).toBe(true);
    expect(testLabel?.text()).toMatch(/TEST\s*1\b/);

    // Blocked label (DEV): blocked dot + count 1 highlighted with text-status-blocked
    expect(devLabel?.find('.bg-status-blocked').exists()).toBe(true);
    expect(devLabel?.find('.text-status-blocked').exists()).toBe(true);
    expect(devLabel?.text()).toMatch(/DEV\s*1\b/);

    // Top horizontal ALL mode filter button must be removed
    expect(findButtonByText(wrapper, /^\s*ALL\s*$/i)).toBeUndefined();

    // Thread list header (scoped to h2 + adjacent count) shows view title and thread count
    const { heading, containerText } = findListViewHeader(wrapper, '받은 편지함 (Open)');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/받은 편지함 \(Open\)\s*1\b/);

    wrapper.unmount();
  });

  it('TC-FE-UI-10: switches to label view with single API call and returns to mailbox cleanly', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    vi.mocked(api.listThreads).mockClear();
    const devLabelBtn = findSidebarLabelButton(wrapper, 'DEV');
    expect(devLabelBtn).toBeDefined();
    await devLabelBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'open', to_mode: 'dev' }),
    );
    expect(findListViewHeader(wrapper, '라벨 · DEV').heading).toBeDefined();
    expect(devLabelBtn?.classes()).toContain('bg-surface-active');
    expect(findSidebarButton(wrapper, /^\s*받은 편지함/)?.classes()).not.toContain('bg-surface-active');

    // Return from label to mailbox
    vi.mocked(api.listThreads).mockClear();
    const pendingBtn = findSidebarButton(wrapper, /^\s*승인 대기/);
    expect(pendingBtn).toBeDefined();
    await pendingBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const pendingCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(pendingCall?.box).toBe('pending_approval');
    expect(pendingCall?.to_mode).toBeUndefined();
    expect(pendingBtn?.classes()).toContain('bg-surface-active');
    expect(devLabelBtn?.classes()).not.toContain('bg-surface-active');
    expect(findListViewHeader(wrapper, '승인 대기').heading).toBeDefined();

    // Return to Inbox
    vi.mocked(api.listThreads).mockClear();
    const inboxBtn = findSidebarButton(wrapper, /^\s*받은 편지함/);
    await inboxBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const inboxCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(inboxCall?.box).toBe('open');
    expect(inboxCall?.to_mode).toBeUndefined();
    expect(inboxBtn?.classes()).toContain('bg-surface-active');

    wrapper.unmount();
  });

  it('TC-FE-UI-11: filters session strip by view, opens SessionDetailPane on chip click, and returns to list', async () => {
    vi.mocked(api.listSessions).mockResolvedValueOnce({
      sessions: [
        {
          id: 'dev-01',
          mode: 'DEV',
          state: 'BLOCKED',
          pid: 4242,
          workspace: '/workspace/guard-demo',
          violation_count: 3,
          created_at: '2026-12-02T09:00:00Z',
          updated_at: '2026-12-02T10:00:00Z',
          events: [],
        },
        {
          id: 'test-01',
          mode: 'TEST',
          state: 'ACTIVE',
          pid: 4243,
          workspace: '/workspace/guard-demo',
          violation_count: 0,
          created_at: '2026-12-02T09:05:00Z',
          updated_at: '2026-12-02T10:00:00Z',
          events: [],
        },
      ],
    });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Mailbox view shows all active session chips
    expect(findSessionChip(wrapper, 'dev-01')).toBeDefined();
    expect(findSessionChip(wrapper, 'test-01')).toBeDefined();

    // Label view filters session chips to matching mode only
    const devLabelBtn = findSidebarLabelButton(wrapper, 'DEV');
    await devLabelBtn?.trigger('click');
    await flushPromises();

    expect(findSessionChip(wrapper, 'dev-01')).toBeDefined();
    expect(findSessionChip(wrapper, 'test-01')).toBeUndefined();

    // Click session chip -> switch main pane to SessionDetailPane
    await findSessionChip(wrapper, 'dev-01')?.trigger('click');
    await flushPromises();

    expect(api.getSessionPolicy).toHaveBeenCalledWith('dev-01');
    expect(wrapper.find('main').text()).toContain('lock-contract');
    expect(findListViewHeader(wrapper, '라벨 · DEV').heading).toBeUndefined();

    // Click back button inside <main> -> return to list view
    const backBtn = findMainButton(wrapper, /라벨 · DEV/);
    expect(backBtn).toBeDefined();
    await backBtn?.trigger('click');
    await flushPromises();

    expect(findListViewHeader(wrapper, '라벨 · DEV').heading).toBeDefined();
    expect(wrapper.find('main').text()).not.toContain('lock-contract');

    wrapper.unmount();
  });

  it('TC-FE-UI-12: switches main pane to ThreadDetailPane, navigates prev/next threads, and returns to list', async () => {
    const threeThreads: ThreadSummary[] = [
      {
        root_id: 'hnd-root-1',
        subject: 'First Thread',
        thread_status: 'open',
        latest_message_id: 'm-1',
        latest_type: 'task',
        latest_status: 'pending_approval',
        latest_from: { mode: 'plan', session_id: 'plan-01' },
        latest_to: { mode: 'dev', session_id: 'dev-01' },
        has_pending_approval: true,
        has_waiting_response: false,
        message_count: 1,
        updated_at: '2026-12-02T10:00:00Z',
      },
      {
        root_id: 'hnd-root-2',
        subject: 'Second Thread',
        thread_status: 'open',
        latest_message_id: 'm-2',
        latest_type: 'verify',
        latest_status: 'sent',
        latest_from: { mode: 'dev', session_id: 'dev-01' },
        latest_to: { mode: 'test', session_id: 'test-01' },
        has_pending_approval: false,
        has_waiting_response: false,
        message_count: 2,
        updated_at: '2026-12-02T10:05:00Z',
      },
      {
        root_id: 'hnd-root-3',
        subject: 'Third Thread',
        thread_status: 'open',
        latest_message_id: 'm-3',
        latest_type: 'review',
        latest_status: 'sent',
        latest_from: { mode: 'test', session_id: 'test-01' },
        latest_to: { mode: 'review', session_id: 'rev-01' },
        has_pending_approval: false,
        has_waiting_response: false,
        message_count: 3,
        updated_at: '2026-12-02T10:10:00Z',
      },
    ];
    vi.mocked(api.listThreads).mockResolvedValue({ threads: threeThreads });
    vi.mocked(api.getThread).mockImplementation(async (rootId: string) => ({
      root_id: rootId,
      subject: threeThreads.find((t) => t.root_id === rootId)?.subject ?? rootId,
      thread_status: 'open',
      board_path: `.guard/board/${rootId}.md`,
      board_markdown: `# Board ${rootId}`,
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [],
    }));

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Click middle thread (root-2)
    await findButtonByText(wrapper, /Second Thread/)?.trigger('click');
    await flushPromises();

    expect(api.getThread).toHaveBeenLastCalledWith('hnd-root-2');
    expect(findListViewHeader(wrapper, '받은 편지함 (Open)').heading).toBeUndefined();
    expect(wrapper.find('main').text()).toContain('Second Thread');

    const prevBtn = () => findButtonByText(wrapper, /^\s*이전\s*$/);
    const nextBtn = () => findButtonByText(wrapper, /^\s*다음\s*$/);
    expect(prevBtn()?.attributes('disabled')).toBeUndefined();
    expect(nextBtn()?.attributes('disabled')).toBeUndefined();

    // Navigate prev -> root-1 (prev becomes disabled)
    await prevBtn()?.trigger('click');
    await flushPromises();
    expect(api.getThread).toHaveBeenLastCalledWith('hnd-root-1');
    expect(wrapper.find('main').text()).toContain('First Thread');
    expect(prevBtn()?.attributes('disabled')).toBeDefined();
    expect(nextBtn()?.attributes('disabled')).toBeUndefined();

    // Navigate next twice -> root-2 -> root-3 (next becomes disabled)
    await nextBtn()?.trigger('click');
    await flushPromises();
    expect(api.getThread).toHaveBeenLastCalledWith('hnd-root-2');

    await nextBtn()?.trigger('click');
    await flushPromises();
    expect(api.getThread).toHaveBeenLastCalledWith('hnd-root-3');
    expect(wrapper.find('main').text()).toContain('Third Thread');
    expect(nextBtn()?.attributes('disabled')).toBeDefined();
    expect(prevBtn()?.attributes('disabled')).toBeUndefined();

    // Back to list view via <main> detail toolbar back button
    const backBtn = findMainButton(wrapper, /받은 편지함/);
    expect(backBtn).toBeDefined();
    await backBtn?.trigger('click');
    await flushPromises();

    const { heading, containerText } = findListViewHeader(wrapper, '받은 편지함 (Open)');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/받은 편지함 \(Open\)\s*3\b/);

    wrapper.unmount();
  });

  it('TC-FE-UI-13: renders empty thread list with zero count when label returns no threads', async () => {
    vi.mocked(api.listThreads).mockResolvedValueOnce({
      threads: [
        {
          root_id: 'hnd-root-1',
          subject: 'Initial Thread',
          thread_status: 'open',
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

    const testLabelBtn = findSidebarLabelButton(wrapper, 'TEST');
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

  it('TC-FE-UI-14: enforces 3-state single selection on sidebar navigation and compose from session detail', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. Thread detail -> click mailbox in sidebar -> returns to list view
    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '받은 편지함 (Open)').heading).toBeUndefined();

    vi.mocked(api.listThreads).mockClear();
    await findSidebarButton(wrapper, /^\s*승인 대기/)?.trigger('click');
    await flushPromises();
    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(findListViewHeader(wrapper, '승인 대기').heading).toBeDefined();

    // 2. Session detail -> click label in sidebar -> returns to list view
    await findSessionChip(wrapper, 'dev-01')?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('lock-contract');

    vi.mocked(api.listThreads).mockClear();
    await findSidebarLabelButton(wrapper, 'TEST')?.trigger('click');
    await flushPromises();
    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(findListViewHeader(wrapper, '라벨 · TEST').heading).toBeDefined();
    expect(wrapper.find('main').text()).not.toContain('lock-contract');

    // 3. Session detail -> compose new message -> switches to new ThreadDetailPane
    await findSidebarButton(wrapper, /^\s*받은 편지함/)?.trigger('click');
    await flushPromises();
    await findSessionChip(wrapper, 'dev-01')?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('lock-contract');

    vi.mocked(api.sendMessage).mockResolvedValueOnce({
      id: 'hnd-msg-composed',
      root_id: 'hnd-root-composed',
      board_path: '.guard/board/hnd-root-composed.md',
      type: 'task',
      from: { mode: 'plan' },
      to: { mode: 'dev' },
      summary: 'Composed Task',
      status: 'pending_approval',
      created_at: '2026-12-05T00:00:00Z',
      updated_at: '2026-12-05T00:00:00Z',
    });
    vi.mocked(api.getThread).mockResolvedValueOnce({
      root_id: 'hnd-root-composed',
      subject: 'Composed Task',
      thread_status: 'open',
      board_path: '.guard/board/hnd-root-composed.md',
      board_markdown: '# Composed',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [],
    });

    await findSidebarButton(wrapper, /새 메시지/)?.trigger('click');
    await flushPromises();

    const modalForm = document.body.querySelector('form');
    expect(modalForm).not.toBeNull();
    const formInputs = Array.from(modalForm?.querySelectorAll('input, textarea') ?? []) as Array<
      HTMLInputElement | HTMLTextAreaElement
    >;
    const summaryInput =
      formInputs.find(
        (el) =>
          el.required ||
          /제목|요약|핵심|summary|한 줄/i.test(
            `${el.placeholder} ${el.getAttribute('aria-label') ?? ''} ${el.closest('label')?.textContent ?? ''}`,
          ),
      ) ?? formInputs.find((el) => el.tagName === 'INPUT' && (!el.type || el.type === 'text'));
    expect(summaryInput).toBeDefined();
    if (summaryInput) {
      summaryInput.value = 'Composed Task';
      summaryInput.dispatchEvent(new Event('input', { bubbles: true }));
    }
    await flushPromises();

    modalForm?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await flushPromises();

    expect(api.sendMessage).toHaveBeenCalledTimes(1);
    expect(api.getThread).toHaveBeenCalledWith('hnd-root-composed');
    expect(wrapper.find('main').text()).toContain('Composed Task');
    expect(wrapper.find('main').text()).not.toContain('lock-contract');

    wrapper.unmount();
  });

  it('TC-FE-UI-15: hides session strip and shows inactive labels when active sessions and counts are zero', async () => {
    vi.mocked(api.getOverview).mockResolvedValueOnce({
      workspace_root: '/workspace/guard-demo',
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 0,
      active_threads_count: 0,
      closed_threads_count: 0,
      status_counts: {},
    });
    vi.mocked(api.listSessions).mockResolvedValueOnce({ sessions: [] });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const pendingBtn = findSidebarButton(wrapper, /^\s*승인 대기/);
    expect(findSidebarButton(wrapper, /^\s*받은 편지함/)).toBeDefined();
    expect(pendingBtn).toBeDefined();
    const pendingCountEl = pendingBtn?.findAll('span').find((s) => s.text().trim() === '0');
    expect(pendingCountEl).toBeDefined();
    expect(pendingCountEl?.classes()).not.toContain('text-status-wait');
    expect(findSidebarButton(wrapper, /^\s*종료됨/)).toBeDefined();

    // No session chips rendered in <main> (only thread rows remain)
    const sessionChips = wrapper
      .find('main')
      .findAll('button')
      .filter((btn) => !btn.text().includes('hnd-root-'));
    expect(sessionChips).toHaveLength(0);

    // All 4 labels show inactive muted dot and no session count
    for (const label of ['PLAN', 'DEV', 'TEST', 'REVIEW']) {
      const btn = findSidebarLabelButton(wrapper, label);
      expect(btn).toBeDefined();
      expect(btn?.find('.bg-fg-muted').exists()).toBe(true);
      expect(btn?.text().trim()).toBe(label);
    }

    wrapper.unmount();
  });

  it('TC-FE-UI-16: recovers gracefully when label switch API fails and subsequent mailbox click succeeds', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    vi.mocked(api.listThreads).mockRejectedValueOnce(new Error('network timeout'));
    const planLabelBtn = findSidebarLabelButton(wrapper, 'PLAN');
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
          thread_status: 'open',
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
    const inboxBtn = findSidebarButton(wrapper, /^\s*받은 편지함/);
    await inboxBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const { heading, containerText } = findListViewHeader(wrapper, '받은 편지함 (Open)');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/받은 편지함 \(Open\)\s*1\b/);
    expect(wrapper.text()).toContain('Recovered Thread');
    expect(wrapper.text()).not.toContain('Frontend Stage 4 Review');

    wrapper.unmount();
  });

  it('TC-FE-UI-17: shows error banners on detail load failure and handles missing session with back navigation', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. Thread detail load failure
    vi.mocked(api.getThread).mockRejectedValueOnce(new Error('thread fetch failed'));
    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();

    expect(wrapper.find('main').text()).toContain('thread fetch failed');
    expect(wrapper.find('main').text()).not.toContain('스레드를 선택하세요');
    const threadBackBtn = findMainButton(wrapper, /받은 편지함/);
    expect(threadBackBtn).toBeDefined();
    await threadBackBtn?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '받은 편지함 (Open)').heading).toBeDefined();

    // 2. Session policy load failure
    vi.mocked(api.getSessionPolicy).mockRejectedValueOnce(new Error('policy fetch failed'));
    await findSessionChip(wrapper, 'dev-01')?.trigger('click');
    await flushPromises();

    expect(wrapper.find('main').text()).toContain('policy fetch failed');
    const policyBackBtn = findMainButton(wrapper, /받은 편지함/);
    expect(policyBackBtn).toBeDefined();
    await policyBackBtn?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '받은 편지함 (Open)').heading).toBeDefined();

    // 3. Selected session disappears from sessions list -> shows missing-session notice and allows back
    await findSessionChip(wrapper, 'dev-01')?.trigger('click');
    await flushPromises();

    const connectCall = vi.mocked(events.connect).mock.calls[0]?.[0];
    vi.mocked(api.listSessions).mockResolvedValueOnce({ sessions: [] });
    connectCall?.onSessionsUpdated?.({
      active_sessions: 0,
      blocked_session_ids: [],
      timestamp: '2026-12-05T00:10:00Z',
    });
    await flushPromises();

    expect(wrapper.find('main').text()).not.toContain('lock-contract');
    expect(wrapper.find('main').text()).toContain('세션을 찾을 수 없습니다');
    const missingBackBtn = findMainButton(wrapper, /받은 편지함/);
    expect(missingBackBtn).toBeDefined();
    await missingBackBtn?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '받은 편지함 (Open)').heading).toBeDefined();

    wrapper.unmount();
  });
});
