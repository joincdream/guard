import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  ModeSemanticsPreviewResponse,
  ModeSemanticsResponse,
  ModeSemanticsRevisionView,
  OverviewResponse,
  VaultSummary,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { useSemanticsStore } from '../stores/useSemanticsStore';
import AppShell from './layout/AppShell.vue';
import ModeSemanticsPane from './policy/ModeSemanticsPane.vue';

function makeSemanticsResponse(overrides: Partial<ModeSemanticsResponse> = {}): ModeSemanticsResponse {
  return {
    workspace_root: '/workspace/vault-a',
    source: 'db',
    version: 2,
    preset_id: 'standard-4mode',
    yaml_drift: false,
    effective: {
      modes: {
        dev: {
          title: '클린룸 구현자',
          role: '프로덕션 코드 구현',
          responsibilities: ['백엔드 구현'],
          exit_criteria: ['빌드 통과'],
          routing_rules: [{ when: '빌드 통과', to: 'test', type: 'verify' }],
          escalate_to_human_when: ['외부 Blocker'],
        },
        test: {
          title: '품질 검증자',
          role: '테스트 작성 및 실행',
          routing_rules: [{ when: '잘못된 직행', to: 'plan', type: 'review' }],
        },
      },
    },
    has_yaml_base: true,
    presets: [
      { id: 'off', name: 'Off', description: '비활성', policy: { modes: {} } },
      { id: 'standard-4mode', name: 'Standard 4-Mode', description: '표준', policy: { modes: {} } },
    ],
    available_modes: ['plan', 'dev', 'test', 'review'],
    workflow_conflicts: [],
    updated_by: 'human',
    note: 'v2',
    updated_at: '2026-12-20T01:00:00Z',
    ...overrides,
  };
}

function makeOverview(workspaceRoot = '/workspace/vault-a'): OverviewResponse {
  return {
    workspace_root: workspaceRoot,
    active_sessions: 0,
    blocked_sessions: 0,
    pending_approval_count: 0,
    active_threads_count: 0,
    closed_threads_count: 0,
    status_counts: {},
  };
}

afterEach(() => {
  resetStoreDependencies();
  vi.restoreAllMocks();
});

// =============================================================================
// 1. ModeSemanticsPane: Presets, Drift, Conflicts, Preview, Rollback, P2-2 Save Retry
// =============================================================================

