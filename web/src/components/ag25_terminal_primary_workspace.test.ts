import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import type { ApiClient, EventStreamClient, EventStreamHandlers } from '../contract/api';
import type {
  Message,
  OverviewResponse,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
  TrustPolicyResponse,
  VaultSummary,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { readTerminalTheme } from '../utils/terminalClient';

// =============================================================================
// Mock @xterm/xterm & @xterm/addon-fit
// =============================================================================

interface MockTerminalInstance {
  options: Record<string, unknown>;
  cols: number;
  rows: number;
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
    open = vi.fn();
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
        latest.cols = 130 + this.fitCalls;
        latest.rows = 40 + this.fitCalls;
      }
    });
    proposeDimensions = vi.fn(() => ({ cols: 130, rows: 40 }));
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
import TerminalDrawer from './session/TerminalDrawer.vue';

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
    last_activity_at: '2026-12-25T08:00:00Z',
    pid: 4201,
    workspace: '/ws/demo',
    active_root_id: 'root-ag25',
    violation_count: 0,
    created_at: '2026-12-25T07:00:00Z',
    updated_at: '2026-12-25T08:00:00Z',
    events: [],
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

function fromBase64Utf8(b64: string): string {
  const bin = atob(b64);
  const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
  return new TextDecoder().decode(bytes);
}

const origWebSocket = globalThis.WebSocket;
const origResizeObserver = globalThis.ResizeObserver;

const TERMINAL_CSS_VARS: Record<string, string> = {
  '--color-terminal-bg': '#0d1117',
  '--color-terminal-fg': '#e6edf3',
  '--color-terminal-cursor': '#58a6ff',
  '--color-terminal-selection': 'rgb(56 139 253 / 0.35)',
  '--color-terminal-black': '#484f58',
  '--color-terminal-red': '#ff7b72',
  '--color-terminal-green': '#3fb950',
  '--color-terminal-yellow': '#d29922',
  '--color-terminal-blue': '#58a6ff',
  '--color-terminal-magenta': '#bc8cff',
  '--color-terminal-cyan': '#39c5cf',
  '--color-terminal-white': '#b1bac4',
  '--color-terminal-bright-black': '#6e7681',
  '--color-terminal-bright-red': '#ffa198',
  '--color-terminal-bright-green': '#56d364',
  '--color-terminal-bright-yellow': '#e3b341',
  '--color-terminal-bright-blue': '#79c0ff',
  '--color-terminal-bright-magenta': '#d2a8ff',
  '--color-terminal-bright-cyan': '#56d4dd',
  '--color-terminal-bright-white': '#f0f6fc',
};

function clearCustomCssVars() {
  for (const key of Object.keys(TERMINAL_CSS_VARS)) {
    document.documentElement.style.removeProperty(key);
  }
  document.documentElement.style.removeProperty('--color-code-bg');
  document.documentElement.removeAttribute('data-theme');
}

beforeEach(() => {
  terminalInstances.length = 0;
  fitAddonInstances.length = 0;
  wsInstances = [];
  resizeObservers.length = 0;
  vi.stubGlobal('localStorage', makeStorageMock());
  vi.stubGlobal('WebSocket', MockWebSocket);
  vi.stubGlobal('ResizeObserver', MockResizeObserver);
  document.body.innerHTML = '';
  clearCustomCssVars();
});

afterEach(() => {
  clearCustomCssVars();
  resetStoreDependencies();
  vi.unstubAllGlobals();
  globalThis.WebSocket = origWebSocket;
  globalThis.ResizeObserver = origResizeObserver;
  vi.restoreAllMocks();
});

// =============================================================================
// 1. Always-Dark Terminal Palette (tokens + readTerminalTheme + Canvas class)
// =============================================================================

