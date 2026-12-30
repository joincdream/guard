import { flushPromises, mount } from '@vue/test-utils';
import { createPinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  OverviewResponse,
  PipelineStageNode,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { buildTerminalWebSocketUrl, readTerminalTheme } from '../utils/terminalClient';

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
  cleared: number;
  resetCount: number;
  focused: number;
  dataListeners: Array<(data: string) => void>;
  loadAddon: ReturnType<typeof vi.fn>;
  open: ReturnType<typeof vi.fn>;
  write: ReturnType<typeof vi.fn>;
  resize: ReturnType<typeof vi.fn>;
  clear: ReturnType<typeof vi.fn>;
  reset: ReturnType<typeof vi.fn>;
  focus: ReturnType<typeof vi.fn>;
  dispose: ReturnType<typeof vi.fn>;
  onData: ReturnType<typeof vi.fn>;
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
    openedEl: HTMLElement | null = null;
    written: (string | Uint8Array)[] = [];
    resizedCalls: Array<{ cols: number; rows: number }> = [];
    disposed = false;
    cleared = 0;
    resetCount = 0;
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
    write = vi.fn((chunk: string | Uint8Array) => {
      this.written.push(chunk);
    });
    resize = vi.fn((cols: number, rows: number) => {
      this.cols = cols;
      this.rows = rows;
      this.resizedCalls.push({ cols, rows });
    });
    clear = vi.fn(() => {
      this.cleared += 1;
    });
    reset = vi.fn(() => {
      this.resetCount += 1;
    });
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
        latest.cols = 132;
        latest.rows = 36;
      }
    });
    proposeDimensions = vi.fn(() => ({ cols: 132, rows: 36 }));
    dispose = vi.fn(() => {
      this.disposed = true;
    });
  }
  return { FitAddon: MockFitAddon };
});

// =============================================================================
// Mock WebSocket, ResizeObserver, MutationObserver spy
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

  // Test helpers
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

  simulateError() {
    const ev = { type: 'error' } as Event;
    this.onerror?.(ev);
    for (const fn of this.listeners.get('error') ?? []) fn(ev);
  }
}

let wsInstances: MockWebSocket[] = [];
let resizeObserverDisconnects = 0;

class MockResizeObserver {
  private cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) {
    this.cb = cb;
  }
  observe() {}
  unobserve() {}
  disconnect() {
    resizeObserverDisconnects += 1;
  }
  trigger() {
    this.cb([], this as unknown as ResizeObserver);
  }
}

// Import components AFTER vi.mock declarations
import App from '../App.vue';
import SidebarPane from './layout/SidebarPane.vue';
import SessionDetailPane from './session/SessionDetailPane.vue';
import TerminalDrawer from './session/TerminalDrawer.vue';
import StageInspector from './thread/StageInspector.vue';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';

function toBase64Utf8(str: string): string {
  const bytes = new TextEncoder().encode(str);
  let bin = '';
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin);
}

function fromBase64Utf8(b64: string): string {
  const bin = atob(b64);
  const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
  return new TextDecoder().decode(bytes);
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-aaaa1111',
    mode: 'DEV',
    state: 'ACTIVE',
    activity_state: 'working',
    pid: 12345,
    workspace: '/ws/demo',
    violation_count: 0,
    created_at: '2026-12-24T01:00:00Z',
    updated_at: '2026-12-24T02:00:00Z',
    events: [],
    ...overrides,
  };
}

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

const origWebSocket = globalThis.WebSocket;
const origResizeObserver = globalThis.ResizeObserver;

beforeEach(() => {
  terminalInstances.length = 0;
  fitAddonInstances.length = 0;
  wsInstances = [];
  resizeObserverDisconnects = 0;
  vi.stubGlobal('localStorage', makeStorageMock());
  vi.stubGlobal('WebSocket', MockWebSocket);
  vi.stubGlobal('ResizeObserver', MockResizeObserver);
  document.documentElement.removeAttribute('data-theme');
});

afterEach(() => {
  resetStoreDependencies();
  vi.unstubAllGlobals();
  globalThis.WebSocket = origWebSocket;
  globalThis.ResizeObserver = origResizeObserver;
  vi.restoreAllMocks();
});

// =============================================================================
// 1. terminalClient.ts Pure Utilities
// =============================================================================

