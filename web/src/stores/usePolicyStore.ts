import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  TrustPolicyResponse,
  UpdateTrustPolicyRequest,
  WorkspacePoliciesResponse,
} from '../contract/schema';
import type { PolicyStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const usePolicyStore = defineStore('policy', () => {
  const policies = ref<WorkspacePoliciesResponse | null>(null);
  const trustPolicy = ref<TrustPolicyResponse | null>(null);
  const loading = ref<boolean>(false);
  const savingTrustPolicy = ref<boolean>(false);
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

  async function fetchTrustPolicy(): Promise<void> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      trustPolicy.value = await api.getTrustPolicy();
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load handoff trust policy');
    }
  }

  async function updateTrustPolicy(req: UpdateTrustPolicyRequest): Promise<TrustPolicyResponse> {
    const { api } = getStoreDependencies();
    savingTrustPolicy.value = true;
    error.value = null;
    try {
      const updated = await api.updateTrustPolicy(req);
      trustPolicy.value = updated;
      return updated;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to update handoff trust policy');
      throw err;
    } finally {
      savingTrustPolicy.value = false;
    }
  }

  async function resetTrustPolicyOverride(): Promise<TrustPolicyResponse> {
    const { api } = getStoreDependencies();
    savingTrustPolicy.value = true;
    error.value = null;
    try {
      const updated = await api.resetTrustPolicyOverride();
      trustPolicy.value = updated;
      return updated;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to reset handoff trust policy override');
      throw err;
    } finally {
      savingTrustPolicy.value = false;
    }
  }

  return {
    policies,
    trustPolicy,
    loading,
    savingTrustPolicy,
    error,
    fetchPolicies,
    fetchTrustPolicy,
    updateTrustPolicy,
    resetTrustPolicyOverride,
  };
});

export type PolicyStore = ReturnType<typeof usePolicyStore>;
type AssertPolicyStoreContract = PolicyStore extends PolicyStoreContract ? true : never;
export type _PolicyStoreContractCheck = AssertPolicyStoreContract;
