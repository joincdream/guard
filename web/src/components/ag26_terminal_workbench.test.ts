import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import type { SessionView } from '../contract/schema';
import TerminalDrawer from './session/TerminalDrawer.vue';

// =============================================================================
// Mock @xterm/xterm & @xterm/addon-fit
// =============================================================================

interface MockTerminalInstance {
  options: Record<string, unknown>;
  cols: number;
  rows: number;
  openedEl: HTMLElement | null;
  written: (string | Uint8Array)[];
  resizedCalls: Array<{ cols: number; rows: number }>;
  refreshCalls: Array<{ start: number; end: number }>;
  disposed: boolean;
  cleared: number;
  resetCount: number;
  focused: number;
  dataListeners: Array<(data: string) => void>;
  loadAddon: ReturnType<typeof vi.fn>;
  open: ReturnType<typeof vi.fn>;
  write: ReturnType<typeof vi.fn>;
  resize: ReturnType<typeof vi.fn>;
  refresh: ReturnType<typeof vi.fn>;
  clear: ReturnType<typeof vi.fn>;
  reset: ReturnType<typeof vi.fn>;
  focus: ReturnType<typeof vi.fn>;
  dispose: ReturnType<typeof vi.fn>;
  onData: ReturnType<typeof vi.fn>;
  emitData: (data: string) => void;
}

interface MockFitAddonInstance {
  fitCalls: number;
  disposed: boolean;
  fit: ReturnType<typeof vi.fn>;
  proposeDimensions: ReturnType<typeof vi.fn>;
  dispose: ReturnType<typeof vi.fn>;
}

const terminalInstances: MockTerminalInstance[] = [];
const fitAddonInstances: MockFitAddonInstance[] = [];
let nextProposedDims: { cols: number; rows: number } = { cols: 110, rows: 32 };

vi.mock('@xterm/xterm/css/xterm.css', () => ({}));

vi.mock('@xterm/xterm', () => {
  class MockTerminal {
    options: Record<string, unknown>;
    cols = 80;
    rows = 24;
    openedEl: HTMLElement | null = null;
    written: (string | Uint8Array)[] = [];
    resizedCalls: Array<{ cols: number; rows: number }> = [];
    refreshCalls: Array<{ start: number; end: number }> = [];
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

    loadAddon = vi.fn((addon: { attach?: (t: MockTerminalInstance) => void }) => {
      addon?.attach?.(this as unknown as MockTerminalInstance);
    });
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
    refresh = vi.fn((start: number, end: number) => {
      this.refreshCalls.push({ start, end });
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
    private term: MockTerminalInstance | null = null;
    constructor() {
      fitAddonInstances.push(this as unknown as MockFitAddonInstance);
    }
    attach(t: MockTerminalInstance) {
      this.term = t;
    }
    fit = vi.fn(() => {
      this.fitCalls += 1;
      if (this.term) {
        this.term.cols = nextProposedDims.cols;
        this.term.rows = nextProposedDims.rows;
      }
    });
    proposeDimensions = vi.fn(() => ({ ...nextProposedDims }));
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
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  static instances: MockWebSocket[] = [];

  readonly url: string;
  readyState = MockWebSocket.CONNECTING;
  sent: string[] = [];
  closeCalls: Array<{ code?: number; reason?: string }> = [];
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  constructor(url: string) {
    this.url = url;
    MockWebSocket.instances.push(this);
  }

  send(data: string) {
    if (this.readyState !== MockWebSocket.OPEN) {
      throw new Error('WebSocket is not open');
    }
    this.sent.push(data);
  }

  close(code?: number, reason?: string) {
    this.closeCalls.push({ code, reason });
    this.readyState = MockWebSocket.CLOSED;
  }

  simulateOpen() {
    this.readyState = MockWebSocket.OPEN;
    this.onopen?.(new Event('open'));
  }

  simulateServerFrame(frame: Record<string, unknown>) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(frame) }));
  }

  simulateClose(code = 1006, reason = '') {
    this.readyState = MockWebSocket.CLOSED;
    this.onclose?.(new CloseEvent('close', { code, reason }));
  }
}

class MockResizeObserver {
  static instances: MockResizeObserver[] = [];
  readonly cb: ResizeObserverCallback;
  observed: Element[] = [];
  disconnected = false;

  constructor(cb: ResizeObserverCallback) {
    this.cb = cb;
    MockResizeObserver.instances.push(this);
  }
  observe(el: Element) {
    this.observed.push(el);
  }
  unobserve(el: Element) {
    this.observed = this.observed.filter((x) => x !== el);
  }
  disconnect() {
    this.disconnected = true;
    this.observed = [];
  }
  trigger() {
    if (!this.disconnected) {
      this.cb([], this as unknown as ResizeObserver);
    }
  }
}

function toBase64Utf8(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let bin = '';
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin);
}

function decodeWritten(term: MockTerminalInstance): string {
  return term.written
    .map((chunk) => (typeof chunk === 'string' ? chunk : new TextDecoder().decode(chunk)))
    .join('');
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'sess-a',
    mode: 'dev',
    state: 'ACTIVE',
    pid: 1001,
    workspace: '/ws',
    violation_count: 0,
    created_at: '2026-12-26T00:00:00Z',
    updated_at: '2026-12-26T00:00:00Z',
    events: [],
    ...overrides,
  };
}

