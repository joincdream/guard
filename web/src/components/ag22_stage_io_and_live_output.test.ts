import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import { createGuardApi } from '../api/guardApi';
import type { ApiClient, EventStreamClient, EventStreamHandlers } from '../contract/api';
import type {
  ApprovePreset,
  Message,
  OverviewResponse,
  PipelineStageNode,
  SessionOutputResponse,
  SessionView,
  StageArtifact,
  ThreadDetailResponse,
  ThreadSummary,
  TrustPolicyResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { useSessionStore } from '../stores/useSessionStore';
import SessionDetailPane from './session/SessionDetailPane.vue';
import DecisionSummaryCard from './thread/DecisionSummaryCard.vue';
import MessageCard from './thread/MessageCard.vue';
import StageInspector from './thread/StageInspector.vue';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-1',
    root_id: 'root-ag22',
    board_path: '.guard/board/root-ag22.md',
    type: 'verify',
    from: { mode: 'dev', session_id: 'dev-01' },
    to: { mode: 'test', session_id: 'test-01' },
    summary: 'AG-22 구현 검증 요청',
    status: 'pending_approval',
    references: ['https://jira.example.com/browse/AG-22', 'AG-22', 'doc/task/30_ag22_stage_io_and_live_output_plan.md'],
    targets: ['web/src/components/**'],
    payload: '## 요약\n구현 완료',
    created_at: '2026-12-23T05:00:00Z',
    updated_at: '2026-12-23T05:00:00Z',
    ...overrides,
  };
}

function makeArtifact(overrides: Partial<StageArtifact> = {}): StageArtifact {
  return {
    direction: 'outgoing',
    message_id: 'msg-art-1',
    from_mode: 'plan',
    to_mode: 'dev',
    handoff_type: 'task',
    status: 'sent',
    description: '설계서 기반 구현 위임',
    details: {
      goal: '좌/우 I/O 비교 뷰 구축',
      acceptance_criteria: ['AC-1: 2컬럼 비교', 'AC-2: XSS 차단'],
      out_of_scope: ['xterm.js 풀 터미널'],
    },
    payload: '상세 구현 명세 본문입니다.',
    references: ['https://jira.example.com/browse/AG-22', 'AG-22', 'doc/task/30_ag22_stage_io_and_live_output_plan.md'],
    targets: ['web/src/**'],
    board_path: '.guard/board/root-ag22.md',
    created_at: '2026-12-23T05:00:00Z',
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-01',
    mode: 'DEV',
    state: 'ACTIVE',
    activity_state: 'working',
    current_tool: 'run_command',
    last_activity_at: '2026-12-23T05:10:00Z',
    pid: 4242,
    workspace: '/ws',
    active_root_id: 'root-ag22',
    violation_count: 0,
    created_at: '2026-12-23T04:00:00Z',
    updated_at: '2026-12-23T05:10:00Z',
    events: [
      { timestamp: '2026-12-23T05:01:00Z', decision: 'allow', tool: 'read_file', target: 'a.ts' },
      { timestamp: '2026-12-23T05:02:00Z', decision: 'allow', tool: 'edit_file', target: 'b.ts' },
      { timestamp: '2026-12-23T05:03:00Z', decision: 'allow', tool: 'run_command', target: 'make build' },
      { timestamp: '2026-12-23T05:04:00Z', decision: 'allow', tool: 'run_command', target: 'make lint-frontend' },
    ],
    ...overrides,
  };
}

function makeThreadDetail(overrides: Partial<ThreadDetailResponse> = {}): ThreadDetailResponse {
  return {
    root_id: 'root-ag22',
    subject: 'AG-22 Stage I/O Redesign',
    thread_status: 'open',
    board_path: '.guard/board/root-ag22.md',
    board_markdown: '# Board\nFull log here',
    git_diff_stat: { available: true, summary: '2 files changed', files: ['web/src/App.vue', 'web/src/styles/tokens.css'] },
    sender_violations: { 'dev-01': 0 },
    sensitive_boundary: { touched_files_count: 2, boundary_tags: ['tokens.css'], sensitive_paths: ['web/src/styles/tokens.css'] },
    messages: [makeMessage()],
    ...overrides,
  };
}

// =============================================================================
// 1. StageInspector.vue — 6 Stage States + Legacy Artifact Compat + Payload Collapse
// =============================================================================

