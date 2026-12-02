<script setup lang="ts">
import { Bell, Shield } from 'lucide-vue-next';
import type { SSEConnectionState } from '../../contract/api';
import type { OverviewResponse } from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

defineProps<{
  overview: OverviewResponse | null;
  connectionState: SSEConnectionState;
  notificationPermission: string;
}>();

const emit = defineEmits<{
  requestNotification: [];
}>();
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-canvas text-fg-primary">
    <header class="flex h-topbar shrink-0 items-center justify-between border-b border-border-subtle bg-surface px-4">
      <div class="flex min-w-0 items-center gap-3">
        <div class="flex items-center gap-2 text-page-title font-semibold text-fg-primary">
          <Shield class="h-5 w-5 text-status-info" />
          <span>Guard Control Tower</span>
        </div>
        <span
          v-if="overview?.workspace_root"
          class="truncate rounded-control border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-fg-secondary"
          :title="overview.workspace_root"
        >
          {{ overview.workspace_root }}
        </span>
      </div>

      <div class="flex shrink-0 items-center gap-3">
        <div class="flex items-center gap-2">
          <StatusBadge :label="connectionState" />
          <StatusBadge
            :label="`Pending: ${overview?.pending_approval_count ?? 0}`"
            :tone="(overview?.pending_approval_count ?? 0) > 0 ? 'wait' : 'idle'"
          />
          <StatusBadge
            :label="`Blocked: ${overview?.blocked_sessions ?? 0}`"
            :tone="(overview?.blocked_sessions ?? 0) > 0 ? 'blocked' : 'idle'"
          />
        </div>

        <ActionButton
          v-if="notificationPermission === 'default'"
          variant="ghost"
          @click="emit('requestNotification')"
        >
          <Bell class="h-3.5 w-3.5" />
          <span>알림 허용</span>
        </ActionButton>
      </div>
    </header>

    <div class="flex min-h-0 flex-1 overflow-hidden">
      <aside class="w-sidebar shrink-0 overflow-y-auto border-r border-border-subtle bg-surface">
        <slot name="sidebar" />
      </aside>
      <section class="w-thread-list shrink-0 overflow-y-auto border-r border-border-subtle bg-surface">
        <slot name="list" />
      </section>
      <main class="min-w-0 flex-1 overflow-y-auto bg-canvas">
        <slot name="detail" />
      </main>
    </div>
  </div>
</template>
