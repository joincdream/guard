import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createGuardApi } from '../api/guardApi';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type { VaultListResponse, VaultSummary } from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { useEventSync } from '../stores/useEventSync';
import { useFileStore } from '../stores/useFileStore';
import { useThreadStore } from '../stores/useThreadStore';
import { useVaultStore } from '../stores/useVaultStore';
import VaultSwitcher from './layout/VaultSwitcher.vue';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function makeVault(overrides: Partial<VaultSummary> = {}): VaultSummary {
  return {
    id: 'vault-a',
    name: 'guard',
    path: '/work/guard',
    source: 'default',
    pinned: false,
    is_default: true,
    removable: false,
    active_sessions: 1,
    blocked_sessions: 0,
    pending_approval_count: 1,
    ...overrides,
  };
}

function createVaultTestDeps(vaultList: VaultListResponse) {
  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue({
      workspace_root: '/work/guard',
      active_sessions: 1,
      blocked_sessions: 0,
      pending_approval_count: 1,
      active_threads_count: 1,
      closed_threads_count: 0,
      status_counts: {},
    }),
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
    getPolicies: vi.fn().mockResolvedValue({
      workspace_root: '/work/guard',
      policy_source: 'guard-policy.yaml',
      rules: [],
    }),
    getTrustPolicy: vi.fn().mockResolvedValue({
      workspace_root: '/work/guard',
      strict_hitl: false,
      has_override: false,
      effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: false, max_auto_hops: 6 },
      available_modes: ['plan', 'dev', 'test', 'review'],
    }),
    updateTrustPolicy: vi.fn(),
    resetTrustPolicyOverride: vi.fn(),
    resetViolations: vi.fn(),
    updateSessionMode: vi.fn(),
    updateSessionScope: vi.fn(),
    pauseSession: vi.fn(),
    resumeSession: vi.fn(),
    readFile: vi.fn().mockResolvedValue({
      path: 'README.md',
      size_bytes: 5,
      content_type: 'text/markdown',
      content: 'hello',
    }),
    listVaults: vi.fn().mockResolvedValue(vaultList),
    getVault: vi.fn().mockResolvedValue(vaultList.vaults[0]),
    registerVault: vi.fn().mockResolvedValue(
      makeVault({ id: 'vault-c', name: 'new-proj', path: '/work/new-proj', source: 'registered', is_default: false, removable: true }),
    ),
    updateVault: vi.fn().mockImplementation(async (id: string, req) =>
      makeVault({ id, name: req.name ?? 'updated', pinned: req.pinned ?? false, source: 'registered', is_default: false, removable: true }),
    ),
    unregisterVault: vi.fn().mockImplementation(async (id: string) => ({ deleted_id: id })),
  };

  const disconnectSpy = vi.fn<() => void>();
  const events: EventStreamClient = {
    connect: vi.fn(() => disconnectSpy),
  };

  return { api, events, disconnectSpy };
}

