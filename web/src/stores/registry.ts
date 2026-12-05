import type { ApiErrorShape } from '../contract/api';
import type { FrontendLogger } from '../contract/logging';
import type { StoreDependencies } from '../contract/store';

let dependencies: StoreDependencies | null = null;

export function setStoreDependencies(deps: StoreDependencies): void {
  dependencies = deps;
}

export function getStoreDependencies(): StoreDependencies {
  if (dependencies === null) {
    throw new Error('Store dependencies have not been initialized. Call setStoreDependencies() first.');
  }
  return dependencies;
}

export function getOptionalLogger(): FrontendLogger | undefined {
  return dependencies?.logger;
}

export function resetStoreDependencies(): void {
  dependencies = null;
}

export function isApiErrorShape(err: unknown): err is ApiErrorShape {
  if (typeof err !== 'object' || err === null) {
    return false;
  }
  const candidate = err as Record<string, unknown>;
  return (
    typeof candidate['status'] === 'number' &&
    typeof candidate['code'] === 'string' &&
    typeof candidate['message'] === 'string'
  );
}

export function extractErrorMessage(err: unknown, fallback: string): string {
  if (isApiErrorShape(err)) {
    return err.message;
  }
  if (err instanceof Error && err.message.trim() !== '') {
    return err.message;
  }
  return fallback;
}

export function isTransitionConflict(err: unknown): boolean {
  return isApiErrorShape(err) && (err.status === 409 || err.code === 'INVALID_TRANSITION');
}
