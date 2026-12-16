<script setup lang="ts">
import { computed } from 'vue';
import { ArrowRight, MessageSquare } from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  ThreadListPaneEmits,
  ThreadListPaneProps,
} from '../../contract/components';
import type { ThreadSummary } from '../../contract/schema';
import {
  formatNodeLabel,
  formatNodeTooltip,
} from '../../utils/format';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<ThreadListPaneProps>();

const emit = defineEmits<ThreadListPaneEmits>();

const resolvedModes = computed(() => props.labelModes ?? DEFAULT_LABEL_MODES);

function routingTargetClass(thread: ThreadSummary): string {
  if (thread.has_pending_approval) {
    return 'text-status-wait';
  }
  if (thread.thread_status === 'closed') {
    return 'text-fg-secondary';
  }
  return 'text-status-info';
}
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="flex items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-3">
      <h2 class="truncate text-page-title font-semibold text-fg-primary">
        {{ viewTitle }}
      </h2>
      <span class="shrink-0 font-mono text-meta text-fg-muted">
        {{ threads.length }}
      </span>
    </div>

    <div class="flex flex-wrap items-center gap-1.5 border-b border-border-subtle bg-surface px-4 py-2">
      <button
        type="button"
        class="rounded-badge border px-2.5 py-0.5 font-mono text-code font-medium transition-colors"
        :class="
          modeFilter === ''
            ? 'border-status-info-border bg-status-info-bg text-status-info'
            : 'border-border-subtle bg-canvas text-fg-secondary hover:border-border-strong hover:text-fg-primary'
        "
        @click="emit('selectModeFilter', '')"
      >
        전체
      </button>
      <button
        v-for="mode in resolvedModes"
        :key="mode"
        type="button"
        class="rounded-badge border px-2.5 py-0.5 font-mono text-code font-medium uppercase transition-colors"
        :class="
          modeFilter.toLowerCase() === mode.toLowerCase()
            ? 'border-status-info-border bg-status-info-bg text-status-info'
            : 'border-border-subtle bg-canvas text-fg-secondary hover:border-border-strong hover:text-fg-primary'
        "
        @click="emit('selectModeFilter', mode)"
      >
        {{ mode.toUpperCase() }}
      </button>
    </div>

    <div
      v-if="loading && threads.length === 0"
      class="p-4 text-meta text-fg-muted"
    >
      스레드 목록을 불러오는 중...
    </div>

    <EmptyState
      v-else-if="threads.length === 0"
      title="표시할 스레드가 없습니다"
      description="필터를 변경하거나 CLI(guard handoff send)로 새 Handoff를 발행해 보세요."
    />

    <div
      v-else
      class="flex flex-col divide-y divide-border-subtle"
    >
      <button
        v-for="thread in threads"
        :key="thread.root_id"
        type="button"
        class="flex items-center gap-3 px-4 py-2.5 text-left transition-colors"
        :class="
          selectedRootId === thread.root_id
            ? 'bg-surface-active'
            : 'hover:bg-surface-hover'
        "
        @click="emit('selectThread', thread.root_id)"
      >
        <div class="w-20 shrink-0">
          <StatusBadge
            v-if="thread.has_pending_approval"
            label="승인 대기"
            tone="wait"
          />
          <StatusBadge
            v-else-if="thread.thread_status === 'closed'"
            label="종료됨"
            tone="idle"
          />
          <StatusBadge
            v-else
            label="진행 중"
            tone="info"
          />
        </div>

        <span class="inline-flex w-36 shrink-0 items-center justify-center gap-1.5 rounded-badge border border-border-subtle bg-canvas px-2.5 py-0.5 font-mono text-code font-semibold sm:w-40">
          <span
            class="truncate text-fg-secondary"
            :title="formatNodeTooltip(thread.latest_from)"
          >
            {{ formatNodeLabel(thread.latest_from) }}
          </span>
          <ArrowRight class="h-3 w-3 shrink-0 text-fg-muted" />
          <span
            class="truncate"
            :class="routingTargetClass(thread)"
            :title="formatNodeTooltip(thread.latest_to)"
          >
            {{ formatNodeLabel(thread.latest_to) }}
          </span>
        </span>

        <p class="min-w-0 flex-1 truncate text-body font-medium text-fg-primary">
          {{ thread.subject }}
        </p>

        <span class="flex shrink-0 items-center gap-1 font-mono text-code text-fg-muted">
          <MessageSquare class="h-3 w-3" />
          <span>{{ thread.message_count }}</span>
        </span>

        <span class="hidden shrink-0 font-mono text-code text-fg-muted md:inline">
          {{ thread.root_id }}
        </span>
      </button>
    </div>
  </div>
</template>