describe('AG-23 terminalClient.ts utilities', () => {
  it('buildTerminalWebSocketUrl builds ws/wss URLs, encodes sessionId, and attaches ?vault when provided', () => {
    const urlNoVault = buildTerminalWebSocketUrl('sess-01');
    expect(urlNoVault).toMatch(/^wss?:\/\/.+\/api\/sessions\/sess-01\/terminal$/);
    expect(urlNoVault).not.toContain('vault=');

    const urlWithVault = buildTerminalWebSocketUrl('sess-01', 'vault-abc123');
    expect(urlWithVault).toMatch(/^wss?:\/\/.+\/api\/sessions\/sess-01\/terminal\?vault=vault-abc123$/);

    // Special chars must be encoded
    const urlEncoded = buildTerminalWebSocketUrl('s/1?x=2', 'v&1=2');
    expect(urlEncoded).toContain(encodeURIComponent('s/1?x=2'));
    expect(urlEncoded).toContain(`vault=${encodeURIComponent('v&1=2')}`);
  });

  it('readTerminalTheme returns a valid ITheme object without throwing in jsdom', () => {
    const theme = readTerminalTheme();
    expect(theme).toBeDefined();
    expect(typeof theme).toBe('object');
  });
});

// =============================================================================
// 2. TerminalDrawer.vue — Safety Defaults, I/O, Resize, Presets, Escape, Errors, Cleanup
// =============================================================================

