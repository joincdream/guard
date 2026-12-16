import { describe, expect, it, vi } from 'vitest';
import type { ApiErrorShape } from '../contract/api';
import type { LogEntry } from '../contract/logging';
import type {
  ApproveMessageResponse,
  DeleteResponse,
  ErrorCode,
  ErrorResponse,
  FileContentResponse,
  Message,
  OverviewResponse,
  RejectMessageResponse,
  ResetViolationsResponse,
  SessionListResponse,
  SessionPolicyResponse,
  ThreadDetailResponse,
  ThreadListResponse,
  ThreadStateResponse,
  WorkspacePoliciesResponse,
} from '../contract/schema';
import { createFrontendLogger } from '../logging/logger';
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
      closed_threads_count: 2,
      status_counts: { pending_approval: 3, sent: 4 },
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
      thread_status: 'open',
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

  it('TC-FE-API-04: v3 mutating message and thread endpoints use POST/DELETE with JSON payloads', async () => {
    const msg = makeMessage();
    const approveResp: ApproveMessageResponse = {
      message: makeMessage({ status: 'sent' }),
      scope_locked: true,
      buffered: false,
      pushed: true,
    };
    const rejectResp: RejectMessageResponse = {
      message: makeMessage({ status: 'rejected', reject_reason: 'bad scope' }),
      session_id: 'plan-1',
      pushed: true,
    };
    const closedState: ThreadStateResponse = {
      root_id: 'hnd-001',
      status: 'closed',
      closed_by: 'human',
      closed_at: '2026-12-05T00:00:00Z',
      updated_at: '2026-12-05T00:00:00Z',
    };
    const openState: ThreadStateResponse = {
      root_id: 'hnd-001',
      status: 'open',
      updated_at: '2026-12-05T00:01:00Z',
    };
    const delThreadResp: DeleteResponse = { deleted_id: 'hnd-001', root_id: 'hnd-001' };
    const delMsgResp: DeleteResponse = { deleted_id: 'msg-1', root_id: 'hnd-001' };

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(msg, 201))
      .mockResolvedValueOnce(jsonResponse(approveResp, 200))
      .mockResolvedValueOnce(jsonResponse(rejectResp, 200))
      .mockResolvedValueOnce(jsonResponse(closedState, 200))
      .mockResolvedValueOnce(jsonResponse(openState, 200))
      .mockResolvedValueOnce(jsonResponse(delThreadResp, 200))
      .mockResolvedValueOnce(jsonResponse(delMsgResp, 200));

    const api = createGuardApi({ fetchImpl: fetchMock });

    await expect(
      api.sendMessage({ type: 'task', from: { mode: 'plan' }, to: { mode: 'dev' }, summary: 'do work' }),
    ).resolves.toEqual(msg);
    await expect(api.approveMessage('hnd-001')).resolves.toEqual(approveResp);
    await expect(api.rejectMessage('hnd-001', { reason: 'bad scope' })).resolves.toEqual(rejectResp);
    await expect(api.closeThread('hnd-001')).resolves.toEqual(closedState);
    await expect(api.reopenThread('hnd-001')).resolves.toEqual(openState);
    await expect(api.deleteThread('hnd-001')).resolves.toEqual(delThreadResp);
    await expect(api.deleteMessage('msg-1')).resolves.toEqual(delMsgResp);

    const expected: Array<{ path: string; method: string }> = [
      { path: '/api/messages', method: 'POST' },
      { path: '/api/messages/hnd-001/approve', method: 'POST' },
      { path: '/api/messages/hnd-001/reject', method: 'POST' },
      { path: '/api/threads/hnd-001/close', method: 'POST' },
      { path: '/api/threads/hnd-001/reopen', method: 'POST' },
      { path: '/api/threads/hnd-001', method: 'DELETE' },
      { path: '/api/messages/msg-1', method: 'DELETE' },
    ];
    expected.forEach((exp, idx) => {
      const [url, init] = fetchMock.mock.calls[idx] ?? [];
      expect(String(url)).toBe(exp.path);
      expect(init?.method).toBe(exp.method);
    });

    const rejectBody = JSON.parse(String(fetchMock.mock.calls[2]?.[1]?.body ?? '{}')) as { reason?: string };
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

  it('TC-FE-API-08: listThreads supports all 3 v3 mailbox filters and maps 404 on thread actions', async () => {
    const notFoundErr: ErrorResponse = {
      error: { code: 'NOT_FOUND', message: 'thread not found' },
    };
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse({ threads: [] }, 200))
      .mockResolvedValueOnce(jsonResponse({ threads: [] }, 200))
      .mockResolvedValueOnce(jsonResponse({ threads: [] }, 200))
      .mockResolvedValueOnce(jsonResponse(notFoundErr, 404));

    const api = createGuardApi({ fetchImpl: fetchMock });

    for (const box of ['open', 'pending_approval', 'closed'] as const) {
      await api.listThreads({ box });
    }
    expect(new URL(String(fetchMock.mock.calls[0]?.[0]), 'http://127.0.0.1').searchParams.get('box')).toBe('open');
    expect(new URL(String(fetchMock.mock.calls[1]?.[0]), 'http://127.0.0.1').searchParams.get('box')).toBe('pending_approval');
    expect(new URL(String(fetchMock.mock.calls[2]?.[0]), 'http://127.0.0.1').searchParams.get('box')).toBe('closed');

    await expect(api.closeThread('hnd-missing')).rejects.toMatchObject({
      status: 404,
      code: 'NOT_FOUND',
    });
  });

  it('TC-FE-API-09: logs non-JSON 502 (X-Request-Id header fallback), 200 broken JSON, and network failure with toast=false', async () => {
    const logger = createFrontendLogger();
    const entries: LogEntry[] = [];
    logger.addSink({ name: 'spy', handle: (e) => entries.push(e) });

    // 1. 502 non-JSON response with X-Request-Id header fallback
    const fetch502 = vi.fn<typeof fetch>().mockResolvedValue(
      new Response('Bad Gateway', {
        status: 502,
        headers: { 'X-Request-Id': 'req-502-header' },
      }),
    );
    const api502 = createGuardApi({ fetchImpl: fetch502, logger });
    await expect(api502.getOverview()).rejects.toMatchObject({
      status: 502,
      code: 'INTERNAL_ERROR',
      requestId: 'req-502-header',
    });
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      category: 'api',
      level: 'error',
      toast: false,
      requestId: 'req-502-header',
    });

    // 2. 200 OK with broken JSON body
    const fetchBrokenJson = vi.fn<typeof fetch>().mockResolvedValue(
      new Response('{broken-json', {
        status: 200,
        headers: { 'Content-Type': 'application/json', 'X-Request-Id': 'req-200-broken' },
      }),
    );
    const apiBroken = createGuardApi({ fetchImpl: fetchBrokenJson, logger });
    await expect(apiBroken.getOverview()).rejects.toMatchObject({
      status: 200,
      code: 'INTERNAL_ERROR',
      requestId: 'req-200-broken',
    });
    expect(entries).toHaveLength(2);
    expect(entries[1]).toMatchObject({
      category: 'api',
      level: 'error',
      toast: false,
      requestId: 'req-200-broken',
    });

    // 3. fetch reject (network disconnect) -> status 0, code INTERNAL_ERROR, logged as NETWORK_ERROR with toast=false
    const fetchNetworkErr = vi.fn<typeof fetch>().mockRejectedValue(new TypeError('Failed to fetch'));
    const apiNet = createGuardApi({ fetchImpl: fetchNetworkErr, logger });
    await expect(apiNet.getOverview()).rejects.toMatchObject({
      status: 0,
      code: 'INTERNAL_ERROR',
    });
    expect(entries).toHaveLength(3);
    expect(entries[2]).toMatchObject({
      category: 'api',
      level: 'error',
      toast: false,
      code: 'NETWORK_ERROR',
    });
  });

  it('TC-FE-API-AG6: getPolicies calls GET /api/policies and listThreads serializes bidirectional mode filter', async () => {
    const policiesResp: WorkspacePoliciesResponse = {
      workspace_root: '/ws',
      policy_source: 'guard-policy.yaml',
      rules: [
        { name: 'dev-deny-tests', mode: 'DEV', type: 'write', patterns: ['**/*_test.go'] },
      ],
    };
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(policiesResp))
      .mockResolvedValueOnce(jsonResponse({ threads: [] }));
    const api = createGuardApi({ fetchImpl: fetchMock });

    await expect(api.getPolicies()).resolves.toEqual(policiesResp);
    expect(String(fetchMock.mock.calls[0]?.[0])).toBe('/api/policies');

    await api.listThreads({ box: 'pending_approval', mode: 'plan' });
    const url = new URL(String(fetchMock.mock.calls[1]?.[0]), 'http://127.0.0.1');
    expect(url.pathname).toBe('/api/threads');
    expect(url.searchParams.get('box')).toBe('pending_approval');
    expect(url.searchParams.get('mode')).toBe('plan');
  });
});
