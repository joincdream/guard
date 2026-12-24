import { beforeEach, describe, expect, it, vi } from 'vitest';

const mockInitialize = vi.fn();
const mockRender = vi.fn();

vi.mock('mermaid', () => ({
  default: {
    initialize: mockInitialize,
    render: mockRender,
  },
}));

import { parseMarkdownSegments } from './markdown';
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
