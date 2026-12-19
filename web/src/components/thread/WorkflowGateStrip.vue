<script setup lang="ts">
import { computed } from 'vue';
import {
  CheckCircle2,
  Circle,
  Lock,
  MinusCircle,
  RotateCcw,
  Unlock,
} from 'lucide-vue-next';
import type { WorkflowGateStripProps } from '../../contract/components';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<WorkflowGateStripProps>();

const visible = computed<boolean>(() => Boolean(props.workflowGates?.enabled));

const finalModesLabel = computed<string>(() => {
  const modes = props.workflowGates?.final_report_modes;
  if (!modes || modes.length === 0) {
    return 'PLAN';
  }
  return modes.map((m) => m.toUpperCase()).join('/');
});

const sourceLabel = computed<string>(() => {
  const wg = props.workflowGates;
  if (!wg) {
    return '';
  }
  if (wg.source === 'db') {
    return `DB v${wg.version}`;
  }
  if (wg.source === 'yaml') {
    return 'YAML';
  }
  return 'OFF';
});
</script>

<template>
  <section
    v-if="visible && workflowGates"
    class="flex flex-wrap items-center justify-between gap-2 rounded-panel border border-border-subtle bg-surface px-3.5 py-2.5"
    aria-label="워크플로우 관문 현황"
  >
    <div class="flex flex-wrap items-center gap-2">
      <StatusBadge
        :label="sourceLabel"
        tone="info"
      />
      <div
        v-for="gate in workflowGates.gates"
        :key="gate.name"
        class="inline-flex items-center gap-1.5 rounded-badge border px-2 py-0.5 font-mono text-code font-medium"
        :class="
          !gate.applicable
            ? 'border-status-idle-border bg-status-idle-bg text-status-idle'
            : gate.satisfied
              ? 'border-status-active-border bg-status-active-bg text-status-active'
              : gate.invalidated
                ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                : 'border-status-wait-border bg-status-wait-bg text-status-wait'
        "
        :title="gate.hint || `${gate.from} -> ${gate.to || '*'}`"
      >
        <MinusCircle
          v-if="!gate.applicable"
          class="h-3.5 w-3.5 shrink-0"
        />
        <CheckCircle2
          v-else-if="gate.satisfied"
          class="h-3.5 w-3.5 shrink-0"
        />
        <RotateCcw
          v-else-if="gate.invalidated"
          class="h-3.5 w-3.5 shrink-0"
        />
        <Circle
          v-else
          class="h-3.5 w-3.5 shrink-0"
        />
        <span>{{ gate.name }}</span>
        <span
          v-if="!gate.applicable"
          class="font-sans text-meta"
        >
          해당없음(비코드)
        </span>
        <span
          v-else-if="gate.invalidated"
          class="font-sans text-meta"
        >
          무효화
        </span>
      </div>
    </div>

    <div
      class="inline-flex items-center gap-1.5 rounded-badge border px-2.5 py-0.5 text-meta font-semibold"
      :class="
        workflowGates.all_satisfied
          ? 'border-status-active-border bg-status-active-bg text-status-active'
          : 'border-status-wait-border bg-status-wait-bg text-status-wait'
      "
    >
      <Unlock
        v-if="workflowGates.all_satisfied"
        class="h-3.5 w-3.5 shrink-0"
      />
      <Lock
        v-else
        class="h-3.5 w-3.5 shrink-0"
      />
      <span>
        {{
          workflowGates.all_satisfied
            ? `최종 보고 가능 (${finalModesLabel})`
            : `최종 보고 잠김 (${finalModesLabel})`
        }}
      </span>
    </div>
  </section>
</template>
