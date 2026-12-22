<script setup lang="ts">
import { computed, watch } from 'vue';
import type {
  PipelineGraphEmits,
  PipelineGraphProps,
} from '../../contract/components';
import type { PipelineStageNode, PipelineStageState } from '../../contract/schema';

const props = withDefaults(defineProps<PipelineGraphProps>(), {
  focusedStage: null,
  focusedStepId: null,
  totalSteps: undefined,
  maxVisibleSteps: undefined,
  attentionLevel: undefined,
  compact: false,
  interactive: true,
});

const emit = defineEmits<PipelineGraphEmits>();

const stepElMap = new Map<string, HTMLElement>();

const visibleStages = computed<PipelineStageNode[]>(() => {
  if (props.maxVisibleSteps && props.maxVisibleSteps > 0 && props.stages.length > props.maxVisibleSteps) {
    return props.stages.slice(-props.maxVisibleSteps);
  }
  return props.stages;
});

const hiddenCount = computed<number>(() =>
  Math.max(0, (props.totalSteps ?? props.stages.length) - visibleStages.value.length),
);

const hasHiddenAttention = computed<boolean>(() => {
  if (hiddenCount.value <= 0) {
    return false;
  }
  if (!props.attentionLevel || props.attentionLevel === 'none') {
    return false;
  }
  if (!props.focusedStepId) {
    return false;
  }
  return !visibleStages.value.some((s) => s.step_id === props.focusedStepId);
});

const isDense = computed<boolean>(() => props.compact || visibleStages.value.length > 5);

const isScrollableTrail = computed<boolean>(() => !props.maxVisibleSteps);

function stageKey(stage: PipelineStageNode, idx: number): string {
  return stage.step_id || `${stage.mode}-${idx}`;
}

function setStepEl(key: string, el: unknown): void {
  if (el instanceof HTMLElement) {
    stepElMap.set(key, el);
  } else {
    stepElMap.delete(key);
  }
}

function isStageFocused(stage: PipelineStageNode): boolean {
  if (props.focusedStepId) {
    return Boolean(stage.step_id && stage.step_id === props.focusedStepId);
  }
  if (props.focusedStage !== null && props.focusedStage !== undefined) {
    return props.focusedStage.toLowerCase() === stage.mode.toLowerCase();
  }
  return false;
}

function scrollFocusedOrLatestIntoView(): void {
  if (!isScrollableTrail.value || visibleStages.value.length === 0) {
    return;
  }
  let targetKey: string | null = null;
  for (let i = 0; i < visibleStages.value.length; i += 1) {
    const stage = visibleStages.value[i]!;
    if (isStageFocused(stage)) {
      targetKey = stageKey(stage, i);
      break;
    }
  }
  if (!targetKey) {
    const lastIdx = visibleStages.value.length - 1;
    targetKey = stageKey(visibleStages.value[lastIdx]!, lastIdx);
  }
  const el = stepElMap.get(targetKey);
  if (el && typeof el.scrollIntoView === 'function') {
    el.scrollIntoView({ inline: 'nearest', block: 'nearest' });
  }
}

watch(
  () => [props.focusedStepId, props.focusedStage, visibleStages.value.length] as const,
  () => {
    scrollFocusedOrLatestIntoView();
  },
  { flush: 'post', immediate: true },
);

function stageIcon(stage: PipelineStageNode): string {
  switch (stage.state) {
    case 'passed':
      return '✓';
    case 'running':
      return '●';
    case 'paused':
      return '⏸';
    case 'invalidated':
      return '↺';
    case 'blocked':
      return stage.mode.toLowerCase() === 'human' ? '!' : '✕';
    case 'idle':
    default:
      return '○';
  }
}

function stateDescription(state: PipelineStageState): string {
  switch (state) {
    case 'passed':
      return '통과';
    case 'running':
      return '진행 중';
    case 'paused':
      return '승인 대기';
    case 'invalidated':
      return '무효화됨';
    case 'blocked':
      return '차단됨';
    case 'idle':
    default:
      return '대기';
  }
}

function stageAriaLabel(stage: PipelineStageNode): string {
  const stepPrefix = stage.step_index ? `#${stage.step_index} ` : '';
  const modeLabel = stage.mode.toUpperCase();
  const base = `${stepPrefix}${modeLabel} 단계 · ${stateDescription(stage.state)}`;
  if (stage.reason) {
    return `${base} (${stage.reason})`;
  }
  return base;
}

function hiddenBadgeClasses(): string {
  const sizeClass = isDense.value ? 'px-2 py-0.5' : 'px-2.5 py-1';
  if (hasHiddenAttention.value) {
    if (props.attentionLevel === 'blocked') {
      return `${sizeClass} border-status-blocked-border bg-status-blocked-bg text-status-blocked font-semibold`;
    }
    return `${sizeClass} border-status-wait-border bg-status-wait-bg text-status-wait font-semibold`;
  }
  return `${sizeClass} border-border-subtle bg-surface-subtle text-fg-muted hover:border-border-strong hover:text-fg-primary`;
}

