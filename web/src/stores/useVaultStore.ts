import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import type {
  DeleteResponse,
  RegisterVaultRequest,
  UpdateVaultRequest,
  VaultListResponse,
  VaultSummary,
} from '../contract/schema';
import type { VaultStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';
import { useEventSync } from './useEventSync';
import { useFileStore } from './useFileStore';
import { usePolicyStore } from './usePolicyStore';
import { useSessionStore } from './useSessionStore';
import { useThreadStore } from './useThreadStore';

const STORAGE_KEY = 'guard-web:active-vault-id';

function readStoredVaultId(): string | null {
  try {
    if (typeof globalThis === 'undefined' || !('localStorage' in globalThis)) {
      return null;
    }
    const raw = globalThis.localStorage.getItem(STORAGE_KEY);
    return raw && raw.trim() !== '' ? raw.trim() : null;
  } catch {
    return null;
  }
}

function writeStoredVaultId(id: string | null): void {
  try {
    if (typeof globalThis === 'undefined' || !('localStorage' in globalThis)) {
      return;
    }
    if (id && id.trim() !== '') {
      globalThis.localStorage.setItem(STORAGE_KEY, id.trim());
    } else {
      globalThis.localStorage.removeItem(STORAGE_KEY);
    }
  } catch {
    // Ignore storage failures in restricted environments.
  }
}

export const useVaultStore = defineStore('vaults', () => {
  const vaults = ref<VaultSummary[]>([]);
  const activeVaultId = ref<string | null>(null);
  const defaultVaultId = ref<string | null>(null);
  const loading = ref(false);
  const error = ref<string | null>(null);

  const activeVault = computed<VaultSummary | null>(() => {
    if (!activeVaultId.value) {
      return null;
    }
    return vaults.value.find((v) => v.id === activeVaultId.value) ?? null;
  });

  const otherVaultsPendingCount = computed<number>(() => {
    let total = 0;
    for (const v of vaults.value) {
      if (v.id !== activeVaultId.value) {
        total += v.pending_approval_count;
      }
    }
    return total;
  });

  function applyVaultsSnapshot(data: VaultListResponse): void {
    defaultVaultId.value = data.default_vault_id || null;
    vaults.value = data.vaults;

    if (activeVaultId.value && !data.vaults.some((v) => v.id === activeVaultId.value)) {
      const fallback = data.default_vault_id || data.vaults[0]?.id || null;
      if (fallback) {
        void selectVault(fallback);
      } else {
        activeVaultId.value = null;
        writeStoredVaultId(null);
      }
    }
  }

  async function fetchVaults(): Promise<void> {
    const { api } = getStoreDependencies();
    loading.value = true;
    error.value = null;
    try {
      const res = await api.listVaults();
      defaultVaultId.value = res.default_vault_id || null;
      vaults.value = res.vaults;

      const current = activeVaultId.value;
      const stored = readStoredVaultId();
      if (current && res.vaults.some((v) => v.id === current)) {
        activeVaultId.value = current;
      } else if (stored && res.vaults.some((v) => v.id === stored)) {
        activeVaultId.value = stored;
      } else {
        activeVaultId.value = res.default_vault_id || res.vaults[0]?.id || null;
      }
      writeStoredVaultId(activeVaultId.value);
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Vault 목록 조회에 실패했습니다.');
    } finally {
      loading.value = false;
    }
  }

  async function selectVault(id: string): Promise<void> {
    const trimmed = id.trim();
    if (!trimmed) {
      return;
    }
    activeVaultId.value = trimmed;
    writeStoredVaultId(trimmed);

    const fileStore = useFileStore();
    const threadStore = useThreadStore();
    const sessionStore = useSessionStore();
    const policyStore = usePolicyStore();
    const eventSync = useEventSync();

    fileStore.close();
    threadStore.clearSelection();
    sessionStore.clearSelection();
    threadStore.modeFilter = '';

    eventSync.restart();

    await Promise.all([
      threadStore.fetchOverview(),
      threadStore.fetchThreads(),
      sessionStore.fetchSessions(),
      policyStore.fetchPolicies(),
      policyStore.fetchTrustPolicy(),
    ]);
  }

  async function registerVault(req: RegisterVaultRequest): Promise<VaultSummary> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const created = await api.registerVault(req);
      const list = await api.listVaults();
      applyVaultsSnapshot(list);
      return created;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Vault 등록에 실패했습니다.');
      throw err;
    }
  }

  async function updateVault(id: string, req: UpdateVaultRequest): Promise<VaultSummary> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const updated = await api.updateVault(id, req);
      const list = await api.listVaults();
      applyVaultsSnapshot(list);
      return updated;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Vault 수정에 실패했습니다.');
      throw err;
    }
  }

  async function unregisterVault(id: string): Promise<DeleteResponse> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      if (activeVaultId.value === id && id !== defaultVaultId.value) {
        const fallback =
          (defaultVaultId.value && defaultVaultId.value !== id ? defaultVaultId.value : null) ??
          vaults.value.find((v) => v.id !== id)?.id ??
          null;
        if (fallback) {
          await selectVault(fallback);
        }
      }
      const res = await api.unregisterVault(id);
      const list = await api.listVaults();
      applyVaultsSnapshot(list);
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Vault 제거에 실패했습니다.');
      throw err;
    }
  }

  return {
    vaults,
    activeVaultId,
    defaultVaultId,
    activeVault,
    otherVaultsPendingCount,
    loading,
    error,
    fetchVaults,
    selectVault,
    registerVault,
    updateVault,
    unregisterVault,
    applyVaultsSnapshot,
  };
});

export type VaultStore = ReturnType<typeof useVaultStore>;
type AssertVaultStoreContract = VaultStore extends VaultStoreContract ? true : never;
export type _VaultStoreContractCheck = AssertVaultStoreContract;
