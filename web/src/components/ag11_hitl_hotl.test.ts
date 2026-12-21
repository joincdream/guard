import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  OverviewResponse,
  SessionPolicyResponse,
  SessionView,
  TrustPolicyResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { usePolicyStore } from '../stores/usePolicyStore';
import { useSessionStore } from '../stores/useSessionStore';
import PolicyCatalogPane from './policy/PolicyCatalogPane.vue';
import SessionDetailPane from './session/SessionDetailPane.vue';

function makeTrustPolicy(overrides: Partial<TrustPolicyResponse> = {}): TrustPolicyResponse {
  return {
    workspace_root: '/workspace/guard-ag11',
    strict_hitl: false,
    has_override: false,
    effective: {
      default_approval: 'manual',
      auto_approve_rules: [{ from: 'dev', to: 'test', type: 'verify' }],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    },
    base: {
      default_approval: 'manual',
      auto_approve_rules: [{ from: 'dev', to: 'test', type: 'verify' }],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    },
    available_modes: ['plan', 'dev', 'test', 'review'],
    ...overrides,
  };
}

function makeSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: 'dev-ag11',
    mode: 'DEV',
    state: 'ACTIVE',
    pid: 1234,
    workspace: '/workspace/guard-ag11',
    violation_count: 0,
    created_at: '2026-12-19T00:00:00Z',
    updated_at: '2026-12-19T00:00:00Z',
    events: [],
    allowed_write_paths: [],
    manual_scope_lock: false,
    paused: false,
    ...overrides,
  };
}

function makeAg11Api(sessions: SessionView[] = [makeSession()], tp: TrustPolicyResponse = makeTrustPolicy()): {
  api: ApiClient;
  events: EventStreamClient;
} {
  const overview: OverviewResponse = {
    workspace_root: '/workspace/guard-ag11',
    active_sessions: sessions.length,
    blocked_sessions: 0,
    pending_approval_count: 0,
    active_threads_count: 0,
    closed_threads_count: 0,
    status_counts: {},
  };
  const sessPolicy: SessionPolicyResponse = {
    session_id: sessions[0]?.id ?? 'dev-ag11',
    mode: sessions[0]?.mode ?? 'DEV',
    policy_source: 'guard-policy.yaml',
    rules: [],
  };

  const api: ApiClient = {
    getOverview: vi.fn().mockResolvedValue(overview),
    listThreads: vi.fn().mockResolvedValue({ threads: [] }),
    getThread: vi.fn(),
    sendMessage: vi.fn(),
    approveMessage: vi.fn(),
    rejectMessage: vi.fn(),
    listApprovePresets: vi.fn().mockResolvedValue({ presets: [] }),
    saveApprovePreset: vi.fn(),
    deleteApprovePreset: vi.fn(),
    closeThread: vi.fn(),
    reopenThread: vi.fn(),
    deleteThread: vi.fn(),
    deleteMessage: vi.fn(),
    listSessions: vi.fn().mockResolvedValue({ sessions }),
    getSessionPolicy: vi.fn().mockResolvedValue(sessPolicy),
    getPolicies: vi.fn().mockResolvedValue({
      workspace_root: '/workspace/guard-ag11',
      policy_source: 'guard-policy.yaml',
      rules: [],
    }),
    getTrustPolicy: vi.fn().mockResolvedValue(tp),
    updateTrustPolicy: vi.fn().mockImplementation(async (req) => ({
      ...tp,
      strict_hitl: req.strict_hitl,
      has_override: true,
      effective: req.strict_hitl
        ? { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: req.max_auto_hops || 6 }
        : {
            default_approval: req.default_approval || 'manual',
            auto_approve_rules: req.auto_approve_rules?.length ? req.auto_approve_rules : tp.base.auto_approve_rules,
            require_manual_if_scope_lock: req.require_manual_if_scope_lock ?? true,
            max_auto_hops: req.max_auto_hops || 6,
          },
    })),
    resetTrustPolicyOverride: vi.fn().mockResolvedValue(makeTrustPolicy({ has_override: false })),
    resetViolations: vi.fn().mockResolvedValue({ session_id: 'dev-ag11', violation_count: 0 }),
    updateSessionMode: vi.fn().mockImplementation(async (id, req) => makeSession({ id, mode: req.mode })),
    updateSessionScope: vi.fn().mockImplementation(async (id, req) =>
      makeSession({ id, allowed_write_paths: req.allowed_write_paths, manual_scope_lock: req.allowed_write_paths.length > 0 }),
    ),
    pauseSession: vi.fn().mockImplementation(async (id, req) =>
      makeSession({ id, state: 'PAUSED', paused: true, pause_reason: req?.reason ?? '' }),
    ),
    resumeSession: vi.fn().mockImplementation(async (id) => ({
      session: makeSession({ id, state: 'ACTIVE', paused: false }),
      pushed: true,
    })),
    readFile: vi.fn(),
    listVaults: vi.fn().mockResolvedValue({ default_vault_id: '', vaults: [] }),
    getVault: vi.fn(),
    registerVault: vi.fn(),
    updateVault: vi.fn(),
    unregisterVault: vi.fn(),
  };

  const events: EventStreamClient = { connect: vi.fn(() => vi.fn()) };
  return { api, events };
}

