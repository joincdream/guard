import type {
  EventStreamClient,
  EventStreamHandlers,
  SSEConnectionState,
} from '../contract/api';
import type {
  ApprovalRequiredEventData,
  HandoffsUpdatedEventData,
  SessionsUpdatedEventData,
  SnapshotEventData,
  SystemLogEventData,
  VaultListResponse,
} from '../contract/schema';

const DEFAULT_SSE_URL = '/api/events';
const DEFAULT_BACKOFF_MS: readonly number[] = [1000, 2000, 4000, 15000];

export interface EventStreamOptions {
  url?: string;
  eventSourceFactory?: (url: string) => EventSource;
  backoffMs?: readonly number[];
  getVaultId?: () => string | null;
}

export function createEventStreamClient(options: EventStreamOptions = {}): EventStreamClient {
  const url = options.url ?? DEFAULT_SSE_URL;
  const createSource =
    options.eventSourceFactory ?? ((targetUrl: string): EventSource => new EventSource(targetUrl));
  const backoff =
    options.backoffMs && options.backoffMs.length > 0 ? options.backoffMs : DEFAULT_BACKOFF_MS;
  const getVaultId = options.getVaultId;

  return {
    connect(handlers: EventStreamHandlers): () => void {
      let disposed = false;
      let attempt = 0;
      let source: EventSource | null = null;
      let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
      let currentState: SSEConnectionState | null = null;

      const emitState = (next: SSEConnectionState): void => {
        if (currentState === next) {
          return;
        }
        currentState = next;
        handlers.onStateChange?.(next);
      };

      const closeSource = (): void => {
        if (source !== null) {
          source.close();
          source = null;
        }
      };

      const clearTimer = (): void => {
        if (reconnectTimer !== null) {
          clearTimeout(reconnectTimer);
          reconnectTimer = null;
        }
      };

      const scheduleReconnect = (): void => {
        if (disposed) {
          return;
        }
        closeSource();
        clearTimer();
        emitState('reconnecting');

        const idx = Math.min(attempt, backoff.length - 1);
        const delayMs = backoff[idx] ?? 15000;
        attempt += 1;

        reconnectTimer = setTimeout(() => {
          reconnectTimer = null;
          if (!disposed) {
            openConnection();
          }
        }, delayMs);
      };

      const openConnection = (): void => {
        if (disposed) {
          return;
        }
        emitState(attempt === 0 ? 'connecting' : 'reconnecting');

        const vaultId = getVaultId?.()?.trim();
        const targetUrl = vaultId
          ? `${url}${url.includes('?') ? '&' : '?'}vault=${encodeURIComponent(vaultId)}`
          : url;

        const es = createSource(targetUrl);
        source = es;

        es.onopen = (): void => {
          if (disposed || source !== es) {
            return;
          }
          attempt = 0;
          emitState('connected');
        };

        es.addEventListener('snapshot', (event: Event) => {
          if (disposed || source !== es) {
            return;
          }
          const data = parseMessageEvent<SnapshotEventData>(event);
          if (data !== undefined) {
            attempt = 0;
            emitState('connected');
            handlers.onSnapshot?.(data);
          }
        });

        es.addEventListener('handoffs_updated', (event: Event) => {
          if (disposed || source !== es) {
            return;
          }
          const data = parseMessageEvent<HandoffsUpdatedEventData>(event);
          if (data !== undefined) {
            handlers.onHandoffsUpdated?.(data);
          }
        });

        es.addEventListener('approval_required', (event: Event) => {
          if (disposed || source !== es) {
            return;
          }
          const data = parseMessageEvent<ApprovalRequiredEventData>(event);
          if (data !== undefined) {
            handlers.onApprovalRequired?.(data);
          }
        });

        es.addEventListener('sessions_updated', (event: Event) => {
          if (disposed || source !== es) {
            return;
          }
          const data = parseMessageEvent<SessionsUpdatedEventData>(event);
          if (data !== undefined) {
            handlers.onSessionsUpdated?.(data);
          }
        });

        es.addEventListener('system_log', (event: Event) => {
          if (disposed || source !== es) {
            return;
          }
          const data = parseMessageEvent<SystemLogEventData>(event);
          if (data !== undefined) {
            handlers.onSystemLog?.(data);
          }
        });

        es.addEventListener('vaults_updated', (event: Event) => {
          if (disposed || source !== es) {
            return;
          }
          const data = parseMessageEvent<VaultListResponse>(event);
          if (data !== undefined) {
            handlers.onVaultsUpdated?.(data);
          }
        });

        es.onerror = (): void => {
          if (disposed || source !== es) {
            return;
          }
          scheduleReconnect();
        };
      };

      openConnection();

      return (): void => {
        if (disposed) {
          return;
        }
        disposed = true;
        clearTimer();
        closeSource();
        emitState('disconnected');
      };
    },
  };
}

function parseMessageEvent<T>(event: Event): T | undefined {
  const msgEvent = event as MessageEvent<unknown>;
  if (typeof msgEvent.data !== 'string' || msgEvent.data.trim() === '') {
    return undefined;
  }
  try {
    return JSON.parse(msgEvent.data) as T;
  } catch {
    return undefined;
  }
}
