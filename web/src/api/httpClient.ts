import type { ApiErrorShape } from '../contract/api';
import type { FrontendLogger } from '../contract/logging';
import { ERROR_CODES, type ErrorCode, type ErrorResponse } from '../contract/schema';
import { mapErrorToLog } from '../logging/errorMapper';

const KNOWN_ERROR_CODES: ReadonlySet<ErrorCode> = new Set<ErrorCode>(ERROR_CODES);

export interface ApiErrorOptions {
  requestId?: string;
  details?: Record<string, unknown>;
}

export class ApiError extends Error implements ApiErrorShape {
  readonly status: number;
  readonly code: ErrorCode;
  readonly requestId?: string;
  readonly details?: Record<string, unknown>;

  constructor(
    status: number,
    code: ErrorCode,
    message: string,
    options?: ApiErrorOptions,
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.requestId = options?.requestId;
    this.details = options?.details;
  }
}

export function isApiError(err: unknown): err is ApiErrorShape {
  if (typeof err !== 'object' || err === null) {
    return false;
  }
  const candidate = err as Record<string, unknown>;
  return (
    typeof candidate['status'] === 'number' &&
    typeof candidate['code'] === 'string' &&
    KNOWN_ERROR_CODES.has(candidate['code'] as ErrorCode) &&
    typeof candidate['message'] === 'string'
  );
}

export interface HttpClientOptions {
  baseUrl?: string;
  fetchImpl?: typeof fetch;
  logger?: FrontendLogger;
  getVaultId?: () => string | null;
}

export interface HttpClient {
  get<T>(path: string): Promise<T>;
  post<T>(path: string, body?: unknown): Promise<T>;
  put<T>(path: string, body?: unknown): Promise<T>;
  patch<T>(path: string, body?: unknown): Promise<T>;
  del<T>(path: string): Promise<T>;
}

export function createHttpClient(options: HttpClientOptions = {}): HttpClient {
  const baseUrl = (options.baseUrl ?? '').replace(/\/+$/, '');
  const fetchFn = options.fetchImpl ?? globalThis.fetch.bind(globalThis);
  const logger = options.logger;
  const getVaultId = options.getVaultId;

  function logApiFailure(
    method: string,
    path: string,
    err: ApiError,
  ): void {
    if (!logger) {
      return;
    }
    const mapped = mapErrorToLog(err, `${method} ${path} 요청 실패`);
    logger.log({
      level: 'error',
      category: 'api',
      title: mapped.title,
      detail: mapped.detail,
      code: mapped.code,
      requestId: err.requestId,
      meta: {
        ...mapped.meta,
        method,
        path,
      },
      toast: false,
    });
  }

  async function request<T>(
    method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE',
    path: string,
    body?: unknown,
  ): Promise<T> {
    const resolvedPath = appendVaultQuery(path, getVaultId?.());
    const url = `${baseUrl}${resolvedPath}`;
    const headers: Record<string, string> = {
      Accept: 'application/json',
    };
    const init: RequestInit = { method, headers };

    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(body);
    }

    let response: Response;
    try {
      response = await fetchFn(url, init);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'network request failed';
      const apiErr = new ApiError(0, 'INTERNAL_ERROR', msg);
      logApiFailure(method, path, apiErr);
      throw apiErr;
    }

    const headerRequestId = readHeaderRequestId(response);
    const rawText = await response.text();
    const parsed = parseJSONSafely(rawText);

    if (!response.ok) {
      if (isErrorResponse(parsed)) {
        const reqId = normalizeOptionalString(parsed.error.request_id) ?? headerRequestId;
        const apiErr = new ApiError(response.status, parsed.error.code, parsed.error.message, {
          requestId: reqId,
          details: isPlainRecord(parsed.error.details) ? parsed.error.details : undefined,
        });
        logApiFailure(method, path, apiErr);
        throw apiErr;
      }
      const fallbackMessage =
        rawText.trim() !== '' ? rawText.trim() : response.statusText || `HTTP ${response.status}`;
      const apiErr = new ApiError(response.status, fallbackErrorCode(response.status), fallbackMessage, {
        requestId: headerRequestId,
      });
      logApiFailure(method, path, apiErr);
      throw apiErr;
    }

    if (parsed === undefined) {
      const apiErr = new ApiError(response.status, 'INTERNAL_ERROR', 'invalid JSON response', {
        requestId: headerRequestId,
      });
      logApiFailure(method, path, apiErr);
      throw apiErr;
    }

    return parsed as T;
  }

  return {
    get<T>(path: string): Promise<T> {
      return request<T>('GET', path);
    },
    post<T>(path: string, body?: unknown): Promise<T> {
      return request<T>('POST', path, body);
    },
    put<T>(path: string, body?: unknown): Promise<T> {
      return request<T>('PUT', path, body);
    },
    patch<T>(path: string, body?: unknown): Promise<T> {
      return request<T>('PATCH', path, body);
    },
    del<T>(path: string): Promise<T> {
      return request<T>('DELETE', path);
    },
  };
}

function appendVaultQuery(path: string, vaultId: string | null | undefined): string {
  const trimmed = vaultId?.trim();
  if (!trimmed || !path.startsWith('/api/')) {
    return path;
  }
  const qIndex = path.indexOf('?');
  const pathname = qIndex >= 0 ? path.slice(0, qIndex) : path;
  if (
    pathname === '/api/vaults' ||
    pathname.startsWith('/api/vaults/') ||
    pathname === '/api/approve-presets' ||
    pathname.startsWith('/api/approve-presets/')
  ) {
    return path;
  }
  if (qIndex >= 0) {
    const params = new URLSearchParams(path.slice(qIndex + 1));
    if (params.has('vault')) {
      return path;
    }
    return `${path}&vault=${encodeURIComponent(trimmed)}`;
  }
  return `${path}?vault=${encodeURIComponent(trimmed)}`;
}

function readHeaderRequestId(response: Response): string | undefined {
  if (!response.headers || typeof response.headers.get !== 'function') {
    return undefined;
  }
  return normalizeOptionalString(response.headers.get('X-Request-Id'));
}

function normalizeOptionalString(value: unknown): string | undefined {
  if (typeof value !== 'string') {
    return undefined;
  }
  const trimmed = value.trim();
  return trimmed !== '' ? trimmed : undefined;
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function parseJSONSafely(raw: string): unknown {
  if (raw.trim() === '') {
    return undefined;
  }
  try {
    return JSON.parse(raw) as unknown;
  } catch {
    return undefined;
  }
}

function isErrorResponse(value: unknown): value is ErrorResponse {
  if (typeof value !== 'object' || value === null) {
    return false;
  }
  const errorObj = (value as Record<string, unknown>)['error'];
  if (typeof errorObj !== 'object' || errorObj === null) {
    return false;
  }
  const detail = errorObj as Record<string, unknown>;
  return (
    typeof detail['code'] === 'string' &&
    KNOWN_ERROR_CODES.has(detail['code'] as ErrorCode) &&
    typeof detail['message'] === 'string'
  );
}

function fallbackErrorCode(status: number): ErrorCode {
  switch (status) {
    case 400:
      return 'INVALID_INPUT';
    case 403:
      return 'FORBIDDEN_ORIGIN';
    case 404:
      return 'NOT_FOUND';
    case 409:
      return 'INVALID_TRANSITION';
    case 413:
      return 'FILE_TOO_LARGE';
    default:
      return 'INTERNAL_ERROR';
  }
}
