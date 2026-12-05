<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { ArrowRight, MessageSquare } from 'lucide-vue-next';
import type {
  ThreadListPaneEmits,
  ThreadListPaneProps,
} from '../../contract/components';
import type { SessionView } from '../../contract/schema';
import {
  formatElapsed,
  formatNodeLabel,
  formatNodeTooltip,
  isSessionWorking,
} from '../../utils/format';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';

defineProps<ThreadListPaneProps>();

const emit = defineEmits<ThreadListPaneEmits>();

const nowMs = ref(Date.now());
let elapsedTimer: ReturnType<typeof setInterval> | undefined;

onMounted(() => {
  elapsedTimer = setInterval(() => {
    nowMs.value = Date.now();
  }, 1000);
});

onBeforeUnmount(() => {
  if (elapsedTimer !== undefined) {
    clearInterval(elapsedTimer);
    elapsedTimer = undefined;
  }
});

function isSessionBlocked(sess: SessionView): boolean {
  return sess.violation_count > 0 || sess.state.toUpperCase() === 'BLOCKED';
}

function hasHotlAttentionState(sess: SessionView): boolean {
  const st = sess.state.toUpperCase();
  return st === 'WAIT' || st === 'BLOCKED';
}

function sessionDotClass(sess: SessionView): string {
  if (isSessionBlocked(sess)) {
    return 'bg-status-blocked';
  }
  if (isSessionWorking(sess)) {
    return 'bg-status-active animate-pulse';
  }
  return 'bg-status-idle';
}

function sessionActivityDetail(sess: SessionView): string {
  const tool = sess.current_tool?.trim() ?? '';
  const elapsed = formatElapsed(sess.last_activity_at ?? sess.updated_at, nowMs.value);
  if (tool && elapsed) {
    return `${tool} · ${elapsed}`;
  }
  if (tool) {
    return tool;
  }
  return elapsed;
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

    <div
      v-if="activeSessions && activeSessions.length > 0"
      class="flex flex-wrap items-center gap-2 border-b border-border-subtle bg-surface px-4 py-2"
    >
      <button
        v-for="sess in activeSessions"
        :key="sess.id"
        type="button"
        class="flex items-center gap-2 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-left transition-colors hover:border-border-strong hover:bg-surface-hover"
        @click="emit('selectSession', sess.id)"
      >
        <span
          class="h-2 w-2 shrink-0 rounded-badge"
          :class="sessionDotClass(sess)"
        />
        <span class="font-mono text-code font-semibold text-fg-primary">
          {{ sess.mode.toUpperCase() }}({{ sess.id.slice(0, 8) }})
        </span>
        <span
          v-if="hasHotlAttentionState(sess)"
          class="font-mono text-code font-semibold"
          :class="
            sess.state.toUpperCase() === 'BLOCKED'
              ? 'text-status-blocked'
              : 'text-status-wait'
          "
        >
          {{ sess.state }}
        </span>
        <span
          v-if="isSessionWorking(sess)"
          class="font-mono text-code font-medium text-status-active"
        >
          WORKING<template v-if="sessionActivityDetail(sess)"> ({{ sessionActivityDetail(sess) }})</template>
        </span>
        <span
          v-else
          class="font-mono text-code text-status-idle"
        >
          IDLE
        </span>
        <span
          v-if="sess.violation_count > 0"
          class="font-mono text-code font-semibold text-status-blocked"
        >
          DENY {{ sess.violation_count }}
        </span>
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
        class="flex items-center gap-3 px-4 py-2.5 text-left transition-colors"
        :class="
          selectedRootId === thread.root_id
            ? 'bg-surface-active'
            : 'hover:bg-surface-hover'
        "
        @click="emit('selectThread', thread.root_id)"
      >
        <div class="shrink-0">
          <StatusBadge
            v-if="thread.has_pending_approval"
            label="승인 대기"
            tone="wait"
          />
          <StatusBadge
            v-else-if="thread.thread_status === 'closed'"
            label="종료"
            tone="idle"
          />
          <StatusBadge
            v-else
            label="진행 중"
            tone="info"
          />
        </div>

        <p class="min-w-0 flex-1 truncate text-body font-medium text-fg-primary">
          {{ thread.subject }}
        </p>

        <span class="hidden shrink-0 items-center gap-1 font-mono text-code text-fg-secondary sm:flex">
          <span :title="formatNodeTooltip(thread.latest_from)">
            {{ formatNodeLabel(thread.latest_from) }}
          </span>
          <ArrowRight class="h-3 w-3 shrink-0 text-fg-muted" />
          <span :title="formatNodeTooltip(thread.latest_to)">
            {{ formatNodeLabel(thread.latest_to) }}
          </span>
        </span>

        <span class="flex shrink-0 items-center gap-1 font-mono text-code text-fg-muted">
          <MessageSquare class="h-3 w-3" />
          <span>{{ thread.message_count }}</span>
        </span>

        <span class="shrink-0 font-mono text-code text-fg-muted">
          {{ thread.root_id }}
        </span>
      </button>
    </div>
  </div>
</template>