describe('AG-7 Multi-Vault Frontend (httpClient, useVaultStore, VaultSwitcher)', () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
  });

  afterEach(() => {
    resetStoreDependencies();
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it('httpClient attaches ?vault=<id> to workspace-scoped endpoints and omits it on global endpoints', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockImplementation(async () =>
      jsonResponse({
        default_vault_id: 'vault-alpha',
        vaults: [],
        presets: [],
        threads: [],
        sessions: [],
        deleted_id: 'vault-alpha',
      }),
    );

    const api = createGuardApi({
      fetchImpl: fetchMock,
      getVaultId: () => 'vault-alpha',
    });

    await api.getOverview();
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/overview?vault=vault-alpha');

    await api.listThreads({ box: 'open' });
    const threadsUrl = new URL(String(fetchMock.mock.calls[1]?.[0]), 'http://127.0.0.1');
    expect(threadsUrl.pathname).toBe('/api/threads');
    expect(threadsUrl.searchParams.get('box')).toBe('open');
    expect(threadsUrl.searchParams.get('vault')).toBe('vault-alpha');

    await api.listVaults();
    expect(String(fetchMock.mock.calls[2]?.[0])).toBe('/api/vaults');

    await api.listApprovePresets();
    expect(String(fetchMock.mock.calls[3]?.[0])).toBe('/api/approve-presets');

    await api.updateVault('vault-alpha', { name: 'Renamed', pinned: true });
    expect(String(fetchMock.mock.calls[4]?.[0])).toBe('/api/vaults/vault-alpha');
    expect(fetchMock.mock.calls[4]?.[1]?.method).toBe('PATCH');
  });

  it('useVaultStore manages vault selection, otherVaultsPendingCount, SSE restart, and unregister fallback', async () => {
    const vaultA = makeVault({ id: 'vault-a', name: 'guard', pending_approval_count: 1, is_default: true });
    const vaultB = makeVault({
      id: 'vault-b',
      name: 'billing-api',
      path: '/work/billing-api',
      source: 'registered',
      is_default: false,
      removable: true,
      pending_approval_count: 3,
    });
    const deps = createVaultTestDeps({ default_vault_id: 'vault-a', vaults: [vaultA, vaultB] });
    setStoreDependencies({ api: deps.api, events: deps.events });

    const vaultStore = useVaultStore();
    const eventSync = useEventSync();
    const fileStore = useFileStore();
    const threadStore = useThreadStore();

    eventSync.start();
    await vaultStore.fetchVaults();

    expect(vaultStore.activeVaultId).toBe('vault-a');
    expect(vaultStore.otherVaultsPendingCount).toBe(3);

    // Open a file and select a mode filter before switching vaults.
    await fileStore.openFile('README.md');
    expect(fileStore.isOpen).toBe(true);
    threadStore.modeFilter = 'dev';

    // Switch to vault-b: clears file drawer & modeFilter, restarts SSE, refreshes data.
    await vaultStore.selectVault('vault-b');
    expect(vaultStore.activeVaultId).toBe('vault-b');
    expect(vaultStore.otherVaultsPendingCount).toBe(1);
    expect(fileStore.isOpen).toBe(false);
    expect(threadStore.modeFilter).toBe('');
    expect(deps.disconnectSpy).toHaveBeenCalled();
    expect(deps.events.connect).toHaveBeenCalledTimes(2);

    // Unregister currently active vault-b -> falls back to defaultVaultId ('vault-a') before DELETE.
    const callOrder: string[] = [];
    (deps.api.unregisterVault as ReturnType<typeof vi.fn>).mockImplementationOnce(async (id: string) => {
      callOrder.push(`delete:${id}:active=${vaultStore.activeVaultId}`);
      return { deleted_id: id };
    });
    await vaultStore.unregisterVault('vault-b');
    expect(callOrder[0]).toBe('delete:vault-b:active=vault-a');
    expect(vaultStore.activeVaultId).toBe('vault-a');

    // applyVaultsSnapshot updates badge counts live.
    vaultStore.applyVaultsSnapshot({
      default_vault_id: 'vault-a',
      vaults: [vaultA, { ...vaultB, pending_approval_count: 5 }],
    });
    expect(vaultStore.otherVaultsPendingCount).toBe(5);
  });

  it('VaultSwitcher renders active alias, +N other-vault pending badge, and emits select/openAdd/unregister', async () => {
    const vaultA = makeVault({ id: 'vault-a', name: 'Guard Core', path: '/work/guard', pending_approval_count: 0 });
    const vaultB = makeVault({
      id: 'vault-b',
      name: 'Billing API',
      path: '/work/billing-api',
      source: 'registered',
      is_default: false,
      removable: true,
      active_sessions: 2,
      blocked_sessions: 1,
      pending_approval_count: 2,
    });

    const wrapper = mount(VaultSwitcher, {
      props: {
        vaults: [vaultA, vaultB],
        activeVaultId: 'vault-a',
        otherVaultsPendingCount: 2,
      },
    });

    // Trigger button shows active vault alias and +2 pending badge.
    expect(wrapper.text()).toContain('Guard Core');
    expect(wrapper.text()).toContain('+2');

    // Open dropdown.
    const triggerBtn = wrapper.find('button');
    await triggerBtn.trigger('click');
    await flushPromises();

    expect(wrapper.text()).toContain('Billing API');
    expect(wrapper.html()).toContain('/work/billing-api');

    // Click Billing API row -> emits selectVault('vault-b').
    const billingBtn = wrapper.findAll('button').find((b) => b.text().includes('Billing API'));
    expect(billingBtn).toBeDefined();
    await billingBtn!.trigger('click');
    expect(wrapper.emitted('selectVault')).toEqual([['vault-b']]);

    // Re-open dropdown and click add vault button -> emits openAddVault.
    await triggerBtn.trigger('click');
    await flushPromises();
    const addBtn = wrapper.findAll('button').find((b) => b.text().includes('추가'));
    expect(addBtn).toBeDefined();
    await addBtn!.trigger('click');
    expect(wrapper.emitted('openAddVault')).toHaveLength(1);
  });
});
