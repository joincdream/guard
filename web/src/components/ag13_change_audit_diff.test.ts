import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createGuardApi } from '../api/guardApi';
import type {
  ChangeAuditSummary,
  GitDiffStat,
  GitFileDiffResponse,
  ThreadDetailResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { useThreadStore } from '../stores/useThreadStore';
import GitDiffPanel from './thread/GitDiffPanel.vue';
import ThreadDetailPane from './thread/ThreadDetailPane.vue';
import UnifiedDiffView from './thread/UnifiedDiffView.vue';

function makeAudit(overrides: Partial<ChangeAuditSummary> = {}): ChangeAuditSummary {
  return {
    available: true,
    has_targets: true,
    target_patterns: ['web/src/**'],
    total_files: 3,
    in_targets_count: 2,
    out_of_targets_count: 1,
    high_risk_count: 1,
    total_additions: 30,
    total_deletions: 12,
    risk_tags: ['contract', 'policy'],
    files: [
      {
        path: 'cmd/outside.go',
        status: 'M',
        additions: 5,
        deletions: 2,
        in_targets: false,
        group: 'out_of_targets',
        role: 'production',
        risk_tags: ['policy'],
      },
      {
        path: 'web/src/contract/schema.ts',
        old_path: 'web/src/contract/old_schema.ts',
        status: 'R',
        additions: 15,
        deletions: 5,
        in_targets: true,
        group: 'high_risk',
        role: 'production',
        risk_tags: ['contract'],
      },
      {
        path: 'web/src/components/Foo.vue',
        status: 'A',
        additions: 10,
        deletions: 5,
        in_targets: true,
        group: 'in_targets',
        role: 'production',
      },
    ],
    verification_evidence: [
      { category: 'build', label: '빌드', command: 'make build', status: 'passed', source: 'handoff_report' },
      { category: 'lint', label: '린트', command: 'make lint-frontend', status: 'observed', source: 'session_log' },
    ],
    ...overrides,
  };
}

function makeDiffStat(): GitDiffStat {
  return {
    available: true,
    summary: '3 files changed, 30 insertions(+), 12 deletions(-)',
    files: ['cmd/outside.go', 'web/src/contract/schema.ts', 'web/src/components/Foo.vue'],
  };
}

describe('AG-13 UnifiedDiffView.vue — Highlighting, States & XSS Defense', () => {
  it('renders semantic token classes for +/-/@@/meta/context lines and strictly escapes XSS payloads', () => {
    const xssDiff = [
      'diff --git a/a.ts b/a.ts',
      '--- a/a.ts',
      '+++ b/a.ts',
      '@@ -1,3 +1,3 @@',
      ' const safe = 1;',
      '-const old = "<script>alert(1)</script>";',
      '+const next = "<img src=x onerror=alert(2)>";',
    ].join('\n');

    const wrapper = mount(UnifiedDiffView, {
      props: {
        diff: {
          path: 'a.ts',
          status: 'M',
          additions: 1,
          deletions: 1,
          diff: xssDiff,
        },
        loading: false,
        error: null,
      },
    });

    // Zero XSS DOM execution nodes
    expect(wrapper.findAll('script')).toHaveLength(0);
    expect(wrapper.findAll('img')).toHaveLength(0);
    expect(wrapper.text()).toContain('<script>alert(1)</script>');
    expect(wrapper.text()).toContain('<img src=x onerror=alert(2)>');

    // Semantic token highlighting classes
    const html = wrapper.html();
    expect(html).toContain('bg-status-active-bg');
    expect(html).toContain('bg-status-blocked-bg');
    expect(html).toContain('bg-status-info-bg');
    wrapper.unmount();
  });

  it('handles binary, truncated, loading, and error+retry states cleanly', async () => {
    const wBin = mount(UnifiedDiffView, {
      props: {
        diff: { path: 'img.png', status: 'M', additions: 0, deletions: 0, binary: true, diff: '' },
        loading: false,
        error: null,
      },
    });
    expect(wBin.text()).toContain('바이너리');
    wBin.unmount();

    const wTrunc = mount(UnifiedDiffView, {
      props: {
        diff: { path: 'big.ts', status: 'M', additions: 5000, deletions: 0, truncated: true, diff: '@@ -1 +1 @@\n+line' },
        loading: false,
        error: null,
      },
    });
    expect(wTrunc.text()).toContain('초과하여 일부만 표시됩니다');
    expect(wTrunc.text()).toContain('+line');
    wTrunc.unmount();

    const wErr = mount(UnifiedDiffView, {
      props: { diff: null, loading: false, error: 'git diff timeout' },
    });
    expect(wErr.text()).toContain('git diff timeout');
    const retryBtn = wErr.findAll('button').find((b) => b.text().includes('재시도'));
    expect(retryBtn).toBeDefined();
    await retryBtn!.trigger('click');
    expect(wErr.emitted('retry')).toHaveLength(1);
    wErr.unmount();
  });
});

describe('AG-13 GitDiffPanel.vue — Audit Signal Bar, 3-Tier Groups, Lazy Cache, Race Guard & Open File', () => {
  it('renders Signal Bar, verification evidence, 3-tier groups, rename path, and openFile without triggering diff load', async () => {
    const loadFileDiff = vi.fn().mockResolvedValue({
      path: 'cmd/outside.go',
      status: 'M',
      additions: 5,
      deletions: 2,
      diff: '@@ -1 +1 @@\n+changed',
    } satisfies GitFileDiffResponse);

    const wrapper = mount(GitDiffPanel, {
      props: {
        diff: makeDiffStat(),
        audit: makeAudit(),
        loadFileDiff,
      },
    });

    // Zero eager diff calls on mount!
    expect(loadFileDiff).not.toHaveBeenCalled();

    const text = wrapper.text();
    expect(text).toContain('범위 외 1건');
    expect(text).toContain('+30');
    expect(text).toContain('-12');
    expect(text).toContain('빌드');
    expect(text).toContain('린트');
    expect(text).toContain('범위 외 변경');
    expect(text).toContain('민감 경계');
    expect(text).toContain('허용 범위 구현');
    // Rename display: old -> new
    expect(text).toContain('web/src/contract/old_schema.ts');
    expect(text).toContain('web/src/contract/schema.ts');

    // Click [원문] button -> emits openFile WITHOUT calling loadFileDiff!
    const openBtn = wrapper.findAll('button').find((b) => b.text().trim() === '원문');
    expect(openBtn).toBeDefined();
    await openBtn!.trigger('click');
    expect(wrapper.emitted('openFile')).toEqual([['cmd/outside.go']]);
    expect(loadFileDiff).not.toHaveBeenCalled();
    wrapper.unmount();
  });

  it('lazy-loads on row click, caches per (baseRef, path), refetches on HEAD~1 toggle, discards stale responses (loadGen race), and supports error retry', async () => {
    let resolveSlowHead!: (v: GitFileDiffResponse) => void;
    let callCount = 0;

    const loadFileDiff = vi.fn().mockImplementation((path: string, baseRef?: string) => {
      callCount += 1;
      if (callCount === 1) {
        return new Promise<GitFileDiffResponse>((resolve) => {
          resolveSlowHead = resolve;
        });
      }
      if (baseRef === 'HEAD~1') {
        return Promise.resolve({
          path,
          base_ref: 'HEAD~1',
          status: 'M',
          additions: 2,
          deletions: 0,
          diff: '@@ -1 +1 @@\n+FROM_HEAD_TILDE_1',
        } satisfies GitFileDiffResponse);
      }
      return Promise.resolve({
        path,
        status: 'M',
        additions: 1,
        deletions: 0,
        diff: '@@ -1 +1 @@\n+FRESH_HEAD',
      } satisfies GitFileDiffResponse);
    });

    const wrapper = mount(GitDiffPanel, {
      props: { diff: makeDiffStat(), audit: makeAudit(), loadFileDiff },
    });

    // 1. Expand first row -> starts slow HEAD fetch
    const firstRowBtn = wrapper.findAll('button').find((b) => b.text().includes('cmd/outside.go'));
    expect(firstRowBtn).toBeDefined();
    await firstRowBtn!.trigger('click');
    expect(loadFileDiff).toHaveBeenCalledTimes(1);
    expect(loadFileDiff).toHaveBeenLastCalledWith('cmd/outside.go', undefined);

    // 2. Immediately switch baseRef toggle to HEAD~1 while slow HEAD promise is still pending!
    const head1Btn = wrapper.findAll('button').find((b) => b.text().includes('HEAD~1'));
    expect(head1Btn).toBeDefined();
    await head1Btn!.trigger('click');
    await flushPromises();

    expect(loadFileDiff).toHaveBeenCalledTimes(2);
    expect(loadFileDiff).toHaveBeenLastCalledWith('cmd/outside.go', 'HEAD~1');
    expect(wrapper.text()).toContain('+FROM_HEAD_TILDE_1');

    // 3. Stale slow HEAD promise resolves late -> MUST NOT overwrite HEAD~1 diff!
    resolveSlowHead({
      path: 'cmd/outside.go',
      status: 'M',
      additions: 1,
      deletions: 0,
      diff: '@@ -1 +1 @@\n+STALE_HEAD_OVERWRITE',
    });
    await flushPromises();
    expect(wrapper.text()).toContain('+FROM_HEAD_TILDE_1');
    expect(wrapper.text(), 'RACE BUG: stale HEAD response overwrote HEAD~1 diff!').not.toContain('+STALE_HEAD_OVERWRITE');

    // 4. Collapse & re-expand under HEAD~1 -> served from cache (NO new fetch!)
    await firstRowBtn!.trigger('click');
    await firstRowBtn!.trigger('click');
    await flushPromises();
    expect(loadFileDiff).toHaveBeenCalledTimes(2);
    expect(wrapper.text()).toContain('+FROM_HEAD_TILDE_1');
    wrapper.unmount();

    // 5. Error + Retry flow
    const failOnce = vi
      .fn()
      .mockRejectedValueOnce(new Error('network blip'))
      .mockResolvedValueOnce({
        path: 'cmd/outside.go',
        status: 'M',
        additions: 1,
        deletions: 0,
        diff: '@@ -1 +1 @@\n+RECOVERED_AFTER_RETRY',
      } satisfies GitFileDiffResponse);

    const wRetry = mount(GitDiffPanel, {
      props: { diff: makeDiffStat(), audit: makeAudit(), loadFileDiff: failOnce },
    });
    const rowBtn = wRetry.findAll('button').find((b) => b.text().includes('cmd/outside.go'));
    await rowBtn!.trigger('click');
    await flushPromises();
    expect(wRetry.text()).toContain('network blip');

    const retryBtn = wRetry.findAll('button').find((b) => b.text().includes('재시도'));
    expect(retryBtn).toBeDefined();
    await retryBtn!.trigger('click');
    await flushPromises();
    expect(failOnce).toHaveBeenCalledTimes(2);
    expect(wRetry.text()).toContain('+RECOVERED_AFTER_RETRY');
    wRetry.unmount();
  });

  it('gracefully handles legacy diff-only props (without audit) and ThreadDetailPane accordion signal preview', async () => {
    const wLegacy = mount(GitDiffPanel, {
      props: { diff: makeDiffStat() },
    });
    expect(wLegacy.text()).toContain('cmd/outside.go');
    wLegacy.unmount();

    const thread: ThreadDetailResponse = {
      root_id: 'r-ag13',
      subject: 'AG-13 Thread',
      thread_status: 'open',
      board_path: '.guard/board/r-ag13.md',
      board_markdown: '# Board',
      git_diff_stat: makeDiffStat(),
      change_audit: makeAudit(),
      sender_violations: {},
      messages: [],
    };
    const wPane = mount(ThreadDetailPane, {
      props: {
        thread,
        sessions: [],
        loading: false,
        error: null,
        actionPendingId: null,
        presets: [],
        loadFileDiff: vi.fn(),
      },
    });
    expect(wPane.text()).toContain('변경 감사 & Diff');
    expect(wPane.text()).toContain('범위 외 1건');
    wPane.unmount();
  });

  it('2ND-ORDER STALE CACHE PROBE: invalidates cached diff when diff/audit props change (e.g. SSE refresh or vault/thread switch)', async () => {
    const loadFileDiff = vi
      .fn()
      .mockResolvedValueOnce({
        path: 'cmd/outside.go',
        status: 'M',
        additions: 5,
        deletions: 2,
        diff: '@@ -1 +1 @@\n+OLD_SNAPSHOT_DIFF',
      } satisfies GitFileDiffResponse)
      .mockResolvedValueOnce({
        path: 'cmd/outside.go',
        status: 'M',
        additions: 12,
        deletions: 2,
        diff: '@@ -1 +1 @@\n+UPDATED_AFTER_EDIT',
      } satisfies GitFileDiffResponse);

    const wrapper = mount(GitDiffPanel, {
      props: { diff: makeDiffStat(), audit: makeAudit(), loadFileDiff },
    });

    const rowBtn = wrapper.findAll('button').find((b) => b.text().includes('cmd/outside.go'));
    await rowBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.text()).toContain('+OLD_SNAPSHOT_DIFF');

    // Simulate SSE refresh or Vault switch where cmd/outside.go changed (+5 -> +12)
    const updatedAudit = makeAudit({
      total_additions: 37,
      files: makeAudit().files.map((f) => (f.path === 'cmd/outside.go' ? { ...f, additions: 12 } : f)),
    });
    const updatedDiff: GitDiffStat = {
      ...makeDiffStat(),
      summary: '3 files changed, 37 insertions(+), 12 deletions(-)',
    };
    await wrapper.setProps({ diff: updatedDiff, audit: updatedAudit });
    await flushPromises();

    // Collapse & re-expand (or auto-reloaded) -> MUST NOT stay stuck on OLD_SNAPSHOT_DIFF!
    if (!wrapper.text().includes('+UPDATED_AFTER_EDIT')) {
      const btn2 = wrapper.findAll('button').find((b) => b.text().includes('cmd/outside.go'));
      await btn2!.trigger('click');
      await flushPromises();
      if (!wrapper.text().includes('+UPDATED_AFTER_EDIT')) {
        await btn2!.trigger('click');
        await flushPromises();
      }
    }

    expect(
      wrapper.text(),
      'STALE CACHE BUG: GitDiffPanel served stale diff from before diff/audit refresh or vault switch!',
    ).toContain('+UPDATED_AFTER_EDIT');

    // 2nd-order probe: removing an expanded file from audit.files must prune expandedPaths & NOT refetch removed file
    const callsBeforeRemove = loadFileDiff.mock.calls.length;
    const prunedAudit = makeAudit({
      total_files: 1,
      out_of_targets_count: 0,
      in_targets_count: 1,
      files: [makeAudit().files[2]!],
    });
    await wrapper.setProps({
      diff: { available: true, summary: '1 file changed', files: ['web/src/components/Foo.vue'] },
      audit: prunedAudit,
    });
    await flushPromises();
    expect(loadFileDiff).toHaveBeenCalledTimes(callsBeforeRemove);
    expect(wrapper.text()).not.toContain('cmd/outside.go');
    wrapper.unmount();
  });

  it('AG-13 UNTRACKED SEPARATION: renders default-collapsed unrelated untracked toggle, supports expand + On-Demand Diff + openFile + cache invalidation + untracked-only state + legacy fallback', async () => {
    const loadFileDiff = vi
      .fn()
      .mockResolvedValueOnce({
        path: 'scratch/local.txt',
        status: '?',
        additions: 3,
        deletions: 0,
        diff: '--- /dev/null\n+++ b/scratch/local.txt\n@@ -0,0 +1,3 @@\n+UNTRACKED_V1',
      } satisfies GitFileDiffResponse)
      .mockResolvedValueOnce({
        path: 'scratch/local.txt',
        base_ref: 'HEAD~1',
        status: '?',
        additions: 3,
        deletions: 0,
        diff: '--- /dev/null\n+++ b/scratch/local.txt\n@@ -0,0 +1,3 @@\n+UNTRACKED_HEAD1',
      } satisfies GitFileDiffResponse)
      .mockResolvedValueOnce({
        path: 'scratch/local.txt',
        base_ref: 'HEAD~1',
        status: '?',
        additions: 7,
        deletions: 0,
        diff: '--- /dev/null\n+++ b/scratch/local.txt\n@@ -0,0 +1,7 @@\n+UNTRACKED_V2_REFRESHED',
      } satisfies GitFileDiffResponse);

    const auditWithUnrelated = makeAudit({
      unrelated_untracked_count: 2,
      unrelated_untracked_files: [
        {
          path: 'scratch/local.txt',
          status: '?',
          additions: 3,
          deletions: 0,
          in_targets: false,
          group: 'out_of_targets',
          role: 'docs',
        },
        {
          path: 'tmp/dump.bin',
          status: '?',
          additions: 0,
          deletions: 0,
          binary: true,
          in_targets: false,
          group: 'out_of_targets',
          role: 'production',
        },
      ],
    });

    const wrapper = mount(GitDiffPanel, {
      props: { diff: makeDiffStat(), audit: auditWithUnrelated, loadFileDiff },
    });

    // 1. Default collapsed: toggle shows count 2, files hidden, zero diff calls!
    expect(loadFileDiff).not.toHaveBeenCalled();
    expect(wrapper.text()).toContain('비연관 미추적');
    expect(wrapper.text()).not.toContain('scratch/local.txt');
    expect(wrapper.text()).not.toContain('tmp/dump.bin');

    // 2. Expand toggle -> files become visible
    const toggleBtn = wrapper.findAll('button').find((b) => b.text().includes('비연관 미추적'));
    expect(toggleBtn).toBeDefined();
    expect(toggleBtn!.attributes('aria-expanded')).toBe('false');
    await toggleBtn!.trigger('click');
    expect(toggleBtn!.attributes('aria-expanded')).toBe('true');
    expect(wrapper.text()).toContain('scratch/local.txt');
    expect(wrapper.text()).toContain('tmp/dump.bin');

    // 3. Click [원문] on scratch/local.txt -> emits openFile WITHOUT calling loadFileDiff!
    const unrelatedRow = wrapper.findAll('button').find((b) => b.text().includes('scratch/local.txt'));
    expect(unrelatedRow).toBeDefined();
    const openBtn = unrelatedRow!.element.parentElement?.querySelectorAll('button');
    const rawBtn = Array.from(openBtn ?? []).find((el) => el.textContent?.trim() === '원문');
    expect(rawBtn).toBeDefined();
    rawBtn!.click();
    await flushPromises();
    expect(wrapper.emitted('openFile')).toEqual([['scratch/local.txt']]);
    expect(loadFileDiff).not.toHaveBeenCalled();

    // 4. Click scratch/local.txt row -> loads On-Demand Diff
    await unrelatedRow!.trigger('click');
    await flushPromises();
    expect(loadFileDiff).toHaveBeenCalledTimes(1);
    expect(wrapper.text()).toContain('+UNTRACKED_V1');

    // 5. Switch baseRef to HEAD~1 while unrelated untracked row is expanded -> refetches with HEAD~1!
    const head1Btn = wrapper.findAll('button').find((b) => b.text().includes('HEAD~1'));
    await head1Btn!.trigger('click');
    await flushPromises();
    expect(loadFileDiff).toHaveBeenCalledTimes(2);
    expect(loadFileDiff).toHaveBeenLastCalledWith('scratch/local.txt', 'HEAD~1');
    expect(wrapper.text()).toContain('+UNTRACKED_HEAD1');

    // 6. 2nd-order cache invalidation: unrelated_untracked_files additions changes (3 -> 7) -> refetches fresh diff!
    const refreshedAudit = makeAudit({
      unrelated_untracked_count: 2,
      unrelated_untracked_files: [
        { ...auditWithUnrelated.unrelated_untracked_files![0]!, additions: 7 },
        auditWithUnrelated.unrelated_untracked_files![1]!,
      ],
    });
    await wrapper.setProps({ audit: refreshedAudit });
    await flushPromises();
    expect(
      wrapper.text(),
      'STALE CACHE BUG: unrelated_untracked_files change did not invalidate diff cache!',
    ).toContain('+UNTRACKED_V2_REFRESHED');
    wrapper.unmount();

    // 7. Untracked-only workspace (0 tracked changes, 2 unrelated untracked) -> NOT hidden as empty; shows toggle!
    const wOnly = mount(GitDiffPanel, {
      props: {
        diff: { available: true, summary: '', files: [] },
        audit: makeAudit({
          total_files: 0,
          in_targets_count: 0,
          out_of_targets_count: 0,
          high_risk_count: 0,
          total_additions: 0,
          total_deletions: 0,
          risk_tags: [],
          files: [],
          unrelated_untracked_count: 2,
          unrelated_untracked_files: auditWithUnrelated.unrelated_untracked_files,
        }),
        loadFileDiff: vi.fn(),
      },
    });
    expect(wOnly.text()).toContain('비연관 미추적');
    expect(wOnly.text()).not.toContain('scratch/local.txt');
    const onlyToggle = wOnly.findAll('button').find((b) => b.text().includes('비연관 미추적'));
    await onlyToggle!.trigger('click');
    expect(wOnly.text()).toContain('scratch/local.txt');
    wOnly.unmount();

    // 8. Legacy diff-only fallback (no audit prop) separates status === '?' into unrelated toggle!
    const wLegacyFallback = mount(GitDiffPanel, {
      props: {
        diff: {
          available: true,
          summary: '1 file changed, 1 insertion(+)',
          files: ['tracked.go'],
          file_stats: [
            { path: 'tracked.go', status: 'M', additions: 1, deletions: 0 },
            { path: 'stray.tmp', status: '?', additions: 4, deletions: 0 },
          ],
        },
      },
    });
    expect(wLegacyFallback.text()).toContain('tracked.go');
    expect(wLegacyFallback.text()).toContain('비연관 미추적');
    expect(wLegacyFallback.text()).not.toContain('stray.tmp');
    wLegacyFallback.unmount();

    // 9. ThreadDetailPane accordion count uses change_audit.total_files (excludes unrelated_untracked_count)
    const threadWithUnrelated: ThreadDetailResponse = {
      root_id: 'r-ut-pane',
      subject: 'Untracked count check',
      thread_status: 'open',
      board_path: '.guard/board/r-ut-pane.md',
      board_markdown: '# Board',
      git_diff_stat: makeDiffStat(),
      change_audit: makeAudit({
        total_files: 2,
        in_targets_count: 2,
        out_of_targets_count: 0,
        high_risk_count: 0,
        unrelated_untracked_count: 5,
        unrelated_untracked_files: auditWithUnrelated.unrelated_untracked_files,
      }),
      sender_violations: {},
      messages: [],
    };
    const wPane = mount(ThreadDetailPane, {
      props: {
        thread: threadWithUnrelated,
        sessions: [],
        loading: false,
        error: null,
        actionPendingId: null,
        presets: [],
        loadFileDiff: vi.fn(),
      },
    });
    expect(wPane.text()).toContain('변경 감사 & Diff (2 files)');
    expect(wPane.text()).not.toContain('(7 files)');
    wPane.unmount();
  });
});

