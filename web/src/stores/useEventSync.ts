import { defineStore } from 'pinia';
import { ref } from 'vue';
import type { SSEConnectionState } from '../contract/api';
import type {
  ApprovalRequiredEventData,
  HandoffsUpdatedEventData,
  SystemLogEventData,
  VaultListResponse,
} from '../contract/schema';
import type { EventSyncContract } from '../contract/store';
import { getStoreDependencies } from './registry';
import { useSessionStore } from './useSessionStore';
import { useThreadStore } from './useThreadStore';
import { useVaultStore } from './useVaultStore';
import { useWorkflowStore } from './useWorkflowStore';

export const useEventSync = defineStore('eventSync', () => {
  const connectionState = ref<SSEConnectionState>('disconnected');
  let disconnect: (() => void) | null = null;

  function start(): void {
    if (disconnect !== null) {
      return;
    }
    const { events, logger } = getStoreDependencies();
    const threadStore = useThreadStore();
    const sessionStore = useSessionStore();
    const vaultStore = useVaultStore();
    const workflowStore = useWorkflowStore();
    let prevState: SSEConnectionState = connectionState.value;

    disconnect = events.connect({
      onStateChange(state: SSEConnectionState): void {
        const previous = prevState;
        prevState = state;
        connectionState.value = state;

        if (state === 'reconnecting' && previous !== 'reconnecting') {
          logger?.warn('sse', '실시간 이벤트 연결이 끊어졌습니다', {
            detail: '자동 재연결을 시도하고 있습니다.',
            dedupeKey: 'sse:connection',
          });
        } else if (state === 'connected' && previous === 'reconnecting') {
          logger?.success('sse', '실시간 이벤트 연결이 복구되었습니다', {
            toast: true,
            dedupeKey: 'sse:connection',
          });
        }
      },
      onSnapshot(): void {
        void threadStore.fetchOverview();
      },
      onHandoffsUpdated(data: HandoffsUpdatedEventData): void {
        void threadStore.fetchOverview();
        void threadStore.fetchThreads();
        void workflowStore.fetchAudits();
        if (
          threadStore.selectedRootId !== null &&
          data.updated_root_ids.includes(threadStore.selectedRootId)
        ) {
          void threadStore.selectThread(threadStore.selectedRootId);
        }
      },
      onApprovalRequired(data: ApprovalRequiredEventData): void {
        notifyApprovalRequired(data);
        logger?.info('sse', `승인 대기 요청 도착 (${data.from} → ${data.to})`, {
          detail: `[${data.type}] ${data.summary}`,
          meta: {
            message_id: data.message_id,
            root_id: data.root_id,
          },
          toast: true,
          dedupeKey: `approval:${data.message_id}`,
        });
        void threadStore.fetchOverview();
        void threadStore.fetchThreads();
      },
      onSessionsUpdated(): void {
        void threadStore.fetchOverview();
        void sessionStore.fetchSessions();
      },
      onSystemLog(data: SystemLogEventData): void {
        logger?.log({
          level: data.level,
          category: 'backend',
          title: data.title,
          detail: data.detail,
          code: data.code,
          requestId: data.request_id,
          meta: {
            ...(data.meta ?? {}),
            backend_category: data.category,
          },
        });
      },
      onVaultsUpdated(data: VaultListResponse): void {
        vaultStore.applyVaultsSnapshot(data);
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

  function restart(): void {
    stop();
    start();
  }

  return {
    connectionState,
    start,
    stop,
    restart,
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
