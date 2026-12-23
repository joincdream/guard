import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';
import type {
  Message,
  PipelineStageNode,
  ThreadDetailResponse,
  ThreadSummary,
} from '../contract/schema';
import PipelineGraph from './thread/PipelineGraph.vue';
import StageInspector from './thread/StageInspector.vue';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';
import ThreadListPane from './thread/ThreadListPane.vue';

function makeSteps(modes: string[], overrides: Record<number, Partial<PipelineStageNode>> = {}): PipelineStageNode[] {
  return modes.map((mode, idx) => {
    const isLast = idx === modes.length - 1;
    return {
      step_id: `step-${idx + 1}`,
      step_index: idx + 1,
      mode,
      state: isLast ? 'running' : 'passed',
      is_current: isLast,
      handoff_type: 'task',
      latest_message_id: `m-${idx + 1}`,
      ...(overrides[idx] ?? {}),
    };
  });
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'm-1',
    root_id: 'root-ag21',
    board_path: '.guard/board/root-ag21.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-1' },
    to: { mode: 'dev', session_id: 'dev-1' },
    summary: 'AG-21 test message',
    status: 'sent',
    created_at: '2026-12-22T00:00:00Z',
    updated_at: '2026-12-22T00:00:00Z',
    ...overrides,
  };
}

// =============================================================================
// 1. PipelineGraph.vue: Step Keys, #N Indices, +N Truncation, hasHiddenAttention, JSDOM Guard
// =============================================================================

describe('AG-21 PipelineGraph.vue Execution Step Trail', () => {
  it('renders repeated modes with distinct #N step indices and emits unique step_id on click', async () => {
    const stages = makeSteps(['plan', 'review', 'plan', 'dev'], {
      3: { state: 'paused', is_current: true },
    });
    const wrapper = mount(PipelineGraph, {
      props: { stages, focusedStepId: 'step-3', interactive: true },
    });
    try {
      const buttons = wrapper.findAll('button');
      expect(buttons).toHaveLength(4);
      expect(buttons[0]!.text()).toContain('#1');
      expect(buttons[2]!.text()).toContain('#3');

      // Clicking #1 PLAN emits 'step-1', clicking #3 PLAN emits 'step-3' (no mode collision!)
      await buttons[0]!.trigger('click');
      await buttons[2]!.trigger('click');
      expect(wrapper.emitted('selectStage')).toEqual([['step-1'], ['step-3']]);
    } finally {
      wrapper.unmount();
    }
  });

  it('truncates to maxVisibleSteps, computes hiddenCount from totalSteps (20-step windowing), and emits expandTrail on +N click', async () => {
    // Simulate backend 20-step windowed payload for a 25-step thread (step-6..step-25)
    const windowedStages: PipelineStageNode[] = Array.from({ length: 20 }, (_, i) => ({
      step_id: `step-${i + 6}`,
      step_index: i + 6,
      mode: i % 2 === 0 ? 'dev' : 'test',
      state: i === 19 ? 'running' : 'passed',
      is_current: i === 19,
    }));

    const wrapper = mount(PipelineGraph, {
      props: {
        stages: windowedStages,
        totalSteps: 25,
        maxVisibleSteps: 5,
        focusedStepId: 'step-25',
        attentionLevel: 'none',
        interactive: true,
      },
    });
    try {
      // 1 (+20 badge) + 5 visible steps = 6 buttons
      const buttons = wrapper.findAll('button');
      expect(buttons).toHaveLength(6);
      const badge = buttons[0]!;
      expect(badge.text()).toContain('+20');
      expect(badge.attributes('title')).toContain('이전 20개 단계 보기');
      // Last 5 steps are #21..#25
      expect(buttons[1]!.text()).toContain('#21');
      expect(buttons[5]!.text()).toContain('#25');

      // Clicking +20 emits expandTrail and NOT selectStage
      await badge.trigger('click');
      expect(wrapper.emitted('expandTrail')).toHaveLength(1);
      expect(wrapper.emitted('selectStage')).toBeUndefined();
    } finally {
      wrapper.unmount();
    }
  });

  it('highlights +N badge with blocked/wait semantic tone ONLY when focusedStepId is hidden behind truncation', async () => {
    const stages = makeSteps(['plan', 'dev', 'test', 'review', 'plan', 'dev', 'test'], {
      0: { state: 'blocked' },
      6: { state: 'running', is_current: true },
    });

    // Case 1: focusedStepId='step-1' is HIDDEN + attentionLevel='blocked' -> blocked tone + warning tooltip
    const wBlocked = mount(PipelineGraph, {
      props: {
        stages,
        maxVisibleSteps: 5,
        focusedStepId: 'step-1',
        attentionLevel: 'blocked',
        interactive: true,
      },
    });
    try {
      const badge = wBlocked.findAll('button')[0]!;
      expect(badge.text()).toContain('+2');
      expect(badge.text()).toContain('!');
      expect(badge.attributes('class')).toContain('status-blocked');
      expect(badge.attributes('title')).toContain('확인 필요 항목 있음');
    } finally {
      wBlocked.unmount();
    }

    // Case 2: focusedStepId='step-2' is HIDDEN + attentionLevel='wait' -> wait tone + warning tooltip
    const wWait = mount(PipelineGraph, {
      props: {
        stages,
        maxVisibleSteps: 5,
        focusedStepId: 'step-2',
        attentionLevel: 'wait',
        interactive: true,
      },
    });
    try {
      const badge = wWait.findAll('button')[0]!;
      expect(badge.text()).toContain('+2');
      expect(badge.text()).toContain('⏸');
      expect(badge.attributes('class')).toContain('status-wait');
      expect(badge.attributes('title')).toContain('확인 필요 항목 있음');
    } finally {
      wWait.unmount();
    }

    // Case 3: focusedStepId='step-7' is VISIBLE + attentionLevel='blocked' -> neutral tone (NOT hidden attention!)
    const wVisible = mount(PipelineGraph, {
      props: {
        stages,
        maxVisibleSteps: 5,
        focusedStepId: 'step-7',
        attentionLevel: 'blocked',
        interactive: true,
      },
    });
    try {
      const badge = wVisible.findAll('button')[0]!;
      expect(badge.text()).toContain('+2');
      expect(badge.attributes('class')).not.toContain('status-blocked');
      expect(badge.attributes('class')).not.toContain('status-wait');
      expect(badge.attributes('title')).toContain('이전 2개 단계 보기');
    } finally {
      wVisible.unmount();
    }
  });

  it('EDGE CASE: handles missing scrollIntoView in jsdom without throwing and invokes it when defined', async () => {
    const stages = makeSteps(['plan', 'dev', 'test']);
    const original = Element.prototype.scrollIntoView;
    // Explicitly remove scrollIntoView to verify jsdom guard
    // @ts-expect-error testing undefined scrollIntoView in jsdom
    Element.prototype.scrollIntoView = undefined;
    try {
      const w = mount(PipelineGraph, {
        props: { stages, focusedStepId: 'step-3', interactive: true },
      });
      await flushPromises();
      await w.setProps({ focusedStepId: 'step-1' });
      await flushPromises();
      w.unmount();
    } finally {
      Element.prototype.scrollIntoView = original;
    }

    const spy = vi.fn();
    Element.prototype.scrollIntoView = spy;
    try {
      const w = mount(PipelineGraph, {
        props: { stages, focusedStepId: 'step-3', interactive: true },
      });
      await flushPromises();
      await w.setProps({ focusedStepId: 'step-1' });
      await flushPromises();
      expect(spy).toHaveBeenCalled();
      w.unmount();
    } finally {
      Element.prototype.scrollIntoView = original;
    }
  });
});