describe('AG-22 StageInspector.vue — 6-State Left/Right I/O Mapping & Legacy Compat', () => {
  it('State 1 (#1 First step without incoming_artifact): Left shows Origin Context (subject, goal, AC, out_of_scope, classified refs), Right shows Outgoing Artifact', () => {
    const stage1: PipelineStageNode = {
      step_id: 'step-1',
      step_index: 1,
      mode: 'plan',
      state: 'passed',
      is_current: false,
      outgoing_artifact: makeArtifact({
        direction: 'outgoing',
        from_mode: 'plan',
        to_mode: 'dev',
        description: 'PLAN 1단계 설계 완료',
      }),
    };

    const wrapper = mount(StageInspector, {
      props: {
        stage: stage1,
        threadStatus: 'open',
        threadSubject: 'AG-22 스레드 제목',
      },
    });

    const text = wrapper.text();
    expect(text).toContain('작업 기점');
    expect(text).toContain('AG-22 스레드 제목');
    expect(text).toContain('좌/우 I/O 비교 뷰 구축');
    expect(text).toContain('AC-1: 2컬럼 비교');
    expect(text).toContain('xterm.js 풀 터미널');
    expect(text).toContain('PLAN 1단계 설계 완료');
    // External link rendered as safe anchor
    expect(wrapper.findAll('a').some((a) => a.attributes('href') === 'https://jira.example.com/browse/AG-22')).toBe(true);
    wrapper.unmount();
  });

  it('State 2 (Completed intermediate step with incoming + outgoing): renders BOTH Left Input and Right Output side-by-side with approve_comment & reject_reason', () => {
    const stage2: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'passed',
      is_current: false,
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm-in',
        from_mode: 'plan',
        to_mode: 'dev',
        description: '입력 요구사항 A',
        approve_comment: '토큰 규약 엄수',
      }),
      outgoing_artifact: makeArtifact({
        direction: 'outgoing',
        message_id: 'm-out',
        from_mode: 'dev',
        to_mode: 'test',
        handoff_type: 'verify',
        description: '출력 결과물 B',
        details: { changes_summary: '컴포넌트 개편 완료', test_commands: ['make test-frontend'] },
        reject_reason: '이전 반려 사유 예시',
      }),
    };

    const wrapper = mount(StageInspector, {
      props: { stage: stage2, threadStatus: 'open' },
    });

    const text = wrapper.text();
    expect(text).toContain('입력 요구사항 A');
    expect(text).toContain('토큰 규약 엄수');
    expect(text).toContain('출력 결과물 B');
    expect(text).toContain('컴포넌트 개편 완료');
    expect(text).toContain('make test-frontend');
    expect(text).toContain('이전 반려 사유 예시');
    wrapper.unmount();
  });

  it('State 3a (Pending approval with prevStage.incoming_artifact): Left shows prevStage request, Right shows pending submitted result (1:1 comparison)', () => {
    const prevDev: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'passed',
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm-plan-to-dev',
        from_mode: 'plan',
        to_mode: 'dev',
        description: 'DEV가 받았던 원래 지시',
      }),
      outgoing_artifact: makeArtifact({
        direction: 'outgoing',
        message_id: 'm-dev-to-test',
        from_mode: 'dev',
        to_mode: 'test',
        status: 'pending_approval',
        description: 'DEV가 제출한 검증 요청',
      }),
    };
    const pendingTest: PipelineStageNode = {
      step_id: 'step-3',
      step_index: 3,
      mode: 'test',
      state: 'paused',
      is_current: true,
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm-dev-to-test',
        from_mode: 'dev',
        to_mode: 'test',
        handoff_type: 'verify',
        status: 'pending_approval',
        description: 'DEV가 제출한 검증 요청',
      }),
    };

    const wrapper = mount(StageInspector, {
      props: { stage: pendingTest, prevStage: prevDev, threadStatus: 'open' },
    });

    const text = wrapper.text();
    expect(text).toContain('DEV가 받았던 원래 지시');
    expect(text).toContain('DEV가 제출한 검증 요청');
    wrapper.unmount();
  });

  it('State 3b (First pending approval #1->#2 where prevStage has NO incoming_artifact): Left shows incoming_artifact, Right shows Pre-Approval Context (session, scope lock, git diff)', () => {
    const prevPlan: PipelineStageNode = {
      step_id: 'step-1',
      step_index: 1,
      mode: 'plan',
      state: 'passed',
      outgoing_artifact: makeArtifact({ message_id: 'm1', status: 'pending_approval' }),
    };
    const pendingDev: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'paused',
      is_current: true,
      session_id: 'dev-01',
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm1',
        from_mode: 'plan',
        to_mode: 'dev',
        status: 'pending_approval',
        description: '최초 승인 대기 DEV 작업',
        targets: ['internal/core/**'],
      }),
    };

    const wrapper = mount(StageInspector, {
      props: {
        stage: pendingDev,
        prevStage: prevPlan,
        threadStatus: 'open',
        boundSession: makeSession({ id: 'dev-01', state: 'IDLE' }),
        gitDiff: { available: true, summary: '1 file changed', files: ['web/src/App.vue'] },
      },
    });

    const text = wrapper.text();
    expect(text).toContain('최초 승인 대기 DEV 작업');
    expect(text).toContain('internal/core/**');
    expect(text).toContain('web/src/App.vue');
    wrapper.unmount();
  });

  it('State 4 (Running step with incoming && !outgoing): Left shows incoming_artifact, Right shows In-Progress (recent tool calls max 5 + gitDiff + waiting text)', () => {
    const runningDev: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'running',
      is_current: true,
      session_id: 'dev-01',
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm1',
        from_mode: 'plan',
        to_mode: 'dev',
        status: 'sent',
        description: '진행 중인 DEV 입력',
      }),
    };
    const sess = makeSession({
      events: [
        { timestamp: '2026-12-23T05:01:00Z', decision: 'allow', tool: 'read_file', target: 'f1.go' },
        { timestamp: '2026-12-23T05:02:00Z', decision: 'allow', tool: 'read_file', target: 'f2.go' },
        { timestamp: '2026-12-23T05:03:00Z', decision: 'allow', tool: 'read_file', target: 'f3.go' },
        { timestamp: '2026-12-23T05:04:00Z', decision: 'allow', tool: 'read_file', target: 'f4.go' },
        { timestamp: '2026-12-23T05:05:00Z', decision: 'allow', tool: 'read_file', target: 'f5.go' },
        { timestamp: '2026-12-23T05:06:00Z', decision: 'allow', tool: 'edit_file', target: 'f6.go' },
      ],
    });

    const wrapper = mount(StageInspector, {
      props: {
        stage: runningDev,
        threadStatus: 'open',
        boundSession: sess,
        gitDiff: { available: true, files: ['modified.go'] },
      },
    });

    const text = wrapper.text();
    expect(text).toContain('진행 중인 DEV 입력');
    expect(text).toContain('다음 Handoff 작성 대기 중');
    expect(text).toContain('modified.go');
    expect(text).toContain('f6.go');
    // At most 5 recent tool calls displayed (oldest f1.go should be omitted!)
    expect(text).not.toContain('f1.go');
    wrapper.unmount();
  });

  it('State 5 (HUMAN step): Left shows prevStage.incoming_artifact, Right shows final report / escalation incoming_artifact', () => {
    const prevPlan: PipelineStageNode = {
      step_id: 'step-4',
      step_index: 4,
      mode: 'plan',
      state: 'passed',
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm-review-to-plan',
        from_mode: 'review',
        to_mode: 'plan',
        description: 'REVIEW 최종 승인 회신',
      }),
    };
    const humanStep: PipelineStageNode = {
      step_id: 'step-5',
      step_index: 5,
      mode: 'human',
      state: 'paused',
      is_current: true,
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        message_id: 'm-final',
        from_mode: 'plan',
        to_mode: 'human',
        handoff_type: 'review',
        status: 'pending_approval',
        description: 'AG-22 최종 완료 보고서',
      }),
    };

    const wrapper = mount(StageInspector, {
      props: { stage: humanStep, prevStage: prevPlan, threadStatus: 'open' },
    });

    const text = wrapper.text();
    expect(text).toContain('REVIEW 최종 승인 회신');
    expect(text).toContain('AG-22 최종 완료 보고서');
    wrapper.unmount();
  });

  it('BACKWARD COMPAT DEFECT PROBE: legacy stage.artifact WITHOUT direction or incoming/outgoing_artifact MUST still render description, attempt_count, approve_comment, and references', () => {
    const legacyStage: PipelineStageNode = {
      mode: 'dev',
      state: 'passed',
      artifact: {
        // NOTE: direction intentionally omitted (optional per contract/schema.ts!)
        message_id: 'msg-legacy-3',
        from_mode: 'dev',
        to_mode: 'test',
        handoff_type: 'verify',
        status: 'sent',
        attempt_count: 3,
        description: '레거시 3차 구현 전달',
        approve_comment: '경계 케이스 검증',
        references: ['doc/review/legacy.md'],
      },
    };

    const wrapper = mount(StageInspector, {
      props: { stage: legacyStage, threadStatus: 'open' },
    });

    expect(wrapper.text()).toContain('레거시 3차 구현 전달');
    expect(wrapper.text()).toContain('3차 전달');
    expect(wrapper.text()).toContain('경계 케이스 검증');
    expect(wrapper.text()).toContain('legacy.md');
    wrapper.unmount();
  });

  it('Long payload (>600 chars) is collapsed by default with toggle button and expands cleanly', async () => {
    const tailMarker = 'UNIQUE_END_MARKER_999';
    const longPayload = 'A'.repeat(650) + tailMarker;
    const stage: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'passed',
      outgoing_artifact: makeArtifact({
        direction: 'outgoing',
        payload: longPayload,
      }),
    };

    const wrapper = mount(StageInspector, {
      props: { stage, threadStatus: 'open' },
    });

    // Check payload collapse: either text truncated OR CSS max-h/line-clamp applied, and button toggles to 접기
    const expandBtn = wrapper.findAll('button').find((b) => b.text().includes('본문 펼치기'));
    expect(expandBtn).toBeDefined();
    const htmlBefore = wrapper.html();
    expect(
      !wrapper.text().includes(tailMarker) || htmlBefore.includes('line-clamp') || htmlBefore.includes('max-h-'),
      `payload >600 chars is neither truncated nor visually clamped before expand! html=${htmlBefore.slice(0, 800)}`,
    ).toBe(true);
    await expandBtn!.trigger('click');
    expect(wrapper.text()).toContain(tailMarker);
    expect(wrapper.text()).toContain('본문 접기');
    wrapper.unmount();
  });
});

