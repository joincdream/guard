import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  ApprovePreset,
  Message,
  OverviewResponse,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import ApproveModal from './thread/ApproveModal.vue';
import MessageCard from './thread/MessageCard.vue';

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'hnd-ag9-msg1',
    root_id: 'hnd-ag9-root1',
    board_path: '.guard/board/hnd-ag9-root1.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-01' },
    to: { mode: 'dev', session_id: 'dev-01' },
    summary: 'AG-9 코멘트 승인 테스트',
    status: 'pending_approval',
    created_at: '2026-12-11T10:00:00Z',
    updated_at: '2026-12-11T10:00:00Z',
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-01',
    mode: 'DEV',
    state: 'ACTIVE',
    activity_state: 'idle',
    pid: 1234,
    workspace: '/workspace/guard-ag9',
    violation_count: 0,
    created_at: '2026-12-11T09:00:00Z',
    updated_at: '2026-12-11T10:00:00Z',
    events: [],
    ...overrides,
  };
}

describe('AG-9 Approve Comment & Route Presets (MessageCard, ApproveModal, App/useThreadStore)', () => {
  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('MessageCard renders 2-button 승인/반려 footer, emits approve, and toggles approve_comment banner', async () => {
    const pendingMsg = makeMessage({ status: 'pending_approval' });
    const w1 = mount(MessageCard, {
      props: {
        message: pendingMsg,
        actionPendingId: null,
      },
    });

    const buttons = w1.findAll('button');
    const approveBtn = buttons.find((b) => /^\s*승인\s*$/.test(b.text()));
    const commentApproveBtn = buttons.find((b) => /코멘트 승인/.test(b.text()));
    const rejectBtn = buttons.find((b) => /^\s*반려\s*$/.test(b.text()));
    expect(approveBtn).toBeDefined();
    expect(commentApproveBtn).toBeUndefined();
    expect(rejectBtn).toBeDefined();

    // Without approve_comment -> banner not rendered
    expect(w1.text()).not.toContain('승인 코멘트');

    await approveBtn!.trigger('click');
    expect(w1.emitted('approve')).toEqual([[pendingMsg.id, undefined, undefined]]);
    w1.unmount();

    // With approve_comment -> banner rendered
    const approvedMsg = makeMessage({
      status: 'sent',
      approve_comment: '커버리지 80% 이상 확보 후 회신하세요',
    });
    const w2 = mount(MessageCard, {
      props: {
        message: approvedMsg,
        actionPendingId: null,
      },
    });
    expect(w2.text()).toContain('승인 코멘트');
    expect(w2.text()).toContain('커버리지 80% 이상 확보 후 회신하세요');
    w2.unmount();
  });

  it('ApproveModal trims comment, allows empty submit as undefined, and blocks >2000 chars', async () => {
    const msg = makeMessage();
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets: [],
        submitting: false,
      },
    });
    await flushPromises();

    const findSubmitBtn = () =>
      Array.from(document.body.querySelectorAll('button')).find((b) =>
        /승인 확정|승인/.test(b.textContent ?? ''),
      );

    // 1. Empty submit -> emits [id, undefined, undefined]
    const submitBtn1 = findSubmitBtn();
    expect(submitBtn1).toBeDefined();
    submitBtn1!.click();
    await flushPromises();
    expect(wrapper.emitted('submitApprove')?.[0]).toEqual([msg.id, undefined, undefined]);

    // 2. Trimmed comment submit
    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    expect(textarea).not.toBeNull();
    textarea.value = '   조건부 승인 지시   ';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    findSubmitBtn()!.click();
    await flushPromises();
    expect(wrapper.emitted('submitApprove')?.[1]).toEqual([msg.id, '조건부 승인 지시', undefined]);

    // 3. >2000 chars -> blocked with client validation error (no new emit)
    textarea.value = '가'.repeat(2001);
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    findSubmitBtn()!.click();
    await flushPromises();
    expect(wrapper.emitted('submitApprove')).toHaveLength(2);
    expect(document.body.textContent).toMatch(/2000|2,000/);

    wrapper.unmount();
  });

  it('ApproveModal resolves --to <sessionId> mode, sorts presets by route priority, appends on click, saves & deletes presets', async () => {
    // --to dev-01 message where to.mode is empty string
    const sessionTargetedMsg = makeMessage({
      from: { mode: 'plan', session_id: 'plan-01' },
      to: { mode: '', session_id: 'dev-01' },
    });

    const presets: ApprovePreset[] = [
      {
        id: 'p-all',
        from_mode: '*',
        to_mode: '*',
        comment: '공통 지시',
        auto_apply: false,
        updated_at: '2026-12-11T10:03:00Z',
      },
      {
        id: 'p-to-dev',
        from_mode: '*',
        to_mode: 'dev',
        comment: 'DEV 수신 지시',
        auto_apply: false,
        updated_at: '2026-12-11T10:02:00Z',
      },
      {
        id: 'p-plan-dev',
        from_mode: 'plan',
        to_mode: 'dev',
        comment: 'PLAN->DEV 정확 일치 지시',
        auto_apply: true,
        updated_at: '2026-12-11T10:01:00Z',
      },
      {
        id: 'p-other',
        from_mode: 'test',
        to_mode: 'review',
        comment: '다른 경로 프리셋',
        auto_apply: false,
        updated_at: '2026-12-11T10:04:00Z',
      },
    ];

    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: sessionTargetedMsg,
        sessions: [makeSession({ id: 'dev-01', mode: 'DEV' })],
        presets,
        submitting: false,
      },
    });
    await flushPromises();

    const bodyText = document.body.textContent ?? '';
    const idxExact = bodyText.indexOf('PLAN->DEV 정확 일치 지시');
    const idxToDev = bodyText.indexOf('DEV 수신 지시');
    const idxAll = bodyText.indexOf('공통 지시');
    expect(idxExact).toBeGreaterThanOrEqual(0);
    expect(idxToDev).toBeGreaterThan(idxExact);
    expect(idxAll).toBeGreaterThan(idxToDev);
    expect(bodyText).not.toContain('다른 경로 프리셋');

    // Click first preset -> fills textarea
    const presetButtons = Array.from(document.body.querySelectorAll('button'));
    const exactBtn = presetButtons.find((b) => b.textContent?.includes('PLAN->DEV 정확 일치 지시'));
    const toDevBtn = presetButtons.find((b) => b.textContent?.includes('DEV 수신 지시'));
    expect(exactBtn).toBeDefined();
    expect(toDevBtn).toBeDefined();

    exactBtn!.click();
    await flushPromises();
    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    expect(textarea.value).toBe('PLAN->DEV 정확 일치 지시');

    // Click second preset -> appends with newline
    toDevBtn!.click();
    await flushPromises();
    expect(textarea.value).toBe('PLAN->DEV 정확 일치 지시\nDEV 수신 지시');

    // Delete preset button emits deletePreset
    const deletePresetBtn = Array.from(document.body.querySelectorAll('button')).find(
      (b) => b.getAttribute('aria-label')?.includes('삭제') || b.textContent?.trim() === '×',
    );
    expect(deletePresetBtn).toBeDefined();
    deletePresetBtn!.click();
    await flushPromises();
    expect(wrapper.emitted('deletePreset')).toEqual([['p-plan-dev']]);

    // AG-14 v2 (HIGH-1): Save preset independently via [프리셋만 저장] with resolved plan->dev scope
    const checkbox = document.body.querySelector('input[type="checkbox"]') as HTMLInputElement;
    expect(checkbox).not.toBeNull();
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event('change', { bubbles: true }));
    await flushPromises();

    const savePresetBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /프리셋만 저장/.test(b.textContent ?? ''),
    );
    expect(savePresetBtn).toBeDefined();
    savePresetBtn!.click();
    await flushPromises();

    const savedPreset = wrapper.emitted('savePreset')?.[0]?.[0];
    expect(savedPreset).toMatchObject({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: 'PLAN->DEV 정확 일치 지시\nDEV 수신 지시',
      auto_apply: true,
    });

    // Approving via [이 지시어로 승인] submits comment cleanly without re-saving preset
    const submitBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /이 지시어로 승인|승인 확정/.test(b.textContent ?? ''),
    );
    expect(submitBtn).toBeDefined();
    submitBtn!.click();
    await flushPromises();

    const emitted = wrapper.emitted('submitApprove')?.[0];
    expect(emitted).toBeDefined();
    expect(emitted?.[0]).toBe(sessionTargetedMsg.id);
    expect(emitted?.[1]).toBe('PLAN->DEV 정확 일치 지시\nDEV 수신 지시');
    expect(emitted?.[2]).toBeUndefined();

    wrapper.unmount();
  });

  it('App.vue + useThreadStore submits commented approval, saves preset, and renders approve_comment banner', async () => {
    const pendingMsg = makeMessage({ status: 'pending_approval' });
    const approvedMsg = makeMessage({
      status: 'sent',
      approve_comment: '통합 테스트 통과 후 머지',
    });

    const overview: OverviewResponse = {
      workspace_root: '/workspace/guard-ag9',
      active_sessions: 1,
      blocked_sessions: 0,
      pending_approval_count: 1,
      active_threads_count: 1,
      closed_threads_count: 0,
      status_counts: { pending_approval: 1 },
    };
    const threadSummary: ThreadSummary = {
      root_id: pendingMsg.root_id,
      subject: pendingMsg.summary,
      thread_status: 'open',
      latest_message_id: pendingMsg.id,
      latest_type: pendingMsg.type,
      latest_status: pendingMsg.status,
      latest_from: pendingMsg.from,
      latest_to: pendingMsg.to,
      has_pending_approval: true,
      has_waiting_response: false,
      message_count: 1,
      updated_at: pendingMsg.updated_at,
    };
    const initialDetail: ThreadDetailResponse = {
      root_id: pendingMsg.root_id,
      subject: pendingMsg.summary,
      thread_status: 'open',
      board_path: pendingMsg.board_path,
      board_markdown: '# Board',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [pendingMsg],
    };
    const refreshedDetail: ThreadDetailResponse = {
      ...initialDetail,
      messages: [approvedMsg],
    };

    const api: ApiClient = {
      getOverview: vi.fn().mockResolvedValue(overview),
      listThreads: vi.fn().mockResolvedValue({ threads: [threadSummary] }),
      getThread: vi.fn().mockResolvedValueOnce(initialDetail).mockResolvedValue(refreshedDetail),
      sendMessage: vi.fn(),
      approveMessage: vi.fn().mockResolvedValue({
        message: approvedMsg,
        session_id: 'dev-01',
        scope_locked: false,
        buffered: false,
        pushed: true,
      }),
      rejectMessage: vi.fn(),
      listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
      saveApprovePreset: vi.fn().mockResolvedValue({
        id: 'preset-new',
        from_mode: 'plan',
        to_mode: 'dev',
        comment: '통합 테스트 통과 후 머지',
        auto_apply: true,
        updated_at: '2026-12-11T10:05:00Z',
      }),
      deleteApprovePreset: vi.fn().mockResolvedValue({ deleted_id: 'preset-new' }),
      closeThread: vi.fn(),
      reopenThread: vi.fn(),
      deleteThread: vi.fn(),
      deleteMessage: vi.fn(),
      listSessions: vi.fn().mockResolvedValue({ sessions: [makeSession()] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/guard-ag9',
        policy_source: 'guard-policy.yaml',
        rules: [],
      }),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/guard-ag9',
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
    const events: EventStreamClient = { connect: vi.fn(() => vi.fn()) };
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    // Open thread detail
    const threadRow = wrapper.find('main').findAll('button').find((b) => b.text().includes(pendingMsg.summary));
    expect(threadRow).toBeDefined();
    await threadRow!.trigger('click');
    await flushPromises();

    // Stage 2: inline directive textarea is directly visible inside DecisionSummaryCard
    const textarea = wrapper.find('main textarea').element as HTMLTextAreaElement;
    expect(textarea).not.toBeNull();
    textarea.value = '통합 테스트 통과 후 머지';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    const checkbox = wrapper.find('main input[type="checkbox"]').element as HTMLInputElement;
    checkbox.checked = true;
    checkbox.dispatchEvent(new Event('change', { bubbles: true }));
    await flushPromises();

    const approveBtn = wrapper
      .find('main')
      .findAll('button')
      .find((b) => /승인 및 DEV로 전달|승인 \(지시어 포함\)/.test(b.text()));
    expect(approveBtn).toBeDefined();
    await approveBtn!.trigger('click');
    await flushPromises();

    expect(api.saveApprovePreset).toHaveBeenCalledWith({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '통합 테스트 통과 후 머지',
      auto_apply: true,
    });
    expect(api.approveMessage).toHaveBeenCalledWith(pendingMsg.id, {
      comment: '통합 테스트 통과 후 머지',
    });
    // Expand Level 3 메시지 타래 원문 to inspect rendered approve_comment banner
    const msgAccordion = wrapper.find('main').findAll('button').find((b) => b.text().includes('메시지 타래 원문'));
    await msgAccordion?.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('승인 코멘트');
    expect(wrapper.find('main').text()).toContain('통합 테스트 통과 후 머지');

    wrapper.unmount();
  });
});
