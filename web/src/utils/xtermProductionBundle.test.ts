import { describe, expect, it } from 'vitest';
import { Terminal as AliasedTerminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';

interface NodeFsLike {
  readdirSync: (p: string) => string[];
  readFileSync: ((p: string, enc: 'utf8') => string) & ((p: string) => Uint8Array);
  existsSync: (p: string) => boolean;
}

interface NodePathLike {
  resolve: (...segments: string[]) => string;
  join: (...segments: string[]) => string;
  dirname: (p: string) => string;
}

interface NodeUrlLike {
  fileURLToPath: (u: string) => string;
  pathToFileURL: (p: string) => { href: string };
}

interface XtermLike {
  onData: (cb: (data: string) => void) => { dispose: () => void };
  write: (data: string | Uint8Array, cb?: () => void) => void;
  dispose: () => void;
  buffer: {
    active: {
      length: number;
      getLine: (y: number) => { translateToString: (trimRight?: boolean) => string } | undefined;
    };
  };
}

type XtermCtor = new (opts?: Record<string, unknown>) => XtermLike;

async function loadNodeModules(): Promise<{
  fs: NodeFsLike;
  path: NodePathLike;
  url: NodeUrlLike;
}> {
  const fsMod = 'node:fs';
  const pathMod = 'node:path';
  const urlMod = 'node:url';
  const [fs, path, url] = (await Promise.all([
    import(/* @vite-ignore */ fsMod),
    import(/* @vite-ignore */ pathMod),
    import(/* @vite-ignore */ urlMod),
  ])) as [
    { default?: NodeFsLike } & NodeFsLike,
    { default?: NodePathLike } & NodePathLike,
    NodeUrlLike,
  ];
  return {
    fs: fs.default ?? fs,
    path: path.default ?? path,
    url,
  };
}

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

function bytesContains(haystack: Uint8Array, needle: Uint8Array): boolean {
  if (needle.length === 0) return true;
  if (needle.length > haystack.length) return false;
  outer: for (let i = 0; i <= haystack.length - needle.length; i += 1) {
    for (let j = 0; j < needle.length; j += 1) {
      if (haystack[i + j] !== needle[j]) continue outer;
    }
    return true;
  }
  return false;
}

function findSingleAsset(fs: NodeFsLike, dir: string, prefix: string, ext: string): string {
  const matches = fs
    .readdirSync(dir)
    .filter((f: string) => f.startsWith(prefix) && f.endsWith(ext));
  expect(
    matches,
    `expected exactly one ${prefix}*${ext} in ${dir}, found: ${matches.join(', ')}`,
  ).toHaveLength(1);
  return matches[0]!;
}

function resolveTerminalCtorFromModule(mod: Record<string, unknown>): XtermCtor {
  if (typeof mod.Terminal === 'function') {
    return mod.Terminal as XtermCtor;
  }
  const def = mod.default as Record<string, unknown> | undefined;
  if (def && typeof def.Terminal === 'function') {
    return def.Terminal as XtermCtor;
  }
  for (const val of Object.values(mod)) {
    if (val && typeof val === 'object' && typeof (val as Record<string, unknown>).Terminal === 'function') {
      return (val as Record<string, unknown>).Terminal as XtermCtor;
    }
  }
  throw new Error(
    `Could not resolve Terminal constructor from production bundle exports: ${Object.keys(mod).join(', ')}`,
  );
}

function writeAndFlush(term: XtermLike, data: string | Uint8Array): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(new Error('Terminal.write callback timed out (possible WriteBuffer crash/stall)'));
    }, 5000);
    try {
      term.write(data, () => {
        clearTimeout(timer);
        resolve();
      });
    } catch (err) {
      clearTimeout(timer);
      reject(err);
    }
  });
}

function dumpBufferText(term: XtermLike): string {
  const lines: string[] = [];
  for (let i = 0; i < term.buffer.active.length; i += 1) {
    const line = term.buffer.active.getLine(i);
    if (line) {
      lines.push(line.translateToString(true));
    }
  }
  return lines.join('\n');
}

