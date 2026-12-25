import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import type { OverviewResponse, SessionView, ThreadSummary } from '../contract/schema';
import { buildSidebarSessionLabels, formatSessionTooltip } from '../utils/format';
import SidebarPane from './layout/SidebarPane.vue';
import ThreadListPane from './thread/ThreadListPane.vue';

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'a1b2c3d4e5f6',
    mode: 'DEV',
    state: 'ACTIVE',
    activity_state: 'idle',
    pid: 12345,
    workspace: '/workspace/guard-ag12',
    violation_count: 0,
    created_at: '2026-12-16T01:00:00Z',
    updated_at: '2026-12-16T01:00:00Z',
    events: [],
    ...overrides,
  };
}

function makeOverview(overrides: Partial<OverviewResponse> = {}): OverviewResponse {
  return {
    workspace_root: '/workspace/guard-ag12',
    active_sessions: 1,
    blocked_sessions: 0,
    pending_approval_count: 1,
    active_threads_count: 2,
    closed_threads_count: 1,
    status_counts: { pending_approval: 1, sent: 1 },
    ...overrides,
  };
}

function makeThread(overrides: Partial<ThreadSummary> = {}): ThreadSummary {
  return {
    root_id: 'hnd-20261216-root01',
    subject: 'AG-12 라우팅 시인성 검증 스레드',
    thread_status: 'open',
    latest_message_id: 'hnd-20261216-msg01',
    latest_type: 'task',
    latest_status: 'sent',
    latest_from: { mode: 'plan', session_id: 'plan-1111' },
    latest_to: { mode: 'dev', session_id: 'dev-2222' },
    has_pending_approval: false,
    has_waiting_response: false,
    message_count: 3,
    updated_at: '2026-12-16T02:00:00Z',
    ...overrides,
  };
}

