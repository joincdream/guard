import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  ApproveMessageRequest,
  ApproveMessageResponse,
  ApprovePreset,
  DeleteResponse,
  GitFileDiffResponse,
  Message,
  OverviewResponse,
  RejectMessageRequest,
  RejectMessageResponse,
  SaveApprovePresetRequest,
  SendMessageRequest,
  ThreadBoxFilter,
  ThreadDetailResponse,
  ThreadFilter,
  ThreadStateResponse,
  ThreadSummary,
} from '../contract/schema';
import type { ThreadStoreContract } from '../contract/store';
import {
  extractErrorMessage,
  getStoreDependencies,
  isTransitionConflict,
} from './registry';

export const useThreadStore = defineStore('thread', () => {
  const overview = ref<OverviewResponse | null>(null);
  const threads = ref<ThreadSummary[]>([]);
  const selectedRootId = ref<string | null>(null);
  const selectedThread = ref<ThreadDetailResponse | null>(null);
  const boxFilter = ref<ThreadBoxFilter>('open');
  const modeFilter = ref<string>('');
  const approvePresets = ref<ApprovePreset[]>([]);
  const loading = ref<boolean>(false);
  const actionPendingId = ref<string | null>(null);
  const error = ref<string | null>(null);

  async function fetchOverview(): Promise<void> {
    const { api } = getStoreDependencies();
    try {
      overview.value = await api.getOverview();
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load overview');
    }
  }

  async function fetchThreads(): Promise<void> {
    const { api } = getStoreDependencies();
    loading.value = true;
    error.value = null;
    try {
      const filter: ThreadFilter = { box: boxFilter.value };
      const mode = modeFilter.value.trim();
      if (mode !== '') {
        filter.mode = mode;
      }
      const res = await api.listThreads(filter);
      threads.value = res.threads;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load threads');
    } finally {
      loading.value = false;
    }
  }

  async function selectThread(rootId: string): Promise<void> {
    const { api } = getStoreDependencies();
    selectedRootId.value = rootId;
    loading.value = true;
    error.value = null;
    try {
      const detail = await api.getThread(rootId);
      if (selectedRootId.value === rootId) {
        selectedThread.value = detail;
      }
    } catch (err: unknown) {
      if (selectedRootId.value === rootId) {
        error.value = extractErrorMessage(err, 'Failed to load thread detail');
      }
    } finally {
      if (selectedRootId.value === rootId || selectedRootId.value === null) {
        loading.value = false;
      }
    }
  }

  function clearSelection(): void {
    selectedRootId.value = null;
    selectedThread.value = null;
  }

  async function setBoxFilter(box: ThreadBoxFilter): Promise<void> {
    boxFilter.value = box;
    modeFilter.value = '';
    await fetchThreads();
  }

  async function setModeFilter(mode: string): Promise<void> {
    modeFilter.value = mode;
    await fetchThreads();
  }

  async function refreshAfterMutation(focusRootId?: string): Promise<void> {
    const targetRootId = focusRootId ?? selectedRootId.value;
    const tasks: Promise<void>[] = [fetchOverview(), fetchThreads()];
    if (targetRootId) {
      tasks.push(selectThread(targetRootId));
    }
    await Promise.all(tasks);
  }

  async function runAction<T>(
    pendingKey: string,
    fn: () => Promise<T>,
    resolveRootId?: (result: T) => string | undefined,
  ): Promise<T> {
    actionPendingId.value = pendingKey;
    error.value = null;
    try {
      const result = await fn();
      await refreshAfterMutation(resolveRootId?.(result));
      return result;
    } catch (err: unknown) {
      const actionError = extractErrorMessage(err, 'Action failed');
      error.value = actionError;
      if (isTransitionConflict(err)) {
        await refreshAfterMutation();
        error.value = actionError;
      }
      throw err;
    } finally {
      actionPendingId.value = null;
    }
  }

  function sendMessage(req: SendMessageRequest): Promise<Message> {
    const { api } = getStoreDependencies();
    return runAction('send', () => api.sendMessage(req), (msg) => msg.root_id || msg.id);
  }

  function approveMessage(
    id: string,
    req?: ApproveMessageRequest,
  ): Promise<ApproveMessageResponse> {
    const { api } = getStoreDependencies();
    return runAction(id, () => api.approveMessage(id, req), (res) => res.message.root_id);
  }

  function rejectMessage(id: string, req: RejectMessageRequest): Promise<RejectMessageResponse> {
    const { api } = getStoreDependencies();
    return runAction(id, () => api.rejectMessage(id, req), (res) => res.message.root_id);
  }

  async function fetchApprovePresets(): Promise<void> {
    const { api } = getStoreDependencies();
    try {
      const res = await api.listApprovePresets();
      approvePresets.value = res.presets;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load approve presets');
    }
  }

  function normalizePresetScopeMode(raw: string | undefined): string {
    const trimmed = raw?.trim().toLowerCase() ?? '';
    return trimmed !== '' ? trimmed : '*';
  }

  async function saveApprovePreset(req: SaveApprovePresetRequest): Promise<ApprovePreset> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const saved = await api.saveApprovePreset(req);
      const savedFrom = normalizePresetScopeMode(saved.from_mode);
      const savedTo = normalizePresetScopeMode(saved.to_mode);
      const next = approvePresets.value
        .filter((p) => p.id !== saved.id)
        .map((p) => {
          if (
            saved.auto_apply &&
            p.auto_apply &&
            normalizePresetScopeMode(p.from_mode) === savedFrom &&
            normalizePresetScopeMode(p.to_mode) === savedTo
          ) {
            return { ...p, auto_apply: false };
          }
          return p;
        });
      approvePresets.value = [saved, ...next];
      return saved;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to save approve preset');
      throw err;
    }
  }

  async function deleteApprovePreset(id: string): Promise<DeleteResponse> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const res = await api.deleteApprovePreset(id);
      approvePresets.value = approvePresets.value.filter((p) => p.id !== id);
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to delete approve preset');
      throw err;
    }
  }

  function closeThread(rootId: string): Promise<ThreadStateResponse> {
    const { api } = getStoreDependencies();
    return runAction(rootId, () => api.closeThread(rootId), (res) => res.root_id);
  }

  function reopenThread(rootId: string): Promise<ThreadStateResponse> {
    const { api } = getStoreDependencies();
    return runAction(rootId, () => api.reopenThread(rootId), (res) => res.root_id);
  }

  async function deleteThread(rootId: string): Promise<DeleteResponse> {
    const { api } = getStoreDependencies();
    actionPendingId.value = rootId;
    error.value = null;
    try {
      const res = await api.deleteThread(rootId);
      if (selectedRootId.value === rootId) {
        clearSelection();
      }
      await Promise.all([fetchOverview(), fetchThreads()]);
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to delete thread');
      throw err;
    } finally {
      actionPendingId.value = null;
    }
  }

  async function deleteMessage(id: string): Promise<DeleteResponse> {
    const { api } = getStoreDependencies();
    actionPendingId.value = id;
    error.value = null;
    try {
      const res = await api.deleteMessage(id);
      const targetRootId = res.root_id ?? selectedRootId.value;
      await Promise.all([fetchOverview(), fetchThreads()]);
      if (targetRootId && selectedRootId.value === targetRootId) {
        try {
          const detail = await api.getThread(targetRootId);
          if (selectedRootId.value === targetRootId) {
            selectedThread.value = detail;
          }
        } catch {
          // Thread was removed because its last message was deleted.
          if (selectedRootId.value === targetRootId) {
            clearSelection();
          }
        }
      }
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to delete message');
      throw err;
    } finally {
      actionPendingId.value = null;
    }
  }

  async function fetchGitFileDiff(
    path: string,
    baseRef?: string,
  ): Promise<GitFileDiffResponse> {
    const { api } = getStoreDependencies();
    if (!api.getGitFileDiff) {
      throw new Error('getGitFileDiff is not supported by API client');
    }
    return api.getGitFileDiff(path, baseRef);
  }

  return {
    overview,
    threads,
    selectedRootId,
    selectedThread,
    boxFilter,
    modeFilter,
    approvePresets,
    loading,
    actionPendingId,
    error,
    fetchOverview,
    fetchThreads,
    selectThread,
    clearSelection,
    setBoxFilter,
    setModeFilter,
    sendMessage,
    approveMessage,
    rejectMessage,
    fetchApprovePresets,
    saveApprovePreset,
    deleteApprovePreset,
    closeThread,
    reopenThread,
    deleteThread,
    deleteMessage,
    fetchGitFileDiff,
  };
});

export type ThreadStore = ReturnType<typeof useThreadStore>;
// Compile-time check that the Pinia store satisfies ThreadStoreContract.
type AssertThreadStoreContract = ThreadStore extends ThreadStoreContract ? true : never;
export type _ThreadStoreContractCheck = AssertThreadStoreContract;
