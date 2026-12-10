<script setup lang="ts">
import { Bell, ScrollText, Shield } from 'lucide-vue-next';
import type { AppShellEmits, AppShellProps } from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

defineProps<AppShellProps>();
const emit = defineEmits<AppShellEmits>();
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
          <button
            type="button"
            class="inline-flex cursor-pointer items-center rounded-badge border px-2 py-0.5 font-mono text-meta font-medium tracking-wide transition-opacity hover:opacity-85"
            :class="
              (overview?.pending_approval_count ?? 0) > 0
                ? 'border-status-wait-border bg-status-wait-bg text-status-wait'
                : 'border-status-idle-border bg-status-idle-bg text-status-idle'
            "
            title="승인 대기 핸드오프 목록으로 이동"
            @click="emit('jumpPending')"
          >
            승인 대기: {{ overview?.pending_approval_count ?? 0 }}
          </button>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center rounded-badge border px-2 py-0.5 font-mono text-meta font-medium tracking-wide transition-opacity hover:opacity-85"
            :class="
              denySessionCount > 0
                ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                : 'border-status-idle-border bg-status-idle-bg text-status-idle'
            "
            title="전체 세션 화면으로 이동"
            @click="emit('jumpDenySessions')"
          >
            DENY 세션: {{ denySessionCount }}
          </button>
        </div>

        <ActionButton
          variant="ghost"
          aria-label="이벤트 로그 열기"
          @click="emit('toggleLogDrawer')"
        >
          <ScrollText class="h-3.5 w-3.5" />
          <span>로그</span>
          <span
            v-if="(unreadAlertCount ?? 0) > 0"
            class="rounded-badge border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code text-status-blocked"
          >
            {{ unreadAlertCount }}
          </span>
          <span
            v-else-if="(logCount ?? 0) > 0"
            class="rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-code text-fg-muted"
          >
            {{ logCount }}
          </span>
        </ActionButton>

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
      <main class="min-w-0 flex-1 overflow-y-auto bg-canvas">
        <slot name="main" />
      </main>
    </div>
  </div>
</template>