function setElementBox(el: HTMLElement | null | undefined, width: number, height: number) {
  if (!el) return;
  Object.defineProperty(el, 'clientWidth', { configurable: true, value: width });
  Object.defineProperty(el, 'clientHeight', { configurable: true, value: height });
  el.getBoundingClientRect = () =>
    ({
      left: 0,
      top: 0,
      right: width,
      bottom: height,
      width,
      height,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    }) as DOMRect;
}

function getSentResizeFrames(ws: MockWebSocket): Array<{ type: string; cols: number; rows: number }> {
  return ws.sent
    .map((s) => JSON.parse(s) as { type: string; cols?: number; rows?: number })
    .filter((f): f is { type: string; cols: number; rows: number } => f.type === 'resize');
}

describe('AG-26 Terminal Workbench UX — QA & Adversarial Suite', () => {
  const origWebSocket = globalThis.WebSocket;
  const origResizeObserver = globalThis.ResizeObserver;

  beforeEach(() => {
    terminalInstances.length = 0;
    fitAddonInstances.length = 0;
    MockWebSocket.instances = [];
    MockResizeObserver.instances = [];
    nextProposedDims = { cols: 110, rows: 32 };
    localStorage.clear();
    globalThis.WebSocket = MockWebSocket as unknown as typeof WebSocket;
    globalThis.ResizeObserver = MockResizeObserver as unknown as typeof ResizeObserver;
  });

  afterEach(() => {
    vi.useRealTimers();
    globalThis.WebSocket = origWebSocket;
    globalThis.ResizeObserver = origResizeObserver;
  });

  describe('1. Mouse Drag & Keyboard Resize, Clamping, Independent Persistence & Migration', () => {
    it('renders separator handle with ARIA attrs, CSS custom property, adaptive 1-row vs 2-row headers, and hides handle in fullscreen', async () => {
      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const section = wrapper.find('section');
      expect(section.classes()).toContain('terminal-dock-bottom');
      expect((section.element as HTMLElement).style.getPropertyValue('--terminal-drawer-height')).toBe('50%');

      const handle = wrapper.find('[data-testid="terminal-resize-handle"]');
      expect(handle.exists()).toBe(true);
      expect(handle.attributes('role')).toBe('separator');
      expect(handle.attributes('tabindex')).toBe('0');
      expect(handle.attributes('aria-orientation')).toBe('horizontal');
      expect(handle.attributes('aria-valuemin')).toBe('20');
      expect(handle.attributes('aria-valuemax')).toBe('85');
      expect(handle.attributes('aria-valuenow')).toBe('50');

      // Bottom dock: 1-row slim header (close, control toggle, dock toggle all live inside single 1-row <header>)
      const bottomHeader = wrapper.find('header');
      expect(bottomHeader.classes()).not.toContain('flex-col');
      expect(bottomHeader.find('button[aria-label="터미널 닫기"]').exists()).toBe(true);
      expect(bottomHeader.find('[data-testid="terminal-control-toggle"]').exists()).toBe(true);
      expect(bottomHeader.find('[data-testid="terminal-dock-toggle"]').exists()).toBe(true);

      // Switch to right dock: 2-row compact <header> (Row 1: tabs + pinned [✕]; Row 2: control/dock/fullscreen)
      await wrapper.setProps({ dockPosition: 'right' });
      await nextTick();
      expect(section.classes()).toContain('terminal-dock-right');
      expect((section.element as HTMLElement).style.getPropertyValue('--terminal-drawer-width')).toBe('50%');
      expect(wrapper.find('[data-testid="terminal-resize-handle"]').attributes('aria-orientation')).toBe('vertical');

      const rightHeader = wrapper.find('header');
      expect(rightHeader.classes()).toContain('flex-col');
      const headerRows = Array.from(rightHeader.element.children);
      expect(headerRows).toHaveLength(2);
      const [row1, row2] = headerRows;
      expect(row1!.querySelector('button[aria-label="터미널 닫기"]')).not.toBeNull();
      expect(row1!.querySelector('[data-testid="terminal-control-toggle"]')).toBeNull();
      expect(row2!.querySelector('[data-testid="terminal-control-toggle"]')).not.toBeNull();
      expect(row2!.querySelector('[data-testid="terminal-dock-toggle"]')).not.toBeNull();
      expect(row2!.querySelector('[data-testid="terminal-fullscreen-toggle"]')).not.toBeNull();
      expect(row2!.querySelector('button[aria-label="터미널 닫기"]')).toBeNull();

      // Toggle fullscreen -> handle hidden, returns to 1-row slim header
      await wrapper.find('[data-testid="terminal-fullscreen-toggle"]').trigger('click');
      await nextTick();
      expect(wrapper.find('[data-testid="terminal-resize-handle"]').exists()).toBe(false);
      expect(section.classes()).toContain('fixed');
      expect(section.classes()).toContain('inset-0');
      expect(wrapper.find('header').classes()).not.toContain('flex-col');
      expect(wrapper.find('header').find('[data-testid="terminal-control-toggle"]').exists()).toBe(true);

      wrapper.unmount();
    });

    it('clamps mouse drag to 20~85% AND protects main (200px) & terminal min (140px bottom / 320px right), ignores right-click, and handles pointercancel', async () => {
      const parent = document.createElement('div');
      setElementBox(parent, 1000, 800);
      document.body.appendChild(parent);

      const wrapper = mount(TerminalDrawer, {
        attachTo: parent,
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const sectionEl = wrapper.find('section').element as HTMLElement;
      setElementBox(sectionEl.parentElement, 1000, 800);
      const handle = wrapper.find('[data-testid="terminal-resize-handle"]');

      // Right-click (button: 2) on handle must NOT start dragging
      handle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 2, clientY: 400, bubbles: true }));
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 200 }));
      await nextTick();
      expect(handle.attributes('aria-valuenow')).toBe('50');

      // Left-click bottom drag to 70% (parent height 800 -> clientY=240 => (800-240)/800=70%)
      handle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0, clientY: 400, bubbles: true }));
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 240 }));
      await nextTick();
      expect(sectionEl.style.getPropertyValue('--terminal-drawer-height')).toBe('70%');
      expect(handle.attributes('aria-valuenow')).toBe('70');

      // pointercancel must end drag, detach window listeners, and persist current size
      window.dispatchEvent(new Event('pointercancel'));
      await nextTick();
      expect(localStorage.getItem('guard-web-terminal-bottom-size')).toBe('70');
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 100 }));
      await nextTick();
      expect(handle.attributes('aria-valuenow')).toBe('70');

      // Drag beyond main 200px guard: parent 800px -> max terminal is 600px = 75% (not 85%)
      handle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0, clientY: 240, bubbles: true }));
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 0 }));
      await nextTick();
      expect(Number(handle.attributes('aria-valuenow'))).toBeLessThanOrEqual(75);

      // Drag below min 20%: clientY=790 -> clamped to 20%
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 790 }));
      await nextTick();
      expect(handle.attributes('aria-valuenow')).toBe('20');

      // End drag -> listener must detach
      window.dispatchEvent(new MouseEvent('pointerup', { clientY: 790 }));
      await nextTick();
      expect(localStorage.getItem('guard-web-terminal-bottom-size')).toBe('20');

      // Post-pointerup pointermove must NOT alter size
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 300 }));
      await nextTick();
      expect(handle.attributes('aria-valuenow')).toBe('20');

      // Switch to right dock: parent width 1000px
      await wrapper.setProps({ dockPosition: 'right' });
      await nextTick();
      const rightHandle = wrapper.find('[data-testid="terminal-resize-handle"]');

      // Drag right to 65% (clientX=350)
      rightHandle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0, clientX: 500, bubbles: true }));
      window.dispatchEvent(new MouseEvent('pointermove', { clientX: 350 }));
      await nextTick();
      expect(sectionEl.style.getPropertyValue('--terminal-drawer-width')).toBe('65%');

      // Drag right too small (clientX=990): min 320px on 1000px parent => 32%
      window.dispatchEvent(new MouseEvent('pointermove', { clientX: 990 }));
      await nextTick();
      expect(Number(rightHandle.attributes('aria-valuenow'))).toBeGreaterThanOrEqual(32);

      // Drag right too large (clientX=0): main 200px guard on 1000px parent => max 80%
      window.dispatchEvent(new MouseEvent('pointermove', { clientX: 0 }));
      await nextTick();
      expect(Number(rightHandle.attributes('aria-valuenow'))).toBeLessThanOrEqual(80);

      window.dispatchEvent(new MouseEvent('pointerup', { clientX: 0 }));
      await nextTick();

      // Independent storage: bottom stayed 20, right saved <= 80
      expect(localStorage.getItem('guard-web-terminal-bottom-size')).toBe('20');
      expect(Number(localStorage.getItem('guard-web-terminal-right-size'))).toBeLessThanOrEqual(80);

      // Double-click restores ONLY active dock (right) to 50%, leaving bottom at 20%
      await rightHandle.trigger('dblclick');
      await nextTick();
      expect(rightHandle.attributes('aria-valuenow')).toBe('50');
      expect(localStorage.getItem('guard-web-terminal-right-size')).toBe('50');
      expect(localStorage.getItem('guard-web-terminal-bottom-size')).toBe('20');

      wrapper.unmount();
      parent.remove();
    });

    it('supports keyboard resize (+/-5%, 20~85% clamping, Enter/Home 50% reset) per dock axis and ignores zero-size parent', async () => {
      const parent = document.createElement('div');
      setElementBox(parent, 0, 0); // adversarial 0x0 parent
      document.body.appendChild(parent);

      const wrapper = mount(TerminalDrawer, {
        attachTo: parent,
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const handle = wrapper.find('[data-testid="terminal-resize-handle"]');
      // Zero-size parent drag must not produce NaN
      handle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0, clientY: 100, bubbles: true }));
      window.dispatchEvent(new MouseEvent('pointermove', { clientY: 50 }));
      window.dispatchEvent(new MouseEvent('pointerup', { clientY: 50 }));
      await nextTick();
      expect(handle.attributes('aria-valuenow')).toBe('50');

      // Bottom keyboard: ArrowUp +5, ArrowDown -5, ArrowLeft ignored, clamp at 85 and 20
      await handle.trigger('keydown', { key: 'ArrowUp' });
      expect(handle.attributes('aria-valuenow')).toBe('55');
      await handle.trigger('keydown', { key: 'ArrowLeft' });
      expect(handle.attributes('aria-valuenow')).toBe('55');
      for (let i = 0; i < 10; i += 1) {
        await handle.trigger('keydown', { key: 'ArrowUp' });
      }
      expect(handle.attributes('aria-valuenow')).toBe('85');
      for (let i = 0; i < 20; i += 1) {
        await handle.trigger('keydown', { key: 'ArrowDown' });
      }
      expect(handle.attributes('aria-valuenow')).toBe('20');
      await handle.trigger('keydown', { key: 'Enter' });
      expect(handle.attributes('aria-valuenow')).toBe('50');

      // Right keyboard: ArrowLeft +5, ArrowRight -5, ArrowUp ignored, Home -> 50
      await wrapper.setProps({ dockPosition: 'right' });
      await nextTick();
      const rightHandle = wrapper.find('[data-testid="terminal-resize-handle"]');
      await rightHandle.trigger('keydown', { key: 'ArrowLeft' });
      expect(rightHandle.attributes('aria-valuenow')).toBe('55');
      await rightHandle.trigger('keydown', { key: 'ArrowRight' });
      expect(rightHandle.attributes('aria-valuenow')).toBe('50');
      await rightHandle.trigger('keydown', { key: 'ArrowRight' });
      expect(rightHandle.attributes('aria-valuenow')).toBe('45');
      await rightHandle.trigger('keydown', { key: 'ArrowUp' });
      expect(rightHandle.attributes('aria-valuenow')).toBe('45');
      await rightHandle.trigger('keydown', { key: 'Home' });
      expect(rightHandle.attributes('aria-valuenow')).toBe('50');

      wrapper.unmount();
      parent.remove();
    });

    it('migrates legacy guard-web-terminal-height (small/large/medium/full), keeps isFullscreen non-persistent, and survives corrupted storage', async () => {
      // Case A: legacy 'small' -> bottom 33, right 40
      localStorage.setItem('guard-web-terminal-height', 'small');
      const w1 = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();
      expect(w1.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('33');
      await w1.setProps({ dockPosition: 'right' });
      await nextTick();
      expect(w1.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('40');

      // Fullscreen is non-persistent across close -> reopen
      await w1.find('[data-testid="terminal-fullscreen-toggle"]').trigger('click');
      await nextTick();
      expect(w1.find('[data-testid="terminal-resize-handle"]').exists()).toBe(false);
      await w1.setProps({ open: false });
      await flushPromises();
      await w1.setProps({ open: true });
      await flushPromises();
      expect(w1.find('[data-testid="terminal-resize-handle"]').exists()).toBe(true);
      w1.unmount();

      // Case B: legacy 'large' -> bottom 67, right 60
      localStorage.clear();
      localStorage.setItem('guard-web-terminal-height', 'large');
      const w2 = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();
      expect(w2.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('67');
      await w2.setProps({ dockPosition: 'right' });
      await nextTick();
      expect(w2.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('60');
      w2.unmount();

      // Case C: legacy 'medium' and 'full' -> 50% split dock (NOT fullscreen!)
      for (const legacyVal of ['medium', 'full'] as const) {
        localStorage.clear();
        localStorage.setItem('guard-web-terminal-height', legacyVal);
        const wLegacy = mount(TerminalDrawer, {
          props: {
            open: true,
            sessionId: 'sess-a',
            sessions: [makeSession()],
            dockPosition: 'bottom',
            theme: 'dark',
          },
        });
        await flushPromises();
        expect(wLegacy.find('section').classes()).not.toContain('fixed');
        expect(wLegacy.find('[data-testid="terminal-resize-handle"]').exists()).toBe(true);
        expect(wLegacy.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('50');
        wLegacy.unmount();
      }

      // Case D: corrupted values -> safe fallback/clamp
      localStorage.clear();
      localStorage.setItem('guard-web-terminal-bottom-size', 'not-a-number');
      localStorage.setItem('guard-web-terminal-right-size', '999');
      const w3 = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();
      expect(w3.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('50');
      await w3.setProps({ dockPosition: 'right' });
      await nextTick();
      expect(w3.find('[data-testid="terminal-resize-handle"]').attributes('aria-valuenow')).toBe('85');
      w3.unmount();
    });
  });

  describe('2. Input-Mode Coupled Auto-Fit, External size Frame Sync & Adaptive Header', () => {
    it('auto-fits in control mode, never sends resize in watch mode, syncs external size without echo loop, and re-fits on size badge click', async () => {
      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const term = terminalInstances[0]!;
      setElementBox(term.openedEl, 900, 400);

      const ws = MockWebSocket.instances[0]!;
      ws.simulateOpen();
      ws.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      await flushPromises();

      const resizesAfterReady = getSentResizeFrames(ws);
      expect(resizesAfterReady.length).toBeGreaterThanOrEqual(1);
      expect(resizesAfterReady[resizesAfterReady.length - 1]).toEqual({ type: 'resize', cols: 110, rows: 32 });

      // External size frame: syncs xterm display ONLY, NO echo resize sent!
      const countBeforeExternal = getSentResizeFrames(ws).length;
      ws.simulateServerFrame({ type: 'size', cols: 95, rows: 28 });
      await flushPromises();
      expect(term.cols).toBe(95);
      expect(term.rows).toBe(28);
      expect(getSentResizeFrames(ws).length).toBe(countBeforeExternal);
      expect(wrapper.find('[data-testid="terminal-size-badge"]').text()).toContain('95×28');

      // Clicking cols×rows size badge in control mode re-fits and sends resize
      nextProposedDims = { cols: 115, rows: 34 };
      await wrapper.find('[data-testid="terminal-size-badge"]').trigger('click');
      await flushPromises();
      const resizesAfterBadge = getSentResizeFrames(ws);
      expect(resizesAfterBadge.length).toBe(countBeforeExternal + 1);
      expect(resizesAfterBadge[resizesAfterBadge.length - 1]).toEqual({ type: 'resize', cols: 115, rows: 34 });

      // Switch to watch mode via single pill toggle -> NO resize sent on watch, keyboard resize, or size badge click
      const controlToggle = wrapper.find('[data-testid="terminal-control-toggle"]');
      expect(controlToggle.text()).toContain('제어');
      await controlToggle.trigger('click');
      await flushPromises();
      expect(controlToggle.text()).toContain('관전');

      const countInWatch = getSentResizeFrames(ws).length;
      await wrapper.find('[data-testid="terminal-resize-handle"]').trigger('keydown', { key: 'ArrowUp' });
      await wrapper.find('[data-testid="terminal-size-badge"]').trigger('click');
      MockResizeObserver.instances.forEach((ro) => ro.trigger());
      await flushPromises();
      expect(getSentResizeFrames(ws).length).toBe(countInWatch);

      // Host size frame in watch mode still updates xterm display
      ws.simulateServerFrame({ type: 'size', cols: 132, rows: 43 });
      await flushPromises();
      expect(term.cols).toBe(132);
      expect(term.rows).toBe(43);
      expect(getSentResizeFrames(ws).length).toBe(countInWatch);

      // Switch back watch -> control: immediately re-fits and sends resize + focuses terminal
      const focusBefore = term.focused;
      nextProposedDims = { cols: 120, rows: 36 };
      await controlToggle.trigger('click');
      await flushPromises();
      expect(term.focused).toBeGreaterThan(focusBefore);
      expect(getSentResizeFrames(ws).length).toBe(countInWatch + 1);

      // Legacy removed controls must NOT exist
      const allBtnText = wrapper.findAll('button').map((b) => b.text()).join(' ');
      expect(allBtnText).not.toContain('웹 크기 맞춤');
      expect(allBtnText).not.toContain('창 맞춤');
      expect(allBtnText).not.toContain('작게');
      expect(allBtnText).not.toContain('보통');
      expect(allBtnText).not.toContain('크게');

      wrapper.unmount();
    });

    it('throttles drag auto-fit resize (60ms timer fires latest dims once) and commits final size on pointerup', async () => {
      vi.useFakeTimers();
      const parent = document.createElement('div');
      setElementBox(parent, 1000, 800);
      document.body.appendChild(parent);

      const wrapper = mount(TerminalDrawer, {
        attachTo: parent,
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const term = terminalInstances[0]!;
      setElementBox(term.openedEl, 900, 400);
      setElementBox(wrapper.find('section').element.parentElement, 1000, 800);
      const ws = MockWebSocket.instances[0]!;
      ws.simulateOpen();
      ws.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      await flushPromises();

      const baseCount = getSentResizeFrames(ws).length;
      const handle = wrapper.find('[data-testid="terminal-resize-handle"]');

      handle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0, clientY: 400, bubbles: true }));
      // 5 rapid pointermoves within 60ms window -> throttled (0 frames sent before 60ms timer fires)
      for (let i = 1; i <= 5; i += 1) {
        nextProposedDims = { cols: 110 + i, rows: 30 + i };
        window.dispatchEvent(new MouseEvent('pointermove', { clientY: 400 - i * 10 }));
      }
      await nextTick();
      expect(getSentResizeFrames(ws).length - baseCount).toBe(0);

      // Advancing 60ms MUST fire exactly 1 throttled resize frame with latest dims (115x35)
      vi.advanceTimersByTime(60);
      await flushPromises();
      const afterThrottle = getSentResizeFrames(ws);
      expect(afterThrottle.length - baseCount).toBe(1);
      expect(afterThrottle[afterThrottle.length - 1]).toEqual({ type: 'resize', cols: 115, rows: 35 });

      // pointerup commits final dimensions (125x42) immediately without waiting for another 60ms
      nextProposedDims = { cols: 125, rows: 42 };
      window.dispatchEvent(new MouseEvent('pointerup', { clientY: 300 }));
      await flushPromises();
      const afterUp = getSentResizeFrames(ws);
      expect(afterUp.length - baseCount).toBe(2);
      expect(afterUp[afterUp.length - 1]).toEqual({ type: 'resize', cols: 125, rows: 42 });

      wrapper.unmount();
      parent.remove();
    });

    it('exits fullscreen when navigating to session detail and toggles dock via single dock button', async () => {
      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [makeSession()],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const dockBtn = wrapper.find('[data-testid="terminal-dock-toggle"]');
      expect(dockBtn.attributes('title')).toContain('우측');
      await dockBtn.trigger('click');
      expect(wrapper.emitted('changeDockPosition')?.[0]).toEqual(['right']);

      await wrapper.setProps({ dockPosition: 'right' });
      await nextTick();
      expect(wrapper.find('[data-testid="terminal-dock-toggle"]').attributes('title')).toContain('하단');

      // Fullscreen -> click session detail -> exits fullscreen + emits openSessionDetail
      await wrapper.find('[data-testid="terminal-fullscreen-toggle"]').trigger('click');
      await nextTick();
      expect(wrapper.find('section').classes()).toContain('fixed');

      const detailBtn = wrapper.find('button[aria-label="세션 상세"]');
      expect(detailBtn.exists()).toBe(true);
      await detailBtn.trigger('click');
      await nextTick();
      expect(wrapper.find('section').classes()).not.toContain('fixed');
      expect(wrapper.emitted('openSessionDetail')?.[0]).toEqual(['sess-a']);

      wrapper.unmount();
    });
  });

  describe('3. Multi-Instance Keep-Alive, 0x0 Hidden Guard, Unread Dot & Lifecycle Cleanup', () => {
    it('lazy-connects tabs, switches A->B->A with 0 extra WS connections, preserves isolated scrollback & no-autofocus, and blocks 0x0 hidden resize', async () => {
      const sessions = [
        makeSession({ id: 'sess-a', mode: 'dev' }),
        makeSession({ id: 'sess-b', mode: 'test' }),
        makeSession({ id: 'sess-c', mode: 'review' }),
      ];

      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions,
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      // Lazy connect: only sess-a opened (sess-b, sess-c NOT connected)
      expect(MockWebSocket.instances).toHaveLength(1);
      const wsA = MockWebSocket.instances[0]!;
      const termA = terminalInstances[0]!;
      setElementBox(termA.openedEl, 900, 400);
      wsA.simulateOpen();
      wsA.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsA.simulateServerFrame({ type: 'output', data: toBase64Utf8('A_SCROLLBACK_CONTENT') });
      await flushPromises();
      expect(decodeWritten(termA)).toContain('A_SCROLLBACK_CONTENT');

      // Switch to sess-b: sess-a WS stays OPEN, sess-b opens 2nd WS
      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();
      expect(MockWebSocket.instances).toHaveLength(2);
      expect(wsA.closeCalls).toHaveLength(0);
      expect(termA.disposed).toBe(false);

      const wsB = MockWebSocket.instances[1]!;
      const termB = terminalInstances[1]!;
      setElementBox(termA.openedEl, 0, 0);
      setElementBox(termB.openedEl, 900, 400);
      wsB.simulateOpen();
      wsB.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsB.simulateServerFrame({ type: 'output', data: toBase64Utf8('B_SCROLLBACK_CONTENT') });
      await flushPromises();
      expect(decodeWritten(termB)).toContain('B_SCROLLBACK_CONTENT');
      expect(decodeWritten(termB)).not.toContain('A_SCROLLBACK_CONTENT');
      expect(decodeWritten(termA)).not.toContain('B_SCROLLBACK_CONTENT');

      // Hidden tab A ResizeObserver firing MUST NOT fit or send resize on wsA
      const wsAResizeBefore = getSentResizeFrames(wsA).length;
      const fitABefore = fitAddonInstances[0]!.fitCalls;
      MockResizeObserver.instances.forEach((ro) => ro.trigger());
      await flushPromises();
      expect(getSentResizeFrames(wsA).length).toBe(wsAResizeBefore);
      expect(fitAddonInstances[0]!.fitCalls).toBe(fitABefore);

      // Switch back B -> A: 0 new WS, existing termA reused with intact scrollback, refresh called, NO auto-focus
      const focusABefore = termA.focused;
      const refreshABefore = termA.refreshCalls.length;
      setElementBox(termA.openedEl, 900, 400);
      await wrapper.setProps({ sessionId: 'sess-a' });
      await flushPromises();

      expect(MockWebSocket.instances).toHaveLength(2);
      expect(termA.disposed).toBe(false);
      expect(termA.cleared).toBe(0);
      expect(termA.resetCount).toBe(0);
      expect(decodeWritten(termA)).toContain('A_SCROLLBACK_CONTENT');
      expect(termA.focused).toBe(focusABefore);
      expect(termA.refreshCalls.length).toBeGreaterThan(refreshABefore);

      wrapper.unmount();
    });

    it('suppresses unread dot on connecting->ready->replay AND malformed Base64 (P1-1), lights dot on valid armed inactive output, and clears on return', async () => {
      const sessions = [
        makeSession({ id: 'sess-a', mode: 'dev' }),
        makeSession({ id: 'sess-b', mode: 'test' }),
      ];

      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions,
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const wsA = MockWebSocket.instances[0]!;
      const termA = terminalInstances[0]!;
      wsA.simulateOpen();
      // Still CONNECTING (ready NOT received yet) -> user switches to B
      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();

      // Real protocol order: ready arrives while A is inactive, followed by initial replay output -> MUST write to termA but NOT light unread dot!
      wsA.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsA.simulateServerFrame({ type: 'output', data: toBase64Utf8('initial replay chunk') });
      await flushPromises();
      expect(decodeWritten(termA)).toContain('initial replay chunk');
      expect(wrapper.find('[data-testid="terminal-unread-dot"]').exists()).toBe(false);

      // Now visit A (now connected), then switch back to B -> A becomes armedForUnread=true
      await wrapper.setProps({ sessionId: 'sess-a' });
      await flushPromises();
      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();

      // Empty output frame must NOT write or light unread dot
      const writesBeforeBad = termA.written.length;
      wsA.simulateServerFrame({ type: 'output', data: '' });
      await flushPromises();
      expect(termA.written.length).toBe(writesBeforeBad);
      expect(wrapper.find('[data-testid="terminal-unread-dot"]').exists()).toBe(false);

      // P1-1 regression: malformed Base64 on armed inactive tab must NOT write and must NOT light unread dot!
      wsA.simulateServerFrame({ type: 'output', data: '!!!NOT_VALID_BASE64!!!\r\n' });
      await flushPromises();
      expect(termA.written.length).toBe(writesBeforeBad);
      expect(wrapper.find('[data-testid="terminal-unread-dot"]').exists()).toBe(false);

      // Valid Base64 live output on armed inactive A -> writes decoded bytes AND lights unread dot!
      wsA.simulateServerFrame({ type: 'output', data: toBase64Utf8('build finished\r\n') });
      await flushPromises();
      expect(termA.written.length).toBe(writesBeforeBad + 1);
      expect(decodeWritten(termA)).toContain('build finished\r\n');
      expect(wrapper.find('[data-testid="terminal-unread-dot"]').exists()).toBe(true);

      // Returning to A clears unread dot immediately
      await wrapper.setProps({ sessionId: 'sess-a' });
      await flushPromises();
      expect(wrapper.find('[data-testid="terminal-unread-dot"]').exists()).toBe(false);

      wrapper.unmount();
    });

    it('preserves last screen & banner when returning to closed, exited, or errored inactive tab, and reconnects ONLY active tab', async () => {
      const sessions = [
        makeSession({ id: 'sess-a', mode: 'dev' }),
        makeSession({ id: 'sess-b', mode: 'test' }),
        makeSession({ id: 'sess-c', mode: 'review' }),
      ];

      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions,
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const wsA = MockWebSocket.instances[0]!;
      const termA = terminalInstances[0]!;
      wsA.simulateOpen();
      wsA.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsA.simulateServerFrame({ type: 'output', data: toBase64Utf8('A_LAST_IMPORTANT_OUTPUT') });
      await flushPromises();
      expect(decodeWritten(termA)).toContain('A_LAST_IMPORTANT_OUTPUT');

      // Visit B & C to arm Keep-Alive runtimes
      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();
      const wsB = MockWebSocket.instances[1]!;
      const termB = terminalInstances[1]!;
      wsB.simulateOpen();
      wsB.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsB.simulateServerFrame({ type: 'output', data: toBase64Utf8('B_SCREEN_OUTPUT') });
      await flushPromises();

      await wrapper.setProps({ sessionId: 'sess-c' });
      await flushPromises();
      const wsC = MockWebSocket.instances[2]!;
      const termC = terminalInstances[2]!;
      wsC.simulateOpen();
      wsC.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsC.simulateServerFrame({ type: 'output', data: toBase64Utf8('C_SCREEN_OUTPUT') });
      await flushPromises();

      // Background A: unexpected close; Background B: process exit
      wsA.simulateClose(1006, 'network drop');
      wsB.simulateServerFrame({ type: 'exit', exit_code: 0 });
      await flushPromises();

      // Return to B (exited in background): 0 auto-reconnect, screen preserved, exit banner shown
      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();
      expect(MockWebSocket.instances).toHaveLength(3);
      expect(termB.disposed).toBe(false);
      expect(decodeWritten(termB)).toContain('B_SCREEN_OUTPUT');
      expect(wrapper.text()).toContain('종료');

      // Background C receives unsupported_launcher error -> returning to C preserves screen + error banner
      wsC.simulateServerFrame({ type: 'error', code: 'unsupported_launcher', message: 'legacy launcher' });
      await flushPromises();
      await wrapper.setProps({ sessionId: 'sess-c' });
      await flushPromises();
      expect(MockWebSocket.instances).toHaveLength(3);
      expect(termC.disposed).toBe(false);
      expect(decodeWritten(termC)).toContain('C_SCREEN_OUTPUT');
      expect(wrapper.text()).toContain('구버전');

      // Return to A (closed in background): 0 auto-reconnect, screen preserved, disconnect banner shown
      await wrapper.setProps({ sessionId: 'sess-a' });
      await flushPromises();
      expect(MockWebSocket.instances).toHaveLength(3);
      expect(termA.disposed).toBe(false);
      expect(decodeWritten(termA)).toContain('A_LAST_IMPORTANT_OUTPUT');
      expect(wrapper.text()).toContain('연결이 종료되었습니다');

      // Click reconnect on A -> ONLY A reconnects; B & C stay untouched!
      await wrapper.find('button[aria-label="재연결"]').trigger('click');
      await flushPromises();
      expect(MockWebSocket.instances).toHaveLength(4);
      expect(termA.disposed).toBe(true);
      expect(termB.disposed).toBe(false);
      expect(termC.disposed).toBe(false);

      wrapper.unmount();
    });

    it('disposes ALL Keep-Alive runtimes & ResizeObservers on close, vaultId switch (with watch lock), and direct unmount; propagates theme to all', async () => {
      const sessions = [
        makeSession({ id: 'sess-a', mode: 'dev' }),
        makeSession({ id: 'sess-b', mode: 'test' }),
      ];

      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions,
          dockPosition: 'bottom',
          vaultId: 'vault-1',
          theme: 'dark',
        },
      });
      await flushPromises();
      const wsA = MockWebSocket.instances[0]!;
      const termA = terminalInstances[0]!;
      wsA.simulateOpen();
      wsA.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });

      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();
      const wsB = MockWebSocket.instances[1]!;
      const termB = terminalInstances[1]!;
      wsB.simulateOpen();
      wsB.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      await flushPromises();

      const roBatch1 = [...MockResizeObserver.instances];
      expect(roBatch1.length).toBeGreaterThanOrEqual(2);

      // Theme prop change propagates to BOTH active (B) and hidden Keep-Alive (A) terminals
      const prevThemeA = termA.options.theme;
      const prevThemeB = termB.options.theme;
      await wrapper.setProps({ theme: 'light' });
      await flushPromises();
      expect(termA.options.theme).not.toBe(prevThemeA);
      expect(termB.options.theme).not.toBe(prevThemeB);

      // Vault switch -> disposes ALL Keep-Alive runtimes & ResizeObservers + forces watch mode without overwriting localStorage
      localStorage.setItem('guard-web-terminal-control-mode', 'control');
      await wrapper.setProps({ vaultId: 'vault-2' });
      await flushPromises();
      expect(wsA.closeCalls.length).toBeGreaterThanOrEqual(1);
      expect(wsB.closeCalls.length).toBeGreaterThanOrEqual(1);
      expect(termA.disposed).toBe(true);
      expect(termB.disposed).toBe(true);
      expect(roBatch1.every((ro) => ro.disconnected)).toBe(true);
      expect(wrapper.find('[data-testid="terminal-control-toggle"]').text()).toContain('관전');
      expect(localStorage.getItem('guard-web-terminal-control-mode')).toBe('control');

      // Drawer close -> disposes newly opened runtime too
      const wsAfterVault = MockWebSocket.instances[MockWebSocket.instances.length - 1]!;
      const termAfterVault = terminalInstances[terminalInstances.length - 1]!;
      await wrapper.setProps({ open: false });
      await flushPromises();
      expect(wsAfterVault.closeCalls.length).toBeGreaterThanOrEqual(1);
      expect(termAfterVault.disposed).toBe(true);
      wrapper.unmount();

      // Separate mount: direct unmount() while TWO Keep-Alive tabs are OPEN must dispose all WS, Terminals & ResizeObservers!
      const wUnmount = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions,
          dockPosition: 'bottom',
          vaultId: 'vault-1',
          theme: 'dark',
        },
      });
      await flushPromises();
      const wsU1 = MockWebSocket.instances[MockWebSocket.instances.length - 1]!;
      const termU1 = terminalInstances[terminalInstances.length - 1]!;
      wsU1.simulateOpen();
      wsU1.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });

      await wUnmount.setProps({ sessionId: 'sess-b' });
      await flushPromises();
      const wsU2 = MockWebSocket.instances[MockWebSocket.instances.length - 1]!;
      const termU2 = terminalInstances[terminalInstances.length - 1]!;
      wsU2.simulateOpen();
      wsU2.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      await flushPromises();

      const roBeforeUnmount = MockResizeObserver.instances.slice(-2);
      wUnmount.unmount();
      await flushPromises();
      expect(wsU1.closeCalls.length).toBeGreaterThanOrEqual(1);
      expect(wsU2.closeCalls.length).toBeGreaterThanOrEqual(1);
      expect(termU1.disposed).toBe(true);
      expect(termU2.disposed).toBe(true);
      expect(roBeforeUnmount.every((ro) => ro.disconnected)).toBe(true);
    });

    it('ADVERSARIAL: cleans up closed inactive sessions removed from props.sessions while keeping active closed session screen', async () => {
      const sessA = makeSession({ id: 'sess-a', mode: 'dev' });
      const sessB = makeSession({ id: 'sess-b', mode: 'test' });
      const wrapper = mount(TerminalDrawer, {
        props: {
          open: true,
          sessionId: 'sess-a',
          sessions: [sessA, sessB],
          dockPosition: 'bottom',
          theme: 'dark',
        },
      });
      await flushPromises();

      const wsA = MockWebSocket.instances[0]!;
      const termA = terminalInstances[0]!;
      wsA.simulateOpen();
      wsA.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });

      await wrapper.setProps({ sessionId: 'sess-b' });
      await flushPromises();
      const wsB = MockWebSocket.instances[1]!;
      const termB = terminalInstances[1]!;
      wsB.simulateOpen();
      wsB.simulateServerFrame({ type: 'ready', cols: 80, rows: 24 });
      wsA.simulateClose(1000, 'done');
      await flushPromises();

      await wrapper.setProps({ sessions: [sessB] });
      await flushPromises();
      expect(termA.disposed).toBe(true);
      expect(termB.disposed).toBe(false);

      wsB.simulateServerFrame({ type: 'exit', exit_code: 0 });
      await flushPromises();
      await wrapper.setProps({ sessions: [] });
      await flushPromises();
      expect(termB.disposed).toBe(false);

      wrapper.unmount();
    });

    it('ADVERSARIAL: survives extreme cramped parent (min+main > parentHeight), drag unmount without pointerup, and throwing localStorage', async () => {
      const getSpy = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
        throw new Error('QuotaExceeded / SecurityError');
      });
      const setSpy = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
        throw new Error('QuotaExceeded / SecurityError');
      });

      try {
        const parent = document.createElement('div');
        document.body.appendChild(parent);
        const wrapper = mount(TerminalDrawer, {
          attachTo: parent,
          props: {
            open: true,
            sessionId: 'sess-a',
            sessions: [makeSession()],
            dockPosition: 'bottom',
            theme: 'dark',
          },
        });
        await flushPromises();

        const sectionEl = wrapper.find('section').element as HTMLElement;
        setElementBox(sectionEl.parentElement, 400, 280);
        const handle = wrapper.find('[data-testid="terminal-resize-handle"]');

        handle.element.dispatchEvent(new MouseEvent('pointerdown', { button: 0, clientY: 140, bubbles: true }));
        window.dispatchEvent(new MouseEvent('pointermove', { clientY: 10 }));
        await nextTick();
        const val1 = Number(handle.attributes('aria-valuenow'));
        expect(Number.isFinite(val1)).toBe(true);
        expect(val1).toBeGreaterThanOrEqual(20);
        expect(val1).toBeLessThanOrEqual(85);

        window.dispatchEvent(new MouseEvent('pointermove', { clientY: 270 }));
        await nextTick();
        const val2 = Number(handle.attributes('aria-valuenow'));
        expect(Number.isFinite(val2)).toBe(true);
        expect(val2).toBeGreaterThanOrEqual(20);
        expect(val2).toBeLessThanOrEqual(85);

        wrapper.unmount();
        expect(() => {
          window.dispatchEvent(new MouseEvent('pointermove', { clientY: 100 }));
          window.dispatchEvent(new MouseEvent('pointerup', { clientY: 100 }));
        }).not.toThrow();
        parent.remove();
      } finally {
        getSpy.mockRestore();
        setSpy.mockRestore();
      }
    });
  });
});