// =============================================================================
// 2. ThreadListPane.vue: 5/4 Truncation, step_id Stop-Propagation, Legacy 1-2 Step Fallback
// =============================================================================

describe('AG-21 ThreadListPane.vue Trail Integration', () => {
  it('applies maxVisibleSteps=5 on intervention cards, maxVisibleSteps=4 on autonomous rows, and emits step_id once', async () => {
    const waitStages = makeSteps(['plan', 'review', 'plan', 'dev', 'test', 'dev', 'test'], {
      6: { state: 'paused', is_current: true },
    });
    const autoStages = makeSteps(['plan', 'review', 'plan', 'dev', 'test', 'dev', 'test'], {
      6: { state: 'running', is_current: true },
    });

    const waitThread: ThreadSummary = {
      root_id: 'r-wait-7',
      subject: '7-Step Intervention Thread',
      thread_status: 'open',
      latest_message_id: 'm-7',
      latest_type: 'verify',
      latest_status: 'pending_approval',
      latest_from: { mode: 'dev' },
      latest_to: { mode: 'test' },
      has_pending_approval: true,
      has_waiting_response: false,
      message_count: 6,
      updated_at: '2026-12-22T00:00:00Z',
      pipeline: {
        attention_level: 'wait',
        attention_reason: 'TEST 전달 승인 대기',
        focus_stage: 'test',
        focus_step_id: 'step-7',
        total_steps: 7,
        stages: waitStages,
      },
    };
    const autoThread: ThreadSummary = {
      root_id: 'r-auto-7',
      subject: '7-Step Autonomous Thread',
      thread_status: 'open',
      latest_message_id: 'm-7',
      latest_type: 'verify',
      latest_status: 'sent',
      latest_from: { mode: 'dev' },
      latest_to: { mode: 'test' },
      has_pending_approval: false,
      has_waiting_response: false,
      message_count: 6,
      updated_at: '2026-12-22T00:00:00Z',
      pipeline: {
        attention_level: 'none',
        focus_stage: 'test',
        focus_step_id: 'step-7',
        total_steps: 7,
        stages: autoStages,
      },
    };

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [waitThread, autoThread],
        loading: false,
        modeFilter: '',
      },
    });
    try {
      // Intervention card (7 steps, max 5) -> +2 badge; Autonomous row (7 steps, max 4) -> +3 badge
      expect(wrapper.text()).toContain('+2');
      expect(wrapper.text()).toContain('+3');

      // Clicking #6 DEV inside intervention card emits selectThread('r-wait-7', 'step-6') ONCE
      const step6Btn = wrapper.findAll('button').find((b) => b.text().includes('#6') && b.text().toUpperCase().includes('DEV'));
      expect(step6Btn).toBeDefined();
      await step6Btn!.trigger('click');
      expect(wrapper.emitted('selectThread')).toEqual([['r-wait-7', 'step-6']]);
    } finally {
      wrapper.unmount();
    }
  });

  it('EDGE CASE: legacy thread without pipeline falls back to 1-2 actual steps instead of fixed 5 slots', () => {
    const legacy: ThreadSummary = {
      root_id: 'r-legacy',
      subject: 'Legacy Without Pipeline',
      thread_status: 'open',
      latest_message_id: 'm-1',
      latest_type: 'task',
      latest_status: 'pending_approval',
      latest_from: { mode: 'plan' },
      latest_to: { mode: 'dev' },
      has_pending_approval: true,
      has_waiting_response: false,
      message_count: 1,
      updated_at: '2026-12-22T00:00:00Z',
      pipeline: undefined,
    };

    const wrapper = mount(ThreadListPane, {
      props: { viewTitle: '진행 중', threads: [legacy], loading: false, modeFilter: '' },
    });
    try {
      // Should NOT synthesize unexecuted TEST/REVIEW/HUMAN slots
      const stepButtons = wrapper
        .findAll('button')
        .filter((b) => /PLAN|DEV|TEST|REVIEW|HUMAN/.test((b.attributes('aria-label') ?? '').toUpperCase()));
      expect(stepButtons).toHaveLength(2);
    } finally {
      wrapper.unmount();
    }
  });
});

