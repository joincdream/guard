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
import MessageCard from './thread/MessageCard.vue';

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'hnd-ag14-msg1',
    root_id: 'hnd-ag14-root1',
    board_path: '.guard/board/hnd-ag14-root1.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-01' },
    to: { mode: 'dev', session_id: 'dev-01' },
    summary: 'AG-14 인라인 지시어 승인 테스트',
    status: 'pending_approval',
    created_at: '2026-12-16T01:00:00Z',
    updated_at: '2026-12-16T01:00:00Z',
    ...overrides,
  };
}

function makePreset(overrides: Partial<ApprovePreset> = {}): ApprovePreset {
  return {
    id: 'preset-plan-dev-1',
    from_mode: 'plan',
    to_mode: 'dev',
    comment: 'PLAN->DEV 기본 운영자 지시어',
    auto_apply: true,
    updated_at: '2026-12-16T01:00:00Z',
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-01',
    mode: 'DEV',
    state: 'ACTIVE',
    activity_state: 'idle',
    pid: 4321,
    workspace: '/workspace/guard-ag14',
    violation_count: 0,
    created_at: '2026-12-16T00:00:00Z',
    updated_at: '2026-12-16T01:00:00Z',
    events: [],
    ...overrides,
  };
}

describe('AG-14 Inline Directive Prefill & 1-Click Approve UX', () => {
  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('prefills matching auto_apply preset in MessageCard and approves in 1 click with comment', async () => {
    const msg = makeMessage();
    const defaultPreset = makePreset();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [defaultPreset],
      },
    });

    expect(wrapper.text()).toContain('PLAN->DEV 기본 운영자 지시어');
    const approveBtn = wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()));
    expect(approveBtn).toBeDefined();

    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toEqual([[msg.id, 'PLAN->DEV 기본 운영자 지시어', undefined]]);
    wrapper.unmount();
  });

  it('clears directive for one-time approval on [×], protects draft from SSE preset refresh (isDirty), and allows restore', async () => {
    const msg = makeMessage();
    const defaultPreset = makePreset();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [defaultPreset],
      },
    });

    // Click [×] (clear/exclude directive button) to clear directive for this approval only
    const clearBtn = wrapper
      .findAll('button')
      .find(
        (b) =>
          b.text().trim() === '×' ||
          /제외|비우|지우/.test(b.attributes('aria-label') ?? '') ||
          /제외|비우|지우/.test(b.attributes('title') ?? ''),
      );
    expect(clearBtn).toBeDefined();
    await clearBtn!.trigger('click');

    expect(wrapper.text()).not.toContain('PLAN->DEV 기본 운영자 지시어');
    expect(wrapper.text()).toContain('기본 복원');

    // Simulate SSE presets refresh -> must NOT overwrite user's cleared state because isDirty is true
    await wrapper.setProps({
      presets: [makePreset({ comment: 'SSE로 갱신된 기본 지시어', updated_at: '2026-12-16T02:00:00Z' })],
    });
    expect(wrapper.text()).not.toContain('SSE로 갱신된 기본 지시어');

    // Approve without comment
    const approveBtn = wrapper.findAll('button').find((b) => /^\s*승인\s*$/.test(b.text()));
    expect(approveBtn).toBeDefined();
    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve')?.[0]).toEqual([msg.id, undefined, undefined]);

    // Click 기본 복원 -> restores default directive
    const restoreBtn = wrapper.findAll('button').find((b) => b.text().includes('기본 복원'));
    expect(restoreBtn).toBeDefined();
    await restoreBtn!.trigger('click');
    expect(wrapper.text()).toContain('SSE로 갱신된 기본 지시어');

    wrapper.unmount();
  });

  it('supports inline editing, 2000-char validation, and saving as route default preset on approve', async () => {
    const msg = makeMessage();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [],
      },
    });

    const addBtn = wrapper.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'));
    expect(addBtn).toBeDefined();
    await addBtn!.trigger('click');

    const textarea = wrapper.find('textarea');
    // 1. >2000 chars blocks approval
    await textarea.setValue('가'.repeat(2001));
    const approveBtn1 = wrapper.findAll('button').find((b) => /승인/.test(b.text()));
    await approveBtn1!.trigger('click');
    expect(wrapper.emitted('approve')).toBeUndefined();
    expect(wrapper.text()).toMatch(/2000|2,000/);

    // 2. Valid text + saveAsDefault checkbox checked -> emits savePreset with auto_apply: true
    await textarea.setValue('  인라인 편집 후 기본값 저장  ');
    const checkbox = wrapper.find('input[type="checkbox"]');
    await checkbox.setValue(true);

    const approveBtn2 = wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()));
    expect(approveBtn2).toBeDefined();
    await approveBtn2!.trigger('click');

    expect(wrapper.emitted('approve')).toEqual([
      [
        msg.id,
        '인라인 편집 후 기본값 저장',
        {
          from_mode: 'plan',
          to_mode: 'dev',
          comment: '인라인 편집 후 기본값 저장',
          auto_apply: true,
        },
      ],
    ]);
    wrapper.unmount();
  });

  it('switches presets via [변경 ▾] dropdown and emits managePresets', async () => {
    const msg = makeMessage();
    const presets: ApprovePreset[] = [
      makePreset({ id: 'p-1', comment: '기본 지시어 A', auto_apply: true, updated_at: '2026-12-16T02:00:00Z' }),
      makePreset({ id: 'p-2', comment: '대체 지시어 B', auto_apply: false, updated_at: '2026-12-16T01:00:00Z' }),
    ];
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets,
      },
    });

    const pickerBtn = wrapper.findAll('button').find((b) => b.text().includes('변경'));
    expect(pickerBtn).toBeDefined();
    await pickerBtn!.trigger('click');

    const altBtn = wrapper.findAll('button').find((b) => b.text().includes('대체 지시어 B'));
    expect(altBtn).toBeDefined();
    await altBtn!.trigger('click');

    expect(wrapper.text()).toContain('대체 지시어 B');

    const approveBtn = wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()));
    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toEqual([[msg.id, '대체 지시어 B', undefined]]);

    // Re-open picker and click 프리셋 관리...
    await wrapper.findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    const manageBtn = wrapper.findAll('button').find((b) => b.text().includes('프리셋 관리'));
    expect(manageBtn).toBeDefined();
    await manageBtn!.trigger('click');
    expect(wrapper.emitted('managePresets')).toEqual([[msg]]);

    wrapper.unmount();
  });

  it('App.vue continues approval even if saveApprovePreset fails (non-blocking invariant)', async () => {
    const pendingMsg = makeMessage();
    const approvedMsg = makeMessage({ status: 'sent', approve_comment: '저장 실패해도 승인 진행' });

    const overview: OverviewResponse = {
      workspace_root: '/workspace/guard-ag14',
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

    const api: ApiClient = {
      getOverview: vi.fn().mockResolvedValue(overview),
      listThreads: vi.fn().mockResolvedValue({ threads: [threadSummary] }),
      getThread: vi
        .fn()
        .mockResolvedValueOnce(initialDetail)
        .mockResolvedValue({ ...initialDetail, messages: [approvedMsg] }),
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
      saveApprovePreset: vi.fn().mockRejectedValue(new Error('disk full')),
      deleteApprovePreset: vi.fn(),
      closeThread: vi.fn(),
      reopenThread: vi.fn(),
      deleteThread: vi.fn(),
      deleteMessage: vi.fn(),
      listSessions: vi.fn().mockResolvedValue({ sessions: [makeSession()] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/guard-ag14',
        policy_source: 'guard-policy.yaml',
        rules: [],
      }),
      resetViolations: vi.fn(),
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
    await threadRow!.trigger('click');
    await flushPromises();

    // Open inline editor, enter comment, check saveAsDefault, click approve
    const addBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('운영자 지시어 추가'));
    await addBtn!.trigger('click');
    await flushPromises();

    await wrapper.find('main textarea').setValue('저장 실패해도 승인 진행');
    await wrapper.find('main input[type="checkbox"]').setValue(true);
    await flushPromises();

    const approveBtn = wrapper.find('main').findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()));
    await approveBtn!.trigger('click');
    await flushPromises();

    expect(api.saveApprovePreset).toHaveBeenCalledTimes(1);
    expect(api.approveMessage).toHaveBeenCalledWith(pendingMsg.id, {
      comment: '저장 실패해도 승인 진행',
    });

    wrapper.unmount();
  });
});
