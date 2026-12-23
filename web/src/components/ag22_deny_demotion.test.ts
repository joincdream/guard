import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import type {
  Message,
  PipelineStageNode,
  SessionEvent,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
} from '../contract/schema';
import SidebarPane from './layout/SidebarPane.vue';
import SessionDetailPane from './session/SessionDetailPane.vue';
import SessionEventAccordion from './session/SessionEventAccordion.vue';
import SessionListPane from './session/SessionListPane.vue';
import DecisionSummaryCard from './thread/DecisionSummaryCard.vue';
import StageInspector from './thread/StageInspector.vue';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';
import ThreadListPane from './thread/ThreadListPane.vue';

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-12345678',
    mode: 'DEV',
    state: 'BLOCKED',
    activity_state: 'working',
    current_tool: 'edit_file',
    last_activity_at: '2026-12-23T07:10:00Z',
    pid: 9001,
    workspace: '/ws',
    active_root_id: 'root-deny',
    violation_count: 5,
    created_at: '2026-12-23T07:00:00Z',
    updated_at: '2026-12-23T07:10:00Z',
    events: [
      {
        timestamp: '2026-12-23T07:05:00Z',
        decision: 'DENY',
        tool: 'edit_file',
        target: 'web/src/contract/schema.ts',
        rule_name: 'dev-deny-contract',
        reason: 'PLAN owned',
      },
    ],
    ...overrides,
  };
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-1',
    root_id: 'root-deny',
    board_path: '.guard/board/root-deny.md',
    type: 'verify',
    from: { mode: 'dev', session_id: 'dev-12345678' },
    to: { mode: 'test', session_id: 'test-1' },
    summary: 'DENY 강등 검증 요청',
    status: 'pending_approval',
    created_at: '2026-12-23T07:10:00Z',
    updated_at: '2026-12-23T07:10:00Z',
    ...overrides,
  };
}

function makeThreadDetail(overrides: Partial<ThreadDetailResponse> = {}): ThreadDetailResponse {
  return {
    root_id: 'root-deny',
    subject: 'AG-22 DENY Demotion Thread',
    thread_status: 'open',
    board_path: '.guard/board/root-deny.md',
    board_markdown: '# Board',
    git_diff_stat: { available: true, summary: '1 file changed', files: ['a.go'] },
    sender_violations: { 'dev-12345678': 5, 'plan-87654321': 2 },
    messages: [makeMessage()],
    ...overrides,
  };
}

