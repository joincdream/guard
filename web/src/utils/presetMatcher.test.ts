import { describe, expect, it } from 'vitest';
import type { ApprovePreset, Message, SessionView } from '../contract/schema';
import {
  findAutoApplyPreset,
  formatPresetBadge,
  formatRouteLabel,
  isConcreteRoute,
  presetMatchRank,
  resolveMessageModes,
  sortPresetsForRoute,
} from './presetMatcher';

function makePreset(overrides: Partial<ApprovePreset> = {}): ApprovePreset {
  return {
    id: 'p-1',
    from_mode: 'plan',
    to_mode: 'dev',
    comment: '기본 지시어',
    auto_apply: true,
    updated_at: '2026-12-16T01:00:00Z',
    ...overrides,
  };
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'm-1',
    root_id: 'r-1',
    board_path: '.guard/board/r-1.md',
    type: 'task',
    from: { mode: 'PLAN', session_id: 'plan-1' },
    to: { mode: '', session_id: 'dev-1' },
    summary: 'route test',
    status: 'pending_approval',
    created_at: '2026-12-16T01:00:00Z',
    updated_at: '2026-12-16T01:00:00Z',
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-1',
    mode: 'DEV',
    state: 'ACTIVE',
    pid: 100,
    workspace: '/ws',
    violation_count: 0,
    created_at: '2026-12-16T00:00:00Z',
    updated_at: '2026-12-16T01:00:00Z',
    events: [],
    ...overrides,
  };
}

