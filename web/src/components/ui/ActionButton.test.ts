import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import type {
  ApprovePreset,
  Message,
  OverviewResponse,
  PipelineStageNode,
  SessionView,
  ThreadDetailResponse,
  ThreadSummary,
  TrustPolicyResponse,
  WorkflowPolicyResponse,
  ModeSemanticsResponse,
} from '../../contract/schema';
import AddVaultModal from '../layout/AddVaultModal.vue';
import AppShell from '../layout/AppShell.vue';
import EventLogDrawer from './EventLogDrawer.vue';
import SidebarPane from '../layout/SidebarPane.vue';
import VaultSwitcher from '../layout/VaultSwitcher.vue';
import ModeSemanticsPane from '../policy/ModeSemanticsPane.vue';
import PolicyCatalogPane from '../policy/PolicyCatalogPane.vue';
import WorkflowGuardPane from '../policy/WorkflowGuardPane.vue';
import SessionDetailPane from '../session/SessionDetailPane.vue';
import ApproveModal from '../thread/ApproveModal.vue';
import DecisionSummaryCard from '../thread/DecisionSummaryCard.vue';
import MessageCard from '../thread/MessageCard.vue';
import StageInspector from '../thread/StageInspector.vue';
import ThreadDetailPane from '../thread/ThreadDetailPane.vue';
import ThreadListPane from '../thread/ThreadListPane.vue';
import ActionButton from './ActionButton.vue';

function getClassList(el: Element): string[] {
  return (el.getAttribute('class') ?? '')
    .split(/\s+/)
    .map((c) => c.trim())
    .filter(Boolean);
}

function assertNoContrastTokenMismatch(
  buttons: ReturnType<ReturnType<typeof mount>['findAll']>,
  context: string,
): void {
  for (const btn of buttons) {
    const classes = getClassList(btn.element);
    const label = btn.text().trim() || btn.attributes('aria-label') || '(icon)';

    // 1. bg-action-primary (#111827 light / #e6edf3 dark) MUST pair with text-fg-inverse (#fff light / #0d1117 dark).
    //    - text-fg-primary gives 1.0:1 invisible text in BOTH light and dark mode!
    //    - text-fg-on-accent (#fff) gives unreadable white-on-light text in dark mode!
    if (classes.includes('bg-action-primary')) {
      expect(
        classes,
        `${context} button "${label}" uses bg-action-primary with text-fg-primary (1.0:1 invisible in both themes)`,
      ).not.toContain('text-fg-primary');
      expect(
        classes,
        `${context} button "${label}" uses bg-action-primary with text-fg-on-accent (broken dark mode contrast)`,
      ).not.toContain('text-fg-on-accent');
      expect(
        classes,
        `${context} button "${label}" uses bg-action-primary without text-fg-inverse`,
      ).toContain('text-fg-inverse');
    }

    // 2. Accent fills (bg-action-approve #15803d/#238636, bg-action-danger #be123c/#da3633) MUST pair with text-fg-on-accent (#fff).
    //    - text-fg-inverse (#0d1117 in dark mode) drops contrast below WCAG AA (~4.1:1)!
    if (classes.includes('bg-action-approve') || classes.includes('bg-action-danger')) {
      expect(
        classes,
        `${context} button "${label}" uses accent fill with text-fg-inverse (broken dark mode contrast)`,
      ).not.toContain('text-fg-inverse');
      expect(
        classes,
        `${context} button "${label}" uses accent fill with text-fg-primary (broken light mode contrast)`,
      ).not.toContain('text-fg-primary');
      expect(
        classes,
        `${context} button "${label}" uses accent fill without text-fg-on-accent`,
      ).toContain('text-fg-on-accent');
    }

    // 3. Hover accent fills (hover:bg-action-danger / hover:bg-action-approve) MUST ensure white text on hover
    //    (either already text-fg-on-accent or explicit hover:text-fg-on-accent).
    if (classes.includes('hover:bg-action-danger') || classes.includes('hover:bg-action-approve')) {
      const hasOnAccentOnHover =
        classes.includes('text-fg-on-accent') || classes.includes('hover:text-fg-on-accent');
      expect(
        hasOnAccentOnHover,
        `${context} button "${label}" hovers to accent fill without text-fg-on-accent / hover:text-fg-on-accent`,
      ).toBe(true);
      expect(
        classes,
        `${context} button "${label}" hovers to accent fill with hover:text-fg-inverse`,
      ).not.toContain('hover:text-fg-inverse');
    }

    // 4. Hover primary fill MUST NOT pair with hover:text-fg-primary or hover:text-fg-on-accent.
    if (classes.includes('hover:bg-action-primary')) {
      expect(
        classes,
        `${context} button "${label}" hovers to bg-action-primary with hover:text-fg-primary`,
      ).not.toContain('hover:text-fg-primary');
      expect(
        classes,
        `${context} button "${label}" hovers to bg-action-primary with hover:text-fg-on-accent`,
      ).not.toContain('hover:text-fg-on-accent');
    }
  }
}

