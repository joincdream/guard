import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  ApprovePreset,
  Message,
  OverviewResponse,
  PipelineStageNode,
  SessionEvent,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
  TrustPolicyResponse,
  WorkspacePoliciesResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import PolicyCatalogPane from './policy/PolicyCatalogPane.vue';
import SessionDetailPane from './session/SessionDetailPane.vue';
import SessionEventAccordion from './session/SessionEventAccordion.vue';
import DecisionSummaryCard from './thread/DecisionSummaryCard.vue';
import StageInspector from './thread/StageInspector.vue';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-1',
    root_id: 'root-1',
    board_path: '.guard/board/root-1.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-01' },
    to: { mode: 'dev', session_id: 'dev-01' },
    summary: 'Stage 2 implementation task',
    references: ['doc/task/28_ag19_hotl_pipeline_ui_plan.md'],
    targets: ['web/src/components/**'],
    status: 'pending_approval',
    created_at: '2026-12-22T00:00:00Z',
    updated_at: '2026-12-22T00:00:00Z',
    ...overrides,
  };
}

function makeThreadDetail(overrides: Partial<ThreadDetailResponse> = {}): ThreadDetailResponse {
  const msg = makeMessage();
  return {
    root_id: 'root-1',
    subject: 'AG-19 Stage 2 Thread',
    thread_status: 'open',
    board_path: '.guard/board/root-1.md',
    board_markdown: '# Board\nDetails here',
    git_diff_stat: { available: true, summary: '2 files changed', files: ['web/src/App.vue', 'web/src/styles/tokens.css'] },
    sender_violations: { 'plan-01': 0 },
    pipeline: {
      attention_level: 'wait',
      attention_reason: 'DEV 전달 승인 대기',
      focus_stage: 'dev',
      stages: [
        {
          mode: 'plan',
          state: 'passed',
          session_id: 'plan-01',
          guardrails: [
            { kind: 'deterministic', category: 'policy', label: '정책 샌드박스', status: 'applied', detail: 'DENY 0건', rule_name: 'plan-read-only' },
            { kind: 'semantic', category: 'mode_semantics', label: '모드 시맨틱', status: 'applied', detail: '총괄 기획자' },
          ],
          artifact: {
            message_id: 'msg-1',
            from_mode: 'plan',
            to_mode: 'dev',
            handoff_type: 'task',
            status: 'pending_approval',
            attempt_count: 2,
            description: 'Stage 2 plan artifact',
            references: ['doc/task/28_ag19_hotl_pipeline_ui_plan.md'],
            targets: ['web/src/components/**'],
            approve_comment: 'Check edge cases',
            board_path: '.guard/board/root-1.md',
          },
        },
        { mode: 'dev', state: 'paused' },
        { mode: 'test', state: 'idle' },
        { mode: 'review', state: 'idle' },
        { mode: 'human', state: 'idle' },
      ],
    },
    sensitive_boundary: {
      touched_files_count: 2,
      boundary_tags: ['tokens'],
      sensitive_paths: ['web/src/styles/tokens.css'],
    },
    messages: [msg],
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'plan-01',
    mode: 'PLAN',
    state: 'ACTIVE',
    pid: 1001,
    workspace: '/workspace/guard',
    active_root_id: 'root-1',
    violation_count: 0,
    created_at: '2026-12-22T00:00:00Z',
    updated_at: '2026-12-22T00:00:00Z',
    events: [],
    ...overrides,
  };
}

function makePreset(overrides: Partial<ApprovePreset> = {}): ApprovePreset {
  return {
    id: 'preset-1',
    from_mode: 'plan',
    to_mode: 'dev',
    comment: '자동 채움 기본 지시어',
    auto_apply: true,
    updated_at: '2026-12-22T00:00:00Z',
    ...overrides,
  };
}

// =============================================================================
// 1. DecisionSummaryCard.vue: 3-Type CTA, AG-14 Safety, Wildcard Preset Leak, False Certainty
// =============================================================================