describe('presetMatcher (AG-14)', () => {
  it('resolveMessageModes normalizes explicit modes and falls back to matching session mode', () => {
    const msg = makeMessage({
      from: { mode: ' PLAN ', session_id: 'plan-1' },
      to: { mode: '', session_id: 'dev-1' },
    });
    expect(resolveMessageModes(msg, [makeSession({ id: 'dev-1', mode: 'DEV' })])).toEqual({
      fromMode: 'plan',
      toMode: 'dev',
    });

    const unknownTarget = makeMessage({ from: { mode: '' }, to: { mode: '', session_id: 'missing' } });
    expect(resolveMessageModes(unknownTarget, [])).toEqual({
      fromMode: '*',
      toMode: '*',
    });
  });

  it('presetMatchRank ranks exact (0) < *->to (1) < *->* (2) < unmatched (3)', () => {
    expect(presetMatchRank(makePreset({ from_mode: 'plan', to_mode: 'dev' }), 'plan', 'dev')).toBe(0);
    expect(presetMatchRank(makePreset({ from_mode: '*', to_mode: 'dev' }), 'plan', 'dev')).toBe(1);
    expect(presetMatchRank(makePreset({ from_mode: '*', to_mode: '*' }), 'plan', 'dev')).toBe(2);
    expect(presetMatchRank(makePreset({ from_mode: 'dev', to_mode: 'test' }), 'plan', 'dev')).toBe(3);
  });

  it('findAutoApplyPreset prioritizes exact > *->to > *->* and excludes auto_apply: false', () => {
    const pExactOff = makePreset({
      id: 'exact-off',
      from_mode: 'plan',
      to_mode: 'dev',
      auto_apply: false,
      updated_at: '2026-12-16T05:00:00Z',
    });
    const pToDev = makePreset({
      id: 'to-dev-on',
      from_mode: '*',
      to_mode: 'dev',
      auto_apply: true,
      updated_at: '2026-12-16T02:00:00Z',
    });
    const pGlobal = makePreset({
      id: 'global-on',
      from_mode: '*',
      to_mode: '*',
      auto_apply: true,
      updated_at: '2026-12-16T06:00:00Z',
    });

    // exact is auto_apply=false -> falls back to *->dev over *->*
    expect(findAutoApplyPreset([pGlobal, pExactOff, pToDev], 'plan', 'dev')?.id).toBe('to-dev-on');

    // exact with auto_apply=true wins over *->dev and *->*
    const pExactOn = makePreset({
      id: 'exact-on',
      from_mode: 'plan',
      to_mode: 'dev',
      auto_apply: true,
      updated_at: '2026-12-16T01:00:00Z',
    });
    expect(findAutoApplyPreset([pGlobal, pToDev, pExactOn], 'plan', 'dev')?.id).toBe('exact-on');

    // all auto_apply=false -> returns null
    expect(findAutoApplyPreset([pExactOff], 'plan', 'dev')).toBeNull();
  });

  it('sortPresetsForRoute orders presets by rank ascending then updated_at desc', () => {
    const presets: ApprovePreset[] = [
      makePreset({ id: 'unmatched', from_mode: 'test', to_mode: 'review', updated_at: '2026-12-16T09:00:00Z' }),
      makePreset({ id: 'global', from_mode: '*', to_mode: '*', updated_at: '2026-12-16T08:00:00Z' }),
      makePreset({ id: 'to-dev', from_mode: '*', to_mode: 'dev', updated_at: '2026-12-16T07:00:00Z' }),
      makePreset({ id: 'exact-old', from_mode: 'plan', to_mode: 'dev', updated_at: '2026-12-16T01:00:00Z' }),
      makePreset({ id: 'exact-new', from_mode: 'plan', to_mode: 'dev', updated_at: '2026-12-16T05:00:00Z' }),
    ];
    expect(sortPresetsForRoute(presets, 'plan', 'dev').map((p) => p.id)).toEqual([
      'exact-new',
      'exact-old',
      'to-dev',
      'global',
      'unmatched',
    ]);
  });

  it('formatPresetBadge and formatRouteLabel render uppercase readable labels', () => {
    expect(formatPresetBadge(makePreset({ from_mode: 'plan', to_mode: 'dev' }))).toBe('PLAN → DEV');
    expect(formatPresetBadge(makePreset({ from_mode: '*', to_mode: 'dev' }))).toBe('* → DEV');
    expect(formatPresetBadge(makePreset({ from_mode: '*', to_mode: '*' }))).toBe('ALL');
    expect(formatRouteLabel('plan', 'review')).toBe('PLAN → REVIEW');
  });

  it('isConcreteRoute (AG-14 v2) returns true only when both modes are concrete non-wildcards', () => {
    // Concrete routes (including case and surrounding whitespace)
    expect(isConcreteRoute('plan', 'review')).toBe(true);
    expect(isConcreteRoute('PLAN', 'DEV')).toBe(true);
    expect(isConcreteRoute(' dev ', ' test ')).toBe(true);

    // Wildcard routes
    expect(isConcreteRoute('plan', '*')).toBe(false);
    expect(isConcreteRoute('*', 'review')).toBe(false);
    expect(isConcreteRoute('*', '*')).toBe(false);

    // Empty / whitespace edge cases normalize to '*' -> false
    expect(isConcreteRoute('', 'dev')).toBe(false);
    expect(isConcreteRoute('plan', '')).toBe(false);
    expect(isConcreteRoute('   ', '   ')).toBe(false);

    // Explicit 'all' mode is a concrete mode in guard (distinct from '*' wildcard)
    expect(isConcreteRoute('plan', 'all')).toBe(true);
    expect(isConcreteRoute('ALL', 'review')).toBe(true);
  });

  it('resolveMessageModes handles sender session fallback and whitespace modes', () => {
    const senderFallback = makeMessage({
      from: { mode: '', session_id: 'plan-1' },
      to: { mode: 'review', session_id: 'rev-1' },
    });
    expect(
      resolveMessageModes(senderFallback, [makeSession({ id: 'plan-1', mode: 'PLAN' })]),
    ).toEqual({
      fromMode: 'plan',
      toMode: 'review',
    });

    const blankSessionMode = makeMessage({
      from: { mode: 'plan' },
      to: { mode: '', session_id: 'dev-blank' },
    });
    expect(
      resolveMessageModes(blankSessionMode, [makeSession({ id: 'dev-blank', mode: '   ' })]),
    ).toEqual({
      fromMode: 'plan',
      toMode: '*',
    });
  });

  it('findAutoApplyPreset breaks same-rank ties by latest updated_at and handles wildcard target routes safely', () => {
    const olderExact = makePreset({
      id: 'exact-older',
      from_mode: 'PLAN',
      to_mode: 'DEV',
      auto_apply: true,
      updated_at: '2026-12-16T01:00:00Z',
    });
    const newerExact = makePreset({
      id: 'exact-newer',
      from_mode: 'plan',
      to_mode: 'dev',
      auto_apply: true,
      updated_at: '2026-12-16T05:00:00Z',
    });
    expect(findAutoApplyPreset([olderExact, newerExact], 'plan', 'dev')?.id).toBe('exact-newer');

    // Empty list
    expect(findAutoApplyPreset([], 'plan', 'dev')).toBeNull();

    // Wildcard route (* -> dev) should still match (* -> dev) over (* -> *) and not match unrelated (plan -> dev)
    const pToDev = makePreset({ id: 'star-dev', from_mode: '*', to_mode: 'dev', auto_apply: true });
    const pGlobal = makePreset({ id: 'star-star', from_mode: '*', to_mode: '*', auto_apply: true });
    expect(findAutoApplyPreset([olderExact, pGlobal, pToDev], '*', 'dev')?.id).toBe('star-dev');
    expect(findAutoApplyPreset([olderExact, pToDev], '*', '*')).toBeNull();
    expect(findAutoApplyPreset([olderExact, pGlobal, pToDev], '*', '*')?.id).toBe('star-star');
  });
});