async function getPaths() {
  const { fs, path, url } = await loadNodeModules();
  const currentDir = path.dirname(url.fileURLToPath(import.meta.url));
  const repoRoot = path.resolve(currentDir, '../../..');
  return {
    fs,
    path,
    url,
    webDistAssets: path.join(repoRoot, 'web/dist/assets'),
    embedDistAssets: path.join(repoRoot, 'internal/adapters/web/dist/assets'),
    guardWebBinary: path.join(repoRoot, 'guard-web'),
  };
}

async function loadProdTerminalCtor(): Promise<XtermCtor> {
  const { fs, path, url, webDistAssets } = await getPaths();
  const xtermJs = findSingleAsset(fs, webDistAssets, 'xterm-', '.js');
  const mod = (await import(/* @vite-ignore */ url.pathToFileURL(path.join(webDistAssets, xtermJs)).href)) as Record<
    string,
    unknown
  >;
  return resolveTerminalCtorFromModule(mod);
}

describe('xterm.js production bundle & DECRQM (requestMode) QA verification', () => {
  describe('1. Static bundle integrity & embedded dist sync', () => {
    it('contains exactly one xterm JS/CSS chunk and matches embedded dist byte-for-byte', async () => {
      const { fs, path, webDistAssets, embedDistAssets } = await getPaths();
      const webJs = findSingleAsset(fs, webDistAssets, 'xterm-', '.js');
      const embedJs = findSingleAsset(fs, embedDistAssets, 'xterm-', '.js');
      expect(embedJs).toBe(webJs);

      const webCss = findSingleAsset(fs, webDistAssets, 'xterm-', '.css');
      const embedCss = findSingleAsset(fs, embedDistAssets, 'xterm-', '.css');
      expect(embedCss).toBe(webCss);

      const webJsBytes = fs.readFileSync(path.join(webDistAssets, webJs));
      const embedJsBytes = fs.readFileSync(path.join(embedDistAssets, embedJs));
      expect(bytesEqual(embedJsBytes, webJsBytes)).toBe(true);

      const webCssBytes = fs.readFileSync(path.join(webDistAssets, webCss));
      const embedCssBytes = fs.readFileSync(path.join(embedDistAssets, embedCss));
      expect(bytesEqual(embedCssBytes, webCssBytes)).toBe(true);

      // Verify @xterm/xterm/css/xterm.css subpath import was NOT broken by alias
      const cssText = fs.readFileSync(path.join(webDistAssets, webCss), 'utf8');
      expect(cssText.length).toBeGreaterThan(1000);
      expect(cssText).toContain('.xterm');
    });

    it('has zero Rollup undeclared-var bug patterns (void 0||(...={})) across ALL dist JS chunks', async () => {
      const { fs, path, webDistAssets, embedDistAssets } = await getPaths();
      for (const dir of [webDistAssets, embedDistAssets]) {
        const jsFiles = fs.readdirSync(dir).filter((f: string) => f.endsWith('.js'));
        expect(jsFiles.length).toBeGreaterThan(0);

        const hits: Array<{ file: string; match: string }> = [];
        for (const file of jsFiles) {
          const content = fs.readFileSync(path.join(dir, file), 'utf8');
          // Match Rollup's broken dead-declaration pattern: (void 0||(i={}))
          // Exclude legitimate short-circuit checks like `x===void 0||(v=...)`
          const m1 = content.matchAll(/(?<!===)\bvoid 0\s*\|\|\s*\([^)]*=\s*\{\}\)/g);
          for (const match of m1) {
            const idx = match.index ?? 0;
            hits.push({ file, match: content.slice(Math.max(0, idx - 30), idx + 60) });
          }
          const m2 = content.matchAll(/(?<!===)\bvoid 0\s*\|\|\s*\(\s*[a-zA-Z_$][\w$]*\s*=/g);
          for (const match of m2) {
            const idx = match.index ?? 0;
            hits.push({ file, match: content.slice(Math.max(0, idx - 30), idx + 60) });
          }
        }
        expect(hits, `Suspicious Rollup undeclared-var patterns found in ${dir}`).toEqual([]);
      }
    });

    it('verifies app entry/chunks import xterm chunk using a valid exported symbol', async () => {
      const { fs, path, url, webDistAssets } = await getPaths();
      const xtermJs = findSingleAsset(fs, webDistAssets, 'xterm-', '.js');
      const mod = (await import(/* @vite-ignore */ url.pathToFileURL(path.join(webDistAssets, xtermJs)).href)) as Record<
        string,
        unknown
      >;
      const exportKeys = new Set(Object.keys(mod));

      const jsFiles = fs.readdirSync(webDistAssets).filter((f: string) => f.endsWith('.js') && f !== xtermJs);
      let refCount = 0;
      let bindingChecked = 0;
      for (const file of jsFiles) {
        const src = fs.readFileSync(path.join(webDistAssets, file), 'utf8');
        if (!src.includes(xtermJs)) continue;
        refCount += 1;

        const staticImportRe = new RegExp(
          `import\\s*\\{([^}]*)\\}\\s*from\\s*["']\\./${xtermJs.replace(/\./g, '\\.')}["']`,
          'g',
        );
        for (const match of src.matchAll(staticImportRe)) {
          const specifiers = match[1]!.split(',').map((s: string) => s.trim()).filter(Boolean);
          for (const spec of specifiers) {
            const exportedName = spec.split(/\s+as\s+/)[0]!.trim();
            expect(exportKeys.has(exportedName), `${file} imports missing symbol "${exportedName}" from ${xtermJs}`).toBe(
              true,
            );
            bindingChecked += 1;
          }
        }

        const dynRe = new RegExp(`import\\(["']\\./${xtermJs.replace(/\./g, '\\.')}["']\\)`, 'g');
        for (const match of src.matchAll(dynRe)) {
          const idx = match.index ?? 0;
          const snippet = src.slice(Math.max(0, idx - 80), idx + 220);
          const propMatch = snippet.match(/\.then\(\s*([a-zA-Z_$][\w$]*)\s*=>\s*\1\.([a-zA-Z_$][\w$]*)\s*\)/);
          if (propMatch) {
            const propName = propMatch[2]!;
            expect(
              exportKeys.has(propName),
              `${file} dynamic import accesses missing property ".${propName}" on ${xtermJs} (exports: ${[...exportKeys].join(',')})`,
            ).toBe(true);
            const target = mod[propName] as Record<string, unknown> | undefined;
            expect(
              typeof target?.Terminal,
              `${file} dynamic import mod.${propName}.Terminal is not a constructor`,
            ).toBe('function');
            bindingChecked += 1;
          } else {
            expect(
              typeof mod.Terminal,
              `${file} dynamically imports ${xtermJs} directly, but mod.Terminal is ${typeof mod.Terminal} (exports: ${[...exportKeys].join(',')})`,
            ).toBe('function');
            bindingChecked += 1;
          }
        }
      }
      expect(refCount, `Expected at least one chunk to reference ${xtermJs}`).toBeGreaterThan(0);
      expect(bindingChecked, `Expected at least one static or dynamic import binding to ${xtermJs} to be verified`).toBeGreaterThan(0);
    });

    it('verifies guard-web binary embeds the rebuilt xterm JS and CSS chunks', async () => {
      const { fs, embedDistAssets, guardWebBinary } = await getPaths();
      if (!fs.existsSync(guardWebBinary)) {
        return;
      }
      const xtermJs = findSingleAsset(fs, embedDistAssets, 'xterm-', '.js');
      const xtermCss = findSingleAsset(fs, embedDistAssets, 'xterm-', '.css');
      const bin = fs.readFileSync(guardWebBinary);
      const enc = new TextEncoder();
      expect(bytesContains(bin, enc.encode(xtermJs)), `./guard-web does not embed ${xtermJs}`).toBe(true);
      expect(bytesContains(bin, enc.encode(xtermCss)), `./guard-web does not embed ${xtermCss}`).toBe(true);
    });
  });

  describe('2. Aliased @xterm/xterm & FitAddon interop in Vitest/Vite', () => {
    it('instantiates aliased Terminal and loads FitAddon without CJS/ESM interop errors', async () => {
      expect(typeof AliasedTerminal).toBe('function');
      const term = new AliasedTerminal({ cols: 80, rows: 24, allowProposedApi: true });
      const fitAddon = new FitAddon();
      expect(() => term.loadAddon(fitAddon)).not.toThrow();

      const responses: string[] = [];
      term.onData((d) => responses.push(d));

      await writeAndFlush(term as unknown as XtermLike, '\x1b[?2026$phello');
      const reply = responses.join('');
      expect(reply.startsWith('\x1b[?2026;')).toBe(true);
      expect(reply.slice(1)).toMatch(/^\[\?2026;[0-4]\$y$/);
      expect(dumpBufferText(term as unknown as XtermLike)).toContain('hello');

      fitAddon.dispose();
      term.dispose();
    });
  });

  describe('3. Production bundle runtime DECRQM (requestMode) exhaustive & edge cases', () => {
    it('handles ESC[?2026$p (Synchronized Output DECRQM) without ReferenceError and renders text', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });
      const responses: string[] = [];
      term.onData((d) => responses.push(d));

      await writeAndFlush(term, '\x1b[?2026$phello_after_decrqm');
      expect(responses.join('')).toBe('\x1b[?2026;2$y');
      expect(dumpBufferText(term)).toContain('hello_after_decrqm');

      term.dispose();
    });

    it('accurately reflects DEC Private mode state transitions (set/reset) in DECRPM replies', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });
      const responses: string[] = [];
      term.onData((d) => responses.push(d));

      await writeAndFlush(term, '\x1b[?2004$p');
      expect(responses.pop()).toBe('\x1b[?2004;2$y');

      await writeAndFlush(term, '\x1b[?2004h\x1b[?2004$p');
      expect(responses.pop()).toBe('\x1b[?2004;1$y');

      await writeAndFlush(term, '\x1b[?2004l\x1b[?2004$p');
      expect(responses.pop()).toBe('\x1b[?2004;2$y');

      await writeAndFlush(term, '\x1b[?1h\x1b[?1$p');
      expect(responses.pop()).toBe('\x1b[?1;1$y');
      await writeAndFlush(term, '\x1b[?1l\x1b[?1$p');
      expect(responses.pop()).toBe('\x1b[?1;2$y');

      await writeAndFlush(term, '\x1b[?1049h\x1b[?1049$p');
      expect(responses.pop()).toBe('\x1b[?1049;1$y');
      await writeAndFlush(term, '\x1b[?1049l\x1b[?1049$p');
      expect(responses.pop()).toBe('\x1b[?1049;2$y');

      term.dispose();
    });

    it('sweeps broad DEC Private modes without crashing and emits valid DECRPM format', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });
      const modes = [
        1, 2, 3, 6, 7, 9, 12, 25, 45, 47, 66,
        1000, 1002, 1003, 1004, 1005, 1006, 1015, 1016,
        1047, 1048, 1049, 2004, 2026, 2027,
      ];

      for (const mode of modes) {
        const replies: string[] = [];
        const disp = term.onData((d) => replies.push(d));
        await writeAndFlush(term, `\x1b[?${mode}$p`);
        disp.dispose();

        const joined = replies.join('');
        expect(joined, `Invalid DECRPM reply for DEC private mode ?${mode}: ${JSON.stringify(joined)}`).toMatch(
          new RegExp(`^\\x1b\\[\\?${mode};[0-4]\\$y$`),
        );
      }

      term.dispose();
    });

    it('handles standard ANSI DECRQM (without ?) including IRM(4) state transition', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });
      const replies: string[] = [];
      term.onData((d) => replies.push(d));

      await writeAndFlush(term, '\x1b[4$p');
      expect(replies.pop()).toBe('\x1b[4;2$y');

      await writeAndFlush(term, '\x1b[4h\x1b[4$p');
      expect(replies.pop()).toBe('\x1b[4;1$y');

      await writeAndFlush(term, '\x1b[4l\x1b[4$p');
      expect(replies.pop()).toBe('\x1b[4;2$y');

      await writeAndFlush(term, '\x1b[9999$p');
      expect(replies.pop()).toBe('\x1b[9999;0$y');

      term.dispose();
    });

    it('survives malformed, empty, multi-param, and extreme boundary DECRQM sequences', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });

      const edgePayloads = [
        '\x1b[?0$p',
        '\x1b[?99999$p',
        '\x1b[?2147483647$p',
        '\x1b[?999999999999$p',
        '\x1b[0$p',
        '\x1b[99999$p',
        '\x1b[?$p',
        '\x1b[$p',
        '\x1b[?;$p',
        '\x1b[;$p',
        '\x1b[?2026;2004$p',
        '\x1b[4;20$p',
        '\x1b[?2026;2004;1004$p',
      ];

      for (const payload of edgePayloads) {
        await writeAndFlush(term, payload);
      }
      await writeAndFlush(term, 'RECOVERED_AFTER_EDGE_CASES');
      expect(dumpBufferText(term)).toContain('RECOVERED_AFTER_EDGE_CASES');

      term.dispose();
    });

    it('handles byte-by-byte split-chunk streaming (string & Uint8Array) of DECRQM', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });
      const replies: string[] = [];
      term.onData((d) => replies.push(d));

      const seq = '\x1b[?2026$p';
      for (const ch of seq) {
        await writeAndFlush(term, ch);
      }
      expect(replies.join('')).toBe('\x1b[?2026;2$y');

      replies.length = 0;
      const bytes = new TextEncoder().encode('\x1b[?2004$p');
      for (const b of bytes) {
        await writeAndFlush(term, new Uint8Array([b]));
      }
      expect(replies.join('')).toBe('\x1b[?2004;2$y');

      term.dispose();
    });

    it('survives heavy PTY Replay buffer burst (DECRQM + AltScreen + TrueColor + UTF-8 Korean/Emoji)', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 120, rows: 40 });
      const replies: string[] = [];
      term.onData((d) => replies.push(d));

      const chunks: string[] = ['\x1b[?1049h\x1b[?2004h'];
      for (let i = 0; i < 200; i += 1) {
        chunks.push(
          `\x1b[?2026$p\x1b[?2026h\x1b[38;2;120;200;255m[라인 ${i}] 한글 출력 🚀\x1b[0m\r\n\x1b[?2026l`,
        );
      }
      chunks.push('\x1b[?1049lREPLAY_COMPLETE_EOF');

      await writeAndFlush(term, chunks.join(''));
      expect(replies.length).toBeGreaterThanOrEqual(200);
      expect(dumpBufferText(term)).toContain('REPLAY_COMPLETE_EOF');

      term.dispose();
    });

    it('preserves other CSI query responses (DA1, DA2, DSR) after CJS alias switch', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 });
      const replies: string[] = [];
      term.onData((d) => replies.push(d));

      await writeAndFlush(term, '\x1b[c');
      const da1 = replies.pop() ?? '';
      expect(da1.startsWith('\x1b[?')).toBe(true);
      expect(da1.slice(1)).toMatch(/^\[\?[\d;]+c$/);

      await writeAndFlush(term, '\x1b[>c');
      const da2 = replies.pop() ?? '';
      expect(da2.startsWith('\x1b[>')).toBe(true);
      expect(da2.slice(1)).toMatch(/^\[>[\d;]+c$/);

      await writeAndFlush(term, '\x1b[6n');
      const dsr = replies.pop() ?? '';
      expect(dsr.startsWith('\x1b[')).toBe(true);
      expect(dsr.slice(1)).toMatch(/^\[\d+;\d+R$/);

      term.dispose();
    });

    it('handles DECRQM immediately after terminal reset/clear and safely ignores post-dispose writes', async () => {
      const ProdTerminal = await loadProdTerminalCtor();
      const term = new ProdTerminal({ cols: 80, rows: 24 }) as XtermLike & {
        reset: () => void;
        clear: () => void;
      };
      const replies: string[] = [];
      term.onData((d) => replies.push(d));

      await writeAndFlush(term, '\x1b[?2004h\x1b[?2004$p');
      expect(replies.pop()).toBe('\x1b[?2004;1$y');

      term.reset();
      await writeAndFlush(term, '\x1b[?2004$p\x1b[?2026$p');
      expect(replies.join('')).toContain('\x1b[?2004;2$y');
      expect(replies.join('')).toContain('\x1b[?2026;2$y');

      term.clear();
      await writeAndFlush(term, '\x1b[?2026$pAFTER_CLEAR');
      expect(dumpBufferText(term)).toContain('AFTER_CLEAR');

      term.dispose();
      expect(() => term.write('\x1b[?2026$p')).not.toThrow();
    });
  });
});
