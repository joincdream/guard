import { beforeEach, describe, expect, it, vi } from 'vitest';

const mockInitialize = vi.fn();
const mockRender = vi.fn();

vi.mock('mermaid', () => ({
  default: {
    initialize: mockInitialize,
    render: mockRender,
  },
}));

import { parseMarkdownSegments, resolveCalloutTone, getMarkdownProseClass } from './markdown';
import { MAX_MERMAID_SOURCE_LENGTH, renderMermaidDiagram } from './mermaidRenderer';

describe('utils/markdown.ts — parseMarkdownSegments (Token-Level Separation & Security)', () => {
  it('returns empty array for empty or whitespace-only input', () => {
    expect(parseMarkdownSegments('')).toEqual([]);
    expect(parseMarkdownSegments('   \n\t\n  ')).toEqual([]);
  });

  it('splits top-level mermaid fences (case-insensitive, tilde, extra info tokens) and preserves sequential indices', () => {
    const md = [
      '# Intro',
      '',
      '```mermaid',
      'flowchart LR',
      '  A --> B',
      '```',
      '',
      'Middle paragraph.',
      '',
      '~~~  MERMAID  title="Seq"',
      'sequenceDiagram',
      '  PLAN->>DEV: task',
      '~~~',
      '',
      'Outro.',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs).toHaveLength(5);
    expect(segs[0]?.kind).toBe('html');
    expect(segs[1]).toEqual({ kind: 'mermaid', source: 'flowchart LR\n  A --> B', index: 0 });
    expect(segs[2]?.kind).toBe('html');
    expect(segs[3]).toEqual({ kind: 'mermaid', source: 'sequenceDiagram\n  PLAN->>DEV: task', index: 1 });
    expect(segs[4]?.kind).toBe('html');
  });

  it('does NOT extract non-mermaid fences, prefix-similar info (mermaidjs), 4-backtick nested examples, or nested blockquote/list fences', () => {
    const md = [
      '```mermaidjs',
      'graph TD',
      '  A --> B',
      '```',
      '',
      '````markdown',
      '```mermaid',
      'graph LR',
      '  X --> Y',
      '```',
      '````',
      '',
      '> ```mermaid',
      '> graph TD',
      '>   Q --> R',
      '> ```',
      '',
      '- item',
      '  ```mermaid',
      '  graph TD',
      '    L --> M',
      '  ```',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    const mermaidSegs = segs.filter((s) => s.kind === 'mermaid');
    expect(mermaidSegs).toHaveLength(0);
    expect(segs).toHaveLength(1);
    expect(segs[0]?.kind).toBe('html');
    if (segs[0]?.kind === 'html') {
      expect(segs[0].html).toContain('graph LR');
      expect(segs[0].html).toContain('<blockquote>');
      expect(segs[0].html).toContain('<ul>');
    }
  });

  it('EDGE CASE: resolves reference-style links defined AFTER a mermaid block by sharing md.parse env', () => {
    const md = [
      'Read [Guide][doc-ref] first.',
      '',
      '```mermaid',
      'graph TD',
      '  A --> B',
      '```',
      '',
      '[doc-ref]: https://example.com/guide',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs[0]?.kind).toBe('html');
    if (segs[0]?.kind === 'html') {
      expect(segs[0].html).toContain('href="https://example.com/guide"');
      expect(segs[0].html).toContain('target="_blank"');
    }
  });

  it('wraps tables in overflow-x-auto, validates safe external URLs (blocking %5C/hostless/javascript/data), and sanitizes HTML XSS', () => {
    const md = [
      '| A | B |',
      '| - | - |',
      '| 1 | 2 |',
      '',
      '[Safe](https://example.com/ok)',
      '[Hostless](http:///etc/passwd)',
      '[Backslash](http://\\evil.com/path)',
      '[BadHost](https://[invalid/x)',
      '[XSS](javascript:alert(1))',
      '[Data](data:text/html,<script>alert(1)</script>)',
      '[Anchor](#sec)',
      '<script>alert(1)</script><img src=x onerror=alert(1)>',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs).toHaveLength(1);
    const html = segs[0]?.kind === 'html' ? segs[0].html : '';

    expect(html).toContain('<div class="overflow-x-auto"><table>');
    expect(html).toContain('<a href="https://example.com/ok" target="_blank" rel="noopener noreferrer">Safe</a>');
    expect(html).not.toContain('href="javascript:');
    expect(html).not.toContain('href="data:');
    expect(html).not.toContain('<script>');
    expect(html).not.toContain('<img');
    expect(html).not.toMatch(/href="http:\/\/\/etc\/passwd"[^>]*target="_blank"/);
    expect(html).not.toMatch(/href="http:\/\/%5Cevil\.com\/path"[^>]*target="_blank"/);
    expect(html).not.toMatch(/href="https:\/\/%5Binvalid\/x"[^>]*target="_blank"/);
    expect(html).not.toMatch(/href="#sec"[^>]*target="_blank"/);
  });
});

describe('utils/mermaidRenderer.ts — Lazy-Load, Serialization Queue, Limits & SVG XSS Defense', () => {
  beforeEach(() => {
    mockInitialize.mockReset();
    mockRender.mockReset();
  });

  it('initializes mermaid with strict security options, theme mapping, and monotonic unique IDs', async () => {
    mockRender.mockImplementation(async (id: string) => ({
      svg: `<svg id="${id}" xmlns="http://www.w3.org/2000/svg"><style>#${id}{fill:currentColor}</style><g><foreignObject width="120" height="30"><div xmlns="http://www.w3.org/1999/xhtml"><span class="nodeLabel"><p>Node</p></span></div></foreignObject></g></svg>`,
    }));

    const svgLight = await renderMermaidDiagram('graph TD\nA-->B', 'default');
    const svgDark = await renderMermaidDiagram('graph TD\nC-->D', 'dark');

    expect(mockInitialize).toHaveBeenCalledTimes(2);
    expect(mockInitialize).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({
        startOnLoad: false,
        securityLevel: 'strict',
        suppressErrorRendering: true,
        theme: 'default',
      }),
    );
    expect(mockInitialize).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        startOnLoad: false,
        securityLevel: 'strict',
        suppressErrorRendering: true,
        theme: 'dark',
      }),
    );

    const id1 = mockRender.mock.calls[0]?.[0] as string;
    const id2 = mockRender.mock.calls[1]?.[0] as string;
    expect(id1).toMatch(/^mmd-chart-\d+$/);
    expect(id2).toMatch(/^mmd-chart-\d+$/);
    expect(id1).not.toBe(id2);
    // Preserves Mermaid <style> and <foreignObject> HTML node labels (critical for Mermaid v11 flowcharts!)
    expect(svgLight).toContain('<style>');
    expect(svgLight).toContain('<foreignObject');
    expect(svgLight, 'CRITICAL BUG: DOMPurify stripped Mermaid v11 <foreignObject> node label text!').toContain('Node');
    expect(svgDark, 'CRITICAL BUG: DOMPurify stripped Mermaid v11 <foreignObject> node label text!').toContain('Node');
  });

  it('enforces MAX_MERMAID_SOURCE_LENGTH (20,000) and rejects empty/oversized input BEFORE calling mermaid.render', async () => {
    expect(MAX_MERMAID_SOURCE_LENGTH).toBe(20_000);

    // Empty / whitespace source
    await expect(renderMermaidDiagram('   \n  ', 'default')).rejects.toThrow();
    expect(mockRender).not.toHaveBeenCalled();

    // 20,001 chars -> rejected before mermaid.render
    await expect(renderMermaidDiagram('A'.repeat(20_001), 'default')).rejects.toThrow();
    expect(mockRender).not.toHaveBeenCalled();

    // Exactly 20,000 chars -> allowed
    mockRender.mockResolvedValueOnce({ svg: '<svg><g>ok</g></svg>' });
    const ok = await renderMermaidDiagram('A'.repeat(20_000), 'default');
    expect(ok).toContain('<svg>');
    expect(mockRender).toHaveBeenCalledTimes(1);
  });

  it('serializes concurrent initialize+render calls and recovers cleanly when a middle call throws (no queue poisoning)', async () => {
    const order: string[] = [];
    let releaseFirst!: () => void;

    mockInitialize.mockImplementation((cfg: { theme: string }) => {
      order.push(`init:${cfg.theme}`);
    });
    mockRender
      .mockImplementationOnce(
        () =>
          new Promise<{ svg: string }>((resolve) => {
            order.push('render1:start');
            releaseFirst = () => {
              order.push('render1:end');
              resolve({ svg: '<svg>1</svg>' });
            };
          }),
      )
      .mockImplementationOnce(async () => {
        order.push('render2:throw');
        throw new Error('Syntax error in diagram');
      })
      .mockImplementationOnce(async () => {
        order.push('render3:ok');
        return { svg: '<svg>3</svg>' };
      });

    const p1 = renderMermaidDiagram('graph TD\nA-->1', 'default');
    const p2 = renderMermaidDiagram('invalid $$$', 'default');
    const p3 = renderMermaidDiagram('graph TD\nC-->3', 'dark');

    try {
      // Wait a tick for p1 to enter render; p2 & p3 must NOT have started initialize yet!
      await new Promise((r) => setTimeout(r, 10));
      expect(order).toEqual(['init:default', 'render1:start']);
    } finally {
      releaseFirst?.();
    }
    const [r1, r2, r3] = await Promise.allSettled([p1, p2, p3]);
    expect(r1.status).toBe('fulfilled');
    expect(r2.status).toBe('rejected');
    expect(r3.status).toBe('fulfilled');
    if (r3.status === 'fulfilled') {
      expect(r3.value).toContain('<svg>3</svg>');
    }
    expect(order).toEqual([
      'init:default',
      'render1:start',
      'render1:end',
      'init:default',
      'render2:throw',
      'init:dark',
      'render3:ok',
    ]);
  });

  it('XSS DEFENSE-IN-DEPTH: sanitizes malicious SVG payloads (script, iframe, on*, javascript:/xlink:href, foreignObject XSS, animate onbegin)', async () => {
    const evilSvg = [
      '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" onload="alert(1)">',
      '<style>#mmd-chart-x { fill: red; }</style>',
      '<script>alert("xss-script")</script>',
      '<g onclick="alert(2)">',
      '  <a href="javascript:alert(3)" xlink:href="javascript:alert(4)">bad link</a>',
      '  <animate onbegin="alert(5)" attributeName="x" from="0" to="10" />',
      '  <foreignObject width="100" height="50">',
      '    <div xmlns="http://www.w3.org/1999/xhtml" onclick="alert(6)">',
      '      <script>alert(7)</script>',
      '      <iframe src="https://evil.com"></iframe>',
      '      <object data="javascript:alert(1)"></object>',
      '      <embed src="evil.swf" />',
      '      <form action="javascript:alert(1)"><input onfocus="alert(1)" autofocus /></form>',
      '      <img src="x" onerror="alert(8)" />',
      '      <span class="nodeLabel">Safe Label</span>',
      '    </div>',
      '  </foreignObject>',
      '</g>',
      '</svg>',
    ].join('');

    mockRender.mockResolvedValueOnce({ svg: evilSvg });
    const clean = await renderMermaidDiagram('graph TD\nA-->B', 'default');

    // Parse with DOMParser to assert ZERO dangerous elements or attributes!
    const doc = new DOMParser().parseFromString(clean, 'text/html');
    expect(doc.querySelectorAll('script')).toHaveLength(0);
    expect(doc.querySelectorAll('iframe')).toHaveLength(0);
    expect(doc.querySelectorAll('object')).toHaveLength(0);
    expect(doc.querySelectorAll('embed')).toHaveLength(0);
    expect(doc.querySelectorAll('form')).toHaveLength(0);
    expect(doc.querySelectorAll('input')).toHaveLength(0);
    expect(doc.querySelectorAll('[onload], [onclick], [onerror], [onbegin], [onfocus]')).toHaveLength(0);
    for (const a of Array.from(doc.querySelectorAll('a'))) {
      expect((a.getAttribute('href') ?? '').toLowerCase()).not.toContain('javascript:');
      expect((a.getAttribute('xlink:href') ?? '').toLowerCase()).not.toContain('javascript:');
    }
    // Legitimate Mermaid output preserved
    expect(clean).toContain('Safe Label');
    expect(clean).toContain('<style>');
  });
});