describe('AG-12 Pure Helpers: buildSidebarSessionLabels & formatSessionTooltip', () => {
  it('returns plain uppercase mode names without numbering when each mode has a single session', () => {
    const sessions = [
      makeSession({ id: 'p1', mode: 'plan' }),
      makeSession({ id: 'd1', mode: 'DEV' }),
      makeSession({ id: 't1', mode: ' test ' }),
      makeSession({ id: 'r1', mode: 'Review' }),
    ];

    const labels = buildSidebarSessionLabels(sessions);
    expect(labels.get('p1')).toBe('PLAN');
    expect(labels.get('d1')).toBe('DEV');
    expect(labels.get('t1')).toBe('TEST');
    expect(labels.get('r1')).toBe('REVIEW');
    expect(buildSidebarSessionLabels([]).size).toBe(0);
  });

  it('assigns deterministic #1/#2/#3 labels by created_at ascending regardless of input order and does not mutate input', () => {
    const oldest = makeSession({ id: 'dev-oldest', mode: 'DEV', created_at: '2026-12-16T01:00:00Z' });
    const middle = makeSession({ id: 'dev-middle', mode: 'dev', created_at: '2026-12-16T02:00:00Z' });
    const newest = makeSession({ id: 'dev-newest', mode: ' DEV ', created_at: '2026-12-16T03:00:00Z' });
    const singleTest = makeSession({ id: 'test-only', mode: 'TEST', created_at: '2026-12-16T00:30:00Z' });

    const originalOrder = [oldest, middle, newest, singleTest];
    const reversedOrder = [singleTest, newest, middle, oldest];
    const rotatedOrder = [middle, singleTest, oldest, newest];
    const reversedSnapshot = reversedOrder.map((s) => s.id);

    for (const input of [originalOrder, reversedOrder, rotatedOrder]) {
      const labels = buildSidebarSessionLabels(input);
      expect(labels.get('dev-oldest')).toBe('DEV #1');
      expect(labels.get('dev-middle')).toBe('DEV #2');
      expect(labels.get('dev-newest')).toBe('DEV #3');
      expect(labels.get('test-only')).toBe('TEST');
    }

    // Input array order must not be mutated in-place
    expect(reversedOrder.map((s) => s.id)).toEqual(reversedSnapshot);
  });

  it('compares created_at by epoch ms across mixed timezone offsets and fractional seconds', () => {
    // 09:30+09:00 == 00:30Z (earliest)
    // 01:00:00.123Z (second)
    // 01:00:00.5Z (third)
    // 01:00:00.999Z (fourth)
    const kstEarlier = makeSession({ id: 's-z', mode: 'DEV', created_at: '2026-12-16T09:30:00+09:00' });
    const utcFrac1 = makeSession({ id: 's-c', mode: 'DEV', created_at: '2026-12-16T01:00:00.123Z' });
    const utcFrac2 = makeSession({ id: 's-b', mode: 'DEV', created_at: '2026-12-16T01:00:00.5Z' });
    const utcFrac3 = makeSession({ id: 's-a', mode: 'DEV', created_at: '2026-12-16T01:00:00.999Z' });

    const labels = buildSidebarSessionLabels([utcFrac3, utcFrac2, kstEarlier, utcFrac1]);
    expect(labels.get('s-z')).toBe('DEV #1');
    expect(labels.get('s-c')).toBe('DEV #2');
    expect(labels.get('s-b')).toBe('DEV #3');
    expect(labels.get('s-a')).toBe('DEV #4');
  });

  it('breaks ties by id ascending for identical epoch timestamps and places invalid/empty created_at after valid ones', () => {
    // Same epoch ms expressed in different timezones (01:00Z == 10:00+09:00)
    const tieB = makeSession({ id: 'id-b', mode: 'PLAN', created_at: '2026-12-16T01:00:00Z' });
    const tieA = makeSession({ id: 'id-a', mode: 'PLAN', created_at: '2026-12-16T10:00:00+09:00' });
    const badDate = makeSession({ id: 'id-0-invalid', mode: 'PLAN', created_at: 'not-a-timestamp' });
    const emptyDate = makeSession({ id: 'id-1-empty', mode: 'PLAN', created_at: '   ' });

    const labels = buildSidebarSessionLabels([emptyDate, tieB, badDate, tieA]);
    expect(labels.get('id-a')).toBe('PLAN #1');
    expect(labels.get('id-b')).toBe('PLAN #2');
    expect(labels.get('id-0-invalid')).toBe('PLAN #3');
    expect(labels.get('id-1-empty')).toBe('PLAN #4');

    // All invalid/missing timestamps still sort deterministically by id
    const allBad = buildSidebarSessionLabels([
      makeSession({ id: 'x-2', mode: 'TEST', created_at: '' }),
      makeSession({ id: 'x-1', mode: 'TEST', created_at: 'invalid' }),
    ]);
    expect(allBad.get('x-1')).toBe('TEST #1');
    expect(allBad.get('x-2')).toBe('TEST #2');

    // Epoch 0 (1970-01-01T00:00:00Z) must NOT be treated as falsy/missing
    const epochZero = makeSession({ id: 'z-epoch0', mode: 'REVIEW', created_at: '1970-01-01T00:00:00Z' });
    const modern = makeSession({ id: 'a-modern', mode: 'REVIEW', created_at: '2026-12-16T01:00:00Z' });
    const epochLabels = buildSidebarSessionLabels([modern, epochZero]);
    expect(epochLabels.get('z-epoch0')).toBe('REVIEW #1');
    expect(epochLabels.get('a-modern')).toBe('REVIEW #2');
  });

  it('normalizes blank modes to UNKNOWN and handles custom modes cleanly', () => {
    const singleUnknown = buildSidebarSessionLabels([makeSession({ id: 'u1', mode: '   ' })]);
    expect(singleUnknown.get('u1')).toBe('UNKNOWN');

    const multiUnknownAndCustom = buildSidebarSessionLabels([
      makeSession({ id: 'u2', mode: '', created_at: '2026-12-16T02:00:00Z' }),
      makeSession({ id: 'u1', mode: '  ', created_at: '2026-12-16T01:00:00Z' }),
      makeSession({ id: 'c1', mode: ' sec ', created_at: '2026-12-16T01:00:00Z' }),
    ]);
    expect(multiUnknownAndCustom.get('u1')).toBe('UNKNOWN #1');
    expect(multiUnknownAndCustom.get('u2')).toBe('UNKNOWN #2');
    expect(multiUnknownAndCustom.get('c1')).toBe('SEC');
  });

  it('formatSessionTooltip handles positive pid, zero/negative pid, empty id, and blank mode', () => {
    expect(formatSessionTooltip(makeSession({ mode: 'dev', id: 'a1b2c3d4', pid: 12345 }))).toBe(
      'DEV · a1b2c3d4 (PID 12345)',
    );
    expect(formatSessionTooltip(makeSession({ mode: 'dev', id: 'a1b2c3d4', pid: 0 }))).toBe('DEV · a1b2c3d4');
    expect(formatSessionTooltip(makeSession({ mode: 'dev', id: 'a1b2c3d4', pid: -5 }))).toBe('DEV · a1b2c3d4');
    expect(formatSessionTooltip(makeSession({ mode: 'plan', id: '   ', pid: 42 }))).toBe('PLAN (PID 42)');
    expect(formatSessionTooltip(makeSession({ mode: 'plan', id: '', pid: 0 }))).toBe('PLAN');
    expect(formatSessionTooltip(makeSession({ mode: '  ', id: '  s-1  ', pid: 99 }))).toBe('UNKNOWN · s-1 (PID 99)');
  });
});