describe('AG-25 Always-Dark Terminal Palette', () => {
  it('readTerminalTheme maps all --color-terminal-* surface & ANSI-16 tokens and stays dark regardless of Light/Dark app theme', () => {
    // Pollute light app --color-code-bg to ensure terminal NEVER reads it!
    document.documentElement.style.setProperty('--color-code-bg', '#ffffff');
    for (const [k, v] of Object.entries(TERMINAL_CSS_VARS)) {
      document.documentElement.style.setProperty(k, v);
    }

    // Light app theme
    document.documentElement.setAttribute('data-theme', 'light');
    const lightAppTheme = readTerminalTheme();
    expect(lightAppTheme.background).toBe('#0d1117');
    expect(lightAppTheme.foreground).toBe('#e6edf3');
    expect(lightAppTheme.cursor).toBe('#58a6ff');
    expect(lightAppTheme.selectionBackground).toBe('rgb(56 139 253 / 0.35)');
    expect(lightAppTheme.black).toBe('#484f58');
    expect(lightAppTheme.red).toBe('#ff7b72');
    expect(lightAppTheme.green).toBe('#3fb950');
    expect(lightAppTheme.yellow).toBe('#d29922');
    expect(lightAppTheme.blue).toBe('#58a6ff');
    expect(lightAppTheme.magenta).toBe('#bc8cff');
    expect(lightAppTheme.cyan).toBe('#39c5cf');
    expect(lightAppTheme.white).toBe('#b1bac4');
    expect(lightAppTheme.brightBlack).toBe('#6e7681');
    expect(lightAppTheme.brightRed).toBe('#ffa198');
    expect(lightAppTheme.brightGreen).toBe('#56d364');
    expect(lightAppTheme.brightYellow).toBe('#e3b341');
    expect(lightAppTheme.brightBlue).toBe('#79c0ff');
    expect(lightAppTheme.brightMagenta).toBe('#d2a8ff');
    expect(lightAppTheme.brightCyan).toBe('#56d4dd');
    expect(lightAppTheme.brightWhite).toBe('#f0f6fc');

    // Dark app theme returns identical dark palette
    document.documentElement.setAttribute('data-theme', 'dark');
    const darkAppTheme = readTerminalTheme();
    expect(darkAppTheme).toEqual(lightAppTheme);
  });

  it('TerminalDrawer canvas uses bg-terminal-bg (never bg-code-bg) under both light and dark app themes', async () => {
    const sessions = [makeSession()];
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: { open: true, sessionId: 'dev-1111aaaa', sessions, theme: 'light' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const canvas = wrapper.find('[data-testid="terminal-canvas"]');
    expect(canvas.exists()).toBe(true);
    const container = canvas.element.parentElement;
    expect(container?.className).toContain('bg-terminal-bg');
    expect(container?.className).not.toContain('bg-code-bg');

    await wrapper.setProps({ theme: 'dark' });
    await flushPromises();
    expect(container?.className).toContain('bg-terminal-bg');
    expect(container?.className).not.toContain('bg-code-bg');

    wrapper.unmount();
  });
});

// =============================================================================
// 2. Extended Split Dock Layout (Bottom / Right + 4-Step Ratio Presets + Compact 2-Row Header)
// =============================================================================

describe('AG-25 Extended Split Dock (Bottom/Right, 4-Step Ratio Presets, Compact 2-Row Header)', () => {
  const sessions = [
    makeSession({ id: 'dev-1111aaaa', mode: 'DEV', pid: 1001 }),
    makeSession({ id: 'test-2222bbbb', mode: 'TEST', pid: 1002 }),
  ];

  it('switches AppShell axis (flex-col vs flex-row, main min-w-0) and TerminalDrawer border/ratio classes across all 4 presets in bottom and right dock modes', async () => {
    const Host = {
      components: { AppShell, TerminalDrawer },
      props: ['dock'],
      emits: ['updateDock'],
      template: `
        <AppShell :overview="overview" connection-state="connected" notification-permission="default" :terminal-dock="dock">
          <template #sidebar><div>SIDEBAR</div></template>
          <div>MAIN</div>
          <template #terminal>
            <TerminalDrawer
              :open="true"
              session-id="dev-1111aaaa"
              :sessions="sessions"
              :dock-position="dock"
              @change-dock-position="$emit('updateDock', $event)"
            />
          </template>
        </AppShell>
      `,
      data() {
        return { overview: makeOverview(), sessions };
      },
    };

    const wrapper = mount(Host, {
      attachTo: document.body,
      props: { dock: 'bottom' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const mainEl = wrapper.find('main');
    const flexWrapper = mainEl.element.parentElement!;
    const drawer = () => wrapper.find('[role="region"][aria-label*="터미널"]');

    // main MUST have min-w-0 for safe horizontal flex shrinking in right-dock mode
    expect(mainEl.classes()).toContain('min-w-0');
    expect(flexWrapper.className).toContain('flex-col');
    expect(flexWrapper.className).not.toContain('flex-row');

    // Bottom dock: default medium = h-1/2 + border-t
    expect(drawer().classes()).toContain('shrink-0');
    expect(drawer().classes()).toContain('h-1/2');
    expect(drawer().html()).toMatch(/border-t/);
    expect(drawer().classes().some((c) => c.startsWith('border-l'))).toBe(false);

    // Bottom small / large / full
    const clickPreset = async (label: string) => {
      const btn = drawer().findAll('button').find((b) => b.text().trim() === label);
      expect(btn, `Missing size preset button "${label}"`).toBeDefined();
      await btn!.trigger('click');
      await flushPromises();
    };

    await clickPreset('작게');
    expect(drawer().classes()).toContain('h-1/3');
    expect(localStorage.getItem('guard-web-terminal-height')).toBe('small');

    await clickPreset('크게');
    expect(drawer().classes()).toContain('h-2/3');
    expect(localStorage.getItem('guard-web-terminal-height')).toBe('large');

    await clickPreset('전체');
    expect(drawer().classes()).toContain('fixed');
    expect(drawer().classes()).toContain('inset-0');
    expect(drawer().classes()).toContain('z-40');
    expect(drawer().classes()).toContain('h-full');
    expect(drawer().classes()).not.toContain('h-2/3');

    await clickPreset('보통');
    expect(drawer().classes()).toContain('h-1/2');
    expect(drawer().classes()).not.toContain('fixed');

    // Click '우측' dock button -> emits changeDockPosition('right')
    const rightBtn = drawer().findAll('button').find((b) => b.text().trim() === '우측');
    expect(rightBtn).toBeDefined();
    await rightBtn!.trigger('click');
    expect(wrapper.emitted('updateDock')).toEqual([['right']]);

    // Switch host prop to 'right' -> AppShell switches to flex-row and drawer uses border-l + w-2/5, w-1/2, w-3/5
    await wrapper.setProps({ dock: 'right' });
    await flushPromises();
    expect(flexWrapper.className).toContain('flex-row');
    expect(flexWrapper.className).not.toContain('flex-col');

    // Right medium = w-1/2 + border-l (NO border-t, NO h-1/2)
    expect(drawer().classes()).toContain('shrink-0');
    expect(drawer().classes()).toContain('w-1/2');
    expect(drawer().classes()).not.toContain('h-1/2');
    expect(drawer().classes().some((c) => c.startsWith('border-l'))).toBe(true);
    expect(drawer().classes().some((c) => c.startsWith('border-t'))).toBe(false);

    await clickPreset('작게');
    expect(drawer().classes()).toContain('w-2/5');
    expect(drawer().classes()).not.toContain('h-1/3');

    await clickPreset('크게');
    expect(drawer().classes()).toContain('w-3/5');
    expect(drawer().classes()).not.toContain('h-2/3');

    await clickPreset('전체');
    expect(drawer().classes()).toContain('fixed');
    expect(drawer().classes()).toContain('inset-0');
    expect(drawer().classes()).toContain('z-40');
    expect(drawer().classes()).toContain('h-full');
    expect(drawer().classes()).not.toContain('w-3/5');

    wrapper.unmount();
  });

  it('ADVERSARIAL: switching dockPosition (bottom <-> right) while 웹 크기 맞춤 is enabled re-fits terminal & sends resize frame, and switching dock in full mode exits fullscreen or stays clean without width/height class conflict', async () => {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: {
        open: true,
        sessionId: 'dev-1111aaaa',
        sessions,
        dockPosition: 'bottom',
      },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 100, rows: 30 });
    await flushPromises();

    // Enable 웹 크기 맞춤
    const fitBtn = wrapper.findAll('button').find((b) => b.text().includes('웹 크기 맞춤'));
    await fitBtn!.trigger('click');
    await flushPromises();

    const fitAddon = fitAddonInstances[fitAddonInstances.length - 1]!;
    const callsBeforeDock = fitAddon.fitCalls;
    const resizeBeforeDock = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;

    // Switch dockPosition bottom -> right -> MUST trigger fit() + resize frame!
    await wrapper.setProps({ dockPosition: 'right' });
    await nextTick();
    await flushPromises();

    const resizeAfterDock = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    expect(
      fitAddon.fitCalls,
      'DEFECT: Switching dockPosition (bottom -> right) while 웹 크기 맞춤 is active did NOT call fitAddon.fit()!',
    ).toBeGreaterThan(callsBeforeDock);
    expect(
      resizeAfterDock,
      'DEFECT: Switching dockPosition (bottom -> right) while 웹 크기 맞춤 is active did NOT send resize frame!',
    ).toBeGreaterThan(resizeBeforeDock);

    // Edge case: in 'full' preset, clicking '하단' dock button emits changeDockPosition('bottom') cleanly
    const fullBtn = wrapper.findAll('button').find((b) => b.text().trim() === '전체');
    await fullBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.find('[role="region"]').classes()).toContain('fixed');

    const bottomBtn = wrapper.findAll('button').find((b) => b.text().trim() === '하단');
    await bottomBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('changeDockPosition')).toEqual([['bottom']]);

    // ResizeObserver in right-dock mode: triggers fit+resize when fitToWeb=true, and ignores when fitToWeb=false
    const medBtn = wrapper.findAll('button').find((b) => b.text().trim() === '보통');
    await medBtn!.trigger('click');
    await flushPromises();
    expect(resizeObservers.length).toBeGreaterThanOrEqual(1);
    const activeRO = resizeObservers[resizeObservers.length - 1]!;

    const callsBeforeRO = fitAddon.fitCalls;
    const resizeBeforeRO = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    activeRO.trigger();
    await nextTick();
    await flushPromises();
    expect(fitAddon.fitCalls).toBeGreaterThan(callsBeforeRO);
    expect(ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length).toBeGreaterThan(resizeBeforeRO);

    // Disable fitToWeb -> ResizeObserver MUST NOT trigger fit or send resize
    await fitBtn!.trigger('click');
    await flushPromises();
    const callsOff = fitAddon.fitCalls;
    const resizeOff = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    activeRO.trigger();
    await nextTick();
    await flushPromises();
    expect(fitAddon.fitCalls).toBe(callsOff);
    expect(ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length).toBe(resizeOff);

    wrapper.unmount();
    expect(activeRO.disconnected).toBe(true);
  });

  it('compact 2-row header removes legacy verbose status text, pins close button in Row 1, and shows 1-click [창 맞춤] button ONLY when connected & fitToWeb=false', async () => {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: { open: true, sessionId: 'dev-1111aaaa', sessions, dockPosition: 'right' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    // 1. Legacy verbose text badge MUST be absent
    expect(wrapper.text()).not.toContain('읽기 전용 · 키 입력 잠금');

    // 2. Row 1 (<header>) has pinned close button
    const headerRow = wrapper.find('header');
    expect(headerRow.exists()).toBe(true);
    const closeBtnInRow1 = headerRow.find('button[aria-label*="닫기"]');
    expect(closeBtnInRow1.exists(), 'Close button [✕] must be pinned in Row 1 <header>').toBe(true);

    // 3. Before WS ready (connecting state): Row 1 must NOT show stale cols×rows or [창 맞춤] before dimensions are known
    const ws = wsInstances[0]!;
    const quickFitBeforeReady = headerRow.findAll('button').find((b) => b.text().includes('창 맞춤'));
    expect(
      quickFitBeforeReady,
      'DEFECT: [창 맞춤] button should not be shown before terminal connects and receives host cols×rows',
    ).toBeUndefined();

    // 4. After ready (fitToWeb=false): [창 맞춤] button appears in Row 1 with cols×rows
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 112, rows: 34 });
    await flushPromises();

    expect(headerRow.text()).toContain('112×34');
    const quickFitBtn = headerRow.findAll('button').find((b) => b.text().includes('창 맞춤'));
    expect(quickFitBtn, 'Row 1 must show 1-click [창 맞춤] prompt when fitToWeb=false').toBeDefined();

    // 5. Clicking [창 맞춤] turns on fitToWeb=true, persists localStorage, sends resize, and hides [창 맞춤]!
    await quickFitBtn!.trigger('click');
    await flushPromises();

    expect(localStorage.getItem('guard-web-terminal-fit-to-web')).toBe('true');
    const resizeFrames = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize');
    expect(resizeFrames.length).toBeGreaterThanOrEqual(1);
    const quickFitAfter = headerRow.findAll('button').find((b) => b.text().includes('창 맞춤'));
    expect(quickFitAfter, '[창 맞춤] button must hide once fitToWeb=true').toBeUndefined();

    // 6. 2ND-ORDER AG25-DEF-2: Turn fitToWeb back OFF (so [창 맞춤] reappears), then simulate session exit -> [창 맞춤] MUST hide even though cols/rows > 0!
    const fitToggleBtn = wrapper.findAll('button').find((b) => b.text().includes('웹 크기 맞춤'));
    await fitToggleBtn!.trigger('click');
    await flushPromises();
    expect(headerRow.findAll('button').find((b) => b.text().includes('창 맞춤'))).toBeDefined();

    ws.simulateMessage({ type: 'exit', reason: 'session_closed' });
    await flushPromises();
    expect(
      headerRow.findAll('button').find((b) => b.text().includes('창 맞춤')),
      '[창 맞춤] button must hide after session exits (closed state)',
    ).toBeUndefined();

    // 7. 2ND-ORDER border accent check: right-dock control vs watch mode swaps border-status-info cleanly without border-t
    const region = wrapper.find('[role="region"]');
    expect(region.classes().some((c) => c.startsWith('border-l'))).toBe(true);
    expect(region.classes()).toContain('border-status-info');
    const watchBtn = wrapper.findAll('button').find((b) => b.text().includes('관전'));
    await watchBtn!.trigger('click');
    await flushPromises();
    expect(region.classes().some((c) => c.startsWith('border-l'))).toBe(true);
    expect(region.classes().some((c) => c.startsWith('border-t'))).toBe(false);
    expect(region.classes()).not.toContain('border-status-info');

    wrapper.unmount();
  });
});

