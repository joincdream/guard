<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Copy,
  Download,
  GitBranch,
  History,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  ShieldAlert,
  Trash2,
  Upload,
} from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  WorkflowGuardPaneEmits,
  WorkflowGuardPaneProps,
} from '../../contract/components';
import type {
  WorkflowGateRuleView,
  WorkflowPolicyView,
  WorkflowTransitionRuleView,
} from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<WorkflowGuardPaneProps>();
const emit = defineEmits<WorkflowGuardPaneEmits>();

const HANDOFF_TYPES = ['task', 'verify', 'fix', 'review', 'reply'] as const;

type GuardTab = 'matrix' | 'simulator' | 'history' | 'audit';
const activeTab = ref<GuardTab>('matrix');

const draftPolicy = ref<WorkflowPolicyView>({
  strict_transitions: false,
  allowed_transitions: [],
  final_report: {
    allowed_from: [],
    allow_escalation_from: [],
    required_gates: [],
  },
});
const changeNote = ref('');
const hasLocalEdits = ref(false);
const yamlCopied = ref(false);

// Simulator inputs
const simFrom = ref('test');
const simTo = ref('plan');
const simType = ref('review');
const simThreadId = ref('');
const simEscalate = ref(false);

// Audit filter
const auditDecision = ref('');

// Gate editor draft
const newGateName = ref('');
const newGateFrom = ref('test');
const newGateTo = ref('review');
const newGateTypes = ref<string[]>(['review']);
const newGateWhenParticipated = ref('');
const newGateInvalidators = ref('fix,task');
const newGateHint = ref('');

function clonePolicy(p: WorkflowPolicyView): WorkflowPolicyView {
  return {
    strict_transitions: Boolean(p.strict_transitions),
    allowed_transitions: (p.allowed_transitions ?? []).map((r) => ({
      from: r.from,
      to: [...(r.to ?? [])],
      types: r.types ? [...r.types] : undefined,
      hint: r.hint,
    })),
    final_report: {
      allowed_from: p.final_report?.allowed_from ? [...p.final_report.allowed_from] : [],
      allow_escalation_from: p.final_report?.allow_escalation_from
        ? [...p.final_report.allow_escalation_from]
        : [],
      required_gates: (p.final_report?.required_gates ?? []).map((g) => ({
        name: g.name,
        from: g.from,
        to: g.to,
        types: g.types ? [...g.types] : undefined,
        when_participated: g.when_participated ? [...g.when_participated] : undefined,
        invalidated_by_types: Array.isArray(g.invalidated_by_types)
          ? [...g.invalidated_by_types]
          : ['fix', 'task'],
        hint: g.hint,
      })),
    },
  };
}

watch(
  () => props.workflow?.effective,
  (next) => {
    if (next) {
      draftPolicy.value = clonePolicy(next);
      hasLocalEdits.value = false;
    }
  },
  { immediate: true, deep: true },
);

const availableModes = computed<string[]>(() => {
  const seen = new Set<string>();
  const out: string[] = [];
  const src = props.workflow?.available_modes?.length
    ? props.workflow.available_modes
    : DEFAULT_LABEL_MODES;
  for (const m of src) {
    const norm = m.trim().toLowerCase();
    if (norm && norm !== 'all' && norm !== 'qa' && norm !== 'human' && norm !== 'user' && !seen.has(norm)) {
      seen.add(norm);
      out.push(norm);
    }
  }
  return out;
});

const matrixTargets = computed<string[]>(() => [...availableModes.value, 'human']);

const sourceBadgeLabel = computed<string>(() => {
  const wf = props.workflow;
  if (!wf) {
    return 'OFF';
  }
  if (wf.source === 'db') {
    return `DB v${wf.version}`;
  }
  if (wf.source === 'yaml') {
    return 'YAML';
  }
  return 'OFF';
});

function isTransitionAllowed(fromMode: string, toMode: string): boolean {
  return draftPolicy.value.allowed_transitions.some(
    (r) =>
      r.from.toLowerCase() === fromMode.toLowerCase() &&
      r.to.some((t) => t.toLowerCase() === toMode.toLowerCase() || t === '*'),
  );
}

