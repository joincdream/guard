import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SSEConnectionState } from '../contract/api';
import type {
  ApprovalRequiredEventData,
  HandoffsUpdatedEventData,
  SessionsUpdatedEventData,
  SnapshotEventData,
  SystemLogEventData,
} from '../contract/schema';
import { createEventStreamClient } from './sseClient';

type Listener = (ev: MessageEvent<string>) => void;

class FakeEventSource {
  readonly url: string;
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  closed = false;
  private listeners = new Map<string, Set<Listener>>();

  constructor(url: string) {
    this.url = url;
  }

  addEventListener(type: string, listener: EventListenerOrEventListenerObject): void {
    const fn = typeof listener === 'function' ? (listener as Listener) : (ev: MessageEvent<string>) => listener.handleEvent(ev);
    const set = this.listeners.get(type) ?? new Set<Listener>();
    set.add(fn);
    this.listeners.set(type, set);
  }

  removeEventListener(type: string, listener: EventListenerOrEventListenerObject): void {
    if (typeof listener === 'function') {
      this.listeners.get(type)?.delete(listener as Listener);
    }
  }

  close(): void {
    this.closed = true;
  }

  emitOpen(): void {
    this.onopen?.(new Event('open'));
    const set = this.listeners.get('open');
    set?.forEach((fn) => fn(new MessageEvent('open')));
  }

  emitError(): void {
    this.onerror?.(new Event('error'));
    const set = this.listeners.get('error');
    set?.forEach((fn) => fn(new MessageEvent('error')));
  }

  emitEvent(type: string, data: string): void {
    const ev = new MessageEvent<string>(type, { data });
    this.listeners.get(type)?.forEach((fn) => fn(ev));
  }
}

