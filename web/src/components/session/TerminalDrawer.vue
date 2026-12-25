<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { Terminal as XtermTerminal } from '@xterm/xterm';
import type { FitAddon as XtermFitAddon } from '@xterm/addon-fit';
import {
  AlertTriangle,
  Eye,
  ExternalLink,
  Keyboard,
  Maximize2,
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

type DrawerHeightPreset = 'small' | 'medium' | 'large' | 'full';
type TerminalControlMode = 'watch' | 'control';
type TerminalConnectionState = 'idle' | 'connecting' | 'connected' | 'closed' | 'error';

const HEIGHT_STORAGE_KEY = 'guard-web-terminal-height';
const CONTROL_MODE_STORAGE_KEY = 'guard-web-terminal-control-mode';
const FIT_TO_WEB_STORAGE_KEY = 'guard-web-terminal-fit-to-web';
const MAX_INPUT_CHUNK_BYTES = 16384;

const HEIGHT_OPTIONS: readonly { id: DrawerHeightPreset; label: string }[] = [
  { id: 'small', label: '작게' },
  { id: 'medium', label: '보통' },
  { id: 'large', label: '크게' },
  { id: 'full', label: '전체' },
] as const;

const props = defineProps<TerminalDrawerProps>();
const emit = defineEmits<TerminalDrawerEmits>();

function isValidHeightPreset(raw: string | null): raw is DrawerHeightPreset {
  return raw === 'small' || raw === 'medium' || raw === 'large' || raw === 'full';
}

function readInitialHeightPreset(): DrawerHeightPreset {
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      const saved = globalThis.localStorage.getItem(HEIGHT_STORAGE_KEY);
      if (isValidHeightPreset(saved)) {
        return saved;
      }
    }
  } catch {
    // Fallback to medium when storage is unavailable or restricted.
  }
  return 'medium';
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

function readInitialFitToWeb(): boolean {
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      return globalThis.localStorage.getItem(FIT_TO_WEB_STORAGE_KEY) === 'true';
    }
  } catch {
    // Fallback to false when storage is unavailable or restricted.
  }
  return false;
}

const heightPreset = ref<DrawerHeightPreset>(readInitialHeightPreset());
const controlMode = ref<TerminalControlMode>(readInitialControlMode());
const fitToWeb = ref<boolean>(readInitialFitToWeb());
const connectionState = ref<TerminalConnectionState>('idle');
const cols = ref<number>(80);
const rows = ref<number>(24);
const hostCols = ref<number>(80);
const hostRows = ref<number>(24);
const errorCode = ref<string | null>(null);
const bannerMessage = ref<string | null>(null);
const terminalContainerRef = ref<HTMLElement | null>(null);

let activeSocket: WebSocket | null = null;
let xtermInstance: XtermTerminal | null = null;
let fitAddonInstance: XtermFitAddon | null = null;
let resizeObserver: ResizeObserver | null = null;
let themeObserver: MutationObserver | null = null;
let connectGen = 0;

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

const drawerLayoutClass = computed<string>(() => {
  if (heightPreset.value === 'full') {
    return 'fixed inset-0 z-40 h-full shadow-2xl';
  }
  if (effectiveDockPosition.value === 'right') {
    switch (heightPreset.value) {
      case 'small':
        return 'shrink-0 w-2/5';
      case 'large':
        return 'shrink-0 w-3/5';
      case 'medium':
      default:
        return 'shrink-0 w-1/2';
    }
  }
  switch (heightPreset.value) {
    case 'small':
      return 'shrink-0 h-1/3';
    case 'large':
      return 'shrink-0 h-2/3';
    case 'medium':
    default:
      return 'shrink-0 h-1/2';
  }
});

