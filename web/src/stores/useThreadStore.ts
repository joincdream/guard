import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  ApproveMessageResponse,
  DeleteResponse,
  Message,
  OverviewResponse,
  RejectMessageRequest,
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
  const toModeFilter = ref<string>('');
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
      const mode = toModeFilter.value.trim();
      if (mode !== '') {
        filter.to_mode = mode;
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
    toModeFilter.value = '';
    await fetchThreads();
  }

  async function setToModeFilter(mode: string): Promise<void> {
    toModeFilter.value = mode;
    boxFilter.value = 'open';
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

  function approveMessage(id: string): Promise<ApproveMessageResponse> {
    const { api } = getStoreDependencies();
    return runAction(id, () => api.approveMessage(id), (res) => res.message.root_id);
  }

  function rejectMessage(id: string, req: RejectMessageRequest): Promise<Message> {
    const { api } = getStoreDependencies();
    return runAction(id, () => api.rejectMessage(id, req), (msg) => msg.root_id);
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

  return {
    overview,
    threads,
    selectedRootId,
    selectedThread,
    boxFilter,
    toModeFilter,
    loading,
    actionPendingId,
    error,
    fetchOverview,
    fetchThreads,
    selectThread,
    clearSelection,
    setBoxFilter,
    setToModeFilter,
    sendMessage,
    approveMessage,
    rejectMessage,
    closeThread,
    reopenThread,
    deleteThread,
    deleteMessage,
  };
});

export type ThreadStore = ReturnType<typeof useThreadStore>;
// Compile-time check that the Pinia store satisfies ThreadStoreContract.
type AssertThreadStoreContract = ThreadStore extends ThreadStoreContract ? true : never;
export type _ThreadStoreContractCheck = AssertThreadStoreContract;