// =============================================================================
// 2. StageInspector.vue — Bottom Collapsible Guardrails & Exception Promotion
// =============================================================================

describe('AG-22 StageInspector.vue — Guardrail Collapse & Exception Promotion', () => {
  it('collapses guardrails by default when clean, auto-expands & promotes header badge on violation/deny/invalidation, and collapses again when switching to a clean stage', async () => {
    const cleanStage: PipelineStageNode = {
      step_id: 'step-1',
      step_index: 1,
      mode: 'plan',
      state: 'passed',
      deny_count: 0,
      guardrails: [
        { kind: 'deterministic', category: 'policy', label: '정책 샌드박스', status: 'applied', detail: '클린 디테일' },
        { kind: 'semantic', category: 'mode_semantics', label: '모드 시맨틱', status: 'applied', detail: '총괄 기획자' },
      ],
    };

    const wrapper = mount(StageInspector, {
      props: { stage: cleanStage, threadStatus: 'open' },
    });

    // Clean stage: collapsed by default (detail hidden) and NO warning badge in header
    expect(wrapper.text()).not.toContain('클린 디테일');
    expect(wrapper.text()).not.toContain('가드레일 경고');

    // Manual expand reveals 2-track cards
    const toggleBtn = wrapper.findAll('button').find((b) => b.text().includes('펼치기'));
    expect(toggleBtn).toBeDefined();
    await toggleBtn!.trigger('click');
    expect(wrapper.text()).toContain('클린 디테일');
    expect(wrapper.text()).toContain('총괄 기획자');

    // Switch to violated stage -> auto-expanded + header warning chip promoted!
    const violatedStage: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'blocked',
      deny_count: 2,
      guardrails: [
        { kind: 'deterministic', category: 'policy', label: '정책 샌드박스', status: 'violated', detail: 'DENY 2건', rule_name: 'dev-deny-contract' },
      ],
    };
    await wrapper.setProps({ stage: violatedStage });
    expect(wrapper.text()).toContain('가드레일 경고');
    expect(wrapper.text()).toContain('DENY 2건');
    expect(wrapper.text()).toContain('dev-deny-contract');

    // Clicking rule button emits openPolicyRule('dev', 'dev-deny-contract')
    const ruleBtn = wrapper.findAll('button').find((b) => b.text().includes('dev-deny-contract'));
    expect(ruleBtn).toBeDefined();
    await ruleBtn!.trigger('click');
    expect(wrapper.emitted('openPolicyRule')).toEqual([['dev', 'dev-deny-contract']]);

    // Switch BACK to clean stage -> MUST collapse again (not stay stuck open from previous stage!)
    await wrapper.setProps({ stage: cleanStage });
    expect(wrapper.text()).not.toContain('클린 디테일');
    expect(wrapper.text()).not.toContain('가드레일 경고');
    wrapper.unmount();
  });

  it('promotes header warning badge when gate_invalidated=true or deny_count>0 even without violated guardrail check', () => {
    const invalidatedStage: PipelineStageNode = {
      step_id: 'step-3',
      step_index: 3,
      mode: 'test',
      state: 'invalidated',
      gate_invalidated: true,
      deny_count: 0,
      guardrails: [{ kind: 'deterministic', category: 'gate', label: '게이트', status: 'pending', detail: '재검증 필요' }],
    };

    const wrapper = mount(StageInspector, {
      props: { stage: invalidatedStage, threadStatus: 'open' },
    });
    expect(wrapper.text()).toContain('가드레일 경고');
    wrapper.unmount();
  });
});

// =============================================================================
// 3. StageInspector.vue & SessionDetailPane.vue — Live PTY Output & Quick Prompt
// =============================================================================

