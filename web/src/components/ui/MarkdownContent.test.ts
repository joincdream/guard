import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mockRenderMermaidDiagram = vi.fn();

vi.mock('../../utils/mermaidRenderer', () => ({
  MAX_MERMAID_SOURCE_LENGTH: 20_000,
  renderMermaidDiagram: (...args: unknown[]) => mockRenderMermaidDiagram(...args),
}));

import FilePreviewDrawer from '../file/FilePreviewDrawer.vue';
import BoardViewer from '../thread/BoardViewer.vue';
import MessageCard from '../thread/MessageCard.vue';
import CalloutBlock from './CalloutBlock.vue';
import FrontmatterCard from './FrontmatterCard.vue';
import MarkdownContent from './MarkdownContent.vue';
import MermaidBlock from './MermaidBlock.vue';

describe('MarkdownContent.vue & MermaidBlock.vue — Rendering, Theme Sync, Races & Viewer Integration', () => {
  beforeEach(() => {
    mockRenderMermaidDiagram.mockReset();
    document.documentElement.dataset.theme = 'light';
  });

  afterEach(() => {
    delete document.documentElement.dataset.theme;
    vi.restoreAllMocks();
  });

  it('renders non-Mermaid markdown synchronously without invoking mermaidRenderer and supports compact prop', () => {
    const wNormal = mount(MarkdownContent, {
      props: { content: '# Hello\n\nParagraph' },
    });
    expect(wNormal.find('h1').text()).toBe('Hello');
    expect(wNormal.html()).toContain('text-body');
    expect(mockRenderMermaidDiagram).not.toHaveBeenCalled();
    wNormal.unmount();

    const wCompact = mount(MarkdownContent, {
      props: { content: 'Compact body', compact: true },
    });
    expect(wCompact.text()).toContain('Compact body');
    expect(wCompact.html()).toContain('text-meta');
    expect(mockRenderMermaidDiagram).not.toHaveBeenCalled();
    wCompact.unmount();
  });

  it('MermaidBlock shows loading state, renders SVG on success, and toggles 코드 보기 / 차트 보기 without redundant re-renders', async () => {
    let resolveSvg!: (svg: string) => void;
    mockRenderMermaidDiagram.mockImplementationOnce(
      () =>
        new Promise<string>((resolve) => {
          resolveSvg = resolve;
        }),
    );

    const src = 'flowchart LR\n  PLAN --> DEV';
    const wrapper = mount(MermaidBlock, { props: { source: src } });

    // Loading state visible before resolve
    expect(wrapper.text()).toContain('렌더링하는 중');
    expect(mockRenderMermaidDiagram).toHaveBeenCalledTimes(1);
    expect(mockRenderMermaidDiagram).toHaveBeenCalledWith(src, 'default');

    resolveSvg('<svg data-test="ok-chart"><text>PLAN_TO_DEV</text></svg>');
    await flushPromises();

    expect(wrapper.find('svg[data-test="ok-chart"]').exists()).toBe(true);
    expect(wrapper.text()).not.toContain('렌더링하는 중');

    // Toggle to source code view
    const codeBtn = wrapper.findAll('button').find((b) => b.text().includes('코드 보기'));
    expect(codeBtn).toBeDefined();
    await codeBtn!.trigger('click');
    expect(wrapper.find('pre').text()).toContain('PLAN --> DEV');
    expect(wrapper.find('svg[data-test="ok-chart"]').exists()).toBe(false);

    // Toggle back to chart view -> MUST NOT re-invoke renderMermaidDiagram
    const chartBtn = wrapper.findAll('button').find((b) => b.text().includes('차트 보기'));
    expect(chartBtn).toBeDefined();
    await chartBtn!.trigger('click');
    expect(wrapper.find('svg[data-test="ok-chart"]').exists()).toBe(true);
    expect(mockRenderMermaidDiagram).toHaveBeenCalledTimes(1);

    wrapper.unmount();
  });

  it('MermaidBlock falls back to error banner + raw source code on syntax error without breaking sibling markdown or diagrams', async () => {
    mockRenderMermaidDiagram
      .mockRejectedValueOnce(new Error('Parse error on line 1'))
      .mockResolvedValueOnce('<svg data-test="second-ok"><text>OK_2</text></svg>');

    const md = [
      'Before section',
      '',
      '```mermaid',
      'broken %%% syntax',
      '```',
      '',
      '```mermaid',
      'graph TD',
      '  Good --> Node',
      '```',
      '',
      'After section',
    ].join('\n');

    const wrapper = mount(MarkdownContent, { props: { content: md } });
    await flushPromises();

    const text = wrapper.text();
    expect(text).toContain('Before section');
    expect(text).toContain('After section');
    expect(text).toContain('Mermaid 차트를 렌더링할 수 없습니다');
    expect(text).toContain('Parse error on line 1');
    expect(text).toContain('broken %%% syntax');
    // Second diagram still rendered normally despite first diagram's error!
    expect(wrapper.find('svg[data-test="second-ok"]').exists()).toBe(true);
    wrapper.unmount();
  });

  it('reacts to document.documentElement data-theme changes (light <-> dark), ignores unrelated attributes, and disconnects MutationObserver on unmount', async () => {
    mockRenderMermaidDiagram
      .mockResolvedValueOnce('<svg data-theme-out="light"></svg>')
      .mockResolvedValueOnce('<svg data-theme-out="dark"></svg>');

    const wrapper = mount(MermaidBlock, { props: { source: 'graph TD\nA-->B' } });
    await flushPromises();
    expect(mockRenderMermaidDiagram).toHaveBeenLastCalledWith('graph TD\nA-->B', 'default');
    expect(wrapper.find('svg[data-theme-out="light"]').exists()).toBe(true);

    // Unrelated attribute mutation MUST NOT trigger re-render
    document.documentElement.setAttribute('lang', 'ko');
    await flushPromises();
    expect(mockRenderMermaidDiagram).toHaveBeenCalledTimes(1);

    // Switch theme to dark while user is viewing source -> keeps showSource=true and still re-renders dark SVG in background
    const codeBtn = wrapper.findAll('button').find((b) => b.text().includes('코드 보기'));
    await codeBtn!.trigger('click');
    expect(wrapper.find('pre').exists()).toBe(true);

    document.documentElement.dataset.theme = 'dark';
    await flushPromises();
    expect(mockRenderMermaidDiagram).toHaveBeenCalledTimes(2);
    expect(mockRenderMermaidDiagram).toHaveBeenLastCalledWith('graph TD\nA-->B', 'dark');
    expect(wrapper.find('pre').exists()).toBe(true);

    // Switch back to chart view -> displays freshly rendered dark SVG
    const chartBtn = wrapper.findAll('button').find((b) => b.text().includes('차트 보기'));
    await chartBtn!.trigger('click');
    expect(wrapper.find('svg[data-theme-out="dark"]').exists()).toBe(true);

    // Unmount -> MutationObserver disconnected; further theme changes MUST NOT invoke renderer!
    wrapper.unmount();
    document.documentElement.dataset.theme = 'light';
    await flushPromises();
    expect(mockRenderMermaidDiagram).toHaveBeenCalledTimes(2);
  });

  it('2ND-ORDER RACE PROBE: discards stale render results & errors across rapid source/theme switches, unmounts cleanly, and resets showSource on source change', async () => {
    let resolveFirst!: (svg: string) => void;
    let rejectSecond!: (err: Error) => void;

    mockRenderMermaidDiagram
      .mockImplementationOnce(
        () =>
          new Promise<string>((resolve) => {
            resolveFirst = resolve;
          }),
      )
      .mockResolvedValueOnce('<svg data-chart="fresh-2"></svg>')
      .mockImplementationOnce(
        () =>
          new Promise<string>((_, reject) => {
            rejectSecond = reject;
          }),
      )
      .mockResolvedValueOnce('<svg data-chart="fresh-4"></svg>');

    const wrapper = mount(MermaidBlock, { props: { source: 'graph TD\nOLD-->1' } });

    // 1. Rapid source switch before slow 1st render resolves
    await wrapper.setProps({ source: 'graph TD\nNEW-->2' });
    await flushPromises();
    expect(wrapper.find('svg[data-chart="fresh-2"]').exists()).toBe(true);

    // Stale 1st render resolves late -> MUST NOT overwrite fresh-2!
    resolveFirst('<svg data-chart="stale-1"></svg>');
    await flushPromises();
    expect(wrapper.find('svg[data-chart="fresh-2"]').exists()).toBe(true);
    expect(wrapper.find('svg[data-chart="stale-1"]').exists()).toBe(false);

    // 2. User toggles to '코드 보기', then source changes to a new diagram (e.g., switching files)
    //    -> showSource MUST reset to false so new file shows chart instead of staying stuck in code view!
    const codeBtn = wrapper.findAll('button').find((b) => b.text().includes('코드 보기'));
    await codeBtn!.trigger('click');
    expect(wrapper.find('pre').exists()).toBe(true);

    // Start slow 3rd render (will reject later), then immediately switch to 4th (succeeds)
    await wrapper.setProps({ source: 'graph TD\nSLOW_ERR-->3' });
    await wrapper.setProps({ source: 'graph TD\nFINAL-->4' });
    await flushPromises();

    // Late rejection of 3rd render MUST NOT overwrite 4th render's SVG!
    rejectSecond(new Error('stale error 3'));
    await flushPromises();

    expect(wrapper.text()).not.toContain('stale error 3');
    expect(wrapper.find('svg[data-chart="fresh-4"]').exists(), '2ND-ORDER BUG: showSource stayed stuck in code mode after source prop changed!').toBe(true);

    // 3. Unmount while render is pending -> resolving/rejecting late must not throw
    let resolveAfterUnmount!: (svg: string) => void;
    mockRenderMermaidDiagram.mockImplementationOnce(
      () =>
        new Promise<string>((resolve) => {
          resolveAfterUnmount = resolve;
        }),
    );
    await wrapper.setProps({ source: 'graph TD\nUNMOUNT-->5' });
    wrapper.unmount();
    resolveAfterUnmount('<svg>ghost</svg>');
    await flushPromises();
  });

  it('4-Viewer Integration: FilePreviewDrawer (preview vs raw), BoardViewer, and MessageCard all render Mermaid via shared MarkdownContent', async () => {
    mockRenderMermaidDiagram.mockResolvedValue('<svg data-integrated="yes"></svg>');
    const mdWithMermaid = '# Architecture\n\n```mermaid\ngraph LR\n  A --> B\n```';

    // 1. FilePreviewDrawer: renders Mermaid in preview, switches to raw <pre> in raw mode
    const wDrawer = mount(FilePreviewDrawer, {
      props: {
        open: true,
        path: 'doc/arch.md',
        file: { path: 'doc/arch.md', size_bytes: 64, content_type: 'text/markdown', content: mdWithMermaid },
        loading: false,
        error: null,
      },
      global: { stubs: { teleport: true } },
    });
    await flushPromises();
    expect(wDrawer.find('svg[data-integrated="yes"]').exists()).toBe(true);
    const rawBtn = wDrawer.find('[role="group"][aria-label="보기 모드"]').findAll('button').find((b) => b.text().trim() === '원문');
    await rawBtn!.trigger('click');
    expect(wDrawer.find('svg[data-integrated="yes"]').exists()).toBe(false);
    expect(wDrawer.find('pre').text()).toContain('```mermaid');
    wDrawer.unmount();

    // 2. BoardViewer: renders Mermaid
    const wBoard = mount(BoardViewer, {
      props: { boardPath: '.guard/board/r1.md', markdown: mdWithMermaid },
    });
    await flushPromises();
    expect(wBoard.find('svg[data-integrated="yes"]').exists()).toBe(true);
    wBoard.unmount();

    // 3. MessageCard: renders Mermaid in payload
    const wMsg = mount(MessageCard, {
      props: {
        message: {
          id: 'm1',
          root_id: 'r1',
          board_path: '.guard/board/r1.md',
          type: 'task',
          from: { mode: 'plan' },
          to: { mode: 'dev' },
          summary: 'With diagram',
          payload: mdWithMermaid,
          status: 'sent',
          created_at: '2026-12-24T00:00:00Z',
          updated_at: '2026-12-24T00:00:00Z',
        },
        actionPendingId: null,
        canDelete: false,
      },
    });
    await flushPromises();
    expect(wMsg.find('svg[data-integrated="yes"]').exists()).toBe(true);
    wMsg.unmount();
  });
});

