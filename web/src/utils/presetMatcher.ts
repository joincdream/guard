import type { ApprovePreset, Message, SessionView } from '../contract/schema';

export interface ResolvedMessageModes {
  fromMode: string;
  toMode: string;
}

function normalizeScopeMode(raw: string | undefined): string {
  const trimmed = raw?.trim().toLowerCase() ?? '';
  return trimmed !== '' ? trimmed : '*';
}

function resolveSessionMode(
  sessionId: string | undefined,
  sessions: readonly SessionView[],
): string {
  const sid = sessionId?.trim() ?? '';
  if (sid === '') {
    return '';
  }
  const matched = sessions.find((s) => s.id === sid);
  return matched?.mode?.trim().toLowerCase() ?? '';
}

export function resolveMessageModes(
  message: Message | null | undefined,
  sessions: readonly SessionView[] = [],
): ResolvedMessageModes {
  const directFrom = message?.from.mode?.trim().toLowerCase() ?? '';
  const fromMode = directFrom || resolveSessionMode(message?.from.session_id, sessions) || '*';

  const directTo = message?.to.mode?.trim().toLowerCase() ?? '';
  const toMode = directTo || resolveSessionMode(message?.to.session_id, sessions) || '*';

  return { fromMode, toMode };
}

export function presetMatchRank(
  preset: ApprovePreset,
  fromMode: string,
  toMode: string,
): number {
  const pFrom = normalizeScopeMode(preset.from_mode);
  const pTo = normalizeScopeMode(preset.to_mode);
  const from = normalizeScopeMode(fromMode);
  const to = normalizeScopeMode(toMode);

  if (from !== '*' && to !== '*' && pFrom === from && pTo === to) {
    return 0;
  }
  if (to !== '*' && pFrom === '*' && pTo === to) {
    return 1;
  }
  if (pFrom === '*' && pTo === '*') {
    return 2;
  }
  return 3;
}

export function sortPresetsForRoute(
  presets: readonly ApprovePreset[],
  fromMode: string,
  toMode: string,
): ApprovePreset[] {
  return [...presets].sort((a, b) => {
    const rankDiff = presetMatchRank(a, fromMode, toMode) - presetMatchRank(b, fromMode, toMode);
    if (rankDiff !== 0) {
      return rankDiff;
    }
    return b.updated_at.localeCompare(a.updated_at);
  });
}

export function findAutoApplyPreset(
  presets: readonly ApprovePreset[],
  fromMode: string,
  toMode: string,
): ApprovePreset | null {
  const candidates = presets.filter(
    (p) => p.auto_apply && presetMatchRank(p, fromMode, toMode) < 3,
  );
  if (candidates.length === 0) {
    return null;
  }
  return sortPresetsForRoute(candidates, fromMode, toMode)[0] ?? null;
}

export function formatPresetBadge(preset: ApprovePreset): string {
  const from = normalizeScopeMode(preset.from_mode);
  const to = normalizeScopeMode(preset.to_mode);
  if (from === '*' && to === '*') {
    return 'ALL';
  }
  return `${from === '*' ? '*' : from.toUpperCase()} → ${to === '*' ? '*' : to.toUpperCase()}`;
}

export function formatRouteLabel(fromMode: string, toMode: string): string {
  const from = normalizeScopeMode(fromMode);
  const to = normalizeScopeMode(toMode);
  return `${from === '*' ? '*' : from.toUpperCase()} → ${to === '*' ? '*' : to.toUpperCase()}`;
}

export function isConcreteRoute(fromMode: string, toMode: string): boolean {
  return normalizeScopeMode(fromMode) !== '*' && normalizeScopeMode(toMode) !== '*';
}