// =============================================================================
// 3. Browser-First Friction Removal & Safety Invariants
// =============================================================================

describe('AG-25 Control Mode, Focus Policy, Fit-to-Web Restoration & Cross-Vault Safety', () => {
  const sessions = [
    makeSession({ id: 'dev-1111aaaa', mode: 'DEV', pid: 1001 }),
    makeSession({ id: 'test-2222bbbb', mode: 'TEST', pid: 1002 }),
  ];

  it('defaults to 직접 제어 (without auto-focus), focuses ONLY on canvas click or explicit 직접 제어 click, persists controlMode across reopen & same-vault tab switch, and handles corrupted/throwing localStorage', async () => {
    // Corrupted localStorage falls back cleanly to default 'control'
    localStorage.setItem('guard-web-terminal-control-mode', 'corrupted_mode');

    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: { open: true, sessionId: 'dev-1111aaaa', sessions, vaultId: 'vault-a' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws1 = wsInstances[0]!;
    ws1.simulateOpen();
    ws1.simulateMessage({ type: 'ready', cols: 100, rows: 30 });
    await flushPromises();

    const term1 = terminalInstances[terminalInstances.length - 1]!;

    // 1. FOCUS INVARIANT: Opening drawer MUST NOT auto-focus xterm!
    expect(term1.focused, 'DEFECT: Opening TerminalDrawer auto-focused xterm (risks accidental Esc abort)!').toBe(0);

    // 2. Default controlMode='control': typing & Ctrl+C work immediately, Escape does NOT close drawer
    term1.emitData('ls -la\r');
    await flushPromises();
    expect(ws1.sent).toHaveLength(1);
    expect(fromBase64Utf8(JSON.parse(ws1.sent[0]!).data)).toBe('ls -la\r');

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    expect(wrapper.emitted('close')).toBeUndefined();

    // 3. Clicking canvas focuses xterm
    const canvas = wrapper.find('[data-testid="terminal-canvas"]');
    await canvas.trigger('click');
    await flushPromises();
    expect(term1.focused, 'Clicking terminal canvas must focus xterm').toBe(1);

    // 4. Same-Vault session tab switch preserves controlMode='control' WITHOUT auto-focusing!
    const focusCountBeforeTab = term1.focused;
    await wrapper.setProps({ sessionId: 'test-2222bbbb' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws2 = wsInstances[1]!;
    ws2.simulateOpen();
    ws2.simulateMessage({ type: 'ready', cols: 100, rows: 30 });
    await flushPromises();

    const termAfterTab = terminalInstances[terminalInstances.length - 1]!;
    const focusAfterTab = termAfterTab === term1 ? termAfterTab.focused - focusCountBeforeTab : termAfterTab.focused;
    expect(focusAfterTab, 'DEFECT: Switching session tab auto-focused xterm!').toBe(0);

    // Same-Vault tab switch preserves control mode -> input works!
    termAfterTab.emitData('pwd\r');
    await flushPromises();
    expect(ws2.sent).toHaveLength(1);

    // 5. Switch to 관전 모드 -> persists 'watch' in localStorage, blocks input & Ctrl+C, enables Escape close, does NOT focus!
    const focusBeforeWatch = termAfterTab.focused;
    const watchBtn = wrapper.findAll('button').find((b) => b.text().includes('관전'));
    expect(watchBtn).toBeDefined();
    await watchBtn!.trigger('click');
    await flushPromises();

    expect(localStorage.getItem('guard-web-terminal-control-mode')).toBe('watch');
    expect(termAfterTab.focused).toBe(focusBeforeWatch);

    termAfterTab.emitData('blocked-input\r');
    await flushPromises();
    expect(ws2.sent).toHaveLength(1); // unchanged!

    const ctrlCBtn = wrapper.findAll('button').find((b) => b.text().includes('Ctrl+C'));
    await ctrlCBtn!.trigger('click');
    await flushPromises();
    expect(ws2.sent).toHaveLength(1); // unchanged!

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    expect(wrapper.emitted('close')).toHaveLength(1);

    // 6. Close & Re-open drawer on same Vault -> remembers persisted 'watch' preference!
    await wrapper.setProps({ open: false });
    await flushPromises();
    await wrapper.setProps({ open: true });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws3 = wsInstances[2]!;
    ws3.simulateOpen();
    ws3.simulateMessage({ type: 'ready', cols: 100, rows: 30 });
    await flushPromises();

    const term3 = terminalInstances[terminalInstances.length - 1]!;
    expect(term3.focused).toBe(0);
    term3.emitData('still-watch-mode\r');
    await flushPromises();
    expect(ws3.sent, 'Persisted watch preference must survive close & reopen').toHaveLength(0);

    // 7. Clicking '직접 제어' button explicitly switches to control, persists 'control', AND focuses xterm!
    const controlBtn = wrapper.findAll('button').find((b) => b.text().includes('직접 제어'));
    expect(controlBtn).toBeDefined();
    await controlBtn!.trigger('click');
    await flushPromises();

    expect(localStorage.getItem('guard-web-terminal-control-mode')).toBe('control');
    expect(term3.focused, 'Explicit click on 직접 제어 button must focus xterm').toBeGreaterThanOrEqual(1);

    wrapper.unmount();
  });

  it('ADVERSARIAL SECURITY: vaultId change forces in-memory controlMode to 관전 모드 WITHOUT overwriting localStorage preference — BOTH while open AND across close+reopen!', async () => {
    localStorage.setItem('guard-web-terminal-control-mode', 'control');

    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: { open: true, sessionId: 'dev-1111aaaa', sessions, vaultId: 'vault-a' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    wsInstances[0]!.simulateOpen();
    wsInstances[0]!.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Case A: vaultId changes while open=true -> MUST force memory controlMode='watch' AND preserve localStorage='control'
    await wrapper.setProps({ vaultId: 'vault-b' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const wsB = wsInstances[1]!;
    wsB.simulateOpen();
    wsB.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const termB = terminalInstances[terminalInstances.length - 1]!;
    termB.emitData('cross-vault-blocked\r');
    await flushPromises();
    expect(wsB.sent, 'Cross-vault switch while open MUST lock input to 관전 모드').toHaveLength(0);
    expect(
      localStorage.getItem('guard-web-terminal-control-mode'),
      'Cross-vault safety reset must only reset in-memory state, not overwrite user localStorage preference',
    ).toBe('control');

    // Re-enable control on vault-b
    const controlBtn = wrapper.findAll('button').find((b) => b.text().includes('직접 제어'));
    await controlBtn!.trigger('click');
    await flushPromises();

    // Case B: App.vue real flow — drawer closes AND vaultId switches (vault-b -> vault-c), THEN user opens drawer on vault-c!
    await wrapper.setProps({ open: false, vaultId: 'vault-c', sessionId: null });
    await flushPromises();

    await wrapper.setProps({ open: true, vaultId: 'vault-c', sessionId: 'test-2222bbbb' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const wsC = wsInstances[wsInstances.length - 1]!;
    wsC.simulateOpen();
    wsC.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const termC = terminalInstances[terminalInstances.length - 1]!;
    termC.emitData('vault-c-first-open-after-switch\r');
    await flushPromises();
    expect(
      wsC.sent,
      'DEFECT (Cross-Vault Close+Reopen): Opening terminal in newly switched Vault C after closing Vault B MUST start in safe 관전 모드!',
    ).toHaveLength(0);

    wrapper.unmount();
  });

  it('ADVERSARIAL: fitToWeb persists in localStorage, preserves true hostCols/hostRows across server size echo while fitToWeb=true, and restores (hostCols×hostRows) on true->false WITHOUT sending extra resize frame', async () => {
    // 1. Pre-persisted fitToWeb='true' in localStorage!
    localStorage.setItem('guard-web-terminal-fit-to-web', 'true');

    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: { open: true, sessionId: 'dev-1111aaaa', sessions, vaultId: 'v1' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws = wsInstances[0]!;
    ws.simulateOpen();
    // Server sends initial host dimensions 96×28
    ws.simulateMessage({ type: 'ready', cols: 96, rows: 28 });
    await flushPromises();

    // Because persisted fitToWeb=true, drawer MUST auto-fit and send resize frame right after ready!
    const initialResizes = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize');
    expect(initialResizes.length, 'Persisted fitToWeb=true must auto-fit & send resize on ready').toBeGreaterThanOrEqual(1);
    const fittedCols = initialResizes[0]!.cols as number;
    const fittedRows = initialResizes[0]!.rows as number;

    // Server echoes back the web-fitted size as a { type: 'size' } frame while fitToWeb=true!
    ws.simulateMessage({ type: 'size', cols: fittedCols, rows: fittedRows });
    await flushPromises();

    // Now user toggles fitToWeb OFF (true -> false)
    const resizeCountBeforeOff = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    const fitBtn = wrapper.findAll('button').find((b) => b.text().includes('웹 크기 맞춤'));
    expect(fitBtn).toBeDefined();
    await fitBtn!.trigger('click');
    await flushPromises();

    expect(localStorage.getItem('guard-web-terminal-fit-to-web')).toBe('false');

    // MUST NOT send any extra resize frame to host when turning fitToWeb OFF!
    const resizeCountAfterOff = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    expect(resizeCountAfterOff, 'Turning fitToWeb OFF must NOT send resize frame to host').toBe(resizeCountBeforeOff);

    // MUST restore local xterm to original host dimensions (96×28), NOT the echoed fitted dimensions!
    const term = terminalInstances[terminalInstances.length - 1]!;
    expect(
      term.resizedCalls[term.resizedCalls.length - 1],
      `DEFECT: Turning fitToWeb OFF restored (${term.cols}×${term.rows}) instead of original host size (96×28) after server size echo!`,
    ).toEqual({ cols: 96, rows: 28 });

    // While fitToWeb=false, a genuine host resize { type: 'size', cols: 115, rows: 32 } updates hostCols/hostRows!
    ws.simulateMessage({ type: 'size', cols: 115, rows: 32 });
    await flushPromises();
    expect(term.resizedCalls[term.resizedCalls.length - 1]).toEqual({ cols: 115, rows: 32 });

    // Turn fitToWeb ON -> server echoes fitted size -> turn OFF -> restores NEW host size (115×32)!
    await fitBtn!.trigger('click');
    await flushPromises();
    const latestResize = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').pop()!;
    ws.simulateMessage({ type: 'size', cols: latestResize.cols, rows: latestResize.rows });
    await flushPromises();

    await fitBtn!.trigger('click');
    await flushPromises();
    expect(term.resizedCalls[term.resizedCalls.length - 1]).toEqual({ cols: 115, rows: 32 });

    // Switch to session 2 while fitToWeb=true -> ready(140×45) -> echo fitted size -> turn OFF -> restores Session 2's (140×45), NOT Session 1's (115×32)!
    await fitBtn!.trigger('click');
    await flushPromises();
    await wrapper.setProps({ sessionId: 'test-2222bbbb' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws2 = wsInstances[1]!;
    ws2.simulateOpen();
    ws2.simulateMessage({ type: 'ready', cols: 140, rows: 45 });
    await flushPromises();
    const s2Resize = ws2.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').pop()!;
    ws2.simulateMessage({ type: 'size', cols: s2Resize.cols, rows: s2Resize.rows });
    await flushPromises();

    await fitBtn!.trigger('click');
    await flushPromises();
    const term2 = terminalInstances[terminalInstances.length - 1]!;
    expect(
      term2.resizedCalls[term2.resizedCalls.length - 1],
      'Turning fitToWeb OFF on Session 2 must restore Session 2 host size (140×45)',
    ).toEqual({ cols: 140, rows: 45 });

    wrapper.unmount();
  });

  it('ADVERSARIAL: throwing localStorage does not crash any AG-25 control/fit/preset/dock toggle and reconnect does not auto-focus', async () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new DOMException('Blocked', 'SecurityError');
      },
      setItem: () => {
        throw new DOMException('QuotaExceeded', 'SecurityError');
      },
      removeItem: () => {},
      clear: () => {},
      key: () => null,
      length: 0,
    });

    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      props: { open: true, sessionId: 'dev-1111aaaa', sessions, vaultId: 'v1', dockPosition: 'bottom' },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws1 = wsInstances[0]!;
    ws1.simulateOpen();
    ws1.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const watchBtn = wrapper.findAll('button').find((b) => b.text().includes('관전'));
    const fitBtn = wrapper.findAll('button').find((b) => b.text().includes('웹 크기 맞춤'));
    const largeBtn = wrapper.findAll('button').find((b) => b.text().trim() === '크게');
    const reconnectBtn = wrapper.findAll('button').find((b) => b.text().includes('재연결'));

    await watchBtn!.trigger('click');
    await fitBtn!.trigger('click');
    await largeBtn!.trigger('click');
    await flushPromises();

    expect(wrapper.find('[role="region"]').classes()).toContain('h-2/3');

    // Reconnect preserves watch mode & does NOT auto-focus xterm
    await reconnectBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    const ws2 = wsInstances[1]!;
    ws2.simulateOpen();
    ws2.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const term = terminalInstances[terminalInstances.length - 1]!;
    expect(term.focused, 'Reconnect must NOT auto-focus xterm').toBe(0);
    term.emitData('blocked-after-reconnect\r');
    await flushPromises();
    expect(ws2.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input')).toHaveLength(0);

    wrapper.unmount();
  });
});

// =============================================================================
// 4. App.vue Integration — Sidebar Re-Click Toggle vs Non-Toggle Entry Points & Dock Persistence
// =============================================================================

describe('AG-25 App.vue Integration (Sidebar Re-Click Toggle, Dock Persistence, Corrupted Storage)', () => {
  function setupAppFixtures() {
    const holder: { handlers: EventStreamHandlers | null } = { handlers: null };
    const events: EventStreamClient = {
      connect: vi.fn((h) => {
        holder.handlers = h;
        return vi.fn();
      }),
    };

    const devSess = makeSession({ id: 'dev-app-01', mode: 'DEV', pid: 7001, created_at: '2026-12-25T07:00:00Z' });
    const testSess = makeSession({ id: 'test-app-02', mode: 'TEST', pid: 7002, created_at: '2026-12-25T07:05:00Z' });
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
        active_sessions: 1,
        blocked_sessions: 0,
        pending_approval_count: 0,
      },
    ];

    const threadSummary: ThreadSummary = {
      root_id: 'root-ag25',
      subject: 'AG-25 Primary Terminal Thread',
      thread_status: 'open',
      latest_message_id: 'm1',
      latest_type: 'task',
      latest_status: 'sent',
      latest_from: { mode: 'plan' },
      latest_to: { mode: 'dev', session_id: 'dev-app-01' },
      has_pending_approval: false,
      has_waiting_response: false,
      message_count: 1,
      updated_at: '2026-12-25T08:00:00Z',
    };

    const msg: Message = {
      id: 'm1',
      root_id: 'root-ag25',
      board_path: '.guard/board/root-ag25.md',
      type: 'task',
      from: { mode: 'plan' },
      to: { mode: 'dev', session_id: 'dev-app-01' },
      summary: 'AG-25 구현',
      status: 'sent',
      created_at: '2026-12-25T08:00:00Z',
      updated_at: '2026-12-25T08:00:00Z',
    };

    const threadDetail: ThreadDetailResponse = {
      root_id: 'root-ag25',
      subject: 'AG-25 Primary Terminal Thread',
      thread_status: 'open',
      board_path: '.guard/board/root-ag25.md',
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
      getSessionOutput: vi.fn(),
      sendSessionPrompt: vi.fn(),
      readFile: vi.fn(),
      listVaults: vi.fn().mockResolvedValue({ default_vault_id: 'vault-a', vaults }),
      getVault: vi.fn(),
      registerVault: vi.fn(),
      updateVault: vi.fn(),
      unregisterVault: vi.fn(),
    };

    return { api, events, holder };
  }

  it('sidebar re-click on active session toggles terminal CLOSED, different session switches tab, and StageInspector/SessionListPane/SessionDetailPane [터미널] keeps drawer OPEN on same session', async () => {
    const { api, events } = setupAppFixtures();
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    const sidebarTermBtns = () =>
      wrapper
        .find('aside')
        .findAll('button')
        .filter((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    const drawer = () => wrapper.find('[role="region"][aria-label*="터미널"]');

    // 1. Click DEV sidebar icon -> opens drawer
    await sidebarTermBtns()[0]!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    expect(drawer().exists()).toBe(true);
    expect(sidebarTermBtns()[0]!.attributes('aria-pressed')).toBe('true');
    expect(wsInstances).toHaveLength(1);

    // 2. Click TEST sidebar icon -> switches session (stays OPEN)
    await sidebarTermBtns()[1]!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    expect(drawer().exists()).toBe(true);
    expect(sidebarTermBtns()[1]!.attributes('aria-pressed')).toBe('true');
    expect(wsInstances).toHaveLength(2);
    expect(wsInstances[1]!.url).toContain('/api/sessions/test-app-02/terminal');

    // 3. Re-click TEST sidebar icon (currently open session) -> TOGGLES CLOSED & closes WS!
    await sidebarTermBtns()[1]!.trigger('click');
    await flushPromises();
    expect(drawer().exists(), 'Sidebar re-click on currently open session MUST close terminal').toBe(false);
    expect(sidebarTermBtns()[1]!.attributes('aria-pressed')).toBe('false');
    expect(wsInstances[1]!.closeCalls).toBeGreaterThanOrEqual(1);

    // 4. Open DEV from StageInspector -> clicking StageInspector [터미널] AGAIN keeps drawer OPEN (does NOT toggle close!)
    const threadBtn = wrapper.find('main').findAll('button').find((b) => b.text().includes('AG-25 Primary Terminal Thread'));
    await threadBtn!.trigger('click');
    await flushPromises();

    const stageTermBtn = () => wrapper.find('main').findAll('button').find((b) => b.text().trim() === '터미널');
    await stageTermBtn()!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();
    expect(drawer().exists()).toBe(true);

    await stageTermBtn()!.trigger('click');
    await flushPromises();
    expect(drawer().exists(), 'StageInspector [터미널] re-click on same session MUST keep drawer open').toBe(true);

    // 5. SessionListPane [터미널] on already-open DEV keeps drawer OPEN
    const allSessionsBtn = wrapper.find('aside').findAll('button').find((b) => b.text().includes('전체 세션'));
    await allSessionsBtn!.trigger('click');
    await flushPromises();

    const devCard = wrapper.find('main').findAll('[role="button"]').find((c) => c.text().includes('dev-app-'));
    const listDevTermBtn = devCard!.findAll('button').find((b) => b.text().trim() === '터미널');
    await listDevTermBtn!.trigger('click');
    await flushPromises();
    expect(drawer().exists(), 'SessionListPane [터미널] re-click on same session MUST keep drawer open').toBe(true);

    // 6. SessionDetailPane [터미널] on already-open DEV keeps drawer OPEN
    await devCard!.trigger('click');
    await flushPromises();
    const detailTermBtn = wrapper.find('main').findAll('button').find((b) => b.text().trim() === '터미널');
    await detailTermBtn!.trigger('click');
    await flushPromises();
    expect(drawer().exists(), 'SessionDetailPane [터미널] re-click on same session MUST keep drawer open').toBe(true);

    wrapper.unmount();
  });

  it('persists terminalDock (right) in localStorage across App remount and survives corrupted dock value', async () => {
    const { api, events } = setupAppFixtures();
    setStoreDependencies({ api, events });

    // 1. Corrupted localStorage dock value falls back cleanly to 'bottom' (flex-col)
    localStorage.setItem('guard-web-terminal-dock', 'invalid_side');
    const w1 = mount(App, { attachTo: document.body, global: { plugins: [createPinia()] } });
    await flushPromises();

    const openBtn1 = w1
      .find('aside')
      .findAll('button')
      .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    await openBtn1!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(w1.find('main').element.parentElement!.className).toContain('flex-col');

    // Switch to '우측' -> updates AppShell to flex-row and persists localStorage
    const rightBtn = w1.find('[role="region"][aria-label*="터미널"]').findAll('button').find((b) => b.text().trim() === '우측');
    await rightBtn!.trigger('click');
    await flushPromises();
    expect(localStorage.getItem('guard-web-terminal-dock')).toBe('right');
    expect(w1.find('main').element.parentElement!.className).toContain('flex-row');
    w1.unmount();

    // 2. Remount App -> restores persisted 'right' dock position immediately!
    const w2 = mount(App, { attachTo: document.body, global: { plugins: [createPinia()] } });
    await flushPromises();
    const openBtn2 = w2
      .find('aside')
      .findAll('button')
      .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    await openBtn2!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(w2.find('main').element.parentElement!.className).toContain('flex-row');
    expect(w2.find('[role="region"][aria-label*="터미널"]').classes()).toContain('w-1/2');
    w2.unmount();
  });

  it('ADVERSARIAL E2E SECURITY: in App.vue, switching from Vault A (open control terminal) to Vault B and opening a Vault B terminal MUST start in safe 관전 모드 without overwriting localStorage', async () => {
    const { api, events } = setupAppFixtures();
    setStoreDependencies({ api, events });
    localStorage.setItem('guard-web-terminal-control-mode', 'control');

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    // 1. Open terminal in Vault A (starts in control mode)
    const findSidebarTermBtn = () =>
      wrapper
        .find('aside')
        .findAll('button')
        .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    await findSidebarTermBtn()!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    wsInstances[0]!.simulateOpen();
    wsInstances[0]!.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // 2. Switch to Vault B via header VaultSwitcher
    const vaultTrigger = wrapper.find('header').findAll('button').find((b) => b.text().includes('Vault A'));
    await vaultTrigger!.trigger('click');
    await flushPromises();
    const vaultBBtn = wrapper.findAll('button').find((b) => b.text().includes('Vault B'));
    await vaultBBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    // Vault A terminal closed
    expect(wrapper.find('[role="region"][aria-label*="터미널"]').exists()).toBe(false);

    // 3. Open terminal in Vault B -> MUST start in safe 관전 모드 (blocks typing & Ctrl+C)!
    await findSidebarTermBtn()!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    const wsB = wsInstances[wsInstances.length - 1]!;
    expect(wsB.url).toContain('vault=vault-b');
    wsB.simulateOpen();
    wsB.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const termB = terminalInstances[terminalInstances.length - 1]!;
    termB.emitData('accidental-vault-b-cmd\r');
    await flushPromises();
    expect(
      wsB.sent,
      'DEFECT (App.vue E2E Cross-Vault): Opening terminal after switching to Vault B leaked 직접 제어 instead of starting in safe 관전 모드!',
    ).toHaveLength(0);
    expect(localStorage.getItem('guard-web-terminal-control-mode')).toBe('control');

    wrapper.unmount();
  });

  it('ADVERSARIAL 2ND-ORDER E2E: switching Vault BEFORE ever opening a terminal in Vault A still forces safe 관전 모드 on first open in Vault B', async () => {
    const { api, events } = setupAppFixtures();
    setStoreDependencies({ api, events });
    localStorage.setItem('guard-web-terminal-control-mode', 'control');

    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    // Never opened terminal in Vault A -> switch directly to Vault B
    const vaultTrigger = wrapper.find('header').findAll('button').find((b) => b.text().includes('Vault A'));
    await vaultTrigger!.trigger('click');
    await flushPromises();
    const vaultBBtn = wrapper.findAll('button').find((b) => b.text().includes('Vault B'));
    await vaultBBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    // Now open terminal for the first time in Vault B -> MUST start in safe 관전 모드!
    const sidebarTermBtn = wrapper
      .find('aside')
      .findAll('button')
      .find((b) => /터미널 열기/.test(b.attributes('aria-label') ?? '') || /터미널 열기/.test(b.attributes('title') ?? ''));
    expect(sidebarTermBtn).toBeDefined();
    await sidebarTermBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    const wsB = wsInstances[wsInstances.length - 1]!;
    expect(wsB.url).toContain('vault=vault-b');
    wsB.simulateOpen();
    wsB.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const termB = terminalInstances[terminalInstances.length - 1]!;
    termB.emitData('first-open-vault-b-cmd\r');
    await flushPromises();
    expect(
      wsB.sent,
      'DEFECT: Switching Vault while drawer was closed leaked 직접 제어 on first open in Vault B!',
    ).toHaveLength(0);

    wrapper.unmount();
  });
});
