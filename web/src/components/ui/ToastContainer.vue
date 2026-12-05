<script setup lang="ts">
import { AlertCircle, AlertTriangle, CheckCircle2, Info, Terminal, X } from 'lucide-vue-next';
import type { ToastContainerEmits, ToastContainerProps } from '../../contract/components';
import type { LogLevel } from '../../contract/logging';

defineProps<ToastContainerProps>();
const emit = defineEmits<ToastContainerEmits>();

function containerToneClass(level: LogLevel): string {
  switch (level) {
    case 'success':
      return 'border-status-active-border bg-surface';
    case 'warning':
      return 'border-status-wait-border bg-surface';
    case 'error':
      return 'border-status-blocked-border bg-surface';
    case 'info':
      return 'border-status-info-border bg-surface';
    case 'debug':
    default:
      return 'border-status-idle-border bg-surface';
  }
}

function iconToneClass(level: LogLevel): string {
  switch (level) {
    case 'success':
      return 'text-status-active';
    case 'warning':
      return 'text-status-wait';
    case 'error':
      return 'text-status-blocked';
    case 'info':
      return 'text-status-info';
    case 'debug':
    default:
      return 'text-status-idle';
  }
}
</script>

<template>
  <Teleport to="body">
    <section
      v-if="toasts.length > 0"
      aria-label="알림 메시지"
      class="pointer-events-none fixed right-4 bottom-4 z-50 flex w-96 max-w-sm flex-col gap-2"
    >
      <div
        v-for="toast in toasts"
        :key="toast.id"
        :role="toast.level === 'error' ? 'alert' : 'status'"
        :aria-live="toast.level === 'error' ? 'assertive' : 'polite'"
        class="pointer-events-auto flex items-start gap-2.5 rounded-panel border p-3 shadow-lg"
        :class="containerToneClass(toast.level)"
      >
        <CheckCircle2
          v-if="toast.level === 'success'"
          class="mt-0.5 h-4 w-4 shrink-0"
          :class="iconToneClass(toast.level)"
        />
        <AlertTriangle
          v-else-if="toast.level === 'warning'"
          class="mt-0.5 h-4 w-4 shrink-0"
          :class="iconToneClass(toast.level)"
        />
        <AlertCircle
          v-else-if="toast.level === 'error'"
          class="mt-0.5 h-4 w-4 shrink-0"
          :class="iconToneClass(toast.level)"
        />
        <Info
          v-else-if="toast.level === 'info'"
          class="mt-0.5 h-4 w-4 shrink-0"
          :class="iconToneClass(toast.level)"
        />
        <Terminal
          v-else
          class="mt-0.5 h-4 w-4 shrink-0"
          :class="iconToneClass(toast.level)"
        />

        <div class="min-w-0 flex-1 space-y-0.5">
          <p class="text-body font-medium text-fg-primary">
            {{ toast.title }}
          </p>
          <p
            v-if="toast.detail"
            class="break-words text-meta text-fg-secondary"
          >
            {{ toast.detail }}
          </p>
        </div>

        <button
          type="button"
          aria-label="알림 닫기"
          class="shrink-0 rounded-control p-1 text-fg-muted hover:bg-surface-hover hover:text-fg-primary"
          @click="emit('dismiss', toast.id)"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </section>
  </Teleport>
</template>