describe('AG-19 Stage 2 DecisionSummaryCard.vue', () => {
  it('Type 1 (Agent-to-Agent): prefills auto_apply preset, protects dirty clear from preset refresh, resets selectedPresetId on input, and validates 2000-rune limit', async () => {
    const msg = makeMessage();
    const thread = makeThreadDetail({ messages: [msg] });
    const preset1 = makePreset();

    const wrapper = mount(DecisionSummaryCard, {
      props: {
        thread,
        targetMessage: msg,
        sessions: [makeSession({ id: 'plan-01', active_root_id: 'root-1', violation_count: 0 })],
        presets: [preset1],
        actionPendingId: null,
      },
    });

    expect(wrapper.text()).toContain('승인 및 DEV로 전달');
    const textarea = wrapper.find('textarea');
    expect(textarea.exists()).toBe(true);
    expect((textarea.element as HTMLTextAreaElement).value).toBe('자동 채움 기본 지시어');

    // User intentionally clears directive -> isDirty=true, selectedPresetId cleared
    await textarea.setValue('');
    await textarea.trigger('input');
    expect((textarea.element as HTMLTextAreaElement).value).toBe('');

    // Presets refresh (e.g., SSE/modal update) MUST NOT silently restore cleared directive!
    await wrapper.setProps({
      presets: [makePreset({ id: 'preset-2', comment: 'SSE로 들어온 새 기본 지시어', auto_apply: true })],
    });
    expect((textarea.element as HTMLTextAreaElement).value).toBe('');

    // Whitespace-only + saveAsDefault checked MUST NOT leak empty savePreset
    const checkbox = wrapper.find('input[type="checkbox"]');
    expect(checkbox.exists()).toBe(true);
    await textarea.setValue('   ');
    await checkbox.setValue(true);
    const approveBtn = wrapper.findAll('button').find((b) => b.text().includes('승인 및 DEV로 전달'));
    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toHaveLength(1);
    expect(wrapper.emitted('approve')![0]).toEqual(['msg-1', undefined, undefined]);

    // 2000-rune emoji boundary: 2000 emojis allowed; 2001 emojis blocked!
    await textarea.setValue('🚀'.repeat(2001));
    await textarea.trigger('input');
    await approveBtn!.trigger('click');
    // Must NOT emit a 2nd approve when > 2000 runes!
    expect(wrapper.emitted('approve')).toHaveLength(1);

    // Switching targetMessage.id resets isDirty and applies new message's preset
    const msg2 = makeMessage({ id: 'msg-2', summary: 'Next pending' });
    await wrapper.setProps({ targetMessage: msg2 });
    expect((textarea.element as HTMLTextAreaElement).value).toBe('SSE로 들어온 새 기본 지시어');

    wrapper.unmount();
  });

  it('EDGE CASE (AG-14 invariant): disables saveAsDefault on non-concrete routes (to=all/ALL/*, empty to.mode, empty from.mode) and never emits savePreset', async () => {
    const nonConcreteCases = [
      { from: { mode: 'plan' }, to: { mode: 'all' } },
      { from: { mode: 'plan' }, to: { mode: 'ALL' } },
      { from: { mode: 'plan' }, to: { mode: '*' } },
      { from: { mode: 'plan' }, to: { session_id: 'dev-99' } },
      { from: { session_id: 'plan-01' }, to: { mode: 'dev' } },
    ];
    for (const tc of nonConcreteCases) {
      const msgBad = makeMessage({
        id: `msg-${tc.from.mode ?? 'nofrom'}-${tc.to.mode ?? 'noto'}`,
        from: tc.from,
        to: tc.to,
      });
      const w = mount(DecisionSummaryCard, {
        props: {
          thread: makeThreadDetail({ messages: [msgBad] }),
          targetMessage: msgBad,
          sessions: [],
          presets: [],
          actionPendingId: null,
        },
      });
      const textarea = w.find('textarea');
      await textarea.setValue('non-concrete directive');
      const cb = w.find('input[type="checkbox"]');
      if (cb.exists()) {
        expect((cb.element as HTMLInputElement).disabled, `route=${JSON.stringify(tc)} must disable saveAsDefault`).toBe(true);
        await cb.setValue(true);
      }
      const approveBtn = w.findAll('button').find((b) => /승인/.test(b.text()));
      await approveBtn!.trigger('click');
      expect(w.emitted('approve')![0]![2], `route=${JSON.stringify(tc)} must NOT emit savePreset`).toBeUndefined();
      w.unmount();
    }
  });

  it('Type 2 (Final Report to human/user): collapses directive by default, ignores wildcard *->* auto_apply preset to prevent accidental wakeup, and emits approveAndClose vs empty approve', async () => {
    const finalMsg = makeMessage({
      id: 'msg-final',
      type: 'review',
      from: { mode: 'plan', session_id: 'plan-01' },
      to: { mode: 'human' },
      details: { escalation: false },
      summary: '최종 완료 보고',
    });
    const wildcardPreset = makePreset({
      id: 'preset-wild',
      from_mode: '*',
      to_mode: '*',
      comment: '전역 자동 지시어',
      auto_apply: true,
    });

    const wrapper = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [finalMsg] }),
        targetMessage: finalMsg,
        extraPendingCount: 2,
        sessions: [],
        presets: [wildcardPreset],
        actionPendingId: null,
      },
    });

    // Multi-pending badge shown
    expect(wrapper.text()).toContain('+2건 추가 대기');
    // Directive textarea must be collapsed by default on final report!
    expect(wrapper.find('textarea').exists()).toBe(false);

    // Primary CTA: 확인 및 스레드 종료 -> emits approveAndClose(msgId, rootId)
    const closeCta = wrapper.findAll('button').find((b) => b.text().includes('확인 및 스레드 종료'));
    expect(closeCta).toBeDefined();
    await closeCta!.trigger('click');
    expect(wrapper.emitted('approveAndClose')).toEqual([['msg-final', 'root-1']]);

    // Secondary CTA: 확인만 처리 -> MUST emit approve with empty/undefined comment (NO wildcard preset comment leaking!)
    const ackOnlyBtn = wrapper.findAll('button').find((b) => b.text().includes('확인만 처리'));
    expect(ackOnlyBtn).toBeDefined();
    await ackOnlyBtn!.trigger('click');
    const ackEmit = wrapper.emitted('approve')![0]!;
    expect(ackEmit[0]).toBe('msg-final');
    expect(ackEmit[1] ?? '').toBe('');

    // Toggle extra directive open -> textarea appears EMPTY (not polluted by wildcard preset!)
    const toggleBtn = wrapper.findAll('button').find((b) => /추가 지시/.test(b.text()));
    expect(toggleBtn).toBeDefined();
    await toggleBtn!.trigger('click');
    const ta = wrapper.find('textarea');
    expect(ta.exists()).toBe(true);
    expect((ta.element as HTMLTextAreaElement).value).toBe('');

    // 2001 runes in extra directive must be blocked from submitting!
    await ta.setValue('🚀'.repeat(2001));
    await ta.trigger('input');
    const sendReplyBtn = wrapper.findAll('button').find((b) => b.text().includes('PLAN에게 추가 지시 회신'));
    expect(sendReplyBtn).toBeDefined();
    await sendReplyBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toHaveLength(1);

    // Type valid extra directive and verify 확인만 처리 STILL sends empty comment (no accidental wakeup!)
    await ta.setValue('추가 보완 요청');
    await ta.trigger('input');
    await ackOnlyBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toHaveLength(2);
    expect(wrapper.emitted('approve')![1]![1] ?? '').toBe('');

    // Now explicitly click PLAN에게 추가 지시 회신 -> emits approve with comment
    await sendReplyBtn!.trigger('click');
    expect(wrapper.emitted('approve')![2]).toEqual(['msg-final', '추가 보완 요청']);

    // Switching to another final report message must re-collapse the extra directive panel!
    await wrapper.setProps({
      targetMessage: makeMessage({
        id: 'msg-final-2',
        type: 'review',
        from: { mode: 'plan' },
        to: { mode: 'human' },
        details: { escalation: false },
      }),
    });
    expect(wrapper.find('textarea').exists()).toBe(false);

    wrapper.unmount();
  });

  it('Type 3 (Escalation to human/USER): disables primary reply CTA when empty/whitespace even with wildcard auto_apply preset, enables on operator decision, and allows manual ack', async () => {
    const escMsg = makeMessage({
      id: 'msg-esc',
      type: 'review',
      from: { mode: 'dev', session_id: 'dev-01' },
      to: { mode: 'USER' }, // uppercase alias for human
      details: { escalation: true },
      summary: '계약 변경 방향 판단 필요',
    });
    const wildcardPreset = makePreset({
      id: 'preset-wild',
      from_mode: '*',
      to_mode: '*',
      comment: '전역 자동 지시어',
      auto_apply: true,
    });

    const wrapper = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [escMsg] }),
        targetMessage: escMsg,
        sessions: [],
        presets: [wildcardPreset],
        actionPendingId: null,
      },
    });

    const ta = wrapper.find('textarea');
    expect(ta.exists()).toBe(true);
    // Escalation MUST NOT auto-fill wildcard preset (operator must write explicit decision!)
    expect((ta.element as HTMLTextAreaElement).value).toBe('');

    const replyBtn = wrapper.findAll('button').find((b) => b.text().includes('결정 회신'));
    expect(replyBtn).toBeDefined();
    expect((replyBtn!.element as HTMLButtonElement).disabled).toBe(true);

    // Whitespace-only keeps CTA disabled
    await ta.setValue('   \n  ');
    expect((replyBtn!.element as HTMLButtonElement).disabled).toBe(true);

    // Manual ack CTA works without comment (empty/undefined)
    const manualAckBtn = wrapper.findAll('button').find((b) => b.text().includes('확인 완료'));
    expect(manualAckBtn).toBeDefined();
    await manualAckBtn!.trigger('click');
    expect(wrapper.emitted('approve')![0]![0]).toBe('msg-esc');
    expect(wrapper.emitted('approve')![0]![1] ?? '').toBe('');

    // 2001 runes in escalation decision must be blocked!
    await ta.setValue('🚀'.repeat(2001));
    await ta.trigger('input');
    await replyBtn!.trigger('click');
    expect(wrapper.emitted('approve')).toHaveLength(1);

    // Typing real decision enables primary CTA and emits comment
    await ta.setValue('옵션 A로 진행하세요');
    await ta.trigger('input');
    expect((replyBtn!.element as HTMLButtonElement).disabled).toBe(false);
    await replyBtn!.trigger('click');
    expect(wrapper.emitted('approve')![1]).toEqual(['msg-esc', '옵션 A로 진행하세요']);

    wrapper.unmount();
  });

  it('False Certainty Prevention: shows 미관측 (NOT DENY 0건) when sender session switched to another thread or terminated', () => {
    const msg = makeMessage({ from: { mode: 'dev', session_id: 'dev-switched' } });
    const thread = makeThreadDetail({
      root_id: 'root-A',
      sender_violations: { 'dev-switched': 3 },
      messages: [msg],
    });
    const switchedSession = makeSession({
      id: 'dev-switched',
      mode: 'DEV',
      active_root_id: 'root-B',
      violation_count: 3,
    });

    const wrapper = mount(DecisionSummaryCard, {
      props: {
        thread,
        targetMessage: msg,
        sessions: [switchedSession],
        presets: [],
        actionPendingId: null,
      },
    });

    expect(wrapper.text()).toContain('미관측');
    expect(wrapper.text()).not.toContain('DENY 0건');
    expect(wrapper.text()).not.toContain('DENY 3');
    wrapper.unmount();
  });
});