describe('AG-16 ModeSemanticsPane', () => {
  it('displays yaml_drift banner, workflow_conflicts warning, and emits preset/import/export/reset/preview/rollback', async () => {
    const revisions: ModeSemanticsRevisionView[] = [
      { version: 2, preset_id: 'standard-4mode', policy: makeSemanticsResponse().effective, actor: 'human', note: 'v2', created_at: '2026-12-20T01:00:00Z' },
      { version: 1, preset_id: 'off', policy: { modes: {} }, actor: 'human', note: 'v1', created_at: '2026-12-20T00:00:00Z' },
    ];
    const preview: ModeSemanticsPreviewResponse = {
      mode: 'dev',
      enabled: true,
      source: 'db',
      version: 2,
      preset_id: 'standard-4mode',
      envelope_block: '<mode_semantics source="db" version="v2" mode="dev">\n- 역할: 클린룸 구현자\n</mode_semantics>',
      wakeup_summary: '클린룸 구현자 | 라우팅: 빌드 통과->test(verify)',
    };

    const wrapper = mount(ModeSemanticsPane, {
      props: {
        semantics: makeSemanticsResponse({
          yaml_drift: true,
          workflow_conflicts: [
            {
              from_mode: 'test',
              to_mode: 'plan',
              handoff_type: 'review',
              when: '잘못된 직행',
              violation_code: 'transition_denied',
              reason: 'TEST -> PLAN denied by workflow guard',
            },
          ],
        }),
        revisions,
        preview,
      },
    });

    // YAML drift & workflow conflict warnings must be visible
    expect(wrapper.text()).toContain('guard-policy.yaml');
    expect(wrapper.text()).toContain('test');
    expect(wrapper.text()).toContain('plan');

    // Preset apply button
    const offBtn = wrapper.findAll('button').find((b) => b.text().trim() === 'Off');
    expect(offBtn).toBeDefined();
    await offBtn!.trigger('click');
    expect(wrapper.emitted('applyPreset')?.[0]?.[0]).toMatchObject({ preset_id: 'off' });

    // Import, Export, Reset buttons
    const importBtn = wrapper.findAll('button').find((b) => b.text().includes('불러오기'));
    expect(importBtn).toBeDefined();
    await importBtn!.trigger('click');
    expect(wrapper.emitted('importSemanticsFromYAML')).toBeTruthy();

    const exportBtn = wrapper.findAll('button').find((b) => b.text().includes('내보내기'));
    expect(exportBtn).toBeDefined();
    await exportBtn!.trigger('click');
    expect(wrapper.emitted('exportSemanticsYAML')).toBeTruthy();

    const resetBtn = wrapper.findAll('button').find((b) => b.text().includes('기본값 복원'));
    expect(resetBtn).toBeDefined();
    await resetBtn!.trigger('click');
    expect(wrapper.emitted('resetSemanticsToYAML')).toBeTruthy();

    // Preview tab
    const previewTab = wrapper.findAll('button').find((b) => b.text().includes('미리보기'));
    expect(previewTab).toBeDefined();
    await previewTab!.trigger('click');
    expect(wrapper.text()).toContain('<mode_semantics');
    expect(wrapper.text()).toContain('클린룸 구현자');
    expect(wrapper.emitted('previewSemantics')).toBeTruthy();

    // History tab -> rollback v1 (non-current revision)
    const histTab = wrapper.findAll('button').find((b) => b.text().includes('변경 이력'));
    expect(histTab).toBeDefined();
    await histTab!.trigger('click');
    const rollbackBtns = wrapper.findAll('button').filter((b) => b.text().includes('롤백'));
    const enabledRollback = rollbackBtns.find((b) => b.attributes('disabled') === undefined);
    expect(enabledRollback).toBeDefined();
    await enabledRollback!.trigger('click');
    expect(wrapper.emitted('rollbackSemantics')?.[0]?.[0]).toMatchObject({ version: 1 });
  });

  it('keeps Save button enabled after failed save so user can retry without re-editing (P2-2)', async () => {
    const wrapper = mount(ModeSemanticsPane, {
      props: {
        semantics: makeSemanticsResponse(),
        revisions: [],
      },
    });

    // Edit role input to mark hasLocalEdits=true
    const textareas = wrapper.findAll('textarea');
    const roleInput = textareas[0] ?? wrapper.find('input[type="text"]');
    expect(roleInput.exists()).toBe(true);
    await roleInput.setValue('수정된 역할 설명');

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('저장'));
    expect(saveBtn).toBeDefined();
    expect(saveBtn!.attributes('disabled')).toBeUndefined();

    // Click Save once (parent does NOT update props.semantics -> simulates backend validation failure)
    await saveBtn!.trigger('click');
    expect(wrapper.emitted('saveSemantics')).toHaveLength(1);

    // P2-2: Save button MUST still be enabled for retry!
    expect(saveBtn!.attributes('disabled')).toBeUndefined();
    await saveBtn!.trigger('click');
    expect(wrapper.emitted('saveSemantics')).toHaveLength(2);
  });
});

// =============================================================================
// 2. Vault Switch Resets & Refetches semanticsStore (AG-7 / AG-16 Isolation)
// =============================================================================

