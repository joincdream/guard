import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  ResetViolationsResponse,
  SessionPolicyResponse,
  SessionView,
} from '../contract/schema';
import type { SessionStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const useSessionStore = defineStore('session', () => {
  const sessions = ref<SessionView[]>([]);
  const selectedSessionId = ref<string | null>(null);
  const selectedPolicy = ref<SessionPolicyResponse | null>(null);
  const loading = ref<boolean>(false);
  const error = ref<string | null>(null);

  async function fetchSessions(): Promise<void> {
    const { api } = getStoreDependencies();
    loading.value = true;
    error.value = null;
    try {
      const res = await api.listSessions();
      sessions.value = res.sessions;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to load sessions');
    } finally {
      loading.value = false;
    }
  }

  async function selectSession(sessionId: string): Promise<void> {
    const { api } = getStoreDependencies();
    const isSwitching = selectedSessionId.value !== sessionId;
    selectedSessionId.value = sessionId;
    if (isSwitching) {
      selectedPolicy.value = null;
    }
    loading.value = true;
    error.value = null;
    try {
      const policy = await api.getSessionPolicy(sessionId);
      if (selectedSessionId.value === sessionId) {
        selectedPolicy.value = policy;
      }
    } catch (err: unknown) {
      if (selectedSessionId.value === sessionId) {
        error.value = extractErrorMessage(err, 'Failed to load session policy');
      }
    } finally {
      if (selectedSessionId.value === sessionId || selectedSessionId.value === null) {
        loading.value = false;
      }
    }
  }

  function clearSelection(): void {
    selectedSessionId.value = null;
    selectedPolicy.value = null;
  }

  async function resetViolations(sessionId: string): Promise<ResetViolationsResponse> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const res = await api.resetViolations(sessionId);
      const tasks: Promise<void>[] = [fetchSessions()];
      if (selectedSessionId.value === sessionId) {
        tasks.push(selectSession(sessionId));
      }
      await Promise.all(tasks);
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to reset violations');
      throw err;
    }
  }

  return {
    sessions,
    selectedSessionId,
    selectedPolicy,
    loading,
    error,
    fetchSessions,
    selectSession,
    clearSelection,
    resetViolations,
  };
});

export type SessionStore = ReturnType<typeof useSessionStore>;
type AssertSessionStoreContract = SessionStore extends SessionStoreContract ? true : never;
export type _SessionStoreContractCheck = AssertSessionStoreContract;