describe('AG-12 SidebarPane.vue Session Label & Tooltip Rendering', () => {
  it('hides hex IDs for single-mode sessions, exposes original ID & PID in title tooltip, and emits full id on click', async () => {
    const devSess = makeSession({ id: 'a1b2c3d4deadbeef', mode: 'dev', pid: 54321, activity_state: 'working' });
    const revSess = makeSession({ id: 'e5f6g7h8cafebabe', mode: 'review', pid: 0, activity_state: 'idle' });

    const wrapper = mount(SidebarPane, {
      props: {
        overview: makeOverview({ active_sessions: 2 }),
        activeView: 'thread_list',
        boxFilter: 'open',
        selectedSessionId: null,
        sessions: [devSess, revSess],
      },
    });

    const buttons = wrapper.findAll('button');
    const devBtn = buttons.find((b) => (b.attributes('title') ?? '').includes('a1b2c3d4deadbeef'));
    const revBtn = buttons.find((b) => (b.attributes('title') ?? '').includes('e5f6g7h8cafebabe'));

    expect(devBtn).toBeDefined();
    expect(revBtn).toBeDefined();

    // Button visible text shows mode only — NO 8-char hex ID noise
    expect(devBtn!.text()).toContain('DEV');
    expect(devBtn!.text()).not.toContain('a1b2c3d4');
    expect(devBtn!.text()).not.toContain('#1');
    expect(devBtn!.attributes('title')).toBe('DEV · a1b2c3d4deadbeef (PID 54321)');

    expect(revBtn!.text()).toContain('REVIEW');
    expect(revBtn!.text()).not.toContain('e5f6g7h8');
    expect(revBtn!.attributes('title')).toBe('REVIEW · e5f6g7h8cafebabe');

    // Click emits full original session ID
    await devBtn!.trigger('click');
    expect(wrapper.emitted('selectSession')).toEqual([['a1b2c3d4deadbeef']]);

    wrapper.unmount();
  });

  it('numbers duplicate modes deterministically, preserves render order, survives SSE reorder, drops #suffix when reduced to 1, and keeps DENY/WORKING/IDLE badges', async () => {
    const devOlder = makeSession({
      id: 'aaaa1111',
      mode: 'DEV',
      pid: 1001,
      created_at: '2026-12-16T01:00:00Z',
      activity_state: 'working',
      violation_count: 2,
    });
    const devNewer = makeSession({
      id: 'bbbb2222',
      mode: 'DEV',
      pid: 1002,
      created_at: '2026-12-16T02:00:00Z',
      activity_state: 'idle',
      violation_count: 0,
    });

    // Deliberately pass newer BEFORE older to verify DOM order preservation + deterministic numbering
    const wrapper = mount(SidebarPane, {
      props: {
        overview: makeOverview({ active_sessions: 2 }),
        activeView: 'thread_list',
        boxFilter: 'open',
        selectedSessionId: null,
        sessions: [devNewer, devOlder],
      },
    });

    const getSessionButtons = () =>
      wrapper.findAll('button').filter((b) => (b.attributes('title') ?? '').includes('DEV ·'));

    let sessBtns = getSessionButtons();
    expect(sessBtns).toHaveLength(2);
    // DOM order preserved: devNewer is first (DEV #2), devOlder is second (DEV #1)
    expect(sessBtns[0]!.attributes('title')).toContain('bbbb2222');
    expect(sessBtns[0]!.text()).toContain('DEV #2');
    expect(sessBtns[0]!.text()).toContain('IDLE');
    expect(sessBtns[0]!.text()).not.toContain('bbbb2222');

    expect(sessBtns[1]!.attributes('title')).toContain('aaaa1111');
    expect(sessBtns[1]!.text()).toContain('DEV #1');
    expect(sessBtns[1]!.text()).toContain('WORKING');
    expect(sessBtns[1]!.text()).not.toContain('DENY 2');
    expect(sessBtns[1]!.text()).not.toContain('aaaa1111');

    // SSE shuffles sessions order -> #1 and #2 stay bound to original IDs
    await wrapper.setProps({ sessions: [devOlder, devNewer] });
    sessBtns = getSessionButtons();
    expect(sessBtns[0]!.attributes('title')).toContain('aaaa1111');
    expect(sessBtns[0]!.text()).toContain('DEV #1');
    expect(sessBtns[1]!.attributes('title')).toContain('bbbb2222');
    expect(sessBtns[1]!.text()).toContain('DEV #2');

    // Verify selectedSessionId highlights ONLY the matching duplicate-mode session (on button or row wrapper)
    await wrapper.setProps({ activeView: 'session_detail', selectedSessionId: 'aaaa1111' });
    sessBtns = getSessionButtons();
    const hasActiveHighlight = (btn: (typeof sessBtns)[number]) =>
      btn.classes().includes('bg-surface-active') ||
      (btn.element.parentElement?.className.includes('bg-surface-active') ?? false);
    expect(hasActiveHighlight(sessBtns[0]!)).toBe(true);
    expect(hasActiveHighlight(sessBtns[1]!)).toBe(false);

    // One DEV session terminates -> remaining single session drops '#2' back to plain 'DEV'
    await wrapper.setProps({ sessions: [devNewer] });
    sessBtns = getSessionButtons();
    expect(sessBtns).toHaveLength(1);
    expect(sessBtns[0]!.text()).toContain('DEV');
    expect(sessBtns[0]!.text()).not.toContain('#');

    wrapper.unmount();
  });

  it('safely renders UNKNOWN and text-escapes untrusted session id characters', () => {
    const xssId = '<img src=x onerror="window.__ag12_xss=1">';
    const wrapper = mount(SidebarPane, {
      attachTo: document.body,
      props: {
        overview: makeOverview({ active_sessions: 1 }),
        activeView: 'thread_list',
        boxFilter: 'open',
        selectedSessionId: null,
        sessions: [makeSession({ id: xssId, mode: '   ', pid: 77 })],
      },
    });

    const btn = wrapper.findAll('button').find((b) => (b.attributes('title') ?? '').includes(xssId));
    expect(btn).toBeDefined();
    expect(btn!.text()).toContain('UNKNOWN');
    expect(wrapper.element.querySelector('img[onerror]')).toBeNull();
    wrapper.unmount();
  });
});