describe('createEventStreamClient (SSE Transport)', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('TC-FE-SSE-01: parses all 4 SSE event types and reports connection states', () => {
    const sources: FakeEventSource[] = [];
    const client = createEventStreamClient({
      url: '/api/events',
      eventSourceFactory: (url) => {
        const es = new FakeEventSource(url);
        sources.push(es);
        return es as unknown as EventSource;
      },
    });

    const states: SSEConnectionState[] = [];
    const onSnapshot = vi.fn<(d: SnapshotEventData) => void>();
    const onHandoffsUpdated = vi.fn<(d: HandoffsUpdatedEventData) => void>();
    const onApprovalRequired = vi.fn<(d: ApprovalRequiredEventData) => void>();
    const onSessionsUpdated = vi.fn<(d: SessionsUpdatedEventData) => void>();

    const disconnect = client.connect({
      onStateChange: (s) => states.push(s),
      onSnapshot,
      onHandoffsUpdated,
      onApprovalRequired,
      onSessionsUpdated,
    });

    expect(sources).toHaveLength(1);
    expect(sources[0]?.url).toBe('/api/events');
    expect(states[0]).toBe('connecting');

    sources[0]?.emitOpen();
    expect(states).toContain('connected');

    const snap: SnapshotEventData = { pending_approval_count: 2, active_sessions: 3, timestamp: '2026-12-02T10:00:00Z' };
    const handoffs: HandoffsUpdatedEventData = { pending_approval_count: 1, updated_root_ids: ['r-1'], timestamp: '2026-12-02T10:01:00Z' };
    const approval: ApprovalRequiredEventData = {
      message_id: 'm-1',
      root_id: 'r-1',
      from: 'dev',
      to: 'test',
      type: 'verify',
      summary: 'verify stage 4',
      timestamp: '2026-12-02T10:02:00Z',
    };
    const sessions: SessionsUpdatedEventData = { active_sessions: 3, blocked_session_ids: ['dev-1'], timestamp: '2026-12-02T10:03:00Z' };

    sources[0]?.emitEvent('snapshot', JSON.stringify(snap));
    sources[0]?.emitEvent('handoffs_updated', JSON.stringify(handoffs));
    sources[0]?.emitEvent('approval_required', JSON.stringify(approval));
    sources[0]?.emitEvent('sessions_updated', JSON.stringify(sessions));

    expect(onSnapshot).toHaveBeenCalledWith(snap);
    expect(onHandoffsUpdated).toHaveBeenCalledWith(handoffs);
    expect(onApprovalRequired).toHaveBeenCalledWith(approval);
    expect(onSessionsUpdated).toHaveBeenCalledWith(sessions);

    disconnect();
  });

  it('TC-FE-SSE-02: ignores malformed JSON payloads without throwing', () => {
    const sources: FakeEventSource[] = [];
    const client = createEventStreamClient({
      eventSourceFactory: (url) => {
        const es = new FakeEventSource(url);
        sources.push(es);
        return es as unknown as EventSource;
      },
    });
    const onHandoffsUpdated = vi.fn();
    const disconnect = client.connect({ onHandoffsUpdated });

    expect(() => sources[0]?.emitEvent('handoffs_updated', '{broken-json')).not.toThrow();
    expect(onHandoffsUpdated).not.toHaveBeenCalled();

    const valid: HandoffsUpdatedEventData = { pending_approval_count: 0, updated_root_ids: ['r-2'], timestamp: '2026-12-02T10:00:00Z' };
    sources[0]?.emitEvent('handoffs_updated', JSON.stringify(valid));
    expect(onHandoffsUpdated).toHaveBeenCalledWith(valid);

    disconnect();
  });

  it('TC-FE-SSE-03 & 04: reconnects with exponential backoff and resets backoff on open', () => {
    const sources: FakeEventSource[] = [];
    const states: SSEConnectionState[] = [];
    const client = createEventStreamClient({
      backoffMs: [1000, 2000, 4000],
      eventSourceFactory: (url) => {
        const es = new FakeEventSource(url);
        sources.push(es);
        return es as unknown as EventSource;
      },
    });

    const disconnect = client.connect({ onStateChange: (s) => states.push(s) });
    expect(sources).toHaveLength(1);

    // 1st error -> wait 1000ms
    sources[0]?.emitError();
    expect(sources[0]?.closed).toBe(true);
    expect(states[states.length - 1]).toBe('reconnecting');
    vi.advanceTimersByTime(999);
    expect(sources).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(sources).toHaveLength(2);

    // 2nd error -> wait 2000ms
    sources[1]?.emitError();
    vi.advanceTimersByTime(1999);
    expect(sources).toHaveLength(2);
    vi.advanceTimersByTime(1);
    expect(sources).toHaveLength(3);

    // Successful open resets backoff back to 1000ms
    sources[2]?.emitOpen();
    sources[2]?.emitError();
    vi.advanceTimersByTime(1000);
    expect(sources).toHaveLength(4);

    disconnect();
  });

  it('TC-FE-SSE-05: disconnect closes active EventSource and cancels pending reconnect timer', () => {
    const sources: FakeEventSource[] = [];
    const states: SSEConnectionState[] = [];
    const client = createEventStreamClient({
      backoffMs: [1000, 2000],
      eventSourceFactory: (url) => {
        const es = new FakeEventSource(url);
        sources.push(es);
        return es as unknown as EventSource;
      },
    });

    const disconnect = client.connect({ onStateChange: (s) => states.push(s) });
    sources[0]?.emitError();
    expect(states[states.length - 1]).toBe('reconnecting');

    disconnect();
    expect(sources[0]?.closed).toBe(true);
    expect(states[states.length - 1]).toBe('disconnected');

    vi.advanceTimersByTime(10_000);
    expect(sources).toHaveLength(1);
  });

  it('TC-FE-SSE-06: ignores empty or malformed system_log frames and delivers valid system_log', () => {
    const sources: FakeEventSource[] = [];
    const onSystemLog = vi.fn();
    const client = createEventStreamClient({
      eventSourceFactory: (url) => {
        const es = new FakeEventSource(url);
        sources.push(es);
        return es as unknown as EventSource;
      },
    });

    const disconnect = client.connect({ onSystemLog });
    expect(() => sources[0]?.emitEvent('system_log', '')).not.toThrow();
    expect(() => sources[0]?.emitEvent('system_log', '{broken-json')).not.toThrow();
    expect(onSystemLog).not.toHaveBeenCalled();

    const validLog: SystemLogEventData = {
      level: 'warning',
      category: 'session',
      title: 'Policy warning',
      detail: 'invalid pattern',
      timestamp: '2026-12-05T14:00:00Z',
    };
    sources[0]?.emitEvent('system_log', JSON.stringify(validLog));
    expect(onSystemLog).toHaveBeenCalledTimes(1);
    expect(onSystemLog).toHaveBeenCalledWith(validLog);

    disconnect();
  });
});
