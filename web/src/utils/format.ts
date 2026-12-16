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

function parseTimestampMs(raw: string | undefined): number | null {
  const trimmed = raw?.trim() ?? '';
  if (trimmed === '') {
    return null;
  }
  const parsed = Date.parse(trimmed);
  return Number.isNaN(parsed) ? null : parsed;
}

export function buildSidebarSessionLabels(sessions: readonly SessionView[]): Map<string, string> {
  const byMode = new Map<string, SessionView[]>();
  for (const sess of sessions) {
    const modeKey = sess.mode.trim().toUpperCase() || 'UNKNOWN';
    const list = byMode.get(modeKey);
    if (list) {
      list.push(sess);
    } else {
      byMode.set(modeKey, [sess]);
    }
  }

  const labels = new Map<string, string>();
  for (const [modeKey, group] of byMode.entries()) {
    if (group.length === 1) {
      const only = group[0];
      if (only) {
        labels.set(only.id, modeKey);
      }
      continue;
    }
    const sorted = [...group].sort((a, b) => {
      const aMs = parseTimestampMs(a.created_at);
      const bMs = parseTimestampMs(b.created_at);
      if (aMs !== null && bMs !== null && aMs !== bMs) {
        return aMs - bMs;
      }
      if (aMs !== null && bMs === null) {
        return -1;
      }
      if (aMs === null && bMs !== null) {
        return 1;
      }
      return a.id.localeCompare(b.id);
    });
    sorted.forEach((sess, idx) => {
      labels.set(sess.id, `${modeKey} #${idx + 1}`);
    });
  }
  return labels;
}

export function formatSessionTooltip(sess: SessionView): string {
  const mode = sess.mode.trim().toUpperCase() || 'UNKNOWN';
  const sid = sess.id.trim();
  const base = sid !== '' ? `${mode} · ${sid}` : mode;
  return sess.pid > 0 ? `${base} (PID ${sess.pid})` : base;
}