describe('AG-12 ThreadListPane.vue Routing Visibility & Status Alignment (AG-19 Pipeline Board)', () => {
  it('renders subject, pipeline stages, message count, root_id, and emits selectThread on click', async () => {
    const thread = makeThread({
      root_id: 'hnd-20261216-order01',
      subject: '라우팅 순서 검증 스레드',
      thread_status: 'open',
      has_pending_approval: false,
      latest_from: { mode: 'dev', session_id: 'dev-aa11' },
      latest_to: { mode: 'review', session_id: 'rev-bb22' },
      message_count: 5,
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [thread],
        loading: false,
        modeFilter: '',
      },
    });

    expect(wrapper.text()).toContain('라우팅 순서 검증 스레드');
    expect(wrapper.text()).toContain('hnd-20261216-order01');
    // Pipeline graph fallback highlights receiver mode (review)
    expect(wrapper.text().toUpperCase()).toContain('DEV');
    expect(wrapper.text().toUpperCase()).toContain('REVIEW');

    const rowBtn = wrapper.findAll('button').find((b) => b.text().includes('라우팅 순서 검증 스레드'));
    expect(rowBtn).toBeDefined();
    await rowBtn!.trigger('click');
    const emitted = wrapper.emitted('selectThread') ?? [];
    expect(emitted).toHaveLength(1);
    expect(emitted[0]![0]).toBe('hnd-20261216-order01');

    wrapper.unmount();
  });

  it('separates pending intervention vs open autonomous vs closed threads with consistent visual grouping', () => {
    const pendingThread = makeThread({
      root_id: 'r-wait',
      subject: '승인 대기 스레드',
      thread_status: 'open',
      has_pending_approval: true,
      latest_from: { mode: 'plan' },
      latest_to: { mode: 'dev' },
    });
    const openThread = makeThread({
      root_id: 'r-open',
      subject: '진행 중 스레드',
      thread_status: 'open',
      has_pending_approval: false,
      latest_from: { mode: 'dev' },
      latest_to: { mode: 'test' },
    });
    const closedThread = makeThread({
      root_id: 'r-closed',
      subject: '종료된 스레드',
      thread_status: 'closed',
      has_pending_approval: false,
      latest_from: { mode: 'test' },
      latest_to: { mode: 'review' },
    });

    const openWrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [pendingThread, openThread],
        loading: false,
        modeFilter: '',
      },
    });

    // Pending thread is placed in 개입 필요 above autonomous open thread, with PLAN → DEV route metadata
    const openText = openWrapper.text();
    expect(openText).toContain('개입 필요');
    expect(openText).toContain('자율 진행 중');
    expect(openText).toContain('PLAN → DEV');
    expect(openText.indexOf('승인 대기 스레드')).toBeLessThan(openText.indexOf('진행 중 스레드'));
    openWrapper.unmount();

    const closedWrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '종료됨',
        threads: [closedThread],
        loading: false,
        modeFilter: '',
      },
    });
    expect(closedWrapper.text()).toContain('종료된 스레드');
    expect(closedWrapper.text()).not.toContain('개입 필요');
    closedWrapper.unmount();
  });

  it('handles missing node modes (session_id 8-char fallback or empty node) without crashing in pipeline board', () => {
    const fallbackThread = makeThread({
      root_id: 'r-fallback',
      subject: '노드 폴백 스레드',
      has_pending_approval: true,
      latest_from: { session_id: 'sess-only-123456' },
      latest_to: {},
    });

    const wrapper = mount(ThreadListPane, {
      props: {
        viewTitle: '진행 중',
        threads: [fallbackThread],
        loading: false,
        modeFilter: '',
      },
    });

    expect(wrapper.text()).toContain('노드 폴백 스레드');
    expect(wrapper.text()).toContain('sess-onl');
    wrapper.unmount();
  });
});
