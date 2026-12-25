<script setup lang="ts">
import { computed } from 'vue';
import {
  Activity,
  Archive,
  Inbox,
  MailWarning,
  ShieldCheck,
  Terminal,
} from 'lucide-vue-next';
import type {
  SidebarBoxItem,
  SidebarPaneEmits,
  SidebarPaneProps,
} from '../../contract/components';
import type { SessionView } from '../../contract/schema';
import {
  buildSidebarSessionLabels,
  formatSessionTooltip,
  isSessionWorking,
} from '../../utils/format';

const props = defineProps<SidebarPaneProps>();

const emit = defineEmits<SidebarPaneEmits>();

const boxes: SidebarBoxItem[] = [
  { id: 'pending_approval', label: '승인 대기' },
  { id: 'open', label: '진행 중' },
  { id: 'closed', label: '종료됨' },
];

const isHandoffView = computed(
  () => props.activeView === 'thread_list' || props.activeView === 'thread_detail',
);

const sessionLabels = computed(() => buildSidebarSessionLabels(props.sessions));

function isSessionPaused(sess: SessionView): boolean {
  return Boolean(sess.paused) || sess.state === 'PAUSED';
}

function sessionDotClass(sess: SessionView): string {
  if (isSessionPaused(sess)) {
    return 'bg-status-wait';
  }
  if (isSessionWorking(sess)) {
    return 'bg-status-active animate-pulse';
  }
  return 'bg-status-idle';
}
</script>

<template>
  <div class="flex flex-col gap-5 p-3">
    <section class="flex flex-col gap-1">
      <h2 class="px-2 text-meta font-semibold uppercase tracking-wider text-fg-muted">
        핸드오프
      </h2>
      <button
        v-for="item in boxes"
        :key="item.id"
        type="button"
        class="flex items-center justify-between rounded-control px-2.5 py-2 text-body transition-colors"
        :class="
          isHandoffView && boxFilter === item.id
            ? 'bg-surface-active text-fg-primary font-medium'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('selectBox', item.id)"
      >
        <span class="flex items-center gap-2">
          <MailWarning
            v-if="item.id === 'pending_approval'"
            class="h-4 w-4 text-status-wait"
          />
          <Archive
            v-else-if="item.id === 'closed'"
            class="h-4 w-4 text-fg-muted"
          />
          <Inbox
            v-else
            class="h-4 w-4 text-status-info"
          />
          <span>{{ item.label }}</span>
        </span>
        <span
          v-if="item.id === 'pending_approval' && overview"
          class="font-mono text-meta"
          :class="overview.pending_approval_count > 0 ? 'font-semibold text-status-wait' : 'text-fg-secondary'"
        >
          {{ overview.pending_approval_count }}
        </span>
        <span
          v-else-if="item.id === 'open' && overview"
          class="font-mono text-meta text-fg-secondary"
        >
          {{ overview.active_threads_count }}
        </span>
        <span
          v-else-if="item.id === 'closed' && overview"
          class="font-mono text-meta text-fg-muted"
        >
          {{ overview.closed_threads_count }}
        </span>
      </button>
    </section>

    <section class="flex flex-col gap-1">
      <h2 class="px-2 text-meta font-semibold uppercase tracking-wider text-fg-muted">
        활성 세션
      </h2>
      <button
        type="button"
        class="flex items-center justify-between rounded-control px-2.5 py-2 text-body transition-colors"
        :class="
          activeView === 'session_list'
            ? 'bg-surface-active text-fg-primary font-medium'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('selectSessionOverview')"
      >
        <span class="flex items-center gap-2">
          <Activity class="h-4 w-4 text-status-active" />
          <span>전체 세션</span>
        </span>
        <span class="font-mono text-meta text-fg-secondary">
          {{ sessions.length }}
        </span>
      </button>

      <div
        v-if="sessions.length > 0"
        class="flex flex-col gap-0.5 pl-1"
      >
        <div
          v-for="sess in sessions"
          :key="sess.id"
          class="flex items-center gap-1 rounded-control transition-colors"
          :class="
            activeView === 'session_detail' && selectedSessionId === sess.id
              ? 'bg-surface-active text-fg-primary font-medium'
              : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
          "
        >
          <button
            type="button"
            class="flex min-w-0 flex-1 cursor-pointer items-center justify-between gap-2 px-2 py-1.5 text-left text-body focus-visible:outline-2 focus-visible:outline-focus-ring"
            :title="formatSessionTooltip(sess)"
            @click="emit('selectSession', sess.id)"
          >
            <span class="flex min-w-0 items-center gap-2">
              <span
                class="h-2 w-2 shrink-0 rounded-badge"
                :class="sessionDotClass(sess)"
              />
              <span class="truncate font-mono text-code">
                {{ sessionLabels.get(sess.id) ?? (sess.mode.trim().toUpperCase() || 'UNKNOWN') }}
              </span>
            </span>
            <span class="flex shrink-0 items-center gap-1.5 font-mono text-code">
              <span
                v-if="isSessionPaused(sess)"
                class="rounded-badge border border-status-wait-border bg-status-wait-bg px-1 py-0.5 text-meta font-semibold text-status-wait"
              >
                PAUSED
              </span>
              <span
                v-else-if="isSessionWorking(sess)"
                class="text-status-active"
              >
                WORKING
              </span>
              <span
                v-else
                class="text-status-idle"
              >
                IDLE
              </span>
            </span>
          </button>
          <button
            type="button"
            class="mr-1 shrink-0 cursor-pointer rounded-tag p-1 transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
            :class="
              activeTerminalSessionId === sess.id
                ? 'bg-status-info-bg text-status-info'
                : 'text-fg-muted hover:bg-surface hover:text-status-info'
            "
            :aria-label="`${sessionLabels.get(sess.id) ?? sess.mode.toUpperCase()} 터미널 열기`"
            :aria-pressed="activeTerminalSessionId === sess.id"
            :title="activeTerminalSessionId === sess.id ? '터미널 닫기' : '터미널 열기'"
            @click.stop="emit('openTerminal', sess.id)"
          >
            <Terminal class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
      <p
        v-else
        class="px-2.5 py-1 text-meta text-fg-muted"
      >
        실행 중인 세션 없음
      </p>
    </section>

    <section class="flex flex-col gap-1">
      <h2 class="px-2 text-meta font-semibold uppercase tracking-wider text-fg-muted">
        설정
      </h2>
      <button
        type="button"
        class="flex items-center justify-between rounded-control px-2.5 py-2 text-body transition-colors"
        :class="
          activeView === 'policy_catalog'
            ? 'bg-surface-active text-fg-primary font-medium'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('selectPolicies')"
      >
        <span class="flex items-center gap-2">
          <ShieldCheck class="h-4 w-4 text-status-info" />
          <span>가드레일 정책</span>
        </span>
        <span
          v-if="policyRuleCount !== undefined"
          class="font-mono text-meta text-fg-secondary"
        >
          {{ policyRuleCount }}
        </span>
      </button>
    </section>
  </div>
</template>