describe('utils/markdown.ts — YAML Frontmatter Extraction & Adversarial Edge Cases', () => {
  it('parses scalars (ISO timestamps, URLs with colons, matched quotes), inline arrays, multiline lists, comments, BOM, CRLF, and ... closing', () => {
    const md = [
      '\uFEFF---   ',
      '# top comment',
      'ticket: AG-22',
      'created_at: 2026-12-24T13:18:00+09:00',
      'spec_url: https://example.com:8080/a:b#anchor',
      'double_quoted: "hello: world"',
      "single_quoted: 'plan-mode'",
      'mismatched_quote: "abc\'',
      'color: "#ff0000"',
      'inline_tags: [guard, "AG-22", \'hotl-review\']',
      'empty_inline: []',
      '',
      'multi_tags:',
      '  - alpha',
      '  - "beta:2"',
      "  - 'gamma'",
      '...',
      '',
      '# Report Heading',
    ].join('\r\n');

    const segs = parseMarkdownSegments(md);
    expect(segs.length).toBeGreaterThanOrEqual(2);
    expect(segs[0]?.kind).toBe('frontmatter');
    if (segs[0]?.kind === 'frontmatter') {
      const map = new Map(segs[0].entries.map((e) => [e.key, e.value]));
      expect(map.get('ticket')).toBe('AG-22');
      expect(map.get('created_at')).toBe('2026-12-24T13:18:00+09:00');
      expect(map.get('spec_url')).toBe('https://example.com:8080/a:b#anchor');
      expect(map.get('double_quoted')).toBe('hello: world');
      expect(map.get('single_quoted')).toBe('plan-mode');
      expect(map.get('mismatched_quote')).toBe('"abc\'');
      expect(map.get('color')).toBe('#ff0000');
      expect(map.get('inline_tags')).toEqual(['guard', 'AG-22', 'hotl-review']);
      expect(map.get('empty_inline')).toEqual([]);
      expect(map.get('multi_tags')).toEqual(['alpha', 'beta:2', 'gamma']);
    }

    expect(segs[1]?.kind).toBe('html');
    if (segs[1]?.kind === 'html') {
      expect(segs[1].html).toContain('<h1>Report Heading</h1>');
      expect(segs[1].html).not.toContain('AG-22');
    }
  });

  it('EDGE CASE: handles quoted items containing commas inside inline arrays without corrupting items', () => {
    const md = [
      '---',
      'tags: ["foo, bar", \'baz, qux\', plain]',
      '---',
      '',
      'Body',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs[0]?.kind).toBe('frontmatter');
    if (segs[0]?.kind === 'frontmatter') {
      expect(segs[0].entries).toEqual([
        { key: 'tags', value: ['foo, bar', 'baz, qux', 'plain'] },
      ]);
    }
  });

  it('EDGE CASE: handles frontmatter-only document with closing --- at EOF (no trailing newline)', () => {
    const md = '---\nticket: AG-34\nverdict: APPROVED\n---';
    const segs = parseMarkdownSegments(md);
    expect(segs).toEqual([
      {
        kind: 'frontmatter',
        entries: [
          { key: 'ticket', value: 'AG-34' },
          { key: 'verdict', value: 'APPROVED' },
        ],
      },
    ]);
  });

  it('SAFE FALLBACK: does NOT treat leading horizontal rule + prose, mid-doc ---, unclosed ---, empty frontmatter, or orphan list as frontmatter', () => {
    const cases: Array<{ name: string; md: string; expectHtmlContains: string }> = [
      {
        name: 'leading HR with prose and second HR',
        md: '---\n\n# Not Frontmatter\n\nJust regular prose.\n\n---',
        expectHtmlContains: '<hr>',
      },
      {
        name: 'frontmatter not at document start',
        md: '# Title\n\n---\nticket: AG-22\n---',
        expectHtmlContains: '<h1>Title</h1>',
      },
      {
        name: 'unclosed frontmatter',
        md: '---\nticket: AG-22\nverdict: PASS\n\n# Still body',
        expectHtmlContains: 'Still body',
      },
      {
        name: 'empty frontmatter (no entries)',
        md: '---\n---',
        expectHtmlContains: '<hr>',
      },
      {
        name: 'comment-only frontmatter (0 valid entries)',
        md: '---\n# just a comment\n\n---\n\nBody text',
        expectHtmlContains: 'Body text',
      },
      {
        name: 'orphan list item without preceding key',
        md: '---\n- orphan\nticket: AG-22\n---\n\nBody',
        expectHtmlContains: 'Body',
      },
    ];

    for (const tc of cases) {
      const segs = parseMarkdownSegments(tc.md);
      expect(
        segs.some((s) => s.kind === 'frontmatter'),
        `Case "${tc.name}" MUST NOT emit a frontmatter segment`,
      ).toBe(false);
      const allHtml = segs
        .filter((s): s is Extract<typeof s, { kind: 'html' }> => s.kind === 'html')
        .map((s) => s.html)
        .join('');
      expect(allHtml, `Case "${tc.name}" should preserve markdown output`).toContain(tc.expectHtmlContains);
    }
  });

  it('DoS GUARD: enforces 200-line and 16,384-char limits on frontmatter and falls back safely when exceeded', () => {
    // 201 lines inside frontmatter -> exceeds 200-line limit
    const overLines = [
      '---',
      ...Array.from({ length: 201 }, (_, i) => `k${i}: v${i}`),
      '---',
      '',
      'Fallback body',
    ].join('\n');
    const overLineSegs = parseMarkdownSegments(overLines);
    expect(overLineSegs.some((s) => s.kind === 'frontmatter')).toBe(false);

    // > 16,384 chars inside frontmatter -> exceeds 16,384-char limit
    const overChars = `---\nbig: ${'x'.repeat(16_390)}\n---\n\nFallback body`;
    const overCharSegs = parseMarkdownSegments(overChars);
    expect(overCharSegs.some((s) => s.kind === 'frontmatter')).toBe(false);

    // Within limits (190 lines) -> parses cleanly
    const withinLines = [
      '---',
      ...Array.from({ length: 190 }, (_, i) => `k${i}: v${i}`),
      '---',
      '',
      'OK body',
    ].join('\n');
    const withinSegs = parseMarkdownSegments(withinLines);
    expect(withinSegs[0]?.kind).toBe('frontmatter');
  });

  it('SECURITY: safely handles prototype-pollution keys without corrupting Object.prototype', () => {
    const md = [
      '---',
      '__proto__: polluted',
      'constructor: polluted',
      'toString: polluted',
      '---',
      '',
      'Safe body',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs[0]?.kind).toBe('frontmatter');
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
    expect(Object.prototype.toString.call({})).toBe('[object Object]');
  });

  it('DEEP EDGE CASES: list items with colons/URLs, value containing ---, multiple lists, empty scalar before next key, invalid empty key fallback, unclosed inline array', () => {
    // 1. Multiline list item containing colons/URLs + value containing '---' + multiple lists + empty key before next key
    const md = [
      '---',
      'summary: "before --- after"',
      'empty_key:',
      'next_key: value',
      'links:',
      '  - https://example.com:8080/a:b',
      '  - "key: inside list"',
      'verdict: PASS',
      'reviewers:',
      '  - alice',
      '  - bob',
      'unclosed_arr: [a, b',
      '---',
      '',
      '---',
      '',
      'After HR',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs[0]?.kind).toBe('frontmatter');
    if (segs[0]?.kind === 'frontmatter') {
      const map = new Map(segs[0].entries.map((e) => [e.key, e.value]));
      expect(map.get('summary')).toBe('before --- after');
      expect(map.get('next_key')).toBe('value');
      expect(map.get('links'), 'BUG: list item with colon/URL misparsed as key-value!').toEqual([
        'https://example.com:8080/a:b',
        'key: inside list',
      ]);
      expect(map.get('verdict')).toBe('PASS');
      expect(map.get('reviewers')).toEqual(['alice', 'bob']);
      expect(map.get('unclosed_arr')).toBe('[a, b');
    }
    const htmlJoined = segs
      .filter((s): s is Extract<typeof s, { kind: 'html' }> => s.kind === 'html')
      .map((s) => s.html)
      .join('');
    expect(htmlJoined).toContain('<hr>');
    expect(htmlJoined).toContain('After HR');

    // 2. Invalid key starting with ':' (empty key) -> must NOT emit empty key entry, should fall back
    const invalidKeyMd = '---\n: empty-key\nticket: AG-34\n---\n\nBody';
    const invalidSegs = parseMarkdownSegments(invalidKeyMd);
    expect(invalidSegs.some((s) => s.kind === 'frontmatter')).toBe(false);

    // 3. Closing --- followed by non-whitespace text is NOT a closing delimiter
    const fakeCloseMd = '---\nticket: AG-34\n--- extra text\n---\n\nBody';
    const fakeCloseSegs = parseMarkdownSegments(fakeCloseMd);
    expect(fakeCloseSegs.some((s) => s.kind === 'frontmatter')).toBe(false);
  });
});

