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
