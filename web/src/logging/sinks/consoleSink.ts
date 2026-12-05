import type { LogEntry, LogSink } from '../../contract/logging';

export interface ConsoleLike {
  debug: (...args: unknown[]) => void;
  info: (...args: unknown[]) => void;
  warn: (...args: unknown[]) => void;
  error: (...args: unknown[]) => void;
}

export interface ConsoleSinkOptions {
  target?: ConsoleLike;
}

export function createConsoleSink(options: ConsoleSinkOptions = {}): LogSink {
  const target: ConsoleLike = options.target ?? globalThis.console;

  return {
    name: 'console',
    handle(entry: LogEntry): void {
      const prefix = `[guard-web][${entry.category}] ${entry.title}`;
      const details: Record<string, unknown> = {};
      if (entry.detail) {
        details['detail'] = entry.detail;
      }
      if (entry.code) {
        details['code'] = entry.code;
      }
      if (entry.requestId) {
        details['requestId'] = entry.requestId;
      }
      if (entry.meta && Object.keys(entry.meta).length > 0) {
        details['meta'] = entry.meta;
      }

      const hasDetails = Object.keys(details).length > 0;
      switch (entry.level) {
        case 'debug':
          if (hasDetails) {
            target.debug(prefix, details);
          } else {
            target.debug(prefix);
          }
          break;
        case 'warning':
          if (hasDetails) {
            target.warn(prefix, details);
          } else {
            target.warn(prefix);
          }
          break;
        case 'error':
          if (hasDetails) {
            target.error(prefix, details);
          } else {
            target.error(prefix);
          }
          break;
        case 'info':
        case 'success':
        default:
          if (hasDetails) {
            target.info(prefix, details);
          } else {
            target.info(prefix);
          }
          break;
      }
    },
  };
}
