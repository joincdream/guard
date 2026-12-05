<script setup lang="ts">
import { computed } from 'vue';
import { Archive, Inbox, MailWarning, Plus } from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  SidebarBoxItem,
  SidebarPaneEmits,
  SidebarPaneProps,
} from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import { isSessionWorking } from '../../utils/format';

const props = defineProps<SidebarPaneProps>();

const emit = defineEmits<SidebarPaneEmits>();

const boxes: SidebarBoxItem[] = [
  { id: 'open', label: '받은 편지함 (Open)' },
  { id: 'pending_approval', label: '승인 대기' },
  { id: 'closed', label: '종료됨 (Closed)' },
];

const resolvedLabelModes = computed(() => props.labelModes ?? DEFAULT_LABEL_MODES);

const labelItems = computed(() =>
  resolvedLabelModes.value.map((mode) => {
    const target = mode.toLowerCase();
    const matched = props.sessions.filter((sess) => sess.mode.toLowerCase() === target);
    const hasBlocked = matched.some(
      (sess) => sess.violation_count > 0 || sess.state.toUpperCase() === 'BLOCKED',
    );
    const hasWorking = matched.some((sess) => isSessionWorking(sess));
    return {
      mode,
      upperMode: mode.toUpperCase(),
      count: matched.length,
      hasBlocked,
      hasWorking,
    };
  }),
);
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
          boxFilter === item.id && toModeFilter === ''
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
          :class="overview.pending_approval_count > 0 ? 'text-status-wait' : 'text-fg-secondary'"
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

    <section class="flex flex-col gap-0.5">
      <h2 class="px-2 pb-0.5 text-meta font-semibold uppercase tracking-wider text-fg-muted">
        라벨
      </h2>
      <button
        v-for="item in labelItems"
        :key="item.mode"
        type="button"
        class="flex items-center justify-between rounded-control px-2.5 py-1.5 text-body transition-colors"
        :class="
          toModeFilter.toLowerCase() === item.mode.toLowerCase()
            ? 'bg-surface-active text-fg-primary font-medium'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('selectLabel', item.mode)"
      >
        <span class="flex items-center gap-2">
          <span
            class="h-2 w-2 shrink-0 rounded-badge"
            :class="
              item.count === 0
                ? 'bg-fg-muted'
                : item.hasBlocked
                  ? 'bg-status-blocked'
                  : item.hasWorking
                    ? 'bg-status-active animate-pulse'
                    : 'bg-status-idle'
            "
          />
          <span class="font-mono text-code">{{ item.upperMode }}</span>
        </span>
        <span
          v-if="item.count > 0"
          class="font-mono text-meta"
          :class="
            item.hasBlocked
              ? 'font-semibold text-status-blocked'
              : 'text-fg-secondary'
          "
        >
          {{ item.count }}
        </span>
      </button>
    </section>
  </div>
</template>
