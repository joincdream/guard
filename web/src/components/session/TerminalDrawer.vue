<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import type { Terminal as XtermTerminal } from '@xterm/xterm';
import type { FitAddon as XtermFitAddon } from '@xterm/addon-fit';
import {
  AlertTriangle,
  Eye,
  ExternalLink,
  Keyboard,
  Maximize2,
  Minimize2,
  PanelBottom,
  PanelRight,
  RefreshCw,
  Terminal,
  X,
} from 'lucide-vue-next';
import type {
  TerminalDockPosition,
  TerminalDrawerEmits,
  TerminalDrawerProps,
} from '../../contract/components';
import type { SessionView } from '../../contract/schema';
import { buildSidebarSessionLabels, isSessionWorking } from '../../utils/format';
import {
  buildTerminalWebSocketUrl,
  decodeBase64ToBytes,
  encodeBase64Utf8,
  loadXtermModules,
  parseTerminalServerFrame,
  readTerminalTheme,
} from '../../utils/terminalClient';
import type { TerminalClientFrame } from '../../utils/terminalClient';

type TerminalControlMode = 'watch' | 'control';
type TerminalConnectionState = 'idle' | 'connecting' | 'connected' | 'closed' | 'error';

interface TerminalSessionRuntime {
  sessionId: string;
  socket: WebSocket | null;
  terminal: XtermTerminal | null;
  fitAddon: XtermFitAddon | null;
  resizeObserver: ResizeObserver | null;
  containerEl: HTMLElement | null;
  connectGen: number;
  connectionState: TerminalConnectionState;
  cols: number;
  rows: number;
  errorCode: string | null;
  bannerMessage: string | null;
  hasUnread: boolean;
  armedForUnread: boolean;
}

interface RuntimeUIState {
  connectionState: TerminalConnectionState;
  cols: number;
  rows: number;
  errorCode: string | null;
  bannerMessage: string | null;
  hasUnread: boolean;
}

const BOTTOM_SIZE_STORAGE_KEY = 'guard-web-terminal-bottom-size';
const RIGHT_SIZE_STORAGE_KEY = 'guard-web-terminal-right-size';
const LEGACY_HEIGHT_STORAGE_KEY = 'guard-web-terminal-height';
const CONTROL_MODE_STORAGE_KEY = 'guard-web-terminal-control-mode';
const MAX_INPUT_CHUNK_BYTES = 16384;

const MIN_DOCK_PCT = 20;
const MAX_DOCK_PCT = 85;
const DEFAULT_DOCK_PCT = 50;
const MIN_MAIN_PX = 200;
const MIN_BOTTOM_PX = 140;
const MIN_RIGHT_PX = 320;
const KEYBOARD_STEP_PCT = 5;
const DRAG_FIT_THROTTLE_MS = 60;

const props = defineProps<TerminalDrawerProps>();
const emit = defineEmits<TerminalDrawerEmits>();

function clampPctRange(value: number): number {
  return Math.round(Math.min(MAX_DOCK_PCT, Math.max(MIN_DOCK_PCT, value)));
}

function clampDockPct(rawPct: number, parentDimPx: number, axis: TerminalDockPosition): number {
  let minPct = MIN_DOCK_PCT;
  let maxPct = MAX_DOCK_PCT;
  if (parentDimPx > 0) {
    const minTermPx = axis === 'right' ? MIN_RIGHT_PX : MIN_BOTTOM_PX;
    const minByPx = (minTermPx / parentDimPx) * 100;
    const maxByPx = ((parentDimPx - MIN_MAIN_PX) / parentDimPx) * 100;
    if (maxByPx >= minByPx) {
      const nextMin = Math.max(minPct, minByPx);
      const nextMax = Math.min(maxPct, maxByPx);
      if (nextMin <= nextMax) {
        minPct = nextMin;
        maxPct = nextMax;
      }
    }
  }
  return Math.round(Math.min(maxPct, Math.max(minPct, rawPct)));
}

function readInitialDockSize(axis: TerminalDockPosition): number {
  const storageKey = axis === 'right' ? RIGHT_SIZE_STORAGE_KEY : BOTTOM_SIZE_STORAGE_KEY;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      const saved = globalThis.localStorage.getItem(storageKey);
      if (saved !== null) {
        const parsed = Number(saved);
        if (Number.isFinite(parsed)) {
          return clampPctRange(parsed);
        }
      }
      const legacy = globalThis.localStorage.getItem(LEGACY_HEIGHT_STORAGE_KEY);
      if (legacy === 'small') {
        return axis === 'right' ? 40 : 33;
      }
      if (legacy === 'large') {
        return axis === 'right' ? 60 : 67;
      }
      if (legacy === 'medium' || legacy === 'full') {
        return DEFAULT_DOCK_PCT;
      }
    }
  } catch {
    // Fallback to default when storage is unavailable or restricted.
  }
  return DEFAULT_DOCK_PCT;
}

function persistDockSize(axis: TerminalDockPosition, pct: number): void {
  const storageKey = axis === 'right' ? RIGHT_SIZE_STORAGE_KEY : BOTTOM_SIZE_STORAGE_KEY;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(storageKey, String(pct));
    }
  } catch {
    // Ignore storage write failures in restricted environments.
  }
}

function readInitialControlMode(): TerminalControlMode {
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      const saved = globalThis.localStorage.getItem(CONTROL_MODE_STORAGE_KEY);
      if (saved === 'watch' || saved === 'control') {
        return saved;
      }
    }
  } catch {
    // Fallback to control when storage is unavailable or restricted.
  }
  return 'control';
}

const bottomSizePct = ref<number>(readInitialDockSize('bottom'));
const rightSizePct = ref<number>(readInitialDockSize('right'));
const isFullscreen = ref<boolean>(false);
const isDragging = ref<boolean>(false);
const controlMode = ref<TerminalControlMode>(readInitialControlMode());