function transitionTypes(fromMode: string, toMode: string): string[] {
  const types = new Set<string>();
  let anyUnrestricted = false;
  for (const r of draftPolicy.value.allowed_transitions) {
    if (
      r.from.toLowerCase() === fromMode.toLowerCase() &&
      r.to.some((t) => t.toLowerCase() === toMode.toLowerCase() || t === '*')
    ) {
      if (!r.types || r.types.length === 0) {
        anyUnrestricted = true;
      } else {
        for (const t of r.types) {
          types.add(t.toLowerCase());
        }
      }
    }
  }
  if (anyUnrestricted) {
    return [];
  }
  return Array.from(types);
}

function toggleMatrixCell(fromMode: string, toMode: string): void {
  const nextRules: WorkflowTransitionRuleView[] = [];
  const exists = isTransitionAllowed(fromMode, toMode);

  for (const r of draftPolicy.value.allowed_transitions) {
    if (r.from.toLowerCase() !== fromMode.toLowerCase()) {
      nextRules.push(r);
      continue;
    }
    const filteredTo = r.to.filter((t) => t.toLowerCase() !== toMode.toLowerCase());
    if (exists) {
      if (filteredTo.length > 0) {
        nextRules.push({ ...r, to: filteredTo });
      }
    } else {
      nextRules.push(r);
    }
  }

  if (!exists) {
    nextRules.push({
      from: fromMode,
      to: [toMode],
    });
  }

  draftPolicy.value.allowed_transitions = nextRules;
  hasLocalEdits.value = true;
}

function isFinalReportAllowed(mode: string): boolean {
  const list = draftPolicy.value.final_report.allowed_from ?? [];
  return list.some((m) => m.toLowerCase() === mode.toLowerCase() || m === '*');
}

function toggleFinalReportMode(mode: string): void {
  const cur = draftPolicy.value.final_report.allowed_from ?? [];
  if (cur.some((m) => m.toLowerCase() === mode.toLowerCase())) {
    draftPolicy.value.final_report.allowed_from = cur.filter(
      (m) => m.toLowerCase() !== mode.toLowerCase(),
    );
  } else {
    draftPolicy.value.final_report.allowed_from = [...cur, mode];
  }
  hasLocalEdits.value = true;
}

function isEscalationAllAllowed(): boolean {
  const list = draftPolicy.value.final_report.allow_escalation_from ?? [];
  return list.length === 0 || list.includes('*');
}

function toggleEscalationWildcard(): void {
  if (isEscalationAllAllowed()) {
    draftPolicy.value.final_report.allow_escalation_from = [...availableModes.value];
  } else {
    draftPolicy.value.final_report.allow_escalation_from = ['*'];
  }
  hasLocalEdits.value = true;
}

function toggleNewGateType(t: string): void {
  if (newGateTypes.value.includes(t)) {
    newGateTypes.value = newGateTypes.value.filter((x) => x !== t);
  } else {
    newGateTypes.value = [...newGateTypes.value, t];
  }
}

function addGate(): void {
  const name = newGateName.value.trim();
  const from = newGateFrom.value.trim().toLowerCase();
  if (!name || !from) {
    return;
  }
  const existing = draftPolicy.value.final_report.required_gates ?? [];
  if (existing.some((g) => g.name.toLowerCase() === name.toLowerCase())) {
    return;
  }
  const whenParticipated = newGateWhenParticipated.value
    .split(',')
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
  const invalidators = newGateInvalidators.value
    .split(',')
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);

  const gate: WorkflowGateRuleView = {
    name,
    from,
    to: newGateTo.value.trim().toLowerCase() || undefined,
    types: newGateTypes.value.length > 0 ? [...newGateTypes.value] : undefined,
    when_participated: whenParticipated.length > 0 ? whenParticipated : undefined,
    invalidated_by_types: invalidators,
    hint: newGateHint.value.trim() || undefined,
  };
  draftPolicy.value.final_report.required_gates = [...existing, gate];
  newGateName.value = '';
  newGateWhenParticipated.value = '';
  newGateHint.value = '';
  hasLocalEdits.value = true;
}