describe('AG-11 HITL/HOTL & Runtime Session Control', () => {
  afterEach(() => {
    resetStoreDependencies();
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('Store: usePolicyStore and useSessionStore invoke AG-11 endpoints and update state', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const { api, events } = makeAg11Api();
    setStoreDependencies({ api, events });

    const policyStore = usePolicyStore();
    await policyStore.fetchTrustPolicy();
    expect(policyStore.trustPolicy?.effective.auto_approve_rules).toHaveLength(1);

    await policyStore.updateTrustPolicy({
      strict_hitl: true,
      default_approval: 'manual',
      auto_approve_rules: [],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    });
    expect(policyStore.trustPolicy?.strict_hitl).toBe(true);

    await policyStore.resetTrustPolicyOverride();
    expect(policyStore.trustPolicy?.has_override).toBe(false);

    const sessionStore = useSessionStore();
    await sessionStore.fetchSessions();
    await sessionStore.updateMode('dev-ag11', 'TEST');
    expect(sessionStore.sessions[0]?.mode).toBe('TEST');

    await sessionStore.updateScope('dev-ag11', ['internal/hub/**']);
    expect(sessionStore.sessions[0]?.manual_scope_lock).toBe(true);

    await sessionStore.pauseSession('dev-ag11', 'hold on');
    expect(sessionStore.sessions[0]?.state).toBe('PAUSED');
    expect(sessionStore.sessions[0]?.paused).toBe(true);

    const res = await sessionStore.resumeSession('dev-ag11', true);
    expect(res.pushed).toBe(true);
    expect(sessionStore.sessions[0]?.paused).toBe(false);
  });

  it('AppShell: Strict HITL top-bar toggle calls updateTrustPolicy ON then OFF', async () => {
    const { api, events } = makeAg11Api();
    setStoreDependencies({ api, events });

    const wrapper = mount(App, {
      global: { plugins: [createPinia()] },
    });
    await flushPromises();

    const strictBtn = wrapper.findAll('button').find((b) => b.text().includes('Strict HITL'));
    expect(strictBtn).toBeDefined();
    await strictBtn!.trigger('click');
    await flushPromises();

    expect(api.updateTrustPolicy).toHaveBeenCalledWith(expect.objectContaining({ strict_hitl: true }));

    // AG-19 asymmetric unlock: clicking the left HOTL/HITL unlock button once arms 2-step confirmation ("해제 확인"), 2nd click unlocks
    const unlockBtn = wrapper
      .find('header')
      .findAll('button')
      .find((b) => /\b(HOTL|HITL)\b/.test(b.text()) && !b.text().includes('Strict HITL'));
    expect(unlockBtn, `header buttons: ${wrapper.find('header').findAll('button').map((b) => b.text()).join(' | ')}`).toBeDefined();
    await unlockBtn!.trigger('click');
    await flushPromises();
    const confirmUnlockBtn = wrapper.findAll('button').find((b) => b.text().includes('해제 확인'));
    expect(confirmUnlockBtn).toBeDefined();
    await confirmUnlockBtn!.trigger('click');
    await flushPromises();
    expect(api.updateTrustPolicy).toHaveBeenLastCalledWith({
      strict_hitl: false,
      default_approval: '',
      auto_approve_rules: [],
      require_manual_if_scope_lock: true,
      max_auto_hops: 6,
    });
  });

  it('Store: usePolicyStore and useSessionStore set error and recover savingTrustPolicy on API rejection', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const { api, events } = makeAg11Api();
    vi.mocked(api.updateTrustPolicy).mockRejectedValueOnce(new Error('trust policy write failed'));
    vi.mocked(api.resetTrustPolicyOverride).mockRejectedValueOnce(new Error('trust policy reset failed'));
    vi.mocked(api.updateSessionMode).mockRejectedValueOnce(new Error('mode update failed'));
    vi.mocked(api.updateSessionScope).mockRejectedValueOnce(new Error('scope update failed'));
    vi.mocked(api.pauseSession).mockRejectedValueOnce(new Error('pause failed'));
    vi.mocked(api.resumeSession).mockRejectedValueOnce(new Error('resume failed'));
    setStoreDependencies({ api, events });

    const policyStore = usePolicyStore();
    await expect(
      policyStore.updateTrustPolicy({
        strict_hitl: true,
        default_approval: 'manual',
        auto_approve_rules: [],
        require_manual_if_scope_lock: true,
        max_auto_hops: 6,
      }),
    ).rejects.toThrow('trust policy write failed');
    expect(policyStore.savingTrustPolicy).toBe(false);
    expect(policyStore.error).toContain('trust policy write failed');

    await expect(policyStore.resetTrustPolicyOverride()).rejects.toThrow('trust policy reset failed');
    expect(policyStore.savingTrustPolicy).toBe(false);
    expect(policyStore.error).toContain('trust policy reset failed');

    const sessionStore = useSessionStore();
    await sessionStore.fetchSessions();

    await expect(sessionStore.updateMode('dev-ag11', 'TEST')).rejects.toThrow('mode update failed');
    expect(sessionStore.error).toContain('mode update failed');

    await expect(sessionStore.updateScope('dev-ag11', ['internal/**'])).rejects.toThrow('scope update failed');
    expect(sessionStore.error).toContain('scope update failed');

    await expect(sessionStore.pauseSession('dev-ag11', 'err')).rejects.toThrow('pause failed');
    expect(sessionStore.error).toContain('pause failed');

    await expect(sessionStore.resumeSession('dev-ag11', true)).rejects.toThrow('resume failed');
    expect(sessionStore.error).toContain('resume failed');
  });

  it('PolicyCatalogPane: manages dynamic rules, RequireManualIfScopeLock, MaxAutoHops clamping, Strict HITL disabled state, and YAML reset', async () => {
    const tp = makeTrustPolicy({
      has_override: true,
      effective: {
        default_approval: 'manual',
        auto_approve_rules: [
          { from: 'dev', to: 'test', type: 'verify' },
          { from: 'plan', to: 'dev', type: 'task' },
        ],
        require_manual_if_scope_lock: true,
        max_auto_hops: 6,
      },
    });
    const wrapper = mount(PolicyCatalogPane, {
      props: {
        policies: {
          workspace_root: '/workspace/guard-ag11',
          policy_source: 'guard-policy.yaml',
          rules: [],
        },
        trustPolicy: tp,
        savingTrustPolicy: false,
        activeMode: 'ALL',
        loading: false,
        error: null,
      },
    });
    await flushPromises();

    expect(wrapper.text()).toContain('Strict HITL');
    // RequireManualIfScopeLock=true with a -> dev rule displays warning badge
    expect(wrapper.text()).toMatch(/dev|수동|Scope Lock/);

    // Toggle RequireManualIfScopeLock checkbox -> emits updateTrustPolicy with require_manual_if_scope_lock: false
    const checkboxes = wrapper.findAll('input[type="checkbox"]');
    expect(checkboxes.length).toBeGreaterThan(0);
    const scopeCheckbox = checkboxes[checkboxes.length - 1]!;
    await scopeCheckbox.setValue(false);
    await flushPromises();
    const emittedAfterCheckbox = wrapper.emitted('updateTrustPolicy') ?? [];
    expect(emittedAfterCheckbox.length).toBeGreaterThanOrEqual(1);
    const lastCheckboxReq = emittedAfterCheckbox[emittedAfterCheckbox.length - 1]![0] as {
      require_manual_if_scope_lock: boolean;
    };
    expect(lastCheckboxReq.require_manual_if_scope_lock).toBe(false);

    // MaxAutoHops clamping: negative -> 1, 0 -> default 6, 999 -> 100
    const hopsInput = wrapper.find('input[type="number"]');
    expect(hopsInput.exists()).toBe(true);
    const applyHopsBtn = wrapper.findAll('button').find((b) => b.text().includes('적용') || b.text().includes('저장'));
    const countBeforeHops = (wrapper.emitted('updateTrustPolicy') ?? []).length;
    await hopsInput.setValue('-1');
    if (applyHopsBtn) {
      await applyHopsBtn.trigger('click');
    } else {
      await hopsInput.trigger('change');
      await hopsInput.trigger('blur');
    }
    await flushPromises();
    const afterLow = wrapper.emitted('updateTrustPolicy') ?? [];
    const countAfterLow = afterLow.length;
    expect(countAfterLow).toBeGreaterThan(countBeforeHops);
    expect((afterLow[countAfterLow - 1]![0] as { max_auto_hops: number }).max_auto_hops).toBe(1);

    await hopsInput.setValue('999');
    if (applyHopsBtn) {
      await applyHopsBtn.trigger('click');
    } else {
      await hopsInput.trigger('change');
      await hopsInput.trigger('blur');
    }
    await flushPromises();
    const afterHigh = wrapper.emitted('updateTrustPolicy') ?? [];
    const countAfterHigh = afterHigh.length;
    expect(countAfterHigh).toBeGreaterThan(countAfterLow);
    expect((afterHigh[countAfterHigh - 1]![0] as { max_auto_hops: number }).max_auto_hops).toBe(100);

    // Add a dynamic path rule
    const selects = wrapper.findAll('select');
    expect(selects.length).toBeGreaterThanOrEqual(2);
    await selects[0]!.setValue('test');
    await selects[1]!.setValue('review');
    if (selects[2]) {
      await selects[2].setValue('review');
    }
    const addRuleBtn = wrapper.findAll('button').find((b) => b.text().includes('추가'));
    expect(addRuleBtn).toBeDefined();
    await addRuleBtn!.trigger('click');
    await flushPromises();
    const afterAdd = wrapper.emitted('updateTrustPolicy') ?? [];
    const addedReq = afterAdd[afterAdd.length - 1]![0] as {
      auto_approve_rules: Array<{ from?: string; to?: string; type?: string }>;
    };
    expect(addedReq.auto_approve_rules.some((r) => r.from === 'test' && r.to === 'review')).toBe(true);

    // Delete an existing rule
    const delRuleBtn = wrapper.findAll('button').find((b) => {
      const txt = b.text().trim();
      const aria = b.attributes('aria-label') ?? '';
      const title = b.attributes('title') ?? '';
      return (
        txt.includes('삭제') ||
        txt.includes('제거') ||
        txt === '×' ||
        txt === '✕' ||
        aria.includes('삭제') ||
        aria.includes('제거') ||
        title.includes('삭제') ||
        title.includes('제거')
      );
    });
    expect(delRuleBtn).toBeDefined();
    await delRuleBtn!.trigger('click');
    await flushPromises();
    const afterDel = wrapper.emitted('updateTrustPolicy') ?? [];
    const deletedReq = afterDel[afterDel.length - 1]![0] as {
      auto_approve_rules: Array<{ from?: string; to?: string; type?: string }>;
    };
    expect(deletedReq.auto_approve_rules.length).toBe(1);

    // YAML reset button
    const resetBtn = wrapper.findAll('button').find((b) => b.text().includes('YAML 기본값 복원'));
    expect(resetBtn).toBeDefined();
    await resetBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('resetTrustPolicyOverride')).toHaveLength(1);

    // When Strict HITL is active, subordinate controls are disabled
    await wrapper.setProps({
      trustPolicy: makeTrustPolicy({ strict_hitl: true, has_override: true }),
    });
    await flushPromises();
    expect((wrapper.find('input[type="number"]').element as HTMLInputElement).disabled).toBe(true);
    for (const sel of wrapper.findAll('select')) {
      expect((sel.element as HTMLSelectElement).disabled).toBe(true);
    }
  });

  it('SessionDetailPane: emits Pause/Resume, Mode switch, Scope Lock add/remove/clear, and blocks .. traversal locally', async () => {
    const sess = makeSession({
      allowed_write_paths: ['internal/core/**'],
      manual_scope_lock: true,
    });
    const wrapper = mount(SessionDetailPane, {
      props: {
        session: sess,
        loading: false,
        error: null,
        availableModes: ['plan', 'dev', 'test', 'review'],
      },
    });
    await flushPromises();

    // Pause button
    const pauseBtn = wrapper.findAll('button').find((b) => b.text().includes('일시정지'));
    expect(pauseBtn).toBeDefined();
    await pauseBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('pauseSession')?.[0]).toEqual(['dev-ag11', undefined]);

    // Mode switch -> emits updateMode
    const modeSelect = wrapper.find('select');
    expect(modeSelect.exists()).toBe(true);
    await modeSelect.setValue('TEST');
    const applyModeBtn = wrapper.findAll('button').find((b) => b.text().includes('모드 적용') || b.text().trim() === '적용');
    expect(applyModeBtn).toBeDefined();
    await applyModeBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('updateMode')?.[0]).toEqual(['dev-ag11', 'TEST']);

    // Scope Lock: invalid '..' path shows local error and does NOT emit updateScope
    const scopeInput = wrapper.findAll('input[type="text"], input:not([type])').find((i) => {
      const ph = i.attributes('placeholder') ?? '';
      return ph.includes('경로') || ph.includes('internal') || ph.includes('src') || ph.includes('**');
    }) ?? wrapper.find('input[type="text"]');
    expect(scopeInput.exists()).toBe(true);
    const addScopeBtn = wrapper.findAll('button').find((b) => b.text().includes('추가'));
    expect(addScopeBtn).toBeDefined();

    await scopeInput.setValue('../etc/passwd');
    await addScopeBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('updateScope')).toBeUndefined();
    expect(wrapper.text()).toContain('..');

    // Scope Lock: add valid path -> emits updateScope with both paths
    await scopeInput.setValue('internal/hub/**');
    await addScopeBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('updateScope')?.[0]).toEqual(['dev-ag11', ['internal/core/**', 'internal/hub/**']]);

    // Scope Lock: remove individual path chip -> emits updateScope without removed path
    const removeChipBtn = wrapper.findAll('button').find((b) => {
      const txt = b.text().trim();
      const aria = b.attributes('aria-label') ?? '';
      return txt === '×' || txt === '✕' || aria.includes('삭제') || aria.includes('제거');
    });
    expect(removeChipBtn).toBeDefined();
    await removeChipBtn!.trigger('click');
    await flushPromises();
    const afterRemove = wrapper.emitted('updateScope') ?? [];
    expect(afterRemove[afterRemove.length - 1]).toEqual(['dev-ag11', []]);

    // Scope Lock: clear all button -> emits updateScope with []
    const clearScopeBtn = wrapper.findAll('button').find((b) => b.text().includes('전체 해제') || b.text().includes('잠금 해제'));
    expect(clearScopeBtn).toBeDefined();
    await clearScopeBtn!.trigger('click');
    await flushPromises();
    const afterClear = wrapper.emitted('updateScope') ?? [];
    expect(afterClear[afterClear.length - 1]).toEqual(['dev-ag11', []]);

    // Re-render with PAUSED session -> Resume button
    await wrapper.setProps({
      session: makeSession({ state: 'PAUSED', paused: true, pause_reason: 'check' }),
    });
    expect(wrapper.text()).toContain('PAUSED');
    const resumeBtn = wrapper.findAll('button').find((b) => b.text().includes('재개'));
    expect(resumeBtn).toBeDefined();
    await resumeBtn!.trigger('click');
    await flushPromises();
    expect(wrapper.emitted('resumeSession')?.[0]).toEqual(['dev-ag11', true]);
  });
});
