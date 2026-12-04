<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  ChevronDown,
  ChevronRight,
  Inbox,
  MailCheck,
  MailWarning,
  Plus,
  Tag,
  Terminal,
} from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  SidebarBoxItem,
  SidebarPaneEmits,
  SidebarPaneProps,
} from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<SidebarPaneProps>();

const emit = defineEmits<SidebarPaneEmits>();

const boxes: SidebarBoxItem[] = [
  { id: 'all', label: '받은 편지함' },
  { id: 'pending_approval', label: '승인 대기' },
  { id: 'active', label: '진행 중' },
];

const resolvedLabelModes = computed(() => props.labelModes ?? DEFAULT_LABEL_MODES);
const sessionsExpanded = ref(true);
</script>

<template>
  <div class="flex flex-col gap-5 p-3">
    <ActionButton
      variant="primary"
      class="w-full"
      @click="emit('compose')"
    >
      <Plus class="h-4 w-4" />
      <span>새 메시지</span>
    </ActionButton>

    <section class="flex flex-col gap-1">
      <h2 class="px-2 text-meta font-semibold uppercase tracking-wider text-fg-muted">
        메일함
      </h2>
      <button
        v-for="item in boxes"
        :key="item.id"
        type="button"
        class="flex items-center justify-between rounded-control px-2.5 py-2 text-body transition-colors"
        :class="
          boxFilter === item.id && toModeFilter === '' && selectedSessionId === null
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
          <MailCheck
            v-else-if="item.id === 'active'"
            class="h-4 w-4 text-status-info"
          />
          <Inbox
            v-else
            class="h-4 w-4 text-fg-muted"
          />
          <span>{{ item.label }}</span>
        </span>
        <span
          v-if="item.id === 'pending_approval' && overview"
          class="font-mono text-meta"
          :class="overview.pending_approval_count > 0 ? 'text-status-wait' : 'text-fg-secondary'"
        >
          {{ overview.pending_approval_count }}
        </span>
        <span
          v-else-if="item.id === 'active' && overview"
          class="font-mono text-meta text-fg-secondary"
        >
          {{ overview.active_threads_count }}
        </span>
      </button>
    </section>

    <section class="flex flex-col gap-0.5">
      <h2 class="px-2 pb-0.5 text-meta font-semibold uppercase tracking-wider text-fg-muted">
        라벨
      </h2>
      <button
        v-for="mode in resolvedLabelModes"
        :key="mode"
        type="button"
        class="flex items-center gap-2 rounded-control px-2.5 py-1.5 text-body transition-colors"
        :class="
          toModeFilter === mode && selectedSessionId === null
            ? 'bg-surface-active text-fg-primary font-medium'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('selectLabel', mode)"
      >
        <Tag class="h-3.5 w-3.5 text-fg-muted" />
        <span class="font-mono text-code">{{ mode.toUpperCase() }}</span>
      </button>
    </section>

    <section class="flex flex-col gap-1.5">
      <button
        type="button"
        class="flex items-center justify-between rounded-control px-2 py-1 text-left transition-colors hover:bg-surface-hover"
        :aria-expanded="sessionsExpanded"
        @click="sessionsExpanded = !sessionsExpanded"
      >
        <span class="flex items-center gap-1 text-meta font-semibold uppercase tracking-wider text-fg-muted">
          <ChevronDown
            v-if="sessionsExpanded"
            class="h-3.5 w-3.5"
          />
          <ChevronRight
            v-else
            class="h-3.5 w-3.5"
          />
          <span>활성 세션</span>
        </span>
        <span class="font-mono text-meta text-fg-muted">
          {{ sessions.length }}
        </span>
      </button>

      <template v-if="sessionsExpanded">
        <p
          v-if="sessions.length === 0"
          class="px-2 py-2 text-meta text-fg-muted"
        >
          활성 세션 없음
        </p>

        <button
          v-for="sess in sessions"
          :key="sess.id"
          type="button"
          class="flex flex-col gap-1 rounded-control border px-2.5 py-2 text-left transition-colors"
          :class="
            selectedSessionId === sess.id
              ? 'border-border-strong bg-surface-active text-fg-primary'
              : 'border-transparent hover:bg-surface-hover text-fg-secondary'
          "
          @click="emit('selectSession', sess.id)"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="flex items-center gap-1.5 font-mono text-code font-semibold text-fg-primary">
              <Terminal class="h-3.5 w-3.5 text-fg-muted" />
              <span>{{ sess.mode }}</span>
            </span>
            <StatusBadge :label="sess.state" />
          </div>
          <div class="flex items-center justify-between gap-2 font-mono text-code text-fg-muted">
            <span class="truncate">{{ sess.id }}</span>
            <span
              v-if="sess.violation_count > 0"
              class="text-status-blocked"
            >
              DENY {{ sess.violation_count }}
            </span>
          </div>
          <p
            v-if="sess.active_task_summary"
            class="truncate text-meta text-fg-secondary"
          >
            {{ sess.active_task_summary }}
          </p>
        </button>
      </template>
    </section>
  </div>
</template>
