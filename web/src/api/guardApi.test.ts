import { describe, expect, it, vi } from 'vitest';
import type { ApiErrorShape } from '../contract/api';
import type {
  ApproveMessageResponse,
  AskMessageResponse,
  ErrorCode,
  ErrorResponse,
  FileContentResponse,
  Message,
  OverviewResponse,
  ReplyMessageResponse,
  ResetViolationsResponse,
  ResolveMessageResponse,
  SessionListResponse,
  SessionPolicyResponse,
  ThreadDetailResponse,
  ThreadListResponse,
} from '../contract/schema';
import { createGuardApi } from './guardApi';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'hnd-001',
    root_id: 'hnd-001',
    board_path: '.guard/board/hnd-001.md',
    type: 'task',
    from: { mode: 'plan' },
    to: { mode: 'dev' },
    summary: 'sample task',
    status: 'pending_approval',
    created_at: '2026-12-02T10:00:00Z',
    updated_at: '2026-12-02T10:00:00Z',
    ...overrides,
  };
}

describe('createGuardApi (REST Transport)', () => {
  it('TC-FE-API-01: getOverview calls GET /api/overview', async () => {
    const overview: OverviewResponse = {
      workspace_root: '/ws',
      active_sessions: 2,
      blocked_sessions: 1,
      pending_approval_count: 3,
      active_threads_count: 4,
      status_counts: { pending_approval: 3 },
    };
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(jsonResponse(overview));
    const api = createGuardApi({ fetchImpl: fetchMock });

    const result = await api.getOverview();
    expect(result).toEqual(overview);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] ?? [];
    expect(String(url)).toBe('/api/overview');
    expect(init?.method ?? 'GET').toBe('GET');
  });

  it('TC-FE-API-02: listThreads serializes query filters accurately', async () => {
    const listResp: ThreadListResponse = { threads: [] };
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockImplementation(() => Promise.resolve(jsonResponse(listResp)));
    const api = createGuardApi({ fetchImpl: fetchMock });

    await api.listThreads();
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/threads');

    await api.listThreads({ box: 'pending_approval', to_mode: 'dev', session_id: 'dev-1' });
    const filteredUrl = new URL(String(fetchMock.mock.calls[1]?.[0]), 'http://127.0.0.1');
    expect(filteredUrl.pathname).toBe('/api/threads');
    expect(filteredUrl.searchParams.get('box')).toBe('pending_approval');
    expect(filteredUrl.searchParams.get('to_mode')).toBe('dev');
    expect(filteredUrl.searchParams.get('session_id')).toBe('dev-1');
  });

  it('TC-FE-API-03: getThread calls GET /api/threads/{root_id}', async () => {
    const detail: ThreadDetailResponse = {
      root_id: 'hnd-20261202-001',
      subject: 'Test Thread',
      board_path: '.guard/board/hnd-20261202-001.md',
      board_markdown: '# Board',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [makeMessage({ id: 'hnd-20261202-001', root_id: 'hnd-20261202-001' })],
    };
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(jsonResponse(detail));
    const api = createGuardApi({ fetchImpl: fetchMock });

    const got = await api.getThread('hnd-20261202-001');
    expect(got).toEqual(detail);
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/threads/hnd-20261202-001');
  });

  it('TC-FE-API-04: all 6 mutating message endpoints use POST with JSON payloads', async () => {
    const msg = makeMessage();
    const askResp: AskMessageResponse = { parent: msg, child: makeMessage({ id: 'hnd-child', parent_id: msg.id }) };
    const replyResp: ReplyMessageResponse = { resolved: makeMessage({ status: 'resolved' }) };
    const approveResp: ApproveMessageResponse = { message: makeMessage({ status: 'delivered' }), scope_locked: true, buffered: false };

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(msg, 201))
      .mockResolvedValueOnce(jsonResponse(askResp, 201))
      .mockResolvedValueOnce(jsonResponse(replyResp, 200))
      .mockResolvedValueOnce(jsonResponse(approveResp, 200))
      .mockResolvedValueOnce(jsonResponse(makeMessage({ status: 'rejected' }), 200))
      .mockResolvedValueOnce(jsonResponse(makeMessage({ status: 'cancelled' }), 200));

    const api = createGuardApi({ fetchImpl: fetchMock });

    await expect(
      api.sendMessage({ type: 'task', from: { mode: 'plan' }, to: { mode: 'dev' }, summary: 'do work' }),
    ).resolves.toEqual(msg);
    await expect(
      api.askMessage('hnd-001', { from: { mode: 'dev' }, to: { mode: 'plan' }, summary: 'question?' }),
    ).resolves.toEqual(askResp);
    await expect(
      api.replyMessage('hnd-001', { outcome: 'completed', summary: 'done' }),
    ).resolves.toEqual(replyResp);
    await expect(api.approveMessage('hnd-001')).resolves.toEqual(approveResp);
    await expect(api.rejectMessage('hnd-001', { reason: 'bad scope' })).resolves.toMatchObject({ status: 'rejected' });
    await expect(api.cancelMessage('hnd-001', { reason: 'no longer needed' })).resolves.toMatchObject({ status: 'cancelled' });

    const expectedPaths = [
      '/api/messages',
      '/api/messages/hnd-001/ask',
      '/api/messages/hnd-001/reply',
      '/api/messages/hnd-001/approve',
      '/api/messages/hnd-001/reject',
      '/api/messages/hnd-001/cancel',
    ];
    expectedPaths.forEach((path, idx) => {
      const [url, init] = fetchMock.mock.calls[idx] ?? [];
      expect(String(url)).toBe(path);
      expect(init?.method).toBe('POST');
    });

    const rejectBody = JSON.parse(String(fetchMock.mock.calls[4]?.[1]?.body ?? '{}')) as { reason?: string };
    expect(rejectBody.reason).toBe('bad scope');
  });

  it('TC-FE-API-05: session and file endpoints use expected URLs and query encoding', async () => {
    const sessionsResp: SessionListResponse = { sessions: [] };
    const policyResp: SessionPolicyResponse = {
      session_id: 'dev-1',
      mode: 'DEV',
      policy_source: 'guard-policy.yaml',
      rules: [],
    };
    const resetResp: ResetViolationsResponse = { session_id: 'dev-1', violation_count: 0 };
    const fileResp: FileContentResponse = {
      path: 'doc/a b.md',
      size_bytes: 5,
      content_type: 'text/markdown',
      content: '# hi\n',
    };

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(sessionsResp))
      .mockResolvedValueOnce(jsonResponse(policyResp))
      .mockResolvedValueOnce(jsonResponse(resetResp))
      .mockResolvedValueOnce(jsonResponse(fileResp));

    const api = createGuardApi({ fetchImpl: fetchMock });

    await expect(api.listSessions()).resolves.toEqual(sessionsResp);
    await expect(api.getSessionPolicy('dev-1')).resolves.toEqual(policyResp);
    await expect(api.resetViolations('dev-1')).resolves.toEqual(resetResp);
    await expect(api.readFile('doc/a b.md')).resolves.toEqual(fileResp);

    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/sessions');
    expect(String(fetchMock.mock.calls[1]?.[0])).toBe('/api/sessions/dev-1/policy');
    expect(String(fetchMock.mock.calls[2]?.[0])).toBe('/api/sessions/dev-1/reset');
    expect(fetchMock.mock.calls[2]?.[1]?.method).toBe('POST');

    const fileUrl = new URL(String(fetchMock.mock.calls[3]?.[0]), 'http://127.0.0.1');
    expect(fileUrl.pathname).toBe('/api/files');
    expect(fileUrl.searchParams.get('path')).toBe('doc/a b.md');
  });

  it('TC-FE-API-06: maps ErrorResponse JSON and non-JSON errors into ApiErrorShape', async () => {
    const cases: Array<{ status: number; code: ErrorCode; message: string }> = [
      { status: 400, code: 'INVALID_INPUT', message: 'reason is required' },
      { status: 403, code: 'FORBIDDEN_ORIGIN', message: 'forbidden origin' },
      { status: 404, code: 'NOT_FOUND', message: 'missing thread' },
      { status: 409, code: 'INVALID_TRANSITION', message: 'already approved' },
      { status: 413, code: 'FILE_TOO_LARGE', message: 'exceeds 1MB' },
      { status: 500, code: 'INTERNAL_ERROR', message: 'boom' },
    ];

    for (const tc of cases) {
      const errBody: ErrorResponse = { error: { code: tc.code, message: tc.message } };
      const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(jsonResponse(errBody, tc.status));
      const api = createGuardApi({ fetchImpl: fetchMock });

      const expectedError: ApiErrorShape = {
        status: tc.status,
        code: tc.code,
        message: tc.message,
      };
      await expect(api.getOverview()).rejects.toMatchObject(expectedError);
    }

    const badGatewayFetch = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response('Bad Gateway', { status: 502 }));
    const api = createGuardApi({ fetchImpl: badGatewayFetch });
    await expect(api.getOverview()).rejects.toMatchObject({
      status: 502,
      code: 'INTERNAL_ERROR',
    });
  });

  it('TC-FE-API-07: applies custom baseUrl prefix', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValue(jsonResponse({ sessions: [] }));
    const api = createGuardApi({ baseUrl: 'http://127.0.0.1:18787', fetchImpl: fetchMock });

    await api.listSessions();
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('http://127.0.0.1:18787/api/sessions');
  });

  it('TC-FE-API-08: resolveMessage sends POST /api/messages/{id}/resolve with optional payload and maps 409', async () => {
    const resolveResp: ResolveMessageResponse = {
      resolved: makeMessage({
        status: 'resolved',
        resolution: { outcome: 'completed', summary: '', resolved_at: '2026-12-04T00:00:00Z' },
      }),
    };
    const conflictErr: ErrorResponse = {
      error: { code: 'INVALID_TRANSITION', message: 'cannot resolve waiting_response' },
    };
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(resolveResp, 200))
      .mockResolvedValueOnce(jsonResponse(resolveResp, 200))
      .mockResolvedValueOnce(jsonResponse(conflictErr, 409));

    const api = createGuardApi({ fetchImpl: fetchMock });

    await expect(api.resolveMessage('hnd-001')).resolves.toEqual(resolveResp);
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/messages/hnd-001/resolve');
    expect(fetchMock.mock.calls[0]?.[1]?.method).toBe('POST');

    await expect(
      api.resolveMessage('hnd-001', { outcome: 'completed', summary: '수동 완료' }),
    ).resolves.toEqual(resolveResp);
    const secondBody = JSON.parse(String(fetchMock.mock.calls[1]?.[1]?.body ?? '{}')) as {
      outcome?: string;
      summary?: string;
    };
    expect(secondBody).toEqual({ outcome: 'completed', summary: '수동 완료' });

    await expect(api.resolveMessage('hnd-001')).rejects.toMatchObject({
      status: 409,
      code: 'INVALID_TRANSITION',
    });
  });
});
