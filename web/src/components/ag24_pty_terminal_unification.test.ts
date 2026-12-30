import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import type { ApiClient, EventStreamClient, EventStreamHandlers } from '../contract/api';
import type {
  Message,
  OverviewResponse,
  PipelineStageNode,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
  TrustPolicyResponse,
  VaultSummary,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';

// =============================================================================
// Mock @xterm/xterm & @xterm/addon-fit (dynamically imported by terminalClient.ts)
// =============================================================================

interface MockTerminalInstance {
  options: Record<string, unknown>;
  cols: number;
  rows: number;
  openedEl: HTMLElement | null;
  written: (string | Uint8Array)[];
  resizedCalls: Array<{ cols: number; rows: number }>;
  disposed: boolean;
  focused: number;
  dataListeners: Array<(data: string) => void>;
  emitData: (data: string) => void;
}

const terminalInstances: MockTerminalInstance[] = [];
const fitAddonInstances: Array<{
  fitCalls: number;
  disposed: boolean;
  fit: ReturnType<typeof vi.fn>;
  proposeDimensions: ReturnType<typeof vi.fn>;
  dispose: ReturnType<typeof vi.fn>;
}> = [];

vi.mock('@xterm/xterm/css/xterm.css', () => ({}));

vi.mock('@xterm/xterm', () => {
  class MockTerminal {
    options: Record<string, unknown>;
    cols = 80;
    rows = 24;
    written: (string | Uint8Array)[] = [];
    resizedCalls: Array<{ cols: number; rows: number }> = [];
    openedEl: HTMLElement | null = null;
    disposed = false;
    focused = 0;
    dataListeners: Array<(data: string) => void> = [];

    constructor(opts: Record<string, unknown> = {}) {
      this.options = { ...opts };
      if (typeof opts.cols === 'number') this.cols = opts.cols;
      if (typeof opts.rows === 'number') this.rows = opts.rows;
      terminalInstances.push(this as unknown as MockTerminalInstance);
    }

    loadAddon = vi.fn();
    open = vi.fn((el: HTMLElement) => {
      this.openedEl = el;
    });
    refresh = vi.fn();
    write = vi.fn((chunk: string | Uint8Array) => {
      this.written.push(chunk);
    });
    resize = vi.fn((cols: number, rows: number) => {
      this.cols = cols;
      this.rows = rows;
      this.resizedCalls.push({ cols, rows });
    });
    clear = vi.fn();
    reset = vi.fn();
    focus = vi.fn(() => {
      this.focused += 1;
    });
    dispose = vi.fn(() => {
      this.disposed = true;
    });
    onData = vi.fn((cb: (data: string) => void) => {
      this.dataListeners.push(cb);
      return {
        dispose: () => {
          const i = this.dataListeners.indexOf(cb);
          if (i >= 0) this.dataListeners.splice(i, 1);
        },
      };
    });
    emitData(data: string) {
      for (const cb of [...this.dataListeners]) cb(data);
    }
  }
  return { Terminal: MockTerminal };
});

vi.mock('@xterm/addon-fit', () => {
  class MockFitAddon {
    fitCalls = 0;
    disposed = false;
    constructor() {
      fitAddonInstances.push(this);
    }
    fit = vi.fn(() => {
      this.fitCalls += 1;
      const latest = terminalInstances[terminalInstances.length - 1];
      if (latest) {
        latest.cols = 120 + this.fitCalls;
        latest.rows = 30 + this.fitCalls;
      }
    });
    proposeDimensions = vi.fn(() => ({ cols: 120, rows: 30 }));
    dispose = vi.fn(() => {
      this.disposed = true;
    });
  }
  return { FitAddon: MockFitAddon };
});

// =============================================================================
// Mock WebSocket & ResizeObserver
// =============================================================================

class MockWebSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;

  readonly url: string;
  readyState = MockWebSocket.CONNECTING;
  sent: string[] = [];
  closeCalls = 0;

  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;

  private listeners = new Map<string, Set<(ev: unknown) => void>>();

  constructor(url: string) {
    this.url = url;
    wsInstances.push(this);
  }

  addEventListener(type: string, fn: (ev: unknown) => void) {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set());
    this.listeners.get(type)!.add(fn);
  }

  removeEventListener(type: string, fn: (ev: unknown) => void) {
    this.listeners.get(type)?.delete(fn);
  }

  send(data: string) {
    if (this.readyState !== MockWebSocket.OPEN) {
      throw new Error('WebSocket is not OPEN');
    }
    this.sent.push(data);
  }

  close(code = 1000, reason = '') {
    this.closeCalls += 1;
    if (this.readyState === MockWebSocket.CLOSED) return;
    this.readyState = MockWebSocket.CLOSED;
    const ev = { code, reason, type: 'close' } as CloseEvent;
    this.onclose?.(ev);
    for (const fn of this.listeners.get('close') ?? []) fn(ev);
  }

  simulateOpen() {
    this.readyState = MockWebSocket.OPEN;
    const ev = { type: 'open' } as Event;
    this.onopen?.(ev);
    for (const fn of this.listeners.get('open') ?? []) fn(ev);
  }

  simulateMessage(payload: Record<string, unknown> | string) {
    const data = typeof payload === 'string' ? payload : JSON.stringify(payload);
    const ev = { data, type: 'message' } as MessageEvent;
    this.onmessage?.(ev);
    for (const fn of this.listeners.get('message') ?? []) fn(ev);
  }
}

let wsInstances: MockWebSocket[] = [];
const resizeObservers: MockResizeObserver[] = [];

class MockResizeObserver {
  private cb: ResizeObserverCallback;
  disconnected = false;
  constructor(cb: ResizeObserverCallback) {
    this.cb = cb;
    resizeObservers.push(this);
  }
  observe() {}
  unobserve() {}
  disconnect() {
    this.disconnected = true;
  }
  trigger() {
    this.cb([], this as unknown as ResizeObserver);
  }
}

import App from '../App.vue';
import AppShell from './layout/AppShell.vue';
import SidebarPane from './layout/SidebarPane.vue';
import SessionDetailPane from './session/SessionDetailPane.vue';
import SessionListPane from './session/SessionListPane.vue';
import TerminalDrawer from './session/TerminalDrawer.vue';
import StageInspector from './thread/StageInspector.vue';

