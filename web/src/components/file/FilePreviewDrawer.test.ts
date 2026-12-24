import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FileContentResponse } from '../../contract/schema';
import FilePreviewDrawer from './FilePreviewDrawer.vue';

const WIDTH_STORAGE_KEY = 'guard-web-file-preview-width';

function makeFile(overrides: Partial<FileContentResponse> = {}): FileContentResponse {
  return {
    path: 'doc/task/32_file_preview_drawer_ux_plan.md',
    size_bytes: 1024,
    content_type: 'text/markdown',
    content: '# Title\n\nParagraph text.',
    ...overrides,
  };
}

function createMemoryStorage() {
  const store = new Map<string, string>();
  return {
    getItem: vi.fn((k: string) => (store.has(k) ? store.get(k)! : null)),
    setItem: vi.fn((k: string, v: string) => {
      store.set(k, String(v));
    }),
    removeItem: vi.fn((k: string) => {
      store.delete(k);
    }),
    clear: vi.fn(() => {
      store.clear();
    }),
    key: vi.fn((i: number) => Array.from(store.keys())[i] ?? null),
    get length() {
      return store.size;
    },
  };
}

function installLocalStorage(storage: Storage | Record<string, unknown>) {
  Object.defineProperty(globalThis, 'localStorage', {
    value: storage,
    configurable: true,
    writable: true,
  });
}

function mountDrawer(props: {
  open: boolean;
  path: string | null;
  file: FileContentResponse | null;
  loading: boolean;
  error: string | null;
}) {
  return mount(FilePreviewDrawer, {
    props,
    global: { stubs: { teleport: true } },
  });
}

function getDrawerPanel(wrapper: ReturnType<typeof mountDrawer>) {
  const panel = wrapper.find('[role="dialog"] > div, section, aside');
  if (panel.exists()) return panel;
  return wrapper.find('div.flex.flex-col');
}

