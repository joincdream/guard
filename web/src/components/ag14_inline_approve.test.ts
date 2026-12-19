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
import { useLogStore } from '../stores/useLogStore';
import { createFrontendLogger } from '../logging/logger';
import ApproveModal from './thread/ApproveModal.vue';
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

function createAppFixture(
  pendingMsg: Message = makeMessage(),
  apiOverrides: Partial<ApiClient> = {},
): {
  pendingMsg: Message;
  detail: ThreadDetailResponse;
  api: ApiClient;
  events: EventStreamClient;
} {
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
  const detail: ThreadDetailResponse = {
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
    getThread: vi.fn().mockResolvedValue(detail),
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
    listSessions: vi.fn().mockResolvedValue({ sessions: [makeSession()] }),
    getSessionPolicy: vi.fn(),
    getPolicies: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag14',
      policy_source: 'guard-policy.yaml',
      rules: [],
    }),
    getTrustPolicy: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag14',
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
    ...apiOverrides,
  };
  const events: EventStreamClient = { connect: vi.fn(() => vi.fn()) };
  return { pendingMsg, detail, api, events };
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
    const { detail, api, events } = createAppFixture(pendingMsg, {
      approveMessage: vi.fn().mockResolvedValue({
        message: approvedMsg,
        session_id: 'dev-01',
        scope_locked: false,
        buffered: false,
        pushed: true,
      }),
      saveApprovePreset: vi.fn().mockRejectedValue(new Error('disk full')),
    });
    api.getThread = vi
      .fn()
      .mockResolvedValueOnce(detail)
      .mockResolvedValue({ ...detail, messages: [approvedMsg] });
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

  // =========================================================================
  // AG-14 v2 QA Tests (HIGH-1, HIGH-2, MEDIUM-1, MEDIUM-2, Minor Notes 1 & 2)
  // =========================================================================

  it('HIGH-2: cancelEditing atomically restores draftComment, selectedPresetId, saveAsDefault, and isDirty (no savePreset leak & SSE resumes)', async () => {
    const msg = makeMessage();
    const defaultPreset = makePreset({ id: 'p-default', comment: '원본 기본 지시어', auto_apply: true });
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [defaultPreset],
      },
    });

    // Enter edit mode, mutate text AND check saveAsDefault
    const editBtn = wrapper.findAll('button').find((b) => b.text().trim() === '편집');
    expect(editBtn).toBeDefined();
    await editBtn!.trigger('click');

    await wrapper.find('textarea').setValue('취소할 임시 문구');
    const checkbox = wrapper.find('input[type="checkbox"]');
    expect(checkbox.exists()).toBe(true);
    await checkbox.setValue(true);

    // Click [취소]
    const cancelBtn = wrapper.findAll('button').find((b) => b.text().trim() === '취소');
    expect(cancelBtn).toBeDefined();
    await cancelBtn!.trigger('click');

    // Verify full state restore: original text, no '기본 저장 예정' badge, edit textarea closed
    expect(wrapper.find('textarea').exists()).toBe(false);
    expect(wrapper.text()).toContain('원본 기본 지시어');
    expect(wrapper.text()).not.toContain('취소할 임시 문구');
    expect(wrapper.text()).not.toContain('기본 저장 예정');

    // Verify isDirty was restored to false: SSE preset refresh MUST now update the displayed default!
    await wrapper.setProps({
      presets: [makePreset({ id: 'p-default', comment: 'SSE 갱신 기본 지시어', updated_at: '2026-12-16T05:00:00Z' })],
    });
    expect(wrapper.text()).toContain('SSE 갱신 기본 지시어');

    // Approving now MUST NOT leak savePreset
    const approveBtn = wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()));
    expect(approveBtn).toBeDefined();
    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toEqual([[msg.id, 'SSE 갱신 기본 지시어', undefined]]);

    wrapper.unmount();
  });

  it('HIGH-2 edge: cancelEditing restores both empty initial state and previously applied dirty+saveAsDefault state', async () => {
    // 1. From empty state -> type + check saveAsDefault -> cancel -> returns to empty & approves without savePreset
    const msg = makeMessage();
    const wEmpty = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [],
      },
    });
    await wEmpty.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');
    await wEmpty.find('textarea').setValue('임시 입력');
    await wEmpty.find('input[type="checkbox"]').setValue(true);
    await wEmpty.findAll('button').find((b) => b.text().trim() === '취소')!.trigger('click');

    expect(wEmpty.find('textarea').exists()).toBe(false);
    expect(wEmpty.text()).toContain('운영자 지시어 추가');
    expect(wEmpty.text()).not.toContain('기본 저장 예정');

    const approveEmptyBtn = wEmpty.findAll('button').find((b) => /^\s*승인\s*$/.test(b.text()));
    expect(approveEmptyBtn).toBeDefined();
    await approveEmptyBtn!.trigger('click');
    expect(wEmpty.emitted('approve')).toEqual([[msg.id, undefined, undefined]]);
    wEmpty.unmount();

    // 2. From applied dirty state (saveAsDefault=true) -> re-edit & uncheck -> cancel -> restores v1 + saveAsDefault=true
    const wDirty = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [],
      },
    });
    await wDirty.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');
    await wDirty.find('textarea').setValue('확정된 초안 v1');
    await wDirty.find('input[type="checkbox"]').setValue(true);
    await wDirty.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    expect(wDirty.text()).toContain('확정된 초안 v1');
    expect(wDirty.text()).toContain('기본 저장 예정');

    // Re-enter edit, alter text & uncheck, then cancel
    await wDirty.findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wDirty.find('textarea').setValue('취소될 초안 v2');
    await wDirty.find('input[type="checkbox"]').setValue(false);
    await wDirty.findAll('button').find((b) => b.text().trim() === '취소')!.trigger('click');

    expect(wDirty.text()).toContain('확정된 초안 v1');
    expect(wDirty.text()).toContain('기본 저장 예정');

    await wDirty.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()))!.trigger('click');
    expect(wDirty.emitted('approve')).toEqual([
      [
        msg.id,
        '확정된 초안 v1',
        { from_mode: 'plan', to_mode: 'dev', comment: '확정된 초안 v1', auto_apply: true },
      ],
    ]);
    wDirty.unmount();
  });

  it('HIGH-2 edge: clearing text to whitespace while saveAsDefault checked does not leak empty savePreset, and emoji 2000-rune boundary is respected', async () => {
    const msg = makeMessage();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [],
      },
    });

    await wrapper.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');

    // 1. Whitespace + saveAsDefault checked + [적용] -> must not emit savePreset on approve
    await wrapper.find('textarea').setValue('   ');
    await wrapper.find('input[type="checkbox"]').setValue(true);
    await wrapper.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    expect(wrapper.text()).not.toContain('기본 저장 예정');

    const approveBlankBtn = wrapper.findAll('button').find((b) => /^\s*승인\s*$/.test(b.text()));
    expect(approveBlankBtn).toBeDefined();
    await approveBlankBtn!.trigger('click');
    expect(wrapper.emitted('approve')?.[0]).toEqual([msg.id, undefined, undefined]);

    // 2. Surrogate-pair emoji boundary: 2000 emojis (UTF-16 length=4000, rune length=2000) MUST be valid; 2001 MUST be blocked
    await wrapper.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');
    const emoji2001 = '🚀'.repeat(2001);
    await wrapper.find('textarea').setValue(emoji2001);
    await wrapper.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    // Must stay in edit mode with validation error
    expect(wrapper.find('textarea').exists()).toBe(true);
    expect(wrapper.text()).toMatch(/2000|2,000/);

    const emoji2000 = '🚀'.repeat(2000);
    await wrapper.find('textarea').setValue(emoji2000);
    await wrapper.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    expect(wrapper.find('textarea').exists()).toBe(false);

    await wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()))!.trigger('click');
    expect(wrapper.emitted('approve')?.[1]).toEqual([msg.id, emoji2000, undefined]);

    wrapper.unmount();
  });

  it('HIGH-2 & MEDIUM-1: disables inline saveAsDefault checkbox on non-concrete (*) routes with guidance and double-defends approve', async () => {
    const wildcardCases = [
      { name: 'from=* -> review', msg: makeMessage({ from: { mode: '' }, to: { mode: 'review' } }) },
      { name: 'plan -> to=*', msg: makeMessage({ from: { mode: 'plan' }, to: { mode: '', session_id: 'offline-sess' } }) },
      { name: '* -> *', msg: makeMessage({ from: { mode: '' }, to: { mode: '' } }) },
    ];

    for (const tc of wildcardCases) {
      const wrapper = mount(MessageCard, {
        props: {
          message: tc.msg,
          actionPendingId: null,
          sessions: [],
          presets: [],
        },
      });

      await wrapper.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');
      const checkbox = wrapper.find('input[type="checkbox"]');
      expect(checkbox.exists(), tc.name).toBe(true);
      expect((checkbox.element as HTMLInputElement).disabled, tc.name).toBe(true);
      expect(wrapper.text(), tc.name).toMatch(/프리셋 관리/);

      // Even if DOM value is forced and approve clicked, savePreset MUST be undefined
      await wrapper.find('textarea').setValue('와일드카드 테스트 지시어');
      (checkbox.element as HTMLInputElement).disabled = false;
      await checkbox.setValue(true);

      const approveBtn = wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()));
      expect(approveBtn, tc.name).toBeDefined();
      await approveBtn!.trigger('click');
      expect(wrapper.emitted('approve'), tc.name).toEqual([[tc.msg.id, '와일드카드 테스트 지시어', undefined]]);
      wrapper.unmount();
    }

    // Concrete route displays explicit delayed-save + Vault-common label
    const concreteWrapper = mount(MessageCard, {
      props: {
        message: makeMessage({ from: { mode: 'plan' }, to: { mode: 'review' } }),
        actionPendingId: null,
        sessions: [],
        presets: [],
      },
    });
    await concreteWrapper.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');
    const concreteCheckbox = concreteWrapper.find('input[type="checkbox"]');
    // Empty draft keeps checkbox disabled until text is entered; entering text enables it on concrete route
    await concreteWrapper.find('textarea').setValue('확정 경로 테스트 지시어');
    expect((concreteCheckbox.element as HTMLInputElement).disabled).toBe(false);
    expect(concreteWrapper.text()).toContain('승인 시 이 경로(PLAN → REVIEW) 기본 지시어로 함께 저장');
    expect(concreteWrapper.text()).toContain('Vault');
    concreteWrapper.unmount();
  });

  it('MEDIUM-2: shows [프리셋 관리] when 0 presets and renders unified 2-section dropdown in both filled and empty states', async () => {
    const msg = makeMessage();

    // 1. 0 presets -> [프리셋 관리] button visible directly in empty bar
    const wZero = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [],
      },
    });
    const manageBtn = wZero.findAll('button').find((b) => b.text().includes('프리셋 관리'));
    expect(manageBtn).toBeDefined();
    expect(wZero.findAll('button').find((b) => b.text().includes('프리셋 ▾'))).toBeUndefined();
    await manageBtn!.trigger('click');
    expect(wZero.emitted('managePresets')).toEqual([[msg]]);
    wZero.unmount();

    // 2. Both matched and other-route presets -> 2 sections shown in [변경 ▾] AND [프리셋 ▾]
    const mixedPresets: ApprovePreset[] = [
      makePreset({ id: 'p-exact', from_mode: 'plan', to_mode: 'dev', comment: '매칭 기본', auto_apply: true }),
      makePreset({ id: 'p-other', from_mode: 'test', to_mode: 'review', comment: '타경로 지시어', auto_apply: true }),
    ];
    const wMixed = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: mixedPresets,
      },
    });

    // Filled state dropdown ([변경 ▾])
    await wMixed.findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    expect(wMixed.text()).toContain('현재 경로 매칭');
    expect(wMixed.text()).toContain('다른 경로 프리셋');
    expect(wMixed.text()).toContain('매칭 기본');
    expect(wMixed.text()).toContain('타경로 지시어');
    expect(wMixed.text()).toContain('프리셋 관리');

    // Select other-route preset from dropdown
    await wMixed.findAll('button').find((b) => b.text().includes('타경로 지시어'))!.trigger('click');
    expect(wMixed.text()).toContain('타경로 지시어');

    // Clear with [×] -> empty state dropdown ([프리셋 ▾]) must ALSO show both sections
    const clearBtn = wMixed
      .findAll('button')
      .find((b) => b.text().trim() === '×' || /제외|비우|지우/.test(b.attributes('title') ?? ''));
    expect(clearBtn).toBeDefined();
    await clearBtn!.trigger('click');

    const emptyPickerBtn = wMixed.findAll('button').find((b) => b.text().includes('프리셋'));
    expect(emptyPickerBtn).toBeDefined();
    await emptyPickerBtn!.trigger('click');
    expect(wMixed.text()).toContain('현재 경로 매칭');
    expect(wMixed.text()).toContain('다른 경로 프리셋');
    expect(wMixed.text()).toContain('매칭 기본');
    expect(wMixed.text()).toContain('타경로 지시어');
    wMixed.unmount();

    // 3. Only other-route presets (0 matched) -> shows '다른 경로 프리셋' without empty '현재 경로 매칭'
    const wOtherOnly = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [makePreset({ id: 'p-only-other', from_mode: 'test', to_mode: 'review', comment: '오직 타경로' })],
      },
    });
    const otherPickerBtn = wOtherOnly.findAll('button').find((b) => b.text().includes('프리셋'));
    await otherPickerBtn!.trigger('click');
    expect(wOtherOnly.text()).not.toContain('현재 경로 매칭');
    expect(wOtherOnly.text()).toContain('다른 경로 프리셋');
    expect(wOtherOnly.text()).toContain('오직 타경로');
    wOtherOnly.unmount();
  });

  it('HIGH-1, MEDIUM-1 & Minor Note 2: ApproveModal provides independent savePreset, 1-click default toggle, single save CTA, validation, and hides approve when non-pending', async () => {
    const msg = makeMessage({ status: 'pending_approval' });
    const presets: ApprovePreset[] = [
      makePreset({ id: 'p-1', from_mode: 'plan', to_mode: 'dev', comment: '기존 기본', auto_apply: true, updated_at: '2026-12-16T02:00:00Z' }),
      makePreset({ id: 'p-2', from_mode: 'plan', to_mode: 'dev', comment: '비기본 후보', auto_apply: false, updated_at: '2026-12-16T01:00:00Z' }),
    ];

    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets,
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    // 1. Title & global Vault notice
    const bodyText = document.body.textContent ?? '';
    expect(bodyText).toContain('승인 지시어 프리셋 관리');
    expect(bodyText).toContain('모든 프로젝트(Vault)에 공통 적용');

    // 2. Single save CTA in footer (no duplicate '프리셋 저장' button)
    const saveButtons = Array.from(document.body.querySelectorAll('button')).filter((b) =>
      /프리셋.*저장/.test(b.textContent ?? ''),
    );
    expect(saveButtons).toHaveLength(1);
    expect(saveButtons[0]!.textContent).toContain('프리셋만 저장');

    // 3. 1-click [기본 해제] & [기본 지정] toggles emit savePreset WITHOUT submitApprove or close
    const unsetBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 해제'),
    );
    const setDefaultBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 지정'),
    );
    expect(unsetBtn).toBeDefined();
    expect(setDefaultBtn).toBeDefined();

    unsetBtn!.click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')?.[0]).toEqual([
      { from_mode: 'plan', to_mode: 'dev', comment: '기존 기본', auto_apply: false },
    ]);
    expect(wrapper.emitted('submitApprove')).toBeUndefined();
    expect(wrapper.emitted('close')).toBeUndefined();

    setDefaultBtn!.click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')?.[1]).toEqual([
      { from_mode: 'plan', to_mode: 'dev', comment: '비기본 후보', auto_apply: true },
    ]);
    expect(wrapper.emitted('submitApprove')).toBeUndefined();
    expect(wrapper.emitted('close')).toBeUndefined();

    // 4. Empty comment disables and blocks [프리셋만 저장]
    const saveOnlyBtn = saveButtons[0] as HTMLButtonElement;
    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '   ';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    expect(saveOnlyBtn.disabled).toBe(true);
    saveOnlyBtn.click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')).toHaveLength(2);

    // 5. >2000 emojis blocked, 2000 emojis allowed for [프리셋만 저장]
    textarea.value = '🚀'.repeat(2001);
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    saveOnlyBtn.click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')).toHaveLength(2);
    expect(document.body.textContent).toMatch(/2000|2,000/);

    textarea.value = '  새 독립 프리셋  ';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    saveOnlyBtn.click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')?.[2]?.[0]).toMatchObject({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '새 독립 프리셋',
      auto_apply: true,
    });
    expect(wrapper.emitted('submitApprove')).toBeUndefined();
    expect(wrapper.emitted('close')).toBeUndefined();

    // 6. savingPreset=true disables save CTA & toggle buttons
    await wrapper.setProps({ savingPreset: true });
    await flushPromises();
    expect((saveOnlyBtn as HTMLButtonElement).disabled).toBe(true);
    const disabledUnset = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 해제'),
    ) as HTMLButtonElement | undefined;
    expect(disabledUnset?.disabled).toBe(true);

    // 7. Non-pending targetMessage hides [이 지시어로 승인] button
    await wrapper.setProps({ targetMessage: makeMessage({ status: 'sent' }), savingPreset: false });
    await flushPromises();
    const approveInModalBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /이 지시어로 승인|승인 확정/.test(b.textContent ?? ''),
    );
    expect(approveInModalBtn).toBeUndefined();

    wrapper.unmount();
  });

  it('HIGH-1 & Minor Note 1 (App.vue): manages presets independently via modal (save only, 1-click default swap with single badge, error keeps modal open)', async () => {
    const pendingMsg = makeMessage();
    const initialPresets: ApprovePreset[] = [
      makePreset({ id: 'p-1', from_mode: 'plan', to_mode: 'dev', comment: '기존 기본 A', auto_apply: true, updated_at: '2026-12-16T02:00:00Z' }),
      makePreset({ id: 'p-2', from_mode: 'plan', to_mode: 'dev', comment: '대체 후보 B', auto_apply: false, updated_at: '2026-12-16T01:00:00Z' }),
    ];
    let serverPresets = initialPresets.map((p) => ({ ...p }));

    const { api, events } = createAppFixture(pendingMsg, {
      listApprovePresets: vi.fn().mockImplementation(async () => ({
        presets: serverPresets.map((p) => ({ ...p })),
      })),
      saveApprovePreset: vi.fn().mockImplementation(async (req) => {
        const fromMode = req.from_mode || '*';
        const toMode = req.to_mode || '*';
        const autoApply = req.auto_apply ?? true;
        if (autoApply) {
          serverPresets = serverPresets.map((p) =>
            p.from_mode === fromMode && p.to_mode === toMode ? { ...p, auto_apply: false } : p,
          );
        }
        const existing = serverPresets.find(
          (p) => p.from_mode === fromMode && p.to_mode === toMode && p.comment === req.comment,
        );
        if (existing) {
          existing.auto_apply = autoApply;
          existing.updated_at = '2026-12-16T05:00:00Z';
          return { ...existing };
        }
        const created: ApprovePreset = {
          id: `p-new-${serverPresets.length + 1}`,
          from_mode: fromMode,
          to_mode: toMode,
          comment: req.comment,
          auto_apply: autoApply,
          updated_at: '2026-12-16T06:00:00Z',
        };
        serverPresets = [created, ...serverPresets];
        return { ...created };
      }),
    });
    const logger = createFrontendLogger();
    setStoreDependencies({ api, events, logger });

    const pinia = createPinia();
    const logStore = useLogStore(pinia);
    logStore.attachToLogger(logger);

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [pinia] },
    });
    await flushPromises();

    // Open thread detail
    await wrapper.find('main').findAll('button').find((b) => b.text().includes(pendingMsg.summary))!.trigger('click');
    await flushPromises();

    // Open preset manager modal via [변경 ▾] -> [프리셋 관리...]
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('프리셋 관리'))!.trigger('click');
    await flushPromises();

    const modal = () => document.body.querySelector('[role="dialog"]');
    expect(modal()).not.toBeNull();
    expect(modal()!.textContent).toContain('승인 지시어 프리셋 관리');

    // 1. Click [기본 지정] on p-2 -> calls saveApprovePreset without approveMessage, keeps modal open, only 1 [기본] badge
    const setDefBtn = Array.from(modal()!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 지정'),
    );
    expect(setDefBtn).toBeDefined();
    setDefBtn!.click();
    await flushPromises();

    expect(api.approveMessage).not.toHaveBeenCalled();
    expect(api.saveApprovePreset).toHaveBeenCalledWith({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '대체 후보 B',
      auto_apply: true,
    });
    expect(modal()).not.toBeNull();
    // Single [기본] invariant: exactly one '기본 해제' button (for the single active default) and one '기본 지정' button
    const unsetBtnsAfter = Array.from(modal()!.querySelectorAll('button')).filter((b) =>
      b.textContent?.includes('기본 해제'),
    );
    const setBtnsAfter = Array.from(modal()!.querySelectorAll('button')).filter((b) =>
      b.textContent?.includes('기본 지정'),
    );
    expect(unsetBtnsAfter).toHaveLength(1);
    expect(setBtnsAfter).toHaveLength(1);

    // 2. Click [프리셋만 저장] with new text -> saves preset, keeps modal open, does not approve, shows toast
    const textarea = modal()!.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '승인 없이 저장한 신규 프리셋';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveOnlyBtn = Array.from(modal()!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    expect(saveOnlyBtn).toBeDefined();
    saveOnlyBtn!.click();
    await flushPromises();

    expect(api.approveMessage).not.toHaveBeenCalled();
    expect(api.saveApprovePreset).toHaveBeenLastCalledWith(
      expect.objectContaining({ comment: '승인 없이 저장한 신규 프리셋' }),
    );
    expect(modal()).not.toBeNull();
    expect(logStore.toasts.some((t) => t.level === 'success')).toBe(true);

    // 3. API error on saveApprovePreset -> error toast shown, modal stays open, button re-enabled
    vi.mocked(api.saveApprovePreset).mockRejectedValueOnce(new Error('permission denied'));
    textarea.value = '실패 테스트 프리셋';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    saveOnlyBtn!.click();
    await flushPromises();

    expect(modal()).not.toBeNull();
    expect((saveOnlyBtn as HTMLButtonElement).disabled).toBe(false);
    expect(logStore.toasts.some((t) => t.level === 'error')).toBe(true);

    wrapper.unmount();
  });

  // =========================================================================
  // Adversarial QA Edge & Boundary Probes (Active Defect Hunting)
  // =========================================================================

  it('QA-PROBE-1: selecting another preset from [변경 ▾] or clearing with [×] after saveAsDefault=true MUST clear saveAsDefault', async () => {
    const msg = makeMessage();
    const presets: ApprovePreset[] = [
      makePreset({ id: 'p-1', from_mode: 'plan', to_mode: 'dev', comment: '기본 A', auto_apply: true }),
      makePreset({ id: 'p-other', from_mode: 'test', to_mode: 'review', comment: '타경로 프리셋 Z', auto_apply: false }),
    ];
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets,
      },
    });

    // Step 1: Edit + check saveAsDefault + [적용]
    await wrapper.findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wrapper.find('textarea').setValue('커스텀 저장 예정');
    await wrapper.find('input[type="checkbox"]').setValue(true);
    await wrapper.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    expect(wrapper.text()).toContain('기본 저장 예정');

    // Step 2: Pick an existing other-route preset from [변경 ▾] -> saveAsDefault MUST reset to false!
    await wrapper.findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    await wrapper.findAll('button').find((b) => b.text().includes('타경로 프리셋 Z'))!.trigger('click');
    expect(wrapper.text()).not.toContain('기본 저장 예정');

    await wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()))!.trigger('click');
    expect(wrapper.emitted('approve')?.[0]).toEqual([msg.id, '타경로 프리셋 Z', undefined]);

    // Step 3: Set saveAsDefault=true again -> click [×] clear -> click [기본 복원] -> saveAsDefault MUST be false!
    await wrapper.findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wrapper.find('textarea').setValue('또 다른 저장 예정');
    await wrapper.find('input[type="checkbox"]').setValue(true);
    await wrapper.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    expect(wrapper.text()).toContain('기본 저장 예정');

    const clearBtn = wrapper
      .findAll('button')
      .find((b) => b.text().trim() === '×' || /제외|비우|지우/.test(b.attributes('title') ?? ''));
    await clearBtn!.trigger('click');
    await wrapper.findAll('button').find((b) => b.text().includes('기본 복원'))!.trigger('click');
    expect(wrapper.text()).not.toContain('기본 저장 예정');

    await wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()))!.trigger('click');
    expect(wrapper.emitted('approve')?.[1]).toEqual([msg.id, '기본 A', undefined]);

    wrapper.unmount();
  });

  it('QA-PROBE-2: SSE presets refresh during active inline editing does NOT clobber open textarea, and trimmed 2000-char boundary passes', async () => {
    const msg = makeMessage();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [makePreset({ id: 'p-1', comment: '초기 기본값', auto_apply: true })],
      },
    });

    await wrapper.findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wrapper.find('textarea').setValue('사용자가 작성 중인 텍스트');

    // SSE pushes updated preset while user is still typing in textarea
    await wrapper.setProps({
      presets: [makePreset({ id: 'p-1', comment: 'SSE 외부 갱신값', updated_at: '2026-12-16T09:00:00Z' })],
    });
    expect((wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('사용자가 작성 중인 텍스트');

    // Padded 2000-rune string (raw=2004, trimmed=2000) MUST pass validation
    const padded2000 = `  ${'가'.repeat(2000)}  `;
    await wrapper.find('textarea').setValue(padded2000);
    await wrapper.findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    expect(wrapper.find('textarea').exists()).toBe(false);

    await wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()))!.trigger('click');
    expect(wrapper.emitted('approve')?.[0]).toEqual([msg.id, '가'.repeat(2000), undefined]);

    wrapper.unmount();
  });

  it('QA-PROBE-3: switching message.id while editing resets edit mode, saveAsDefault, and loads new route preset', async () => {
    const msg1 = makeMessage({ id: 'msg-1', from: { mode: 'plan' }, to: { mode: 'dev' } });
    const msg2 = makeMessage({ id: 'msg-2', from: { mode: 'dev' }, to: { mode: 'test' } });
    const presets: ApprovePreset[] = [
      makePreset({ id: 'p-1', from_mode: 'plan', to_mode: 'dev', comment: 'PLAN->DEV 기본', auto_apply: true }),
      makePreset({ id: 'p-2', from_mode: 'dev', to_mode: 'test', comment: 'DEV->TEST 기본', auto_apply: true }),
    ];

    const wrapper = mount(MessageCard, {
      props: {
        message: msg1,
        actionPendingId: null,
        sessions: [makeSession()],
        presets,
      },
    });

    await wrapper.findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wrapper.find('textarea').setValue('msg-1 임시 편집');
    await wrapper.find('input[type="checkbox"]').setValue(true);

    // Switch prop to msg-2
    await wrapper.setProps({ message: msg2 });
    expect(wrapper.find('textarea').exists()).toBe(false);
    expect(wrapper.text()).toContain('DEV->TEST 기본');
    expect(wrapper.text()).not.toContain('기본 저장 예정');

    await wrapper.findAll('button').find((b) => /승인 \(지시어 포함\)/.test(b.text()))!.trigger('click');
    expect(wrapper.emitted('approve')?.[0]).toEqual(['msg-2', 'DEV->TEST 기본', undefined]);
    wrapper.unmount();
  });

  it('QA-PROBE-4: ApproveModal row actions ([기본 지정]/[기본 해제]/[삭제]) do NOT bubble into row click or pollute textarea', async () => {
    const msg = makeMessage();
    const presets: ApprovePreset[] = [
      makePreset({ id: 'p-1', from_mode: 'plan', to_mode: 'dev', comment: '첫번째 프리셋', auto_apply: true }),
      makePreset({ id: 'p-2', from_mode: 'plan', to_mode: 'dev', comment: '두번째 프리셋', auto_apply: false }),
    ];

    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets,
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    expect(textarea.value).toBe('');

    const unsetBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 해제'),
    );
    const setBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 지정'),
    );
    const delBtn = Array.from(document.body.querySelectorAll('button')).find(
      (b) => b.getAttribute('aria-label')?.includes('삭제') || b.textContent?.trim() === '×',
    );
    unsetBtn!.click();
    setBtn!.click();
    delBtn!.click();
    await flushPromises();

    expect(textarea.value).toBe('');
    wrapper.unmount();
  });

  it('QA-PROBE-5: ApproveModal respects scope selector (*->to, *->*) and auto_apply=false checkbox on [프리셋만 저장], and handles wildcard/null targetMessage safely', async () => {
    const msg = makeMessage({ from: { mode: 'plan' }, to: { mode: 'dev' } });
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '비기본 와일드카드 지시어';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    // Select "* -> *" scope via <select>
    const scopeSelect = document.body.querySelector('select') as HTMLSelectElement | null;
    expect(scopeSelect).not.toBeNull();
    const globalOpt = Array.from(scopeSelect!.options).find(
      (o) => o.value === 'all' || /공통|\*\s*→\s*\*/.test(o.textContent ?? ''),
    );
    expect(globalOpt).toBeDefined();
    scopeSelect!.value = globalOpt!.value;
    scopeSelect!.dispatchEvent(new Event('change', { bubbles: true }));
    await flushPromises();

    // Uncheck auto_apply checkbox
    const autoApplyCheckbox = document.body.querySelector('input[type="checkbox"]') as HTMLInputElement;
    expect(autoApplyCheckbox).not.toBeNull();
    autoApplyCheckbox.checked = false;
    autoApplyCheckbox.dispatchEvent(new Event('change', { bubbles: true }));
    await flushPromises();

    const saveOnlyBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    saveOnlyBtn!.click();
    await flushPromises();

    expect(wrapper.emitted('savePreset')?.[0]?.[0]).toEqual({
      from_mode: '*',
      to_mode: '*',
      comment: '비기본 와일드카드 지시어',
      auto_apply: false,
    });

    // Switch targetMessage to null -> must not throw and must hide [이 지시어로 승인]
    await wrapper.setProps({ targetMessage: null });
    await flushPromises();
    const approveBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /이 지시어로 승인|승인 확정/.test(b.textContent ?? ''),
    );
    expect(approveBtn).toBeUndefined();

    wrapper.unmount();
  });

  it('QA-PROBE-6: ApproveModal with non-concrete (*) targetMessage hides duplicate/invalid scope options and saves clean wildcard scope', async () => {
    const wildcardMsg = makeMessage({ from: { mode: '' }, to: { mode: '' } });
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: wildcardMsg,
        sessions: [],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '미확정 경로에서 저장한 공통 프리셋';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveOnlyBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    saveOnlyBtn!.click();
    await flushPromises();

    expect(wrapper.emitted('savePreset')?.[0]?.[0]).toEqual({
      from_mode: '*',
      to_mode: '*',
      comment: '미확정 경로에서 저장한 공통 프리셋',
      auto_apply: true,
    });
    wrapper.unmount();
  });

  it('QA-PROBE-7: toggling default in ApproveModal immediately updates non-dirty MessageCard, while preserving dirty MessageCard draft', async () => {
    const pendingMsg = makeMessage();
    let serverPresets: ApprovePreset[] = [
      makePreset({ id: 'p-1', from_mode: 'plan', to_mode: 'dev', comment: '기존 기본 1', auto_apply: true, updated_at: '2026-12-16T02:00:00Z' }),
      makePreset({ id: 'p-2', from_mode: 'plan', to_mode: 'dev', comment: '새 기본 2', auto_apply: false, updated_at: '2026-12-16T01:00:00Z' }),
    ];

    const { api, events } = createAppFixture(pendingMsg, {
      listApprovePresets: vi.fn().mockImplementation(async () => ({ presets: serverPresets.map((p) => ({ ...p })) })),
      saveApprovePreset: vi.fn().mockImplementation(async (req) => {
        const autoApply = req.auto_apply ?? true;
        if (autoApply) {
          serverPresets = serverPresets.map((p) =>
            p.from_mode === req.from_mode && p.to_mode === req.to_mode ? { ...p, auto_apply: false } : p,
          );
        }
        const hit = serverPresets.find((p) => p.comment === req.comment)!;
        hit.auto_apply = autoApply;
        hit.updated_at = '2026-12-16T07:00:00Z';
        return { ...hit };
      }),
    });
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { attachTo: document.body, global: { plugins: [createPinia()] } });
    await flushPromises();

    await wrapper.find('main').findAll('button').find((b) => b.text().includes(pendingMsg.summary))!.trigger('click');
    await flushPromises();

    // Non-dirty card initially shows '기존 기본 1'
    expect(wrapper.find('main').text()).toContain('기존 기본 1');

    // Open modal, promote '새 기본 2', close modal -> non-dirty card MUST update to '새 기본 2'
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('프리셋 관리'))!.trigger('click');
    await flushPromises();

    const setDefBtn = Array.from(document.body.querySelector('[role="dialog"]')!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 지정'),
    );
    setDefBtn!.click();
    await flushPromises();

    const closeBtn = Array.from(document.body.querySelector('[role="dialog"]')!.querySelectorAll('button')).find((b) =>
      /^\s*닫기\s*$/.test(b.textContent ?? ''),
    );
    closeBtn!.click();
    await flushPromises();

    expect(wrapper.find('main').text()).toContain('새 기본 2');

    // Now make card dirty by editing -> open modal & unset default -> dirty card MUST keep user's text!
    await wrapper.find('main').findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wrapper.find('main textarea').setValue('사용자 직접 수정본');
    await wrapper.find('main').findAll('button').find((b) => b.text().trim() === '적용')!.trigger('click');
    await flushPromises();

    await wrapper.find('main').findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('프리셋 관리'))!.trigger('click');
    await flushPromises();

    const unsetBtn = Array.from(document.body.querySelector('[role="dialog"]')!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('기본 해제'),
    );
    unsetBtn!.click();
    await flushPromises();

    const closeBtn2 = Array.from(document.body.querySelector('[role="dialog"]')!.querySelectorAll('button')).find((b) =>
      /^\s*닫기\s*$/.test(b.textContent ?? ''),
    );
    closeBtn2!.click();
    await flushPromises();

    expect(wrapper.find('main').text()).toContain('사용자 직접 수정본');

    wrapper.unmount();
  });

  it('QA-PROBE-8: clicking directive body enters inline edit with snapshot, and erasing text after checking saveAsDefault never leaks empty savePreset', async () => {
    const msg = makeMessage();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [makePreset({ id: 'p-1', comment: '본문 클릭 테스트 지시어', auto_apply: true })],
      },
    });

    // Click directive body element directly (not [편집] button)
    const bodyEl = wrapper.findAll('button, p, div').find(
      (el) => el.text().trim() === '본문 클릭 테스트 지시어',
    );
    expect(bodyEl).toBeDefined();
    await bodyEl!.trigger('click');
    expect(wrapper.find('textarea').exists()).toBe(true);

    // Check saveAsDefault, modify text, then cancel -> restores cleanly
    await wrapper.find('textarea').setValue('본문 클릭 수정');
    await wrapper.find('input[type="checkbox"]').setValue(true);
    await wrapper.findAll('button').find((b) => b.text().trim() === '취소')!.trigger('click');
    expect(wrapper.find('textarea').exists()).toBe(false);
    expect(wrapper.text()).toContain('본문 클릭 테스트 지시어');
    expect(wrapper.text()).not.toContain('기본 저장 예정');

    // Re-enter edit, type text, check saveAsDefault, then erase back to whitespace and click [승인] directly!
    await wrapper.findAll('button').find((b) => b.text().trim() === '편집')!.trigger('click');
    await wrapper.find('textarea').setValue('잠시 입력');
    await wrapper.find('input[type="checkbox"]').setValue(true);
    await wrapper.find('textarea').setValue('   ');

    const approveBtn = wrapper.findAll('button').find((b) => /^\s*승인\s*$/.test(b.text()));
    expect(approveBtn).toBeDefined();
    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toEqual([[msg.id, undefined, undefined]]);

    wrapper.unmount();
  });

  it('QA-PROBE-9: ApproveModal resets draft, validation error, and scope when closed and reopened for another message', async () => {
    const msg1 = makeMessage({ id: 'm-1', from: { mode: 'plan' }, to: { mode: 'dev' } });
    const msg2 = makeMessage({ id: 'm-2', from: { mode: 'dev' }, to: { mode: 'test' } });
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg1,
        sessions: [makeSession()],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    // Trigger >2000 char validation error
    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '가'.repeat(2001);
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    saveBtn!.click();
    await flushPromises();
    expect(document.body.textContent).toContain('최대 2000자까지 입력할 수 있습니다');

    // Close and reopen with msg2 -> draft and validation error MUST be cleared
    await wrapper.setProps({ open: false });
    await flushPromises();
    await wrapper.setProps({ open: true, targetMessage: msg2 });
    await flushPromises();

    const reopenedTextarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    expect(reopenedTextarea.value).toBe('');
    expect(document.body.textContent).not.toContain('최대 2000자까지 입력할 수 있습니다');

    // Saving now uses msg2's route (dev -> test)
    reopenedTextarea.value = 'DEV->TEST 새 프리셋';
    reopenedTextarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveBtn2 = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    saveBtn2!.click();
    await flushPromises();

    expect(wrapper.emitted('savePreset')?.[0]?.[0]).toEqual({
      from_mode: 'dev',
      to_mode: 'test',
      comment: 'DEV->TEST 새 프리셋',
      auto_apply: true,
    });
    wrapper.unmount();
  });

  it('QA-PROBE-10: ApproveModal [이 지시어로 승인] approves WITHOUT saving preset even when auto_apply checkbox is checked (HIGH-1 separation)', async () => {
    const msg = makeMessage({ id: 'm-sep', from: { mode: 'plan' }, to: { mode: 'dev' } });
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '모달에서 1회성 승인 지시어';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    // Even though auto_apply checkbox defaults to checked, clicking [이 지시어로 승인] MUST NOT pass savePreset
    const approveBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /이 지시어로 승인/.test(b.textContent ?? ''),
    );
    expect(approveBtn).toBeDefined();
    approveBtn!.click();
    await flushPromises();

    expect(wrapper.emitted('submitApprove')).toEqual([[msg.id, '모달에서 1회성 승인 지시어', undefined]]);
    expect(wrapper.emitted('savePreset')).toBeUndefined();
    wrapper.unmount();
  });

  it('QA-PROBE-11a: ApproveModal with plan->* (unresolved target) must not default to unmatchable {from_mode:"plan", to_mode:"*"} scope', async () => {
    const planToStar = makeMessage({ from: { mode: 'plan' }, to: { mode: '', session_id: 'offline' } });
    const wA = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: planToStar,
        sessions: [],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textareaA = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textareaA.value = '미확정 수신자 프리셋';
    textareaA.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveBtnA = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    saveBtnA!.click();
    await flushPromises();

    // Default save for plan -> * should NOT emit unmatchable { from_mode: 'plan', to_mode: '*' }!
    const emittedA = wrapperEmittedFirst(wA, 'savePreset');
    expect(emittedA).toEqual({
      from_mode: '*',
      to_mode: '*',
      comment: '미확정 수신자 프리셋',
      auto_apply: true,
    });
    wA.unmount();
  });

  it('QA-PROBE-11b: ApproveModal with *->dev (unresolved sender) avoids duplicate *->DEV scope options and saves *->dev cleanly', async () => {
    const starToDev = makeMessage({ from: { mode: '' }, to: { mode: 'dev' } });
    const wB = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: starToDev,
        sessions: [],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    // Should NOT render duplicate "* -> DEV" options in <select> scope selector
    const scopeSelectB = document.body.querySelector('select') as HTMLSelectElement | null;
    expect(scopeSelectB).not.toBeNull();
    const optTexts = Array.from(scopeSelectB!.options).map((o) => o.textContent?.trim() ?? '');
    const starToDevOpts = optTexts.filter((t) => /\*\s*→\s*DEV/i.test(t));
    expect(starToDevOpts.length, `duplicate scope options: ${optTexts.join(' | ')}`).toBeLessThanOrEqual(1);

    const textareaB = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textareaB.value = 'DEV 수신 공통 프리셋';
    textareaB.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveBtnB = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    );
    saveBtnB!.click();
    await flushPromises();

    expect(wrapperEmittedFirst(wB, 'savePreset')).toEqual({
      from_mode: '*',
      to_mode: 'dev',
      comment: 'DEV 수신 공통 프리셋',
      auto_apply: true,
    });
    wB.unmount();
  });

  it('QA-PROBE-12: ApproveModal guards against concurrent savePreset/submitApprove and supports 2000-emoji boundary on submitApprove', async () => {
    const msg = makeMessage();
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets: [makePreset({ id: 'p-1', auto_apply: true })],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    const approveBtn = () =>
      Array.from(document.body.querySelectorAll('button')).find((b) =>
        /이 지시어로 승인/.test(b.textContent ?? ''),
      ) as HTMLButtonElement | undefined;
    const saveBtn = () =>
      Array.from(document.body.querySelectorAll('button')).find((b) =>
        b.textContent?.includes('프리셋만 저장'),
      ) as HTMLButtonElement | undefined;

    // 2001 emojis blocked on [이 지시어로 승인]
    textarea.value = '🚀'.repeat(2001);
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    approveBtn()!.click();
    await flushPromises();
    expect(wrapper.emitted('submitApprove')).toBeUndefined();

    // 2000 emojis allowed on [이 지시어로 승인]
    textarea.value = '🚀'.repeat(2000);
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    approveBtn()!.click();
    await flushPromises();
    expect(wrapper.emitted('submitApprove')?.[0]).toEqual([msg.id, '🚀'.repeat(2000), undefined]);

    // When submitting=true, [프리셋만 저장] and [이 지시어로 승인] are disabled
    await wrapper.setProps({ submitting: true });
    await flushPromises();
    expect(approveBtn()!.disabled).toBe(true);
    expect(saveBtn()!.disabled).toBe(true);

    // When savingPreset=true, both [프리셋만 저장] and [이 지시어로 승인] MUST be disabled
    await wrapper.setProps({ submitting: false, savingPreset: true });
    await flushPromises();
    expect(saveBtn()!.disabled).toBe(true);
    expect(approveBtn()!.disabled).toBe(true);

    wrapper.unmount();
  });

  it('QA-PROBE-13: App.vue prevents duplicate concurrent saveApprovePreset requests and recovers savingPreset if listApprovePresets refresh fails', async () => {
    const pendingMsg = makeMessage();
    let resolveFirstSave!: (val: ApprovePreset) => void;
    const firstSavePromise = new Promise<ApprovePreset>((resolve) => {
      resolveFirstSave = resolve;
    });

    // listApprovePresets call order: (1) onMounted, (2) openApproveModal, (3) handleSavePresetOnly post-save refresh
    const { api, events } = createAppFixture(pendingMsg, {
      listApprovePresets: vi
        .fn()
        .mockResolvedValueOnce({ presets: [] })
        .mockResolvedValueOnce({ presets: [] })
        .mockRejectedValueOnce(new Error('transient list failure')),
      saveApprovePreset: vi.fn().mockReturnValueOnce(firstSavePromise),
    });
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { attachTo: document.body, global: { plugins: [createPinia()] } });
    await flushPromises();

    await wrapper.find('main').findAll('button').find((b) => b.text().includes(pendingMsg.summary))!.trigger('click');
    await flushPromises();

    // Open modal via 0-preset [프리셋 관리] button (triggers 2nd listApprovePresets call)
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('프리셋 관리'))!.trigger('click');
    await flushPromises();
    expect(api.listApprovePresets).toHaveBeenCalledTimes(2);

    const modal = document.body.querySelector('[role="dialog"]')!;
    const textarea = modal.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = '중복 클릭 방지 테스트';
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveBtn = Array.from(modal.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    ) as HTMLButtonElement;

    // Click twice rapidly while first save is in flight
    saveBtn.click();
    await flushPromises();
    expect(saveBtn.disabled).toBe(true);
    saveBtn.click();
    await flushPromises();
    expect(api.saveApprovePreset).toHaveBeenCalledTimes(1);

    // Resolve first save; 3rd listApprovePresets (post-save refresh) explicitly rejects, yet savingPreset MUST recover to false!
    resolveFirstSave({
      id: 'p-saved',
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '중복 클릭 방지 테스트',
      auto_apply: true,
      updated_at: '2026-12-16T08:00:00Z',
    });
    await flushPromises();

    expect(api.listApprovePresets).toHaveBeenCalledTimes(3);
    expect(saveBtn.disabled).toBe(false);
    expect(document.body.querySelector('[role="dialog"]')).not.toBeNull();
    wrapper.unmount();
  });

  it('QA-PROBE-14: App.vue deleting active default preset from ApproveModal keeps modal open and updates non-dirty MessageCard', async () => {
    const pendingMsg = makeMessage();
    let serverPresets: ApprovePreset[] = [
      makePreset({ id: 'p-del-1', from_mode: 'plan', to_mode: 'dev', comment: '삭제될 기본 지시어', auto_apply: true }),
    ];

    const { api, events } = createAppFixture(pendingMsg, {
      listApprovePresets: vi.fn().mockImplementation(async () => ({ presets: serverPresets.map((p) => ({ ...p })) })),
      deleteApprovePreset: vi.fn().mockImplementation(async (id) => {
        serverPresets = serverPresets.filter((p) => p.id !== id);
        return { deleted_id: id };
      }),
    });
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { attachTo: document.body, global: { plugins: [createPinia()] } });
    await flushPromises();

    await wrapper.find('main').findAll('button').find((b) => b.text().includes(pendingMsg.summary))!.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('삭제될 기본 지시어');

    await wrapper.find('main').findAll('button').find((b) => b.text().includes('변경'))!.trigger('click');
    await wrapper.find('main').findAll('button').find((b) => b.text().includes('프리셋 관리'))!.trigger('click');
    await flushPromises();

    const modal = document.body.querySelector('[role="dialog"]')!;
    const delBtn = Array.from(modal.querySelectorAll('button')).find(
      (b) => b.getAttribute('aria-label')?.includes('삭제') || b.textContent?.trim() === '×',
    );
    expect(delBtn).toBeDefined();
    delBtn!.click();
    await flushPromises();

    expect(api.deleteApprovePreset).toHaveBeenCalledWith('p-del-1');
    expect(api.approveMessage).not.toHaveBeenCalled();
    expect(document.body.querySelector('[role="dialog"]')).not.toBeNull();

    // Close modal -> MessageCard must fall back to empty state (no stale deleted directive!)
    const closeBtn = Array.from(document.body.querySelector('[role="dialog"]')!.querySelectorAll('button')).find((b) =>
      /^\s*닫기\s*$/.test(b.textContent ?? ''),
    );
    closeBtn!.click();
    await flushPromises();

    expect(wrapper.find('main').text()).not.toContain('삭제될 기본 지시어');
    expect(wrapper.find('main').text()).toContain('운영자 지시어 추가');
    wrapper.unmount();
  });

  it('QA-PROBE-15: [×] clear -> open editor -> [취소] preserves isDirty=true so SSE refresh does not overwrite cleared state', async () => {
    const msg = makeMessage();
    const wrapper = mount(MessageCard, {
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [makePreset({ id: 'p-1', comment: '초기 기본값', auto_apply: true })],
      },
    });

    // 1. User clears directive with [×] -> isDirty becomes true
    const clearBtn = wrapper
      .findAll('button')
      .find((b) => b.text().trim() === '×' || /제외|비우|지우/.test(b.attributes('title') ?? ''));
    await clearBtn!.trigger('click');
    expect(wrapper.text()).not.toContain('초기 기본값');

    // 2. User opens editor, types temporary text, checks saveAsDefault, then clicks [취소]
    await wrapper.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'))!.trigger('click');
    await wrapper.find('textarea').setValue('임시 작성 후 취소');
    await wrapper.find('input[type="checkbox"]').setValue(true);
    await wrapper.findAll('button').find((b) => b.text().trim() === '취소')!.trigger('click');

    // 3. SSE refreshes presets -> card MUST remain cleared because pre-edit snapshot had isDirty=true!
    await wrapper.setProps({
      presets: [makePreset({ id: 'p-1', comment: 'SSE 침투 시도', updated_at: '2026-12-16T10:00:00Z' })],
    });
    expect(wrapper.text()).not.toContain('SSE 침투 시도');
    expect(wrapper.text()).toContain('운영자 지시어 추가');

    wrapper.unmount();
  });

  it('QA-PROBE-16: XSS payloads in preset comments are safely text-escaped in both MessageCard and ApproveModal', async () => {
    const xss = '<img src=x onerror="window.__xss_preset=1"><script>window.__xss_preset=2</script>';
    const msg = makeMessage();
    const preset = makePreset({ id: 'p-xss', comment: xss, auto_apply: true });

    const wCard = mount(MessageCard, {
      attachTo: document.body,
      props: {
        message: msg,
        actionPendingId: null,
        sessions: [makeSession()],
        presets: [preset],
      },
    });
    expect(wCard.text()).toContain(xss);
    expect(wCard.element.querySelector('script')).toBeNull();
    expect(wCard.element.querySelector('img[onerror]')).toBeNull();
    wCard.unmount();

    const wModal = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets: [preset],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();
    expect(document.body.textContent).toContain(xss);
    expect(document.body.querySelector('script')).toBeNull();
    expect(document.body.querySelector('img[onerror]')).toBeNull();
    wModal.unmount();
  });

  it('QA-PROBE-17: ApproveModal accepts trimmed 2000-char boundary with surrounding whitespace on [프리셋만 저장]', async () => {
    const msg = makeMessage();
    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: msg,
        sessions: [makeSession()],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
    textarea.value = `  ${'가'.repeat(2000)}  `;
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();

    const saveBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('프리셋만 저장'),
    ) as HTMLButtonElement;
    saveBtn.click();
    await flushPromises();

    expect(wrapperEmittedFirst(wrapper, 'savePreset')).toEqual({
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '가'.repeat(2000),
      auto_apply: true,
    });
    wrapper.unmount();
  });

  it('QA-PROBE-18: ApproveModal dynamically corrects invalid scopeChoice while open and preserves valid user choice', async () => {
    const concreteMsg = makeMessage({ id: 'm-c', from: { mode: 'plan' }, to: { mode: 'dev' } });
    const planToStarMsg = makeMessage({ id: 'm-ps', from: { mode: 'plan' }, to: { mode: '', session_id: 'offline' } });
    const starToDevMsg = makeMessage({ id: 'm-sd', from: { mode: '' }, to: { mode: 'dev' } });
    const reviewToDevMsg = makeMessage({ id: 'm-rd', from: { mode: 'review' }, to: { mode: 'dev' } });

    const wrapper = mount(ApproveModal, {
      attachTo: document.body,
      props: {
        open: true,
        targetMessage: concreteMsg,
        sessions: [makeSession()],
        presets: [],
        submitting: false,
        savingPreset: false,
      },
    });
    await flushPromises();

    const getSelect = () => document.body.querySelector('select') as HTMLSelectElement;
    const getTextarea = () => document.body.querySelector('textarea') as HTMLTextAreaElement;
    const getSaveBtn = () =>
      Array.from(document.body.querySelectorAll('button')).find((b) =>
        b.textContent?.includes('프리셋만 저장'),
      ) as HTMLButtonElement;

    // 1. Concrete (plan -> dev) starts with 3 options
    expect(getSelect().options.length).toBe(3);

    // 2. While open, targetMessage becomes plan -> * -> must drop invalid 'route' & 'to_only', fall back to '* -> *'
    await wrapper.setProps({ targetMessage: planToStarMsg, sessions: [] });
    await flushPromises();
    expect(getSelect().options.length).toBe(1);
    getTextarea().value = '동적 전환 plan->*';
    getTextarea().dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    getSaveBtn().click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')?.[0]?.[0]).toEqual({
      from_mode: '*',
      to_mode: '*',
      comment: '동적 전환 plan->*',
      auto_apply: true,
    });

    // 3. Switch back to concrete -> then to * -> dev while open -> must fall back from 'route' to 'to_only' (* -> dev)
    await wrapper.setProps({ targetMessage: concreteMsg, sessions: [makeSession()] });
    await flushPromises();
    getSelect().value = 'route';
    getSelect().dispatchEvent(new Event('change', { bubbles: true }));
    await flushPromises();

    await wrapper.setProps({ targetMessage: starToDevMsg });
    await flushPromises();
    expect(getSelect().options.length).toBe(2);
    getTextarea().value = '동적 전환 *->dev';
    getTextarea().dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    getSaveBtn().click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')?.[1]?.[0]).toEqual({
      from_mode: '*',
      to_mode: 'dev',
      comment: '동적 전환 *->dev',
      auto_apply: true,
    });

    // 4. User explicitly selects 'all' (* -> *) on concrete route, then route updates to review -> dev -> valid 'all' choice MUST be preserved!
    await wrapper.setProps({ targetMessage: concreteMsg });
    await flushPromises();
    getSelect().value = 'all';
    getSelect().dispatchEvent(new Event('change', { bubbles: true }));
    await flushPromises();

    await wrapper.setProps({ targetMessage: reviewToDevMsg });
    await flushPromises();
    getTextarea().value = '사용자 선택 유지';
    getTextarea().dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    getSaveBtn().click();
    await flushPromises();
    expect(wrapper.emitted('savePreset')?.[2]?.[0]).toEqual({
      from_mode: '*',
      to_mode: '*',
      comment: '사용자 선택 유지',
      auto_apply: true,
    });

    wrapper.unmount();
  });

  it('QA-PROBE-19: ApproveModal enumerates exact scope options across all 4 route shapes and handles open:false->true transition to plan->*', async () => {
    const cases: Array<{ name: string; msg: Message; wantCount: number; wantScope: { from_mode: string; to_mode: string } }> = [
      {
        name: 'plan -> dev',
        msg: makeMessage({ from: { mode: 'plan' }, to: { mode: 'dev' } }),
        wantCount: 3,
        wantScope: { from_mode: 'plan', to_mode: 'dev' },
      },
      {
        name: '* -> dev',
        msg: makeMessage({ from: { mode: '' }, to: { mode: 'dev' } }),
        wantCount: 2,
        wantScope: { from_mode: '*', to_mode: 'dev' },
      },
      {
        name: 'plan -> *',
        msg: makeMessage({ from: { mode: 'plan' }, to: { mode: '', session_id: 'offline' } }),
        wantCount: 1,
        wantScope: { from_mode: '*', to_mode: '*' },
      },
      {
        name: '* -> *',
        msg: makeMessage({ from: { mode: '' }, to: { mode: '' } }),
        wantCount: 1,
        wantScope: { from_mode: '*', to_mode: '*' },
      },
    ];

    for (const tc of cases) {
      const wrapper = mount(ApproveModal, {
        attachTo: document.body,
        props: {
          open: false,
          targetMessage: makeMessage({ from: { mode: 'plan' }, to: { mode: 'review' } }),
          sessions: [],
          presets: [],
          submitting: false,
          savingPreset: false,
        },
      });
      await flushPromises();

      // Open modal directly onto target route shape
      await wrapper.setProps({ open: true, targetMessage: tc.msg });
      await flushPromises();

      const select = document.body.querySelector('select') as HTMLSelectElement;
      expect(select.options.length, tc.name).toBe(tc.wantCount);
      const optTexts = Array.from(select.options).map((o) => o.textContent ?? '');
      expect(optTexts.some((t) => /PLAN\s*→\s*\*/i.test(t)), tc.name).toBe(false);

      const textarea = document.body.querySelector('textarea') as HTMLTextAreaElement;
      textarea.value = `스코프 검증 ${tc.name}`;
      textarea.dispatchEvent(new Event('input', { bubbles: true }));
      await flushPromises();

      const saveBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
        b.textContent?.includes('프리셋만 저장'),
      ) as HTMLButtonElement;
      saveBtn.click();
      await flushPromises();

      expect(wrapperEmittedFirst(wrapper, 'savePreset'), tc.name).toEqual({
        ...tc.wantScope,
        comment: `스코프 검증 ${tc.name}`,
        auto_apply: true,
      });
      wrapper.unmount();
      document.body.innerHTML = '';
    }
  });
});

function wrapperEmittedFirst(wrapper: ReturnType<typeof mount>, event: string) {
  return wrapper.emitted(event)?.[0]?.[0];
}