describe('AG-13 guardApi.getGitFileDiff & useThreadStore.fetchGitFileDiff', () => {
  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
  });

  it('encodes path & optional baseRef in GET /api/git/diff and forwards vault header/query via store', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ path: 'dir/문서 파일.md', base_ref: 'HEAD~1', status: 'M', additions: 1, deletions: 0, diff: '+ok' }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    );

    const api = createGuardApi({ fetchImpl: fetchMock });
    await api.getGitFileDiff('dir/문서 파일.md');
    const url1 = String(fetchMock.mock.calls[0]?.[0] ?? '');
    expect(url1).toMatch(/\/api\/git\/diff\?path=dir%2F%EB%AC%B8%EC%84%9C(%20|\+)%ED%8C%8C%EC%9D%BC\.md/);
    expect(url1).not.toContain('base=');

    await api.getGitFileDiff('dir/a.go', 'HEAD~1');
    const url2 = String(fetchMock.mock.calls[1]?.[0] ?? '');
    expect(url2).toContain('path=dir%2Fa.go');
    expect(url2).toMatch(/base=HEAD(~|%7E)1/);

    // Store forwarding
    setActivePinia(createPinia());
    const getGitFileDiff = vi.fn().mockResolvedValue({
      path: 'a.go',
      status: 'M',
      additions: 1,
      deletions: 0,
      diff: '+from-store',
    });
    setStoreDependencies({
      api: { getGitFileDiff } as unknown as Parameters<typeof setStoreDependencies>[0]['api'],
      events: { connect: vi.fn(() => vi.fn()) },
    });
    const store = useThreadStore();
    const res = await store.fetchGitFileDiff('a.go', 'HEAD~1');
    expect(getGitFileDiff).toHaveBeenCalledWith('a.go', 'HEAD~1');
    expect(res.diff).toBe('+from-store');
  });
});
