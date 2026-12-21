<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  AlertTriangle,
  ArrowRight,
  Lock,
  Plus,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Zap,
} from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  PolicyCatalogPaneEmits,
  PolicyCatalogPaneProps,
  PolicyCatalogTab,
} from '../../contract/components';
import type {
  AutoApproveRuleView,
  PolicyRuleView,
  UpdateTrustPolicyRequest,
} from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import ModeSemanticsPane from './ModeSemanticsPane.vue';
import WorkflowGuardPane from './WorkflowGuardPane.vue';

const props = defineProps<PolicyCatalogPaneProps>();

const emit = defineEmits<PolicyCatalogPaneEmits>();

function resolveInitialTab(): PolicyCatalogTab {
  if (props.highlightRuleName?.trim()) {
    return 'rules';
  }
  if (props.initialFocusSection) {
    return props.initialFocusSection;
  }
  if (props.workflow !== undefined) {
    return 'workflow';
  }
  if (props.semantics !== undefined) {
    return 'semantics';
  }
  if (props.trustPolicy !== undefined) {
    return 'trust';
  }
  return 'rules';
}

const activeTab = ref<PolicyCatalogTab>(resolveInitialTab());

watch(
  () => props.initialFocusSection,
  (next) => {
    if (next) {
      activeTab.value = next;
    }
  },
);

watch(
  () => props.highlightRuleName,
  (next) => {
    if (next?.trim()) {
      activeTab.value = 'rules';
    }
  },
);

const workflowTabLabel = computed<string>(() => {
  const wf = props.workflow;
  if (wf && wf.version > 0) {
    return `워크플로우 가드 (v${wf.version})`;
  }
  return '워크플로우 가드';
});

const semanticsTabLabel = computed<string>(() => {
  const count = Object.keys(props.semantics?.effective.modes ?? {}).length;
  return count > 0 ? `모드 시맨틱 (${count})` : '모드 시맨틱';
});

const rulesTabLabel = computed<string>(() => {
  const count = props.policies?.rules.length ?? 0;
  return count > 0 ? `접근 규칙 (${count})` : '접근 규칙';
});

const newRuleFrom = ref<string>('dev');
const newRuleTo = ref<string>('test');
const newRuleType = ref<string>('');
const maxAutoHopsDraft = ref<number>(6);

watch(
  () => props.trustPolicy?.effective.max_auto_hops,
  (val) => {
    if (typeof val === 'number' && val > 0) {
      maxAutoHopsDraft.value = val;
    }
  },
  { immediate: true },
);

const resolvedModes = computed<string[]>(() => {
  const seen = new Set<string>();
  const modes: string[] = [];
  const base = props.labelModes ?? DEFAULT_LABEL_MODES;
  for (const m of base) {
    const norm = m.trim().toLowerCase();
    if (norm && !seen.has(norm)) {
      seen.add(norm);
      modes.push(norm);
    }
  }
  if (props.policies?.rules) {
    for (const rule of props.policies.rules) {
      const norm = rule.mode.trim().toLowerCase();
      if (norm && norm !== 'all' && !seen.has(norm)) {
        seen.add(norm);
        modes.push(norm);
      }
    }
  }
  const activeNorm = props.activeMode.trim().toLowerCase();
  if (activeNorm && activeNorm !== 'all' && !seen.has(activeNorm)) {
    seen.add(activeNorm);
    modes.push(activeNorm);
  }
  return modes;
});

const trustAvailableModes = computed<string[]>(() => {
  const src = props.trustPolicy?.available_modes ?? resolvedModes.value;
  const seen = new Set<string>();
  const out: string[] = [];
  for (const m of src) {
    const norm = m.trim().toLowerCase();
    if (norm && norm !== 'all' && norm !== 'qa' && norm !== 'human' && norm !== 'user' && !seen.has(norm)) {
      seen.add(norm);
      out.push(norm);
    }
  }
  return out;
});

const isStrictHitl = computed<boolean>(() => Boolean(props.trustPolicy?.strict_hitl));

const effectiveRules = computed<AutoApproveRuleView[]>(
  () => props.trustPolicy?.effective.auto_approve_rules ?? [],
);