function removeGate(index: number): void {
  const existing = draftPolicy.value.final_report.required_gates ?? [];
  draftPolicy.value.final_report.required_gates = existing.filter((_, idx) => idx !== index);
  hasLocalEdits.value = true;
}

function handleSaveWorkflow(): void {
  emit('saveWorkflow', {
    preset_id: 'custom',
    policy: clonePolicy(draftPolicy.value),
    note: changeNote.value.trim() || undefined,
  });
  changeNote.value = '';
  hasLocalEdits.value = false;
}

function handleApplyPreset(presetId: string): void {
  emit('applyPreset', {
    preset_id: presetId,
    note: `apply preset ${presetId}`,
  });
}

function handleSimulate(): void {
  emit('simulateWorkflow', {
    from_mode: simFrom.value,
    to_mode: simTo.value,
    type: simType.value,
    thread_id: simThreadId.value.trim() || undefined,
    escalate: simEscalate.value,
  });
}

function handleCopyExportedYAML(): void {
  const text = props.exportedYAML?.yaml;
  if (!text) {
    emit('exportWorkflowYAML');
    return;
  }
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    void navigator.clipboard.writeText(text).then(() => {
      yamlCopied.value = true;
      setTimeout(() => {
        yamlCopied.value = false;
      }, 2000);
    });
  }
}

function handleRefreshAudits(): void {
  emit('refreshAudits', auditDecision.value || undefined);
}
</script>