function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'msg-btn-int',
    root_id: 'root-btn-int',
    board_path: '.guard/board/root-btn-int.md',
    type: 'task',
    from: { mode: 'plan', session_id: 'plan-01' },
    to: { mode: 'dev', session_id: 'dev-01' },
    summary: 'Button contrast integration check',
    references: [],
    targets: [],
    status: 'pending_approval',
    created_at: '2026-12-22T00:00:00Z',
    updated_at: '2026-12-22T00:00:00Z',
    ...overrides,
  };
}

function makeThreadSummary(overrides: Partial<ThreadSummary> = {}): ThreadSummary {
  return {
    root_id: 'root-tl-1',
    subject: 'Contrast Test Thread',
    thread_status: 'open',
    latest_message_id: 'msg-tl-1',
    latest_type: 'task',
    latest_status: 'pending_approval',
    latest_from: { mode: 'plan', session_id: 'plan-01' },
    latest_to: { mode: 'dev', session_id: 'dev-01' },
    has_pending_approval: true,
    has_waiting_response: false,
    message_count: 1,
    updated_at: '2026-12-22T00:00:00Z',
    ...overrides,
  };
}

function makeOverview(overrides: Partial<OverviewResponse> = {}): OverviewResponse {
  return {
    workspace_root: '/ws',
    active_sessions: 1,
    blocked_sessions: 0,
    pending_approval_count: 1,
    active_threads_count: 1,
    closed_threads_count: 0,
    status_counts: { pending_approval: 1 },
    ...overrides,
  };
}