const drawerRef = ref<HTMLElement | null>(null);
const mountedSessionIds = ref<string[]>([]);
const runtimeMeta = reactive<Record<string, RuntimeUIState>>({});

const runtimes = new Map<string, TerminalSessionRuntime>();
const containerEls = new Map<string, HTMLElement>();

let themeObserver: MutationObserver | null = null;
let dragFitTimer: ReturnType<typeof setTimeout> | null = null;
let globalConnectSeq = 0;

const sessionLabels = computed(() => buildSidebarSessionLabels(props.sessions));

const activeSession = computed<SessionView | null>(() => {
  if (!props.sessionId) {
    return null;
  }
  return props.sessions.find((s) => s.id === props.sessionId) ?? null;
});

const effectiveDockPosition = computed<TerminalDockPosition>(() =>
  props.dockPosition === 'right' ? 'right' : 'bottom',
);

const isRightDocked = computed<boolean>(
  () => !isFullscreen.value && effectiveDockPosition.value === 'right',
);

const currentDockSizePct = computed<number>(() =>
  effectiveDockPosition.value === 'right' ? rightSizePct.value : bottomSizePct.value,
);

const activeMeta = computed<RuntimeUIState>(() => {
  const sid = props.sessionId?.trim() ?? '';
  const meta = sid ? runtimeMeta[sid] : undefined;
  return (
    meta ?? {
      connectionState: 'idle',
      cols: 80,
      rows: 24,
      errorCode: null,
      bannerMessage: null,
      hasUnread: false,
    }
  );
});

const connectionState = computed<TerminalConnectionState>(() => activeMeta.value.connectionState);
const cols = computed<number>(() => activeMeta.value.cols);
const rows = computed<number>(() => activeMeta.value.rows);
const errorCode = computed<string | null>(() => activeMeta.value.errorCode);
const bannerMessage = computed<string | null>(() => activeMeta.value.bannerMessage);

const drawerLayoutClass = computed<string>(() => {
  if (isFullscreen.value) {
    return 'fixed inset-0 z-40 h-full flex-col shadow-2xl';
  }
  if (effectiveDockPosition.value === 'right') {
    return 'shrink-0 flex-row terminal-dock-right';
  }
  return 'shrink-0 flex-col terminal-dock-bottom';
});

const drawerBorderClass = computed<string>(() => {
  if (isRightDocked.value) {
    return controlMode.value === 'control'
      ? 'border-l-2 border-status-info'
      : 'border-l border-border-strong';
  }
  return controlMode.value === 'control'
    ? 'border-t-2 border-status-info'
    : 'border-t border-border-strong';
});

const statusLabel = computed<string>(() => {
  switch (connectionState.value) {
    case 'connecting':
      return '연결 중...';
    case 'connected':
      return '연결됨';
    case 'closed':
      return '연결 종료';
    case 'error':
      return '연결 오류';
    case 'idle':
    default:
      return '대기';
  }
});

const statusDotClass = computed<string>(() => {
  switch (connectionState.value) {
    case 'connected':
      return 'bg-status-active';
    case 'connecting':
      return 'bg-status-wait animate-pulse';
    case 'error':
      return 'bg-status-blocked';
    case 'closed':
    case 'idle':
    default:
      return 'bg-status-idle';
  }
});

const canSendControlInput = computed<boolean>(
  () => connectionState.value === 'connected' && controlMode.value === 'control',
);

const canRefitActive = computed<boolean>(
  () => connectionState.value === 'connected' && controlMode.value === 'control',
);

function hasUnreadForSession(sid: string): boolean {
  return Boolean(runtimeMeta[sid]?.hasUnread);
}

function syncRuntimeMeta(runtime: TerminalSessionRuntime): void {
  runtimeMeta[runtime.sessionId] = {
    connectionState: runtime.connectionState,
    cols: runtime.cols,
    rows: runtime.rows,
    errorCode: runtime.errorCode,
    bannerMessage: runtime.bannerMessage,
    hasUnread: runtime.hasUnread,
  };
}

function applyDrawerSizeCssVars(): void {
  const el = drawerRef.value;
  if (!el) {
    return;
  }
  el.style.setProperty('--terminal-drawer-height', `${bottomSizePct.value}%`);
  el.style.setProperty('--terminal-drawer-width', `${rightSizePct.value}%`);
}

function setSessionContainerRef(sid: string, el: HTMLElement | null): void {
  if (el) {
    containerEls.set(sid, el);
    const rt = runtimes.get(sid);
    if (rt) {
      rt.containerEl = el;
    }
  } else {
    containerEls.delete(sid);
  }
}

function sendClientFrame(runtime: TerminalSessionRuntime, frame: TerminalClientFrame): void {
  if (!runtime.socket || runtime.socket.readyState !== WebSocket.OPEN) {
    return;
  }
  runtime.socket.send(JSON.stringify(frame));
}

function encodeBytesBase64(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.length; i += 1) {
    binary += String.fromCharCode(bytes[i]!);
  }
  return btoa(binary);
}

function sendRawInputForSession(sid: string, data: string): void {
  if (controlMode.value !== 'control' || data === '') {
    return;
  }
  const runtime = runtimes.get(sid);
  if (!runtime || runtime.connectionState !== 'connected') {
    return;
  }
  const bytes = new TextEncoder().encode(data);
  if (bytes.length <= MAX_INPUT_CHUNK_BYTES) {
    sendClientFrame(runtime, {
      type: 'input',
      data: encodeBase64Utf8(data),
    });
    return;
  }
  let offset = 0;
  while (offset < bytes.length) {
    let end = Math.min(offset + MAX_INPUT_CHUNK_BYTES, bytes.length);
    if (end < bytes.length) {
      while (end > offset && (bytes[end]! & 0xc0) === 0x80) {
        end -= 1;
      }
      if (end === offset) {
        end = Math.min(offset + MAX_INPUT_CHUNK_BYTES, bytes.length);
      }
    }
    sendClientFrame(runtime, {
      type: 'input',
      data: encodeBytesBase64(bytes.subarray(offset, end)),
    });
    offset = end;
  }
}