describe('AG-22 DENY Demotion — Frontend Blackbox & Edge-Case QA', () => {
  it('SidebarPane hides red DENY N badges even for BLOCKED/high-violation sessions while keeping PAUSED/WORKING/IDLE', () => {
    const sessions: SessionView[] = [
      makeSession({ id: 'dev-work', mode: 'DEV', state: 'BLOCKED', activity_state: 'working', violation_count: 7 }),
      makeSession({ id: 'test-idle', mode: 'TEST', state: 'BLOCKED', activity_state: 'idle', violation_count: 4 }),
      makeSession({ id: 'plan-pause', mode: 'PLAN', state: 'PAUSED', paused: true, violation_count: 3 }),
    ];

    const wrapper = mount(SidebarPane, {
      props: {
        overview: {
          workspace_root: '/ws',
          active_sessions: 3,
          blocked_sessions: 2,
          pending_approval_count: 0,
          active_threads_count: 1,
          closed_threads_count: 0,
          status_counts: {},
        },
        activeView: 'thread_list',
        boxFilter: 'open',
        selectedSessionId: null,
        sessions,
      },
    });

    const text = wrapper.text();
    expect(text).not.toContain('DENY');
    expect(text).toContain('WORKING');
    expect(text).toContain('IDLE');
    expect(text).toContain('PAUSED');
    // Verify no red status-blocked badge in sidebar session rows
    const sessionRowButtons = wrapper.findAll('button').filter((b) => /(DEV|TEST|PLAN)/.test(b.text()));
    expect(sessionRowButtons.length).toBeGreaterThanOrEqual(3);
    for (const btn of sessionRowButtons) {
      expect(btn.text()).not.toContain('DENY');
      expect(btn.html()).not.toContain('text-status-blocked');
      expect(btn.html(), `SidebarPane leaked red status-blocked dot/tone on session ${btn.text()}! html=${btn.html()}`).not.toContain('status-blocked');
    }
    wrapper.unmount();
  });

  it('ThreadListPane omits red DENY N badges in both open and pending_approval boxes, keeps DENY-only thread in 자율 진행 중, avoids duplicate ESCALATION, and preserves 반려됨 alerts', () => {
    const threads: ThreadSummary[] = [
      {
        root_id: 'r-auto-deny',
        subject: '자율 진행 스레드 (정책 차단 있음)',
        thread_status: 'open',
        latest_message_id: 'm1',
        latest_type: 'task',
        latest_status: 'sent',
        latest_from: { mode: 'plan' },
        latest_to: { mode: 'dev' },
        has_pending_approval: false,
        has_waiting_response: false,
        message_count: 1,
        updated_at: '2026-12-23T07:10:00Z',
        pipeline: {
          attention_level: 'none',
          total_deny_count: 5,
          focus_stage: 'dev',
          stages: [
            { step_id: 'step-1', step_index: 1, mode: 'plan', state: 'passed' },
            { step_id: 'step-2', step_index: 2, mode: 'dev', state: 'running', is_current: true, deny_count: 5 },
          ],
        },
      },
      {
        root_id: 'r-esc',
        subject: '에스컬레이션 스레드',
        thread_status: 'open',
        latest_message_id: 'm2',
        latest_type: 'review',
        latest_status: 'pending_approval',
        latest_from: { mode: 'dev' },
        latest_to: { mode: 'human' },
        has_pending_approval: true,
        has_waiting_response: false,
        message_count: 2,
        updated_at: '2026-12-23T07:11:00Z',
        pipeline: {
          attention_level: 'blocked',
          attention_reason: 'ESCALATION',
          has_escalation: true,
          total_deny_count: 4,
          focus_stage: 'human',
          stages: [{ step_id: 'step-1', step_index: 1, mode: 'human', state: 'blocked', is_current: true }],
        },
      },
      {
        root_id: 'r-rej',
        subject: '반려된 스레드',
        thread_status: 'open',
        latest_message_id: 'm3',
        latest_type: 'verify',
        latest_status: 'rejected',
        latest_from: { mode: 'dev' },
        latest_to: { mode: 'test' },
        has_pending_approval: false,
        has_waiting_response: false,
        message_count: 2,
        updated_at: '2026-12-23T07:12:00Z',
        pipeline: {
          attention_level: 'blocked',
          attention_reason: '반려됨',
          has_escalation: false,
          total_deny_count: 3,
          focus_stage: 'dev',
          stages: [{ step_id: 'step-1', step_index: 1, mode: 'dev', state: 'blocked', is_current: true }],
        },
      },
    ];

    const wOpen = mount(ThreadListPane, {
      props: { viewTitle: '진행 중', threads, loading: false, modeFilter: 'all' },
    });
    const openText = wOpen.text();
    expect(openText).not.toContain('DENY 5');
    expect(openText).not.toContain('DENY 4');
    expect(openText).not.toContain('DENY 3');
    expect(openText).toContain('ESCALATION');
    expect(openText).toContain('반려됨');
    // r-auto-deny MUST appear after "자율 진행 중" heading (NOT under "개입 필요")!
    expect(openText.indexOf('자율 진행 스레드 (정책 차단 있음)')).toBeGreaterThan(openText.indexOf('자율 진행 중'));
    // ESCALATION must NOT be duplicated by attention_reason badge
    expect(openText.match(/ESCALATION/g)?.length).toBe(1);
    wOpen.unmount();

    // Pending approval dedicated box: no DENY badge, keeps single ESCALATION, and no red on wait-only DENY thread
    const wPend = mount(ThreadListPane, {
      props: { viewTitle: '승인 대기', threads: [threads[1]!], loading: false, modeFilter: 'all' },
    });
    expect(wPend.text().match(/ESCALATION/g)?.length).toBe(1);
    expect(wPend.text()).not.toContain('DENY 4');
    expect(wPend.html()).toContain('text-status-blocked');
    wPend.unmount();
  });

  it('ThreadDetailPane header removes red Session xxxx DENY: N badges completely', () => {
    const detail = makeThreadDetail({
      sender_violations: { 'dev-12345678': 5, 'plan-87654321': 2 },
      pipeline: {
        attention_level: 'none',
        total_deny_count: 7,
        focus_stage: 'dev',
        focus_step_id: 'step-1',
        stages: [
          {
            step_id: 'step-1',
            step_index: 1,
            mode: 'dev',
            state: 'running',
            is_current: true,
            session_id: 'dev-12345678',
            deny_count: 5,
          },
        ],
      },
      messages: [makeMessage({ status: 'sent' })],
    });

    const wrapper = mount(ThreadDetailPane, {
      props: {
        thread: detail,
        loading: false,
        actionPendingId: null,
        error: null,
        sessions: [makeSession()],
        presets: [],
      },
    });

    expect(wrapper.text()).not.toMatch(/Session\s+dev-1234\s+DENY/i);
    expect(wrapper.text()).not.toContain('DENY: 5');
    expect(wrapper.text()).not.toContain('DENY: 2');
    wrapper.unmount();
  });

  it('StageInspector demotes DENY from header alert, live status dot, fallback/in-progress tool chips, and policy sandbox card while preserving muted audit links and true gate/rejection alerts', async () => {
    const denyStage: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'running',
      is_current: true,
      session_id: 'dev-12345678',
      deny_count: 5,
      gate_invalidated: false,
      incoming_artifact: {
        direction: 'incoming',
        message_id: 'm1',
        from_mode: 'plan',
        to_mode: 'dev',
        handoff_type: 'task',
        status: 'sent',
        description: '입력 작업',
      },
      guardrails: [
        {
          kind: 'deterministic',
          category: 'policy',
          label: '정책 샌드박스 (guard-policy.yaml)',
          status: 'applied',
          detail: '규칙 3건 활성 · 정책 차단 5건',
          rule_name: 'dev-deny-contract',
        },
      ],
    };

    const sessWorking = makeSession({
      id: 'dev-12345678',
      state: 'BLOCKED',
      activity_state: 'working',
      paused: false,
      violation_count: 5,
    });

    const wrapper = mount(StageInspector, {
      props: {
        stage: denyStage,
        threadStatus: 'open',
        boundSession: sessWorking,
        sessionOutput: {
          session_id: 'dev-12345678',
          available: false,
          reason: 'unsupported_launcher',
          lines: [],
          can_prompt: true,
        },
      },
    });

    // 1. Header MUST NOT promote guardrail warning on deny_count=5 alone, and accordion stays collapsed
    expect(wrapper.text()).not.toContain('가드레일 경고');
    expect(wrapper.text()).not.toContain('규칙 3건 활성 · 정책 차단 5건');

    // 2. Live session status dot MUST NOT be red bg-status-blocked when working (or idle) with violation_count=5!
    expect(wrapper.find('.bg-status-blocked').exists()).toBe(false);

    // 3. Fallback & In-progress deny tool chips MUST use neutral muted tone, NEVER status-blocked!
    const htmlCollapsed = wrapper.html();
    expect(htmlCollapsed).not.toContain('status-blocked');

    // 4. Expand bottom guardrails -> policy rule_name button & session audit link MUST be muted (NO status-blocked) and emit correctly
    const toggleBtn = wrapper.findAll('button').find((b) => b.text().includes('펼치기'));
    expect(toggleBtn).toBeDefined();
    await toggleBtn!.trigger('click');

    expect(wrapper.text()).toContain('규칙 3건 활성 · 정책 차단 5건');
    const ruleBtn = wrapper.findAll('button').find((b) => b.text().includes('dev-deny-contract'));
    expect(ruleBtn).toBeDefined();
    expect(ruleBtn!.html()).not.toContain('status-blocked');
    expect(ruleBtn!.classes().join(' ')).toContain('text-fg-muted');
    await ruleBtn!.trigger('click');
    expect(wrapper.emitted('openPolicyRule')).toEqual([['dev', 'dev-deny-contract']]);

    const auditLink = wrapper.findAll('button').find((b) => b.text().includes('정책 차단 5건'));
    expect(auditLink).toBeDefined();
    expect(auditLink!.html()).not.toContain('status-blocked');
    await auditLink!.trigger('click');
    expect(wrapper.emitted('openSession')).toEqual([['dev-12345678']]);

    // 5. Edge case: IDLE session with state=BLOCKED & violation_count=5 still has NO red dot,
    //    AND when sessionOutput.available=true, right-column In-Progress deny tool chip also stays muted (NO status-blocked)!
    await wrapper.setProps({
      boundSession: makeSession({ id: 'dev-12345678', state: 'BLOCKED', activity_state: 'idle', paused: false, violation_count: 5 }),
      sessionOutput: {
        session_id: 'dev-12345678',
        available: true,
        lines: ['go test ./...'],
        can_prompt: true,
      },
    });
    expect(wrapper.find('.bg-status-blocked').exists()).toBe(false);
    expect(wrapper.html(), 'StageInspector leaked status-blocked in right-column In-Progress tool events!').not.toContain('status-blocked');

    // 6. Edge case: deny_count=0 MUST NOT render "정책 차단 0건 (세션 감사)" link
    await wrapper.setProps({
      stage: { ...denyStage, deny_count: 0 },
    });
    const zeroAuditLink = wrapper.findAll('button').find((b) => b.text().includes('세션 감사'));
    expect(zeroAuditLink).toBeUndefined();

    // 7. True alert: gate_invalidated=true STILL promotes header warning!
    await wrapper.setProps({
      stage: { ...denyStage, deny_count: 0, gate_invalidated: true },
    });
    expect(wrapper.text()).toContain('가드레일 경고');

    wrapper.unmount();
  });

  it('DecisionSummaryCard demotes DENY in both compact and full modes to muted audit links, omits compact DENY 0, and preserves False Certainty Prevention', async () => {
    const activeSess = makeSession({ id: 'dev-12345678', violation_count: 4, active_root_id: 'root-deny' });
    const msg = makeMessage({ from: { mode: 'dev', session_id: 'dev-12345678' } });

    // 1. Compact mode with violation_count=4 -> muted "정책 차단 4건" link, NO red status-blocked, NO "DENY 4"
    const wCompact = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [msg], sender_violations: { 'dev-12345678': 4 } }),
        targetMessage: msg,
        sessions: [activeSess],
        presets: [],
        actionPendingId: null,
        compact: true,
      },
    });
    expect(wCompact.text()).not.toContain('DENY 4');
    const compactBtn = wCompact.findAll('button').find((b) => b.text().includes('정책 차단 4건'));
    expect(compactBtn).toBeDefined();
    expect(compactBtn!.html()).not.toContain('status-blocked');
    await compactBtn!.trigger('click');
    expect(wCompact.emitted('openSession')).toEqual([['dev-12345678']]);

    // Compact mode with violation_count=0 -> omits DENY 0 chip completely
    await wCompact.setProps({
      thread: makeThreadDetail({ messages: [msg], sender_violations: { 'dev-12345678': 0 } }),
      sessions: [makeSession({ id: 'dev-12345678', violation_count: 0, active_root_id: 'root-deny' })],
    });
    expect(wCompact.text()).not.toContain('DENY 0');
    expect(wCompact.text()).not.toContain('정책 차단 0건');
    wCompact.unmount();

    // 2. Full mode (compact=false) with violation_count=4 -> muted "세션 dev-1234 정책 차단 4건" link
    const wFull = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [msg], sender_violations: { 'dev-12345678': 4 } }),
        targetMessage: msg,
        sessions: [activeSess],
        presets: [],
        actionPendingId: null,
        compact: false,
      },
    });
    const fullBtn = wFull.findAll('button').find((b) => b.text().includes('정책 차단 4건'));
    expect(fullBtn).toBeDefined();
    expect(fullBtn!.text()).toContain('dev-1234');
    expect(fullBtn!.html()).not.toContain('status-blocked');
    await fullBtn!.trigger('click');
    expect(wFull.emitted('openSession')).toEqual([['dev-12345678']]);

    // Full mode with active 0 DENY -> muted "활성 발신 세션 정책 차단 0건"
    await wFull.setProps({
      thread: makeThreadDetail({ messages: [msg], sender_violations: { 'dev-12345678': 0 } }),
      sessions: [makeSession({ id: 'dev-12345678', violation_count: 0, active_root_id: 'root-deny' })],
    });
    expect(wFull.text()).toContain('활성 발신 세션 정책 차단 0건');
    expect(wFull.text()).not.toContain('DENY 0');

    // Full mode False Certainty Prevention: terminated sender session -> MUST show 미관측 (NOT 정책 차단 0건)
    await wFull.setProps({ sessions: [] });
    expect(wFull.text()).toContain('미관측');
    expect(wFull.text()).not.toContain('활성 발신 세션 정책 차단 0건');

    // Edge case: terminated sender session WITH historical sender_violations > 0 -> evidence strip MUST NOT render red status-blocked!
    await wFull.setProps({
      thread: makeThreadDetail({ messages: [msg], sender_violations: { 'dev-12345678': 3 } }),
      sessions: [],
    });
    const evidenceStrip = wFull.find('.grid');
    expect(evidenceStrip.exists()).toBe(true);
    expect(evidenceStrip.html(), 'DecisionSummaryCard full mode evidence strip leaked status-blocked on terminated sender_violations!').not.toContain('status-blocked');
    wFull.unmount();

    // Edge case: Escalation + sender violation_count=2 in compact mode -> escalation keeps blocked tone, while policy link stays muted!
    const escMsg = makeMessage({
      id: 'm-esc-2',
      type: 'review',
      from: { mode: 'dev', session_id: 'dev-12345678' },
      to: { mode: 'human' },
      details: { escalation: true },
    });
    const wEscCompact = mount(DecisionSummaryCard, {
      props: {
        thread: makeThreadDetail({ messages: [escMsg], sender_violations: { 'dev-12345678': 2 } }),
        targetMessage: escMsg,
        sessions: [makeSession({ id: 'dev-12345678', violation_count: 2 })],
        presets: [],
        actionPendingId: null,
        compact: true,
      },
    });
    expect(wEscCompact.html()).toContain('status-blocked'); // escalation banner itself stays blocked!
    const escPolicyBtn = wEscCompact.findAll('button').find((b) => b.text().includes('정책 차단 2건'));
    expect(escPolicyBtn).toBeDefined();
    expect(escPolicyBtn!.html(), 'policy audit button inside escalation compact bar must stay muted!').not.toContain('status-blocked');
    wEscCompact.unmount();
  });

  it('Session audit views (SessionListPane, SessionDetailPane, SessionEventAccordion) remain 100% intact with DENY badges, reset button, and rule jump', async () => {
    const sess = makeSession({ id: 'dev-audit', state: 'BLOCKED', violation_count: 3 });

    // 1. SessionListPane preserves BLOCKED / DENY 3
    const wList = mount(SessionListPane, {
      props: { sessions: [sess], loading: false },
    });
    expect(wList.text()).toContain('DENY 3');
    wList.unmount();

    // 2. SessionDetailPane preserves DENY badge and reset button
    const wDetail = mount(SessionDetailPane, {
      props: { session: sess, loading: false, error: null },
    });
    expect(wDetail.text()).toContain('DENY');
    expect(wDetail.text()).toContain('초기화');
    wDetail.unmount();

    // 3. SessionEventAccordion preserves expanded DENY event & rule jump
    const events: SessionEvent[] = [
      { timestamp: '2026-12-23T07:05:00Z', decision: 'DENY', tool: 'edit_file', target: 'schema.ts', rule_name: 'dev-deny-contract', reason: 'locked' },
    ];
    const wAcc = mount(SessionEventAccordion, {
      props: { events, sessionMode: 'DEV' },
    });
    expect(wAcc.text()).toContain('schema.ts');
    const ruleBtn = wAcc.findAll('button').find((b) => b.text().includes('dev-deny-contract'));
    expect(ruleBtn).toBeDefined();
    await ruleBtn!.trigger('click');
    expect(wAcc.emitted('openPolicyRule')).toEqual([['DEV', 'dev-deny-contract']]);
    wAcc.unmount();
  });
});
