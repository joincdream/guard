import { mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';
import ReferenceChipList from '../components/thread/ReferenceChipList.vue';
import { classifyReference } from './references';

describe('AG-22 classifyReference (A-Option 3-way classifier & XSS defense)', () => {
  it('classifies http/https external URLs and detects Jira /browse/KEY pattern', () => {
    const plain = classifyReference('https://docs.example.com/guide/intro');
    expect(plain.kind).toBe('url');
    expect(plain.href).toBe('https://docs.example.com/guide/intro');

    const upper = classifyReference('HTTPS://Example.COM/path?a=1#sec');
    expect(upper.kind).toBe('url');
    expect(upper.href?.toLowerCase()).toBe('https://example.com/path?a=1#sec');

    const httpUrl = classifyReference('http://localhost:8080/status');
    expect(httpUrl.kind).toBe('url');

    const jira = classifyReference('https://company.atlassian.net/browse/PROJ-123');
    expect(jira.kind).toBe('url');
    expect(jira.href).toBe('https://company.atlassian.net/browse/PROJ-123');
    expect(jira.ticketKey).toBe('PROJ-123');

    const jiraWithQuery = classifyReference('https://jira.corp.io/browse/AG-22?focusedCommentId=99');
    expect(jiraWithQuery.kind).toBe('url');
    expect(jiraWithQuery.ticketKey).toBe('AG-22');
  });

  it('XSS DEFENSE: rejects javascript:, data:, vbscript:, file:, ftp:, whitespace URLs, and hostless schemes', () => {
    const dangerous = [
      'javascript:alert(1)',
      'JAVASCRIPT:alert(document.cookie)',
      '  javascript:alert(1)  ',
      'data:text/html,<script>alert(1)</script>',
      'vbscript:msgbox(1)',
      'file:///etc/passwd',
      'ftp://evil.example.com/payload',
      'http://evil.com/path with spaces',
      'https://',
      'http://',
      'http:///no-host',
      'http:///etc/passwd',
      'https:///no-host',
      'http://\\evil.com/path',
      'https://\\evil.com',
      'https://?query=1',
      'https://#hash',
      'https://user:pass@',
    ];

    for (const raw of dangerous) {
      const result = classifyReference(raw);
      expect(result.kind, `dangerous input ${JSON.stringify(raw)} MUST NOT be classified as url`).not.toBe('url');
      expect(result.href, `dangerous input ${JSON.stringify(raw)} MUST NOT expose href`).toBeUndefined();
    }
  });

  it('classifies valid issue/Jira ticket keys strictly per ^[A-Z][A-Z0-9_]{1,9}-\\d+$', () => {
    for (const key of ['AG-22', 'PROJ-123', 'AN-81', 'A1_B2-9999', 'ABCDEFGHIJ-1']) {
      const res = classifyReference(key);
      expect(res.kind, `${key} should be ticket`).toBe('ticket');
    }

    // Boundary rejections: lowercase, 1-char prefix, 11-char prefix, missing digits, path prefix, leading digit
    for (const nonTicket of [
      'ag-22',
      'A-1',
      'ABCDEFGHIJK-1',
      'AG-',
      'AG-abc',
      '123-45',
      'doc/AG-22.md',
      'AG-22/sub',
      '_AG-22',
    ]) {
      const res = classifyReference(nonTicket);
      expect(res.kind, `${nonTicket} must NOT be classified as ticket`).toBe('file');
    }
  });

  it('classifies workspace file paths as file', () => {
    for (const path of [
      'doc/task/30_ag22_stage_io_and_live_output_plan.md',
      'web/src/App.vue',
      'README.md',
      './internal/core/evaluator.go',
    ]) {
      const res = classifyReference(path);
      expect(res.kind).toBe('file');
    }
  });
});

describe('AG-22 ReferenceChipList.vue safe rendering & click actions', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('renders external URL as safe <a target="_blank" rel="noopener noreferrer">, ticket as clipboard copy button (NO openFile), file as openFile, and never renders dangerous schemes as <a>', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });

    const wrapper = mount(ReferenceChipList, {
      props: {
        references: [
          'https://company.atlassian.net/browse/PROJ-123',
          'AG-22',
          'doc/task/30_ag22_stage_io_and_live_output_plan.md',
          'javascript:alert(1)',
          'data:text/html,<script>alert(1)</script>',
        ],
      },
    });

    // 1. Only the single safe https:// URL may render as <a>
    const anchors = wrapper.findAll('a');
    expect(anchors).toHaveLength(1);
    expect(anchors[0]!.attributes('href')).toBe('https://company.atlassian.net/browse/PROJ-123');
    expect(anchors[0]!.attributes('target')).toBe('_blank');
    expect(anchors[0]!.attributes('rel')).toContain('noopener');
    expect(anchors[0]!.attributes('rel')).toContain('noreferrer');
    expect(anchors[0]!.text()).toContain('PROJ-123');

    // Verify zero dangerous hrefs anywhere in HTML
    expect(wrapper.html()).not.toContain('href="javascript:');
    expect(wrapper.html()).not.toContain('href="data:');

    // 2. Clicking ticket chip (AG-22) copies to clipboard and MUST NOT emit openFile (404 prevention)
    const ticketBtn = wrapper.findAll('button').find((b) => b.text().includes('AG-22'));
    expect(ticketBtn).toBeDefined();
    await ticketBtn!.trigger('click');
    expect(writeText).toHaveBeenCalledWith('AG-22');
    expect(wrapper.emitted('openFile')).toBeUndefined();

    // 3. Clicking workspace file chip emits openFile(path)
    const fileBtn = wrapper.findAll('button').find((b) => b.text().includes('30_ag22_stage_io_and_live_output_plan.md'));
    expect(fileBtn).toBeDefined();
    await fileBtn!.trigger('click');
    expect(wrapper.emitted('openFile')).toEqual([['doc/task/30_ag22_stage_io_and_live_output_plan.md']]);

    wrapper.unmount();
  });
});
