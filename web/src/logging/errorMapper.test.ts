import { describe, expect, it } from 'vitest';
import { ERROR_CODES, type ErrorCode } from '../contract/schema';
import { ApiError } from '../api/httpClient';
import { mapErrorToLog } from './errorMapper';

describe('errorMapper (TC-FE-MAP-01 ~ 03)', () => {
  it('TC-FE-MAP-01: maps all 7 canonical ErrorCode values with title, level, code, requestId, and details', () => {
    for (const code of ERROR_CODES) {
      const err = new ApiError(400, code as ErrorCode, `backend message for ${code}`, {
        requestId: `req-${code.toLowerCase()}`,
        details: { field: 'sample' },
      });
      const mapped = mapErrorToLog(err);
      expect(mapped.code).toBe(code);
      expect(mapped.title.trim().length).toBeGreaterThan(0);
      expect(['warning', 'error']).toContain(mapped.level);
      expect(mapped.requestId).toBe(`req-${code.toLowerCase()}`);
    }
  });

  it('TC-FE-MAP-02: maps ApiError(status=0, code=INTERNAL_ERROR) to NETWORK_ERROR', () => {
    const err = new ApiError(0, 'INTERNAL_ERROR', 'Failed to fetch');
    const mapped = mapErrorToLog(err);
    expect(mapped.code).toBe('NETWORK_ERROR');
    expect(mapped.level).toBe('error');
    expect(mapped.title.trim().length).toBeGreaterThan(0);
  });

  it('TC-FE-MAP-03: maps generic Error, string, and unknown values to UNKNOWN_ERROR', () => {
    const fromErr = mapErrorToLog(new Error('unexpected crash'));
    expect(fromErr.code).toBe('UNKNOWN_ERROR');
    expect(fromErr.level).toBe('error');
    expect(fromErr.detail ?? fromErr.title).toContain('unexpected crash');

    const fromStr = mapErrorToLog('plain failure');
    expect(fromStr.code).toBe('UNKNOWN_ERROR');
    expect(fromStr.level).toBe('error');

    const fromNull = mapErrorToLog(null);
    expect(fromNull.code).toBe('UNKNOWN_ERROR');
    expect(fromNull.level).toBe('error');
  });
});
