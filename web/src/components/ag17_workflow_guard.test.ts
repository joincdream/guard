import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import App from '../App.vue';
import type { ApiClient, EventStreamClient } from '../contract/api';
import type {
  Message,
  OverviewResponse,
  ThreadGateStatusResponse,
  VaultSummary,
  WorkflowAuditView,
  WorkflowPolicyResponse,
  WorkflowRevisionView,
  WorkflowSimulateResponse,
} from '../contract/schema';
import { resetStoreDependencies, setStoreDependencies } from '../stores/registry';
import { useWorkflowStore } from '../stores/useWorkflowStore';
import AppShell from './layout/AppShell.vue';
import WorkflowGuardPane from './policy/WorkflowGuardPane.vue';
import MessageCard from './thread/MessageCard.vue';
import WorkflowGateStrip from './thread/WorkflowGateStrip.vue';

function makeWorkflowResponse(overrides: Partial<WorkflowPolicyResponse> = {}): WorkflowPolicyResponse {
  return {
    workspace_root: '/workspace/vault-a',
    source: 'db',
    version: 3,
    preset_id: 'standard-4mode',
    yaml_drift: false,
    effective: {
      strict_transitions: false,
      allowed_transitions: [
        { from: 'plan', to: ['dev', 'test', 'review', 'human'] },
        { from: 'test', to: ['review'], types: ['review', 'verify'] },
      ],
      final_report: {
        allowed_from: ['plan'],
        allow_escalation_from: ['*'],
        required_gates: [
          {
            name: 'test-verify',
            from: 'test',
            to: 'review',
            types: ['review', 'verify'],
            when_participated: ['dev'],
            invalidated_by_types: ['fix', 'task'],
            hint: 'TEST verify required',
          },
        ],
      },
    },
    has_yaml_base: true,
    presets: [
      { id: 'off', name: 'Off', description: 'Disabled', policy: { strict_transitions: false, allowed_transitions: [], final_report: {} } },
      { id: 'standard-4mode', name: 'Standard 4-Mode', description: 'Standard', policy: { strict_transitions: false, allowed_transitions: [], final_report: {} } },
      { id: 'strict-4mode', name: 'Strict 4-Mode', description: 'Strict', policy: { strict_transitions: true, allowed_transitions: [], final_report: {} } },
    ],
    available_modes: ['plan', 'dev', 'test', 'review'],
    recent_deny_count: 0,
    updated_by: 'human',
    note: 'v3',
    updated_at: '2026-12-19T12:00:00Z',
    ...overrides,
  };
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'hnd-20261219-0001',
    root_id: 'hnd-20261219-0001',
    board_path: '.guard/board/hnd-20261219-0001.md',
    type: 'review',
    from: { mode: 'review', session_id: 'rev-1' },
    to: { mode: 'human' },
    summary: 'Decision required',
    status: 'pending_approval',
    created_at: '2026-12-19T12:00:00Z',
    updated_at: '2026-12-19T12:00:00Z',
    ...overrides,
  };
}

function makeOverview(overrides: Partial<OverviewResponse> = {}): OverviewResponse {
  return {
    workspace_root: '/workspace/vault-a',
    active_sessions: 1,
    blocked_sessions: 0,
    pending_approval_count: 0,
    active_threads_count: 1,
    closed_threads_count: 0,
    status_counts: {},
    workflow: {
      enabled: true,
      source: 'db',
      preset_id: 'standard-4mode',
      version: 3,
      yaml_drift: true,
      recent_deny_count: 4,
    },
    ...overrides,
  };
}

afterEach(() => {
  resetStoreDependencies();
  vi.restoreAllMocks();
});

// =============================================================================
// 1. AppShell Workflow Badge, Drift, 24h Deny Count & Jump Emit
// =============================================================================

describe('AG-17 AppShell Workflow Badge', () => {
  it('renders active workflow badge with version, yaml_drift indicator, 24h deny count, and emits jumpWorkflow', async () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview(),
        connectionState: 'connected',
        notificationPermission: 'granted',
      },
    });

    const text = wrapper.text();
    expect(text).toContain('v3');
    expect(text).toContain('4');

    const wfBtn = wrapper.findAll('button').find((b) => b.text().includes('v3') || b.attributes('title')?.toLowerCase().includes('workflow'));
    expect(wfBtn).toBeDefined();
    await wfBtn!.trigger('click');
    expect(wrapper.emitted('jumpWorkflow')).toBeTruthy();
  });

  it('renders OFF state cleanly when workflow is disabled', () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview({
          workflow: {
            enabled: false,
            source: 'db',
            preset_id: 'off',
            version: 1,
            yaml_drift: false,
            recent_deny_count: 0,
          },
        }),
        connectionState: 'connected',
        notificationPermission: 'default',
      },
    });

    expect(wrapper.text().toUpperCase()).toContain('OFF');
  });
});