function hiddenBadgeLabel(): string {
  if (hasHiddenAttention.value) {
    if (props.attentionLevel === 'blocked') {
      return `! +${hiddenCount.value}`;
    }
    return `⏸ +${hiddenCount.value}`;
  }
  return `+${hiddenCount.value}`;
}

function hiddenBadgeTitle(): string {
  if (hasHiddenAttention.value) {
    return `이전 ${hiddenCount.value}개 단계 중 확인 필요 항목 있음`;
  }
  return `이전 ${hiddenCount.value}개 단계 보기`;
}

function chipClasses(stage: PipelineStageNode): string {
  const focused = isStageFocused(stage);

  const sizeClass = isDense.value ? 'px-2 py-0.5 gap-1' : 'px-2.5 py-1 gap-1.5';
  const focusRing = focused ? 'ring-2 ring-focus-ring ring-offset-1' : '';
  const cursorClass = props.interactive
    ? 'cursor-pointer hover:brightness-95'
    : 'cursor-default';

  let stateClass = 'border-border-subtle bg-canvas text-fg-muted opacity-75';
  switch (stage.state) {
    case 'passed':
      stateClass = 'border-step-passed-border bg-step-passed-bg text-fg-secondary';
      break;
    case 'running':
      stateClass = 'border-status-info-border bg-status-info-bg text-status-info font-medium';
      break;
    case 'paused':
      stateClass = 'border-status-wait-border bg-status-wait-bg text-status-wait font-semibold';
      break;
    case 'invalidated':
      stateClass = 'border-dashed border-status-wait-border bg-status-wait-bg text-status-wait font-medium';
      break;
    case 'blocked':
      stateClass = 'border-status-blocked-border bg-status-blocked-bg text-status-blocked font-semibold';
      break;
    case 'idle':
    default:
      stateClass = 'border-border-subtle bg-canvas text-fg-muted opacity-75';
      break;
  }

  return `${sizeClass} ${stateClass} ${focusRing} ${cursorClass}`;
}

function iconClasses(stage: PipelineStageNode): string {
  switch (stage.state) {
    case 'passed':
      return 'text-status-active font-bold';
    case 'running':
      return 'text-status-info animate-pulse';
    case 'paused':
    case 'invalidated':
      return 'text-status-wait';
    case 'blocked':
      return 'text-status-blocked';
    case 'idle':
    default:
      return 'text-fg-muted';
  }
}

function connectorTextClass(prevStage?: PipelineStageNode): string {
  const spacing = isDense.value ? 'px-0.5' : 'px-1';
  const color = prevStage?.state === 'passed' ? 'text-fg-secondary' : 'text-fg-muted';
  return `${spacing} ${color}`;
}

function handleClick(stage: PipelineStageNode): void {
  if (!props.interactive) {
    return;
  }
  emit('selectStage', stage.step_id ?? stage.mode);
}
</script>

<template>
  <div
    :class="
      isScrollableTrail
        ? 'flex items-center overflow-x-auto pb-1'
        : 'flex flex-wrap items-center gap-y-1.5'
    "
    role="list"
    aria-label="파이프라인 단계"
  >
    <template v-if="hiddenCount > 0">
      <button
        type="button"
        class="inline-flex shrink-0 cursor-pointer items-center rounded-control border font-mono text-code transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus-ring"
        :class="hiddenBadgeClasses()"
        :title="hiddenBadgeTitle()"
        :aria-label="hiddenBadgeTitle()"
        @click.stop="emit('expandTrail')"
      >
        {{ hiddenBadgeLabel() }}
      </button>
      <span
        v-if="visibleStages.length > 0"
        aria-hidden="true"
        class="shrink-0 select-none font-mono text-code"
        :class="connectorTextClass()"
      >
        →
      </span>
    </template>

    <template
      v-for="(stage, idx) in visibleStages"
      :key="stageKey(stage, idx)"
    >
      <span
        v-if="idx > 0"
        aria-hidden="true"
        class="shrink-0 select-none font-mono text-code"
        :class="connectorTextClass(visibleStages[idx - 1])"
      >
        →
      </span>
      <button
        :ref="(el) => setStepEl(stageKey(stage, idx), el)"
        type="button"
        role="listitem"
        class="inline-flex shrink-0 items-center rounded-control border font-mono text-code transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus-ring"
        :class="chipClasses(stage)"
        :aria-label="stageAriaLabel(stage)"
        :title="stage.reason || stageAriaLabel(stage)"
        :disabled="!interactive"
        @click.stop="handleClick(stage)"
      >
        <span
          v-if="stage.step_index"
          class="text-fg-muted"
        >
          #{{ stage.step_index }}
        </span>
        <span
          aria-hidden="true"
          :class="iconClasses(stage)"
        >
          {{ stageIcon(stage) }}
        </span>
        <span class="uppercase tracking-wide">{{ stage.mode }}</span>
      </button>
    </template>
  </div>
</template>
