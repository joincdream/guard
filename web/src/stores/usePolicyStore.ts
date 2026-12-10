import { defineStore } from 'pinia';
import { ref } from 'vue';
import type { WorkspacePoliciesResponse } from '../contract/schema';
import type { PolicyStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const usePolicyStore = defineStore('policy', () => {
  const policies = ref<WorkspacePoliciesResponse | null>(null);
  const loading = ref<boolean>(false);
  const error = ref<string | null>(null);

  async function fetchPolicies(): Promise<void> {
    const { api } = getStoreDependencies();
    loading.value = true;
    error.value = null;
    try {
      policies.value = await api.getPolicies();
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load workspace policies');
    } finally {
      loading.value = false;
    }
  }

  return {
    policies,
    loading,
    error,
    fetchPolicies,
  };
});

export type PolicyStore = ReturnType<typeof usePolicyStore>;
type AssertPolicyStoreContract = PolicyStore extends PolicyStoreContract ? true : never;
export type _PolicyStoreContractCheck = AssertPolicyStoreContract;