describe('AG-23 TerminalDrawer.vue — Core UX & Adversarial Edge Cases', () => {
  const sessions = [
    makeSession({ id: 'dev-1111', mode: 'DEV', pid: 1001 }),
    makeSession({ id: 'test-2222', mode: 'TEST', pid: 1002 }),
    makeSession({ id: 'plan-3333', mode: 'PLAN', pid: 1003 }),
  ];

  async function mountOpenDrawer(extraProps: Record<string, unknown> = {}) {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      global: { stubs: { teleport: true } },
      props: {
        open: true,
        sessionId: 'dev-1111',
        sessions,
        vaultId: 'v-main',
        theme: 'light',
        ...extraProps,
      },
    });
    await flushPromises();
    await nextTick();
    await flushPromises();
    return wrapper;
  }

  it('opens WS with ?vault=, defaults to 직접 제어 & 호스트 크기 유지 (no auto-resize sent), and blocks input/Ctrl+C in 관전 모드', async () => {
    const wrapper = await mountOpenDrawer();
    expect(wsInstances).toHaveLength(1);
    expect(wsInstances[0]!.url).toContain('/api/sessions/dev-1111/terminal?vault=v-main');

    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 120, rows: 34 });
    await flushPromises();

    // Status shows connected and host dimensions 120×34
    expect(wrapper.text()).toContain('120×34');
    // Terminal resized to host dimensions, and NO resize frame was sent back to server
    const term = terminalInstances[terminalInstances.length - 1]!;
    expect(term.resizedCalls).toContainEqual({ cols: 120, rows: 34 });
    expect(ws.sent).toHaveLength(0);

    // Output frame with Korean UTF-8 & ANSI writes to xterm
    const sampleOut = '\x1b[32m안녕하세요 AG-23\x1b[0m\r\n';
    ws.simulateMessage({ type: 'output', data: toBase64Utf8(sampleOut) });
    await flushPromises();
    expect(term.written.length).toBeGreaterThan(0);
    const writtenCombined = term.written
      .map((c) => (typeof c === 'string' ? c : new TextDecoder().decode(c)))
      .join('');
    expect(writtenCombined).toContain('안녕하세요 AG-23');

    // Switch to 관전 모드 via single control toggle -> keyboard input & Ctrl+C MUST be blocked!
    const controlToggle = wrapper.find('[data-testid="terminal-control-toggle"]');
    expect(controlToggle.exists()).toBe(true);
    expect(controlToggle.text()).toContain('제어');
    await controlToggle.trigger('click');
    await flushPromises();
    expect(controlToggle.text()).toContain('관전');

    const sentBeforeWatch = ws.sent.length;
    term.emitData('rm -rf /\r');
    await flushPromises();
    expect(ws.sent).toHaveLength(sentBeforeWatch);

    const ctrlCBtn = wrapper.findAll('button').find((b) => b.text().includes('Ctrl+C'));
    expect(ctrlCBtn).toBeDefined();
    await ctrlCBtn!.trigger('click');
    await flushPromises();
    expect(ws.sent).toHaveLength(sentBeforeWatch);

    wrapper.unmount();
  });

  it('toggles 관전 모드 / 직접 제어 to forward UTF-8 input & Ctrl+C, and respects Escape key branching', async () => {
    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 100, rows: 30 });
    await flushPromises();
    const term = terminalInstances[terminalInstances.length - 1]!;

    // 1. Switch to 관전 모드 -> Escape MUST emit close
    const controlToggle = wrapper.find('[data-testid="terminal-control-toggle"]');
    expect(controlToggle.exists()).toBe(true);
    await controlToggle.trigger('click');
    await flushPromises();
    expect(controlToggle.text()).toContain('관전');

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    expect(wrapper.emitted('close')).toHaveLength(1);

    // 2. Switch back to 직접 제어
    await controlToggle.trigger('click');
    await flushPromises();
    expect(controlToggle.text()).toContain('제어');

    // 3. In 직접 제어, Escape MUST NOT emit close!
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    expect(wrapper.emitted('close')).toHaveLength(1); // still 1 (unchanged!)

    // 4. Keyboard input (including Korean UTF-8) IS forwarded as base64 input frame
    const baseInputCount = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input').length;
    term.emitData('한글입력\r');
    await flushPromises();
    const inputFrames1 = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input');
    expect(inputFrames1).toHaveLength(baseInputCount + 1);
    const sentFrame = inputFrames1[inputFrames1.length - 1]!;
    expect(sentFrame.type).toBe('input');
    expect(fromBase64Utf8(sentFrame.data)).toBe('한글입력\r');

    // 5. Clicking Ctrl+C button sends raw \x03 (base64 "Aw==")
    const ctrlCBtn = wrapper.findAll('button').find((b) => b.text().includes('Ctrl+C'));
    expect(ctrlCBtn).toBeDefined();
    await ctrlCBtn!.trigger('click');
    await flushPromises();
    const inputFrames2 = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input');
    expect(inputFrames2).toHaveLength(baseInputCount + 2);
    const ctrlCFrame = inputFrames2[inputFrames2.length - 1]!;
    expect(ctrlCFrame.type).toBe('input');
    expect(fromBase64Utf8(ctrlCFrame.data)).toBe('\x03');

    // 6. Toggle back to 관전 모드 -> keyboard input blocked again
    await controlToggle.trigger('click');
    await flushPromises();
    term.emitData('should-not-send');
    await flushPromises();
    const inputFrames3 = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input');
    expect(inputFrames3).toHaveLength(baseInputCount + 2); // unchanged!

    wrapper.unmount();
  });

  it('auto-fits in control mode on size-badge click and never sends resize in watch mode (AG-26)', async () => {
    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    const term = terminalInstances[terminalInstances.length - 1]!;
    if (term.openedEl) {
      Object.defineProperty(term.openedEl, 'clientWidth', { configurable: true, value: 900 });
      Object.defineProperty(term.openedEl, 'clientHeight', { configurable: true, value: 400 });
    }
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 90, rows: 28 });
    await flushPromises();

    // Clicking cols×rows badge in control mode re-fits and sends resize
    const sizeBadge = wrapper.find('[data-testid="terminal-size-badge"]');
    expect(sizeBadge.exists()).toBe(true);
    await sizeBadge.trigger('click');
    await flushPromises();

    const resizeFrames = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize');
    expect(resizeFrames.length).toBeGreaterThanOrEqual(1);
    expect(resizeFrames[resizeFrames.length - 1]).toMatchObject({ type: 'resize', cols: 132, rows: 36 });

    // Switch to watch mode -> host size frame updates display without sending resize
    await wrapper.find('[data-testid="terminal-control-toggle"]').trigger('click');
    await flushPromises();
    const countInWatch = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize').length;
    ws.simulateMessage({ type: 'size', cols: 90, rows: 28 });
    await flushPromises();
    expect(term.resizedCalls[term.resizedCalls.length - 1]).toEqual({ cols: 90, rows: 28 });
    expect(ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'resize')).toHaveLength(countInWatch);

    wrapper.unmount();
  });

  it('persists bottom resize percentage in localStorage, toggles non-persistent fullscreen, and survives corrupted value (AG-26)', async () => {
    // Corrupted localStorage value must fall back gracefully to default 50%
    localStorage.setItem('guard-web-terminal-bottom-size', 'invalid_corrupt_value');
    const wrapper = await mountOpenDrawer();
    const handle = wrapper.find('[data-testid="terminal-resize-handle"]');
    expect(handle.exists()).toBe(true);
    expect(handle.attributes('aria-valuenow')).toBe('50');

    // Keyboard resize persists to guard-web-terminal-bottom-size
    await handle.trigger('keydown', { key: 'ArrowUp' });
    await flushPromises();
    expect(handle.attributes('aria-valuenow')).toBe('55');
    expect(localStorage.getItem('guard-web-terminal-bottom-size')).toBe('55');

    // Fullscreen toggle uses fixed inset-0 h-full and is non-persistent across remount
    await wrapper.find('[data-testid="terminal-fullscreen-toggle"]').trigger('click');
    await flushPromises();
    expect(wrapper.html()).toContain('h-full');
    expect(wrapper.find('section').classes()).toContain('fixed');
    wrapper.unmount();

    // Remount restores split dock at persisted 55% (NOT fullscreen)
    const w2 = await mountOpenDrawer();
    expect(w2.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('55');
    w2.unmount();
  });

  it('switches session tabs with Keep-Alive, isolates session outputs, and handles unsupported_launcher & disconnect without clearing screen', async () => {
    const wrapper = await mountOpenDrawer();
    const ws1 = wsInstances[0]!;
    ws1.simulateOpen();
    ws1.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    ws1.simulateMessage({ type: 'output', data: toBase64Utf8('SESSION_1_OUTPUT') });
    await flushPromises();

    // Click TEST session tab -> emits selectSession('test-2222')
    const testTab = wrapper.findAll('button').find((b) => b.text().includes('TEST'));
    expect(testTab).toBeDefined();
    await testTab!.trigger('click');
    expect(wrapper.emitted('selectSession')).toEqual([['test-2222']]);

    // Parent updates sessionId prop -> keeps ws1 alive (AG-26 Keep-Alive) and opens ws2
    await wrapper.setProps({ sessionId: 'test-2222' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(ws1.closeCalls).toBe(0);
    expect(wsInstances).toHaveLength(2);
    const ws2 = wsInstances[1]!;
    expect(ws2.url).toContain('/api/sessions/test-2222/terminal');

    // Message on ws1 MUST NOT leak into ws2's terminal!
    const term2 = terminalInstances[terminalInstances.length - 1]!;
    const countBeforeOther = term2.written.length;
    ws1.simulateMessage({ type: 'output', data: toBase64Utf8('SESSION_1_BG_OUTPUT') });
    await flushPromises();
    const afterOther = term2.written
      .slice(countBeforeOther)
      .map((c) => (typeof c === 'string' ? c : new TextDecoder().decode(c)))
      .join('');
    expect(afterOther).not.toContain('SESSION_1_BG_OUTPUT');

    // Test unsupported_launcher banner
    ws2.simulateOpen();
    ws2.simulateMessage({
      type: 'error',
      code: 'unsupported_launcher',
      message: 'legacy launcher',
    });
    await flushPromises();
    expect(wrapper.text()).toContain('구버전');

    // Reconnect button creates a new WS (ws3)
    const reconnectBtn = wrapper.find('button[aria-label="재연결"]');
    expect(reconnectBtn.exists()).toBe(true);
    await reconnectBtn.trigger('click');
    await flushPromises();
    expect(wsInstances).toHaveLength(3);

    const ws3 = wsInstances[2]!;
    const term3 = terminalInstances[terminalInstances.length - 1]!;
    ws3.simulateOpen();
    ws3.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    ws3.simulateMessage({ type: 'output', data: toBase64Utf8('LAST_SCREEN_MUST_STAY') });
    await flushPromises();
    const clearBeforeExit = term3.cleared;
    const resetBeforeExit = term3.resetCount;

    // Session exit: MUST keep last screen (no clear/reset) and show reconnect UI
    ws3.simulateMessage({ type: 'exit', reason: 'session_closed' });
    await flushPromises();
    expect(term3.cleared).toBe(clearBeforeExit);
    expect(term3.resetCount).toBe(resetBeforeExit);
    expect(wrapper.text()).toContain('종료');

    wrapper.unmount();
  });

  it('disposes xterm, closes WebSocket, and disconnects ResizeObserver on unmount', async () => {
    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const term = terminalInstances[terminalInstances.length - 1]!;
    expect(term.disposed).toBe(false);

    wrapper.unmount();
    await flushPromises();

    expect(ws.closeCalls).toBeGreaterThanOrEqual(1);
    expect(term.disposed).toBe(true);
    expect(resizeObserverDisconnects).toBeGreaterThanOrEqual(1);
  });

  it('closes WebSocket when open flips to false, survives malformed WS frames & throwing localStorage, and reacts to data-theme changes', async () => {
    // 1. Throwing localStorage must not crash mount or preset clicks
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new DOMException('QuotaExceeded', 'SecurityError');
      },
      setItem: () => {
        throw new DOMException('QuotaExceeded', 'SecurityError');
      },
      removeItem: () => {},
      clear: () => {},
      key: () => null,
      length: 0,
    });

    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // 2. Malformed WS frames & invalid base64 must not throw unhandled errors
    expect(() => ws.simulateMessage('{broken json')).not.toThrow();
    expect(() => ws.simulateMessage({ type: 'output', data: '!!!NOT_BASE64!!!' })).not.toThrow();
    expect(() => ws.simulateMessage({ type: 'unknown_future_frame' })).not.toThrow();
    await flushPromises();

    // 3. Keyboard resize with throwing localStorage must still adjust size without throwing
    const handle = wrapper.find('[data-testid="terminal-resize-handle"]');
    expect(handle.exists()).toBe(true);
    await handle.trigger('keydown', { key: 'ArrowDown' });
    await flushPromises();
    expect(handle.attributes('aria-valuenow')).toBe('45');

    // 4. Closing drawer via open=false must close WebSocket (no background leak)
    await wrapper.setProps({ open: false });
    await flushPromises();
    expect(ws.closeCalls).toBeGreaterThanOrEqual(1);

    wrapper.unmount();
  });

  it('preserves multi-byte Korean UTF-8 character split across two output frames without U+FFFD corruption', async () => {
    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const term = terminalInstances[terminalInstances.length - 1]!;
    // '가' in UTF-8 is 3 bytes: 0xEA, 0xB0, 0x80. Split across 2 frames: [0xEA, 0xB0] then [0x80].
    const part1 = btoa(String.fromCharCode(0xea, 0xb0));
    const part2 = btoa(String.fromCharCode(0x80));
    ws.simulateMessage({ type: 'output', data: part1 });
    ws.simulateMessage({ type: 'output', data: part2 });
    await flushPromises();

    // Combine raw bytes if Uint8Array was passed to xterm.write (best practice), or strings if decoded
    const allUint8 = term.written.every((c) => c instanceof Uint8Array);
    let combined: string;
    if (allUint8) {
      const totalLen = term.written.reduce((n, c) => n + (c as Uint8Array).length, 0);
      const merged = new Uint8Array(totalLen);
      let off = 0;
      for (const c of term.written as Uint8Array[]) {
        merged.set(c, off);
        off += c.length;
      }
      combined = new TextDecoder().decode(merged);
    } else {
      combined = term.written
        .map((c) => (typeof c === 'string' ? c : new TextDecoder().decode(c)))
        .join('');
    }
    expect(combined).toBe('가');
    expect(combined).not.toContain('\uFFFD');

    wrapper.unmount();
  });

  it('reacts to live data-theme DOM mutation via MutationObserver and disconnects MutationObserver on unmount', async () => {
    let moDisconnectCalls = 0;
    const OrigMO = globalThis.MutationObserver;
    class SpyMutationObserver extends OrigMO {
      override disconnect() {
        moDisconnectCalls += 1;
        super.disconnect();
      }
    }
    vi.stubGlobal('MutationObserver', SpyMutationObserver);

    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const term = terminalInstances[terminalInstances.length - 1]!;
    document.documentElement.style.setProperty('--color-terminal-bg', '#112233');
    document.documentElement.setAttribute('data-theme', 'dark');
    await flushPromises();
    await nextTick();
    await flushPromises();

    const themeObj = term.options.theme as Record<string, string> | undefined;
    expect(themeObj).toBeDefined();
    expect(themeObj?.background).toBe('#112233');

    wrapper.unmount();
    await flushPromises();
    expect(moDisconnectCalls).toBeGreaterThanOrEqual(1);
    document.documentElement.style.removeProperty('--color-terminal-bg');
  });

  it('does not leak WebSocket or Terminal if unmounted immediately before async xterm load completes', async () => {
    const wrapper = mount(TerminalDrawer, {
      attachTo: document.body,
      global: { stubs: { teleport: true } },
      props: {
        open: true,
        sessionId: 'dev-1111',
        sessions,
        vaultId: 'v-main',
      },
    });
    // Unmount synchronously BEFORE flushPromises / dynamic import resolves
    wrapper.unmount();
    await flushPromises();
    await nextTick();
    await flushPromises();

    // Every WebSocket (if any was created) must be closed, and every Terminal (if any) must be disposed
    for (const ws of wsInstances) {
      expect(ws.closeCalls).toBeGreaterThanOrEqual(1);
    }
    for (const term of terminalInstances) {
      expect(term.disposed).toBe(true);
    }
  });

  it('re-opening drawer (open true -> false -> true) reconnects cleanly with fresh Terminal and preserves persisted 관전 모드 preference', async () => {
    const wrapper = await mountOpenDrawer();
    const ws1 = wsInstances[0]!;
    ws1.simulateOpen();
    ws1.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Explicitly switch to 관전 모드 while open (persisted in localStorage per AG-25)
    const controlToggle = wrapper.find('[data-testid="terminal-control-toggle"]');
    expect(controlToggle.exists()).toBe(true);
    await controlToggle.trigger('click');
    await flushPromises();
    expect(controlToggle.text()).toContain('관전');

    // Close drawer
    await wrapper.setProps({ open: false });
    await flushPromises();
    expect(ws1.closeCalls).toBeGreaterThanOrEqual(1);

    // Re-open drawer on another session in same Vault
    await wrapper.setProps({ open: true, sessionId: 'test-2222' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    expect(wsInstances).toHaveLength(2);
    const ws2 = wsInstances[1]!;
    expect(ws2.url).toContain('/api/sessions/test-2222/terminal');
    ws2.simulateOpen();
    ws2.simulateMessage({ type: 'ready', cols: 90, rows: 30 });
    await flushPromises();

    // Persisted 관전 모드 preference survives close & re-open (input blocked!)
    const term2 = terminalInstances[terminalInstances.length - 1]!;
    expect(term2.disposed).toBe(false);
    term2.emitData('accidental-keystroke');
    await flushPromises();
    expect(ws2.sent).toHaveLength(0);

    wrapper.unmount();
  });

  it('chunks >16 KiB paste in 직접 제어 mode so launcher 16 KiB frame cap does not silently drop user paste', async () => {
    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Already defaults to 직접 제어 (verify toggle shows 제어)
    expect(wrapper.find('[data-testid="terminal-control-toggle"]').text()).toContain('제어');

    // Paste 20 KiB text
    const term = terminalInstances[terminalInstances.length - 1]!;
    const paste20K = 'P'.repeat(20 * 1024);
    term.emitData(paste20K);
    await flushPromises();

    const inputFrames = ws.sent.map((s) => JSON.parse(s)).filter((f) => f.type === 'input');
    expect(inputFrames.length).toBeGreaterThanOrEqual(1);
    let totalSent = 0;
    for (const f of inputFrames) {
      const dec = fromBase64Utf8(f.data);
      const byteLen = new TextEncoder().encode(dec).length;
      expect(byteLen).toBeLessThanOrEqual(16 * 1024);
      totalSent += byteLen;
    }
    expect(totalSent).toBe(20 * 1024);

    wrapper.unmount();
  });

  it('safely escapes XSS payloads in server error messages and shows too_many_clients banner', async () => {
    const wrapper = await mountOpenDrawer();
    const ws = wsInstances[0]!;
    ws.simulateOpen();
    ws.simulateMessage({
      type: 'error',
      code: 'too_many_clients',
      message: '<img src=x onerror=window.__xss=1>too many',
    });
    await flushPromises();
    expect(wrapper.find('img').exists()).toBe(false);
    expect(wrapper.text()).toContain('too many');
    wrapper.unmount();
  });

  it('preserves controlMode across same-Vault session tab switch (without auto-focus) and resets to safe 관전 모드 when vaultId changes', async () => {
    const wrapper = await mountOpenDrawer();
    const ws1 = wsInstances[0]!;
    ws1.simulateOpen();
    ws1.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    // Already in 직접 제어 on session 1
    expect(wrapper.find('[data-testid="terminal-control-toggle"]').text()).toContain('제어');

    // Switch to session 2 in SAME Vault -> keeps controlMode (AG-25)
    await wrapper.setProps({ sessionId: 'test-2222' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws2 = wsInstances[1]!;
    ws2.simulateOpen();
    ws2.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const term2 = terminalInstances[terminalInstances.length - 1]!;
    term2.emitData('same-vault-input\r');
    await flushPromises();
    expect(ws2.sent).toHaveLength(1);

    // Switch to DIFFERENT Vault -> MUST force safe 관전 모드 (block input!)
    await wrapper.setProps({ vaultId: 'v-other' });
    await flushPromises();
    await nextTick();
    await flushPromises();

    const ws3 = wsInstances[2]!;
    ws3.simulateOpen();
    ws3.simulateMessage({ type: 'ready', cols: 80, rows: 24 });
    await flushPromises();

    const term3 = terminalInstances[terminalInstances.length - 1]!;
    term3.emitData('accidental-wrong-vault-input\r');
    await flushPromises();
    expect(ws3.sent).toHaveLength(0);

    wrapper.unmount();
  });
});

// =============================================================================
// 3. Three Entry Points + App.vue Integration
// =============================================================================

describe('AG-23 Entry Points (SidebarPane, StageInspector, ThreadDetailPane, SessionDetailPane, App)', () => {
  it('SidebarPane terminal icon button emits openTerminal WITHOUT triggering selectSession (@click.stop)', async () => {
    const devSess = makeSession({ id: 'dev-sidebar-1', mode: 'DEV', pid: 4444 });
    const wrapper = mount(SidebarPane, {
      props: {
        overview: {
          workspace_root: '/ws',
          active_sessions: 1,
          blocked_sessions: 0,
          pending_approval_count: 0,
          active_threads_count: 0,
          closed_threads_count: 0,
          status_counts: {},
        },
        activeView: 'thread_list',
        boxFilter: 'open',
        selectedSessionId: null,
        sessions: [devSess],
      },
    });

    const termBtn = wrapper
      .findAll('button')
      .find((b) => /터미널/.test(b.attributes('title') ?? '') || /터미널/.test(b.attributes('aria-label') ?? ''));
    expect(termBtn).toBeDefined();

    await termBtn!.trigger('click');
    expect(wrapper.emitted('openTerminal')).toEqual([['dev-sidebar-1']]);
    // MUST NOT bubble to selectSession!
    expect(wrapper.emitted('selectSession')).toBeUndefined();
    wrapper.unmount();
  });

  it('StageInspector & ThreadDetailPane emit openTerminal for bound active session', async () => {
    const boundSession = makeSession({ id: 'dev-stage-1', mode: 'DEV', pid: 5555 });
    const stage: PipelineStageNode = {
      step_id: 'step-1',
      step_index: 1,
      mode: 'dev',
      state: 'running',
      is_current: true,
      session_id: boundSession.id,
    };

    const inspector = mount(StageInspector, {
      props: {
        stage,
        threadStatus: 'open',
        boundSession,
      },
    });
    const termBtn = inspector.findAll('button').find((b) => b.text().includes('터미널'));
    expect(termBtn).toBeDefined();
    await termBtn!.trigger('click');
    expect(inspector.emitted('openTerminal')).toEqual([['dev-stage-1']]);
    inspector.unmount();

    // ThreadDetailPane relays openTerminal from StageInspector
    const thread: ThreadDetailResponse = {
      root_id: 'root-ag23',
      subject: 'AG-23 Live Terminal',
      thread_status: 'open',
      board_path: '.guard/board/root-ag23.md',
      board_markdown: '# Board',
      git_diff_stat: { available: false, summary: '', files: [] },
      sender_violations: {},
      messages: [],
      pipeline: {
        attention_level: 'none',
        focus_stage: 'dev',
        focus_step_id: 'step-1',
        stages: [stage],
      },
    };
    const detailPane = mount(ThreadDetailPane, {
      props: {
        thread,
        loading: false,
        actionPendingId: null,
        error: null,
        sessions: [boundSession],
        presets: [],
      },
    });
    const detailTermBtn = detailPane.findAll('button').find((b) => b.text().includes('터미널'));
    expect(detailTermBtn).toBeDefined();
    await detailTermBtn!.trigger('click');
    expect(detailPane.emitted('openTerminal')).toEqual([['dev-stage-1']]);
    detailPane.unmount();
  });

  it('SessionDetailPane emits openTerminal with session.id', async () => {
    const sess = makeSession({ id: 'test-detail-1', mode: 'TEST', pid: 6666 });
    const wrapper = mount(SessionDetailPane, {
      props: {
        session: sess,
        loading: false,
        error: null,
      },
    });

    const termBtn = wrapper.findAll('button').find((b) => b.text().includes('터미널'));
    expect(termBtn).toBeDefined();
    await termBtn!.trigger('click');
    expect(wrapper.emitted('openTerminal')).toEqual([['test-detail-1']]);
    wrapper.unmount();
  });

  it('App.vue opens TerminalDrawer when sidebar terminal button is clicked and closes it cleanly', async () => {
    const sess = makeSession({ id: 'dev-app-1', mode: 'DEV', pid: 7777 });
    const overview: OverviewResponse = {
      workspace_root: '/ws/demo',
      active_sessions: 1,
      blocked_sessions: 0,
      pending_approval_count: 0,
      active_threads_count: 0,
      closed_threads_count: 0,
      status_counts: {},
    };
    const api = {
      getOverview: vi.fn().mockResolvedValue(overview),
      listThreads: vi.fn().mockResolvedValue({ threads: [] as ThreadSummary[] }),
      getThread: vi.fn(),
      getFileDiff: vi.fn(),
      sendMessage: vi.fn(),
      approveMessage: vi.fn(),
      rejectMessage: vi.fn(),
      closeThread: vi.fn(),
      reopenThread: vi.fn(),
      deleteThread: vi.fn(),
      deleteMessage: vi.fn(),
      listSessions: vi.fn().mockResolvedValue({ sessions: [sess] }),
      getSessionPolicy: vi.fn(),
      getWorkspacePolicies: vi.fn().mockResolvedValue({ workspace_root: '/ws/demo', policy_source: 'builtin', rules: [] }),
      resetSessionViolations: vi.fn(),
      updateSessionMode: vi.fn(),
      updateSessionScope: vi.fn(),
      pauseSession: vi.fn(),
      resumeSession: vi.fn(),
      getSessionOutput: vi.fn(),
      sendSessionPrompt: vi.fn(),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/ws/demo',
        strict_hitl: true,
        has_override: false,
        effective: {
          default_approval: 'manual',
          auto_approve_rules: [],
          require_manual_if_scope_lock: true,
          max_auto_hops: 0,
        },
        base: {
          default_approval: 'manual',
          auto_approve_rules: [],
          require_manual_if_scope_lock: true,
          max_auto_hops: 0,
        },
        available_modes: ['plan', 'dev', 'test', 'review'],
      }),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
      getWorkflow: vi.fn(),
      updateWorkflow: vi.fn(),
      applyWorkflowPreset: vi.fn(),
      resetWorkflowToYAML: vi.fn(),
      importWorkflowFromYAML: vi.fn(),
      exportWorkflowYAML: vi.fn(),
      simulateWorkflow: vi.fn(),
      listWorkflowRevisions: vi.fn(),
      rollbackWorkflow: vi.fn(),
      listWorkflowAudits: vi.fn(),
      getSemantics: vi.fn(),
      updateSemantics: vi.fn(),
      applySemanticsPreset: vi.fn(),
      resetSemanticsToYAML: vi.fn(),
      importSemanticsFromYAML: vi.fn(),
      exportSemanticsYAML: vi.fn(),
      previewSemantics: vi.fn(),
      listSemanticsRevisions: vi.fn(),
      rollbackSemantics: vi.fn(),
      readFile: vi.fn(),
      listPresets: vi.fn().mockResolvedValue({ presets: [] }),
      savePreset: vi.fn(),
      deletePreset: vi.fn(),
      listVaults: vi.fn().mockResolvedValue({ default_vault_id: 'v1', vaults: [] }),
      getVault: vi.fn(),
      registerVault: vi.fn(),
      updateVault: vi.fn(),
      unregisterVault: vi.fn(),
    } as unknown as ApiClient;

    const events: EventStreamClient = {
      connect: vi.fn(() => () => {}),
    };

    setStoreDependencies({ api, events });
    const wrapper = mount(App, {
      attachTo: document.body,
      global: { plugins: [createPinia()], stubs: { teleport: true } },
    });
    await flushPromises();

    // Initially no WebSocket opened
    expect(wsInstances).toHaveLength(0);

    // Click SidebarPane's terminal icon button
    const termBtn = wrapper
      .findAll('button')
      .find((b) => /터미널/.test(b.attributes('title') ?? '') || /터미널/.test(b.attributes('aria-label') ?? ''));
    expect(termBtn).toBeDefined();
    await termBtn!.trigger('click');
    await flushPromises();
    await nextTick();
    await flushPromises();

    // TerminalDrawer opened and connected WebSocket to dev-app-1!
    expect(wsInstances).toHaveLength(1);
    expect(wsInstances[0]!.url).toContain('/api/sessions/dev-app-1/terminal');

    wrapper.unmount();
  });
});