function makeTrustPolicy(overrides: Partial<TrustPolicyResponse> = {}): TrustPolicyResponse {
  return {
    workspace_root: '/ws',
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

describe('AG-19 ActionButton.vue contrast, danger tone, and edge cases', () => {
  it('primary (default & explicit): uses bg-action-primary, hover:bg-action-primary-hover, text-fg-inverse, border-transparent', () => {
    const defaultWrapper = mount(ActionButton, {
      slots: { default: '기본 버튼' },
    });
    const explicitWrapper = mount(ActionButton, {
      props: { variant: 'primary' },
      slots: { default: '기본 버튼' },
    });

    try {
      for (const wrapper of [defaultWrapper, explicitWrapper]) {
        const btn = wrapper.find('button');
        expect(btn.exists()).toBe(true);
        const classes = getClassList(btn.element);

        expect(classes).toContain('bg-action-primary');
        expect(classes).toContain('hover:bg-action-primary-hover');
        expect(classes).toContain('text-fg-inverse');
        expect(classes).toContain('border-transparent');
        expect(classes).not.toContain('text-fg-on-accent');
        expect(classes).not.toContain('text-fg-primary');
        expect(classes).toContain('border');
      }
    } finally {
      defaultWrapper.unmount();
      explicitWrapper.unmount();
    }
  });

  it('approve: uses bg-action-approve, hover:bg-action-approve-hover, text-fg-on-accent, border-transparent', () => {
    const wrapper = mount(ActionButton, {
      props: { variant: 'approve' },
      slots: { default: '승인' },
    });
    try {
      const btn = wrapper.find('button');
      const classes = getClassList(btn.element);

      expect(classes).toContain('bg-action-approve');
      expect(classes).toContain('hover:bg-action-approve-hover');
      expect(classes).toContain('text-fg-on-accent');
      expect(classes).toContain('border-transparent');
      expect(classes).not.toContain('text-fg-inverse');
      expect(classes).toContain('border');
    } finally {
      wrapper.unmount();
    }
  });

  it('danger: uses soft blocked surface at rest and solid action-danger on hover', () => {
    const wrapper = mount(ActionButton, {
      props: { variant: 'danger' },
      slots: { default: '반려' },
    });
    try {
      const btn = wrapper.find('button');
      const classes = getClassList(btn.element);

      expect(classes).toContain('bg-status-blocked-bg');
      expect(classes).toContain('text-status-blocked');
      expect(classes).toContain('border-status-blocked-border');
      expect(classes).toContain('hover:bg-action-danger');
      expect(classes).toContain('hover:text-fg-on-accent');
      expect(classes).toContain('hover:border-transparent');
      expect(classes).not.toContain('bg-action-danger');
      expect(classes).not.toContain('text-fg-inverse');
      expect(classes).toContain('border');
    } finally {
      wrapper.unmount();
    }
  });

  it('ghost: renders quiet neutral surface tokens explicitly without action fills', () => {
    const wrapper = mount(ActionButton, {
      props: { variant: 'ghost' },
      slots: { default: '취소' },
    });
    try {
      const btn = wrapper.find('button');
      const classes = getClassList(btn.element);

      expect(classes).toContain('border');
      expect(classes).toContain('bg-transparent');
      expect(classes).toContain('hover:bg-surface-hover');
      expect(classes).toContain('text-fg-secondary');
      expect(classes).toContain('hover:text-fg-primary');
      expect(classes).toContain('border-border-strong');
      expect(classes).not.toContain('bg-action-primary');
      expect(classes).not.toContain('bg-action-approve');
      expect(classes).not.toContain('bg-action-danger');
    } finally {
      wrapper.unmount();
    }
  });

  it('all variants comply with semantic tokens, focus ring, rounded-control, and 13px floor', () => {
    const variants = ['primary', 'approve', 'danger', 'ghost'] as const;
    const rawColorRegex =
      /\b(?:bg|text|border)-(?:white|black|slate|gray|zinc|neutral|stone|red|rose|green|emerald|blue|amber|yellow)-\d*\b|\b(?:bg|text|border)-(?:white|black)\b/;

    for (const variant of variants) {
      const wrapper = mount(ActionButton, {
        props: { variant },
        slots: { default: variant },
      });
      try {
        const btn = wrapper.find('button');
        const classAttr = btn.attributes('class') ?? '';

        expect(classAttr, `variant=${variant} must not use raw palette colors`).not.toMatch(rawColorRegex);
        expect(btn.attributes('style'), `variant=${variant} must not use inline styles`).toBeUndefined();
        expect(classAttr, `variant=${variant} must not violate 13px font floor`).not.toMatch(
          /\btext-xs\b|text-\[1[012]px\]/,
        );
        expect(classAttr, `variant=${variant} must use rounded-control`).toContain('rounded-control');
        expect(classAttr, `variant=${variant} must provide keyboard focus ring`).toContain('focus:ring-2');
        expect(classAttr, `variant=${variant} must use semantic focus-ring token`).toContain('focus:ring-focus-ring');
      } finally {
        wrapper.unmount();
      }
    }
  });

  it('EDGE CASE: defaults button type to "button" to prevent accidental form submission, and respects explicit type', () => {
    const defaultBtn = mount(ActionButton, { slots: { default: 'Click' } });
    try {
      expect(defaultBtn.find('button').attributes('type')).toBe('button');
    } finally {
      defaultBtn.unmount();
    }

    const submitBtn = mount(ActionButton, {
      props: { type: 'submit' },
      slots: { default: 'Submit' },
    });
    try {
      expect(submitBtn.find('button').attributes('type')).toBe('submit');
    } finally {
      submitBtn.unmount();
    }
  });

  it('emits click once when active, blocks click when disabled/loading, and toggles spinner while preserving slot', async () => {
    const activeWrapper = mount(ActionButton, {
      props: { variant: 'primary', loading: false, disabled: false },
      slots: { default: '저장' },
    });
    try {
      expect(activeWrapper.find('.animate-spin').exists()).toBe(false);
      expect(activeWrapper.text()).toContain('저장');
      await activeWrapper.find('button').trigger('click');
      expect(activeWrapper.emitted('click')).toHaveLength(1);
    } finally {
      activeWrapper.unmount();
    }

    const disabledWrapper = mount(ActionButton, {
      props: { variant: 'danger', disabled: true },
      slots: { default: '삭제' },
    });
    try {
      const disabledBtn = disabledWrapper.find('button');
      expect((disabledBtn.element as HTMLButtonElement).disabled).toBe(true);
      await disabledBtn.trigger('click');
      expect(disabledWrapper.emitted('click')).toBeUndefined();
    } finally {
      disabledWrapper.unmount();
    }

    const loadingWrapper = mount(ActionButton, {
      props: { variant: 'approve', loading: true },
      slots: { default: '승인 중' },
    });
    try {
      const loadingBtn = loadingWrapper.find('button');
      expect((loadingBtn.element as HTMLButtonElement).disabled).toBe(true);
      expect(loadingWrapper.find('.animate-spin').exists()).toBe(true);
      expect(loadingWrapper.text()).toContain('승인 중');
      await loadingBtn.trigger('click');
      expect(loadingWrapper.emitted('click')).toBeUndefined();
    } finally {
      loadingWrapper.unmount();
    }
  });

  it('EDGE CASE: reactive variant switching cleanly swaps old variant classes without stale class bleed', async () => {
    const wrapper = mount(ActionButton, {
      props: { variant: 'danger' },
      slots: { default: 'Action' },
    });
    try {
      expect(getClassList(wrapper.find('button').element)).toContain('bg-status-blocked-bg');
      expect(getClassList(wrapper.find('button').element)).toContain('hover:bg-action-danger');

      await wrapper.setProps({ variant: 'approve' });
      const approveClasses = getClassList(wrapper.find('button').element);
      expect(approveClasses).toContain('bg-action-approve');
      expect(approveClasses).toContain('text-fg-on-accent');
      expect(approveClasses).not.toContain('bg-status-blocked-bg');
      expect(approveClasses).not.toContain('hover:bg-action-danger');

      await wrapper.setProps({ variant: 'primary' });
      const primaryClasses = getClassList(wrapper.find('button').element);
      expect(primaryClasses).toContain('bg-action-primary');
      expect(primaryClasses).toContain('text-fg-inverse');
      expect(primaryClasses).not.toContain('bg-action-approve');
      expect(primaryClasses).not.toContain('text-fg-on-accent');
    } finally {
      wrapper.unmount();
    }
  });

  it('EDGE CASE: unknown runtime variant falls back safely to primary high-contrast classes', () => {
    const wrapper = mount(ActionButton, {
      props: { variant: 'nonexistent' as unknown as 'primary' },
      slots: { default: 'Fallback' },
    });
    try {
      const classes = getClassList(wrapper.find('button').element);
      expect(classes).toContain('bg-action-primary');
      expect(classes).toContain('text-fg-inverse');
      expect(classes).toContain('border-transparent');
    } finally {
      wrapper.unmount();
    }
  });
});

// =============================================================================
// Regression & Edge-Case Verification for 3 External Button Contrast Fixes
// (MessageCard.vue, AppShell.vue, ThreadListPane.vue) + Whole-App Sweep
// =============================================================================

describe('AG-19 External Button Contrast Fixes & Whole-App Contrast Audit', () => {
  it('FIX #1 (P1): MessageCard.vue inline editor "적용" button uses bg-action-primary + text-fg-inverse (not text-fg-primary)', async () => {
    const msg = makeMessage();
    const preset: ApprovePreset = {
      id: 'p-1',
      from_mode: 'plan',
      to_mode: 'dev',
      comment: '기본 지시어',
      auto_apply: true,
      updated_at: '2026-12-22T00:00:00Z',
    };

    // Case A: Adding directive from scratch -> open editor -> check "적용" button
    const wAdd = mount(MessageCard, {
      props: { message: msg, actionPendingId: null, sessions: [], presets: [] },
    });
    try {
      assertNoContrastTokenMismatch(wAdd.findAll('button'), 'MessageCard(initial)');
      const addBtn = wAdd.findAll('button').find((b) => b.text().includes('운영자 지시어 추가'));
      expect(addBtn).toBeDefined();
      await addBtn!.trigger('click');

      const applyBtn = wAdd.findAll('button').find((b) => b.text().trim() === '적용');
      expect(applyBtn).toBeDefined();
      const applyClasses = getClassList(applyBtn!.element);
      expect(applyClasses).toContain('bg-action-primary');
      expect(applyClasses).toContain('text-fg-inverse');
      expect(applyClasses).not.toContain('text-fg-primary');
      expect(applyClasses).not.toContain('text-fg-on-accent');
      assertNoContrastTokenMismatch(wAdd.findAll('button'), 'MessageCard(add-editor)');
    } finally {
      wAdd.unmount();
    }

    // Case B: Editing prefilled preset directive -> open editor -> check "적용" button
    const wEdit = mount(MessageCard, {
      props: { message: msg, actionPendingId: null, sessions: [], presets: [preset] },
    });
    try {
      const editBtn = wEdit.findAll('button').find((b) => b.text().trim() === '편집');
      expect(editBtn).toBeDefined();
      await editBtn!.trigger('click');

      const applyBtn = wEdit.findAll('button').find((b) => b.text().trim() === '적용');
      expect(applyBtn).toBeDefined();
      const applyClasses = getClassList(applyBtn!.element);
      expect(applyClasses).toContain('bg-action-primary');
      expect(applyClasses).toContain('text-fg-inverse');
      expect(applyClasses).not.toContain('text-fg-primary');
      assertNoContrastTokenMismatch(wEdit.findAll('button'), 'MessageCard(edit-editor)');
    } finally {
      wEdit.unmount();
    }
  });

  it('FIX #2 (P2): AppShell.vue active Strict HITL button uses bg-action-danger + text-fg-on-accent (not text-fg-inverse)', async () => {
    const wrapper = mount(AppShell, {
      props: {
        overview: makeOverview(),
        connectionState: 'connected',
        notificationPermission: 'default',
        trustPolicy: makeTrustPolicy({ strict_hitl: true }),
        theme: 'dark',
      },
    });
    try {
      const strictBtn = wrapper.findAll('button').find((b) => b.text().includes('Strict HITL'));
      expect(strictBtn).toBeDefined();
      const classes = getClassList(strictBtn!.element);
      expect(classes).toContain('bg-action-danger');
      expect(classes).toContain('text-fg-on-accent');
      expect(classes).not.toContain('text-fg-inverse');
      assertNoContrastTokenMismatch(wrapper.findAll('button'), 'AppShell(strict_hitl=true)');

      // Arm unlock confirmation ("해제 확인") and verify contrast on armed state too
      const hotlBtn = wrapper.findAll('button').find((b) => /\bHOTL\b/.test(b.text()));
      expect(hotlBtn).toBeDefined();
      await hotlBtn!.trigger('click');
      assertNoContrastTokenMismatch(wrapper.findAll('button'), 'AppShell(armed-unlock)');

      // Switch to strict_hitl=false (HOTL active) and verify no stale danger classes remain
      await wrapper.setProps({ trustPolicy: makeTrustPolicy({ strict_hitl: false }) });
      const strictInactive = wrapper.findAll('button').find((b) => b.text().includes('Strict HITL'));
      expect(strictInactive).toBeDefined();
      expect(getClassList(strictInactive!.element)).not.toContain('bg-action-danger');
      assertNoContrastTokenMismatch(wrapper.findAll('button'), 'AppShell(strict_hitl=false)');
    } finally {
      wrapper.unmount();
    }
  });

  it('FIX #3 (P2): ThreadListPane.vue CTA buttons in BOTH open box and pending box use text-fg-on-accent for blocked and text-fg-inverse for non-blocked, with clean reactive switching', async () => {
    const blockedThread = makeThreadSummary({
      root_id: 'r-blocked',
      subject: '차단된 스레드',
      pipeline: {
        attention_level: 'blocked',
        attention_reason: '에스컬레이션 판단 필요',
        has_escalation: true,
        focus_stage: 'human',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'blocked', deny_count: 2 },
          { mode: 'human', state: 'blocked' },
        ],
      },
    });
    const waitThread = makeThreadSummary({
      root_id: 'r-wait',
      subject: '승인 대기 스레드',
      pipeline: {
        attention_level: 'wait',
        attention_reason: 'DEV 전달 승인 대기',
        focus_stage: 'dev',
        stages: [
          { mode: 'plan', state: 'passed' },
          { mode: 'dev', state: 'paused' },
        ],
      },
    });

    for (const viewTitle of ['진행 중', '승인 대기']) {
      const wrapper = mount(ThreadListPane, {
        props: {
          viewTitle,
          threads: [blockedThread, waitThread],
          loading: false,
          modeFilter: '',
        },
      });
      try {
        const allButtons = wrapper.findAll('button');
        assertNoContrastTokenMismatch(allButtons, `ThreadListPane(${viewTitle})`);

        const blockedCta = allButtons.find((b) => getClassList(b.element).includes('bg-action-danger'));
        expect(blockedCta, `${viewTitle} must render blocked CTA with bg-action-danger`).toBeDefined();
        const blockedClasses = getClassList(blockedCta!.element);
        expect(blockedClasses).toContain('hover:bg-action-danger-hover');
        expect(blockedClasses).toContain('text-fg-on-accent');
        expect(blockedClasses).not.toContain('text-fg-inverse');

        const waitCta = allButtons.find((b) => getClassList(b.element).includes('bg-action-primary'));
        expect(waitCta, `${viewTitle} must render non-blocked CTA with bg-action-primary`).toBeDefined();
        const waitClasses = getClassList(waitCta!.element);
        expect(waitClasses).toContain('hover:bg-action-primary-hover');
        expect(waitClasses).toContain('text-fg-inverse');
        expect(waitClasses).not.toContain('text-fg-on-accent');
        expect(waitClasses).not.toContain('text-fg-primary');

        // Reactive transition: demote blockedThread to wait -> CTA swaps to bg-action-primary + text-fg-inverse cleanly
        await wrapper.setProps({
          threads: [
            {
              ...blockedThread,
              pipeline: {
                attention_level: 'wait',
                attention_reason: '일반 승인 대기',
                has_escalation: false,
                focus_stage: 'dev',
                stages: [{ mode: 'dev', state: 'paused' }],
              },
            },
          ],
        });
        assertNoContrastTokenMismatch(wrapper.findAll('button'), `ThreadListPane(${viewTitle}-after-demote)`);
        expect(
          wrapper.findAll('button').some((b) => getClassList(b.element).includes('bg-action-danger')),
        ).toBe(false);
      } finally {
        wrapper.unmount();
      }
    }
  });

  it('WHOLE-APP AUDIT: all remaining interactive panes/modals/drawers have zero button contrast token mismatches', () => {
    const msg = makeMessage();
    const thread: ThreadDetailResponse = {
      root_id: 'root-btn-int',
      subject: 'Button contrast integration check',
      thread_status: 'open',
      board_path: '.guard/board/root-btn-int.md',
      board_markdown: '',
      git_diff_stat: { available: false },
      sender_violations: {},
      messages: [msg],
    };
    const session: SessionView = {
      id: 'dev-01',
      mode: 'DEV',
      state: 'BLOCKED',
      pid: 1001,
      workspace: '/ws',
      violation_count: 2,
      created_at: '2026-12-22T00:00:00Z',
      updated_at: '2026-12-22T00:00:00Z',
      events: [],
    };
    const stage: PipelineStageNode = {
      mode: 'dev',
      state: 'blocked',
      session_id: 'dev-01',
      deny_count: 1,
      guardrails: [
        { kind: 'deterministic', category: 'policy', label: '정책', status: 'violated', detail: 'DENY 1건', rule_name: 'r1' },
      ],
    };
    const workflow: WorkflowPolicyResponse = {
      workspace_root: '/ws',
      source: 'db',
      version: 1,
      preset_id: 'standard-4mode',
      yaml_drift: false,
      effective: { strict_transitions: true, allowed_transitions: [], final_report: {} },
      has_yaml_base: false,
      presets: [],
      available_modes: ['plan', 'dev', 'test', 'review'],
      recent_deny_count: 0,
    };
    const semantics: ModeSemanticsResponse = {
      workspace_root: '/ws',
      source: 'db',
      version: 1,
      yaml_drift: false,
      effective: { modes: {} },
      has_yaml_base: false,
      presets: [],
      available_modes: ['plan', 'dev', 'test', 'review'],
      workflow_conflicts: [],
    };

    const cases: Array<{ name: string; mountFn: () => ReturnType<typeof mount> }> = [
      {
        name: 'DecisionSummaryCard',
        mountFn: () =>
          mount(DecisionSummaryCard, {
            props: { thread, targetMessage: msg, sessions: [], presets: [], actionPendingId: null },
          }),
      },
      {
        name: 'ThreadDetailPane',
        mountFn: () =>
          mount(ThreadDetailPane, {
            props: { thread, loading: false, actionPendingId: null, error: null, sessions: [], presets: [] },
          }),
      },
      {
        name: 'ApproveModal',
        mountFn: () =>
          mount(ApproveModal, {
            props: { open: true, targetMessage: msg, sessions: [], presets: [], submitting: false },
            global: { stubs: { Teleport: true } },
          }),
      },
      {
        name: 'SessionDetailPane',
        mountFn: () => mount(SessionDetailPane, { props: { session, loading: false, error: null } }),
      },
      {
        name: 'AddVaultModal',
        mountFn: () =>
          mount(AddVaultModal, {
            props: { open: true, submitting: false },
            global: { stubs: { Teleport: true } },
          }),
      },
      {
        name: 'PolicyCatalogPane',
        mountFn: () =>
          mount(PolicyCatalogPane, {
            props: {
              policies: { workspace_root: '/ws', policy_source: 'guard-policy.yaml', rules: [] },
              activeMode: 'dev',
              loading: false,
              error: null,
            },
          }),
      },
      {
        name: 'WorkflowGuardPane',
        mountFn: () =>
          mount(WorkflowGuardPane, {
            props: { workflow, revisions: [], audits: [] },
          }),
      },
      {
        name: 'ModeSemanticsPane',
        mountFn: () =>
          mount(ModeSemanticsPane, {
            props: { semantics, revisions: [] },
          }),
      },
      {
        name: 'SidebarPane',
        mountFn: () =>
          mount(SidebarPane, {
            props: {
              overview: makeOverview(),
              activeView: 'thread_list',
              boxFilter: 'open',
              selectedSessionId: null,
              sessions: [session],
            },
          }),
      },
      {
        name: 'StageInspector',
        mountFn: () => mount(StageInspector, { props: { stage, threadStatus: 'open' } }),
      },
      {
        name: 'EventLogDrawer',
        mountFn: () =>
          mount(EventLogDrawer, {
            props: { open: true, logs: [], totalCount: 0, levelFilter: 'all', categoryFilter: 'all' },
            global: { stubs: { Teleport: true } },
          }),
      },
      {
        name: 'VaultSwitcher',
        mountFn: () =>
          mount(VaultSwitcher, {
            props: {
              vaults: [
                {
                  id: 'v1',
                  name: 'guard',
                  path: '/ws',
                  source: 'default',
                  pinned: false,
                  is_default: true,
                  removable: false,
                  active_sessions: 1,
                  blocked_sessions: 0,
                  pending_approval_count: 0,
                },
              ],
              activeVaultId: 'v1',
            },
          }),
      },
    ];

    for (const tc of cases) {
      const wrapper = tc.mountFn();
      try {
        assertNoContrastTokenMismatch(wrapper.findAll('button'), tc.name);
      } finally {
        wrapper.unmount();
      }
    }
  });
});