describe('AG-16 Vault Switch SemanticsStore Reset', () => {
  it('clears stale semanticsStore state and refetches new vault semantics when switching vaults', async () => {
    setActivePinia(createPinia());

    const vaultA: VaultSummary = {
      id: 'vault-a',
      name: 'Vault A',
      path: '/workspace/vault-a',
      source: 'default',
      pinned: false,
      is_default: true,
      removable: false,
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 0,
    };
    const vaultB: VaultSummary = {
      id: 'vault-b',
      name: 'Vault B',
      path: '/workspace/vault-b',
      source: 'registered',
      pinned: false,
      is_default: false,
      removable: true,
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 0,
    };

    let currentVault = 'vault-a';
    const semA = makeSemanticsResponse({ workspace_root: '/workspace/vault-a', version: 4, preset_id: 'custom' });
    const semB = makeSemanticsResponse({ workspace_root: '/workspace/vault-b', version: 1, preset_id: 'standard-4mode' });

    const api: ApiClient = {
      getOverview: vi.fn().mockImplementation(async () => makeOverview(currentVault === 'vault-a' ? '/workspace/vault-a' : '/workspace/vault-b')),
      listThreads: vi.fn().mockResolvedValue({ threads: [] }),
      getThread: vi.fn(),
      sendMessage: vi.fn(),
      approveMessage: vi.fn(),
      rejectMessage: vi.fn(),
      listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
      saveApprovePreset: vi.fn(),
      deleteApprovePreset: vi.fn(),
      closeThread: vi.fn(),
      reopenThread: vi.fn(),
      deleteThread: vi.fn(),
      deleteMessage: vi.fn(),
      listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/workspace/vault-a', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/vault-a',
        strict_hitl: false,
        has_override: false,
        effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
        base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
        available_modes: ['plan', 'dev', 'test', 'review'],
      }),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
      resetViolations: vi.fn(),
      updateSessionMode: vi.fn(),
      updateSessionScope: vi.fn(),
      pauseSession: vi.fn(),
      resumeSession: vi.fn(),
      readFile: vi.fn(),
      listVaults: vi.fn().mockResolvedValue({ default_vault_id: 'vault-a', vaults: [vaultA, vaultB] }),
      getVault: vi.fn().mockImplementation(async (id) => (id === 'vault-a' ? vaultA : vaultB)),
      registerVault: vi.fn(),
      updateVault: vi.fn(),
      unregisterVault: vi.fn(),
      getSemantics: vi.fn().mockImplementation(async () => (currentVault === 'vault-a' ? semA : semB)),
      updateSemantics: vi.fn(),
      applySemanticsPreset: vi.fn(),
      resetSemanticsToYAML: vi.fn(),
      importSemanticsFromYAML: vi.fn(),
      exportSemanticsYAML: vi.fn().mockResolvedValue({ yaml: 'modes: {}', source: 'db', version: 4 }),
      previewSemantics: vi.fn().mockResolvedValue({
        mode: 'dev',
        enabled: true,
        source: 'db',
        version: 4,
        envelope_block: '<mode_semantics/>',
        wakeup_summary: 'summary',
      }),
      listSemanticsRevisions: vi.fn().mockResolvedValue({ revisions: [] }),
      rollbackSemantics: vi.fn(),
    };

    const events: EventStreamClient = {
      connect: vi.fn().mockReturnValue(() => {}),
    };

    setStoreDependencies({ api, events });

    const wrapper = mount(App);
    await flushPromises();

    const semStore = useSemanticsStore();
    await semStore.fetchSemantics();
    await semStore.fetchPreview('dev');
    await semStore.exportYAML();
    expect(semStore.semantics?.workspace_root).toBe('/workspace/vault-a');
    expect(semStore.preview).not.toBeNull();
    expect(semStore.exportedYAML).not.toBeNull();

    // Switch to Vault B
    currentVault = 'vault-b';
    const shell = wrapper.findComponent(AppShell);
    shell.vm.$emit('selectVault', 'vault-b');
    await flushPromises();

    // Stale preview & exportedYAML MUST be cleared and Vault B semantics loaded
    expect(semStore.preview).toBeNull();
    expect(semStore.exportedYAML).toBeNull();
    expect(semStore.semantics?.workspace_root).toBe('/workspace/vault-b');
    expect(semStore.semantics?.preset_id).toBe('standard-4mode');

    wrapper.unmount();
  });
});