function handleSendCtrlC(): void {
  const sid = props.sessionId?.trim() ?? '';
  if (!sid || !canSendControlInput.value) {
    return;
  }
  sendRawInputForSession(sid, '\x03');
  runtimes.get(sid)?.terminal?.focus();
}

function syncWebFitSize(sid: string): void {
  if (!props.open || sid !== props.sessionId || controlMode.value !== 'control') {
    return;
  }
  const runtime = runtimes.get(sid);
  if (
    !runtime ||
    runtime.connectionState !== 'connected' ||
    !runtime.fitAddon ||
    !runtime.terminal ||
    !runtime.containerEl
  ) {
    return;
  }
  if (runtime.containerEl.clientWidth <= 0 || runtime.containerEl.clientHeight <= 0) {
    return;
  }
  try {
    runtime.fitAddon.fit();
    const nextCols = runtime.terminal.cols;
    const nextRows = runtime.terminal.rows;
    if (nextCols > 0 && nextRows > 0) {
      runtime.cols = nextCols;
      runtime.rows = nextRows;
      syncRuntimeMeta(runtime);
      sendClientFrame(runtime, {
        type: 'resize',
        cols: nextCols,
        rows: nextRows,
      });
    }
  } catch {
    // Ignore fit errors when container is hidden or zero-sized.
  }
}

function syncActiveWebFitSize(): void {
  const sid = props.sessionId?.trim() ?? '';
  if (!sid) {
    return;
  }
  syncWebFitSize(sid);
}

function clearDragFitTimer(): void {
  if (dragFitTimer !== null) {
    clearTimeout(dragFitTimer);
    dragFitTimer = null;
  }
}

function scheduleThrottledFit(): void {
  if (controlMode.value !== 'control' || dragFitTimer !== null) {
    return;
  }
  dragFitTimer = setTimeout(() => {
    dragFitTimer = null;
    syncActiveWebFitSize();
  }, DRAG_FIT_THROTTLE_MS);
}

function setDockSizeForAxis(axis: TerminalDockPosition, pct: number, persist: boolean): void {
  const clamped = clampPctRange(pct);
  if (axis === 'right') {
    rightSizePct.value = clamped;
  } else {
    bottomSizePct.value = clamped;
  }
  applyDrawerSizeCssVars();
  if (persist) {
    persistDockSize(axis, clamped);
  }
}

function handleResizePointerMove(event: PointerEvent): void {
  if (!isDragging.value || isFullscreen.value) {
    return;
  }
  const parentRect = drawerRef.value?.parentElement?.getBoundingClientRect();
  if (!parentRect) {
    return;
  }
  const axis = effectiveDockPosition.value;
  if (axis === 'right') {
    if (parentRect.width <= 0) {
      return;
    }
    const rawPct = ((parentRect.right - event.clientX) / parentRect.width) * 100;
    const nextPct = clampDockPct(rawPct, parentRect.width, 'right');
    rightSizePct.value = nextPct;
  } else {
    if (parentRect.height <= 0) {
      return;
    }
    const rawPct = ((parentRect.bottom - event.clientY) / parentRect.height) * 100;
    const nextPct = clampDockPct(rawPct, parentRect.height, 'bottom');
    bottomSizePct.value = nextPct;
  }
  applyDrawerSizeCssVars();
  scheduleThrottledFit();
}

function stopResizeDrag(): void {
  if (!isDragging.value) {
    return;
  }
  isDragging.value = false;
  globalThis.removeEventListener('pointermove', handleResizePointerMove);
  globalThis.removeEventListener('pointerup', stopResizeDrag);
  globalThis.removeEventListener('pointercancel', stopResizeDrag);
  clearDragFitTimer();
  const axis = effectiveDockPosition.value;
  persistDockSize(axis, axis === 'right' ? rightSizePct.value : bottomSizePct.value);
  void nextTick(() => {
    syncActiveWebFitSize();
  });
}

function handleResizePointerDown(event: PointerEvent): void {
  if (isFullscreen.value) {
    return;
  }
  if (event.button > 0) {
    return;
  }
  event.preventDefault();
  isDragging.value = true;
  globalThis.addEventListener('pointermove', handleResizePointerMove);
  globalThis.addEventListener('pointerup', stopResizeDrag);
  globalThis.addEventListener('pointercancel', stopResizeDrag);
}

function handleResizeDoubleClick(): void {
  if (isFullscreen.value) {
    return;
  }
  const axis = effectiveDockPosition.value;
  setDockSizeForAxis(axis, DEFAULT_DOCK_PCT, true);
  void nextTick(() => {
    syncActiveWebFitSize();
  });
}

function handleResizeKeydown(event: KeyboardEvent): void {
  if (isFullscreen.value) {
    return;
  }
  const axis = effectiveDockPosition.value;
  const current = axis === 'right' ? rightSizePct.value : bottomSizePct.value;
  let next: number | null = null;

  if (event.key === 'Enter' || event.key === 'Home') {
    next = DEFAULT_DOCK_PCT;
  } else if (axis === 'bottom') {
    if (event.key === 'ArrowUp') {
      next = current + KEYBOARD_STEP_PCT;
    } else if (event.key === 'ArrowDown') {
      next = current - KEYBOARD_STEP_PCT;
    }
  } else if (axis === 'right') {
    if (event.key === 'ArrowLeft') {
      next = current + KEYBOARD_STEP_PCT;
    } else if (event.key === 'ArrowRight') {
      next = current - KEYBOARD_STEP_PCT;
    }
  }

  if (next === null) {
    return;
  }
  event.preventDefault();
  setDockSizeForAxis(axis, next, true);
  void nextTick(() => {
    syncActiveWebFitSize();
  });
}