<template>
  <section
    class="border-b border-border-subtle bg-surface px-5 py-4"
    aria-label="워크플로우 가드 관리"
  >
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <GitBranch class="h-4 w-4 text-status-info" />
        <h3 class="text-section-title font-semibold text-fg-primary">
          워크플로우 가드 제어 (Workflow Guard)
        </h3>
        <StatusBadge
          :label="sourceBadgeLabel"
          :tone="workflow?.source === 'db' ? 'info' : 'idle'"
        />
        <StatusBadge
          v-if="workflow?.preset_id"
          :label="workflow.preset_id"
          tone="active"
        />
        <span
          v-if="(workflow?.recent_deny_count ?? 0) > 0"
          class="rounded-badge border border-status-blocked-border bg-status-blocked-bg px-2 py-0.5 font-mono text-code text-status-blocked"
        >
          24h DENY: {{ workflow?.recent_deny_count }}
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="handleApplyPreset('standard-4mode')"
        >
          <span>Standard</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="handleApplyPreset('strict-4mode')"
        >
          <span>Strict</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="handleApplyPreset('off')"
        >
          <span>Off</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving) || !workflow?.has_yaml_base"
          @click="emit('importWorkflowFromYAML')"
        >
          <Upload class="h-3.5 w-3.5" />
          <span>YAML 불러오기</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          @click="emit('exportWorkflowYAML')"
        >
          <Download class="h-3.5 w-3.5" />
          <span>YAML 내보내기</span>
        </ActionButton>
        <ActionButton
          v-if="workflow?.source === 'db'"
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="emit('resetWorkflowToYAML')"
        >
          <RotateCcw class="h-3.5 w-3.5" />
          <span>YAML 기본값 복원</span>
        </ActionButton>
      </div>
    </div>

    <div
      v-if="workflow?.yaml_drift"
      class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
    >
      <div class="flex items-center gap-2">
        <AlertTriangle class="h-4 w-4 shrink-0" />
        <span>guard-policy.yaml과 DB 정책이 다릅니다. 필요 시 [YAML 불러오기] 또는 [YAML 내보내기]로 동기화하세요.</span>
      </div>
    </div>

    <div
      v-if="error"
      class="mt-3 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="exportedYAML"
      class="mt-3 flex flex-col gap-2 rounded-panel border border-border-subtle bg-canvas p-3"
    >
      <div class="flex items-center justify-between gap-2">
        <span class="font-mono text-code text-fg-secondary">
          Exported YAML ({{ exportedYAML.source }} v{{ exportedYAML.version }})
        </span>
        <ActionButton
          variant="ghost"
          @click="handleCopyExportedYAML"
        >
          <Copy class="h-3.5 w-3.5" />
          <span>{{ yamlCopied ? '복사됨' : '복사' }}</span>
        </ActionButton>
      </div>
      <pre class="overflow-x-auto rounded-control border border-border-subtle bg-surface p-2.5 font-mono text-code text-fg-primary">{{ exportedYAML.yaml }}</pre>
    </div>

    <nav class="mt-3 flex flex-wrap items-center gap-1.5 border-b border-border-subtle pb-2">
      <button
        type="button"
        class="rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'matrix'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'matrix'"
      >
        전이 매트릭스 · 관문
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'simulator'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'simulator'"
      >
        <Play class="h-3 w-3" />
        <span>드라이런 시뮬레이터</span>
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'history'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'history'; emit('refreshRevisions')"
      >
        <History class="h-3 w-3" />
        <span>변경 이력 ({{ revisions.length }})</span>
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'audit'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'audit'; handleRefreshAudits()"
      >
        <ShieldAlert class="h-3 w-3" />
        <span>차단 감사 로그 ({{ audits.length }})</span>
      </button>
    </nav>

    <div
      v-if="activeTab === 'matrix'"
      class="mt-3 flex flex-col gap-4"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <label class="flex cursor-pointer items-center gap-2 text-meta text-fg-primary">
          <input
            v-model="draftPolicy.strict_transitions"
            type="checkbox"
            class="rounded-control border border-border-strong"
            @change="hasLocalEdits = true"
          >
          <span>엄격 모드 (strict_transitions: 규칙 미정의 발신 모드 차단)</span>
        </label>

        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="changeNote"
            type="text"
            placeholder="변경 메모 (선택)"
            class="rounded-control border border-border-strong bg-canvas px-2.5 py-1 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
          <ActionButton
            variant="primary"
            :loading="Boolean(saving)"
            :disabled="!hasLocalEdits && changeNote.trim() === ''"
            @click="handleSaveWorkflow"
          >
            <Save class="h-3.5 w-3.5" />
            <span>DB 저장</span>
          </ActionButton>
        </div>
      </div>

      <div class="overflow-x-auto rounded-panel border border-border-subtle bg-canvas">
        <table class="w-full border-collapse text-meta">
          <thead>
            <tr class="border-b border-border-subtle bg-surface">
              <th class="px-3 py-2 text-left font-mono text-code text-fg-secondary">
                FROM \ TO
              </th>
              <th
                v-for="toMode in matrixTargets"
                :key="`col-${toMode}`"
                class="px-3 py-2 text-center font-mono text-code uppercase text-fg-secondary"
              >
                {{ toMode }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="fromMode in availableModes"
              :key="`row-${fromMode}`"
              class="border-b border-border-subtle last:border-b-0"
            >
              <td class="px-3 py-2 font-mono text-code font-semibold uppercase text-fg-primary">
                {{ fromMode }}
              </td>
              <td
                v-for="toMode in matrixTargets"
                :key="`cell-${fromMode}-${toMode}`"
                class="px-2 py-2 text-center"
              >
                <button
                  type="button"
                  class="inline-flex cursor-pointer flex-col items-center justify-center rounded-control border px-2.5 py-1 font-mono text-code transition-colors"
                  :class="
                    isTransitionAllowed(fromMode, toMode)
                      ? 'border-status-active-border bg-status-active-bg text-status-active hover:bg-surface-hover'
                      : 'border-border-subtle bg-surface text-fg-muted hover:bg-surface-hover hover:text-fg-secondary'
                  "
                  @click="toggleMatrixCell(fromMode, toMode)"
                >
                  <span>{{ isTransitionAllowed(fromMode, toMode) ? 'ALLOW' : 'DENY' }}</span>
                  <span
                    v-if="isTransitionAllowed(fromMode, toMode) && transitionTypes(fromMode, toMode).length > 0"
                    class="font-sans text-meta"
                  >
                    {{ transitionTypes(fromMode, toMode).join('|') }}
                  </span>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-canvas p-3.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-meta font-semibold text-fg-primary">
            최종 보고 권한 (allowed_from) & 에스컬레이션
          </span>
          <label class="flex cursor-pointer items-center gap-1.5 text-meta text-fg-secondary">
            <input
              type="checkbox"
              :checked="isEscalationAllAllowed()"
              class="rounded-control border border-border-strong"
              @change="toggleEscalationWildcard"
            >
            <span>전 모드 --escalate 허용</span>
          </label>
        </div>

        <div class="flex flex-wrap gap-2">
          <button
            v-for="mode in availableModes"
            :key="`final-${mode}`"
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-badge border px-2.5 py-0.5 font-mono text-code uppercase transition-colors"
            :class="
              isFinalReportAllowed(mode)
                ? 'border-status-active-border bg-status-active-bg text-status-active'
                : 'border-border-subtle bg-surface text-fg-muted hover:text-fg-primary'
            "
            @click="toggleFinalReportMode(mode)"
          >
            <span>{{ mode }}</span>
          </button>
        </div>

        <div class="border-t border-border-subtle pt-3">
          <p class="mb-2 text-meta font-semibold text-fg-primary">
            필수 관문 (required_gates: {{ draftPolicy.final_report.required_gates?.length ?? 0 }})
          </p>
          <div
            v-if="draftPolicy.final_report.required_gates && draftPolicy.final_report.required_gates.length > 0"
            class="mb-3 flex flex-col gap-2"
          >
            <div
              v-for="(gate, idx) in draftPolicy.final_report.required_gates"
              :key="gate.name"
              class="flex flex-wrap items-center justify-between gap-2 rounded-control border border-border-subtle bg-surface px-3 py-2 text-meta"
            >
              <div class="flex flex-wrap items-center gap-2 font-mono text-code">
                <strong class="text-fg-primary">{{ gate.name }}</strong>
                <span class="inline-flex items-center gap-1 text-status-info">
                  {{ gate.from }}
                  <ArrowRight class="h-3 w-3" />
                  {{ gate.to || '*' }}
                </span>
                <span
                  v-if="gate.types && gate.types.length > 0"
                  class="rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 text-fg-secondary"
                >
                  types={{ gate.types.join('|') }}
                </span>
                <span
                  v-if="gate.when_participated && gate.when_participated.length > 0"
                  class="rounded-badge border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 text-status-wait"
                >
                  when={{ gate.when_participated.join('|') }}
                </span>
                <span class="rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 text-fg-muted">
                  invalidate={{ gate.invalidated_by_types.length > 0 ? gate.invalidated_by_types.join('|') : 'none' }}
                </span>
              </div>
              <button
                type="button"
                class="rounded-control p-1 text-fg-muted hover:bg-surface-hover hover:text-status-blocked"
                aria-label="관문 삭제"
                @click="removeGate(idx)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model="newGateName"
              type="text"
              placeholder="관문 이름 (예: qa-check)"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
            >
            <select
              v-model="newGateFrom"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
            >
              <option
                v-for="m in availableModes"
                :key="`gf-${m}`"
                :value="m"
              >
                {{ m }}
              </option>
            </select>
            <ArrowRight class="h-3 w-3 text-fg-muted" />
            <select
              v-model="newGateTo"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
            >
              <option value="">
                *
              </option>
              <option
                v-for="m in availableModes"
                :key="`gt-${m}`"
                :value="m"
              >
                {{ m }}
              </option>
            </select>
            <input
              v-model="newGateWhenParticipated"
              type="text"
              placeholder="when_participated (예: dev)"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
            >
            <input
              v-model="newGateInvalidators"
              type="text"
              placeholder="invalidated_by_types (fix,task)"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
            >
            <div class="flex flex-wrap items-center gap-1">
              <button
                v-for="t in HANDOFF_TYPES"
                :key="`gtp-${t}`"
                type="button"
                class="rounded-badge border px-1.5 py-0.5 font-mono text-code"
                :class="
                  newGateTypes.includes(t)
                    ? 'border-status-info-border bg-status-info-bg text-status-info'
                    : 'border-border-subtle bg-surface text-fg-muted'
                "
                @click="toggleNewGateType(t)"
              >
                {{ t }}
              </button>
            </div>
            <ActionButton
              variant="ghost"
              @click="addGate"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>관문 추가</span>
            </ActionButton>
          </div>
        </div>
      </div>
    </div>

    <div
      v-else-if="activeTab === 'simulator'"
      class="mt-3 flex flex-col gap-3 rounded-panel border border-border-subtle bg-canvas p-3.5"
    >
      <div class="flex flex-wrap items-center gap-2">
        <select
          v-model="simFrom"
          aria-label="시뮬레이션 발신 모드"
          class="rounded-control border border-border-strong bg-surface px-2.5 py-1 font-mono text-code text-fg-primary"
        >
          <option
            v-for="m in availableModes"
            :key="`sf-${m}`"
            :value="m"
          >
            {{ m.toUpperCase() }}
          </option>
        </select>
        <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
        <select
          v-model="simTo"
          aria-label="시뮬레이션 수신 모드"
          class="rounded-control border border-border-strong bg-surface px-2.5 py-1 font-mono text-code text-fg-primary"
        >
          <option
            v-for="m in matrixTargets"
            :key="`st-${m}`"
            :value="m"
          >
            {{ m.toUpperCase() }}
          </option>
        </select>
        <select
          v-model="simType"
          aria-label="시뮬레이션 티켓 타입"
          class="rounded-control border border-border-strong bg-surface px-2.5 py-1 font-mono text-code text-fg-primary"
        >
          <option
            v-for="t in HANDOFF_TYPES"
            :key="`styp-${t}`"
            :value="t"
          >
            {{ t }}
          </option>
        </select>
        <select
          v-model="simThreadId"
          aria-label="시뮬레이션 스레드"
          class="rounded-control border border-border-strong bg-surface px-2.5 py-1 font-mono text-code text-fg-primary"
        >
          <option value="">
            (스레드 미지정)
          </option>
          <option
            v-for="th in (threads ?? [])"
            :key="th.root_id"
            :value="th.root_id"
          >
            {{ th.root_id }}
          </option>
        </select>
        <label class="flex cursor-pointer items-center gap-1.5 text-meta text-fg-secondary">
          <input
            v-model="simEscalate"
            type="checkbox"
            class="rounded-control border border-border-strong"
          >
          <span>--escalate</span>
        </label>
        <ActionButton
          variant="primary"
          :loading="Boolean(simulating)"
          @click="handleSimulate"
        >
          <Play class="h-3.5 w-3.5" />
          <span>시뮬레이션</span>
        </ActionButton>
      </div>

      <div
        v-if="simulationResult"
        class="flex flex-col gap-2 rounded-control border p-3 text-meta"
        :class="
          simulationResult.allowed
            ? 'border-status-active-border bg-status-active-bg text-status-active'
            : 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
        "
      >
        <div class="flex flex-wrap items-center gap-2 font-mono text-code font-semibold">
          <CheckCircle2
            v-if="simulationResult.allowed"
            class="h-4 w-4"
          />
          <ShieldAlert
            v-else
            class="h-4 w-4"
          />
          <span>{{ simulationResult.allowed ? 'ALLOW' : 'DENY' }}</span>
          <span v-if="simulationResult.violation_code">[{{ simulationResult.violation_code }}]</span>
        </div>
        <p
          v-if="simulationResult.reason"
          class="text-fg-primary"
        >
          {{ simulationResult.reason }}
        </p>
        <p
          v-if="simulationResult.suggested_routes && simulationResult.suggested_routes.length > 0"
          class="font-mono text-code text-fg-secondary"
        >
          권장 경로: {{ simulationResult.suggested_routes.join(', ') }}
        </p>
      </div>
    </div>

    <div
      v-else-if="activeTab === 'history'"
      class="mt-3 flex flex-col gap-2"
    >
      <div class="flex justify-end">
        <ActionButton
          variant="ghost"
          @click="emit('refreshRevisions')"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          <span>새로고침</span>
        </ActionButton>
      </div>
      <div
        v-if="revisions.length === 0"
        class="rounded-control border border-border-subtle bg-canvas p-4 text-center text-meta text-fg-muted"
      >
        아직 저장된 워크플로우 변경 이력이 없습니다.
      </div>
      <div
        v-else
        class="overflow-x-auto rounded-panel border border-border-subtle bg-canvas"
      >
        <table class="w-full border-collapse text-meta">
          <thead>
            <tr class="border-b border-border-subtle bg-surface text-left font-mono text-code text-fg-secondary">
              <th class="px-3 py-2">
                버전
              </th>
              <th class="px-3 py-2">
                프리셋
              </th>
              <th class="px-3 py-2">
                작성자
              </th>
              <th class="px-3 py-2">
                메모
              </th>
              <th class="px-3 py-2">
                시각
              </th>
              <th class="px-3 py-2 text-right">
                작업
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="rev in revisions"
              :key="rev.version"
              class="border-b border-border-subtle last:border-b-0"
            >
              <td class="px-3 py-2 font-mono text-code font-semibold text-fg-primary">
                v{{ rev.version }}
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-secondary">
                {{ rev.preset_id }}
              </td>
              <td class="px-3 py-2 text-fg-secondary">
                {{ rev.actor }}
              </td>
              <td class="px-3 py-2 text-fg-primary">
                {{ rev.note || '-' }}
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-muted">
                {{ rev.created_at }}
              </td>
              <td class="px-3 py-2 text-right">
                <ActionButton
                  variant="ghost"
                  :disabled="Boolean(saving) || (workflow?.source === 'db' && workflow?.version === rev.version)"
                  @click="emit('rollbackWorkflow', { version: rev.version })"
                >
                  <RotateCcw class="h-3 w-3" />
                  <span>롤백</span>
                </ActionButton>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div
      v-else
      class="mt-3 flex flex-col gap-2"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <select
          v-model="auditDecision"
          aria-label="감사 로그 판정 필터"
          class="rounded-control border border-border-strong bg-canvas px-2.5 py-1 text-meta text-fg-primary"
          @change="handleRefreshAudits"
        >
          <option value="">
            전체 판정
          </option>
          <option value="deny">
            DENY만
          </option>
          <option value="allow">
            ALLOW만
          </option>
        </select>
        <ActionButton
          variant="ghost"
          @click="handleRefreshAudits"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          <span>새로고침</span>
        </ActionButton>
      </div>
      <div
        v-if="audits.length === 0"
        class="rounded-control border border-border-subtle bg-canvas p-4 text-center text-meta text-fg-muted"
      >
        기록된 워크플로우 감사 로그가 없습니다.
      </div>
      <div
        v-else
        class="overflow-x-auto rounded-panel border border-border-subtle bg-canvas"
      >
        <table class="w-full border-collapse text-meta">
          <thead>
            <tr class="border-b border-border-subtle bg-surface text-left font-mono text-code text-fg-secondary">
              <th class="px-3 py-2">
                판정
              </th>
              <th class="px-3 py-2">
                경로
              </th>
              <th class="px-3 py-2">
                타입
              </th>
              <th class="px-3 py-2">
                코드
              </th>
              <th class="px-3 py-2">
                사유
              </th>
              <th class="px-3 py-2">
                시각
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="entry in audits"
              :key="entry.id"
              class="border-b border-border-subtle last:border-b-0"
            >
              <td class="px-3 py-2">
                <StatusBadge
                  :label="entry.decision.toUpperCase()"
                  :tone="entry.decision === 'deny' ? 'blocked' : 'active'"
                />
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-primary">
                {{ entry.from_mode }} → {{ entry.to_mode }}
                <span
                  v-if="entry.escalate"
                  class="text-status-wait"
                >
                  (ESC)
                </span>
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-secondary">
                {{ entry.handoff_type }}
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-muted">
                {{ entry.violation_code || '-' }}
              </td>
              <td class="px-3 py-2 text-fg-primary">
                {{ entry.reason || '-' }}
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-muted">
                {{ entry.created_at }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </section>
</template>