describe('FrontmatterCard.vue & CalloutBlock.vue — Obsidian Rendering, State Reset, Edge Cases & XSS Defense', () => {
  beforeEach(() => {
    mockRenderMermaidDiagram.mockReset();
    document.documentElement.dataset.theme = 'light';
  });

  afterEach(() => {
    delete document.documentElement.dataset.theme;
    vi.restoreAllMocks();
  });

  it('FrontmatterCard renders count, collapses/expands via aria-expanded, styles verdict/p0/p1/p2/tags, and supports compact layout', async () => {
    const wrapper = mount(FrontmatterCard, {
      props: {
        entries: [
          { key: 'ticket', value: 'AG-34' },
          { key: 'verdict', value: 'REQUEST_CHANGES' },
          { key: 'p0', value: '2' },
          { key: 'p1', value: '0' },
          { key: 'p2', value: '3' },
          { key: 'tags', value: ['guard', 'hotl-review'] },
        ],
      },
    });

    expect(wrapper.text()).toContain('문서 속성 (6)');
    const toggleBtn = wrapper.find('button[type="button"]');
    expect(toggleBtn.attributes('aria-expanded')).toBe('true');

    // Header summary verdict badge + property cell verdict badge -> status-blocked
    expect(wrapper.html()).toContain('bg-status-blocked-bg');
    expect(wrapper.html()).toContain('text-status-blocked');
    // p2 > 0 -> text-status-wait
    expect(wrapper.html()).toContain('text-status-wait');
    // Tags rendered as chips
    expect(wrapper.text()).toContain('guard');
    expect(wrapper.text()).toContain('hotl-review');
    // Non-compact grid uses sm:grid-cols-2
    expect(wrapper.html()).toContain('sm:grid-cols-2');

    // Collapse -> aria-expanded false, grid hidden (header summary verdict still visible!)
    await toggleBtn.trigger('click');
    expect(toggleBtn.attributes('aria-expanded')).toBe('false');
    expect(wrapper.text()).not.toContain('AG-34');
    expect(wrapper.text()).toContain('REQUEST_CHANGES');

    // Re-expand -> entries visible again
    await toggleBtn.trigger('click');
    expect(toggleBtn.attributes('aria-expanded')).toBe('true');
    expect(wrapper.text()).toContain('AG-34');
    wrapper.unmount();

    // APPROVED verdict -> status-active, compact=true -> grid-cols-1 without sm:grid-cols-2
    const wApproved = mount(FrontmatterCard, {
      props: {
        compact: true,
        entries: [
          { key: 'verdict', value: 'APPROVED' },
          { key: 'p0', value: '0' },
        ],
      },
    });
    expect(wApproved.html()).toContain('bg-status-active-bg');
    expect(wApproved.html()).toContain('text-status-active');
    expect(wApproved.html()).not.toContain('sm:grid-cols-2');
    expect(wApproved.html()).not.toContain('text-status-blocked');
    wApproved.unmount();

    // Unknown verdict -> status-info; negative or non-numeric p0 -> NOT status-blocked
    const wOther = mount(FrontmatterCard, {
      props: {
        entries: [
          { key: 'verdict', value: 'IN_REVIEW' },
          { key: 'p0', value: '-1' },
          { key: 'p1', value: 'N/A' },
          { key: 'empty_tags', value: [] },
        ],
      },
    });
    expect(wOther.html()).toContain('bg-status-info-bg');
    expect(wOther.html()).toContain('text-status-info');
    expect(wOther.html()).not.toContain('text-status-blocked');
    wOther.unmount();

    // All documented verdict keywords (case-insensitive)
    for (const activeVerdict of ['PASS', 'approved', 'pass']) {
      const w = mount(FrontmatterCard, { props: { entries: [{ key: 'verdict', value: activeVerdict }] } });
      expect(w.html(), `verdict=${activeVerdict} -> status-active`).toContain('bg-status-active-bg');
      w.unmount();
    }
    for (const blockedVerdict of ['CHANGES_REQUESTED', 'REJECTED', 'FAIL', 'request_changes', 'fail']) {
      const w = mount(FrontmatterCard, { props: { entries: [{ key: 'verdict', value: blockedVerdict }] } });
      expect(w.html(), `verdict=${blockedVerdict} -> status-blocked`).toContain('bg-status-blocked-bg');
      w.unmount();
    }
  });

  it('EDGE CASE / CRASH PROBE: FrontmatterCard handles array-valued verdict/p0 and escapes XSS payloads strictly as text', () => {
    const xss = '<script>alert(1)</script><img src=x onerror=alert(1)>';
    const wrapper = mount(FrontmatterCard, {
      props: {
        entries: [
          { key: 'verdict', value: ['APPROVED', 'PASS'] },
          { key: 'p0', value: ['1', '2'] },
          { key: xss, value: xss },
          { key: 'evil_tags', value: [xss] },
        ],
      },
    });

    expect(wrapper.findAll('script')).toHaveLength(0);
    expect(wrapper.findAll('img')).toHaveLength(0);
    expect(wrapper.text()).toContain(xss);
    expect(wrapper.text()).toContain('APPROVED');
    wrapper.unmount();
  });

  it('CalloutBlock supports all 6 tones, static vs foldable (+ / -) toggling, title-only foldable edge case, and state reset on prop change', async () => {
    const tones: Array<{ tone: 'danger' | 'warning' | 'info' | 'success' | 'tip' | 'note'; token: string }> = [
      { tone: 'danger', token: 'border-status-blocked-border' },
      { tone: 'warning', token: 'border-status-wait-border' },
      { tone: 'success', token: 'border-status-active-border' },
      { tone: 'tip', token: 'border-status-waiting-border' },
      { tone: 'info', token: 'border-status-info-border' },
      { tone: 'note', token: 'border-border-strong' },
    ];

    for (const { tone, token } of tones) {
      const w = mount(CalloutBlock, {
        props: {
          calloutType: tone,
          tone,
          titleHtml: `Title ${tone}`,
          fold: 'none',
          bodyHtml: '<p>Body text</p>',
        },
      });
      expect(w.html()).toContain('border-l-4');
      expect(w.html()).toContain(token);
      // fold='none' -> static header (NO toggle button), body always visible
      expect(w.find('button').exists()).toBe(false);
      expect(w.text()).toContain('Body text');
      w.unmount();
    }

    // fold='open' (+) -> default expanded, click collapses
    const wOpen = mount(CalloutBlock, {
      props: {
        calloutType: 'danger',
        tone: 'danger',
        titleHtml: 'Open <code>X</code>',
        fold: 'open',
        bodyHtml: '<p>Open body</p>',
        compact: true,
      },
    });
    const openBtn = wOpen.find('button[type="button"]');
    expect(openBtn.attributes('aria-expanded')).toBe('true');
    expect(wOpen.text()).toContain('Open body');
    expect(wOpen.html()).toContain('text-meta');
    await openBtn.trigger('click');
    expect(openBtn.attributes('aria-expanded')).toBe('false');
    expect(wOpen.text()).not.toContain('Open body');
    wOpen.unmount();

    // 2ND-ORDER STATE RESET PROBE: user expands a closed (-) callout, then content switches to another closed (-) callout -> MUST reset to collapsed!
    const wMd = mount(MarkdownContent, {
      props: { content: '> [!info]- Secret A\n> Body A' },
    });
    const btnA = wMd.find('button[type="button"]');
    expect(btnA.attributes('aria-expanded')).toBe('false');
    expect(wMd.text()).not.toContain('Body A');

    await btnA.trigger('click');
    expect(btnA.attributes('aria-expanded')).toBe('true');
    expect(wMd.text()).toContain('Body A');

    await wMd.setProps({ content: '> [!info]- Secret B\n> Body B' });
    const btnB = wMd.find('button[type="button"]');
    expect(btnB.attributes('aria-expanded'), '2ND-ORDER BUG: CalloutBlock stayed expanded when switching to a new closed callout!').toBe('false');
    expect(wMd.text()).not.toContain('Body B');
    wMd.unmount();

    // Title-only foldable callout -> toggling does not crash or render empty body
    const wTitleOnly = mount(CalloutBlock, {
      props: {
        calloutType: 'info',
        tone: 'info',
        titleHtml: 'No body',
        fold: 'closed',
        bodyHtml: '',
      },
    });
    const tBtn = wTitleOnly.find('button[type="button"]');
    await tBtn.trigger('click');
    expect(tBtn.attributes('aria-expanded')).toBe('true');
    expect(wTitleOnly.text()).toContain('No body');
    wTitleOnly.unmount();
  });

  it('End-to-End Obsidian Integration: FilePreviewDrawer (preview vs raw), BoardViewer, and MessageCard render Frontmatter + Callouts + Mermaid', async () => {
    mockRenderMermaidDiagram.mockResolvedValue('<svg data-obsidian-mmd="ok"></svg>');
    const obsidianReport = [
      '---',
      'ticket: AG-34',
      'verdict: APPROVED',
      'p0: 0',
      'tags: [obsidian, review]',
      '---',
      '',
      '> [!danger]+ Critical Check `GATE_1`',
      '> - Verified clean',
      '',
      '> [!info]- Collapsed Notes',
      '> Hidden note content',
      '',
      '```mermaid',
      'flowchart LR',
      '  PLAN --> DEV',
      '```',
      '',
      '> Plain regular quote',
    ].join('\n');

    // 1. FilePreviewDrawer: preview renders FrontmatterCard + CalloutBlocks + Mermaid; raw shows original YAML & callout syntax
    const wDrawer = mount(FilePreviewDrawer, {
      props: {
        open: true,
        path: 'doc/review/obsidian.md',
        file: { path: 'doc/review/obsidian.md', size_bytes: obsidianReport.length, content_type: 'text/markdown', content: obsidianReport },
        loading: false,
        error: null,
      },
      global: { stubs: { teleport: true } },
    });
    await flushPromises();
    expect(wDrawer.text()).toContain('문서 속성 (4)');
    expect(wDrawer.text()).toContain('APPROVED');
    expect(wDrawer.text()).toContain('Critical Check GATE_1');
    expect(wDrawer.text()).toContain('Verified clean');
    expect(wDrawer.text()).not.toContain('Hidden note content');
    expect(wDrawer.find('svg[data-obsidian-mmd="ok"]').exists()).toBe(true);
    expect(wDrawer.find('blockquote').text()).toContain('Plain regular quote');

    const rawBtn = wDrawer.find('[role="group"][aria-label="보기 모드"]').findAll('button').find((b) => b.text().trim() === '원문');
    await rawBtn!.trigger('click');
    expect(wDrawer.find('pre').text()).toContain('verdict: APPROVED');
    expect(wDrawer.find('pre').text()).toContain('> [!danger]+ Critical Check `GATE_1`');
    wDrawer.unmount();

    // 2. BoardViewer renders Frontmatter + Callout + Mermaid
    const wBoard = mount(BoardViewer, {
      props: { boardPath: '.guard/board/r1.md', markdown: obsidianReport },
    });
    await flushPromises();
    expect(wBoard.text()).toContain('문서 속성 (4)');
    expect(wBoard.text()).toContain('Critical Check GATE_1');
    expect(wBoard.find('svg[data-obsidian-mmd="ok"]').exists()).toBe(true);
    wBoard.unmount();

    // 3. MessageCard renders Frontmatter + Callout + Mermaid
    const wMsg = mount(MessageCard, {
      props: {
        message: {
          id: 'm-obs',
          root_id: 'r-obs',
          board_path: '.guard/board/r-obs.md',
          type: 'review',
          from: { mode: 'review' },
          to: { mode: 'plan' },
          summary: 'Obsidian report',
          payload: obsidianReport,
          status: 'sent',
          created_at: '2026-12-24T00:00:00Z',
          updated_at: '2026-12-24T00:00:00Z',
        },
        actionPendingId: null,
        canDelete: false,
      },
    });
    await flushPromises();
    expect(wMsg.text()).toContain('문서 속성 (4)');
    expect(wMsg.text()).toContain('Critical Check GATE_1');
    expect(wMsg.find('svg[data-obsidian-mmd="ok"]').exists()).toBe(true);
    wMsg.unmount();
  });
});