describe('FilePreviewDrawer.vue — 3-Step Width Presets, Markdown Readability, Raw/Copy (Option B)', () => {
  let memStorage: ReturnType<typeof createMemoryStorage>;

  beforeEach(() => {
    memStorage = createMemoryStorage();
    installLocalStorage(memStorage);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  // ===========================================================================
  // 1. 3-Step Width Presets & localStorage Persistence / Corruption / Error Fallback
  // ===========================================================================
  it('switches 3-step width presets (default/wide/full), updates aria-pressed, and persists to localStorage', async () => {
    const wrapper = mountDrawer({ open: true, path: 'doc/a.md', file: makeFile(), loading: false, error: null });

    const widthGroup = wrapper.find('[role="group"][aria-label="뷰어 크기"]');
    expect(widthGroup.exists()).toBe(true);

    const defaultBtn = widthGroup.findAll('button').find((b) => b.text().trim() === '기본');
    const wideBtn = widthGroup.findAll('button').find((b) => b.text().trim() === '넓게');
    const fullBtn = widthGroup.findAll('button').find((b) => b.text().trim() === '전체');
    expect(defaultBtn).toBeDefined();
    expect(wideBtn).toBeDefined();
    expect(fullBtn).toBeDefined();

    // Initial default: max-w-4xl (896px), aria-pressed="true" on 기본
    expect(defaultBtn!.attributes('aria-pressed')).toBe('true');
    expect(wideBtn!.attributes('aria-pressed')).toBe('false');
    expect(fullBtn!.attributes('aria-pressed')).toBe('false');
    expect(wrapper.html()).toContain('max-w-4xl');
    expect(wrapper.html()).not.toContain('max-w-2xl');

    // Switch to 넓게 -> max-w-6xl + persisted
    await wideBtn!.trigger('click');
    const wideBtnAfter = wrapper.find('[role="group"][aria-label="뷰어 크기"]').findAll('button').find((b) => b.text().trim() === '넓게');
    expect(wrapper.html()).toContain('max-w-6xl');
    expect(wideBtnAfter!.attributes('aria-pressed'), `widthGroup html=${wrapper.find('[role="group"][aria-label="뷰어 크기"]').html()}`).toBe('true');
    expect(memStorage.getItem(WIDTH_STORAGE_KEY)).toBe('wide');

    // Switch to 전체 -> max-w-none + border-l-0 + persisted
    const fullBtnNow = wrapper.find('[role="group"][aria-label="뷰어 크기"]').findAll('button').find((b) => b.text().trim() === '전체');
    await fullBtnNow!.trigger('click');
    const fullBtnAfter = wrapper.find('[role="group"][aria-label="뷰어 크기"]').findAll('button').find((b) => b.text().trim() === '전체');
    expect(fullBtnAfter!.attributes('aria-pressed')).toBe('true');
    expect(wrapper.html()).toContain('max-w-none');
    expect(wrapper.html()).toContain('border-l-0');
    expect(memStorage.getItem(WIDTH_STORAGE_KEY)).toBe('full');

    wrapper.unmount();

    // Remount restores persisted 'full' preset
    const remounted = mountDrawer({ open: true, path: 'doc/a.md', file: makeFile(), loading: false, error: null });
    expect(remounted.html()).toContain('max-w-none');
    expect(remounted.html()).toContain('border-l-0');
    const remountFullBtn = remounted
      .find('[role="group"][aria-label="뷰어 크기"]')
      .findAll('button')
      .find((b) => b.text().trim() === '전체');
    expect(remountFullBtn!.attributes('aria-pressed')).toBe('true');
    remounted.unmount();
  });

  it('EDGE CASE: corrupted/prototype localStorage values and throwing storage fall back safely to default without crashing', async () => {
    for (const badVal of ['invalid-size', '', '__proto__', 'constructor', '100vw', 'null']) {
      memStorage.setItem(WIDTH_STORAGE_KEY, badVal);
      const w = mountDrawer({ open: true, path: 'doc/a.md', file: makeFile(), loading: false, error: null });
      expect(w.html(), `corrupt value ${JSON.stringify(badVal)} must fallback to max-w-4xl`).toContain('max-w-4xl');
      const defBtn = w
        .find('[role="group"][aria-label="뷰어 크기"]')
        .findAll('button')
        .find((b) => b.text().trim() === '기본');
      expect(defBtn!.attributes('aria-pressed')).toBe('true');
      w.unmount();
    }

    // Throwing localStorage (SecurityError / QuotaExceededError) on both getItem and setItem
    installLocalStorage({
      getItem: vi.fn(() => {
        throw new Error('SecurityError');
      }),
      setItem: vi.fn(() => {
        throw new Error('QuotaExceededError');
      }),
    });

    const wThrow = mountDrawer({ open: true, path: 'doc/a.md', file: makeFile(), loading: false, error: null });
    expect(wThrow.html()).toContain('max-w-4xl');
    // Switching width STILL updates in-memory UI state even if setItem throws!
    const wideBtn = wThrow
      .find('[role="group"][aria-label="뷰어 크기"]')
      .findAll('button')
      .find((b) => b.text().trim() === '넓게');
    await wideBtn!.trigger('click');
    expect(wThrow.html()).toContain('max-w-6xl');
    wThrow.unmount();
  });

  // ===========================================================================
  // 2. Preview / Raw Toggle, Auto-Reset, Non-Markdown Hiding & Raw XSS Safety
  // ===========================================================================
  it('toggles preview/raw for markdown, escapes raw HTML safely, auto-resets on file change or reopen, and hides toggle on non-markdown/empty states', async () => {
    const mdContent = '# Header\n\n**Bold** and `<script>alert(1)</script>`\n<img src=x onerror=alert(1)>';
    const wrapper = mountDrawer({
      open: true,
      path: 'doc/readme.MD',
      file: makeFile({ path: 'doc/readme.MD', content: mdContent }),
      loading: false,
      error: null,
    });

    const modeGroup = wrapper.find('[role="group"][aria-label="보기 모드"]');
    expect(modeGroup.exists()).toBe(true);
    const previewBtn = modeGroup.findAll('button').find((b) => b.text().trim() === '미리보기');
    const rawBtn = modeGroup.findAll('button').find((b) => b.text().trim() === '원문');
    expect(previewBtn!.attributes('aria-pressed')).toBe('true');
    expect(rawBtn!.attributes('aria-pressed')).toBe('false');
    expect(wrapper.find('h1').text()).toBe('Header');

    // Switch to Raw mode -> shows raw markdown inside <pre> with XSS safely text-escaped
    await rawBtn!.trigger('click');
    const rawBtnAfter = wrapper.find('[role="group"][aria-label="보기 모드"]').findAll('button').find((b) => b.text().trim() === '원문');
    expect(rawBtnAfter!.attributes('aria-pressed'), `modeGroup html=${wrapper.find('[role="group"][aria-label="보기 모드"]').html()}`).toBe('true');
    expect(wrapper.find('h1').exists()).toBe(false);
    const pre = wrapper.find('pre');
    expect(pre.exists()).toBe(true);
    expect(pre.text()).toContain('# Header');
    expect(pre.text()).toContain('**Bold**');
    expect(wrapper.findAll('script')).toHaveLength(0);
    expect(wrapper.findAll('img')).toHaveLength(0);

    // Changing path/file auto-resets viewMode back to 'preview'
    await wrapper.setProps({
      path: 'doc/other.md',
      file: makeFile({ path: 'doc/other.md', content: '# Second Doc' }),
    });
    expect(
      wrapper
        .find('[role="group"][aria-label="보기 모드"]')
        .findAll('button')
        .find((b) => b.text().trim() === '미리보기')!
        .attributes('aria-pressed'),
    ).toBe('true');
    expect(wrapper.find('h1').text()).toBe('Second Doc');

    // Switch to raw, close drawer, reopen on SAME file -> MUST auto-reset to 'preview'
    await wrapper
      .find('[role="group"][aria-label="보기 모드"]')
      .findAll('button')
      .find((b) => b.text().trim() === '원문')!
      .trigger('click');
    expect(wrapper.find('h1').exists()).toBe(false);
    await wrapper.setProps({ open: false });
    await wrapper.setProps({ open: true });
    expect(wrapper.find('h1').exists()).toBe(true);

    // Non-markdown file (.go, text/plain) -> hides 보기 모드 toggle, renders <pre> directly
    await wrapper.setProps({
      path: 'internal/core/evaluator.go',
      file: makeFile({
        path: 'internal/core/evaluator.go',
        content_type: 'text/plain',
        content: 'package core\nfunc Eval() {}',
      }),
    });
    expect(wrapper.find('[role="group"][aria-label="보기 모드"]').exists()).toBe(false);
    expect(wrapper.find('pre').text()).toContain('package core');

    // file=null (loading/error) -> hides 보기 모드 toggle
    await wrapper.setProps({ file: null, loading: true });
    expect(wrapper.find('[role="group"][aria-label="보기 모드"]').exists()).toBe(false);

    wrapper.unmount();
  });

  // ===========================================================================
  // 3. Copy Button — Success, Failure/Unsupported Fallback, Timer & Stale-Async Races
  // ===========================================================================
  it('copies raw file content with 2s copied feedback, handles double-click timer reset, and hides copy button while loading or file=null', async () => {
    vi.useFakeTimers();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });

    const rawMd = '# Copy Me\n\n- item 1';
    const wrapper = mountDrawer({
      open: true,
      path: 'doc/copy.md',
      file: makeFile({ path: 'doc/copy.md', content: rawMd }),
      loading: false,
      error: null,
    });

    const findCopyBtn = () => wrapper.findAll('button').find((b) => /^(복사|복사됨|복사 실패)$/.test(b.text().trim()));
    expect(findCopyBtn()?.text().trim()).toBe('복사');

    // 1. Click copy in preview mode -> writes RAW markdown content
    await findCopyBtn()!.trigger('click');
    await flushPromises();
    expect(writeText).toHaveBeenCalledWith(rawMd);
    expect(findCopyBtn()?.text().trim()).toBe('복사됨');

    // 2. Click again at t=1500ms -> resets 2000ms timer (still 복사됨 at t=2100ms, resets at t=3500ms)
    vi.advanceTimersByTime(1500);
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사됨');

    await findCopyBtn()!.trigger('click');
    await flushPromises();
    vi.advanceTimersByTime(600); // t=2100ms (600ms since 2nd click)
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사됨');

    vi.advanceTimersByTime(1400); // 2000ms since 2nd click
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사');

    // 3. Hidden when loading=true (even if stale file object is still present!) or file=null
    await wrapper.setProps({ loading: true });
    expect(findCopyBtn()).toBeUndefined();
    await wrapper.setProps({ loading: false, file: null });
    expect(findCopyBtn()).toBeUndefined();

    wrapper.unmount();
  });

  it('EDGE CASE: handles missing Clipboard API and rejected writeText gracefully with 2s failed feedback and cleans timers on file change/close/unmount', async () => {
    vi.useFakeTimers();

    // 1. Clipboard API undefined -> no uncaught exception, shows 복사 실패 for 2s
    Object.defineProperty(navigator, 'clipboard', {
      value: undefined,
      configurable: true,
    });
    const wrapper = mountDrawer({
      open: true,
      path: 'doc/a.md',
      file: makeFile({ path: 'doc/a.md' }),
      loading: false,
      error: null,
    });
    const findCopyBtn = () => wrapper.findAll('button').find((b) => /^(복사|복사됨|복사 실패)$/.test(b.text().trim()));

    await findCopyBtn()!.trigger('click');
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사 실패');
    vi.advanceTimersByTime(2000);
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사');

    // 2. Clipboard writeText rejects -> shows 복사 실패 without unhandled rejection
    const rejectWrite = vi.fn().mockRejectedValue(new Error('PermissionDenied'));
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: rejectWrite },
      configurable: true,
    });
    await findCopyBtn()!.trigger('click');
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사 실패');

    // 3. File change immediately resets copy status & clears timer
    await wrapper.setProps({ path: 'doc/b.md', file: makeFile({ path: 'doc/b.md', content: 'B' }) });
    expect(findCopyBtn()?.text().trim()).toBe('복사');

    // 4. Close + immediate reopen resets copy status
    const okWrite = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: okWrite },
      configurable: true,
    });
    await findCopyBtn()!.trigger('click');
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사됨');
    await wrapper.setProps({ open: false });
    await wrapper.setProps({ open: true });
    expect(findCopyBtn()?.text().trim()).toBe('복사');

    // 5. Unmount with active timer does not throw when timers advance
    await findCopyBtn()!.trigger('click');
    await flushPromises();
    wrapper.unmount();
    expect(() => vi.advanceTimersByTime(5000)).not.toThrow();
  });

  it('2ND-ORDER RACE PROBE: slow writeText resolving AFTER file switch MUST NOT flash copied feedback on the newly opened file', async () => {
    vi.useFakeTimers();
    let resolveSlowCopy!: () => void;
    const slowWrite = vi.fn(
      () =>
        new Promise<void>((resolve) => {
          resolveSlowCopy = resolve;
        }),
    );
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: slowWrite },
      configurable: true,
    });

    const wrapper = mountDrawer({
      open: true,
      path: 'doc/file-a.md',
      file: makeFile({ path: 'doc/file-a.md', content: 'File A' }),
      loading: false,
      error: null,
    });
    const findCopyBtn = () => wrapper.findAll('button').find((b) => /^(복사|복사됨|복사 실패)$/.test(b.text().trim()));

    // Start slow copy on File A
    await findCopyBtn()!.trigger('click');
    // Before writeText resolves, switch to File B!
    await wrapper.setProps({ path: 'doc/file-b.md', file: makeFile({ path: 'doc/file-b.md', content: 'File B' }) });
    // Now File A's stale writeText resolves
    resolveSlowCopy();
    await flushPromises();

    // File B's copy button MUST NOT falsely show '복사됨' for File A!
    expect(findCopyBtn()?.text().trim(), 'STALE ASYNC RACE: File A copy flashed 복사됨 on File B!').toBe('복사');

    // Also probe slow rejection after drawer close -> must NOT flash '복사 실패' after reopening!
    let rejectSlowCopy!: (err: Error) => void;
    const slowReject = vi.fn(
      () =>
        new Promise<void>((_, reject) => {
          rejectSlowCopy = reject;
        }),
    );
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: slowReject },
      configurable: true,
    });
    await findCopyBtn()!.trigger('click');
    await wrapper.setProps({ open: false });
    await wrapper.setProps({ open: true });
    rejectSlowCopy(new Error('late reject'));
    await flushPromises();
    expect(findCopyBtn()?.text().trim(), 'STALE ASYNC RACE: late rejection flashed 복사 실패 after reopen!').toBe('복사');

    // 3RD-ORDER RACE 1: Overlapping double-click where 1st slow call REJECTS after 2nd fast call SUCCEEDED
    // -> late 1st rejection MUST NOT overwrite 2nd call's '복사됨' with '복사 실패'!
    let rejectFirst!: (err: Error) => void;
    const overlapWrite = vi
      .fn<() => Promise<void>>()
      .mockImplementationOnce(
        () =>
          new Promise<void>((_, reject) => {
            rejectFirst = reject;
          }),
      )
      .mockResolvedValueOnce(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: overlapWrite },
      configurable: true,
    });
    await findCopyBtn()!.trigger('click'); // call 1 (slow)
    await findCopyBtn()!.trigger('click'); // call 2 (fast resolve)
    await flushPromises();
    expect(findCopyBtn()?.text().trim()).toBe('복사됨');
    rejectFirst(new Error('stale 1st call failed'));
    await flushPromises();
    expect(findCopyBtn()?.text().trim(), '3RD-ORDER RACE: stale 1st rejection overwrote 2nd call 복사됨!').toBe('복사됨');

    // 3RD-ORDER RACE 2: Slow writeText resolving AFTER unmount MUST NOT schedule a dangling setTimeout!
    let resolveAfterUnmount!: () => void;
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        writeText: vi.fn(
          () =>
            new Promise<void>((resolve) => {
              resolveAfterUnmount = resolve;
            }),
        ),
      },
      configurable: true,
    });
    await findCopyBtn()!.trigger('click');
    wrapper.unmount();
    resolveAfterUnmount();
    await flushPromises();
    expect(vi.getTimerCount(), '3RD-ORDER LEAK: dangling setTimeout scheduled after unmount!').toBe(0);
  });

  // ===========================================================================
  // 4. Markdown Typography, Table overflow-x-auto Wrapper, Safe Links & XSS Defense
  // ===========================================================================
  it('renders full markdown elements, wraps tables in single overflow-x-auto (even across remounts), sets safe external link attrs, and blocks XSS/dangerous URLs', () => {
    const richMd = [
      '# H1 Heading',
      '## H2 Heading',
      '### H3 Heading',
      '#### H4 Heading',
      '',
      '- Bullet one',
      '- Bullet two',
      '',
      '1. Ordered one',
      '2. Ordered two',
      '',
      '> Blockquote callout',
      '',
      '---',
      '',
      'Inline `code_token` and fenced:',
      '```ts',
      'const x = 1;',
      '```',
      '',
      '| Col A | Col B |',
      '| :--- | :--- |',
      '| Val 1 | Val 2 |',
      '',
      '[Safe HTTPS](https://example.com/docs)',
      'Auto link http://example.org/auto',
      '[Anchor](#h1-heading)',
      '[Relative](./sibling.md)',
      '[XSS JS](javascript:alert(1))',
      '[XSS Data](data:text/html,<script>alert(1)</script>)',
      '[XSS VBS](vbscript:msgbox(1))',
      '[Hostless](http:///etc/passwd)',
      '[Backslash](http://\\evil.com/path)',
      '[BadHost](https://[invalid/x)',
      '',
      '<script>window.__xss = 1</script>',
      '<img src="x" onerror="alert(1)" />',
      '<iframe src="https://evil.example.com"></iframe>',
      '<svg onload="alert(1)"></svg>',
    ].join('\n');

    // Mount once and unmount to verify module-level markdown-it hooks do NOT double-wrap tables on 2nd mount!
    const first = mountDrawer({
      open: true,
      path: 'doc/rich.md',
      file: makeFile({ path: 'doc/rich.md', content: richMd }),
      loading: false,
      error: null,
    });
    first.unmount();

    const wrapper = mountDrawer({
      open: true,
      path: 'doc/rich.md',
      file: makeFile({ path: 'doc/rich.md', content: richMd }),
      loading: false,
      error: null,
    });

    // 1. Typography elements exist & body has expanded p-6 sm:p-8 padding
    expect(wrapper.find('h1').text()).toBe('H1 Heading');
    expect(wrapper.find('h2').text()).toBe('H2 Heading');
    expect(wrapper.find('h3').text()).toBe('H3 Heading');
    expect(wrapper.find('h4').text()).toBe('H4 Heading');
    expect(wrapper.findAll('ul li')).toHaveLength(2);
    expect(wrapper.findAll('ol li')).toHaveLength(2);
    expect(wrapper.find('blockquote').text()).toContain('Blockquote callout');
    expect(wrapper.find('hr').exists()).toBe(true);
    expect(wrapper.find('pre code').text()).toContain('const x = 1;');
    expect(wrapper.html()).toContain('p-6');
    expect(wrapper.html()).toContain('sm:p-8');

    // 2. Table wrapped in exactly ONE div.overflow-x-auto (no nested double wrapper!)
    const tables = wrapper.findAll('table');
    expect(tables).toHaveLength(1);
    const tableParent = tables[0]!.element.parentElement;
    expect(tableParent?.tagName.toLowerCase()).toBe('div');
    expect(tableParent?.classList.contains('overflow-x-auto')).toBe(true);
    expect(tableParent?.parentElement?.classList.contains('overflow-x-auto')).toBe(false);

    // 3. Safe external links get target="_blank" and rel="noopener noreferrer"
    const anchors = wrapper.findAll('a');
    const safeHttps = anchors.find((a) => a.attributes('href') === 'https://example.com/docs');
    expect(safeHttps).toBeDefined();
    expect(safeHttps!.attributes('target')).toBe('_blank');
    expect(safeHttps!.attributes('rel')).toContain('noopener');
    expect(safeHttps!.attributes('rel')).toContain('noreferrer');

    const safeAuto = anchors.find((a) => a.attributes('href') === 'http://example.org/auto');
    expect(safeAuto).toBeDefined();
    expect(safeAuto!.attributes('target')).toBe('_blank');
    expect(safeAuto!.attributes('rel')).toContain('noopener');
    expect(safeAuto!.attributes('rel')).toContain('noreferrer');

    // 4. Relative & anchor links MUST NOT get target="_blank"
    const anchorLink = anchors.find((a) => a.attributes('href') === '#h1-heading');
    expect(anchorLink?.attributes('target')).toBeUndefined();
    const relLink = anchors.find((a) => a.attributes('href') === './sibling.md');
    expect(relLink?.attributes('target')).toBeUndefined();

    // 5. Hostless, percent-encoded backslash, & malformed host URLs MUST NOT get target="_blank"
    for (const a of anchors) {
      const href = a.attributes('href') ?? '';
      if (href.includes('etc/passwd') || href.includes('evil.com') || href.includes('invalid')) {
        expect(a.attributes('target'), `unsafe/invalid URL ${href} must NOT get target="_blank"`).toBeUndefined();
      }
      expect(href.toLowerCase()).not.toMatch(/^(javascript|data|vbscript):/);
    }

    // 6. Zero raw XSS elements or executable event attributes in sanitized markdown body (excluding header Lucide icon SVGs)
    const mdBody = wrapper.find('h1').element.parentElement!;
    expect(mdBody.querySelectorAll('script')).toHaveLength(0);
    expect(mdBody.querySelectorAll('img')).toHaveLength(0);
    expect(mdBody.querySelectorAll('iframe')).toHaveLength(0);
    expect(mdBody.querySelectorAll('svg')).toHaveLength(0);
    expect(mdBody.querySelectorAll('[onerror], [onload]')).toHaveLength(0);
    expect(mdBody.innerHTML).not.toContain('href="javascript:');

    wrapper.unmount();
  });

  // ===========================================================================
  // 5. Close Interactions (Escape, Backdrop, Inside Click, Close Button) & States
  // ===========================================================================
  it('supports Escape close when open (ignores when closed), backdrop click close (ignores inside click), and renders loading/error states cleanly', async () => {
    const wrapper = mountDrawer({ open: false, path: 'doc/a.md', file: makeFile(), loading: false, error: null });

    // Closed: Escape MUST NOT emit close
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(wrapper.emitted('close')).toBeUndefined();

    // Open: Escape emits close
    await wrapper.setProps({ open: true });
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(wrapper.emitted('close')).toHaveLength(1);

    // Click inside drawer panel -> MUST NOT emit close
    const panel = getDrawerPanel(wrapper);
    await panel.trigger('click');
    expect(wrapper.emitted('close')).toHaveLength(1);

    // Click backdrop (outer dialog wrapper) -> emits close
    const backdrop = wrapper.find('[role="dialog"]');
    expect(backdrop.exists()).toBe(true);
    await backdrop.trigger('click');
    expect(wrapper.emitted('close')).toHaveLength(2);

    // Loading & error states
    await wrapper.setProps({ loading: true, file: null, error: null });
    expect(wrapper.text()).toContain('불러오는 중');
    await wrapper.setProps({ loading: false, file: null, error: 'PATH_OUTSIDE_WORKSPACE' });
    expect(wrapper.text()).toContain('PATH_OUTSIDE_WORKSPACE');

    wrapper.unmount();
  });
});
