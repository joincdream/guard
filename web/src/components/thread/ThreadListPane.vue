<script setup lang="ts">
import { ArrowRight, MessageSquare } from 'lucide-vue-next';
import type { ThreadSummary } from '../../contract/schema';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';

defineProps<{
  threads: ThreadSummary[];
  selectedRootId: string | null;
  toModeFilter: string;
  loading: boolean;
}>();

const emit = defineEmits<{
  selectThread: [rootId: string];
  changeToMode: [mode: string];
}>();

const modes = ['', 'plan', 'dev', 'test', 'review'];

function formatNode(mode?: string, sessionId?: string): string {
  if (mode && sessionId) {
    return `${mode.toUpperCase()}(${sessionId.slice(0, 8)})`;
  }
  if (mode) {
    return mode.toUpperCase();
  }
  return sessionId ?? 'UNKNOWN';
}
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="flex items-center gap-1 border-b border-border-subtle px-3 py-2.5">
      <button
        v-for="mode in modes"
        :key="mode || 'all'"
        type="button"
        class="rounded-control px-2 py-1 font-mono text-code uppercase transition-colors"
        :class="
          toModeFilter === mode
            ? 'bg-surface-active font-semibold text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('changeToMode', mode)"
      >
        {{ mode || 'ALL' }}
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
      description="필터를 변경하거나 좌측 '새 메시지' 버튼으로 Handoff를 발행해 보세요."
    />

    <div
      v-else
      class="flex flex-col divide-y divide-border-subtle"
    >
      <button
        v-for="thread in threads"
        :key="thread.root_id"
        type="button"
        class="flex flex-col gap-1.5 px-3.5 py-3 text-left transition-colors"
        :class="
          selectedRootId === thread.root_id
            ? 'bg-surface-active'
            : 'hover:bg-surface-hover'
        "
        @click="emit('selectThread', thread.root_id)"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-1.5">
            <StatusBadge
              v-if="thread.has_pending_approval"
              label="pending_approval"
            />
            <StatusBadge
              v-else-if="thread.has_waiting_response"
              label="waiting_response"
            />
            <StatusBadge
              v-else
              :label="thread.latest_status"
            />
          </div>
          <span class="flex items-center gap-1 font-mono text-code text-fg-muted">
            <MessageSquare class="h-3 w-3" />
            <span>{{ thread.message_count }}</span>
          </span>
        </div>

        <p class="line-clamp-2 break-words text-section-title font-medium text-fg-primary">
          {{ thread.subject }}
        </p>

        <div class="flex items-center justify-between gap-2 font-mono text-code text-fg-secondary">
          <span class="flex min-w-0 items-center gap-1 truncate">
            <span>{{ formatNode(thread.latest_from.mode, thread.latest_from.session_id) }}</span>
            <ArrowRight class="h-3 w-3 shrink-0 text-fg-muted" />
            <span>{{ formatNode(thread.latest_to.mode, thread.latest_to.session_id) }}</span>
          </span>
          <span class="shrink-0 text-fg-muted">{{ thread.root_id }}</span>
        </div>
      </button>
    </div>
  </div>
</template>