function handleToggleControlMode(): void {
  const next: TerminalControlMode = controlMode.value === 'control' ? 'watch' : 'control';
  controlMode.value = next;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(CONTROL_MODE_STORAGE_KEY, next);
    }
  } catch {
    // Ignore storage write failures in restricted environments.
  }
  if (next === 'control') {
    const sid = props.sessionId?.trim() ?? '';
    if (sid) {
      runtimes.get(sid)?.terminal?.focus();
    }
    void nextTick(() => {
      syncActiveWebFitSize();
    });
  }
}

function handleToggleDockPosition(): void {
  const next: TerminalDockPosition = effectiveDockPosition.value === 'right' ? 'bottom' : 'right';
  if (isFullscreen.value) {
    isFullscreen.value = false;
  }
  emit('changeDockPosition', next);
  void nextTick(() => {
    applyDrawerSizeCssVars();
    syncActiveWebFitSize();
  });
}

function handleToggleFullscreen(): void {
  isFullscreen.value = !isFullscreen.value;
  void nextTick(() => {
    applyDrawerSizeCssVars();
    syncActiveWebFitSize();
  });
}

function handleFocusTerminalCanvas(): void {
  const sid = props.sessionId?.trim() ?? '';
  if (!sid) {
    return;
  }
  runtimes.get(sid)?.terminal?.focus();
}

function applyThemeToAllRuntimes(): void {
  const theme = readTerminalTheme();
  for (const runtime of runtimes.values()) {
    if (runtime.terminal) {
      runtime.terminal.options.theme = theme;
    }
  }
}

function closeRuntimeSocket(runtime: TerminalSessionRuntime): void {
  if (runtime.socket) {
    const sock = runtime.socket;
    runtime.socket = null;
    sock.onopen = null;
    sock.onmessage = null;
    sock.onerror = null;
    sock.onclose = null;
    try {
      sock.close();
    } catch {
      // Ignore close errors on already-closed sockets.
    }
  }
}

function disposeSessionRuntime(sid: string, removeFromMounted: boolean): void {
  const runtime = runtimes.get(sid);
  if (runtime) {
    runtime.connectGen += 1;
    closeRuntimeSocket(runtime);
    if (runtime.resizeObserver) {
      runtime.resizeObserver.disconnect();
      runtime.resizeObserver = null;
    }
    if (runtime.terminal) {
      runtime.terminal.dispose();
      runtime.terminal = null;
    }
    runtime.fitAddon = null;
    runtime.containerEl = null;
    runtimes.delete(sid);
  }
  delete runtimeMeta[sid];
  if (removeFromMounted) {
    mountedSessionIds.value = mountedSessionIds.value.filter((id) => id !== sid);
    containerEls.delete(sid);
  }
}

function disposeAllRuntimes(): void {
  const ids = Array.from(runtimes.keys());
  for (const sid of ids) {
    disposeSessionRuntime(sid, false);
  }
  mountedSessionIds.value = [];
  containerEls.clear();
  for (const key of Object.keys(runtimeMeta)) {
    delete runtimeMeta[key];
  }
}

