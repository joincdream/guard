import { defineStore } from 'pinia';
import { ref } from 'vue';
import type {
  ResetViolationsResponse,
  ResumeSessionResponse,
  SessionView,
} from '../contract/schema';
import type { SessionStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const useSessionStore = defineStore('session', () => {
  const sessions = ref<SessionView[]>([]);
  const selectedSessionId = ref<string | null>(null);
  const loading = ref<boolean>(false);
  const error = ref<string | null>(null);

  function upsertSession(updated: SessionView): void {
    const idx = sessions.value.findIndex((s) => s.id === updated.id);
    if (idx >= 0) {
      sessions.value = [
        ...sessions.value.slice(0, idx),
        updated,
        ...sessions.value.slice(idx + 1),
      ];
    } else {
      sessions.value = [updated, ...sessions.value];
    }
  }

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
    selectedSessionId.value = sessionId;
    error.value = null;
  }

  function clearSelection(): void {
    selectedSessionId.value = null;
  }

  async function resetViolations(sessionId: string): Promise<ResetViolationsResponse> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const res = await api.resetViolations(sessionId);
      await fetchSessions();
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to reset violations');
      throw err;
    }
  }

  async function updateMode(sessionId: string, mode: string): Promise<SessionView> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const updated = await api.updateSessionMode(sessionId, { mode });
      upsertSession(updated);
      return updated;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to update session mode');
      throw err;
    }
  }

  async function updateScope(sessionId: string, paths: string[]): Promise<SessionView> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const updated = await api.updateSessionScope(sessionId, {
        allowed_write_paths: paths,
      });
      upsertSession(updated);
      return updated;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to update session scope');
      throw err;
    }
  }

  async function pauseSession(sessionId: string, reason?: string): Promise<SessionView> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const updated = await api.pauseSession(sessionId, reason ? { reason } : undefined);
      upsertSession(updated);
      return updated;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to pause session');
      throw err;
    }
  }

  async function resumeSession(
    sessionId: string,
    notify?: boolean,
  ): Promise<ResumeSessionResponse> {
    const { api } = getStoreDependencies();
    error.value = null;
    try {
      const res = await api.resumeSession(sessionId, { notify: Boolean(notify) });
      upsertSession(res.session);
      return res;
    } catch (err: unknown) {
      error.value = extractErrorMessage(err, 'Failed to resume session');
      throw err;
    }
  }

  return {
    sessions,
    selectedSessionId,
    loading,
    error,
    fetchSessions,
    selectSession,
    clearSelection,
    resetViolations,
    updateMode,
    updateScope,
    pauseSession,
    resumeSession,
  };
});

export type SessionStore = ReturnType<typeof useSessionStore>;
type AssertSessionStoreContract = SessionStore extends SessionStoreContract ? true : never;
export type _SessionStoreContractCheck = AssertSessionStoreContract;