// =============================================================================
// 2. WorkflowGateStrip (applicable=false, invalidated, satisfied, locked/unlocked)
// =============================================================================

describe('AG-17 WorkflowGateStrip', () => {
  it('renders nothing when workflowGates is null or disabled', () => {
    const wNull = mount(WorkflowGateStrip, { props: { workflowGates: null } });
    expect(wNull.text().trim()).toBe('');

    const wDisabled = mount(WorkflowGateStrip, {
      props: {
        workflowGates: {
          enabled: false,
          source: 'none',
          version: 0,
          all_satisfied: true,
          gates: [],
        },
      },
    });
    expect(wDisabled.text().trim()).toBe('');
  });

  it('distinguishes applicable=false, invalidated, and satisfied states', () => {
    const gates: ThreadGateStatusResponse = {
      enabled: true,
      source: 'db',
      preset_id: 'standard-4mode',
      version: 2,
      all_satisfied: false,
      final_report_modes: ['plan'],
      gates: [
        {
          name: 'test-verify',
          from: 'test',
          to: 'review',
          applicable: false,
          satisfied: true,
          invalidated: false,
        },
        {
          name: 'review-approve',
          from: 'review',
          to: 'plan',
          applicable: true,
          satisfied: false,
          invalidated: true,
          invalidated_by_ticket_id: 'hnd-fix-1',
        },
      ],
    };

    const wrapper = mount(WorkflowGateStrip, { props: { workflowGates: gates } });
    const text = wrapper.text();
    expect(text).toContain('test-verify');
    expect(text).toContain('review-approve');
    expect(text).toMatch(/비코드|해당\s*없음|N\/A/i);
    expect(text).toMatch(/무효화|재검증/);
  });
});

// =============================================================================
// 3. MessageCard ESCALATION Badge
// =============================================================================

describe('AG-17 MessageCard ESCALATION Badge', () => {
  it('renders ESCALATION badge only when details.escalation is true', () => {
    const wEsc = mount(MessageCard, {
      props: {
        message: makeMessage({ details: { escalation: true } }),
        actionPendingId: null,
      },
    });
    expect(wEsc.text().toUpperCase()).toContain('ESCALATION');

    const wNormal = mount(MessageCard, {
      props: {
        message: makeMessage({ details: { escalation: false } }),
        actionPendingId: null,
      },
    });
    expect(wNormal.text().toUpperCase()).not.toContain('ESCALATION');
  });
});

// =============================================================================
// 4. WorkflowGuardPane: Presets, Drift, Simulator, History, Audit & P1-1 Fix
// =============================================================================

