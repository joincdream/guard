<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { Terminal } from 'lucide-vue-next';
import type {
  SessionListPaneEmits,
  SessionListPaneProps,
} from '../../contract/components';
import type { SessionView } from '../../contract/schema';
import { formatElapsed, isSessionWorking } from '../../utils/format';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';

defineProps<SessionListPaneProps>();

const emit = defineEmits<SessionListPaneEmits>();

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

function isSessionPaused(sess: SessionView): boolean {
  return Boolean(sess.paused) || sess.state === 'PAUSED';
}

function sessionDotClass(sess: SessionView): string {
  if (isSessionPaused(sess)) {
    return 'bg-status-wait';
  }
  if (sess.violation_count > 0) {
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
        전체 세션
      </h2>
      <span class="shrink-0 font-mono text-meta text-fg-muted">
        {{ sessions.length }}
      </span>
    </div>

    <div
      v-if="loading && sessions.length === 0"
      class="p-4 text-meta text-fg-muted"
    >
      활성 세션 목록을 불러오는 중...
    </div>

    <EmptyState
      v-else-if="sessions.length === 0"
      title="실행 중인 활성 세션이 없습니다"
      description="터미널에서 'guard run --mode <plan|dev|test|review>' 명령으로 에이전트 세션을 시작하면 이곳에서 실시간 상태를 관제할 수 있습니다."
    />

    <div
      v-else
      class="grid grid-cols-1 gap-3 p-4 lg:grid-cols-2"
    >
      <div
        v-for="sess in sessions"
        :key="sess.id"
        role="button"
        tabindex="0"
        class="flex cursor-pointer flex-col gap-3 rounded-panel border bg-surface p-4 text-left transition-colors hover:border-border-strong hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          isSessionPaused(sess)
            ? 'border-status-wait-border'
            : sess.violation_count > 0
              ? 'border-status-blocked-border'
              : 'border-border-subtle'
        "
        @click="emit('selectSession', sess.id)"
        @keydown.enter.self.prevent="emit('selectSession', sess.id)"
        @keydown.space.self.prevent="emit('selectSession', sess.id)"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="flex min-w-0 items-center gap-2">
            <span
              class="h-2.5 w-2.5 shrink-0 rounded-badge"
              :class="sessionDotClass(sess)"
            />
            <span class="truncate font-mono text-section-title font-semibold text-fg-primary">
              {{ sess.mode.toUpperCase() }} · {{ sess.id.slice(0, 8) }}
            </span>
          </span>
          <div class="flex shrink-0 items-center gap-1.5">
            <StatusBadge
              v-if="isSessionPaused(sess)"
              label="PAUSED"
              tone="wait"
            />
            <StatusBadge
              v-if="sess.violation_count > 0"
              :label="`DENY ${sess.violation_count}`"
              tone="blocked"
            />
            <StatusBadge
              v-if="!isSessionPaused(sess)"
              :label="isSessionWorking(sess) ? 'WORKING' : 'IDLE'"
            />
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2 font-mono text-code">
          <template v-if="isSessionWorking(sess)">
            <span class="font-medium text-status-active">WORKING</span>
            <span
              v-if="sessionActivityDetail(sess)"
              class="truncate text-fg-secondary"
            >
              {{ sessionActivityDetail(sess) }}
            </span>
          </template>
          <template v-else>
            <span class="text-status-idle">IDLE</span>
            <span
              v-if="sess.last_activity_at || sess.updated_at"
              class="truncate text-fg-muted"
            >
              · {{ sess.last_activity_at ?? sess.updated_at }}
            </span>
          </template>
        </div>

        <p
          v-if="sess.active_task_summary"
          class="truncate text-body text-fg-primary"
          :title="sess.active_task_summary"
        >
          {{ sess.active_task_summary }}
        </p>

        <div class="flex flex-wrap items-center justify-between gap-2 border-t border-border-subtle pt-2 font-mono text-code text-fg-muted">
          <div class="flex items-center gap-3">
            <span>PID: {{ sess.pid }}</span>
            <span>로그 {{ sess.events.length }}건</span>
          </div>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-info-border bg-status-info-bg px-2 py-0.5 font-sans text-code font-medium text-status-info transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
            :aria-label="`${sess.mode.toUpperCase()} 터미널 열기`"
            @click.stop="emit('openTerminal', sess.id)"
            @keydown.enter.stop
            @keydown.space.stop
          >
            <Terminal class="h-3.5 w-3.5" />
            <span>터미널</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