async function connectSessionRuntime(sid: string): Promise<void> {
  if (!props.open || sid === '') {
    return;
  }

  disposeSessionRuntime(sid, false);

  if (!mountedSessionIds.value.includes(sid)) {
    mountedSessionIds.value = [...mountedSessionIds.value, sid];
  }

  globalConnectSeq += 1;
  const currentGen = globalConnectSeq;
  const runtime: TerminalSessionRuntime = {
    sessionId: sid,
    socket: null,
    terminal: null,
    fitAddon: null,
    resizeObserver: null,
    containerEl: null,
    connectGen: currentGen,
    connectionState: 'connecting',
    cols: 80,
    rows: 24,
    errorCode: null,
    bannerMessage: null,
    hasUnread: false,
    armedForUnread: false,
  };
  runtimes.set(sid, runtime);
  syncRuntimeMeta(runtime);

  await nextTick();
  if (runtimes.get(sid) !== runtime || runtime.connectGen !== currentGen || !props.open) {
    return;
  }

  const container = containerEls.get(sid) ?? null;
  if (!container) {
    runtime.connectionState = 'error';
    runtime.bannerMessage = '터미널 컨테이너를 초기화할 수 없습니다.';
    syncRuntimeMeta(runtime);
    return;
  }
  runtime.containerEl = container;

  let modules;
  try {
    modules = await loadXtermModules();
  } catch {
    if (runtimes.get(sid) !== runtime || runtime.connectGen !== currentGen) {
      return;
    }
    runtime.connectionState = 'error';
    runtime.bannerMessage = 'xterm.js 모듈을 불러오지 못했습니다.';
    syncRuntimeMeta(runtime);
    return;
  }

  if (runtimes.get(sid) !== runtime || runtime.connectGen !== currentGen || !props.open) {
    return;
  }

  const term = new modules.Terminal({
    cols: runtime.cols,
    rows: runtime.rows,
    cursorBlink: true,
    convertEol: false,
    scrollback: 5000,
    fontSize: 13,
    fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    theme: readTerminalTheme(),
  });
  const fitAddon = new modules.FitAddon();
  term.loadAddon(fitAddon);
  term.open(container);
  term.onData((data: string) => {
    sendRawInputForSession(sid, data);
  });

  runtime.terminal = term;
  runtime.fitAddon = fitAddon;

  if (typeof ResizeObserver !== 'undefined') {
    const observer = new ResizeObserver(() => {
      syncWebFitSize(sid);
    });
    observer.observe(container);
    runtime.resizeObserver = observer;
  }

  const wsUrl = buildTerminalWebSocketUrl(sid, props.vaultId);
  let ws: WebSocket;
  try {
    ws = new WebSocket(wsUrl);
  } catch {
    runtime.connectionState = 'error';
    runtime.bannerMessage = '터미널 WebSocket 연결을 생성하지 못했습니다.';
    syncRuntimeMeta(runtime);
    return;
  }

  runtime.socket = ws;

  ws.onmessage = (event: MessageEvent) => {
    if (
      runtimes.get(sid) !== runtime ||
      runtime.connectGen !== currentGen ||
      typeof event.data !== 'string'
    ) {
      return;
    }
    const frame = parseTerminalServerFrame(event.data);
    if (!frame) {
      return;
    }
    switch (frame.type) {
      case 'ready':
        runtime.connectionState = 'connected';
        runtime.errorCode = null;
        runtime.bannerMessage = null;
        runtime.cols = frame.cols;
        runtime.rows = frame.rows;
        runtime.terminal?.resize(frame.cols, frame.rows);
        syncRuntimeMeta(runtime);
        if (controlMode.value === 'control' && props.open && sid === props.sessionId) {
          syncWebFitSize(sid);
        }
        break;
      case 'output':
        if (runtime.terminal && frame.data !== '') {
          try {
            const decoded = decodeBase64ToBytes(frame.data);
            if (decoded.length > 0) {
              runtime.terminal.write(decoded);
              if (sid !== props.sessionId && runtime.armedForUnread && !runtime.hasUnread) {
                runtime.hasUnread = true;
                syncRuntimeMeta(runtime);
              }
            }
          } catch {
            // Ignore malformed base64 chunk.
          }
        }
        break;
      case 'size':
        runtime.cols = frame.cols;
        runtime.rows = frame.rows;
        runtime.terminal?.resize(frame.cols, frame.rows);
        syncRuntimeMeta(runtime);
        break;
      case 'exit':
        runtime.connectionState = 'closed';
        runtime.bannerMessage = '세션이 종료되었습니다. 마지막 터미널 화면이 유지됩니다.';
        syncRuntimeMeta(runtime);
        break;
      case 'error':
        runtime.connectionState = 'error';
        runtime.errorCode = frame.code ?? 'error';
        if (frame.code === 'unsupported_launcher') {
          runtime.bannerMessage =
            '구버전 guard 런처로 실행된 세션입니다. 세션을 재시작하면 실시간 웹 터미널을 사용할 수 있습니다.';
        } else {
          runtime.bannerMessage = frame.message ?? '세션 터미널 연결 중 오류가 발생했습니다.';
        }
        syncRuntimeMeta(runtime);
        break;
    }
  };

  ws.onerror = () => {
    if (runtimes.get(sid) !== runtime || runtime.connectGen !== currentGen) {
      return;
    }
    if (runtime.connectionState !== 'error') {
      runtime.connectionState = 'error';
      runtime.bannerMessage = '터미널 WebSocket 연결에 실패했습니다.';
      syncRuntimeMeta(runtime);
    }
  };

  ws.onclose = () => {
    if (runtimes.get(sid) !== runtime || runtime.connectGen !== currentGen) {
      return;
    }
    runtime.socket = null;
    if (runtime.connectionState !== 'error' && runtime.connectionState !== 'closed') {
      runtime.connectionState = 'closed';
      runtime.bannerMessage = '연결이 종료되었습니다.';
      syncRuntimeMeta(runtime);
    }
  };
}

function activateOrConnectSession(sid: string): void {
  if (!props.open || sid === '') {
    return;
  }
  const existing = runtimes.get(sid);
  if (!existing) {
    void connectSessionRuntime(sid);
    return;
  }
  if (existing.hasUnread) {
    existing.hasUnread = false;
    syncRuntimeMeta(existing);
  }
  void nextTick(() => {
    if (existing.terminal && typeof existing.terminal.refresh === 'function' && existing.terminal.rows > 0) {
      existing.terminal.refresh(0, existing.terminal.rows - 1);
    }
    if (controlMode.value === 'control' && existing.connectionState === 'connected') {
      syncWebFitSize(sid);
    }
  });
}

function handleReconnect(): void {
  const sid = props.sessionId?.trim() ?? '';
  if (!sid || !props.open) {
    return;
  }
  void connectSessionRuntime(sid);
}

function handleSelectTab(sessionId: string): void {
  if (sessionId === props.sessionId) {
    return;
  }
  emit('selectSession', sessionId);
}

function handleOpenSessionDetail(sessionId: string): void {
  if (isFullscreen.value) {
    isFullscreen.value = false;
  }
  emit('openSessionDetail', sessionId);
}

function handleKeydown(event: KeyboardEvent): void {
  if (!props.open || event.key !== 'Escape') {
    return;
  }
  if (controlMode.value === 'watch') {
    emit('close');
  }
}

function sessionTabDotClass(sess: SessionView): string {
  if (sess.paused || sess.state === 'PAUSED') {
    return 'bg-status-wait';
  }
  if (isSessionWorking(sess)) {
    return 'bg-status-active';
  }
  return 'bg-status-idle';
}

watch(
  [() => props.open, () => props.sessionId, () => props.vaultId],
  ([nextOpen, nextSessionId, nextVaultId], [prevOpen, prevSessionId, prevVaultId]) => {
    const vaultChanged =
      prevVaultId !== undefined &&
      nextVaultId !== prevVaultId &&
      (prevVaultId !== null || Boolean(prevOpen));

    if (vaultChanged) {
      controlMode.value = 'watch';
      disposeAllRuntimes();
    }

    if (!nextOpen) {
      stopResizeDrag();
      disposeAllRuntimes();
      return;
    }

    const reopened = prevOpen === false && nextOpen === true;
    if (reopened) {
      isFullscreen.value = false;
    }

    const prevSid = prevSessionId?.trim() ?? '';
    const nextSid = nextSessionId?.trim() ?? '';

    if (prevOpen && prevSid !== '' && prevSid !== nextSid) {
      const prevRuntime = runtimes.get(prevSid);
      if (prevRuntime && prevRuntime.connectionState === 'connected') {
        prevRuntime.armedForUnread = true;
      }
    }

    void nextTick(() => {
      applyDrawerSizeCssVars();
    });

    if (nextSid !== '') {
      activateOrConnectSession(nextSid);
    }
  },
  { immediate: true },
);

