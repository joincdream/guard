import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  ApplyWorkflowPresetRequest,
  ImportWorkflowYAMLRequest,
  RollbackWorkflowRequest,
  UpdateWorkflowPolicyRequest,
  WorkflowAuditView,
  WorkflowExportResponse,
  WorkflowPolicyResponse,
  WorkflowRevisionView,
  WorkflowSimulateRequest,
  WorkflowSimulateResponse,
} from '../contract/schema';
import type { WorkflowStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const useWorkflowStore = defineStore('workflow', () => {
  const workflow = ref<WorkflowPolicyResponse | null>(null);
  const revisions = ref<WorkflowRevisionView[]>([]);
  const audits = ref<WorkflowAuditView[]>([]);
  const recentDenyCount = ref<number>(0);
  const simulationResult = ref<WorkflowSimulateResponse | null>(null);
  const exportedYAML = ref<WorkflowExportResponse | null>(null);
  const loading = ref<boolean>(false);
  const saving = ref<boolean>(false);
  const simulating = ref<boolean>(false);
  const error = ref<string | null>(null);

  function requireWorkflowApi() {
    const { api } = getStoreDependencies();
    return api;
  }

  function syncWorkflowState(resp: WorkflowPolicyResponse): void {
    workflow.value = resp;
    recentDenyCount.value = resp.recent_deny_count;
  }

  async function fetchWorkflow(): Promise<void> {
    const api = requireWorkflowApi();
    if (!api.getWorkflow) {
      return;
    }
    loading.value = true;
    error.value = null;
    try {
      const resp = await api.getWorkflow();
      syncWorkflowState(resp);
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load workflow guard policy');
    } finally {
      loading.value = false;
    }
  }

  async function updateWorkflow(req: UpdateWorkflowPolicyRequest): Promise<WorkflowPolicyResponse> {
    const api = requireWorkflowApi();
    if (!api.updateWorkflow) {
      throw new Error('Workflow API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.updateWorkflow(req);
      syncWorkflowState(resp);
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to update workflow guard policy');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function applyPreset(req: ApplyWorkflowPresetRequest): Promise<WorkflowPolicyResponse> {
    const api = requireWorkflowApi();
    if (!api.applyWorkflowPreset) {
      throw new Error('Workflow API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.applyWorkflowPreset(req);
      syncWorkflowState(resp);
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to apply workflow preset');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function resetToYAML(): Promise<WorkflowPolicyResponse> {
    const api = requireWorkflowApi();
    if (!api.resetWorkflowToYAML) {
      throw new Error('Workflow API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.resetWorkflowToYAML();
      syncWorkflowState(resp);
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to reset workflow guard to YAML baseline');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function importFromYAML(req?: ImportWorkflowYAMLRequest): Promise<WorkflowPolicyResponse> {
    const api = requireWorkflowApi();
    if (!api.importWorkflowFromYAML) {
      throw new Error('Workflow API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.importWorkflowFromYAML(req);
      syncWorkflowState(resp);
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to import workflow from guard-policy.yaml');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function exportYAML(): Promise<WorkflowExportResponse> {
    const api = requireWorkflowApi();
    if (!api.exportWorkflowYAML) {
      throw new Error('Workflow API is unavailable');
    }
    error.value = null;
    try {
      const resp = await api.exportWorkflowYAML();
      exportedYAML.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to export workflow YAML');
      throw err;
    }
  }

  async function simulate(req: WorkflowSimulateRequest): Promise<WorkflowSimulateResponse> {
    const api = requireWorkflowApi();
    if (!api.simulateWorkflow) {
      throw new Error('Workflow API is unavailable');
    }
    simulating.value = true;
    error.value = null;
    try {
      const resp = await api.simulateWorkflow(req);
      simulationResult.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to simulate workflow transition');
      throw err;
    } finally {
      simulating.value = false;
    }
  }

  async function fetchRevisions(limit?: number): Promise<void> {
    const api = requireWorkflowApi();
    if (!api.listWorkflowRevisions) {
      return;
    }
    error.value = null;
    try {
      const resp = await api.listWorkflowRevisions(limit);
      revisions.value = resp.revisions;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load workflow revisions');
    }
  }

  async function rollback(req: RollbackWorkflowRequest): Promise<WorkflowPolicyResponse> {
    const api = requireWorkflowApi();
    if (!api.rollbackWorkflow) {
      throw new Error('Workflow API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.rollbackWorkflow(req);
      syncWorkflowState(resp);
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to rollback workflow policy');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function fetchAudits(params?: { decision?: string; limit?: number }): Promise<void> {
    const api = requireWorkflowApi();
    if (!api.listWorkflowAudits) {
      return;
    }
    error.value = null;
    try {
      const resp = await api.listWorkflowAudits(params);
      audits.value = resp.audits;
      recentDenyCount.value = resp.recent_deny_count;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load workflow audit logs');
    }
  }

  function clearSimulation(): void {
    simulationResult.value = null;
  }

  return {
    workflow,
    revisions,
    audits,
    recentDenyCount,
    simulationResult,
    exportedYAML,
    loading,
    saving,
    simulating,
    error,
    fetchWorkflow,
    updateWorkflow,
    applyPreset,
    resetToYAML,
    importFromYAML,
    exportYAML,
    simulate,
    fetchRevisions,
    rollback,
    fetchAudits,
    clearSimulation,
  };
});

export type WorkflowStore = ReturnType<typeof useWorkflowStore>;
type AssertWorkflowStoreContract = WorkflowStore extends WorkflowStoreContract ? true : never;
export type _WorkflowStoreContractCheck = AssertWorkflowStoreContract;