describe('AG-22 Live Session Output Preview & Quick Prompt Bar', () => {
  it('StageInspector shows 6-line preview with expand toggle, empty state, unsupported_launcher fallback (can_prompt=true), socket_unavailable (can_prompt=false), and hides bar on closed/past stages', async () => {
    const currentStage: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'running',
      is_current: true,
      session_id: 'dev-01',
    };
    const sess = makeSession({ id: 'dev-01', paused: false });
    const twelveLines = Array.from({ length: 12 }, (_, i) => `OUTPUT_LINE_${i + 1}`);

    const wrapper = mount(StageInspector, {
      props: {
        stage: currentStage,
        threadStatus: 'open',
        boundSession: sess,
        sessionOutput: {
          session_id: 'dev-01',
          available: true,
          lines: twelveLines,
          can_prompt: true,
          updated_at: '2026-12-23T05:10:00Z',
        },
      },
    });

    // Shows latest 6 lines by default (OUTPUT_LINE_7..12), hiding older OUTPUT_LINE_1
    expect(wrapper.text()).toContain('OUTPUT_LINE_12');
    expect(wrapper.text()).not.toContain('OUTPUT_LINE_1\n');
    const expandOutBtn = wrapper.findAll('button').find((b) => b.text().includes('전체 펼치기') && b.text().includes('12'));
    expect(expandOutBtn).toBeDefined();
    await expandOutBtn!.trigger('click');
    expect(wrapper.text()).toContain('OUTPUT_LINE_1');

    // Quick prompt: whitespace-only does NOT emit; valid text emits sendPrompt and clears input
    const input = wrapper.find('input[type="text"]');
    expect(input.exists()).toBe(true);
    expect(input.attributes('maxlength')).toBe('2000');
    await input.setValue('   ');
    await input.trigger('keydown.enter');
    expect(wrapper.emitted('sendPrompt')).toBeUndefined();

    await input.setValue('go test -race ./...');
    await input.trigger('keydown.enter');
    expect(wrapper.emitted('sendPrompt')).toEqual([['dev-01', 'go test -race ./...']]);

    // Refresh & Pause buttons emit properly
    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('새로고침'));
    await refreshBtn!.trigger('click');
    expect(wrapper.emitted('refreshOutput')).toEqual([['dev-01']]);

    const pauseBtn = wrapper.findAll('button').find((b) => b.text().includes('일시정지'));
    await pauseBtn!.trigger('click');
    expect(wrapper.emitted('pauseSession')).toEqual([['dev-01']]);

    // Empty output state
    await wrapper.setProps({
      sessionOutput: { session_id: 'dev-01', available: true, lines: [], can_prompt: true },
    });
    expect(wrapper.text()).toContain('아직 캡처된 터미널 출력이 없습니다.');

    // Legacy launcher fallback: tool events visible + guidance + quick prompt STILL available
    await wrapper.setProps({
      sessionOutput: {
        session_id: 'dev-01',
        available: false,
        reason: 'unsupported_launcher',
        lines: [],
        can_prompt: true,
      },
    });
    expect(wrapper.text()).toContain('구버전 런처');
    expect(wrapper.text()).toContain('make lint-frontend');
    expect(wrapper.find('input[type="text"]').exists()).toBe(true);

    // Socket unavailable (can_prompt=false): quick prompt bar MUST be hidden/disabled
    await wrapper.setProps({
      sessionOutput: {
        session_id: 'dev-01',
        available: false,
        reason: 'socket_unavailable',
        lines: [],
        can_prompt: false,
      },
    });
    expect(wrapper.text()).toContain('PTY 제어 소켓 미연결');
    expect(wrapper.find('input[type="text"]').exists()).toBe(false);

    // Closed thread: live bar MUST NOT render at all + "실시간 세션 종료" badge shown
    await wrapper.setProps({ threadStatus: 'closed' });
    expect(wrapper.text()).toContain('실시간 세션 종료');
    expect(wrapper.text()).not.toContain('PTY 제어 소켓 미연결');
    expect(wrapper.text()).not.toContain('새로고침');

    // Past stage (is_current=false) on open thread: live bar MUST NOT render
    await wrapper.setProps({ threadStatus: 'open', stage: { ...currentStage, is_current: false } });
    expect(wrapper.text()).not.toContain('새로고침');

    wrapper.unmount();
  });

  it('2ND-ORDER EDGE CASES: StageInspector resets quick prompt draft & outputExpanded when switching sessions, and displays promptError', async () => {
    const stageA: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'running',
      is_current: true,
      session_id: 'dev-A',
    };
    const stageB: PipelineStageNode = {
      step_id: 'step-3',
      step_index: 3,
      mode: 'test',
      state: 'running',
      is_current: true,
      session_id: 'test-B',
    };
    const twelveLines = Array.from({ length: 12 }, (_, i) => `LINE_A_${i + 1}`);
    const wrapper = mount(StageInspector, {
      props: {
        stage: stageA,
        threadStatus: 'open',
        boundSession: makeSession({ id: 'dev-A', mode: 'DEV' }),
        sessionOutput: { session_id: 'dev-A', available: true, lines: twelveLines, can_prompt: true },
        promptError: '소켓 전송 실패: timeout',
      },
    });

    // 1. Displays promptError visibly
    expect(wrapper.text()).toContain('소켓 전송 실패: timeout');

    // 2. Expand output & type draft prompt on dev-A
    const expandBtn = wrapper.findAll('button').find((b) => b.text().includes('전체 펼치기'));
    expect(expandBtn).toBeDefined();
    await expandBtn!.trigger('click');
    expect(wrapper.text()).toContain('LINE_A_1');

    const input = wrapper.find('input[type="text"]');
    await input.setValue('DEV 전용 비밀 지시어');
    expect((input.element as HTMLInputElement).value).toBe('DEV 전용 비밀 지시어');

    // 3. Switch to stageB / test-B -> draft prompt MUST reset (prevent cross-session mis-send!) and outputExpanded should reset
    const linesB = Array.from({ length: 12 }, (_, i) => `LINE_B_${i + 1}`);
    await wrapper.setProps({
      stage: stageB,
      boundSession: makeSession({ id: 'test-B', mode: 'TEST' }),
      sessionOutput: { session_id: 'test-B', available: true, lines: linesB, can_prompt: true },
      promptError: null,
    });

    const inputAfter = wrapper.find('input[type="text"]');
    expect((inputAfter.element as HTMLInputElement).value, '2ND-ORDER BUG: quick prompt draft leaked across session switch!').toBe('');
    expect(wrapper.text()).toContain('LINE_B_12');
    expect(wrapper.text()).not.toContain('LINE_B_1\n');

    // 4. 3RD-ORDER CHECK: On SAME stage & SAME session, SSE refresh (new object refs + guardrail change) MUST NOT wipe in-progress prompt draft!
    await inputAfter.setValue('작성 중인 TEST 프롬프트');
    await wrapper.setProps({
      stage: {
        ...stageB,
        deny_count: 1,
        guardrails: [{ kind: 'deterministic', category: 'policy', label: '정책', status: 'violated', detail: 'DENY 1' }],
      },
      boundSession: makeSession({ id: 'test-B', mode: 'TEST', updated_at: '2026-12-23T05:15:00Z' }),
      sessionOutput: { session_id: 'test-B', available: true, lines: [...linesB, 'LINE_B_13'], can_prompt: true },
    });
    expect((wrapper.find('input[type="text"]').element as HTMLInputElement).value, '3RD-ORDER BUG: SSE update wiped user prompt draft on same session!').toBe('작성 중인 TEST 프롬프트');
    wrapper.unmount();
  });

  it('2ND-ORDER EDGE CASES: SessionDetailPane resets prompt draft on session switch, blocks whitespace submit, and respects can_prompt=false', async () => {
    const sessA = makeSession({ id: 'sess-A' });
    const sessB = makeSession({ id: 'sess-B' });
    const wrapper = mount(SessionDetailPane, {
      props: {
        session: sessA,
        loading: false,
        error: null,
        sessionOutput: { session_id: 'sess-A', available: true, lines: ['A-out'], can_prompt: true },
      },
    });

    const promptInput = wrapper.findAll('input[type="text"]').find((i) => (i.attributes('placeholder') ?? '').includes('프롬프트'));
    expect(promptInput).toBeDefined();

    // Whitespace-only must NOT emit sendPrompt
    await promptInput!.setValue('   ');
    await promptInput!.trigger('keydown.enter');
    expect(wrapper.emitted('sendPrompt')).toBeUndefined();

    // Type draft for sess-A then switch to sess-B -> draft MUST NOT leak into sess-B!
    await promptInput!.setValue('sess-A 전용 명령');
    await wrapper.setProps({
      session: sessB,
      sessionOutput: { session_id: 'sess-B', available: true, lines: ['B-out'], can_prompt: true },
    });
    const promptInputB = wrapper.findAll('input[type="text"]').find((i) => (i.attributes('placeholder') ?? '').includes('프롬프트'));
    expect((promptInputB!.element as HTMLInputElement).value, '2ND-ORDER BUG: SessionDetailPane prompt draft leaked across session switch!').toBe('');

    // can_prompt=false hides prompt input
    await wrapper.setProps({
      sessionOutput: { session_id: 'sess-B', available: false, reason: 'socket_unavailable', lines: [], can_prompt: false },
    });
    const hiddenInput = wrapper.findAll('input[type="text"]').find((i) => (i.attributes('placeholder') ?? '').includes('프롬프트'));
    expect(hiddenInput).toBeUndefined();

    wrapper.unmount();
  });

  it('SessionDetailPane renders live PTY output preview & quick prompt bar and emits refreshOutput / sendPrompt', async () => {
    const sess = makeSession({ id: 'sess-detail-1' });
    const wrapper = mount(SessionDetailPane, {
      props: {
        session: sess,
        loading: false,
        error: null,
        sessionOutput: {
          session_id: 'sess-detail-1',
          available: true,
          lines: ['PASS internal/core', 'PASS internal/hub'],
          can_prompt: true,
        },
      },
    });

    expect(wrapper.text()).toContain('PASS internal/core');
    expect(wrapper.text()).toContain('PASS internal/hub');

    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('새로고침'));
    expect(refreshBtn).toBeDefined();
    await refreshBtn!.trigger('click');
    expect(wrapper.emitted('refreshOutput')).toEqual([['sess-detail-1']]);

    const promptInput = wrapper.findAll('input[type="text"]').find((i) => (i.attributes('placeholder') ?? '').includes('프롬프트'));
    expect(promptInput).toBeDefined();
    await promptInput!.setValue('상태 보고해줘');
    await promptInput!.trigger('keydown.enter');
    expect(wrapper.emitted('sendPrompt')).toEqual([['sess-detail-1', '상태 보고해줘']]);

    wrapper.unmount();
  });
});