const drawerBorderClass = computed<string>(() => {
  const isRightDocked =
    heightPreset.value !== 'full' && effectiveDockPosition.value === 'right';
  if (isRightDocked) {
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

function setHeightPreset(next: DrawerHeightPreset): void {
  heightPreset.value = next;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(HEIGHT_STORAGE_KEY, next);
    }
  } catch {
    // Ignore storage write failures in restricted environments.
  }
  if (fitToWeb.value) {
    void nextTick(() => {
      syncWebFitSize();
    });
  }
}

function sendClientFrame(frame: TerminalClientFrame): void {
  if (!activeSocket || activeSocket.readyState !== WebSocket.OPEN) {
    return;
  }
  activeSocket.send(JSON.stringify(frame));
}

function encodeBytesBase64(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.length; i += 1) {
    binary += String.fromCharCode(bytes[i]!);
  }
  return btoa(binary);
}

function sendRawInput(data: string): void {
  if (!canSendControlInput.value || data === '') {
    return;
  }
  const bytes = new TextEncoder().encode(data);
  if (bytes.length <= MAX_INPUT_CHUNK_BYTES) {
    sendClientFrame({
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
    sendClientFrame({
      type: 'input',
      data: encodeBytesBase64(bytes.subarray(offset, end)),
    });
    offset = end;
  }
}

function handleSendCtrlC(): void {
  if (!canSendControlInput.value) {
    return;
  }
  sendRawInput('\x03');
  xtermInstance?.focus();
}

function syncWebFitSize(): void {
  if (!fitToWeb.value || !fitAddonInstance || !xtermInstance) {
    return;
  }
  try {
    fitAddonInstance.fit();
    const nextCols = xtermInstance.cols;
    const nextRows = xtermInstance.rows;
    if (nextCols > 0 && nextRows > 0) {
      cols.value = nextCols;
      rows.value = nextRows;
      sendClientFrame({
        type: 'resize',
        cols: nextCols,
        rows: nextRows,
      });
    }
  } catch {
    // Ignore fit errors when container is hidden or zero-sized.
  }
}

function setFitToWeb(next: boolean): void {
  fitToWeb.value = next;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(FIT_TO_WEB_STORAGE_KEY, String(next));
    }
  } catch {
    // Ignore storage write failures in restricted environments.
  }
  if (next) {
    void nextTick(() => {
      syncWebFitSize();
    });
  } else {
    cols.value = hostCols.value;
    rows.value = hostRows.value;
    if (xtermInstance && hostCols.value > 0 && hostRows.value > 0) {
      xtermInstance.resize(hostCols.value, hostRows.value);
    }
  }
}

function handleToggleFitToWeb(): void {
  setFitToWeb(!fitToWeb.value);
}

function handleSetControlMode(mode: TerminalControlMode): void {
  controlMode.value = mode;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(CONTROL_MODE_STORAGE_KEY, mode);
    }
  } catch {
    // Ignore storage write failures in restricted environments.
  }
  if (mode === 'control') {
    xtermInstance?.focus();
  }
}

function handleFocusTerminalCanvas(): void {
  xtermInstance?.focus();
}

function handleChangeDockPosition(position: TerminalDockPosition): void {
  if (effectiveDockPosition.value === position) {
    return;
  }
  emit('changeDockPosition', position);
  if (fitToWeb.value) {
    void nextTick(() => {
      syncWebFitSize();
    });
  }
}

function applyTerminalTheme(): void {
  if (!xtermInstance) {
    return;
  }
  xtermInstance.options.theme = readTerminalTheme();
}

