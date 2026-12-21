<script setup lang="ts">
import { computed } from 'vue';
import type {
  PipelineGraphEmits,
  PipelineGraphProps,
} from '../../contract/components';
import type { PipelineStageNode, PipelineStageState } from '../../contract/schema';

const props = withDefaults(defineProps<PipelineGraphProps>(), {
  focusedStage: null,
  compact: false,
  interactive: true,
});

const emit = defineEmits<PipelineGraphEmits>();

const isDense = computed<boolean>(() => props.compact || props.stages.length > 5);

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
  const modeLabel = stage.mode.toUpperCase();
  const base = `${modeLabel} 단계 · ${stateDescription(stage.state)}`;
  if (stage.reason) {
    return `${base} (${stage.reason})`;
  }
  return base;
}

function chipClasses(stage: PipelineStageNode): string {
  const focused =
    props.focusedStage !== null &&
    props.focusedStage.toLowerCase() === stage.mode.toLowerCase();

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

function connectorClass(prevStage: PipelineStageNode): string {
  const widthClass = isDense.value ? 'w-2' : 'w-3';
  const colorClass =
    prevStage.state === 'passed'
      ? 'bg-pipeline-connector-passed'
      : 'bg-pipeline-connector';
  return `${widthClass} ${colorClass}`;
}

function handleClick(stage: PipelineStageNode): void {
  if (!props.interactive) {
    return;
  }
  emit('selectStage', stage.mode);
}
</script>

<template>
  <div
    class="flex flex-wrap items-center gap-y-1.5"
    role="list"
    aria-label="파이프라인 단계"
  >
    <template
      v-for="(stage, idx) in stages"
      :key="stage.mode"
    >
      <span
        v-if="idx > 0"
        aria-hidden="true"
        class="h-0.5 shrink-0"
        :class="connectorClass(stages[idx - 1]!)"
      />
      <button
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
