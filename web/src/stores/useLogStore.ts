import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import type {
  FrontendLogger,
  LogCategoryFilter,
  LogEntry,
  LogLevelFilter,
  LogSink,
} from '../contract/logging';
import type { LogStoreContract, ToastItem } from '../contract/store';
import { resolveToastDurationMs, shouldEmitToast } from '../logging/sinks/toastPolicy';

export const MAX_LOG_ENTRIES = 200;
export const MAX_VISIBLE_TOASTS = 4;

export const useLogStore = defineStore('log', () => {
  const logs = ref<LogEntry[]>([]);
  const toasts = ref<ToastItem[]>([]);
  const drawerOpen = ref<boolean>(false);
  const levelFilter = ref<LogLevelFilter>('all');
  const categoryFilter = ref<LogCategoryFilter>('all');
  const unreadAlertCount = ref<number>(0);

  const toastTimers = new Map<string, ReturnType<typeof setTimeout>>();
  let detachActiveSinks: (() => void) | null = null;

  const filteredLogs = computed<LogEntry[]>(() => {
    return logs.value.filter((entry) => {
      if (levelFilter.value !== 'all' && entry.level !== levelFilter.value) {
        return false;
      }
      if (categoryFilter.value !== 'all' && entry.category !== categoryFilter.value) {
        return false;
      }
      return true;
    });
  });

  function clearToastTimer(id: string): void {
    const timer = toastTimers.get(id);
    if (timer !== undefined) {
      clearTimeout(timer);
      toastTimers.delete(id);
    }
  }

  function clearAllToastTimers(): void {
    for (const timer of toastTimers.values()) {
      clearTimeout(timer);
    }
    toastTimers.clear();
  }

  function scheduleToastDismiss(id: string, durationMs: number): void {
    clearToastTimer(id);
    if (durationMs <= 0) {
      return;
    }
    const timer = setTimeout(() => {
      toastTimers.delete(id);
      dismissToast(id);
    }, durationMs);
    toastTimers.set(id, timer);
  }

  function pushLogEntry(entry: LogEntry): void {
    const next = [entry, ...logs.value];
    if (next.length > MAX_LOG_ENTRIES) {
      next.length = MAX_LOG_ENTRIES;
    }
    logs.value = next;

    if (!drawerOpen.value && (entry.level === 'warning' || entry.level === 'error')) {
      unreadAlertCount.value += 1;
    }
  }

  function pushToastFromEntry(entry: LogEntry): void {
    if (!shouldEmitToast(entry)) {
      return;
    }
    const durationMs = resolveToastDurationMs(entry);

    if (entry.dedupeKey) {
      const existingIdx = toasts.value.findIndex((item) => item.dedupeKey === entry.dedupeKey);
      if (existingIdx !== -1) {
        const existing = toasts.value[existingIdx];
        if (existing) {
          const updated: ToastItem = {
            ...existing,
            logId: entry.id,
            level: entry.level,
            category: entry.category,
            title: entry.title,
            detail: entry.detail,
            createdAt: entry.timestamp,
          };
          const next = [...toasts.value];
          next[existingIdx] = updated;
          toasts.value = next;
          scheduleToastDismiss(existing.id, durationMs);
          return;
        }
      }
    }

    const toastId = `toast-${entry.id}`;
    const item: ToastItem = {
      id: toastId,
      logId: entry.id,
      level: entry.level,
      category: entry.category,
      title: entry.title,
      detail: entry.detail,
      createdAt: entry.timestamp,
      dedupeKey: entry.dedupeKey,
    };

    const next = [...toasts.value, item];
    while (next.length > MAX_VISIBLE_TOASTS) {
      const evicted = next.shift();
      if (evicted) {
        clearToastTimer(evicted.id);
      }
    }
    toasts.value = next;
    scheduleToastDismiss(toastId, durationMs);
  }

  function attachToLogger(logger: FrontendLogger): () => void {
    if (detachActiveSinks !== null) {
      detachActiveSinks();
      detachActiveSinks = null;
    }

    const ringBufferSink: LogSink = {
      name: 'ring-buffer',
      handle(entry: LogEntry): void {
        pushLogEntry(entry);
      },
    };

    const toastSink: LogSink = {
      name: 'toast',
      handle(entry: LogEntry): void {
        pushToastFromEntry(entry);
      },
      dispose(): void {
        clearAllToastTimers();
      },
    };

    const unsubRing = logger.addSink(ringBufferSink);
    const unsubToast = logger.addSink(toastSink);

    let detached = false;
    const detach = (): void => {
      if (detached) {
        return;
      }
      detached = true;
      unsubRing();
      unsubToast();
      clearAllToastTimers();
      if (detachActiveSinks === detach) {
        detachActiveSinks = null;
      }
    };

    detachActiveSinks = detach;
    return detach;
  }

  function dismissToast(id: string): void {
    clearToastTimer(id);
    toasts.value = toasts.value.filter((item) => item.id !== id);
  }

  function clearToasts(): void {
    clearAllToastTimers();
    toasts.value = [];
  }

  function clearLogs(): void {
    logs.value = [];
    unreadAlertCount.value = 0;
  }

  function setLevelFilter(filter: LogLevelFilter): void {
    levelFilter.value = filter;
  }

  function setCategoryFilter(filter: LogCategoryFilter): void {
    categoryFilter.value = filter;
  }

  function openDrawer(): void {
    drawerOpen.value = true;
    unreadAlertCount.value = 0;
  }

  function closeDrawer(): void {
    drawerOpen.value = false;
  }

  function toggleDrawer(): void {
    if (drawerOpen.value) {
      closeDrawer();
    } else {
      openDrawer();
    }
  }

  return {
    logs,
    toasts,
    drawerOpen,
    levelFilter,
    categoryFilter,
    unreadAlertCount,
    filteredLogs,
    attachToLogger,
    dismissToast,
    clearToasts,
    clearLogs,
    setLevelFilter,
    setCategoryFilter,
    openDrawer,
    closeDrawer,
    toggleDrawer,
  };
});

export type LogStore = ReturnType<typeof useLogStore>;
type AssertLogStoreContract = LogStore extends LogStoreContract ? true : never;
export type _LogStoreContractCheck = AssertLogStoreContract;