describe('AG-17 WorkflowGuardPane', () => {
  it('preserves invalidated_by_types null/undefined as [fix, task] while keeping explicit [] intact (P1-1)', async () => {
    // Simulate backend response where gate 1 has null/undefined invalidated_by_types
    // and gate 2 has explicit [] (no invalidation)
    const wf = makeWorkflowResponse({
      effective: {
        strict_transitions: false,
        allowed_transitions: [{ from: 'plan', to: ['review', 'human'] }],
        final_report: {
          allowed_from: ['plan'],
          allow_escalation_from: ['*'],
          required_gates: [
            {
              name: 'default-inv-gate',
              from: 'test',
              to: 'review',
              types: ['review'],
              invalidated_by_types: undefined as unknown as string[],
            },
            {
              name: 'sticky-empty-gate',
              from: 'review',
              to: 'plan',
              types: ['review'],
              invalidated_by_types: [],
            },
          ],
        },
      },
    });

    const wrapper = mount(WorkflowGuardPane, {
      props: {
        workflow: wf,
        revisions: [],
        audits: [],
      },
    });

    // Trigger a small form change (e.g. note input or checkbox) so Save button is enabled
    const strictCheckbox = wrapper.find('input[type="checkbox"]');
    if (strictCheckbox.exists()) {
      await strictCheckbox.setValue(true);
    }

    // Click Save button
    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('저장'));
    expect(saveBtn).toBeDefined();
    await saveBtn!.trigger('click');

    const emitted = wrapper.emitted('saveWorkflow');
    expect(emitted).toBeTruthy();
    const firstEmit = emitted?.[0]?.[0] as
      | { policy: { final_report: { required_gates?: Array<{ name: string; invalidated_by_types: string[] }> } } }
      | undefined;
    expect(firstEmit).toBeDefined();
    const gates = firstEmit?.policy.final_report.required_gates ?? [];
    expect(gates).toHaveLength(2);
    expect(gates[0]?.name).toBe('default-inv-gate');
    expect(gates[0]?.invalidated_by_types).toEqual(['fix', 'task']);
    expect(gates[1]?.name).toBe('sticky-empty-gate');
    expect(gates[1]?.invalidated_by_types).toEqual([]);
  });

  it('emits applyPreset, importWorkflowFromYAML, exportWorkflowYAML, simulateWorkflow, and rollbackWorkflow', async () => {
    const revisions: WorkflowRevisionView[] = [
      { version: 3, preset_id: 'standard-4mode', policy: makeWorkflowResponse().effective, actor: 'human', note: 'v3', created_at: '2026-12-19T12:00:00Z' },
      { version: 1, preset_id: 'off', policy: { strict_transitions: false, allowed_transitions: [], final_report: {} }, actor: 'human', note: 'v1', created_at: '2026-12-19T11:00:00Z' },
    ];
    const audits: WorkflowAuditView[] = [
      {
        id: 10,
        from_mode: 'test',
        to_mode: 'plan',
        handoff_type: 'review',
        escalate: false,
        decision: 'deny',
        violation_code: 'transition_denied',
        reason: 'TEST -> PLAN denied',
        policy_version: 3,
        policy_source: 'db',
        created_at: '2026-12-19T12:05:00Z',
      },
    ];
    const simResult: WorkflowSimulateResponse = {
      allowed: false,
      violation_code: 'transition_denied',
      reason: 'TEST -> PLAN denied',
      suggested_routes: ['review (review|verify)'],
      policy_source: 'db',
      policy_version: 3,
    };

    const wrapper = mount(WorkflowGuardPane, {
      props: {
        workflow: makeWorkflowResponse({ yaml_drift: true }),
        revisions,
        audits,
        simulationResult: simResult,
      },
    });

    // YAML drift warning visible
    expect(wrapper.text()).toContain('guard-policy.yaml');

    // Preset button click
    const strictBtn = wrapper.findAll('button').find((b) => b.text().includes('Strict'));
    expect(strictBtn).toBeDefined();
    await strictBtn!.trigger('click');
    expect(wrapper.emitted('applyPreset')?.[0]?.[0]).toMatchObject({ preset_id: 'strict-4mode' });

    // Import & Export buttons
    const importBtn = wrapper.findAll('button').find((b) => b.text().includes('불러오기'));
    expect(importBtn).toBeDefined();
    await importBtn!.trigger('click');
    expect(wrapper.emitted('importWorkflowFromYAML')).toBeTruthy();

    const exportBtn = wrapper.findAll('button').find((b) => b.text().includes('YAML') && (b.text().includes('복사') || b.text().includes('내보내기')));
    expect(exportBtn).toBeDefined();
    await exportBtn!.trigger('click');
    expect(wrapper.emitted('exportWorkflowYAML')).toBeTruthy();

    // Switch to Simulator tab and run simulation
    const simTab = wrapper.findAll('button').find((b) => b.text().includes('시뮬레이터'));
    expect(simTab).toBeDefined();
    await simTab!.trigger('click');
    expect(wrapper.text()).toContain('transition_denied');
    const runSimBtn = wrapper.findAll('button').find((b) => b.text().includes('시뮬레이션 실행') || b.text().trim() === '시뮬레이션');
    expect(runSimBtn).toBeDefined();
    await runSimBtn!.trigger('click');
    expect(wrapper.emitted('simulateWorkflow')).toBeTruthy();

    // Switch to History tab and trigger rollback on a non-current revision (v1)
    const histTab = wrapper.findAll('button').find((b) => b.text().includes('변경 이력'));
    expect(histTab).toBeDefined();
    await histTab!.trigger('click');
    const rollbackBtns = wrapper.findAll('button').filter((b) => b.text().includes('롤백'));
    expect(rollbackBtns.length).toBeGreaterThanOrEqual(2);
    const enabledRollbackBtn = rollbackBtns.find((b) => b.attributes('disabled') === undefined);
    expect(enabledRollbackBtn).toBeDefined();
    await enabledRollbackBtn!.trigger('click');
    expect(wrapper.emitted('rollbackWorkflow')?.[0]?.[0]).toMatchObject({ version: 1 });

    // Switch to Audit tab and verify deny audit entry is rendered
    const auditTab = wrapper.findAll('button').find((b) => b.text().includes('차단 감사 로그'));
    expect(auditTab).toBeDefined();
    await auditTab!.trigger('click');
    expect(wrapper.text()).toContain('TEST -> PLAN denied');
  });
});

// =============================================================================
// 5. Vault Switching Resets & Refetches workflowStore State (P1-2 Regression)
// =============================================================================

