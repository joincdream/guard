import type { ITheme } from '@xterm/xterm';

export type TerminalServerFrame =
  | { type: 'ready'; cols: number; rows: number }
  | { type: 'output'; data: string }
  | { type: 'size'; cols: number; rows: number }
  | { type: 'exit'; reason?: string }
  | { type: 'error'; code?: string; message?: string };

export type TerminalClientFrame =
  | { type: 'input'; data: string }
  | { type: 'resize'; cols: number; rows: number };

export interface LoadedXtermModules {
  Terminal: typeof import('@xterm/xterm').Terminal;
  FitAddon: typeof import('@xterm/addon-fit').FitAddon;
}

const B64_CHUNK_SIZE = 0x8000;

export function buildTerminalWebSocketUrl(
  sessionId: string,
  vaultId?: string | null,
  loc?: Pick<Location, 'protocol' | 'host'>,
): string {
  const locationObj = loc ?? globalThis.window?.location;
  const protocol = locationObj?.protocol === 'https:' ? 'wss:' : 'ws:';
  const host = locationObj?.host ?? '127.0.0.1:8787';
  const encodedId = encodeURIComponent(sessionId.trim());
  const trimmedVault = vaultId?.trim() ?? '';
  const query = trimmedVault !== '' ? `?vault=${encodeURIComponent(trimmedVault)}` : '';
  return `${protocol}//${host}/api/sessions/${encodedId}/terminal${query}`;
}

export function encodeBase64Utf8(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let binary = '';
  for (let i = 0; i < bytes.length; i += B64_CHUNK_SIZE) {
    const slice = bytes.subarray(i, i + B64_CHUNK_SIZE);
    binary += String.fromCharCode(...slice);
  }
  return btoa(binary);
}

export function decodeBase64ToBytes(b64: string): Uint8Array {
  const binary = atob(b64);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) {
    out[i] = binary.charCodeAt(i);
  }
  return out;
}

export function parseTerminalServerFrame(raw: string): TerminalServerFrame | null {
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') {
      return null;
    }
    const obj = parsed as Record<string, unknown>;
    switch (obj.type) {
      case 'ready':
        return {
          type: 'ready',
          cols: typeof obj.cols === 'number' ? obj.cols : 80,
          rows: typeof obj.rows === 'number' ? obj.rows : 24,
        };
      case 'output':
        if (typeof obj.data !== 'string') {
          return null;
        }
        return { type: 'output', data: obj.data };
      case 'size':
        return {
          type: 'size',
          cols: typeof obj.cols === 'number' ? obj.cols : 80,
          rows: typeof obj.rows === 'number' ? obj.rows : 24,
        };
      case 'exit':
        return {
          type: 'exit',
          reason: typeof obj.reason === 'string' ? obj.reason : undefined,
        };
      case 'error':
        return {
          type: 'error',
          code: typeof obj.code === 'string' ? obj.code : undefined,
          message: typeof obj.message === 'string' ? obj.message : undefined,
        };
      default:
        return null;
    }
  } catch {
    return null;
  }
}

export async function loadXtermModules(): Promise<LoadedXtermModules> {
  const [xtermMod, fitMod] = await Promise.all([
    import('@xterm/xterm'),
    import('@xterm/addon-fit'),
    import('@xterm/xterm/css/xterm.css'),
  ]);
  return {
    Terminal: xtermMod.Terminal,
    FitAddon: fitMod.FitAddon,
  };
}

function readCssVar(style: CSSStyleDeclaration, name: string): string | undefined {
  const val = style.getPropertyValue(name).trim();
  return val !== '' ? val : undefined;
}

export function readTerminalTheme(doc?: Document): ITheme {
  const targetDoc = doc ?? (typeof document !== 'undefined' ? document : undefined);
  if (!targetDoc?.documentElement || typeof getComputedStyle !== 'function') {
    return {};
  }
  const style = getComputedStyle(targetDoc.documentElement);
  const bg = readCssVar(style, '--color-terminal-bg');
  const fg = readCssVar(style, '--color-terminal-fg');
  const cursor = readCssVar(style, '--color-terminal-cursor');
  const selection = readCssVar(style, '--color-terminal-selection');
  const black = readCssVar(style, '--color-terminal-black');
  const red = readCssVar(style, '--color-terminal-red');
  const green = readCssVar(style, '--color-terminal-green');
  const yellow = readCssVar(style, '--color-terminal-yellow');
  const blue = readCssVar(style, '--color-terminal-blue');
  const magenta = readCssVar(style, '--color-terminal-magenta');
  const cyan = readCssVar(style, '--color-terminal-cyan');
  const white = readCssVar(style, '--color-terminal-white');
  const brightBlack = readCssVar(style, '--color-terminal-bright-black');
  const brightRed = readCssVar(style, '--color-terminal-bright-red');
  const brightGreen = readCssVar(style, '--color-terminal-bright-green');
  const brightYellow = readCssVar(style, '--color-terminal-bright-yellow');
  const brightBlue = readCssVar(style, '--color-terminal-bright-blue');
  const brightMagenta = readCssVar(style, '--color-terminal-bright-magenta');
  const brightCyan = readCssVar(style, '--color-terminal-bright-cyan');
  const brightWhite = readCssVar(style, '--color-terminal-bright-white');

  const theme: ITheme = {};
  if (bg) {
    theme.background = bg;
    theme.cursorAccent = bg;
  }
  if (fg) theme.foreground = fg;
  if (cursor) theme.cursor = cursor;
  if (selection) theme.selectionBackground = selection;
  if (black) theme.black = black;
  if (red) theme.red = red;
  if (green) theme.green = green;
  if (yellow) theme.yellow = yellow;
  if (blue) theme.blue = blue;
  if (magenta) theme.magenta = magenta;
  if (cyan) theme.cyan = cyan;
  if (white) theme.white = white;
  if (brightBlack) theme.brightBlack = brightBlack;
  if (brightRed) theme.brightRed = brightRed;
  if (brightGreen) theme.brightGreen = brightGreen;
  if (brightYellow) theme.brightYellow = brightYellow;
  if (brightBlue) theme.brightBlue = brightBlue;
  if (brightMagenta) theme.brightMagenta = brightMagenta;
  if (brightCyan) theme.brightCyan = brightCyan;
  if (brightWhite) theme.brightWhite = brightWhite;
  return theme;
}
