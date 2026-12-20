import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  ApplyModeSemanticsPresetRequest,
  ImportModeSemanticsYAMLRequest,
  ModeSemanticsExportResponse,
  ModeSemanticsPreviewResponse,
  ModeSemanticsResponse,
  ModeSemanticsRevisionView,
  RollbackModeSemanticsRequest,
  UpdateModeSemanticsRequest,
} from '../contract/schema';
import type { SemanticsStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const useSemanticsStore = defineStore('semantics', () => {
  const semantics = ref<ModeSemanticsResponse | null>(null);
  const revisions = ref<ModeSemanticsRevisionView[]>([]);
  const preview = ref<ModeSemanticsPreviewResponse | null>(null);
  const exportedYAML = ref<ModeSemanticsExportResponse | null>(null);
  const loading = ref<boolean>(false);
  const saving = ref<boolean>(false);
  const previewing = ref<boolean>(false);
  const error = ref<string | null>(null);

  function requireApi() {
    return getStoreDependencies().api;
  }

  async function fetchSemantics(): Promise<void> {
    const api = requireApi();
    if (!api.getSemantics) {
      return;
    }
    loading.value = true;
    error.value = null;
    try {
      semantics.value = await api.getSemantics();
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load mode semantics policy');
    } finally {
      loading.value = false;
    }
  }

  async function updateSemantics(req: UpdateModeSemanticsRequest): Promise<ModeSemanticsResponse> {
    const api = requireApi();
    if (!api.updateSemantics) {
      throw new Error('Semantics API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.updateSemantics(req);
      semantics.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to save mode semantics policy');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function applyPreset(req: ApplyModeSemanticsPresetRequest): Promise<ModeSemanticsResponse> {
    const api = requireApi();
    if (!api.applySemanticsPreset) {
      throw new Error('Semantics API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.applySemanticsPreset(req);
      semantics.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to apply mode semantics preset');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function resetToYAML(): Promise<ModeSemanticsResponse> {
    const api = requireApi();
    if (!api.resetSemanticsToYAML) {
      throw new Error('Semantics API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.resetSemanticsToYAML();
      semantics.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to reset mode semantics to YAML baseline');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function importFromYAML(req?: ImportModeSemanticsYAMLRequest): Promise<ModeSemanticsResponse> {
    const api = requireApi();
    if (!api.importSemanticsFromYAML) {
      throw new Error('Semantics API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.importSemanticsFromYAML(req);
      semantics.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to import mode semantics from guard-policy.yaml');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  async function exportYAML(): Promise<ModeSemanticsExportResponse> {
    const api = requireApi();
    if (!api.exportSemanticsYAML) {
      throw new Error('Semantics API is unavailable');
    }
    error.value = null;
    try {
      const resp = await api.exportSemanticsYAML();
      exportedYAML.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to export mode semantics YAML');
      throw err;
    }
  }

  async function fetchPreview(mode: string): Promise<ModeSemanticsPreviewResponse> {
    const api = requireApi();
    if (!api.previewSemantics) {
      throw new Error('Semantics API is unavailable');
    }
    previewing.value = true;
    error.value = null;
    try {
      const resp = await api.previewSemantics(mode);
      preview.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to preview mode semantics prompt');
      throw err;
    } finally {
      previewing.value = false;
    }
  }

  async function fetchRevisions(limit?: number): Promise<void> {
    const api = requireApi();
    if (!api.listSemanticsRevisions) {
      return;
    }
    error.value = null;
    try {
      const resp = await api.listSemanticsRevisions(limit);
      revisions.value = resp.revisions;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load mode semantics revisions');
    }
  }

  async function rollback(req: RollbackModeSemanticsRequest): Promise<ModeSemanticsResponse> {
    const api = requireApi();
    if (!api.rollbackSemantics) {
      throw new Error('Semantics API is unavailable');
    }
    saving.value = true;
    error.value = null;
    try {
      const resp = await api.rollbackSemantics(req);
      semantics.value = resp;
      return resp;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to rollback mode semantics policy');
      throw err;
    } finally {
      saving.value = false;
    }
  }

  function clear(): void {
    semantics.value = null;
    revisions.value = [];
    preview.value = null;
    exportedYAML.value = null;
    error.value = null;
  }

  return {
    semantics,
    revisions,
    preview,
    exportedYAML,
    loading,
    saving,
    previewing,
    error,
    fetchSemantics,
    updateSemantics,
    applyPreset,
    resetToYAML,
    importFromYAML,
    exportYAML,
    fetchPreview,
    fetchRevisions,
    rollback,
    clear,
  };
});

export type SemanticsStore = ReturnType<typeof useSemanticsStore>;
type AssertSemanticsStoreContract = SemanticsStore extends SemanticsStoreContract ? true : never;
export type _SemanticsStoreContractCheck = AssertSemanticsStoreContract;