// =============================================================================
// 4. DecisionSummaryCard.vue (compact mode) & MessageCard.vue (ReferenceChipList)
// =============================================================================

describe('AG-22 DecisionSummaryCard.vue compact mode & MessageCard.vue references', () => {
  it('compact=true renders 1-2 row bar with 3-signals, omits body/refs/targets, and preserves 2000-rune validation & auto_apply preset', async () => {
    const preset: ApprovePreset = {
      id: 'p1',
      from_mode: 'dev',
      to_mode: 'test',
      comment: '기본 QA 지시어',
      auto_apply: true,
      updated_at: '2026-12-23T00:00:00Z',
    };
    const msg = makeMessage({
      summary: '긴 요약 문장',
      payload: '생략되어야 할 본문 내용',
      references: ['doc/should-not-duplicate.md'],
    });
    const wrapper = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [msg] }),
        targetMessage: msg,
        extraPendingCount: 2,
        sessions: [makeSession({ id: 'dev-01', violation_count: 3 })],
        presets: [preset],
        actionPendingId: null,
        compact: true,
      },
    });

    const text = wrapper.text();
    expect(text).toContain('DEV');
    expect(text).toContain('TEST');
    expect(text).toContain('2 files');
    expect(text).toContain('tokens.css');
    expect(text).toContain('Scope Lock');
    expect(text).toContain('+2건 추가 대기');
    expect(text).not.toContain('생략되어야 할 본문 내용');
    expect(text).not.toContain('should-not-duplicate.md');

    // Preset auto_apply prefilled in compact input
    const input = wrapper.find('input, textarea');
    expect((input.element as HTMLInputElement).value).toBe('기본 QA 지시어');

    // 2001-rune guard in compact mode!
    await input.setValue('가'.repeat(2001));
    await input.trigger('input');
    const approveBtn = wrapper.findAll('button').find((b) => b.text().trim() === '승인');
    expect(approveBtn).toBeDefined();
    await approveBtn!.trigger('click');
    expect(wrapper.emitted('approve'), 'DEFECT: compact mode emitted approve with 2001 runes!').toBeUndefined();
    // Either button must be disabled OR an explicit 2000-char validation error must be rendered (never silent failure!)
    const hasDisabled = approveBtn!.attributes('disabled') !== undefined;
    const hasErrorMsg = wrapper.text().includes('2000') || wrapper.text().includes('초과') || wrapper.text().includes('이내');
    expect(
      hasDisabled || hasErrorMsg,
      `DEFECT: compact mode silently ignores >2000-rune approve click with NO disabled state and NO error message! text=${JSON.stringify(wrapper.text())}`,
    ).toBe(true);

    wrapper.unmount();
  });

  it('DEFECT PROBE: compact=true False Certainty Prevention, Escalation 2001-rune feedback, and XSS escaping in StageInspector', async () => {
    // 1. Sender session terminated / not in sessions -> MUST NOT show fake "DENY 0"
    const msg = makeMessage({ from: { mode: 'dev', session_id: 'dead-sess' } });
    const wDead = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [msg], sender_violations: { 'dead-sess': 0 } }),
        targetMessage: msg,
        sessions: [],
        presets: [],
        actionPendingId: null,
        compact: true,
      },
    });
    expect(wDead.text(), 'DEFECT: compact mode shows false certainty DENY 0 when sender session is terminated!').not.toMatch(/DENY\s*0/);
    wDead.unmount();

    // 2. Escalation compact mode >2000 runes -> must NOT emit approve AND must disable or show error
    const escMsg = makeMessage({
      id: 'm-esc-limit',
      type: 'review',
      from: { mode: 'dev' },
      to: { mode: 'human' },
      details: { escalation: true },
    });
    const wEsc = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [escMsg] }),
        targetMessage: escMsg,
        sessions: [],
        presets: [],
        actionPendingId: null,
        compact: true,
      },
    });
    const escInput = wEsc.find('input, textarea');
    await escInput.setValue('가'.repeat(2001));
    await escInput.trigger('input');
    const replyBtn = wEsc.findAll('button').find((b) => b.text().includes('회신'));
    expect(replyBtn).toBeDefined();
    await replyBtn!.trigger('click');
    expect(wEsc.emitted('approve'), 'DEFECT: compact escalation emitted approve with 2001 runes!').toBeUndefined();
    const escDisabled = replyBtn!.attributes('disabled') !== undefined;
    const escHasError = wEsc.text().includes('2000') || wEsc.text().includes('초과') || wEsc.text().includes('이내');
    expect(
      escDisabled || escHasError,
      `DEFECT: compact escalation silently ignores >2000-rune click with NO disabled state and NO error message! text=${JSON.stringify(wEsc.text())}`,
    ).toBe(true);
    wEsc.unmount();

    // 3. XSS escaping in StageInspector payload, description, fix details, and PTY output lines
    const xss = '<img src=x onerror=alert(1)><script>alert(2)</script>';
    const wXss = mount(StageInspector, {
      props: {
        stage: {
          step_id: 'step-2',
          step_index: 2,
          mode: 'dev',
          state: 'running',
          is_current: true,
          session_id: 'dev-01',
          incoming_artifact: makeArtifact({
            direction: 'incoming',
            handoff_type: 'fix',
            description: xss,
            payload: xss,
            approve_comment: xss,
            details: {
              defect_id: 'DEF-99',
              severity: 'high',
              repro_steps: ['step 1'],
              expected: 'safe',
              actual: xss,
            },
          }),
        },
        threadStatus: 'open',
        boundSession: makeSession({ id: 'dev-01' }),
        sessionOutput: {
          session_id: 'dev-01',
          available: true,
          lines: [xss],
          can_prompt: true,
        },
      },
    });
    expect(wXss.findAll('img')).toHaveLength(0);
    expect(wXss.findAll('script')).toHaveLength(0);
    expect(wXss.text()).toContain('DEF-99');
    wXss.unmount();
  });

  it('compact=true preserves dirty-clear protection when presets refresh via SSE and checks attempt_count on StageInspector outgoing_artifact', async () => {
    const preset: ApprovePreset = {
      id: 'p1',
      from_mode: 'dev',
      to_mode: 'test',
      comment: '기본 QA 지시어',
      auto_apply: true,
      updated_at: '2026-12-23T00:00:00Z',
    };
    const msg = makeMessage();
    const w = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [msg] }),
        targetMessage: msg,
        sessions: [],
        presets: [preset],
        actionPendingId: null,
        compact: true,
      },
    });
    const input = w.find('input, textarea');
    expect((input.element as HTMLInputElement).value).toBe('기본 QA 지시어');
    // Operator intentionally clears input -> SSE refreshes presets -> input MUST stay empty!
    await input.setValue('');
    await w.setProps({ presets: [{ ...preset, updated_at: '2026-12-23T01:00:00Z' }] });
    expect((input.element as HTMLInputElement).value).toBe('');
    w.unmount();

    // Probe attempt_count rendering on explicit outgoing_artifact (independent of legacy artifact bug!)
    const wAttempt = mount(StageInspector, {
      props: {
        stage: {
          step_id: 'step-2',
          step_index: 2,
          mode: 'dev',
          state: 'passed',
          outgoing_artifact: makeArtifact({
            direction: 'outgoing',
            from_mode: 'dev',
            to_mode: 'test',
            attempt_count: 3,
            description: '명시적 3차 전달',
          }),
        },
        threadStatus: 'open',
      },
    });
    expect(wAttempt.text()).toContain('3차 전달');
    expect(wAttempt.text()).toContain('이전 2건');
    wAttempt.unmount();
  });

  it('compact=true Final Report & Escalation render dedicated compact action buttons', async () => {
    // Final Report (to=human, non-escalation)
    const finalMsg = makeMessage({
      id: 'm-final',
      type: 'review',
      from: { mode: 'plan' },
      to: { mode: 'human' },
      summary: '최종 보고',
    });
    const wFinal = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [finalMsg] }),
        targetMessage: finalMsg,
        sessions: [],
        presets: [],
        actionPendingId: null,
        compact: true,
      },
    });
    expect(wFinal.text()).toContain('승인 후 종료');
    expect(wFinal.text()).toContain('확인만');
    expect(wFinal.text()).toContain('추가 지시');
    expect(wFinal.text()).toContain('반려');

    const closeBtn = wFinal.findAll('button').find((b) => b.text().includes('승인 후 종료'));
    await closeBtn!.trigger('click');
    expect(wFinal.emitted('approveAndClose')).toEqual([['m-final', 'root-ag22']]);
    wFinal.unmount();

    // Escalation (to=human, escalation=true)
    const escMsg = makeMessage({
      id: 'm-esc',
      type: 'review',
      from: { mode: 'dev' },
      to: { mode: 'human' },
      details: { escalation: true },
      summary: '에스컬레이션 판단 요청',
    });
    const wEsc = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [escMsg] }),
        targetMessage: escMsg,
        sessions: [],
        presets: [],
        actionPendingId: null,
        compact: true,
      },
    });
    const replyBtn = wEsc.findAll('button').find((b) => b.text().includes('회신'));
    expect(replyBtn).toBeDefined();
    // Disabled when input empty!
    expect(replyBtn!.attributes('disabled')).toBeDefined();
    const escInput = wEsc.find('input, textarea');
    await escInput.setValue('A안으로 진행');
    expect(replyBtn!.attributes('disabled')).toBeUndefined();
    await replyBtn!.trigger('click');
    expect(wEsc.emitted('approve')).toEqual([['m-esc', 'A안으로 진행']]);
    wEsc.unmount();
  });

  it('MessageCard uses ReferenceChipList (blocks javascript: XSS and avoids openFile on Jira ticket keys)', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });

    const msg = makeMessage({
      references: ['https://jira.example.com/browse/AG-22', 'AG-22', 'javascript:alert(1)', 'README.md'],
    });
    const wrapper = mount(MessageCard, {
      props: { message: msg, canDelete: false, actionPendingId: null },
    });

    expect(wrapper.html()).not.toContain('href="javascript:');
    const anchors = wrapper.findAll('a');
    expect(anchors.some((a) => a.attributes('href') === 'https://jira.example.com/browse/AG-22')).toBe(true);

    const ticketBtn = wrapper.findAll('button').find((b) => b.text().includes('AG-22'));
    await ticketBtn!.trigger('click');
    expect(wrapper.emitted('openFile')).toBeUndefined();
    wrapper.unmount();
  });
});