// =============================================================================
// 3. ThreadDetailPane.vue & StageInspector.vue: SSE Focus Stability, Past HUMAN Inspector, Incoming/Outgoing/RejectReason
// =============================================================================

describe('AG-21 ThreadDetailPane.vue & StageInspector.vue', () => {
  it('preserves user focus on past step during SSE trail updates, follows latest when viewing tail, and allows inspecting past completed HUMAN step', async () => {
    const oldHumanMsg = makeMessage({
      id: 'm-human-old',
      type: 'review',
      from: { mode: 'plan' },
      to: { mode: 'human' },
      status: 'sent',
      summary: '1차 최종 보고 완료',
    });
    const livePendingHuman = makeMessage({
      id: 'm-human-live',
      type: 'review',
      from: { mode: 'plan' },
      to: { mode: 'human' },
      status: 'pending_approval',
      summary: '2차 최종 보고 승인 대기',
    });

    const initialDetail: ThreadDetailResponse = {
      root_id: 'r-sse',
      subject: 'SSE Focus Stability Thread',
      thread_status: 'open',
      board_path: '.guard/board/r-sse.md',
      board_markdown: '',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [oldHumanMsg, livePendingHuman],
      pipeline: {
        attention_level: 'wait',
        focus_stage: 'human',
        focus_step_id: 'step-4',
        total_steps: 4,
        stages: [
          {
            step_id: 'step-1',
            step_index: 1,
            mode: 'plan',
            state: 'passed',
            is_current: false,
            latest_message_id: 'm-human-old',
            artifact: {
              direction: 'outgoing',
              message_id: 'm-human-old',
              from_mode: 'plan',
              to_mode: 'human',
              handoff_type: 'review',
              status: 'sent',
              description: '과거 PLAN 산출물',
            },
          },
          {
            step_id: 'step-2',
            step_index: 2,
            mode: 'human',
            state: 'passed',
            is_current: false,
            latest_message_id: 'm-human-old',
            artifact: {
              direction: 'incoming',
              message_id: 'm-human-old',
              from_mode: 'plan',
              to_mode: 'human',
              handoff_type: 'review',
              status: 'sent',
              description: '과거 1차 HUMAN 보고 이력',
            },
          },
          {
            step_id: 'step-3',
            step_index: 3,
            mode: 'plan',
            state: 'passed',
            is_current: false,
            latest_message_id: 'm-human-live',
          },
          {
            step_id: 'step-4',
            step_index: 4,
            mode: 'human',
            state: 'paused',
            is_current: true,
            latest_message_id: 'm-human-live',
          },
        ],
      },
    };

    const wrapper = mount(ThreadDetailPane, {
      props: {
        thread: initialDetail,
        loading: false,
        actionPendingId: null,
        error: null,
        sessions: [],
        presets: [],
        initialFocusStage: 'step-4',
      },
    });
    try {
      // 1. Trail header summary shows total steps & current step
      expect(wrapper.text()).toContain('총 4단계');
      expect(wrapper.text()).toContain('#4 HUMAN');

      // 2. AG-22: Focusing live pending HUMAN step (#4) renders StageInspector alongside compact DecisionSummaryCard
      expect(wrapper.text()).toContain('단계 인스펙터');
      expect(wrapper.text()).toContain('승인 후 종료');

      // 3. Clicking past completed HUMAN step (#2) MUST show StageInspector with past report artifact!
      const step2Btn = wrapper.findAll('button').find((b) => b.text().includes('#2') && b.text().toUpperCase().includes('HUMAN'));
      expect(step2Btn).toBeDefined();
      await step2Btn!.trigger('click');
      expect(wrapper.text()).toContain('과거 1차 HUMAN 보고 이력');
      expect(wrapper.text()).toContain('과거 단계');

      // 4. SSE appends step-5 while user is inspecting past step-2 -> focus MUST STAY on step-2!
      const sseDetail: ThreadDetailResponse = {
        ...initialDetail,
        pipeline: {
          ...initialDetail.pipeline!,
          focus_step_id: 'step-5',
          focus_stage: 'dev',
          total_steps: 5,
          stages: [
            ...initialDetail.pipeline!.stages.map((s) => ({ ...s, is_current: false })),
            {
              step_id: 'step-5',
              step_index: 5,
              mode: 'dev',
              state: 'running',
              is_current: true,
              latest_message_id: 'm-new-dev',
              artifact: {
                direction: 'incoming',
                message_id: 'm-new-dev',
                from_mode: 'plan',
                to_mode: 'dev',
                handoff_type: 'task',
                status: 'sent',
                description: '새로 추가된 DEV 단계',
              },
            },
          ],
        },
      };
      await wrapper.setProps({ thread: sseDetail });
      expect(wrapper.text()).toContain('과거 1차 HUMAN 보고 이력');
      expect(wrapper.text()).not.toContain('새로 추가된 DEV 단계');

      // 5. 2nd-order EDGE CASE: If currently focused step-2 is deleted (removed from stages), focus recovers safely to latest/focus step!
      const deletedDetail: ThreadDetailResponse = {
        ...sseDetail,
        pipeline: {
          ...sseDetail.pipeline!,
          stages: sseDetail.pipeline!.stages.filter((s) => s.step_id !== 'step-2'),
        },
      };
      await wrapper.setProps({ thread: deletedDetail });
      expect(wrapper.text()).toContain('새로 추가된 DEV 단계');
    } finally {
      wrapper.unmount();
    }
  });

  it('StageInspector renders #N header, current/past badge, incoming vs outgoing artifact title, and reject_reason block', async () => {
    const incomingCurrent: PipelineStageNode = {
      step_id: 'step-5',
      step_index: 5,
      mode: 'dev',
      state: 'running',
      is_current: true,
      artifact: {
        direction: 'incoming',
        message_id: 'm-5',
        from_mode: 'review',
        to_mode: 'dev',
        handoff_type: 'fix',
        status: 'sent',
        description: '리뷰 피드백 반영',
      },
    };
    const wrapper = mount(StageInspector, {
      props: { stage: incomingCurrent, threadStatus: 'open' },
    });
    try {
      expect(wrapper.text()).toMatch(/#5\s*dev/i);
      expect(wrapper.text()).toContain('현재 단계');
      expect(wrapper.text()).toContain('받은 작업');

      // Switch to past rejected outgoing step with reject_reason
      const outgoingRejected: PipelineStageNode = {
        step_id: 'step-2',
        step_index: 2,
        mode: 'dev',
        state: 'invalidated',
        is_current: false,
        reason: '반려 후 재시도됨',
        artifact: {
          direction: 'outgoing',
          message_id: 'm-2',
          from_mode: 'dev',
          to_mode: 'test',
          handoff_type: 'verify',
          status: 'rejected',
          description: '1차 검증 요청',
          reject_reason: '경계 케이스 테스트 누락으로 반려',
        },
      };
      await wrapper.setProps({ stage: outgoingRejected });
      expect(wrapper.text()).toMatch(/#2\s*dev/i);
      expect(wrapper.text()).toContain('과거 단계');
      expect(wrapper.text()).toContain('넘긴 작업');
      expect(wrapper.text()).toContain('경계 케이스 테스트 누락으로 반려');
      expect(wrapper.html()).toContain('border-status-blocked-border');
    } finally {
      wrapper.unmount();
    }
  });
});
