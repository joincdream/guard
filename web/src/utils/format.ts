import type { MessageStatus, NodeRef } from '../contract/schema';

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