function makeStorageMock(): Storage {
  const store = new Map<string, string>();
  return {
    get length() {
      return store.size;
    },
    clear() {
      store.clear();
    },
    getItem(key: string) {
      return store.has(key) ? store.get(key)! : null;
    },
    key(index: number) {
      return Array.from(store.keys())[index] ?? null;
    },
    removeItem(key: string) {
      store.delete(key);
    },
    setItem(key: string, value: string) {
      store.set(key, String(value));
    },
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-1111aaaa',
    mode: 'DEV',
    state: 'ACTIVE',
    activity_state: 'working',
    current_tool: 'edit_file',
    last_activity_at: '2026-12-25T02:00:00Z',
    pid: 4201,
    workspace: '/ws/demo',
    active_root_id: 'root-ag24',
    violation_count: 0,
    created_at: '2026-12-25T01:00:00Z',
    updated_at: '2026-12-25T02:00:00Z',
    events: [
      { timestamp: '2026-12-25T01:55:00Z', decision: 'allow', tool: 'read_file', target: 'f1.ts' },
      { timestamp: '2026-12-25T01:56:00Z', decision: 'allow', tool: 'read_file', target: 'f2.ts' },
      { timestamp: '2026-12-25T01:57:00Z', decision: 'allow', tool: 'edit_file', target: 'f3.ts' },
      { timestamp: '2026-12-25T01:58:00Z', decision: 'allow', tool: 'run_command', target: 'f4.ts' },
      { timestamp: '2026-12-25T01:59:00Z', decision: 'allow', tool: 'edit_file', target: 'f5.ts' },
    ],
    ...overrides,
  };
}

function makeOverview(overrides: Partial<OverviewResponse> = {}): OverviewResponse {
  return {
    workspace_root: '/ws/demo',
    active_sessions: 2,
    blocked_sessions: 0,
    pending_approval_count: 0,
    active_threads_count: 1,
    closed_threads_count: 0,
    status_counts: { sent: 1 },
    ...overrides,
  };
}

function makeTrustPolicy(): TrustPolicyResponse {
  return {
    workspace_root: '/ws/demo',
    strict_hitl: false,
    has_override: false,
    effective: {
      default_approval: 'manual',
      auto_approve_rules: [],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    },
    base: {
      default_approval: 'manual',
      auto_approve_rules: [],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    },
    available_modes: ['plan', 'dev', 'test', 'review'],
  };
}

const origWebSocket = globalThis.WebSocket;
const origResizeObserver = globalThis.ResizeObserver;

beforeEach(() => {
  terminalInstances.length = 0;
  fitAddonInstances.length = 0;
  wsInstances = [];
  resizeObservers.length = 0;
  vi.stubGlobal('localStorage', makeStorageMock());
  vi.stubGlobal('WebSocket', MockWebSocket);
  vi.stubGlobal('ResizeObserver', MockResizeObserver);
  document.body.innerHTML = '';
});

afterEach(() => {
  resetStoreDependencies();
  vi.unstubAllGlobals();
  globalThis.WebSocket = origWebSocket;
  globalThis.ResizeObserver = origResizeObserver;
  vi.restoreAllMocks();
});

// =============================================================================
// 1. Split Dock Layout (AppShell #terminal + TerminalDrawer without Teleport)
// =============================================================================