watch(
  () => props.sessions,
  (sessions) => {
    if (!props.open) {
      return;
    }
    const activeIds = new Set(sessions.map((s) => s.id));
    const currentSid = props.sessionId?.trim() ?? '';
    for (const [sid, runtime] of runtimes.entries()) {
      if (
        sid !== currentSid &&
        !activeIds.has(sid) &&
        (runtime.connectionState === 'closed' || runtime.connectionState === 'error')
      ) {
        disposeSessionRuntime(sid, true);
      }
    }
  },
);

watch(
  () => props.dockPosition,
  () => {
    if (!props.open) {
      return;
    }
    void nextTick(() => {
      applyDrawerSizeCssVars();
      syncActiveWebFitSize();
    });
  },
);

watch(
  () => props.theme,
  () => {
    applyThemeToAllRuntimes();
  },
);

onMounted(() => {
  globalThis.addEventListener('keydown', handleKeydown);
  if (typeof MutationObserver !== 'undefined' && typeof document !== 'undefined' && document.documentElement) {
    themeObserver = new MutationObserver(() => {
      applyThemeToAllRuntimes();
    });
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    });
  }
  applyDrawerSizeCssVars();
});

onBeforeUnmount(() => {
  globalThis.removeEventListener('keydown', handleKeydown);
  stopResizeDrag();
  clearDragFitTimer();
  if (themeObserver) {
    themeObserver.disconnect();
    themeObserver = null;
  }
  disposeAllRuntimes();
});
</script>