const requireManualIfScopeLock = computed<boolean>(
  () => props.trustPolicy?.effective.require_manual_if_scope_lock ?? true,
);

function buildTrustUpdateRequest(patch: Partial<UpdateTrustPolicyRequest>): UpdateTrustPolicyRequest {
  const tp = props.trustPolicy;
  return {
    strict_hitl: patch.strict_hitl ?? Boolean(tp?.strict_hitl),
    default_approval: patch.default_approval ?? tp?.effective.default_approval ?? 'manual',
    auto_approve_rules: patch.auto_approve_rules ?? [...effectiveRules.value],
    require_manual_if_scope_lock:
      patch.require_manual_if_scope_lock ?? requireManualIfScopeLock.value,
    max_auto_hops: patch.max_auto_hops ?? (tp?.effective.max_auto_hops || 6),
  };
}

function handleToggleStrictHitl(): void {
  if (!props.trustPolicy || props.savingTrustPolicy) {
    return;
  }
  const nextStrict = !props.trustPolicy.strict_hitl;
  if (nextStrict) {
    emit(
      'updateTrustPolicy',
      buildTrustUpdateRequest({
        strict_hitl: true,
        auto_approve_rules: [...effectiveRules.value],
      }),
    );
    return;
  }
  emit(
    'updateTrustPolicy',
    buildTrustUpdateRequest({
      strict_hitl: false,
      default_approval: '',
      auto_approve_rules: [],
    }),
  );
}

function handleToggleRequireManualScopeLock(): void {
  if (!props.trustPolicy || props.savingTrustPolicy || isStrictHitl.value) {
    return;
  }
  emit(
    'updateTrustPolicy',
    buildTrustUpdateRequest({
      require_manual_if_scope_lock: !requireManualIfScopeLock.value,
    }),
  );
}

function handleSaveMaxAutoHops(): void {
  if (!props.trustPolicy || props.savingTrustPolicy || isStrictHitl.value) {
    return;
  }
  const clamped = Math.max(1, Math.min(100, Math.floor(Number(maxAutoHopsDraft.value) || 6)));
  maxAutoHopsDraft.value = clamped;
  emit('updateTrustPolicy', buildTrustUpdateRequest({ max_auto_hops: clamped }));
}

function handleAddRule(): void {
  if (!props.trustPolicy || props.savingTrustPolicy || isStrictHitl.value) {
    return;
  }
  const from = newRuleFrom.value.trim().toLowerCase();
  const to = newRuleTo.value.trim().toLowerCase();
  const type = newRuleType.value.trim().toLowerCase();
  if (!from && !to && !type) {
    return;
  }
  if (to === 'human' || to === 'user') {
    return;
  }
  const candidate: AutoApproveRuleView = {
    ...(from ? { from } : {}),
    ...(to ? { to } : {}),
    ...(type ? { type } : {}),
  };
  const exists = effectiveRules.value.some(
    (r) =>
      (r.from ?? '') === (candidate.from ?? '') &&
      (r.to ?? '') === (candidate.to ?? '') &&
      (r.type ?? '') === (candidate.type ?? ''),
  );
  if (exists) {
    return;
  }
  emit(
    'updateTrustPolicy',
    buildTrustUpdateRequest({
      auto_approve_rules: [...effectiveRules.value, candidate],
    }),
  );
}

function handleRemoveRule(index: number): void {
  if (!props.trustPolicy || props.savingTrustPolicy || isStrictHitl.value) {
    return;
  }
  const next = effectiveRules.value.filter((_, idx) => idx !== index);
  emit(
    'updateTrustPolicy',
    buildTrustUpdateRequest({
      auto_approve_rules: next,
    }),
  );
}

function ruleMatchesMode(rule: PolicyRuleView, mode: string): boolean {
  const rm = rule.mode.trim().toLowerCase();
  if (rm === '' || rm === 'all') {
    return true;
  }
  return rm === mode.trim().toLowerCase();
}

function ruleCountForMode(mode: string): number {
  if (!props.policies) {
    return 0;
  }
  return props.policies.rules.filter((rule) => ruleMatchesMode(rule, mode)).length;
}

