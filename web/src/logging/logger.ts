import type {
  FrontendLogger,
  LogCategory,
  LogEntry,
  LogEventInput,
  LogShortcutOptions,
  LogSink,
} from '../contract/logging';

export interface FrontendLoggerOptions {
  now?: () => Date;
  idGenerator?: () => string;
}

export function createFrontendLogger(options: FrontendLoggerOptions = {}): FrontendLogger {
  const nowFn = options.now ?? ((): Date => new Date());
  let seq = 0;
  const nextId =
    options.idGenerator ??
    ((): string => {
      seq += 1;
      return `log-${Date.now()}-${seq}`;
    });

  const sinks = new Set<LogSink>();
  let disposed = false;

  function log(input: LogEventInput): LogEntry {
    const entry: LogEntry = {
      id: nextId(),
      level: input.level,
      category: input.category,
      title: input.title,
      detail: input.detail,
      code: input.code,
      requestId: input.requestId,
      meta: input.meta,
      toast: input.toast,
      dedupeKey: input.dedupeKey,
      durationMs: input.durationMs,
      timestamp: nowFn().toISOString(),
    };

    if (disposed) {
      return entry;
    }

    for (const sink of Array.from(sinks)) {
      try {
        sink.handle(entry);
      } catch {
        // Isolate sink failures so one broken sink never breaks logging or callers.
      }
    }

    return entry;
  }

  function addSink(sink: LogSink): () => void {
    if (disposed) {
      return (): void => {};
    }
    sinks.add(sink);
    let removed = false;
    return (): void => {
      if (removed) {
        return;
      }
      removed = true;
      sinks.delete(sink);
    };
  }

  function dispose(): void {
    if (disposed) {
      return;
    }
    disposed = true;
    const activeSinks = Array.from(sinks);
    sinks.clear();
    for (const sink of activeSinks) {
      try {
        sink.dispose?.();
      } catch {
        // Isolate sink dispose errors.
      }
    }
  }

  return {
    log,
    debug(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry {
      return log({ ...opts, level: 'debug', category, title });
    },
    info(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry {
      return log({ ...opts, level: 'info', category, title });
    },
    success(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry {
      return log({ ...opts, level: 'success', category, title });
    },
    warn(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry {
      return log({ ...opts, level: 'warning', category, title });
    },
    error(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry {
      return log({ ...opts, level: 'error', category, title });
    },
    addSink,
    dispose,
  };
}