<template>
  <section
    v-if="open"
    ref="drawerRef"
    role="region"
    aria-label="실시간 세션 웹 터미널"
    class="flex bg-surface"
    :class="[drawerLayoutClass, drawerBorderClass, isDragging ? 'select-none' : '']"
  >
    <!-- Split-Dock Resize Handle (Hidden in Fullscreen) -->
    <div
      v-if="!isFullscreen"
      role="separator"
      tabindex="0"
      data-testid="terminal-resize-handle"
      aria-label="터미널 크기 조절"
      :aria-orientation="isRightDocked ? 'vertical' : 'horizontal'"
      :aria-valuemin="MIN_DOCK_PCT"
      :aria-valuemax="MAX_DOCK_PCT"
      :aria-valuenow="currentDockSizePct"
      title="드래그하여 크기 조절 (더블클릭 시 50% 복원)"
      class="group flex shrink-0 select-none items-center justify-center transition-colors focus-visible:bg-status-info focus-visible:outline-none"
      :class="[
        isRightDocked ? 'h-full w-1.5 cursor-col-resize' : 'h-1.5 w-full cursor-row-resize',
        isDragging ? 'bg-status-info' : 'bg-transparent hover:bg-status-info',
      ]"
      @pointerdown="handleResizePointerDown"
      @dblclick="handleResizeDoubleClick"
      @keydown="handleResizeKeydown"
    >
      <span
        aria-hidden="true"
        class="rounded-badge transition-colors"
        :class="[
          isRightDocked ? 'h-8 w-0.5' : 'h-0.5 w-8',
          isDragging
            ? 'bg-fg-on-accent'
            : 'bg-border-strong group-hover:bg-fg-on-accent group-focus-visible:bg-fg-on-accent',
        ]"
      />
    </div>

    <!-- Main Terminal Drawer Content -->
    <div class="flex min-h-0 min-w-0 flex-1 flex-col">
      <!-- Adaptive Header: Bottom Dock / Fullscreen (1-Row Slim) -->
      <header
        v-if="!isRightDocked"
        class="flex items-center justify-between gap-2 border-b border-border-subtle bg-surface-subtle px-2.5 py-1"
      >
        <div class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
          <span
            class="inline-flex shrink-0 items-center pr-0.5 text-status-info"
            aria-hidden="true"
          >
            <Terminal class="h-3.5 w-3.5" />
          </span>
          <button
            v-for="sess in sessions"
            :key="sess.id"
            type="button"
            class="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-control border px-2 py-0.5 font-mono text-code transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              sess.id === sessionId
                ? 'border-border-strong bg-surface font-semibold text-fg-primary shadow-xs'
                : 'border-transparent bg-transparent text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
            "
            :aria-pressed="sess.id === sessionId"
            @click="handleSelectTab(sess.id)"
          >
            <span
              class="h-2 w-2 shrink-0 rounded-badge"
              :class="sessionTabDotClass(sess)"
            />
            <span>{{ sessionLabels.get(sess.id) ?? sess.mode.toUpperCase() }}</span>
            <span class="text-fg-muted">{{ sess.id.slice(0, 6) }}</span>
            <span
              v-if="hasUnreadForSession(sess.id)"
              data-testid="terminal-unread-dot"
              title="새 출력 수신"
              aria-label="새 출력 있음"
              class="h-1.5 w-1.5 shrink-0 rounded-badge bg-status-info"
            />
          </button>
          <span
            v-if="sessions.length === 0 && sessionId"
            class="rounded-control border border-border-subtle bg-surface px-2 py-0.5 font-mono text-code text-fg-primary"
          >
            {{ sessionId.slice(0, 8) }}
          </span>
        </div>

        <div class="flex shrink-0 items-center gap-1.5">
          <!-- Connection Dot & Cols×Rows -->
          <span
            class="h-2 w-2 shrink-0 rounded-badge"
            :class="statusDotClass"
            :title="statusLabel"
            :aria-label="statusLabel"
          />
          <button
            v-if="canRefitActive"
            type="button"
            data-testid="terminal-size-badge"
            class="cursor-pointer rounded-tag px-1 py-0.5 font-mono text-code text-fg-muted transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            title="현재 웹 터미널 크기에 다시 맞춤"
            @click="syncActiveWebFitSize"
          >
            {{ cols }}×{{ rows }}
          </button>
          <span
            v-else
            data-testid="terminal-size-badge"
            class="px-1 font-mono text-code text-fg-muted"
          >
            {{ cols }}×{{ rows }}
          </span>

          <!-- Single Control / Watch Pill Toggle -->
          <button
            type="button"
            data-testid="terminal-control-toggle"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              controlMode === 'control'
                ? 'border-status-info-border bg-status-info-bg text-status-info'
                : 'border-border-subtle bg-surface-active text-fg-primary'
            "
            :aria-pressed="controlMode === 'control'"
            :title="
              controlMode === 'control'
                ? '직접 제어 활성 — 클릭하여 관전 모드로 전환 (Esc는 터미널로 전달)'
                : '관전 모드 활성 — 클릭하여 직접 제어 모드로 전환 (Esc로 닫기)'
            "
            @click="handleToggleControlMode"
          >
            <Keyboard
              v-if="controlMode === 'control'"
              class="h-3.5 w-3.5"
            />
            <Eye
              v-else
              class="h-3.5 w-3.5"
            />
            <span>{{ controlMode === 'control' ? '제어' : '관전' }}</span>
          </button>

          <!-- Ctrl+C Button -->
          <button
            type="button"
            class="inline-flex cursor-pointer items-center rounded-control border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-blocked transition-opacity hover:opacity-85 disabled:cursor-not-allowed disabled:opacity-45 focus-visible:outline-2 focus-visible:outline-focus-ring"
            :disabled="!canSendControlInput"
            :title="
              controlMode === 'watch'
                ? '직접 제어 모드에서 Ctrl+C를 전송할 수 있습니다'
                : '실행 중인 프로세스에 Ctrl+C 인터럽트를 전송합니다'
            "
            @click="handleSendCtrlC"
          >
            <span>Ctrl+C</span>
          </button>

          <span
            class="h-3.5 w-px shrink-0 bg-border-subtle"
            aria-hidden="true"
          />

          <!-- Single Dock Position Toggle -->
          <button
            type="button"
            data-testid="terminal-dock-toggle"
            :aria-label="effectiveDockPosition === 'right' ? '하단 분할로 전환' : '우측 분할로 전환'"
            :title="effectiveDockPosition === 'right' ? '하단 분할로 전환' : '우측 분할로 전환'"
            class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="handleToggleDockPosition"
          >
            <PanelBottom
              v-if="effectiveDockPosition === 'right'"
              class="h-3.5 w-3.5"
            />
            <PanelRight
              v-else
              class="h-3.5 w-3.5"
            />
          </button>

          <!-- Fullscreen Toggle -->
          <button
            type="button"
            data-testid="terminal-fullscreen-toggle"
            aria-label="전체 화면 전환"
            :aria-pressed="isFullscreen"
            :title="isFullscreen ? '분할 화면으로 복귀' : '전체 화면으로 확대'"
            class="cursor-pointer rounded-control p-1 transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              isFullscreen
                ? 'bg-surface-active text-fg-primary'
                : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
            "
            @click="handleToggleFullscreen"
          >
            <Minimize2
              v-if="isFullscreen"
              class="h-3.5 w-3.5"
            />
            <Maximize2
              v-else
              class="h-3.5 w-3.5"
            />
          </button>

          <!-- Reconnect Button -->
          <button
            type="button"
            aria-label="재연결"
            title="터미널 재연결"
            class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="handleReconnect"
          >
            <RefreshCw class="h-3.5 w-3.5" />
          </button>

          <!-- Session Detail Link -->
          <button
            v-if="activeSession"
            type="button"
            aria-label="세션 상세"
            title="세션 상세"
            class="cursor-pointer rounded-control p-1 text-status-info transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="handleOpenSessionDetail(activeSession.id)"
          >
            <ExternalLink class="h-3.5 w-3.5" />
          </button>

          <!-- Pinned Close Button -->
          <button
            type="button"
            aria-label="터미널 닫기"
            title="터미널 닫기"
            class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>
      </header>

      <!-- Adaptive Header: Right Dock (Compact 2-Row Fixed) -->
      <header
        v-else
        class="flex flex-col border-b border-border-subtle"
      >
        <!-- Row 1: Session Tabs (overflow-x-auto) + Pinned Top-Right Close -->
        <div class="flex items-center justify-between gap-1.5 border-b border-border-subtle bg-surface-subtle px-2 py-1">
          <div class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
            <span
              class="inline-flex shrink-0 items-center pr-0.5 text-status-info"
              aria-hidden="true"
            >
              <Terminal class="h-3.5 w-3.5" />
            </span>
            <button
              v-for="sess in sessions"
              :key="sess.id"
              type="button"
              class="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-control border px-2 py-0.5 font-mono text-code transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
              :class="
                sess.id === sessionId
                  ? 'border-border-strong bg-surface font-semibold text-fg-primary shadow-xs'
                  : 'border-transparent bg-transparent text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
              "
              :aria-pressed="sess.id === sessionId"
              @click="handleSelectTab(sess.id)"
            >
              <span
                class="h-2 w-2 shrink-0 rounded-badge"
                :class="sessionTabDotClass(sess)"
              />
              <span>{{ sessionLabels.get(sess.id) ?? sess.mode.toUpperCase() }}</span>
              <span class="text-fg-muted">{{ sess.id.slice(0, 6) }}</span>
              <span
                v-if="hasUnreadForSession(sess.id)"
                data-testid="terminal-unread-dot"
                title="새 출력 수신"
                aria-label="새 출력 있음"
                class="h-1.5 w-1.5 shrink-0 rounded-badge bg-status-info"
              />
            </button>
            <span
              v-if="sessions.length === 0 && sessionId"
              class="rounded-control border border-border-subtle bg-surface px-2 py-0.5 font-mono text-code text-fg-primary"
            >
              {{ sessionId.slice(0, 8) }}
            </span>
          </div>

          <button
            type="button"
            aria-label="터미널 닫기"
            title="터미널 닫기"
            class="shrink-0 cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <!-- Row 2: Status & Input Control (Left) + Layout & Utility Actions (Right) -->
        <div class="flex items-center justify-between gap-1.5 bg-canvas px-2 py-1">
          <div class="flex min-w-0 items-center gap-1.5">
            <span
              class="h-2 w-2 shrink-0 rounded-badge"
              :class="statusDotClass"
              :title="statusLabel"
              :aria-label="statusLabel"
            />
            <button
              v-if="canRefitActive"
              type="button"
              data-testid="terminal-size-badge"
              class="cursor-pointer rounded-tag px-1 py-0.5 font-mono text-code text-fg-muted transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              title="현재 웹 터미널 크기에 다시 맞춤"
              @click="syncActiveWebFitSize"
            >
              {{ cols }}×{{ rows }}
            </button>
            <span
              v-else
              data-testid="terminal-size-badge"
              class="px-1 font-mono text-code text-fg-muted"
            >
              {{ cols }}×{{ rows }}
            </span>

            <button
              type="button"
              data-testid="terminal-control-toggle"
              class="inline-flex cursor-pointer items-center gap-1 rounded-control border px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
              :class="
                controlMode === 'control'
                  ? 'border-status-info-border bg-status-info-bg text-status-info'
                  : 'border-border-subtle bg-surface-active text-fg-primary'
              "
              :aria-pressed="controlMode === 'control'"
              :title="
                controlMode === 'control'
                  ? '직접 제어 활성 — 클릭하여 관전 모드로 전환 (Esc는 터미널로 전달)'
                  : '관전 모드 활성 — 클릭하여 직접 제어 모드로 전환 (Esc로 닫기)'
              "
              @click="handleToggleControlMode"
            >
              <Keyboard
                v-if="controlMode === 'control'"
                class="h-3.5 w-3.5"
              />
              <Eye
                v-else
                class="h-3.5 w-3.5"
              />
              <span>{{ controlMode === 'control' ? '제어' : '관전' }}</span>
            </button>

            <button
              type="button"
              class="inline-flex cursor-pointer items-center rounded-control border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-blocked transition-opacity hover:opacity-85 disabled:cursor-not-allowed disabled:opacity-45 focus-visible:outline-2 focus-visible:outline-focus-ring"
              :disabled="!canSendControlInput"
              :title="
                controlMode === 'watch'
                  ? '직접 제어 모드에서 Ctrl+C를 전송할 수 있습니다'
                  : '실행 중인 프로세스에 Ctrl+C 인터럽트를 전송합니다'
              "
              @click="handleSendCtrlC"
            >
              <span>Ctrl+C</span>
            </button>
          </div>

          <div class="flex shrink-0 items-center gap-1">
            <button
              type="button"
              data-testid="terminal-dock-toggle"
              aria-label="하단 분할로 전환"
              title="하단 분할로 전환"
              class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="handleToggleDockPosition"
            >
              <PanelBottom class="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              data-testid="terminal-fullscreen-toggle"
              aria-label="전체 화면 전환"
              :aria-pressed="isFullscreen"
              title="전체 화면으로 확대"
              class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="handleToggleFullscreen"
            >
              <Maximize2 class="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              aria-label="재연결"
              title="터미널 재연결"
              class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="handleReconnect"
            >
              <RefreshCw class="h-3.5 w-3.5" />
            </button>

            <button
              v-if="activeSession"
              type="button"
              aria-label="세션 상세"
              title="세션 상세"
              class="cursor-pointer rounded-control p-1 text-status-info transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="handleOpenSessionDetail(activeSession.id)"
            >
              <ExternalLink class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </header>

      <!-- Connecting / Error / Closed Status Banner (Active Session) -->
      <div
        v-if="connectionState === 'connecting'"
        role="status"
        class="flex items-center gap-2 border-b border-border-subtle bg-surface-subtle px-4 py-1.5 text-code text-fg-secondary"
      >
        <span>세션 터미널에 연결하는 중...</span>
      </div>
      <div
        v-else-if="bannerMessage"
        role="status"
        class="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-meta"
        :class="
          errorCode === 'unsupported_launcher' || connectionState === 'closed'
            ? 'border-status-wait-border bg-status-wait-bg text-status-wait'
            : 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
        "
      >
        <span class="inline-flex items-center gap-1.5">
          <AlertTriangle class="h-4 w-4 shrink-0" />
          <span>{{ bannerMessage }}</span>
        </span>
        <button
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-strong bg-surface px-2.5 py-0.5 text-code font-medium text-fg-primary transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
          @click="handleReconnect"
        >
          <RefreshCw class="h-3 w-3" />
          <span>재연결</span>
        </button>
      </div>

      <!-- Multi-Instance Keep-Alive xterm.js Canvas Containers (Always High-Contrast Dark Palette) -->
      <div
        class="min-h-0 flex-1 overflow-auto bg-terminal-bg p-2"
        @click="handleFocusTerminalCanvas"
      >
        <div
          v-for="sid in mountedSessionIds"
          v-show="sid === sessionId"
          :key="sid"
          :ref="(el) => setSessionContainerRef(sid, el as HTMLElement | null)"
          data-testid="terminal-canvas"
          :data-session-id="sid"
          class="h-full w-full"
        />
      </div>
    </div>
  </section>
</template>