describe('utils/markdown.ts — Obsidian Callouts Parsing, Tone Mapping, Nesting & Security', () => {
  it('maps all documented Obsidian callout types (case-insensitive) and unknown types to the 6 semantic tones', () => {
    const expected: Record<string, string[]> = {
      danger: ['danger', 'DANGER', 'error', 'failure', 'fail', 'missing', 'bug'],
      warning: ['warning', 'WaRnInG', 'caution', 'attention'],
      success: ['success', 'check', 'done'],
      tip: ['tip', 'hint', 'important'],
      info: ['info', 'note', 'abstract', 'summary', 'tldr', 'todo', 'question', 'help', 'faq', 'example'],
      note: ['quote', 'cite', 'unknown-custom', 'my_type_1'],
    };

    for (const [tone, types] of Object.entries(expected)) {
      for (const t of types) {
        expect(resolveCalloutTone(t), `type "${t}" -> tone "${tone}"`).toBe(tone);
      }
    }
    expect(getMarkdownProseClass(false)).toContain('text-body');
    expect(getMarkdownProseClass(true)).toContain('text-meta');
  });

  it('parses fold modifiers (+, -, none), default title fallback, 1-line title-only callout, and rejects invalid markers', () => {
    const md = [
      '> [!DANGER]+ Finding `PLAN_FINDER` **P0** [spec](https://example.com/p0)',
      '> First continuation line',
      '>',
      '> - Bullet 1',
      '> - Bullet 2',
      '',
      '> [!warning]',
      '> Default title body',
      '',
      '> [!tip]- Only title collapsed',
      '',
      '> [!info]+   ',
      '> Blank title with fold',
      '',
      '> [!note]x Invalid fold char stays blockquote',
      '',
      '> [!note]+NoSpace stays blockquote',
      '',
      '> [!123bad] Digit start stays blockquote',
      '',
      '> Plain blockquote',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    const callouts = segs.filter((s): s is Extract<typeof s, { kind: 'callout' }> => s.kind === 'callout');
    expect(callouts).toHaveLength(4);

    // 1. danger + inline markdown title + multiline continuation + list
    expect(callouts[0]).toMatchObject({
      calloutType: 'danger',
      tone: 'danger',
      fold: 'open',
    });
    expect(callouts[0]!.titleHtml).toContain('<code>PLAN_FINDER</code>');
    expect(callouts[0]!.titleHtml).toContain('<strong>P0</strong>');
    expect(callouts[0]!.titleHtml).toContain('<a href="https://example.com/p0" target="_blank" rel="noopener noreferrer">spec</a>');
    expect(callouts[0]!.titleHtml).not.toContain('First continuation line');
    expect(callouts[0]!.bodyHtml).toContain('First continuation line');
    expect(callouts[0]!.bodyHtml).toContain('<ul>');
    expect(callouts[0]!.bodyHtml).toContain('Bullet 1');

    // 2. empty title fallback -> Warning
    expect(callouts[1]).toMatchObject({
      calloutType: 'warning',
      tone: 'warning',
      fold: 'none',
    });
    expect(callouts[1]!.titleHtml).toContain('Warning');
    expect(callouts[1]!.bodyHtml).toContain('Default title body');

    // 3. 1-line title-only callout -> empty bodyHtml
    expect(callouts[2]).toMatchObject({
      calloutType: 'tip',
      tone: 'tip',
      fold: 'closed',
      bodyHtml: '',
    });
    expect(callouts[2]!.titleHtml).toContain('Only title collapsed');

    // 4. whitespace-only title with fold -> falls back to default label Info
    expect(callouts[3]).toMatchObject({
      calloutType: 'info',
      tone: 'info',
      fold: 'open',
    });
    expect(callouts[3]!.titleHtml.trim()).toBe('Info');
    expect(callouts[3]!.bodyHtml).toContain('Blank title with fold');

    // Invalid callout syntax & plain quote remain ordinary HTML blockquotes
    const htmlJoined = segs
      .filter((s): s is Extract<typeof s, { kind: 'html' }> => s.kind === 'html')
      .map((s) => s.html)
      .join('');
    expect(htmlJoined).toContain('[!note]x Invalid fold char stays blockquote');
    expect(htmlJoined).toContain('[!note]+NoSpace stays blockquote');
    expect(htmlJoined).toContain('[!123bad] Digit start stays blockquote');
    expect(htmlJoined).toContain('Plain blockquote');
  });

  it('NESTING & COMPLEX BODY: preserves nested blockquote, table, fenced code block inside callout AND does NOT break on nested callouts in list/blockquote', () => {
    const md = [
      '> [!example] Rich Body',
      '>',
      '> | Col A | Col B |',
      '> | --- | --- |',
      '> | 1 | 2 |',
      '>',
      '> ```ts',
      '> const ok = true;',
      '> ```',
      '>',
      '> > Nested inner quote inside callout',
      '>',
      '> After nested quote',
      '',
      '- List item',
      '  > [!note] Callout inside list item',
      '  > List callout body',
      '',
      '> Outer regular quote',
      '>',
      '> > [!warning] Nested callout inside regular quote',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    const callouts = segs.filter((s): s is Extract<typeof s, { kind: 'callout' }> => s.kind === 'callout');
    // ONLY the top-level [!example] callout should be extracted!
    expect(callouts).toHaveLength(1);
    const body = callouts[0]!.bodyHtml;
    expect(body).toContain('<div class="overflow-x-auto"><table>');
    expect(body).toContain('<pre>');
    expect(body).toContain('const ok = true;');
    expect(body).toContain('<blockquote>');
    expect(body).toContain('Nested inner quote inside callout');
    expect(body, 'BUG: nested blockquote prematurely closed outer callout!').toContain('After nested quote');

    const htmlJoined = segs
      .filter((s): s is Extract<typeof s, { kind: 'html' }> => s.kind === 'html')
      .map((s) => s.html)
      .join('');
    expect(htmlJoined).toContain('Callout inside list item');
    expect(htmlJoined).toContain('Nested callout inside regular quote');
  });

  it('EDGE CASE: resolves bottom-of-document reference-style links in BOTH callout title, first-paragraph continuation, and subsequent body paragraphs', () => {
    const md = [
      '> [!info] Title [RefT][ref-t]',
      '> Continuation [RefC][ref-c]',
      '>',
      '> Body paragraph [RefB][ref-b]',
      '',
      '[ref-t]: https://example.com/title',
      '[ref-c]: https://example.com/cont',
      '[ref-b]: https://example.com/body',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    const callout = segs.find((s): s is Extract<typeof s, { kind: 'callout' }> => s.kind === 'callout');
    expect(callout).toBeDefined();
    expect(callout!.titleHtml).toContain('href="https://example.com/title"');
    expect(callout!.titleHtml).toContain('target="_blank"');
    expect(callout!.bodyHtml).toContain('href="https://example.com/cont"');
    expect(callout!.bodyHtml).toContain('target="_blank"');
    expect(callout!.bodyHtml).toContain('href="https://example.com/body"');
    expect(callout!.bodyHtml).toContain('target="_blank"');
  });

  it('SECURITY: blocks XSS (<script>, <img onerror>, javascript:, hostless/backslash URLs) in BOTH callout titleHtml and bodyHtml', () => {
    const md = [
      '> [!danger]+ <script>alert(1)</script><img src=x onerror=alert(1)> [bad](javascript:alert(2)) [hl](http:///etc/passwd) [bs](http://\\evil.com/x)',
      '> <script>alert(3)</script><svg onload=alert(4)> [bad2](javascript:alert(5)) [hl2](http:///etc/passwd)',
      '>',
      '> <iframe src="https://evil.com"></iframe> [data](data:text/html,<script>alert(6)</script>)',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    const callout = segs.find((s): s is Extract<typeof s, { kind: 'callout' }> => s.kind === 'callout');
    expect(callout).toBeDefined();

    for (const [label, html] of [
      ['titleHtml', callout!.titleHtml],
      ['bodyHtml', callout!.bodyHtml],
    ] as const) {
      expect(html, `${label} must strip script`).not.toContain('<script');
      expect(html, `${label} must strip img`).not.toContain('<img');
      expect(html, `${label} must strip svg`).not.toContain('<svg');
      expect(html, `${label} must strip iframe`).not.toContain('<iframe');
      expect(html, `${label} must strip javascript:`).not.toContain('href="javascript:');
      expect(html, `${label} must strip data:`).not.toContain('href="data:');
      expect(html, `${label} must not target=_blank hostless`).not.toMatch(/href="http:\/\/\/etc\/passwd"[^>]*target="_blank"/);
      expect(html, `${label} must not target=_blank backslash`).not.toMatch(/href="http:\/\/%5Cevil\.com\/x"[^>]*target="_blank"/);
    }
  });

  it('INTERLEAVING: maintains exact segment ordering and Mermaid index numbering alongside Frontmatter and Callouts', () => {
    const md = [
      '---',
      'ticket: AG-34',
      'verdict: APPROVED',
      '---',
      '',
      '> [!success] Summary',
      '> All checks green.',
      '',
      '```mermaid',
      'graph LR',
      '  A --> B',
      '```',
      '',
      '> [!info]- Details',
      '> Hidden details.',
      '',
      '```mermaid',
      'graph TD',
      '  C --> D',
      '```',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    expect(segs.map((s) => s.kind)).toEqual(['frontmatter', 'callout', 'mermaid', 'callout', 'mermaid']);
    const mermaids = segs.filter((s): s is Extract<typeof s, { kind: 'mermaid' }> => s.kind === 'mermaid');
    expect(mermaids.map((m) => m.index)).toEqual([0, 1]);
  });

  it('DEEP EDGE CASES: list directly on line 2 (no blank line), mermaid code fence inside callout stays code block, escaped \\[!danger] stays blockquote, special chars in title', () => {
    const md = [
      '> [!danger]+ Findings: $100 & <raw-tag>',
      '> - Immediate item 1',
      '> - Immediate item 2',
      '',
      '> [!info] Mermaid Inside Callout',
      '> ```mermaid',
      '> graph TD',
      '>   A --> B',
      '> ```',
      '',
      '> \\[!danger] Escaped marker is regular quote',
    ].join('\n');

    const segs = parseMarkdownSegments(md);
    const callouts = segs.filter((s): s is Extract<typeof s, { kind: 'callout' }> => s.kind === 'callout');
    const mermaids = segs.filter((s) => s.kind === 'mermaid');
    expect(callouts).toHaveLength(2);
    expect(mermaids).toHaveLength(0);

    // 1. Immediate list + escaped raw tag in title
    expect(callouts[0]!.titleHtml).toContain('$100');
    expect(callouts[0]!.titleHtml).toContain('&amp;');
    expect(callouts[0]!.titleHtml).not.toContain('<raw-tag>');
    expect(callouts[0]!.bodyHtml).toContain('<ul>');
    expect(callouts[0]!.bodyHtml).toContain('Immediate item 1');

    // 2. Mermaid inside callout renders as <pre><code> without crashing or creating top-level mermaid segment
    expect(callouts[1]!.bodyHtml).toContain('<pre>');
    expect(callouts[1]!.bodyHtml).toContain('A --&gt; B');

    // 3. Escaped marker stays ordinary blockquote
    const htmlJoined = segs
      .filter((s): s is Extract<typeof s, { kind: 'html' }> => s.kind === 'html')
      .map((s) => s.html)
      .join('');
    expect(htmlJoined).toContain('<blockquote>');
    expect(htmlJoined).toContain('Escaped marker is regular quote');
  });
});
