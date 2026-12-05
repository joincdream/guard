import type { ApiErrorShape } from '../contract/api';
import type { LogErrorCode, LogLevel } from '../contract/logging';
import { ERROR_CODES, type ErrorCode } from '../contract/schema';

export interface ErrorPolicySpec {
  readonly defaultTitle: string;
  readonly level: LogLevel;
  readonly toast: boolean;
}

export interface MappedErrorLog {
  readonly code: LogErrorCode;
  readonly level: LogLevel;
  readonly title: string;
  readonly detail: string;
  readonly toast: boolean;
  readonly requestId?: string;
  readonly meta?: Record<string, unknown>;
}

const KNOWN_ERROR_CODE_SET: ReadonlySet<string> = new Set<string>(ERROR_CODES);

export const ERROR_CODE_POLICY_MAP: Readonly<Record<LogErrorCode, ErrorPolicySpec>> = {
  INVALID_INPUT: {
    defaultTitle: '입력값이 올바르지 않습니다',
    level: 'warning',
    toast: true,
  },
  FORBIDDEN_ORIGIN: {
    defaultTitle: '허용되지 않은 요청 출처입니다',
    level: 'error',
    toast: true,
  },
  PATH_OUTSIDE_WORKSPACE: {
    defaultTitle: '워크스페이스 외부 경로 접근이 차단되었습니다',
    level: 'warning',
    toast: true,
  },
  NOT_FOUND: {
    defaultTitle: '요청한 대상을 찾을 수 없습니다',
    level: 'warning',
    toast: true,
  },
  INVALID_TRANSITION: {
    defaultTitle: '이미 처리되었거나 상태가 변경되었습니다',
    level: 'warning',
    toast: true,
  },
  FILE_TOO_LARGE: {
    defaultTitle: '파일 크기가 허용 한도를 초과했습니다',
    level: 'warning',
    toast: true,
  },
  INTERNAL_ERROR: {
    defaultTitle: '서버 내부 오류가 발생했습니다',
    level: 'error',
    toast: true,
  },
  NETWORK_ERROR: {
    defaultTitle: '서버에 연결할 수 없습니다',
    level: 'error',
    toast: true,
  },
  UNKNOWN_ERROR: {
    defaultTitle: '알 수 없는 오류가 발생했습니다',
    level: 'error',
    toast: true,
  },
};

function isApiErrorLike(err: unknown): err is ApiErrorShape {
  if (typeof err !== 'object' || err === null) {
    return false;
  }
  const candidate = err as Record<string, unknown>;
  return (
    typeof candidate['status'] === 'number' &&
    typeof candidate['code'] === 'string' &&
    KNOWN_ERROR_CODE_SET.has(candidate['code']) &&
    typeof candidate['message'] === 'string'
  );
}

export function resolveLogErrorCode(err: unknown): LogErrorCode {
  if (isApiErrorLike(err)) {
    if (err.status === 0) {
      return 'NETWORK_ERROR';
    }
    return err.code as ErrorCode;
  }
  return 'UNKNOWN_ERROR';
}

export function mapErrorToLog(err: unknown, contextTitle?: string): MappedErrorLog {
  const code = resolveLogErrorCode(err);
  const spec = ERROR_CODE_POLICY_MAP[code];
  const title = contextTitle && contextTitle.trim() !== '' ? contextTitle : spec.defaultTitle;

  if (isApiErrorLike(err)) {
    const meta: Record<string, unknown> = { status: err.status };
    if (err.details && Object.keys(err.details).length > 0) {
      meta['details'] = err.details;
    }
    return {
      code,
      level: spec.level,
      title,
      detail: err.message.trim() !== '' ? err.message : spec.defaultTitle,
      toast: spec.toast,
      requestId: err.requestId,
      meta,
    };
  }

  const fallbackDetail =
    err instanceof Error && err.message.trim() !== '' ? err.message : spec.defaultTitle;

  return {
    code,
    level: spec.level,
    title,
    detail: fallbackDetail,
    toast: spec.toast,
  };
}
