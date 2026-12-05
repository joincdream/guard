// PLAN-owned Central Frontend Logging contracts (framework-agnostic).
// DEV/TEST read-only.

import type { ErrorCode } from './schema';

export type LogLevel = 'debug' | 'info' | 'success' | 'warning' | 'error';

export type LogCategory = 'action' | 'api' | 'sse' | 'backend' | 'system';

export type LogLevelFilter = 'all' | LogLevel;

export type LogCategoryFilter = 'all' | LogCategory;

export type LogErrorCode = ErrorCode | 'NETWORK_ERROR' | 'UNKNOWN_ERROR';

export interface LogEventInput {
  level: LogLevel;
  category: LogCategory;
  title: string;
  detail?: string;
  code?: LogErrorCode;
  requestId?: string;
  meta?: Record<string, unknown>;
  /**
   * Toast Sink routing hint:
   * - true: always emit toast
   * - false: log only (never emit toast)
   * - undefined: follow Toast Sink default policy (emit for warning/error, log-only otherwise)
   */
  toast?: boolean;
  dedupeKey?: string;
  durationMs?: number;
}

export interface LogEntry {
  id: string;
  level: LogLevel;
  category: LogCategory;
  title: string;
  detail?: string;
  code?: LogErrorCode;
  requestId?: string;
  meta?: Record<string, unknown>;
  toast?: boolean;
  dedupeKey?: string;
  durationMs?: number;
  timestamp: string;
}

export interface LogSink {
  readonly name: string;
  handle(entry: LogEntry): void;
  dispose?(): void;
}

export type LogShortcutOptions = Omit<LogEventInput, 'level' | 'category' | 'title'>;

export interface FrontendLogger {
  log(input: LogEventInput): LogEntry;
  debug(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry;
  info(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry;
  success(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry;
  warn(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry;
  error(category: LogCategory, title: string, opts?: LogShortcutOptions): LogEntry;
  addSink(sink: LogSink): () => void;
  dispose(): void;
}
