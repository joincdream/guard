import type { MessageStatus, NodeRef, SessionView } from '../contract/schema';

export function formatNodeLabel(node?: NodeRef): string {
  const mode = node?.mode?.trim() ?? '';
  if (mode !== '') {
    return mode.toUpperCase();
  }
  const sid = node?.session_id?.trim() ?? '';
  if (sid !== '') {
    return sid.slice(0, 8);
  }
  return 'UNKNOWN';
}

export function formatNodeTooltip(node?: NodeRef): string | undefined {
  const mode = node?.mode?.trim() ?? '';
  const sid = node?.session_id?.trim() ?? '';
  if (mode !== '' && sid !== '') {
    return `${mode.toUpperCase()} (${sid})`;
  }
  if (sid !== '') {
    return sid;
  }
  if (mode !== '') {
    return mode.toUpperCase();
  }
  return undefined;
}

export function normalizeMessageStatus(raw: string): MessageStatus {
  const key = raw.trim().toLowerCase();
  if (key === 'pending_approval' || key === 'pending') {
    return 'pending_approval';
  }
  if (key === 'rejected') {
    return 'rejected';
  }
  return 'sent';
}

export function isSessionWorking(sess: SessionView): boolean {
  if (sess.activity_state !== undefined) {
    return sess.activity_state === 'working';
  }
  return sess.state.toUpperCase() === 'ACTIVE';
}

export function formatElapsed(isoTimestamp: string | undefined, nowMs: number): string {
  if (!isoTimestamp) {
    return '';
  }
  const ts = Date.parse(isoTimestamp);
  if (Number.isNaN(ts)) {
    return '';
  }
  const diffSec = Math.max(0, Math.floor((nowMs - ts) / 1000));
  if (diffSec < 60) {
    return `${diffSec}s`;
  }
  if (diffSec < 3600) {
    return `${Math.floor(diffSec / 60)}m`;
  }
  return `${Math.floor(diffSec / 3600)}h`;
}