// =============================================================================
// 5. ThreadDetailPane.vue, guardApi, useSessionStore & App.vue SSE Integration
// =============================================================================

describe('AG-22 ThreadDetailPane, guardApi, useSessionStore & App.vue Integration', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
  });

  it('ThreadDetailPane shows StageInspector on live pending HUMAN step, uses compact DecisionSummaryCard, and emits refreshSessionOutput for active bound session', async () => {
    const finalMsg = makeMessage({
      id: 'm-h',
      type: 'review',
      from: { mode: 'plan' },
      to: { mode: 'human' },
      summary: '최종 완료 보고',
      status: 'pending_approval',
    });
    const detail = makeThreadDetail({
      messages: [finalMsg],
      pipeline: {
        attention_level: 'wait',
        focus_stage: 'human',
        focus_step_id: 'step-2',
        total_steps: 2,
        stages: [
          {
            step_id: 'step-1',
            step_index: 1,
            mode: 'plan',
            state: 'passed',
            session_id: 'plan-01',
            outgoing_artifact: makeArtifact({ message_id: 'm-h', from_mode: 'plan', to_mode: 'human', description: '최종 완료 보고' }),
          },
          {
            step_id: 'step-2',
            step_index: 2,
            mode: 'human',
            state: 'paused',
            is_current: true,
            incoming_artifact: makeArtifact({ direction: 'incoming', message_id: 'm-h', from_mode: 'plan', to_mode: 'human', status: 'pending_approval', description: '최종 완료 보고' }),
          },
        ],
      },
    });

    const wrapper = mount(ThreadDetailPane, {
      props: {
        thread: detail,
        loading: false,
        actionPendingId: null,
        error: null,
        sessions: [makeSession({ id: 'plan-01', mode: 'PLAN' })],
        presets: [],
        initialFocusStage: 'step-2',
      },
    });

    // Live HUMAN step MUST show both compact DecisionSummaryCard AND StageInspector!
    expect(wrapper.text()).toContain('승인 후 종료');
    expect(wrapper.text()).toContain('단계 인스펙터');
    expect(wrapper.text()).toContain('최종 완료 보고');
    wrapper.unmount();
  });

  it('guardApi.getSessionOutput & sendSessionPrompt serialize paths/queries/bodies accurately', async () => {
    const outResp: SessionOutputResponse = {
      session_id: 'dev/1',
      available: true,
      lines: ['ok'],
      can_prompt: true,
    };
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify(outResp), { status: 200, headers: { 'Content-Type': 'application/json' } }))
      .mockResolvedValueOnce(new Response(JSON.stringify(outResp), { status: 200, headers: { 'Content-Type': 'application/json' } }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ session_id: 'dev/1', pushed: true }), { status: 200, headers: { 'Content-Type': 'application/json' } }));

    const api = createGuardApi({ fetchImpl: fetchMock });

    await expect(api.getSessionOutput!('dev/1')).resolves.toEqual(outResp);
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/sessions/dev%2F1/output');

    await expect(api.getSessionOutput!('dev/1', 40)).resolves.toEqual(outResp);
    expect(String(fetchMock.mock.calls[1]?.[0])).toBe('/api/sessions/dev%2F1/output?lines=40');

    await expect(api.sendSessionPrompt!('dev/1', { text: 'hello' })).resolves.toEqual({ session_id: 'dev/1', pushed: true });
    expect(String(fetchMock.mock.calls[2]?.[0])).toBe('/api/sessions/dev%2F1/prompt');
    expect(fetchMock.mock.calls[2]?.[1]?.method).toBe('POST');
    expect(fetchMock.mock.calls[2]?.[1]?.body).toBe(JSON.stringify({ text: 'hello' }));
  });

  it('useSessionStore caches sessionOutputs and prunes exited sessions on fetchSessions', async () => {
    const listSessions = vi
      .fn()
      .mockResolvedValueOnce({ sessions: [makeSession({ id: 's-1' }), makeSession({ id: 's-2' })] })
      .mockResolvedValueOnce({ sessions: [makeSession({ id: 's-1' })] });
    const getSessionOutput = vi
      .fn()
      .mockImplementation((id: string) =>
        Promise.resolve<SessionOutputResponse>({ session_id: id, available: true, lines: [`out-${id}`], can_prompt: true }),
      );
    const sendSessionPrompt = vi.fn().mockResolvedValue({ session_id: 's-1', pushed: true });

    const api = {
      listSessions,
      getSessionOutput,
      sendSessionPrompt,
    } as unknown as ApiClient;
    setStoreDependencies({ api, events: { connect: vi.fn(() => vi.fn()) } });

    const store = useSessionStore();
    await store.fetchSessions();
    await store.fetchSessionOutput('s-1', 20);
    await store.fetchSessionOutput('s-2', 20);
    expect(store.sessionOutputs['s-1']?.lines).toEqual(['out-s-1']);
    expect(store.sessionOutputs['s-2']?.lines).toEqual(['out-s-2']);

    // s-2 exits -> fetchSessions MUST prune s-2 from sessionOutputs!
    await store.fetchSessions();
    expect(store.sessionOutputs['s-1']?.lines).toEqual(['out-s-1']);
    expect(store.sessionOutputs['s-2']).toBeUndefined();

    const promptRes = await store.sendSessionPrompt('s-1', 'status');
    expect(promptRes.pushed).toBe(true);
    expect(sendSessionPrompt).toHaveBeenCalledWith('s-1', { text: 'status' });
  });

  it('App.vue refreshes active stage session output when SSE sessions_updated arrives', async () => {
    const holder: { handlers: EventStreamHandlers | null } = { handlers: null };
    const events: EventStreamClient = {
      connect: vi.fn((h) => {
        holder.handlers = h;
        return vi.fn();
      }),
    };

    const devSess = makeSession({ id: 'dev-live-sse', mode: 'DEV' });
    const threadSummary: ThreadSummary = {
      root_id: 'r-live',
      subject: 'Live Output Thread',
      thread_status: 'open',
      latest_message_id: 'm1',
      latest_type: 'task',
      latest_status: 'sent',
      latest_from: { mode: 'plan' },
      latest_to: { mode: 'dev', session_id: 'dev-live-sse' },
      has_pending_approval: false,
      has_waiting_response: false,
      message_count: 1,
      updated_at: '2026-12-23T05:00:00Z',
    };
    const threadDetail = makeThreadDetail({
      root_id: 'r-live',
      subject: 'Live Output Thread',
      messages: [makeMessage({ id: 'm1', root_id: 'r-live', status: 'sent', from: { mode: 'plan' }, to: { mode: 'dev', session_id: 'dev-live-sse' } })],
      pipeline: {
        attention_level: 'none',
        focus_stage: 'dev',
        focus_step_id: 'step-2',
        total_steps: 2,
        stages: [
          { step_id: 'step-1', step_index: 1, mode: 'plan', state: 'passed' },
          { step_id: 'step-2', step_index: 2, mode: 'dev', state: 'running', is_current: true, session_id: 'dev-live-sse' },
        ],
      },
    });
    const overview: OverviewResponse = {
      workspace_root: '/ws',
      active_sessions: 1,
      blocked_sessions: 0,
      pending_approval_count: 0,
      active_threads_count: 1,
      closed_threads_count: 0,
      status_counts: { sent: 1 },
    };
    const tp: TrustPolicyResponse = {
      workspace_root: '/ws',
      strict_hitl: false,
      has_override: false,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
      available_modes: ['plan', 'dev', 'test', 'review'],
    };

    const getSessionOutput = vi
      .fn()
      .mockResolvedValueOnce({ session_id: 'dev-live-sse', available: true, lines: ['FIRST_LINE'], can_prompt: true })
      .mockResolvedValueOnce({ session_id: 'dev-live-sse', available: true, lines: ['SSE_UPDATED_LINE'], can_prompt: true });

    const listSessions = vi
      .fn()
      .mockResolvedValueOnce({ sessions: [devSess] })
      .mockResolvedValue({ sessions: [{ ...devSess, updated_at: '2026-12-23T05:11:00Z', last_activity_at: '2026-12-23T05:11:00Z' }] });
    const api: ApiClient = {
      getOverview: vi.fn().mockResolvedValue(overview),
      listThreads: vi.fn().mockResolvedValue({ threads: [threadSummary] }),
      getThread: vi.fn().mockResolvedValue(threadDetail),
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
      listSessions,
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/ws', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue(tp),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
      resetViolations: vi.fn(),
      updateSessionMode: vi.fn(),
      updateSessionScope: vi.fn(),
      pauseSession: vi.fn(),
      resumeSession: vi.fn(),
      getSessionOutput,
      sendSessionPrompt: vi.fn().mockResolvedValue({ session_id: 'dev-live-sse', pushed: true }),
      readFile: vi.fn(),
      listVaults: vi.fn().mockResolvedValue({ default_vault_id: '', vaults: [] }),
      getVault: vi.fn(),
      registerVault: vi.fn(),
      updateVault: vi.fn(),
      unregisterVault: vi.fn(),
    };
    setStoreDependencies({ api, events });

    const wrapper = mount(App, { global: { plugins: [createPinia()] } });
    await flushPromises();

    // Open thread -> fetches initial session output
    const row = wrapper.find('main').findAll('button').find((b) => b.text().includes('Live Output Thread'));
    expect(row).toBeDefined();
    await row!.trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('FIRST_LINE');

    // Trigger SSE sessions_updated -> MUST refresh session output!
    holder.handlers?.onSessionsUpdated?.({
      active_sessions: 1,
      blocked_session_ids: [],
      working_session_ids: ['dev-live-sse'],
      timestamp: '2026-12-23T05:11:00Z',
    });
    await flushPromises();
    expect(wrapper.text()).toContain('SSE_UPDATED_LINE');
    expect(getSessionOutput).toHaveBeenCalledTimes(2);

    wrapper.unmount();
  });
});
