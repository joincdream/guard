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
  WorkspacePoliciesResponse,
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

  const workspacePolicies: WorkspacePoliciesResponse = {
    workspace_root: '/workspace/guard-demo',
    policy_source: 'guard-policy.yaml',
    rules: [
      { name: 'lock-contract', mode: 'DEV', type: 'write', patterns: ['web/src/contract/**'] },
      { name: 'plan-read-only', mode: 'PLAN', type: 'write', patterns: ['internal/**'] },
    ],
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
    rejectMessage: vi.fn().mockResolvedValue({
      message: { ...pendingMsg, status: 'rejected', reject_reason: 'needs work' },
      session_id: 'plan-01',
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
    updateSessionMode: vi.fn(),
    updateSessionScope: vi.fn(),
    pauseSession: vi.fn(),
    resumeSession: vi.fn(),
    getPolicies: vi.fn().mockResolvedValue(workspacePolicies),
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-01', violation_count: 0 }),
    readFile: vi.fn().mockResolvedValue(xssFile),
    listVaults: vi.fn().mockResolvedValue({ default_vault_id: '', vaults: [] }),
    getVault: vi.fn(),
    registerVault: vi.fn(),
    updateVault: vi.fn(),
    unregisterVault: vi.fn(),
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

function findMainButton(wrapper: ReturnType<typeof mount>, pattern: RegExp) {
  const main = wrapper.find('main');
  if (!main.exists()) return undefined;
  return main.findAll('button').find((btn) => pattern.test(btn.text()));
}

function findModeChip(wrapper: ReturnType<typeof mount>, label: string) {
  const main = wrapper.find('main');
  if (!main.exists()) return undefined;
  const pattern = new RegExp(`^\\s*${label}\\s*$`);
  return main.findAll('button').find((btn) => pattern.test(btn.text()));
}

function findSidebarSession(wrapper: ReturnType<typeof mount>, sessionId: string) {
  const aside = wrapper.find('aside');
  if (!aside.exists()) return undefined;
  return aside.findAll('button').find((btn) => (btn.attributes('title') ?? '').includes(sessionId));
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
    expect(text).toContain('guard-demo');
    expect(wrapper.html()).toContain('/workspace/guard-demo');
    expect(text).toContain('Frontend Stage 4 Review');
    // AG-12: Sidebar shows mode label ('DEV') without hex ID; original session ID is in title tooltip
    const devSidebarBtn = findSidebarSession(wrapper, 'dev-01');
    expect(devSidebarBtn).toBeDefined();
    expect(devSidebarBtn?.text()).toContain('DEV');
    expect(devSidebarBtn?.text()).not.toContain('dev-01');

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
    // Expand Level 3 message thread accordion to inspect Scope Lock targets
    const msgAccordionBtn = findMainButton(wrapper, /메시지 타래 원문/);
    await msgAccordionBtn?.trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('web/src/components/**');

    // Approve message via DecisionSummaryCard CTA or MessageCard
    const approveBtn = findMainButton(wrapper, /승인 및 DEV로 전달|^\s*(승인|Approve)\s*$/i);
    expect(approveBtn).toBeDefined();
    await approveBtn?.trigger('click');
    await flushPromises();
    expect(api.approveMessage).toHaveBeenCalledWith('hnd-msg-1', undefined);

    // Open Reject modal & submit reason (modal may teleport to document.body)
    const rejectBtn = findMainButton(wrapper, /^\s*(반려|Reject)\s*$/i);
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

  it('TC-FE-UI-05: selects active session from sidebar, displays Scope Lock without /policy call, and resets DENY', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    const sessionBtn = findSidebarSession(wrapper, 'dev-01');
    expect(sessionBtn).toBeDefined();
    await sessionBtn?.trigger('click');
    await flushPromises();

    expect(api.getSessionPolicy).not.toHaveBeenCalled();
    expect(wrapper.find('main').text()).toContain('web/src/components/**');
    expect(wrapper.find('main').text()).toContain('lock-contract');

    const resetBtn = findMainButton(wrapper, /DENY 초기화/);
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

    const refBtn = wrapper
      .find('main')
      .findAll('button')
      .find((b) => b.text().includes('doc/spec.md') || b.text().includes('spec.md') || (b.attributes('title') ?? '').includes('doc/spec.md'));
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
        wantBadge: /승인 대기/,
      },
      {
        name: 'sent message',
        msg: makeMsg('m-sent', 'sent'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소', '답장', '질문'],
        wantBadge: /전달 완료/,
      },
      {
        name: 'rejected message',
        msg: makeMsg('m-rejected', 'rejected'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소', '답장', '질문'],
        wantBadge: /반려됨/,
      },
      {
        name: 'legacy delivered normalized to 전달 완료',
        msg: makeMsg('m-leg-del', 'delivered'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /전달 완료/,
      },
      {
        name: 'legacy queued normalized to 전달 완료',
        msg: makeMsg('m-leg-q', 'queued'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /전달 완료/,
      },
      {
        name: 'legacy in_progress normalized to 전달 완료',
        msg: makeMsg('m-leg-ip', 'in_progress'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /전달 완료/,
      },
      {
        name: 'legacy resolved normalized to 전달 완료',
        msg: makeMsg('m-leg-res', 'resolved'),
        wantButtons: ['삭제'],
        forbidButtons: ['승인', '반려', '완료 처리', '작업 취소'],
        wantBadge: /전달 완료/,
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

      // Stage 2: Level 3 메시지 타래 원문 is collapsed by default; expand to inspect MessageCard actions & badges
      const msgAccordion = findMainButton(wrapper, /메시지 타래 원문/);
      await msgAccordion?.trigger('click');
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

    // Stage 2: expand Level 3 메시지 타래 원문 accordion
    await findMainButton(wrapper, /메시지 타래 원문/)?.trigger('click');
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

    // FE-UI-03: 종료 -> closeThread 호출 (AG-6 단일 용어)
    const closeBtn = findMainButton(wrapper, /^\s*종료\s*$/);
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
    await findMainButton(wrapper, /진행 중/)?.trigger('click');
    await flushPromises();
    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();

    const reopenBtn = findMainButton(wrapper, /다시 열기/);
    expect(reopenBtn).toBeDefined();
    await reopenBtn?.trigger('click');
    await flushPromises();
    expect(api.reopenThread).toHaveBeenCalledWith('hnd-root-1');

    // FE-UI-06: 개별 메시지 삭제 모달 취소 -> deleteMessage 미호출 / 확인 -> deleteMessage 호출
    // Ensure Level 3 메시지 타래 원문 is expanded after reopen
    const expandAfterReopen = findMainButton(wrapper, /메시지 타래 원문.*펼치기/);
    if (expandAfterReopen) {
      await expandAfterReopen.trigger('click');
      await flushPromises();
    }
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

  it('TC-FE-UI-09: renders 3-Axis sidebar without compose/labels and shows unified glossary headings', async () => {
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
          activity_state: 'working',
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

    // Sidebar has 3-Axis: 핸드오프 / 활성 세션 / 설정(가드레일 정책) — NO "+ 새 메시지", NO "라벨"
    const aside = wrapper.find('aside');
    expect(aside.exists()).toBe(true);
    expect(aside.text()).toContain('핸드오프');
    expect(aside.text()).toContain('활성 세션');
    expect(aside.text()).toContain('가드레일 정책');
    expect(aside.text()).not.toContain('새 메시지');
    expect(aside.text()).not.toContain('라벨');

    const pendingBtn = findSidebarButton(wrapper, /^\s*승인 대기/);
    const openBtn = findSidebarButton(wrapper, /^\s*진행 중/);
    const closedBtn = findSidebarButton(wrapper, /^\s*종료됨/);
    expect(openBtn?.classes()).toContain('bg-surface-active');
    expect(pendingBtn?.classes()).not.toContain('bg-surface-active');
    expect(closedBtn?.classes()).not.toContain('bg-surface-active');

    // Individual active sessions appear in sidebar under 활성 세션
    // AG-22 DENY demotion: status dot reflects real-time WORKING/IDLE and red DENY N badge is omitted from sidebar
    const devSess = findSidebarSession(wrapper, 'dev-01');
    const testSess = findSidebarSession(wrapper, 'test-01');
    expect(devSess?.find('.bg-status-idle').exists()).toBe(true);
    expect(devSess?.find('.bg-status-blocked').exists()).toBe(false);
    expect(devSess?.text()).toContain('IDLE');
    expect(devSess?.text()).not.toContain('DENY 3');
    expect(testSess?.find('.bg-status-active.animate-pulse').exists()).toBe(true);

    // Thread list header shows unified title "진행 중" and AG-19 2-group board summary counts
    const { heading, containerText } = findListViewHeader(wrapper, '진행 중');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/진행 중.*개입 필요 1건 · 자율 진행 0건/);

    wrapper.unmount();
  });

  it('TC-FE-UI-10: applies inline mode filter chips while preserving current box and switches boxes cleanly', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Switch to 승인 대기 box first
    const pendingBtn = findSidebarButton(wrapper, /^\s*승인 대기/);
    expect(pendingBtn).toBeDefined();
    await pendingBtn?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '승인 대기').heading).toBeDefined();

    // Click inline DEV mode chip -> keeps box='pending_approval' and passes mode='dev'
    vi.mocked(api.listThreads).mockClear();
    const devChip = findModeChip(wrapper, 'DEV');
    expect(devChip).toBeDefined();
    await devChip?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(api.listThreads).toHaveBeenLastCalledWith(
      expect.objectContaining({ box: 'pending_approval', mode: 'dev' }),
    );
    expect(findListViewHeader(wrapper, '승인 대기').heading).toBeDefined();

    // Click 전체 chip -> resets mode filter while keeping box='pending_approval'
    vi.mocked(api.listThreads).mockClear();
    const allChip = findModeChip(wrapper, '전체');
    expect(allChip).toBeDefined();
    await allChip?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const resetCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(resetCall?.box).toBe('pending_approval');
    expect(resetCall?.mode).toBeUndefined();

    // Return to 진행 중
    vi.mocked(api.listThreads).mockClear();
    const openBtn = findSidebarButton(wrapper, /^\s*진행 중/);
    await openBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const openCall = vi.mocked(api.listThreads).mock.calls[0]?.[0];
    expect(openCall?.box).toBe('open');
    expect(openCall?.mode).toBeUndefined();
    expect(openBtn?.classes()).toContain('bg-surface-active');

    wrapper.unmount();
  });

  it('TC-FE-UI-11: navigates from SessionListPane to SessionDetailPane and back', async () => {
    vi.mocked(api.listSessions).mockResolvedValueOnce({
      sessions: [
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

    // Open 전체 세션 view
    await findSidebarButton(wrapper, /전체 세션/)?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('dev-01');
    expect(wrapper.find('main').text()).toContain('test-01');

    // Click dev-01 session card -> opens SessionDetailPane
    const devCard = wrapper
      .find('main')
      .findAll('[role="button"]')
      .find((el) => /dev-01/.test(el.text()));
    expect(devCard).toBeDefined();
    await devCard?.trigger('click');
    await flushPromises();

    expect(api.getSessionPolicy).not.toHaveBeenCalled();
    expect(wrapper.find('main').text()).toContain('web/src/components/**');
    expect(wrapper.find('main').text()).toContain('lock-contract');

    // Click back button inside <main> -> returns to 전체 세션
    const backBtn = findMainButton(wrapper, /전체 세션/);
    expect(backBtn).toBeDefined();
    await backBtn?.trigger('click');
    await flushPromises();

    expect(wrapper.find('main').text()).toContain('test-01');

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
    expect(findListViewHeader(wrapper, '진행 중').heading).toBeUndefined();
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
    const backBtn = findMainButton(wrapper, /진행 중/);
    expect(backBtn).toBeDefined();
    await backBtn?.trigger('click');
    await flushPromises();

    const { heading, containerText } = findListViewHeader(wrapper, '진행 중');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/진행 중.*개입 필요 1건 · 자율 진행 2건/);

    wrapper.unmount();
  });

  it('TC-FE-UI-13: renders empty thread list with zero count when mode filter returns no threads', async () => {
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

    const testChip = findModeChip(wrapper, 'TEST');
    expect(testChip).toBeDefined();
    await testChip?.trigger('click');
    await flushPromises();

    const { heading, containerText } = findListViewHeader(wrapper, '진행 중');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/진행 중.*개입 필요 0건 · 자율 진행 0건/);
    expect(wrapper.text()).not.toContain('Initial Thread');

    wrapper.unmount();
  });

  it('TC-FE-UI-14: navigates across all 3 axes (Handoffs, Sessions, Policies) with single active view', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. Thread detail -> click mailbox in sidebar -> returns to list view
    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '진행 중').heading).toBeUndefined();

    vi.mocked(api.listThreads).mockClear();
    await findSidebarButton(wrapper, /^\s*승인 대기/)?.trigger('click');
    await flushPromises();
    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(findListViewHeader(wrapper, '승인 대기').heading).toBeDefined();

    // 2. Session detail -> click 가드레일 정책 -> switches to PolicyCatalogPane
    await findSidebarSession(wrapper, 'dev-01')?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('web/src/components/**');

    await findSidebarButton(wrapper, /가드레일 정책/)?.trigger('click');
    await flushPromises();
    expect(api.getPolicies).toHaveBeenCalled();
    expect(wrapper.find('main').text()).toContain('guard-policy.yaml');

    // 3. Back to 진행 중
    vi.mocked(api.listThreads).mockClear();
    await findSidebarButton(wrapper, /^\s*진행 중/)?.trigger('click');
    await flushPromises();
    expect(api.listThreads).toHaveBeenCalledTimes(1);
    expect(findListViewHeader(wrapper, '진행 중').heading).toBeDefined();

    wrapper.unmount();
  });

  it('TC-FE-UI-15: shows empty state guidance when active sessions and counts are zero', async () => {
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
    expect(findSidebarButton(wrapper, /^\s*진행 중/)).toBeDefined();
    expect(pendingBtn).toBeDefined();
    const pendingCountEl = pendingBtn?.findAll('span').find((s) => s.text().trim() === '0');
    expect(pendingCountEl).toBeDefined();
    expect(pendingCountEl?.classes()).not.toContain('text-status-wait');
    expect(findSidebarButton(wrapper, /^\s*종료됨/)).toBeDefined();

    // Navigate to 전체 세션 -> displays guard run guidance
    await findSidebarButton(wrapper, /전체 세션/)?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('guard run');

    wrapper.unmount();
  });

  it('TC-FE-UI-16: recovers gracefully when mode filter API fails and subsequent mailbox click succeeds', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    vi.mocked(api.listThreads).mockRejectedValueOnce(new Error('network timeout'));
    const planChip = findModeChip(wrapper, 'PLAN');
    expect(planChip).toBeDefined();
    await planChip?.trigger('click');
    await flushPromises();

    expect(findListViewHeader(wrapper, '진행 중').heading).toBeDefined();

    vi.mocked(api.listThreads).mockClear();
    vi.mocked(api.listThreads).mockResolvedValueOnce({
      threads: [
        {
          root_id: 'hnd-root-recovered',
          subject: 'Recovered Thread',
          thread_status: 'open',
          latest_message_id: 'hnd-msg-recovered',
          latest_type: 'task',
          latest_status: 'sent',
          latest_from: { mode: 'plan', session_id: 'plan-01' },
          latest_to: { mode: 'dev', session_id: 'dev-01' },
          has_pending_approval: false,
          has_waiting_response: false,
          message_count: 1,
          updated_at: '2026-12-04T10:00:00Z',
        },
      ],
    });
    const openBtn = findSidebarButton(wrapper, /^\s*진행 중/);
    await openBtn?.trigger('click');
    await flushPromises();

    expect(api.listThreads).toHaveBeenCalledTimes(1);
    const { heading, containerText } = findListViewHeader(wrapper, '진행 중');
    expect(heading).toBeDefined();
    expect(containerText).toMatch(/진행 중.*개입 필요 0건 · 자율 진행 1건/);
    expect(wrapper.text()).toContain('Recovered Thread');
    expect(wrapper.text()).not.toContain('Frontend Stage 4 Review');

    wrapper.unmount();
  });

  it('TC-FE-UI-17: shows error banners on thread load failure and handles missing session with back navigation', async () => {
    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. Thread detail load failure
    vi.mocked(api.getThread).mockRejectedValueOnce(new Error('thread fetch failed'));
    await findButtonByText(wrapper, /Frontend Stage 4 Review/)?.trigger('click');
    await flushPromises();

    expect(wrapper.find('main').text()).toContain('thread fetch failed');
    expect(wrapper.find('main').text()).not.toContain('스레드를 선택하세요');
    const threadBackBtn = findMainButton(wrapper, /진행 중/);
    expect(threadBackBtn).toBeDefined();
    await threadBackBtn?.trigger('click');
    await flushPromises();
    expect(findListViewHeader(wrapper, '진행 중').heading).toBeDefined();

    // 2. Selected session disappears from sessions list -> shows missing-session notice and allows back
    await findSidebarSession(wrapper, 'dev-01')?.trigger('click');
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
    const missingBackBtn = findMainButton(wrapper, /전체 세션/);
    expect(missingBackBtn).toBeDefined();
    await missingBackBtn?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('guard run');

    wrapper.unmount();
  });
});
