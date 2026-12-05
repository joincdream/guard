import type { LogEntry, LogLevel } from '../../contract/logging';

const DEFAULT_DURATION_MS: Record<LogLevel, number> = {
  debug: 4000,
  info: 4000,
  success: 4000,
  warning: 6000,
  error: 8000,
};

export function shouldEmitToast(entry: LogEntry): boolean {
  if (entry.toast === true) {
    return true;
  }
  if (entry.toast === false) {
    return false;
  }
  return entry.level === 'warning' || entry.level === 'error';
}

export function resolveToastDurationMs(entry: LogEntry): number {
  if (typeof entry.durationMs === 'number' && Number.isFinite(entry.durationMs) && entry.durationMs >= 0) {
    return entry.durationMs;
  }
  return DEFAULT_DURATION_MS[entry.level] ?? 4000;
}