const filteredRules = computed<PolicyRuleView[]>(() => {
  if (!props.policies) {
    return [];
  }
  return props.policies.rules.filter((rule) => ruleMatchesMode(rule, props.activeMode));
});

const isMissingHighlightedRule = computed<boolean>(() => {
  const target = props.highlightRuleName?.trim();
  if (!target || !props.policies) {
    return false;
  }
  return !props.policies.rules.some((rule) => rule.name === target);
});

function isHighlighted(rule: PolicyRuleView): boolean {
  const target = props.highlightRuleName?.trim();
  return Boolean(target && rule.name === target);
}
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-3">
      <div class="flex items-center gap-2">
        <ShieldCheck class="h-5 w-5 text-status-info" />
        <h2 class="text-page-title font-semibold text-fg-primary">
          가드레일 정책
        </h2>
      </div>
      <span
        v-if="policies?.policy_source"
        class="rounded-control border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-fg-secondary"
      >
        {{ policies.policy_source }}
      </span>
    </div>

    <div
      role="tablist"
      aria-label="가드레일 정책 카테고리"
      class="flex flex-wrap items-center gap-1 border-b border-border-subtle bg-surface px-4 pt-2"
    >
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'workflow'"
        class="cursor-pointer rounded-t-control border-b-2 px-3.5 py-2 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          activeTab === 'workflow'
            ? 'border-fg-primary bg-canvas text-fg-primary font-semibold'
            : 'border-transparent text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'workflow'"
      >
        {{ workflowTabLabel }}
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'semantics'"
        class="cursor-pointer rounded-t-control border-b-2 px-3.5 py-2 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          activeTab === 'semantics'
            ? 'border-fg-primary bg-canvas text-fg-primary font-semibold'
            : 'border-transparent text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'semantics'"
      >
        {{ semanticsTabLabel }}
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'trust'"
        class="cursor-pointer rounded-t-control border-b-2 px-3.5 py-2 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          activeTab === 'trust'
            ? 'border-fg-primary bg-canvas text-fg-primary font-semibold'
            : 'border-transparent text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'trust'"
      >
        승인 모드 (HITL/HOTL)
      </button>
      <button
        type="button"
        role="tab"
        :aria-selected="activeTab === 'rules'"
        class="cursor-pointer rounded-t-control border-b-2 px-3.5 py-2 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          activeTab === 'rules'
            ? 'border-fg-primary bg-canvas text-fg-primary font-semibold'
            : 'border-transparent text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'rules'"
      >
        {{ rulesTabLabel }}
      </button>
    </div>

    <div
      v-if="activeTab === 'workflow'"
      role="tabpanel"
      class="flex-1"
    >
      <WorkflowGuardPane
        v-if="workflow !== undefined"
        :workflow="workflow ?? null"
        :revisions="workflowRevisions ?? []"
        :audits="workflowAudits ?? []"
        :simulation-result="workflowSimulation ?? null"
        :exported-y-a-m-l="workflowExportedYAML ?? null"
        :threads="threads ?? []"
        :loading="workflowLoading"
        :saving="workflowSaving"
        :simulating="workflowSimulating"
        :error="workflowError"
        @save-workflow="emit('saveWorkflow', $event)"
        @apply-preset="emit('applyWorkflowPreset', $event)"
        @reset-workflow-to-y-a-m-l="emit('resetWorkflowToYAML')"
        @import-workflow-from-y-a-m-l="emit('importWorkflowFromYAML', $event)"
        @export-workflow-y-a-m-l="emit('exportWorkflowYAML')"
        @simulate-workflow="emit('simulateWorkflow', $event)"
        @rollback-workflow="emit('rollbackWorkflow', $event)"
        @refresh-audits="emit('refreshWorkflowAudits', $event)"
        @refresh-revisions="emit('refreshWorkflowRevisions')"
      />
      <EmptyState
        v-else
        title="워크플로우 가드 정보가 없습니다"
        description="워크스페이스의 워크플로우 가드 설정을 불러오지 못했습니다."
      />
    </div>

    <div
      v-else-if="activeTab === 'semantics'"
      role="tabpanel"
      class="flex-1"
    >
      <ModeSemanticsPane
        v-if="semantics !== undefined"
        :semantics="semantics ?? null"
        :revisions="semanticsRevisions ?? []"
        :preview="semanticsPreview ?? null"
        :exported-y-a-m-l="semanticsExportedYAML ?? null"
        :loading="semanticsLoading"
        :saving="semanticsSaving"
        :previewing="semanticsPreviewing"
        :error="semanticsError"
        @save-semantics="emit('saveSemantics', $event)"
        @apply-preset="emit('applySemanticsPreset', $event)"
        @reset-semantics-to-y-a-m-l="emit('resetSemanticsToYAML')"
        @import-semantics-from-y-a-m-l="emit('importSemanticsFromYAML', $event)"
        @export-semantics-y-a-m-l="emit('exportSemanticsYAML')"
        @preview-semantics="emit('previewSemantics', $event)"
        @rollback-semantics="emit('rollbackSemantics', $event)"
        @refresh-revisions="emit('refreshSemanticsRevisions')"
      />
      <EmptyState
        v-else
        title="모드 시맨틱 정보가 없습니다"
        description="워크스페이스의 모드 시맨틱 설정을 불러오지 못했습니다."
      />
    </div>

    <div
      v-else-if="activeTab === 'trust'"
      role="tabpanel"
      class="flex-1"
    >
      <section
        v-if="trustPolicy"
        class="border-b border-border-subtle bg-surface px-5 py-4"
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2">
            <Zap
              v-if="!isStrictHitl && effectiveRules.length > 0"
              class="h-4 w-4 text-status-active"
            />
            <ShieldAlert
              v-else-if="isStrictHitl"
              class="h-4 w-4 text-status-blocked"
            />
            <Lock
              v-else
              class="h-4 w-4 text-status-info"
            />
            <h3 class="text-section-title font-semibold text-fg-primary">
              핸드오프 자동 승인 제어 (HITL ↔ HOTL)
            </h3>
            <StatusBadge
              :label="trustPolicy.has_override ? '런타임 오버라이드' : 'YAML 기본값'"
              :tone="trustPolicy.has_override ? 'info' : 'idle'"
            />
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <ActionButton
              :variant="isStrictHitl ? 'danger' : 'ghost'"
              :loading="Boolean(savingTrustPolicy)"
              @click="handleToggleStrictHitl"
            >
              <ShieldAlert class="h-3.5 w-3.5" />
              <span>{{ isStrictHitl ? 'Strict HITL 활성 (해제)' : 'Strict HITL 전환' }}</span>
            </ActionButton>
            <ActionButton
              v-if="trustPolicy.has_override"
              variant="ghost"
              :disabled="Boolean(savingTrustPolicy)"
              @click="emit('resetTrustPolicyOverride')"
            >
              <RotateCcw class="h-3.5 w-3.5" />
              <span>YAML 기본값 복원</span>
            </ActionButton>
          </div>
        </div>

        <p
          v-if="isStrictHitl"
          class="mt-3 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
        >
          Strict HITL이 활성화되어 모든 경로의 자동 승인이 잠금 상태입니다. 모든 핸드오프가 승인 대기함으로 전달됩니다.
        </p>

        <div
          class="mt-3 flex flex-col gap-3 rounded-panel border border-border-subtle bg-canvas p-3.5"
          :class="isStrictHitl ? 'opacity-60' : ''"
        >
          <div class="flex flex-wrap items-center justify-between gap-3">
            <label class="flex cursor-pointer items-center gap-2 text-meta text-fg-primary">
              <input
                type="checkbox"
                :checked="requireManualIfScopeLock"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                class="rounded-control border border-border-strong"
                @change="handleToggleRequireManualScopeLock"
              >
              <span>Scope Lock 대상 티켓은 항상 수동 승인 유지 (RequireManualIfScopeLock)</span>
            </label>

            <div class="flex items-center gap-2">
              <label
                for="max-auto-hops-input"
                class="text-meta text-fg-secondary"
              >
                연속 자동 승인 상한 (MaxAutoHops)
              </label>
              <input
                id="max-auto-hops-input"
                v-model.number="maxAutoHopsDraft"
                type="number"
                min="1"
                max="100"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                class="w-16 rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              >
              <ActionButton
                variant="ghost"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                @click="handleSaveMaxAutoHops"
              >
                <span>적용</span>
              </ActionButton>
            </div>
          </div>

          <div
            v-if="requireManualIfScopeLock && !isStrictHitl"
            class="flex items-center gap-2 rounded-control border border-status-wait-border bg-status-wait-bg px-2.5 py-1.5 text-meta text-status-wait"
          >
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>
              활성 시 Targets가 포함된 <code class="font-mono">→ dev</code> (task/fix) 티켓은 자동 승인 규칙이 있어도 수동 승인으로 유지됩니다.
            </span>
          </div>

          <div class="flex flex-col gap-2">
            <span class="text-meta font-medium text-fg-secondary">
              경로별 자동 승인 규칙 ({{ effectiveRules.length }}건 · <code class="font-mono">--to human</code>은 항상 수동 승인)
            </span>

            <div
              v-if="effectiveRules.length > 0"
              class="flex flex-wrap gap-2"
            >
              <div
                v-for="(rule, idx) in effectiveRules"
                :key="`${rule.from ?? '*'}-${rule.to ?? '*'}-${rule.type ?? '*'}-${idx}`"
                class="inline-flex items-center gap-1.5 rounded-control border border-status-active-border bg-status-active-bg px-2.5 py-1 font-mono text-code text-status-active"
              >
                <span>{{ (rule.from || '*').toUpperCase() }}</span>
                <ArrowRight class="h-3 w-3" />
                <span>{{ (rule.to || '*').toUpperCase() }}</span>
                <span
                  v-if="rule.type"
                  class="rounded-badge border border-status-active-border bg-canvas px-1.5 py-0.5 text-meta"
                >
                  {{ rule.type }}
                </span>
                <button
                  type="button"
                  class="rounded-control p-0.5 text-status-active transition-colors hover:bg-surface-hover hover:text-status-blocked disabled:opacity-50"
                  :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                  aria-label="자동 승인 규칙 삭제"
                  @click="handleRemoveRule(idx)"
                >
                  <Trash2 class="h-3 w-3" />
                </button>
              </div>
            </div>
            <p
              v-else
              class="text-meta text-fg-muted"
            >
              등록된 자동 승인 규칙이 없습니다 (현재 모든 경로 수동 승인).
            </p>

            <div class="flex flex-wrap items-center gap-2 pt-1">
              <select
                v-model="newRuleFrom"
                aria-label="발신 모드"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              >
                <option value="">
                  FROM: *
                </option>
                <option
                  v-for="m in trustAvailableModes"
                  :key="`from-${m}`"
                  :value="m"
                >
                  {{ m.toUpperCase() }}
                </option>
              </select>

              <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />

              <select
                v-model="newRuleTo"
                aria-label="수신 모드"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              >
                <option value="">
                  TO: *
                </option>
                <option
                  v-for="m in trustAvailableModes"
                  :key="`to-${m}`"
                  :value="m"
                >
                  {{ m.toUpperCase() }}
                </option>
              </select>

              <select
                v-model="newRuleType"
                aria-label="티켓 타입 필터"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              >
                <option value="">
                  TYPE: 전체
                </option>
                <option value="task">
                  task
                </option>
                <option value="verify">
                  verify
                </option>
                <option value="fix">
                  fix
                </option>
                <option value="review">
                  review
                </option>
                <option value="reply">
                  reply
                </option>
              </select>

              <ActionButton
                variant="primary"
                :disabled="isStrictHitl || Boolean(savingTrustPolicy)"
                @click="handleAddRule"
              >
                <Plus class="h-3.5 w-3.5" />
                <span>규칙 추가</span>
              </ActionButton>
            </div>
          </div>
        </div>
      </section>
      <EmptyState
        v-else
        title="승인 모드 설정이 없습니다"
        description="핸드오프 자동 승인 정책을 불러오지 못했습니다."
      />
    </div>

    <div
      v-else
      role="tabpanel"
      class="flex flex-1 flex-col"
    >
      <div class="flex flex-wrap items-center gap-1.5 border-b border-border-subtle bg-surface px-4 py-2">
        <button
          v-for="mode in resolvedModes"
          :key="mode"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-control px-3 py-1.5 font-mono text-code font-medium uppercase transition-colors"
          :class="
            activeMode.toLowerCase() === mode.toLowerCase()
              ? 'bg-surface-active text-fg-primary'
              : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
          "
          @click="emit('selectMode', mode)"
        >
          <span>{{ mode.toUpperCase() }}</span>
          <span class="text-fg-muted">{{ ruleCountForMode(mode) }}</span>
        </button>
      </div>

      <div
        v-if="error"
        class="mx-5 mt-4 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ error }}
      </div>

      <div
        v-if="policies?.warnings && policies.warnings.length > 0"
        class="mx-5 mt-4 flex flex-col gap-1 rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
      >
        <p
          v-for="warn in policies.warnings"
          :key="warn"
        >
          {{ warn }}
        </p>
      </div>

      <div
        v-if="isMissingHighlightedRule"
        class="mx-5 mt-4 flex items-center gap-2 rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
      >
        <AlertTriangle class="h-4 w-4 shrink-0" />
        <span>
          내장 보호 규칙이거나 guard-policy.yaml에 정의되지 않은 규칙입니다:
          <code class="font-mono font-semibold">{{ highlightRuleName }}</code>
        </span>
      </div>

      <div
        v-if="loading && !policies"
        class="p-6 text-body text-fg-secondary"
      >
        가드레일 정책을 불러오는 중...
      </div>

      <EmptyState
        v-else-if="filteredRules.length === 0"
        title="적용된 정책 규칙이 없습니다"
        description="선택한 모드에 해당하는 guard-policy.yaml 규칙이 없거나 정책 파일이 비어 있습니다."
      />

      <div
        v-else
        class="flex flex-col gap-3 p-5"
      >
        <div class="flex flex-wrap items-center justify-between gap-2 text-meta text-fg-secondary">
          <span>
            <strong class="font-mono text-fg-primary">{{ activeMode.toUpperCase() }}</strong>
            모드 적용 규칙 ({{ filteredRules.length }}건)
          </span>
          <span
            v-if="policies?.workspace_root"
            class="font-mono text-code text-fg-muted"
          >
            {{ policies.workspace_root }}
          </span>
        </div>

        <article
          v-for="rule in filteredRules"
          :key="`${rule.name}-${rule.mode}-${rule.type}`"
          class="rounded-panel border p-4 transition-colors"
          :class="
            isHighlighted(rule)
              ? 'border-status-wait bg-status-wait-bg ring-1 ring-status-wait-border'
              : 'border-border-subtle bg-surface'
          "
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-mono text-section-title font-semibold text-fg-primary">
              {{ rule.name }}
            </span>
            <div class="flex items-center gap-1.5">
              <StatusBadge
                :label="rule.mode || 'ALL'"
                tone="info"
              />
              <StatusBadge
                :label="rule.type"
                tone="idle"
              />
            </div>
          </div>

          <p
            v-if="rule.message"
            class="mt-2 text-body text-fg-secondary"
          >
            {{ rule.message }}
          </p>

          <div
            v-if="rule.patterns && rule.patterns.length > 0"
            class="mt-3 flex flex-col gap-1"
          >
            <span class="text-meta font-medium text-fg-muted">차단 패턴</span>
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="pat in rule.patterns"
                :key="pat"
                class="rounded-control border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-fg-secondary"
              >
                {{ pat }}
              </span>
            </div>
          </div>

          <div
            v-if="rule.exclude_patterns && rule.exclude_patterns.length > 0"
            class="mt-2.5 flex flex-col gap-1"
          >
            <span class="text-meta font-medium text-fg-muted">예외 패턴</span>
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="pat in rule.exclude_patterns"
                :key="pat"
                class="rounded-control border border-status-active-border bg-status-active-bg px-2 py-0.5 font-mono text-code text-status-active"
              >
                {{ pat }}
              </span>
            </div>
          </div>
        </article>
      </div>
    </div>
  </div>
</template>