describe('AG-17 Vault Switch WorkflowStore Reset (P1-2)', () => {
  it('clears stale workflowStore state and refetches new vault workflow when switching vaults', async () => {
    setActivePinia(createPinia());

    const vaultA: VaultSummary = {
      id: 'vault-a',
      name: 'Vault A',
      path: '/workspace/vault-a',
      source: 'default',
      pinned: false,
      is_default: true,
      removable: false,
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 0,
    };
    const vaultB: VaultSummary = {
      id: 'vault-b',
      name: 'Vault B',
      path: '/workspace/vault-b',
      source: 'registered',
      pinned: false,
      is_default: false,
      removable: true,
      active_sessions: 0,
      blocked_sessions: 0,
      pending_approval_count: 0,
    };

    let currentVault = 'vault-a';
    const wfA = makeWorkflowResponse({ workspace_root: '/workspace/vault-a', preset_id: 'strict-4mode', version: 5 });
    const wfB = makeWorkflowResponse({ workspace_root: '/workspace/vault-b', preset_id: 'standard-4mode', version: 1 });

    const getWorkflowMock = vi.fn().mockImplementation(async () => (currentVault === 'vault-a' ? wfA : wfB));
    const listRevisionsMock = vi.fn().mockResolvedValue({ revisions: [] });
    const listAuditsMock = vi.fn().mockResolvedValue({ audits: [], recent_deny_count: 0 });

    const api: ApiClient = {
      getOverview: vi.fn().mockImplementation(async () => makeOverview({ workspace_root: currentVault === 'vault-a' ? '/workspace/vault-a' : '/workspace/vault-b' })),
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
      listSessions: vi.fn().mockResolvedValue({ sessions: [] }),
      getSessionPolicy: vi.fn(),
      getPolicies: vi.fn().mockResolvedValue({ workspace_root: '/workspace/vault-a', policy_source: 'guard-policy.yaml', rules: [] }),
      getTrustPolicy: vi.fn().mockResolvedValue({
        workspace_root: '/workspace/vault-a',
        strict_hitl: false,
        has_override: false,
        effective: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
        base: { default_approval: 'manual', auto_approve_rules: [], require_manual_if_scope_lock: true, max_auto_hops: 6 },
        available_modes: ['plan', 'dev', 'test', 'review'],
      }),
      updateTrustPolicy: vi.fn(),
      resetTrustPolicyOverride: vi.fn(),
      resetViolations: vi.fn(),
      updateSessionMode: vi.fn(),
      updateSessionScope: vi.fn(),
      pauseSession: vi.fn(),
      resumeSession: vi.fn(),
      readFile: vi.fn(),
      listVaults: vi.fn().mockResolvedValue({ default_vault_id: 'vault-a', vaults: [vaultA, vaultB] }),
      getVault: vi.fn().mockImplementation(async (id) => (id === 'vault-a' ? vaultA : vaultB)),
      registerVault: vi.fn(),
      updateVault: vi.fn(),
      unregisterVault: vi.fn(),
      getWorkflow: getWorkflowMock,
      updateWorkflow: vi.fn(),
      applyWorkflowPreset: vi.fn(),
      resetWorkflowToYAML: vi.fn(),
      importWorkflowFromYAML: vi.fn(),
      exportWorkflowYAML: vi.fn().mockResolvedValue({ yaml: 'workflow: {}', source: 'db', version: 5 }),
      simulateWorkflow: vi.fn().mockResolvedValue({ allowed: false, violation_code: 'transition_denied', policy_source: 'db', policy_version: 5 }),
      listWorkflowRevisions: listRevisionsMock,
      rollbackWorkflow: vi.fn(),
      listWorkflowAudits: listAuditsMock,
    };

    const events: EventStreamClient = {
      connect: vi.fn().mockReturnValue(() => {}),
    };

    setStoreDependencies({ api, events });

    const wrapper = mount(App);
    await flushPromises();

    const wfStore = useWorkflowStore();
    await wfStore.fetchWorkflow();
    await wfStore.simulate({ from_mode: 'test', to_mode: 'plan', type: 'review' });
    expect(wfStore.workflow?.preset_id).toBe('strict-4mode');
    expect(wfStore.simulationResult).not.toBeNull();

    // Switch to Vault B via AppShell emit
    currentVault = 'vault-b';
    const shell = wrapper.findComponent(AppShell);
    shell.vm.$emit('selectVault', 'vault-b');
    await flushPromises();

    // Stale simulation result MUST be cleared and workflow refetched for Vault B
    expect(wfStore.simulationResult).toBeNull();
    expect(wfStore.exportedYAML).toBeNull();
    expect(wfStore.workflow?.workspace_root).toBe('/workspace/vault-b');
    expect(wfStore.workflow?.preset_id).toBe('standard-4mode');

    wrapper.unmount();
  });
});