function closeSocketOnly(): void {
  if (activeSocket) {
    const sock = activeSocket;
    activeSocket = null;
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

function disposeTerminalResources(): void {
  closeSocketOnly();
  if (resizeObserver) {
    resizeObserver.disconnect();
    resizeObserver = null;
  }
  if (themeObserver) {
    themeObserver.disconnect();
    themeObserver = null;
  }
  if (xtermInstance) {
    xtermInstance.dispose();
    xtermInstance = null;
  }
  fitAddonInstance = null;
}

async function connectSession(): Promise<void> {
  const sid = props.sessionId?.trim() ?? '';
  connectGen += 1;
  const currentGen = connectGen;

  disposeTerminalResources();
  errorCode.value = null;
  bannerMessage.value = null;

  if (!props.open || sid === '') {
    connectionState.value = 'idle';
    return;
  }

  connectionState.value = 'connecting';
  await nextTick();
  if (currentGen !== connectGen || !props.open) {
    return;
  }

  const container = terminalContainerRef.value;
  if (!container) {
    connectionState.value = 'error';
    bannerMessage.value = '터미널 컨테이너를 초기화할 수 없습니다.';
    return;
  }

  let modules;
  try {
    modules = await loadXtermModules();
  } catch {
    if (currentGen !== connectGen) {
      return;
    }
    connectionState.value = 'error';
    bannerMessage.value = 'xterm.js 모듈을 불러오지 못했습니다.';
    return;
  }

  if (currentGen !== connectGen || !props.open) {
    return;
  }

  const term = new modules.Terminal({
    cols: cols.value,
    rows: rows.value,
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
    sendRawInput(data);
  });

  xtermInstance = term;
  fitAddonInstance = fitAddon;

  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      if (fitToWeb.value) {
        syncWebFitSize();
      }
    });
    resizeObserver.observe(container);
  }

  if (typeof MutationObserver !== 'undefined' && typeof document !== 'undefined' && document.documentElement) {
    themeObserver = new MutationObserver(() => {
      applyTerminalTheme();
    });
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    });
  }

  const wsUrl = buildTerminalWebSocketUrl(sid, props.vaultId);
  let ws: WebSocket;
  try {
    ws = new WebSocket(wsUrl);
  } catch {
    connectionState.value = 'error';
    bannerMessage.value = '터미널 WebSocket 연결을 생성하지 못했습니다.';
    return;
  }

  activeSocket = ws;

  ws.onmessage = (event: MessageEvent) => {
    if (currentGen !== connectGen || typeof event.data !== 'string') {
      return;
    }
    const frame = parseTerminalServerFrame(event.data);
    if (!frame) {
      return;
    }
    switch (frame.type) {
      case 'ready':
        connectionState.value = 'connected';
        errorCode.value = null;
        bannerMessage.value = null;
        hostCols.value = frame.cols;
        hostRows.value = frame.rows;
        if (fitToWeb.value) {
          syncWebFitSize();
        } else {
          cols.value = frame.cols;
          rows.value = frame.rows;
          if (xtermInstance) {
            xtermInstance.resize(frame.cols, frame.rows);
          }
        }
        break;
      case 'output':
        if (xtermInstance && frame.data !== '') {
          try {
            xtermInstance.write(decodeBase64ToBytes(frame.data));
          } catch {
            // Ignore malformed base64 chunk.
          }
        }
        break;
      case 'size':
        if (!fitToWeb.value) {
          hostCols.value = frame.cols;
          hostRows.value = frame.rows;
          cols.value = frame.cols;
          rows.value = frame.rows;
          if (xtermInstance) {
            xtermInstance.resize(frame.cols, frame.rows);
          }
        }
        break;
      case 'exit':
        connectionState.value = 'closed';
        bannerMessage.value = '세션이 종료되었습니다. 마지막 터미널 화면이 유지됩니다.';
        break;
      case 'error':
        connectionState.value = 'error';
        errorCode.value = frame.code ?? 'error';
        if (frame.code === 'unsupported_launcher') {
          bannerMessage.value =
            '구버전 guard 런처로 실행된 세션입니다. 세션을 재시작하면 실시간 웹 터미널을 사용할 수 있습니다.';
        } else {
          bannerMessage.value = frame.message ?? '세션 터미널 연결 중 오류가 발생했습니다.';
        }
        break;
    }
  };

  ws.onerror = () => {
    if (currentGen !== connectGen) {
      return;
    }
    if (connectionState.value !== 'error') {
      connectionState.value = 'error';
      bannerMessage.value = '터미널 WebSocket 연결에 실패했습니다.';
    }
  };

  ws.onclose = () => {
    if (currentGen !== connectGen) {
      return;
    }
    activeSocket = null;
    if (connectionState.value !== 'error' && connectionState.value !== 'closed') {
      connectionState.value = 'closed';
      bannerMessage.value = '연결이 종료되었습니다.';
    }
  };
}

function handleReconnect(): void {
  void connectSession();
}

function handleSelectTab(sessionId: string): void {
  if (sessionId === props.sessionId) {
    return;
  }
  emit('selectSession', sessionId);
}

