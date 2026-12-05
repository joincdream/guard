import { describe, expect, it, vi } from 'vitest';
import type { LogEntry, LogSink } from '../contract/logging';
import { createFrontendLogger } from './logger';

describe('createFrontendLogger (TC-FE-LOG-01 ~ 04)', () => {
  it('TC-FE-LOG-01: creates standard LogEntry via log() and shortcut methods', () => {
    const logger = createFrontendLogger();
    const received: LogEntry[] = [];
    logger.addSink({ name: 'capture', handle: (e) => received.push(e) });

    const e1 = logger.log({
      level: 'info',
      category: 'system',
      title: 'boot',
      detail: 'ready',
      code: 'INTERNAL_ERROR',
      requestId: 'req-1234',
      meta: { ok: true },
      toast: false,
      dedupeKey: 'k-1',
      durationMs: 2500,
    });
    const e2 = logger.debug('sse', 'dbg');
    const e3 = logger.info('action', 'inf');
    const e4 = logger.success('action', 'ok', { toast: true });
    const e5 = logger.warn('backend', 'wrn');
    const e6 = logger.error('api', 'err', { code: 'NETWORK_ERROR' });

    expect(received).toHaveLength(6);
    expect(new Set(received.map((e) => e.id)).size).toBe(6);
    for (const entry of received) {
      expect(entry.id).toBeTruthy();
      expect(Number.isNaN(Date.parse(entry.timestamp))).toBe(false);
    }

    expect(e1).toMatchObject({
      level: 'info',
      category: 'system',
      title: 'boot',
      detail: 'ready',
      code: 'INTERNAL_ERROR',
      requestId: 'req-1234',
      meta: { ok: true },
      toast: false,
      dedupeKey: 'k-1',
      durationMs: 2500,
    });
    expect(e2.level).toBe('debug');
    expect(e3.level).toBe('info');
    expect(e4.level).toBe('success');
    expect(e4.toast).toBe(true);
    expect(e5.level).toBe('warning');
    expect(e6.level).toBe('error');
    expect(e6.code).toBe('NETWORK_ERROR');
  });

  it('TC-FE-LOG-02: fans out to multiple sinks and honors unsubscribe', () => {
    const logger = createFrontendLogger();
    const a: LogEntry[] = [];
    const b: LogEntry[] = [];

    const unsubA = logger.addSink({ name: 'a', handle: (e) => a.push(e) });
    logger.addSink({ name: 'b', handle: (e) => b.push(e) });

    logger.info('system', 'first');
    expect(a).toHaveLength(1);
    expect(b).toHaveLength(1);
    expect(a[0]?.id).toBe(b[0]?.id);

    unsubA();
    logger.info('system', 'second');
    expect(a).toHaveLength(1);
    expect(b).toHaveLength(2);
    expect(b[1]?.title).toBe('second');
  });

  it('TC-FE-LOG-03: isolates sink exceptions so remaining sinks still receive entry', () => {
    const logger = createFrontendLogger();
    const received: LogEntry[] = [];

    const brokenSink: LogSink = {
      name: 'broken',
      handle: () => {
        throw new Error('sink exploded');
      },
    };
    const healthySink: LogSink = {
      name: 'healthy',
      handle: (e) => received.push(e),
    };

    logger.addSink(brokenSink);
    logger.addSink(healthySink);

    expect(() => logger.error('api', 'request failed')).not.toThrow();
    expect(received).toHaveLength(1);
    expect(received[0]?.title).toBe('request failed');
  });

  it('TC-FE-LOG-04: dispose() invokes sink.dispose() and stops further delivery', () => {
    const logger = createFrontendLogger();
    const disposeA = vi.fn();
    const disposeB = vi.fn();
    const handleA = vi.fn();
    const handleB = vi.fn();

    logger.addSink({ name: 'a', handle: handleA, dispose: disposeA });
    logger.addSink({ name: 'b', handle: handleB, dispose: disposeB });

    logger.dispose();
    expect(disposeA).toHaveBeenCalledTimes(1);
    expect(disposeB).toHaveBeenCalledTimes(1);

    logger.info('system', 'after dispose');
    expect(handleA).not.toHaveBeenCalled();
    expect(handleB).not.toHaveBeenCalled();
  });
});