describe('AG-24 Split Dock Layout (AppShell + TerminalDrawer)', () => {
  const sessions = [
    makeSession({ id: 'dev-1111aaaa', mode: 'DEV', pid: 1001 }),
    makeSession({ id: 'test-2222bbbb', mode: 'TEST', pid: 1002 }),
  ];

  it('renders TerminalDrawer inside AppShell #terminal slot (NO Teleport to document.body), docks with shrink-0 for small/medium, and uses fixed inset-0 z-40 ONLY for full preset', async () => {
    const Host = {
      components: { AppShell, TerminalDrawer },
      props: ['open'],
      template: `
        <AppShell :overview="overview" connection-state="connected" notification-permission="default">
          <template #sidebar><div>SIDEBAR</div></template>
          <div data-testid="main-body">MAIN CONTENT</div>
          <template #terminal>
            <TerminalDrawer :open="open" session-id="dev-1111aaaa" :sessions="sessions" vault-id="v1" />
          </template>
        </AppShell>
      `,
      data() {
        return { overview: makeOverview(), sessions };
      },
    };

    // Mount WITHOUT teleport stub to prove <Teleport to="body"> was truly removed!
    const wrapper = mount(Host, {
      attachTo: document.body,
      props: { open: true },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    // 1. Drawer MUST live inside AppShell DOM subtree, NOT teleported directly under document.body
    const drawerInShell = wrapper.find('[role="region"][aria-label*="터미널"], [data-testid="terminal-drawer"], section[aria-label*="터미널"]');
    expect(drawerInShell.exists(), 'TerminalDrawer must render inside AppShell DOM (no Teleport to body)').toBe(true);

    // 2. Main and drawer share a vertical flex parent container so main is NOT covered by overlay
    const mainEl = wrapper.find('main');
    expect(mainEl.exists()).toBe(true);
    expect(mainEl.classes()).toContain('overflow-y-auto');
    expect(mainEl.classes()).toContain('min-h-0');
    expect(mainEl.classes()).toContain('flex-1');

    const mainParent = mainEl.element.parentElement;
    expect(mainParent).not.toBeNull();
    expect(mainParent!.className).toContain('flex-col');
    expect(mainParent!.contains(drawerInShell.element), 'TerminalDrawer must be in the same vertical flex container as <main>').toBe(true);

    // 3. Default docked bottom: shrink-0 + terminal-dock-bottom (NO fixed/inset-x-0/bottom-0)
    const mediumClasses = drawerInShell.classes();
    expect(mediumClasses).toContain('terminal-dock-bottom');
    expect(mediumClasses).toContain('shrink-0');
    expect(mediumClasses).not.toContain('fixed');
    expect(mediumClasses).not.toContain('inset-x-0');
    expect(mediumClasses).not.toContain('bottom-0');

    // 4. Keyboard resize on handle adjusts percentage while staying docked (shrink-0, NO fixed)
    const handle = wrapper.find('[data-testid="terminal-resize-handle"]');
    expect(handle.exists()).toBe(true);
    await handle.trigger('keydown', { key: 'ArrowDown' });
    await flushPromises();
    expect(handle.attributes('aria-valuenow')).toBe('45');
    expect(drawerInShell.classes()).toContain('shrink-0');
    expect(drawerInShell.classes()).not.toContain('fixed');

    // 5. Fullscreen toggle: expands to fixed inset-0 z-40 h-full
    const fullBtn = wrapper.find('[data-testid="terminal-fullscreen-toggle"]');
    expect(fullBtn.exists()).toBe(true);
    await fullBtn.trigger('click');
    await flushPromises();
    expect(drawerInShell.classes()).toContain('fixed');
    expect(drawerInShell.classes()).toContain('inset-0');
    expect(drawerInShell.classes()).toContain('z-40');
    expect(drawerInShell.classes()).toContain('h-full');

    // 6. Toggling fullscreen off MUST strip fixed/inset-0 and restore shrink-0 + terminal-dock-bottom
    await fullBtn.trigger('click');
    await flushPromises();
    expect(drawerInShell.classes()).toContain('terminal-dock-bottom');
    expect(drawerInShell.classes()).toContain('shrink-0');
    expect(drawerInShell.classes()).not.toContain('fixed');
    expect(drawerInShell.classes()).not.toContain('inset-0');

    // 7. When open=false, no residual element remains in #terminal slot
    await wrapper.setProps({ open: false });
    await flushPromises();
    expect(
      wrapper.find('[role="region"][aria-label*="터미널"], section[aria-label*="터미널"]').exists(),
    ).toBe(false);

    wrapper.unmount();
  });

  it('re-fits terminal and sends resize frame on ResizeObserver & keyboard resize in control mode, and blocks resize in watch mode (AG-26)', async () => {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: {
        open: true,
        sessionId: 'dev-1111aaaa',
        sessions,
        vaultId: 'v1',
      },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const term = terminalInstances[terminalInstances.length - 1]!;
    expect(term.openedEl).not.toBeNull();
    Object.defineProperty(term.openedEl!, 'clientWidth', { configurable: true, value: 900 });
    Object.defineProperty(term.openedEl!, 'clientHeight', { configurable: true, value: 400 });

    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 100, rows: 30 });
    await flushPromises();

    const fitAddon = fitAddonInstances[fitAddonInstances.length - 1]!;
    expect(resizeObservers.length).toBeGreaterThanOrEqual(1);
    const activeObserver = resizeObservers[resizeObservers.length - 1]!;

    // 1. Control mode (default): ResizeObserver trigger MUST call fit() & send resize frame!
    const callsBeforeRO = fitAddon.fitCalls;
    const resizeBeforeRO = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    activeObserver.trigger();
    await nextTick();
    await flushPromises();
    expect(fitAddon.fitCalls).toBeGreaterThan(callsBeforeRO);
    expect(ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length).toBeGreaterThan(resizeBeforeRO);

    // 2. Keyboard resize on handle in control mode MUST trigger fit() + resize frame!
    const callsBeforeKey = fitAddon.fitCalls;
    const resizeBeforeKey = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    await wrapper.find('[data-testid="terminal-resize-handle"]').trigger('keydown', { key: 'ArrowDown' });
    await nextTick();
    await flushPromises();
    expect(fitAddon.fitCalls).toBeGreaterThan(callsBeforeKey);
    expect(ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length).toBeGreaterThan(resizeBeforeKey);

    // 3. Switch to watch mode -> ResizeObserver & keyboard resize MUST NOT call fit() or send resize!
    await wrapper.find('[data-testid="terminal-control-toggle"]').trigger('click');
    await flushPromises();
    const fitCallsWatch = fitAddon.fitCalls;
    const resizeWatch = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    activeObserver.trigger();
    await wrapper.find('[data-testid="terminal-resize-handle"]').trigger('keydown', { key: 'ArrowUp' });
    await nextTick();
    await flushPromises();
    expect(fitAddon.fitCalls, 'watch mode must ignore ResizeObserver').toBe(fitCallsWatch);
    expect(ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize')).toHaveLength(resizeWatch);

    wrapper.unmount();
  });
});

// =============================================================================
// 2. Unified Labels, Entry Points & Edge Cases (4 Components)
// =============================================================================

describe('AG-24 Unified Terminal Entry Points & Legacy Removal (Component Blackbox)', () => {
  it('SidebarPane unifies label to 터미널 열기, highlights activeTerminalSessionId with bg-status-info-bg/text-status-info & aria-pressed, and preserves selectedSessionId highlight', async () => {
    const s1 = makeSession({ id: 'dev-1111aaaa', mode: 'DEV', pid: 1001, created_at: '2026-12-25T01:00:00Z' });
    const s2 = makeSession({ id: 'test-2222bbbb', mode: 'TEST', pid: 1002, created_at: '2026-12-25T02:00:00Z' });

    const wrapper = mount(SidebarPane, {
      props: {
        overview: makeOverview(),
        activeView: 'session_detail',
        boxFilter: 'open',
        selectedSessionId: 'dev-1111aaaa',
        activeTerminalSessionId: 'test-2222bbbb',
        sessions: [s1, s2],
      },
    });

    // Legacy phrasing MUST NOT exist
    expect(wrapper.html()).not.toContain('실시간 터미널 열기');
    expect(wrapper.html()).not.toContain('라이브 터미널 열기');

    const termBtns = wrapper
      .findAll('button')
      .filter((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    expect(termBtns).toHaveLength(2);

    // s1 terminal button is NOT active
    expect(termBtns[0]!.attributes('aria-pressed')).toBe('false');
    expect(termBtns[0]!.classes()).not.toContain('bg-status-info-bg');

    // s2 terminal button IS active
    expect(termBtns[1]!.attributes('aria-pressed')).toBe('true');
    expect(termBtns[1]!.classes()).toContain('bg-status-info-bg');
    expect(termBtns[1]!.classes()).toContain('text-status-info');

    // Clicking s2 terminal button emits openTerminal ONLY (not selectSession)
    await termBtns[1]!.trigger('click');
    expect(wrapper.emitted('openTerminal')).toEqual([['test-2222bbbb']]);
    expect(wrapper.emitted('selectSession')).toBeUndefined();

    // Edge case: activeTerminalSessionId=null or unknown ID highlights 0 terminal buttons
    await wrapper.setProps({ activeTerminalSessionId: 'non-existent-session' });
    for (const btn of termBtns) {
      expect(btn.attributes('aria-pressed')).toBe('false');
      expect(btn.classes()).not.toContain('bg-status-info-bg');
    }

    // Selected session row MUST have bg-surface-active highlight somewhere on its row/button!
    const selectedSessBtn = wrapper
      .findAll('button')
      .find((b) => (b.attributes('title') ?? '').includes('dev-1111aaaa'));
    expect(selectedSessBtn).toBeDefined();
    const rowEl = selectedSessBtn!.element.parentElement;
    const hasActiveBg =
      selectedSessBtn!.classes().includes('bg-surface-active') ||
      (rowEl?.className.includes('bg-surface-active') ?? false);
    expect(
      hasActiveBg,
      'SidebarPane must highlight selectedSessionId with bg-surface-active on button or row container',
    ).toBe(true);

    wrapper.unmount();
  });

  it('SessionListPane renders non-nested role=button card with [터미널] button, stops click & keyboard propagation from [터미널], and supports Enter/Space card activation', async () => {
    const s1 = makeSession({ id: 'dev-list-1', mode: 'DEV', violation_count: 2 });
    const wrapper = mount(SessionListPane, {
      props: { sessions: [s1], loading: false },
    });

    // 1. Valid HTML: NO nested <button> inside <button>
    expect(wrapper.find('button button').exists()).toBe(false);

    // 2. Card is accessible role="button" with tabindex="0"
    const card = wrapper.find('[role="button"]');
    expect(card.exists()).toBe(true);
    expect(card.attributes('tabindex')).toBe('0');

    // 3. Terminal button has unified label '터미널' and accessible label containing '터미널 열기'
    const termBtn = card.findAll('button').find((b) => b.text().trim() === '터미널');
    expect(termBtn).toBeDefined();
    expect(termBtn!.attributes('aria-label') ?? '').toContain('터미널 열기');
    expect(wrapper.html()).not.toContain('라이브 터미널');
    expect(wrapper.html()).not.toContain('실시간 터미널');

    // 4. Clicking [터미널] emits ONLY openTerminal (NO selectSession!)
    await termBtn!.trigger('click');
    expect(wrapper.emitted('openTerminal')).toEqual([['dev-list-1']]);
    expect(wrapper.emitted('selectSession')).toBeUndefined();

    // 5. ADVERSARIAL EDGE CASE: Pressing Enter/Space on [터미널] button MUST NOT bubble to card's selectSession!
    await termBtn!.trigger('keydown', { key: 'Enter' });
    await termBtn!.trigger('keydown', { key: ' ' });
    expect(
      wrapper.emitted('selectSession'),
      'DEFECT: Enter/Space on [터미널] button bubbled to parent card div[role=button] and emitted selectSession!',
    ).toBeUndefined();

    // 6. Clicking card emits selectSession
    await card.trigger('click');
    expect(wrapper.emitted('selectSession')).toEqual([['dev-list-1']]);

    // 7. Keyboard Enter & Space directly on card emits selectSession
    await card.trigger('keydown', { key: 'Enter' });
    await card.trigger('keydown', { key: ' ' });
    expect(wrapper.emitted('selectSession')?.length).toBeGreaterThanOrEqual(3);

    wrapper.unmount();
  });

  it('SessionDetailPane places unified [터미널] button in header, removes PTY ringbuffer snapshot & quick prompt, and preserves controls & tool logs', async () => {
    const sess = makeSession({ id: 'dev-detail-1', mode: 'DEV', violation_count: 1 });
    const wrapper = mount(SessionDetailPane, {
      props: { session: sess, loading: false, error: null },
    });

    const text = wrapper.text();
    // Removed legacy UI
    expect(text).not.toContain('최근 터미널 출력');
    expect(text).not.toContain('PTY 링버퍼');
    expect(text).not.toContain('빠른 프롬프트');
    expect(text).not.toContain('라이브 터미널 열기');
    expect(text).not.toContain('실시간 터미널 열기');
    expect(wrapper.findAll('input').some((i) => (i.attributes('placeholder') ?? '').includes('프롬프트'))).toBe(false);
    expect(wrapper.findAll('button').some((b) => b.text().includes('새로고침'))).toBe(false);

    // Unified [터미널] button in header
    const termBtn = wrapper.findAll('button').find((b) => b.text().trim() === '터미널');
    expect(termBtn).toBeDefined();
    expect(termBtn!.attributes('aria-label') ?? '').toContain('터미널 열기');
    await termBtn!.trigger('click');
    expect(wrapper.emitted('openTerminal')).toEqual([['dev-detail-1']]);

    // Preserved controls & tool logs
    expect(text).toContain('실시간 세션 제어');
    expect(text).toContain('실시간 도구 호출 로그');
    expect(text).toContain('DENY 초기화');

    wrapper.unmount();
  });

  it('StageInspector renders compact active session status bar (max 3 recent tool chips, neutral DENY tone, unified [터미널] label), removes PTY snapshot & quick prompt, and respects closed/past/paused/null boundaries', async () => {
    const runningStage: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'running',
      is_current: true,
      session_id: 'dev-stage-1',
    };
    const sessWith6Events = makeSession({
      id: 'dev-stage-1',
      mode: 'DEV',
      state: 'BLOCKED',
      activity_state: 'working',
      current_tool: 'edit_file',
      violation_count: 2,
      events: [
        { timestamp: '2026-12-25T01:50:00Z', decision: 'allow', tool: 'read_file', target: 'oldest_1.ts' },
        { timestamp: '2026-12-25T01:51:00Z', decision: 'allow', tool: 'read_file', target: 'oldest_2.ts' },
        { timestamp: '2026-12-25T01:52:00Z', decision: 'allow', tool: 'read_file', target: 'oldest_3.ts' },
        { timestamp: '2026-12-25T01:53:00Z', decision: 'allow', tool: 'edit_file', target: 'recent_4.ts' },
        { timestamp: '2026-12-25T01:54:00Z', decision: 'DENY', tool: 'edit_file', target: 'recent_5_denied.ts', rule_name: 'dev-deny-contract' },
        { timestamp: '2026-12-25T01:55:00Z', decision: 'allow', tool: 'run_command', target: 'recent_6.ts' },
      ],
    });

    const wrapper = mount(StageInspector, {
      props: {
        stage: runningStage,
        threadStatus: 'open',
        boundSession: sessWith6Events,
      },
    });

    const text = wrapper.text();
    // 1. Removed PTY snapshot & quick prompt
    expect(text).not.toContain('마지막 터미널 출력');
    expect(text).not.toContain('최근 터미널 출력');
    expect(text).not.toContain('빠른 프롬프트');
    expect(text).not.toContain('구버전 런처');
    expect(text).not.toContain('PTY 제어 소켓 미연결');
    expect(wrapper.find('input[type="text"]').exists()).toBe(false);
    expect(wrapper.findAll('button').some((b) => b.text().includes('새로고침'))).toBe(false);

    // 2. Compact status bar (scoped!) shows activity, tool, and latest 3 events ONLY (oldest_1..3 excluded!)
    const statusBar = wrapper.find('[aria-label="활성 세션 상태 바"]');
    expect(statusBar.exists(), 'StageInspector must render scoped [aria-label="활성 세션 상태 바"]').toBe(true);
    const barText = statusBar.text();
    expect(barText).toContain('WORKING');
    expect(barText).toContain('edit_file');
    expect(barText).toContain('recent_6.ts');
    expect(barText).toContain('recent_5_denied.ts');
    expect(barText).toContain('recent_4.ts');
    expect(barText).not.toContain('oldest_3.ts');
    expect(barText).not.toContain('oldest_2.ts');
    expect(barText).not.toContain('oldest_1.ts');

    // 3. DENY demotion invariant: compact bar MUST NOT leak status-blocked red styling on DENY tool chip!
    const blockedEls = wrapper.findAll('[class*="status-blocked"]').map((el) => el.element.outerHTML);
    expect(
      blockedEls,
      `DEFECT: StageInspector compact active session bar leaked status-blocked red tone! elements=${JSON.stringify(blockedEls)}`,
    ).toEqual([]);

    // 4. Unified [터미널] button label + [일시정지] + [세션 상세]
    const termBtn = wrapper.findAll('button').find((b) => b.text().trim() === '터미널');
    expect(termBtn).toBeDefined();
    expect(termBtn!.attributes('aria-label') ?? '').toContain('터미널 열기');
    await termBtn!.trigger('click');
    expect(wrapper.emitted('openTerminal')).toEqual([['dev-stage-1']]);

    const pauseBtn = wrapper.findAll('button').find((b) => b.text().includes('일시정지'));
    expect(pauseBtn).toBeDefined();
    await pauseBtn!.trigger('click');
    expect(wrapper.emitted('pauseSession')).toEqual([['dev-stage-1']]);

    const detailBtn = wrapper.findAll('button').find((b) => b.text().includes('세션 상세'));
    expect(detailBtn).toBeDefined();
    await detailBtn!.trigger('click');
    expect(wrapper.emitted('openSession')).toEqual([['dev-stage-1']]);

    // 5. Edge case: PAUSED session hides [일시정지] button while keeping [터미널]
    await wrapper.setProps({
      boundSession: makeSession({ id: 'dev-stage-1', state: 'PAUSED', paused: true }),
    });
    expect(wrapper.findAll('button').some((b) => b.text().includes('일시정지'))).toBe(false);
    expect(wrapper.findAll('button').some((b) => b.text().trim() === '터미널')).toBe(true);

    // 5b. Edge case: events: [] omits '최근 도구' chip row inside compact status bar
    await wrapper.setProps({
      boundSession: makeSession({ id: 'dev-stage-1', events: [] }),
    });
    const emptyEventsBar = wrapper.find('[aria-label="활성 세션 상태 바"]');
    expect(emptyEventsBar.exists()).toBe(true);
    expect(emptyEventsBar.text()).not.toContain('최근 도구');

    // 6. Edge case: XSS payload in current_tool and event target is safely escaped
    await wrapper.setProps({
      boundSession: makeSession({
        id: 'dev-stage-1',
        current_tool: '<img src=x onerror=alert(1)>',
        events: [{ timestamp: '2026-12-25T01:55:00Z', decision: 'allow', tool: 'run', target: '<script>alert(2)</script>' }],
      }),
    });
    expect(wrapper.findAll('img')).toHaveLength(0);
    expect(wrapper.findAll('script')).toHaveLength(0);

    // 7. Edge case: closed thread hides active session bar & [터미널]
    await wrapper.setProps({ threadStatus: 'closed' });
    expect(wrapper.findAll('button').some((b) => b.text().trim() === '터미널')).toBe(false);

    // 8. Edge case: past stage (is_current=false) hides active session bar & [터미널]
    await wrapper.setProps({ threadStatus: 'open', stage: { ...runningStage, is_current: false } });
    expect(wrapper.findAll('button').some((b) => b.text().trim() === '터미널')).toBe(false);

    // 9. Edge case: boundSession=null on current stage does not crash and hides [터미널]
    await wrapper.setProps({ stage: runningStage, boundSession: null });
    expect(wrapper.findAll('button').some((b) => b.text().trim() === '터미널')).toBe(false);

    wrapper.unmount();
  });
});

// =============================================================================
// 3. App.vue E2E Integration — Zero /output Polling, All 4 Entry Points, Toggle & Vault Switch
// =============================================================================

describe('AG-24 App.vue Full Integration (Split Dock, 4 Entry Points, Zero /output Polling, Edge Cases)', () => {
  function setupAppFixtures() {
    const holder: { handlers: EventStreamHandlers | null } = { handlers: null };
    const events: EventStreamClient = {
      connect: vi.fn((h) => {
        holder.handlers = h;
        return vi.fn();
      }),
    };

    const devSess = makeSession({ id: 'dev-app-01', mode: 'DEV', pid: 7001, created_at: '2026-12-25T01:00:00Z' });
    const testSess = makeSession({ id: 'test-app-02', mode: 'TEST', pid: 7002, created_at: '2026-12-25T02:00:00Z' });
    const vaults: VaultSummary[] = [
      {
        id: 'vault-a',
        name: 'Vault A',
        path: '/ws/a',
        source: 'default',
        pinned: true,
        is_default: true,
        removable: false,
        active_sessions: 2,
        blocked_sessions: 0,
        pending_approval_count: 0,
      },
      {
        id: 'vault-b',
        name: 'Vault B',
        path: '/ws/b',
        source: 'registered',
        pinned: false,
        is_default: false,
        removable: true,
        active_sessions: 0,
        blocked_sessions: 0,
        pending_approval_count: 0,
      },
    ];

    const threadSummary: ThreadSummary = {
      root_id: 'root-ag24',
      subject: 'AG-24 Split Dock Thread',
      thread_status: 'open',
      latest_message_id: 'm1',
      latest_type: 'task',
      latest_status: 'sent',
      latest_from: { mode: 'plan' },
      latest_to: { mode: 'dev', session_id: 'dev-app-01' },
      has_pending_approval: false,
      has_waiting_response: false,
      message_count: 1,
      updated_at: '2026-12-25T02:00:00Z',
    };

    const msg: Message = {
      id: 'm1',
      root_id: 'root-ag24',
      board_path: '.guard/board/root-ag24.md',
      type: 'task',
      from: { mode: 'plan' },
      to: { mode: 'dev', session_id: 'dev-app-01' },
      summary: 'Split Dock 구현',
      status: 'sent',
      created_at: '2026-12-25T02:00:00Z',
      updated_at: '2026-12-25T02:00:00Z',
    };

    const threadDetail: ThreadDetailResponse = {
      root_id: 'root-ag24',
      subject: 'AG-24 Split Dock Thread',
      thread_status: 'open',
      board_path: '.guard/board/root-ag24.md',
      board_markdown: '# Board',
      git_diff_stat: { available: false, summary: '', files: [] },
      sender_violations: {},
      messages: [msg],
      pipeline: {
        attention_level: 'none',
        focus_stage: 'dev',
        focus_step_id: 'step-2',
        total_steps: 2,
        stages: [
          { step_id: 'step-1', step_index: 1, mode: 'plan', state: 'passed' },
          { step_id: 'step-2', step_index: 2, mode: 'dev', state: 'running', is_current: true, session_id: 'dev-app-01' },
        ],
      },
    };

    const getSessionOutput = vi.fn().mockResolvedValue({
      session_id: 'dev-app-01',
      available: true,
      lines: ['SHOULD_NEVER_BE_FETCHED'],
      can_prompt: true,
    });
    const sendSessionPrompt = vi.fn().mockResolvedValue({ session_id: 'dev-app-01', pushed: true });

    const api: ApiClient = {
      getOverview: vi.fn().mockResolvedValue(makeOverview()),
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
      listSessions: vi.fn().mockResolvedValue({ sessions: [devSess, testSess] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/ws/demo', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue(makeTrustPolicy()),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
      resetViolations: vi.fn(),
      updateSessionMode: vi.fn(),
      updateSessionScope: vi.fn(),
      pauseSession: vi.fn(),
      resumeSession: vi.fn(),
      getSessionOutput,
      sendSessionPrompt,
      readFile: vi.fn(),
      listVaults: vi.fn().mockResolvedValue({ default_vault_id: 'vault-a', vaults }),
      getVault: vi.fn(),
      registerVault: vi.fn(),
      updateVault: vi.fn(),
      unregisterVault: vi.fn(),
    };

    return { api, events, holder, getSessionOutput, sendSessionPrompt };
  }

  it('never calls /output or /prompt across thread detail, session list, session detail, and SSE sessions_updated, and opens Split Dock consistently from all 4 entry points', async () => {
    const { api, events, holder, getSessionOutput, sendSessionPrompt } = setupAppFixtures();
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    // 1. Open ThreadDetailPane -> click StageInspector [터미널]
    const threadBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('AG-24 Split Dock Thread'));
    expect(threadBtn).toBeDefined();
    await threadBtn!.trigger('click');
    await flushPromises();

    // Trigger SSE sessions_updated while viewing ThreadDetailPane
    holder.handlers?.onSessionsUpdated?.({
      active_sessions: 2,
      blocked_session_ids: [],
      working_session_ids: ['dev-app-01'],
      timestamp: '2026-12-25T02:05:00Z',
    });
    await flushPromises();

    const stageTermBtn = wrapper.find('main').findAll('button').find((b) => b.text().trim() === '터미널');
    expect(stageTermBtn).toBeDefined();
    await stageTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(wsInstances).toHaveLength(1);
    expect(wsInstances[0]!.url).toContain('/api/sessions/dev-app-01/terminal');

    // Sidebar icon for dev-app-01 MUST now be active (aria-pressed="true")
    const sidebarTermBtns = () =>
      wrapper
        .find('aside')
        .findAll('button')
        .filter((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    expect(sidebarTermBtns()[0]!.attributes('aria-pressed')).toBe('true');
    expect(sidebarTermBtns()[1]!.attributes('aria-pressed')).toBe('false');

    // 2. Navigate to SessionListPane ("전체 세션") -> click TEST card's [터미널] button
    const allSessionsBtn = wrapper.find('aside').findAll('button').find((b) => b.text().includes('전체 세션'));
    await allSessionsBtn!.trigger('click');
    await flushPromises();

    const cards = wrapper.find('main').findAll('[role="button"]');
    const testCard = cards.find((c) => c.text().includes('test-app'));
    expect(testCard).toBeDefined();
    const listTermBtn = testCard!.findAll('button').find((b) => b.text().trim() === '터미널');
    expect(listTermBtn).toBeDefined();
    await listTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    // Should switch Split Dock to test-app-02 WITHOUT leaving SessionListPane!
    expect(wsInstances).toHaveLength(2);
    expect(wsInstances[1]!.url).toContain('/api/sessions/test-app-02/terminal');
    expect(wrapper.find('main').text()).toContain('dev-app-'); // still on SessionListPane!
    expect(sidebarTermBtns()[1]!.attributes('aria-pressed')).toBe('true');

    // 2b. Switching session tab INSIDE TerminalDrawer updates SidebarPane activeTerminalSessionId highlight!
    const drawerRegion = wrapper.find('[role="region"][aria-label*="터미널"], section[aria-label*="터미널"]');
    expect(drawerRegion.exists()).toBe(true);
    const devDrawerTab = drawerRegion.findAll('button').find((b) => b.text().includes('DEV'));
    expect(devDrawerTab).toBeDefined();
    await devDrawerTab!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    expect(sidebarTermBtns()[0]!.attributes('aria-pressed')).toBe('true');
    expect(sidebarTermBtns()[1]!.attributes('aria-pressed')).toBe('false');
    const wsCountAfterTab = wsInstances.length;

    // 3. Re-click SAME active session's sidebar terminal icon -> predictable close/focus (NO duplicate WS!)
    await sidebarTermBtns()[0]!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    expect(
      wsInstances.length,
      'Re-clicking same open session terminal icon must not spawn duplicate WebSocket',
    ).toBe(wsCountAfterTab);

    // 4. Open SessionDetailPane for dev-app-01 -> trigger SSE -> click header [터미널]
    const devSidebarBtn = wrapper.find('aside').findAll('button').find((b) => (b.attributes('title') ?? '').includes('dev-app-01'));
    await devSidebarBtn!.trigger('click');
    await flushPromises();

    holder.handlers?.onSessionsUpdated?.({
      active_sessions: 2,
      blocked_session_ids: [],
      working_session_ids: ['dev-app-01'],
      timestamp: '2026-12-25T02:06:00Z',
    });
    await flushPromises();

    const detailTermBtn = wrapper.find('main').findAll('button').find((b) => b.text().trim() === '터미널');
    expect(detailTermBtn).toBeDefined();
    await detailTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(wsInstances[wsInstances.length - 1]!.url).toContain('/api/sessions/dev-app-01/terminal');

    // 5. Switch to 관전 모드 via single control toggle then close drawer via Escape -> clears Sidebar active highlight!
    const drawerControlToggle = wrapper
      .find('[role="region"][aria-label*="터미널"]')
      .find('[data-testid="terminal-control-toggle"]');
    expect(drawerControlToggle.exists()).toBe(true);
    await drawerControlToggle.trigger('click');
    await flushPromises();
    expect(drawerControlToggle.text()).toContain('관전');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    expect(sidebarTermBtns()[0]!.attributes('aria-pressed')).toBe('false');
    expect(sidebarTermBtns()[1]!.attributes('aria-pressed')).toBe('false');

    // 6. Zero /output or /prompt calls throughout the entire workflow!
    expect(getSessionOutput).not.toHaveBeenCalled();
    expect(sendSessionPrompt).not.toHaveBeenCalled();

    wrapper.unmount();
  });

  it('ADVERSARIAL EDGE CASE: switching Vault while TerminalDrawer is docked closes the old Vault terminal & WebSocket cleanly', async () => {
    const { api, events } = setupAppFixtures();
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    // Open terminal on Vault A
    const sidebarTermBtn = wrapper
      .find('aside')
      .findAll('button')
      .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    expect(sidebarTermBtn).toBeDefined();
    await sidebarTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(wsInstances).toHaveLength(1);
    const wsVaultA = wsInstances[0]!;
    wsVaultA.simulateOpen();
    wsVaultA.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Switch to Vault B via header VaultSwitcher
    const vaultTrigger = wrapper.find('header').findAll('button').find((b) => b.text().includes('Vault A'));
    expect(vaultTrigger).toBeDefined();
    await vaultTrigger!.trigger('click');
    await flushPromises();

    const vaultBBtn = wrapper.findAll('button').find((b) => b.text().includes('Vault B'));
    expect(vaultBBtn).toBeDefined();
    await vaultBBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    // Old Vault A terminal MUST be closed (no stale cross-vault terminal left docked!)
    expect(
      wsVaultA.closeCalls,
      'DEFECT: Switching Vault left previous Vault terminal WebSocket open!',
    ).toBeGreaterThanOrEqual(1);
    expect(
      wrapper.find('[role="region"][aria-label*="터미널"], section[aria-label*="터미널"]').exists(),
      'DEFECT: Switching Vault left previous Vault TerminalDrawer open!',
    ).toBe(false);

    wrapper.unmount();
  });

  it('ADVERSARIAL EDGE CASE: clicking 세션 상세 from TerminalDrawer in full (fixed inset-0) mode navigates to SessionDetailPane WITHOUT leaving fullscreen overlay blocking it', async () => {
    const { api, events } = setupAppFixtures();
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    // Open terminal & expand to '전체' (fixed inset-0 z-40)
    const sidebarTermBtn = wrapper
      .find('aside')
      .findAll('button')
      .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    await sidebarTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    const drawerRegion = () =>
      wrapper.find('[role="region"][aria-label*="터미널"], section[aria-label*="터미널"]');
    const fullBtn = drawerRegion().find('[data-testid="terminal-fullscreen-toggle"]');
    expect(fullBtn.exists()).toBe(true);
    await fullBtn.trigger('click');
    await flushPromises();
    expect(drawerRegion().classes()).toContain('fixed');

    // Click '세션 상세' inside TerminalDrawer (unconditional assertion — never skip silently!)
    const sessionDetailBtn = drawerRegion()
      .findAll('button')
      .find((b) => b.text().includes('세션 상세') || (b.attributes('title') ?? '').includes('세션 상세'));
    expect(sessionDetailBtn, 'TerminalDrawer must expose 세션 상세 button for active session').toBeDefined();
    await sessionDetailBtn!.trigger('click');
    await flushPromises();
    // Main navigated to SessionDetailPane
    expect(wrapper.find('main').text()).toContain('실시간 세션 제어');
    // Fullscreen overlay MUST NOT remain fixed inset-0 blocking SessionDetailPane!
    const stillBlocking = drawerRegion().exists() && drawerRegion().classes().includes('fixed');
    expect(
      stillBlocking,
      'DEFECT: Clicking 세션 상세 in full-screen TerminalDrawer left fixed inset-0 overlay covering SessionDetailPane!',
    ).toBe(false);

    wrapper.unmount();
  });

  it('ADVERSARIAL EDGE CASE: when docked session disappears from SSE sessions list, sidebar clears buttons and TerminalDrawer stays open with fallback session ID chip and no 세션 상세 button', async () => {
    const { api, events, holder } = setupAppFixtures();
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    const sidebarTermBtn = wrapper
      .find('aside')
      .findAll('button')
      .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    expect(sidebarTermBtn).toBeDefined();
    await sidebarTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    // Backend now returns 0 active sessions
    (api.listSessions as ReturnType<typeof vi.fn>).mockResolvedValue({ sessions: [] });
    holder.handlers?.onSessionsUpdated?.({
      active_sessions: 0,
      blocked_session_ids: [],
      working_session_ids: [],
      timestamp: '2026-12-25T02:10:00Z',
    });
    await flushPromises();

    // 1. Sidebar has 0 session terminal buttons
    const remainingSidebarTermBtns = wrapper
      .find('aside')
      .findAll('button')
      .filter((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    expect(remainingSidebarTermBtns).toHaveLength(0);

    // 2. TerminalDrawer stays mounted (preserving last output screen) with fallback session ID chip
    const drawerRegion = wrapper.find('[role="region"][aria-label*="터미널"], section[aria-label*="터미널"]');
    expect(drawerRegion.exists(), 'TerminalDrawer must remain mounted when active session exits').toBe(true);
    expect(drawerRegion.text()).toContain('dev-app-');

    // 3. 세션 상세 button is hidden because activeSession is now null
    const detailBtnAfterExit = drawerRegion
      .findAll('button')
      .find((b) => b.text().includes('세션 상세') || (b.attributes('title') ?? '').includes('세션 상세'));
    expect(detailBtnAfterExit, '세션 상세 button must not render when session no longer exists').toBeUndefined();

    wrapper.unmount();
  });
});

// =============================================================================
// 4. 2nd-Order Adversarial Edge-Case Probes on DEF-1 ~ DEF-5 Fixes
// =============================================================================

describe('AG-24 2nd-Order Edge-Case Probes (UTF-8 Chunking, Control Reset, Preset Downgrade, Inner Click)', () => {
  function fromBase64Utf8(b64: string): string {
    const bin = atob(b64);
    const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
    return new TextDecoder('utf-8', { fatal: false }).decode(bytes);
  }

  const sessions = [
    makeSession({ id: 'dev-1111aaaa', mode: 'DEV', pid: 1001 }),
    makeSession({ id: 'test-2222bbbb', mode: 'TEST', pid: 1002 }),
  ];

  it('2ND-ORDER DEF-5: chunks >16 KiB 3-byte Korean, 4-byte emoji surrogate pairs, and exact-boundary straddling strings with zero U+FFFD corruption', async () => {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: {
        open: true,
        sessionId: 'dev-1111aaaa',
        sessions,
        vaultId: 'v1',
      },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Already in 직접 제어 (default)
    expect(wrapper.find('[data-testid="terminal-control-toggle"]').text()).toContain('제어');

    const term = terminalInstances[terminalInstances.length - 1]!;
    const cases: Array<{ name: string; payload: string; expectedFrames: number | null }> = [
      { name: 'exact 16384B ASCII cap (single frame)', payload: 'a'.repeat(16384), expectedFrames: 1 },
      { name: '16385B ASCII off-by-one (two frames)', payload: 'a'.repeat(16385), expectedFrames: 2 },
      { name: '4-byte emoji straddling 16384B boundary (16381 + 4 = 16385B)', payload: `${'a'.repeat(16381)}🚀`, expectedFrames: 2 },
      { name: '3-byte Korean straddling 16384B boundary', payload: `${'a'.repeat(16382)}가🚀끝`, expectedFrames: 2 },
      { name: '21000B 3-byte Korean', payload: '가'.repeat(7000), expectedFrames: null },
      { name: '20000B 4-byte emoji surrogate pairs', payload: '🚀'.repeat(5000), expectedFrames: null },
    ];

    for (const tc of cases) {
      ws.sent.length = 0;
      term.emitData(tc.payload);
      await flushPromises();

      const frames = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input');
      if (tc.expectedFrames !== null) {
        expect(frames.length, `Unexpected frame count for ${tc.name}`).toBe(tc.expectedFrames);
      } else {
        expect(frames.length, `Expected multi-frame chunking for ${tc.name}`).toBeGreaterThanOrEqual(2);
      }

      let reconstructed = '';
      for (const frame of frames) {
        const bin = atob(frame.data);
        expect(bin.length, `Chunk exceeded 16 KiB raw UTF-8 byte cap in ${tc.name}`).toBeLessThanOrEqual(16 * 1024);
        const decoded = fromBase64Utf8(frame.data);
        expect(decoded, `Chunk split multi-byte UTF-8 or surrogate pair (U+FFFD) in ${tc.name}!`).not.toContain('\uFFFD');
        reconstructed += decoded;
      }
      expect(reconstructed, `Reconstructed payload mismatch in ${tc.name}`).toBe(tc.payload);
    }

    wrapper.unmount();
  });

  it('2ND-ORDER DEF-1: after sessionId switch from 직접 제어, Ctrl+C is blocked, Escape closes drawer, and vaultId switch with same sessionId also resets to 관전 모드', async () => {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: {
        open: true,
        sessionId: 'dev-1111aaaa',
        sessions,
        vaultId: 'vault-a',
      },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    wsInstances[0]!.simulateOpen();
    wsInstances[0]!.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Enable 직접 제어 on session 1
    // Already in 직접 제어 (default)
    expect(wrapper.find('[data-testid="terminal-control-toggle"]').text()).toContain('제어');

    // Switch sessionId -> session 2 (same Vault preserves controlMode per AG-25)
    await wrapper.setProps({ sessionId: 'test-2222bbbb' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws2 = wsInstances[wsInstances.length - 1]!;
    ws2.simulateOpen();
    ws2.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // 1. Switch vaultId while keeping same sessionId -> MUST reset to safe 관전 모드!
    await wrapper.setProps({ vaultId: 'vault-b' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws3 = wsInstances[wsInstances.length - 1]!;
    ws3.simulateOpen();
    ws3.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // 2. Ctrl+C and typing must be blocked in cross-vault reset 관전 모드
    const ctrlCBtn = wrapper.findAll('button').find((b) => b.text().includes('Ctrl+C'));
    await ctrlCBtn!.trigger('click');
    await flushPromises();
    const term3 = terminalInstances[terminalInstances.length - 1]!;
    term3.emitData('cross-vault-accidental-input\r');
    await flushPromises();
    expect(
      ws3.sent,
      'DEFECT (2nd-order DEF-1): switching vaultId with same sessionId did NOT reset controlMode to safe 관전 모드!',
    ).toHaveLength(0);

    // 3. Escape MUST emit close because controlMode is back to watch
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    expect(wrapper.emitted('close')).toHaveLength(1);

    wrapper.unmount();
  });

  it('2ND-ORDER DEF-4 & DEF-3: openSessionDetail preserves small preset (h-1/3) without forcing medium, and clicking inner text span of SessionListPane card still emits selectSession', async () => {
    // 1. TerminalDrawer resized to 40%: clicking 세션 상세 preserves 40% without resetting to 50%
    const drawer = mount(TerminalDrawer, {
      attachTo: document.body,
      props: {
        open: true,
        sessionId: 'dev-1111aaaa',
        sessions,
        vaultId: 'v1',
      },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const handle = drawer.find('[data-testid="terminal-resize-handle"]');
    await handle.trigger('keydown', { key: 'ArrowDown' });
    await handle.trigger('keydown', { key: 'ArrowDown' });
    await flushPromises();
    expect(handle.attributes('aria-valuenow')).toBe('40');

    const detailBtn = drawer.find('button[aria-label="세션 상세"]');
    expect(detailBtn.exists()).toBe(true);
    await detailBtn.trigger('click');
    await flushPromises();
    expect(drawer.emitted('openSessionDetail')).toEqual([['dev-1111aaaa']]);
    expect(handle.attributes('aria-valuenow')).toBe('40');
    drawer.unmount();

    // 2. SessionListPane: clicking inner span inside card emits selectSession
    const list = mount(SessionListPane, {
      props: { sessions: [sessions[0]!], loading: false },
    });
    const innerSpan = list.find('[role="button"] span');
    expect(innerSpan.exists()).toBe(true);
    await innerSpan.trigger('click');
    expect(list.emitted('selectSession')).toEqual([['dev-1111aaaa']]);
    list.unmount();
  });
});
