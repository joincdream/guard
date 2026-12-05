import type { ApiErrorShape } from '../contract/api';
import type { ErrorCode, ErrorResponse } from '../contract/schema';

const KNOWN_ERROR_CODES: ReadonlySet<ErrorCode> = new Set<ErrorCode>([
  'INVALID_INPUT',
  'FORBIDDEN_ORIGIN',
  'PATH_OUTSIDE_WORKSPACE',
  'NOT_FOUND',
  'INVALID_TRANSITION',
  'FILE_TOO_LARGE',
  'INTERNAL_ERROR',
]);

export class ApiError extends Error implements ApiErrorShape {
  readonly status: number;
  readonly code: ErrorCode;

  constructor(status: number, code: ErrorCode, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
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
}

export interface HttpClient {
  get<T>(path: string): Promise<T>;
  post<T>(path: string, body?: unknown): Promise<T>;
  del<T>(path: string): Promise<T>;
}

export function createHttpClient(options: HttpClientOptions = {}): HttpClient {
  const baseUrl = (options.baseUrl ?? '').replace(/\/+$/, '');
  const fetchFn = options.fetchImpl ?? globalThis.fetch.bind(globalThis);

  async function request<T>(
    method: 'GET' | 'POST' | 'DELETE',
    path: string,
    body?: unknown,
  ): Promise<T> {
    const url = `${baseUrl}${path}`;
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
      throw new ApiError(0, 'INTERNAL_ERROR', msg);
    }

    const rawText = await response.text();
    const parsed = parseJSONSafely(rawText);

    if (!response.ok) {
      if (isErrorResponse(parsed)) {
        throw new ApiError(response.status, parsed.error.code, parsed.error.message);
      }
      const fallbackMessage =
        rawText.trim() !== '' ? rawText.trim() : response.statusText || `HTTP ${response.status}`;
      throw new ApiError(response.status, fallbackErrorCode(response.status), fallbackMessage);
    }

    if (parsed === undefined) {
      throw new ApiError(response.status, 'INTERNAL_ERROR', 'invalid JSON response');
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
    del<T>(path: string): Promise<T> {
      return request<T>('DELETE', path);
    },
  };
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
