import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createFrontendLogger } from '../logging/logger';
import { useLogStore } from './useLogStore';

describe('useLogStore (TC-FE-LST-01 ~ 06)', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('TC-FE-LST-01: enforces 200-entry RingBuffer cap keeping newest entries', () => {
    const logger = createFrontendLogger();
    const store = useLogStore();
    store.attachToLogger(logger);

    for (let i = 1; i <= 205; i++) {
      logger.info('system', `entry-${i}`);
    }

    expect(store.logs).toHaveLength(200);
    const titles = store.logs.map((l) => l.title);
    expect(titles).toContain('entry-205');
    expect(titles).toContain('entry-6');
    expect(titles).not.toContain('entry-1');
    expect(titles).not.toContain('entry-5');
  });

  it('TC-FE-LST-02: enforces toast routing policy, 4-toast cap, and cleans up evicted toast timer', () => {
    const logger = createFrontendLogger();
    const store = useLogStore();
    store.attachToLogger(logger);

    // Default policy: debug/info do not emit toasts.
    logger.debug('system', 'dbg');
    logger.info('system', 'inf');
    expect(store.toasts).toHaveLength(0);

    // Explicit toast overrides.
    logger.info('action', 'forced toast', { toast: true });
    logger.error('api', 'log only error', { toast: false });
    expect(store.toasts).toHaveLength(1);
    expect(store.toasts[0]?.title).toBe('forced toast');

    // Clear and test 4-toast cap + eviction timer cleanup.
    store.clearToasts();
    expect(vi.getTimerCount()).toBe(0);

    for (let i = 1; i <= 5; i++) {
      logger.warn('backend', `warn-${i}`);
    }

    expect(store.toasts).toHaveLength(4);
    expect(store.toasts.map((t) => t.title)).not.toContain('warn-1');
    expect(store.toasts.map((t) => t.title)).toContain('warn-5');
    // Evicted toast timer must be cleared immediately -> only 4 active timers remain.
    expect(vi.getTimerCount()).toBe(4);
  });

  it('TC-FE-LST-03: updates existing toast in place and resets timer when dedupeKey matches', () => {
    const logger = createFrontendLogger();
    const store = useLogStore();
    store.attachToLogger(logger);

    logger.error('action', 'first error', { dedupeKey: 'api:req-1', durationMs: 5000 });
    expect(store.toasts).toHaveLength(1);

    vi.advanceTimersByTime(3000);
    logger.error('action', 'updated error', { dedupeKey: 'api:req-1', durationMs: 5000 });

    expect(store.toasts).toHaveLength(1);
    expect(store.toasts[0]?.title).toBe('updated error');

    // Original 5000ms mark passes (+2000ms) -> toast must still exist because timer was reset.
    vi.advanceTimersByTime(2500);
    expect(store.toasts).toHaveLength(1);

    // New 5000ms mark passes (+2500ms) -> toast expires.
    vi.advanceTimersByTime(2600);
    expect(store.toasts).toHaveLength(0);
  });

  it('TC-FE-LST-04: cleans up timers on expiry, durationMs=0, dismissToast, clearToasts, and detach', () => {
    const logger = createFrontendLogger();
    const store = useLogStore();
    const detach = store.attachToLogger(logger);

    // Auto expiry vs manual (durationMs: 0).
    logger.info('action', 'auto-4s', { toast: true, durationMs: 4000 });
    logger.error('action', 'sticky', { toast: true, durationMs: 0 });
    expect(store.toasts).toHaveLength(2);
    expect(vi.getTimerCount()).toBe(1);

    vi.advanceTimersByTime(4000);
    expect(store.toasts).toHaveLength(1);
    expect(store.toasts[0]?.title).toBe('sticky');
    expect(vi.getTimerCount()).toBe(0);

    // dismissToast clears timer.
    logger.warn('sse', 'dismiss-me', { durationMs: 6000 });
    expect(vi.getTimerCount()).toBe(1);
    const toDismiss = store.toasts.find((t) => t.title === 'dismiss-me');
    expect(toDismiss).toBeDefined();
    store.dismissToast(toDismiss!.id);
    expect(vi.getTimerCount()).toBe(0);

    // clearToasts clears all timers.
    logger.warn('sse', 'clear-1', { durationMs: 6000 });
    logger.error('api', 'clear-2', { durationMs: 8000 });
    expect(vi.getTimerCount()).toBe(2);
    store.clearToasts();
    expect(store.toasts).toHaveLength(0);
    expect(vi.getTimerCount()).toBe(0);

    // detach() clears all active toast timers (Review Medium-1).
    logger.warn('backend', 'before-detach', { durationMs: 6000 });
    expect(vi.getTimerCount()).toBe(1);
    detach();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('TC-FE-LST-05: attachToLogger() is idempotent and prevents duplicate log ingestion', () => {
    const logger = createFrontendLogger();
    const store = useLogStore();

    store.attachToLogger(logger);
    store.attachToLogger(logger);

    logger.info('system', 'single-event');
    expect(store.logs).toHaveLength(1);
  });

  it('TC-FE-LST-06: filters by level/category, clears logs, and tracks unreadAlertCount closed vs open', () => {
    const logger = createFrontendLogger();
    const store = useLogStore();
    store.attachToLogger(logger);

    // Drawer closed: info does not increment unreadAlertCount; warning & error do.
    logger.info('system', 'info-1');
    logger.warn('backend', 'warn-1');
    logger.error('api', 'err-1');
    expect(store.unreadAlertCount).toBe(2);

    // Combined level + category filtering.
    store.setLevelFilter('error');
    store.setCategoryFilter('api');
    expect(store.filteredLogs).toHaveLength(1);
    expect(store.filteredLogs[0]?.title).toBe('err-1');

    // Opening drawer resets unreadAlertCount to 0.
    store.openDrawer();
    expect(store.drawerOpen).toBe(true);
    expect(store.unreadAlertCount).toBe(0);

    // While drawer is open, new warning/error must keep unreadAlertCount at 0.
    logger.warn('backend', 'warn-while-open');
    logger.error('api', 'err-while-open');
    expect(store.unreadAlertCount).toBe(0);

    // clearLogs empties logs and filteredLogs.
    store.clearLogs();
    expect(store.logs).toHaveLength(0);
    expect(store.filteredLogs).toHaveLength(0);
  });
});