// =============================================================================
// 2. StageInspector.vue & ThreadDetailPane.vue
// =============================================================================

describe('AG-19 Stage 2 StageInspector.vue & ThreadDetailPane.vue', () => {
  it('StageInspector renders 2-Track guardrails, unobserved state, rule deep-link, Artifact attempt_count > 1, and empty idle stage gracefully', async () => {
    const stage: PipelineStageNode = {
      mode: 'dev',
      state: 'blocked',
      session_id: 'dev-01',
      deny_count: 2,
      guardrails: [
        { kind: 'deterministic', category: 'policy', label: '정책 샌드박스', status: 'violated', detail: 'DENY 2건', rule_name: 'dev-deny-contract' },
        { kind: 'deterministic', category: 'scope_lock', label: 'Scope Lock', status: 'unobserved', detail: '세션 종료 — 미관측' },
        { kind: 'semantic', category: 'mode_semantics', label: '모드 시맨틱', status: 'applied', detail: '클린룸 구현자' },
      ],
      artifact: {
        message_id: 'msg-dev-3',
        from_mode: 'dev',
        to_mode: 'test',
        handoff_type: 'verify',
        status: 'sent',
        attempt_count: 3,
        description: '3차 구현 전달',
        references: ['doc/review/ag19_stage2_code_review.md'],
        targets: ['web/src/components/**'],
        approve_comment: '경계 케이스 검증',
        board_path: '.guard/board/root-1.md',
      },
    };

    const wrapper = mount(StageInspector, {
      props: { stage, threadStatus: 'open' },
    });

    expect(wrapper.text()).toContain('결정론적');
    expect(wrapper.text()).toContain('비결정론적');
    expect(wrapper.text()).toContain('3차 전달');
    expect(wrapper.text()).toContain('이전 2건');
    expect(wrapper.text()).toContain('경계 케이스 검증');

    // Rule deep-link emits openPolicyRule(mode, ruleName)
    const ruleBtn = wrapper.findAll('button').find((b) => b.text().includes('dev-deny-contract'));
    expect(ruleBtn).toBeDefined();
    await ruleBtn!.trigger('click');
    expect(wrapper.emitted('openPolicyRule')).toEqual([['dev', 'dev-deny-contract']]);

    // Reference click emits openFile
    const refBtn = wrapper.findAll('button').find((b) => b.text().includes('ag19_stage2_code_review.md'));
    expect(refBtn).toBeDefined();
    await refBtn!.trigger('click');
    expect(wrapper.emitted('openFile')).toEqual([['doc/review/ag19_stage2_code_review.md']]);

    // Empty idle stage renders cleanly without crash
    await wrapper.setProps({ stage: { mode: 'review', state: 'idle' }, threadStatus: 'closed' });
    expect(wrapper.exists()).toBe(true);
    wrapper.unmount();
  });

  it('ThreadDetailPane keeps DecisionSummaryCard visible while inspecting other stages, hides StageInspector on human focus, blocks DecisionSummaryCard on closed thread, and collapses Level 3 by default', async () => {
    const pendingHuman = makeMessage({
      id: 'msg-human',
      type: 'review',
      from: { mode: 'plan', session_id: 'plan-01' },
      to: { mode: 'human' },
      summary: '최종 보고 대기',
      status: 'pending_approval',
    });
    const detail = makeThreadDetail({
      messages: [pendingHuman],
      pipeline: {
        attention_level: 'wait',
        focus_stage: 'human',
        stages: [
          {
            mode: 'plan',
            state: 'passed',
            guardrails: [{ kind: 'semantic', category: 'mode_semantics', label: '모드 시맨틱', status: 'applied', detail: '기획자' }],
            artifact: {
              message_id: 'msg-human',
              from_mode: 'plan',
              to_mode: 'human',
              handoff_type: 'review',
              status: 'pending_approval',
              description: 'PLAN 단계 산출물 내용',
            },
          },
          { mode: 'dev', state: 'passed' },
          { mode: 'human', state: 'paused' },
        ],
      },
    });

    const wrapper = mount(ThreadDetailPane, {
      props: {
        thread: detail,
        loading: false,
        actionPendingId: null,
        error: null,
        sessions: [],
        presets: [],
        initialFocusStage: 'human',
      },
    });

    // 1. On human focus: DecisionSummaryCard visible, StageInspector hidden, Level 3 collapsed by default
    expect(wrapper.text()).toContain('확인 및 스레드 종료');
    expect(wrapper.text()).not.toContain('PLAN 단계 산출물 내용');
    expect(wrapper.text()).not.toContain('Details here'); // board markdown collapsed

    // 2. Click PLAN stage in stepper -> DecisionSummaryCard STAYS visible AND StageInspector appears for PLAN!
    const planStepBtn = wrapper
      .findAll('button')
      .find((b) => (b.attributes('aria-label') ?? '').toUpperCase().includes('PLAN'));
    expect(planStepBtn).toBeDefined();
    await planStepBtn!.trigger('click');
    expect(wrapper.text()).toContain('확인 및 스레드 종료');
    expect(wrapper.text()).toContain('PLAN 단계 산출물 내용');

    // 3. Level 3 모두 펼치기 / 모두 접기
    const expandAllBtn = wrapper.findAll('button').find((b) => b.text().includes('모두 펼치기'));
    expect(expandAllBtn).toBeDefined();
    await expandAllBtn!.trigger('click');
    expect(wrapper.text()).toContain('Details here');

    // Navigating to a different thread resets Level 3 accordions back to collapsed!
    const detail2 = makeThreadDetail({
      root_id: 'root-2',
      subject: 'Second Thread',
      board_markdown: '# Board Two\nHidden by default',
      messages: [makeMessage({ id: 'm2', root_id: 'root-2', status: 'sent' })],
    });
    await wrapper.setProps({ thread: detail2, initialFocusStage: null });
    expect(wrapper.text()).not.toContain('Hidden by default');

    // 4. Closed thread with leftover pending_approval MUST NOT render active DecisionSummaryCard (P1-2)
    await wrapper.setProps({
      thread: { ...detail, root_id: 'root-closed', thread_status: 'closed' },
    });
    expect(wrapper.text()).not.toContain('확인 및 스레드 종료');
    expect(wrapper.text()).toContain('다시 열기');

    wrapper.unmount();
  });

  it('EDGE CASE: ThreadDetailPane selects LATEST pending_approval message regardless of message array order and shows +N extra pending badge', async () => {
    const olderPending = makeMessage({
      id: 'msg-older-pend',
      summary: '오래된 승인 대기',
      status: 'pending_approval',
      created_at: '2026-12-22T00:01:00Z',
      updated_at: '2026-12-22T00:01:00Z',
    });
    const newerPending = makeMessage({
      id: 'msg-newer-pend',
      summary: '최신 승인 대기',
      status: 'pending_approval',
      created_at: '2026-12-22T00:05:00Z',
      updated_at: '2026-12-22T00:05:00Z',
    });

    // Chronological order [older, newer] -> DecisionSummaryCard must STILL pick newerPending (latest)!
    const w = mount(ThreadDetailPane, {
      props: {
        thread: makeThreadDetail({ messages: [olderPending, newerPending] }),
        loading: false,
        actionPendingId: null,
        error: null,
        sessions: [],
        presets: [],
      },
    });
    expect(w.text()).toContain('+1건 추가 대기');
    expect(w.text()).toContain('최신 승인 대기');

    // Equal created_at tie-break by updated_at DESC
    const tieOlderUpdate = makeMessage({
      id: 'msg-tie-a',
      summary: '동일시각 구갱신',
      status: 'pending_approval',
      created_at: '2026-12-22T00:05:00Z',
      updated_at: '2026-12-22T00:05:01Z',
    });
    const tieNewerUpdate = makeMessage({
      id: 'msg-tie-b',
      summary: '동일시각 신갱신',
      status: 'pending_approval',
      created_at: '2026-12-22T00:05:00Z',
      updated_at: '2026-12-22T00:05:09Z',
    });
    await w.setProps({ thread: makeThreadDetail({ messages: [tieOlderUpdate, tieNewerUpdate] }) });
    expect(w.text()).toContain('동일시각 신갱신');
    w.unmount();
  });

  it('EDGE CASE: App.vue handleApproveAndClose succeeds approveMessage then recovers gracefully if closeThread fails', async () => {
    const finalMsg = makeMessage({
      id: 'msg-close-fail',
      root_id: 'root-close-fail',
      type: 'review',
      from: { mode: 'plan' },
      to: { mode: 'human' },
      summary: 'Close fail test',
    });
    const threads: ThreadSummary[] = [
      {
        root_id: 'root-close-fail',
        subject: 'Close fail test',
        thread_status: 'open',
        latest_message_id: 'msg-close-fail',
        latest_type: 'review',
        latest_status: 'pending_approval',
        latest_from: { mode: 'plan' },
        latest_to: { mode: 'human' },
        has_pending_approval: true,
        has_waiting_response: false,
        message_count: 1,
        updated_at: '2026-12-22T00:00:00Z',
      },
    ];
    const api: ApiClient = {
      getOverview: vi.fn().mockResolvedValue({
        workspace_root: '/ws', active_sessions: 0, blocked_sessions: 0, pending_approval_count: 1,
        active_threads_count: 1, closed_threads_count: 0, status_counts: { pending_approval: 1 },
      }),
      listThreads: vi.fn().mockResolvedValue({ threads }),
      getThread: vi.fn().mockResolvedValue(makeThreadDetail({ root_id: 'root-close-fail', subject: 'Close fail test', messages: [finalMsg] })),
      sendMessage: vi.fn(),
      approveMessage: vi.fn().mockResolvedValue({
        message: { ...finalMsg, status: 'sent' },
        scope_locked: false,
        buffered: false,
        pushed: false,
      }),
      rejectMessage: vi.fn(),
      listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
      saveApprovePreset: vi.fn(),
      deleteApprovePreset: vi.fn(),
      closeThread: vi.fn().mockRejectedValueOnce(new Error('db locked on close')),
      reopenThread: vi.fn(),
      deleteThread: vi.fn(),
      deleteMessage: vi.fn(),
      listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/ws', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/ws', strict_hitl: false, has_override: false,
        effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
        base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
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
    setStoreDependencies({ api, events: { connect: vi.fn(() => vi.fn()) } });

    const w = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();
    await w.find('main').findAll('button').find((b) => b.text().includes('Close fail test'))!.trigger('click');
    await flushPromises();
    await w.find('main').findAll('button').find((b) => b.text().includes('확인 및 스레드 종료'))!.trigger('click');
    await flushPromises();

    // approveMessage must have been called with empty/undefined comment, then closeThread called, and UI recovers cleanly
    expect(api.approveMessage).toHaveBeenCalledTimes(1);
    const approveArg = vi.mocked(api.approveMessage).mock.calls[0]![1];
    expect(approveArg?.comment ?? '').toBe('');
    expect(api.closeThread).toHaveBeenCalledWith('root-close-fail');

    w.unmount();
    resetStoreDependencies();
  });
});

// =============================================================================
// 3. SessionEventAccordion.vue & SessionDetailPane.vue
// =============================================================================

describe('AG-19 Stage 2 SessionEventAccordion.vue & SessionDetailPane.vue', () => {
  it('groups consecutive ALLOWs into independent collapsible accordions while keeping DENY (case-insensitive) always expanded with rule deep-link', async () => {
    const events: SessionEvent[] = [
      { timestamp: '2026-12-22T00:00:01Z', decision: 'allow', tool: 'read_file', target: 'a.go', rule_name: 'allow-rule' },
      { timestamp: '2026-12-22T00:00:02Z', decision: 'Allow', tool: 'read_file', target: 'b.go' },
      { timestamp: '2026-12-22T00:00:03Z', decision: 'DENY', tool: 'edit_file', target: 'contract/schema.ts', rule_name: 'dev-deny-contract', reason: 'PLAN only' },
      { timestamp: '2026-12-22T00:00:04Z', decision: 'allow', tool: 'run_command', target: 'make build' },
    ];

    const wrapper = mount(SessionEventAccordion, {
      props: { events, sessionMode: 'DEV' },
    });

    // DENY is immediately visible; ALLOW targets a.go / b.go / make build are collapsed!
    expect(wrapper.text()).toContain('contract/schema.ts');
    expect(wrapper.text()).toContain('dev-deny-contract');
    expect(wrapper.text()).not.toContain('a.go');
    expect(wrapper.text()).not.toContain('make build');

    // Click DENY rule -> emits openPolicyRule('DEV', 'dev-deny-contract')
    const ruleBtn = wrapper.findAll('button').find((b) => b.text().includes('dev-deny-contract'));
    expect(ruleBtn).toBeDefined();
    await ruleBtn!.trigger('click');
    expect(wrapper.emitted('openPolicyRule')).toEqual([['DEV', 'dev-deny-contract']]);

    // Expand ONLY the 1st ALLOW group (2건) -> a.go & b.go visible, 2nd group (make build) stays collapsed!
    const groupBtns = wrapper.findAll('button').filter((b) => /정상 도구 호출/.test(b.text()));
    expect(groupBtns).toHaveLength(2);
    await groupBtns[0]!.trigger('click');
    expect(wrapper.text()).toContain('a.go');
    expect(wrapper.text()).toContain('b.go');
    expect(wrapper.text()).not.toContain('make build');

    // ALLOW rule_name must NOT be clickable for policy rule jump
    const allowRuleBtn = wrapper.findAll('button').find((b) => b.text().includes('allow-rule'));
    expect(allowRuleBtn).toBeUndefined();

    wrapper.unmount();
  });

  it('SessionDetailPane resets accordion expansion when switching sessions (:key="session.id")', async () => {
    const sessA = makeSession({
      id: 'sess-A',
      events: [{ timestamp: '2026-12-22T00:00:01Z', decision: 'allow', tool: 'read_file', target: 'secret-a.go' }],
    });
    const sessB = makeSession({
      id: 'sess-B',
      events: [{ timestamp: '2026-12-22T00:00:02Z', decision: 'allow', tool: 'read_file', target: 'secret-b.go' }],
    });

    const wrapper = mount(SessionDetailPane, {
      props: { session: sessA, loading: false, error: null },
    });

    // Expand ALLOW group on sess-A
    const groupBtnA = wrapper.findAll('button').find((b) => /정상 도구 호출/.test(b.text()));
    expect(groupBtnA).toBeDefined();
    await groupBtnA!.trigger('click');
    expect(wrapper.text()).toContain('secret-a.go');

    // Switch to sess-B -> accordion MUST reset to collapsed (secret-b.go hidden!)
    await wrapper.setProps({ session: sessB });
    expect(wrapper.text()).not.toContain('secret-b.go');

    wrapper.unmount();
  });
});

// =============================================================================
// 4. PolicyCatalogPane.vue 4-Subtab & App.vue Re-Jump + approveAndClose Error Guard
// =============================================================================

describe('AG-19 Stage 2 PolicyCatalogPane 4-Subtab & App.vue Integration', () => {
  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
  });

  it('PolicyCatalogPane separates 4 horizontal tabs and auto-activates rules tab when highlightRuleName is passed', async () => {
    const policies: WorkspacePoliciesResponse = {
      workspace_root: '/ws',
      policy_source: 'guard-policy.yaml',
      rules: [{ name: 'dev-deny-tests', mode: 'DEV', type: 'write', patterns: ['**/*_test.go'] }],
    };

    const wrapper = mount(PolicyCatalogPane, {
      props: {
        policies,
        activeMode: 'dev',
        initialFocusSection: 'workflow',
        loading: false,
        error: null,
      },
    });

    // Initially on workflow tab -> rules list is hidden!
    expect(wrapper.text()).not.toContain('dev-deny-tests');

    // Switch to rules tab manually -> rules visible
    const rulesTab = wrapper.findAll('button').find((b) => b.text().includes('접근 규칙'));
    expect(rulesTab).toBeDefined();
    await rulesTab!.trigger('click');
    expect(wrapper.text()).toContain('dev-deny-tests');

    // Switch to trust tab -> rules hidden again
    const trustTab = wrapper.findAll('button').find((b) => b.text().includes('승인 모드'));
    await trustTab!.trigger('click');
    expect(wrapper.text()).not.toContain('dev-deny-tests');

    // Passing highlightRuleName auto-switches to rules tab
    await wrapper.setProps({ highlightRuleName: 'dev-deny-tests', initialFocusSection: 'rules' });
    expect(wrapper.text()).toContain('dev-deny-tests');

    wrapper.unmount();
  });

  it('App.vue: WF v2 re-jump returns to workflow tab after switching tabs, and approveAndClose aborts closeThread if approveMessage fails', async () => {
    const finalMsg = makeMessage({
      id: 'msg-final-app',
      root_id: 'root-final-app',
      type: 'review',
      from: { mode: 'plan' },
      to: { mode: 'human' },
      summary: 'Final report in App',
    });
    const threads: ThreadSummary[] = [
      {
        root_id: 'root-final-app',
        subject: 'Final report in App',
        thread_status: 'open',
        latest_message_id: 'msg-final-app',
        latest_type: 'review',
        latest_status: 'pending_approval',
        latest_from: { mode: 'plan' },
        latest_to: { mode: 'human' },
        has_pending_approval: true,
        has_waiting_response: false,
        message_count: 1,
        updated_at: '2026-12-22T00:00:00Z',
      },
    ];
    const overview: OverviewResponse = {
      workspace_root: '/ws',
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 1,
      active_threads_count: 1,
      closed_threads_count: 0,
      status_counts: { pending_approval: 1 },
      workflow: { enabled: true, source: 'db', version: 2, yaml_drift: false, recent_deny_count: 0 },
    };
    const tp: TrustPolicyResponse = {
      workspace_root: '/ws',
      strict_hitl: false,
      has_override: false,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
      available_modes: ['plan', 'dev', 'test', 'review'],
    };

    const api: ApiClient = {
      getOverview: vi.fn().mockResolvedValue(overview),
      listThreads: vi.fn().mockResolvedValue({ threads }),
      getThread: vi.fn().mockResolvedValue(makeThreadDetail({ root_id: 'root-final-app', subject: 'Final report in App', messages: [finalMsg] })),
      sendMessage: vi.fn(),
      approveMessage: vi.fn().mockRejectedValueOnce(new Error('approve conflict')),
      rejectMessage: vi.fn(),
      listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
      saveApprovePreset: vi.fn(),
      deleteApprovePreset: vi.fn(),
      closeThread: vi.fn().mockResolvedValue({ root_id: 'root-final-app', status: 'closed', updated_at: '2026-12-22T00:01:00Z' }),
      reopenThread: vi.fn(),
      deleteThread: vi.fn(),
      deleteMessage: vi.fn(),
      listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({
        workspace_root: '/ws',
        policy_source: 'guard-policy.yaml',
        rules: [{ name: 'dev-rule', mode: 'DEV', type: 'write', patterns: ['x'] }],
      }),
      getTrustPolicy: vi.fn().mockResolvedValue(tp),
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

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // 1. Open final report thread & click 확인 및 스레드 종료 when approveMessage fails -> closeThread MUST NOT be called!
    const row = wrapper.find('main').findAll('button').find((b) => b.text().includes('Final report in App'));
    await row!.trigger('click');
    await flushPromises();
    const closeCta = wrapper.find('main').findAll('button').find((b) => b.text().includes('확인 및 스레드 종료'));
    expect(closeCta).toBeDefined();
    await closeCta!.trigger('click');
    await flushPromises();
    expect(api.approveMessage).toHaveBeenCalledTimes(1);
    expect(api.closeThread).not.toHaveBeenCalled();

    // 2. Click WF v2 in header -> PolicyCatalog opens on workflow tab -> switch to 접근 규칙 -> click WF v2 AGAIN -> jumps back to workflow!
    const wfBtn = wrapper.find('header').findAll('button').find((b) => /WF\s*v2/.test(b.text()));
    expect(wfBtn).toBeDefined();
    await wfBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('워크플로우 가드');
    expect(wrapper.find('main').text()).not.toContain('dev-rule');

    const rulesTab = wrapper.find('main').findAll('button').find((b) => b.text().includes('접근 규칙'));
    await rulesTab!.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).toContain('dev-rule');

    // Re-click WF v2 in header -> MUST jump back to workflow tab (hiding dev-rule)!
    await wfBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.find('main').text()).not.toContain('dev-rule');

    wrapper.unmount();
  });
});
