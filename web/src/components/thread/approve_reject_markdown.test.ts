import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mockRenderMermaidDiagram = vi.fn();

vi.mock('../../utils/mermaidRenderer', () => ({
  MAX_MERMAID_SOURCE_LENGTH: 20_000,
  renderMermaidDiagram: (...args: unknown[]) => mockRenderMermaidDiagram(...args),
}));

import type { Message, PipelineStageNode, StageArtifact } from '../../contract/schema';
import MessageCard from './MessageCard.vue';
import StageArtifactCard from './StageArtifactCard.vue';
import StageInspector from './StageInspector.vue';

function makeArtifact(overrides: Partial<StageArtifact> = {}): StageArtifact {
  return {
    direction: 'incoming',
    message_id: 'msg-md-1',
    from_mode: 'plan',
    to_mode: 'dev',
    handoff_type: 'task',
    status: 'sent',
    description: '산출물 기본 제목',
    ...overrides,
  };
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-md-1',
    root_id: 'root-md-1',
    board_path: '.guard/board/root-md-1.md',
    type: 'verify',
    from: { mode: 'dev', session_id: 'dev-1' },
    to: { mode: 'test', session_id: 'test-1' },
    summary: '검증 요청',
    status: 'sent',
    created_at: '2026-12-24T03:00:00Z',
    updated_at: '2026-12-24T03:00:00Z',
    ...overrides,
  };
}

const RICH_MD_WITH_XSS = [
  '  ',
  '**필수 검증 항목** (`go test -race`):',
  '',
  '- 항목 1: *경계값* 확인',
  '- 항목 2: [공식 스펙](https://example.com/spec)',
  '',
  '1. 순서 A',
  '2. 순서 B',
  '',
  '> 인용 주의사항',
  '',
  '| 구분 | 기대값 |',
  '| - | - |',
  '| XSS | 차단 |',
  '',
  '[JS](javascript:alert(1)) [Data](data:text/html,<script>alert(1)</script>) [Hostless](http:///etc/passwd) [Backslash](http://\\backslash-evil.com/x)',
  '<script>alert(9)</script><img src=x onerror=alert(9)><iframe src="https://framed.example.com"></iframe><svg onload=alert(9)></svg>',
  '  ',
].join('\n');