function handleOpenSessionDetail(sessionId: string): void {
  if (heightPreset.value === 'full') {
    setHeightPreset('medium');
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
  ([nextOpen, , nextVaultId], [prevOpen, , prevVaultId]) => {
    const vaultChanged =
      prevVaultId !== undefined &&
      nextVaultId !== prevVaultId &&
      (prevVaultId !== null || Boolean(prevOpen));
    if (vaultChanged) {
      controlMode.value = 'watch';
    }
    if (nextOpen) {
      void connectSession();
    } else {
      connectGen += 1;
      disposeTerminalResources();
      connectionState.value = 'idle';
      errorCode.value = null;
      bannerMessage.value = null;
    }
  },
  { immediate: true },
);

watch(
  () => props.dockPosition,
  () => {
    if (props.open && fitToWeb.value) {
      void nextTick(() => {
        syncWebFitSize();
      });
    }
  },
);

watch(
  () => props.theme,
  () => {
    applyTerminalTheme();
  },
);

onMounted(() => {
  globalThis.addEventListener('keydown', handleKeydown);
});

onBeforeUnmount(() => {
  globalThis.removeEventListener('keydown', handleKeydown);
  connectGen += 1;
  disposeTerminalResources();
});
</script>

<template>
  <section
    v-if="open"
    role="region"
    aria-label="실시간 세션 웹 터미널"
    class="flex flex-col bg-surface"
    :class="[drawerLayoutClass, drawerBorderClass]"
  >
    <!-- Row 1: Session Switcher Tabs & Connection Status + Pinned Close -->
    <header class="flex items-center justify-between gap-2 border-b border-border-subtle bg-surface-subtle px-2.5 py-1">
      <div class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        <span class="inline-flex shrink-0 items-center gap-1 pr-1 text-code font-semibold text-fg-secondary">
          <Terminal class="h-3.5 w-3.5 text-status-info" />
          <span>터미널</span>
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
        </button>
        <span
          v-if="sessions.length === 0 && sessionId"
          class="rounded-control border border-border-subtle bg-surface px-2 py-0.5 font-mono text-code text-fg-primary"
        >
          {{ sessionId.slice(0, 8) }}
        </span>
      </div>

      <div class="flex shrink-0 items-center gap-1.5 font-mono text-code">
        <span
          class="inline-flex items-center gap-1 text-fg-secondary"
          :title="statusLabel"
        >
          <span
            class="h-2 w-2 rounded-badge"
            :class="statusDotClass"
          />
          <span class="hidden sm:inline">{{ statusLabel }}</span>
        </span>
        <span class="text-fg-muted">
          {{ cols }}×{{ rows }}
        </span>
        <button
          v-if="connectionState === 'connected' && !fitToWeb && cols > 0 && rows > 0"
          type="button"
          class="inline-flex cursor-pointer items-center rounded-tag border border-status-info-border bg-status-info-bg px-1.5 py-0.5 font-sans text-code font-medium text-status-info transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
          title="웹 터미널 창 크기에 맞게 열/행 동기화"
          @click="setFitToWeb(true)"
        >
          창 맞춤
        </button>
        <button
          v-if="activeSession"
          type="button"
          aria-label="세션 상세"
          title="세션 상세"
          class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-1.5 py-0.5 font-sans text-code font-medium text-status-info transition-colors hover:border-border-strong focus-visible:outline-2 focus-visible:outline-focus-ring"
          @click="handleOpenSessionDetail(activeSession.id)"
        >
          <span class="hidden md:inline">세션 상세</span>
          <ExternalLink class="h-3.5 w-3.5" />
        </button>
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

    <!-- Row 2: Control & Layout Bar -->
    <div class="flex flex-wrap items-center justify-between gap-1.5 border-b border-border-subtle bg-canvas px-2.5 py-1">
      <div class="flex flex-wrap items-center gap-1.5">
        <!-- Control / Watch Mode Toggle -->
        <div
          role="group"
          aria-label="터미널 입력 모드"
          class="inline-flex items-center rounded-control border border-border-subtle bg-surface p-0.5"
        >
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              controlMode === 'control'
                ? 'bg-status-info-bg text-status-info'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="controlMode === 'control'"
            title="키 입력을 세션 PTY로 실시간 전달 (Esc는 터미널로 전달)"
            @click="handleSetControlMode('control')"
          >
            <Keyboard class="h-3.5 w-3.5" />
            <span>직접 제어</span>
          </button>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              controlMode === 'watch'
                ? 'bg-surface-active text-fg-primary'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="controlMode === 'watch'"
            title="읽기 전용 · 키 입력 잠금 (Esc로 닫기)"
            @click="handleSetControlMode('watch')"
          >
            <Eye class="h-3.5 w-3.5" />
            <span>관전 모드</span>
          </button>
        </div>

        <!-- Web Fit Toggle -->
        <button
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-control border px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
          :class="
            fitToWeb
              ? 'border-status-info-border bg-status-info-bg text-status-info'
              : 'border-border-subtle bg-surface text-fg-secondary hover:border-border-strong hover:text-fg-primary'
          "
          :aria-pressed="fitToWeb"
          title="웹 터미널 크기에 맞춰 PTY 열/행 동기화"
          @click="handleToggleFitToWeb"
        >
          <Maximize2 class="h-3.5 w-3.5" />
          <span>웹 크기 맞춤</span>
        </button>

        <!-- Ctrl+C Button -->
        <button
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-blocked-border bg-status-blocked-bg px-2 py-0.5 font-mono text-code font-medium text-status-blocked transition-opacity hover:opacity-85 disabled:cursor-not-allowed disabled:opacity-45 focus-visible:outline-2 focus-visible:outline-focus-ring"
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

      <div class="flex flex-wrap items-center gap-1.5">
        <!-- Dock Position Toggle (Bottom / Right) -->
        <div
          role="group"
          aria-label="터미널 도킹 위치"
          class="inline-flex items-center rounded-control border border-border-subtle bg-surface p-0.5"
        >
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-tag px-1.5 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              effectiveDockPosition === 'bottom'
                ? 'bg-surface-active text-fg-primary'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="effectiveDockPosition === 'bottom'"
            title="하단 분할 도킹"
            @click="handleChangeDockPosition('bottom')"
          >
            <PanelBottom class="h-3.5 w-3.5" />
            <span>하단</span>
          </button>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-tag px-1.5 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              effectiveDockPosition === 'right'
                ? 'bg-surface-active text-fg-primary'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="effectiveDockPosition === 'right'"
            title="우측 분할 도킹"
            @click="handleChangeDockPosition('right')"
          >
            <PanelRight class="h-3.5 w-3.5" />
            <span>우측</span>
          </button>
        </div>

        <!-- 4-Step Size Preset Switcher -->
        <div
          role="group"
          aria-label="터미널 높이"
          class="inline-flex items-center rounded-control border border-border-subtle bg-surface p-0.5"
        >
          <button
            v-for="opt in HEIGHT_OPTIONS"
            :key="opt.id"
            type="button"
            class="cursor-pointer rounded-tag px-1.5 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              heightPreset === opt.id
                ? 'bg-surface-active text-fg-primary'
                : 'text-fg-muted hover:text-fg-primary'
            "
            :aria-pressed="heightPreset === opt.id"
            @click="setHeightPreset(opt.id)"
          >
            {{ opt.label }}
          </button>
        </div>

        <!-- Reconnect Button -->
        <button
          type="button"
          aria-label="재연결"
          title="터미널 재연결"
          class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
          @click="handleReconnect"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">재연결</span>
        </button>
      </div>
    </div>

    <!-- Connecting / Error / Closed Status Banner -->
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

    <!-- xterm.js Canvas Container (Always High-Contrast Dark Palette) -->
    <div
      class="min-h-0 flex-1 overflow-auto bg-terminal-bg p-2"
      @click="handleFocusTerminalCanvas"
    >
      <div
        ref="terminalContainerRef"
        data-testid="terminal-canvas"
        class="h-full w-full"
      />
    </div>
  </section>
</template>
