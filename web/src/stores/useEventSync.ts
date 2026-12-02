import { defineStore } from 'pinia';
import { ref } from 'vue';
import type { SSEConnectionState } from '../contract/api';
import type {
  ApprovalRequiredEventData,
  HandoffsUpdatedEventData,
} from '../contract/schema';
import type { EventSyncContract } from '../contract/store';
import { getStoreDependencies } from './registry';
import { useSessionStore } from './useSessionStore';
import { useThreadStore } from './useThreadStore';

export const useEventSync = defineStore('eventSync', () => {
  const connectionState = ref<SSEConnectionState>('disconnected');
  let disconnect: (() => void) | null = null;

  function start(): void {
    if (disconnect !== null) {
      return;
    }
    const { events } = getStoreDependencies();
    const threadStore = useThreadStore();
    const sessionStore = useSessionStore();

    disconnect = events.connect({
      onStateChange(state: SSEConnectionState): void {
        connectionState.value = state;
      },
      onSnapshot(): void {
        void threadStore.fetchOverview();
      },
      onHandoffsUpdated(data: HandoffsUpdatedEventData): void {
        void threadStore.fetchOverview();
        void threadStore.fetchThreads();
        if (
          threadStore.selectedRootId !== null &&
          data.updated_root_ids.includes(threadStore.selectedRootId)
        ) {
          void threadStore.selectThread(threadStore.selectedRootId);
        }
      },
      onApprovalRequired(data: ApprovalRequiredEventData): void {
        notifyApprovalRequired(data);
        void threadStore.fetchOverview();
        void threadStore.fetchThreads();
      },
      onSessionsUpdated(): void {
        void threadStore.fetchOverview();
        void sessionStore.fetchSessions();
        if (sessionStore.selectedSessionId !== null) {
          void sessionStore.selectSession(sessionStore.selectedSessionId);
        }
      },
    });
  }

  function stop(): void {
    if (disconnect !== null) {
      disconnect();
      disconnect = null;
    }
    connectionState.value = 'disconnected';
  }

  return {
    connectionState,
    start,
    stop,
  };
});

function notifyApprovalRequired(data: ApprovalRequiredEventData): void {
  if (typeof globalThis === 'undefined' || !('Notification' in globalThis)) {
    return;
  }
  const NotificationCtor = globalThis.Notification;
  if (typeof NotificationCtor !== 'function' || NotificationCtor.permission !== 'granted') {
    return;
  }
  try {
    new NotificationCtor(`Guard Approval Required (${data.from} → ${data.to})`, {
      body: `[${data.type}] ${data.summary}`,
      tag: data.message_id,
    });
  } catch {
    // Ignore browser notification errors in restricted or headless environments.
  }
}

export type EventSyncStore = ReturnType<typeof useEventSync>;
type AssertEventSyncContract = EventSyncStore extends EventSyncContract ? true : never;
export type _EventSyncContractCheck = AssertEventSyncContract;