describe('Approve Comment & Reject Reason Markdown Rendering (StageArtifactCard, MessageCard, StageInspector)', () => {
  beforeEach(() => {
    mockRenderMermaidDiagram.mockReset();
    mockRenderMermaidDiagram.mockResolvedValue('<svg data-test="mmd-directive"><text>FLOW</text></svg>');
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('StageArtifactCard renders rich markdown (lists, strong, code, blockquote, table, safe links) in BOTH approve_comment and reject_reason with compact mode and XSS defense', () => {
    const wrapper = mount(StageArtifactCard, {
      props: {
        title: '받은 작업',
        artifact: makeArtifact({
          approve_comment: RICH_MD_WITH_XSS,
          reject_reason: '**반려 핵심**: `test` 누락\n\n- 케이스 A 추가\n- [가이드](https://example.com/reject)\n<script>alert(2)</script><img src=x onerror=alert(2)>',
        }),
      },
    });

    // Markdown HTML elements rendered (not raw ** or - syntax)
    expect(wrapper.findAll('strong').some((el) => el.text() === '필수 검증 항목')).toBe(true);
    expect(wrapper.findAll('strong').some((el) => el.text() === '반려 핵심')).toBe(true);
    expect(wrapper.findAll('em').some((el) => el.text() === '경계값')).toBe(true);
    expect(wrapper.findAll('code').some((el) => el.text() === 'go test -race')).toBe(true);
    expect(wrapper.findAll('code').some((el) => el.text() === 'test')).toBe(true);
    expect(wrapper.findAll('ul li').length).toBeGreaterThanOrEqual(4);
    expect(wrapper.findAll('ol li')).toHaveLength(2);
    expect(wrapper.find('blockquote').text()).toContain('인용 주의사항');
    expect(wrapper.find('div.overflow-x-auto table').exists()).toBe(true);
    expect(wrapper.html()).toContain('text-meta');

    // Safe external links get target="_blank" rel="noopener noreferrer"
    const anchors = wrapper.findAll('a');
    const specLink = anchors.find((a) => a.attributes('href') === 'https://example.com/spec');
    expect(specLink?.attributes('target')).toBe('_blank');
    expect(specLink?.attributes('rel')).toContain('noopener');
    expect(specLink?.attributes('rel')).toContain('noreferrer');
    const rejLink = anchors.find((a) => a.attributes('href') === 'https://example.com/reject');
    expect(rejLink?.attributes('target')).toBe('_blank');

    // Unsafe URLs blocked & XSS elements neutralized
    for (const a of anchors) {
      const href = a.attributes('href') ?? '';
      expect(href.toLowerCase()).not.toMatch(/^(javascript|data|vbscript):/);
      if (href.includes('etc/passwd') || href.includes('backslash-evil.com')) {
        expect(a.attributes('target')).toBeUndefined();
      }
    }
    expect(wrapper.findAll('script')).toHaveLength(0);
    expect(wrapper.findAll('img')).toHaveLength(0);
    expect(wrapper.findAll('iframe')).toHaveLength(0);
    expect(wrapper.element.querySelectorAll('[onerror], [onload]')).toHaveLength(0);

    wrapper.unmount();
  });

  it('StageArtifactCard suppresses approve_comment and reject_reason blocks when empty or whitespace-only', async () => {
    const wrapper = mount(StageArtifactCard, {
      props: {
        title: '받은 작업',
        artifact: makeArtifact({
          approve_comment: '   \n\t  ',
          reject_reason: '   \r\n  ',
        }),
      },
    });

    expect(wrapper.text()).not.toContain('지시어');
    expect(wrapper.text()).not.toContain('반려 사유');
    expect(wrapper.findAll('p').map((p) => p.text())).toEqual(['산출물 기본 제목']);

    // Updating from whitespace to real markdown shows blocks, then back to whitespace hides them again
    await wrapper.setProps({
      artifact: makeArtifact({
        approve_comment: '**실제 지시어**',
        reject_reason: '**실제 반려 사유**',
      }),
    });
    expect(wrapper.findAll('strong').some((el) => el.text() === '실제 지시어')).toBe(true);
    expect(wrapper.findAll('strong').some((el) => el.text() === '실제 반려 사유')).toBe(true);

    await wrapper.setProps({
      artifact: makeArtifact({
        approve_comment: '  ',
        reject_reason: '',
      }),
    });
    expect(wrapper.text()).not.toContain('실제 지시어');
    expect(wrapper.text()).not.toContain('실제 반려 사유');
    wrapper.unmount();
  });

  it('MessageCard renders rich markdown in approve_comment & reject_reason with flex-col header, defends XSS, and hides whitespace-only values', async () => {
    const wrapper = mount(MessageCard, {
      props: {
        message: makeMessage({
          status: 'rejected',
          approve_comment: RICH_MD_WITH_XSS,
          reject_reason: '1. **결함 재현**\n2. `npm run test` 확인\n[참고](https://example.com/bug)\n<img src=x onerror=alert(1)>',
        }),
        actionPendingId: null,
        canDelete: false,
      },
    });

    expect(wrapper.text()).toContain('승인 코멘트');
    expect(wrapper.text()).toContain('반려 사유');
    expect(wrapper.findAll('strong').some((el) => el.text() === '필수 검증 항목')).toBe(true);
    expect(wrapper.findAll('strong').some((el) => el.text() === '결함 재현')).toBe(true);
    expect(wrapper.findAll('code').some((el) => el.text() === 'npm run test')).toBe(true);
    expect(wrapper.find('div.overflow-x-auto table').exists()).toBe(true);

    // External link attributes & XSS safety
    const bugLink = wrapper.findAll('a').find((a) => a.attributes('href') === 'https://example.com/bug');
    expect(bugLink?.attributes('target')).toBe('_blank');
    expect(bugLink?.attributes('rel')).toContain('noopener');
    expect(wrapper.findAll('script')).toHaveLength(0);
    expect(wrapper.findAll('img')).toHaveLength(0);
    expect(wrapper.findAll('iframe')).toHaveLength(0);
    expect(wrapper.element.querySelectorAll('[onerror], [onload]')).toHaveLength(0);

    // Whitespace-only approve_comment & reject_reason MUST NOT render banners
    await wrapper.setProps({
      message: makeMessage({
        status: 'sent',
        approve_comment: '   \n\t  ',
        reject_reason: '  \n ',
      }),
    });
    expect(wrapper.text()).not.toContain('승인 코멘트');
    expect(wrapper.text()).not.toContain('반려 사유');

    wrapper.unmount();
  });

  it('EDGE CASE: renders Mermaid chart inside approve_comment / reject_reason cleanly in both StageInspector and MessageCard', async () => {
    const mermaidNote = '흐름 참고:\n\n```mermaid\ngraph LR\n  A --> B\n```';

    const stage: PipelineStageNode = {
      step_id: 'step-2',
      step_index: 2,
      mode: 'dev',
      state: 'passed',
      incoming_artifact: makeArtifact({
        direction: 'incoming',
        approve_comment: mermaidNote,
      }),
      outgoing_artifact: makeArtifact({
        direction: 'outgoing',
        message_id: 'msg-md-2',
        from_mode: 'dev',
        to_mode: 'test',
        status: 'rejected',
        reject_reason: '**수정 필요**\n\n- `edge` 케이스 보강',
      }),
    };

    const wInsp = mount(StageInspector, {
      props: { stage, threadStatus: 'open' },
    });
    await flushPromises();
    expect(wInsp.find('svg[data-test="mmd-directive"]').exists()).toBe(true);
    expect(wInsp.findAll('strong').some((el) => el.text() === '수정 필요')).toBe(true);
    expect(wInsp.findAll('code').some((el) => el.text() === 'edge')).toBe(true);
    wInsp.unmount();

    const wMsg = mount(MessageCard, {
      props: {
        message: makeMessage({ status: 'rejected', reject_reason: mermaidNote }),
        actionPendingId: null,
        canDelete: false,
      },
    });
    await flushPromises();
    expect(wMsg.find('svg[data-test="mmd-directive"]').exists()).toBe(true);
    wMsg.unmount();
  });
});
