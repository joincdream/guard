<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue';
import { ScrollText, Trash2, X } from 'lucide-vue-next';
import type { EventLogDrawerEmits, EventLogDrawerProps } from '../../contract/components';
import type { LogCategoryFilter, LogLevel, LogLevelFilter } from '../../contract/logging';
import StatusBadge, { type BadgeTone } from './StatusBadge.vue';

const props = defineProps<EventLogDrawerProps>();
const emit = defineEmits<EventLogDrawerEmits>();

const LEVEL_FILTERS: readonly { value: LogLevelFilter; label: string }[] = [
  { value: 'all', label: '전체' },
  { value: 'error', label: 'Error' },
  { value: 'warning', label: 'Warning' },
  { value: 'success', label: 'Success' },
  { value: 'info', label: 'Info' },
  { value: 'debug', label: 'Debug' },
];

const CATEGORY_FILTERS: readonly { value: LogCategoryFilter; label: string }[] = [
  { value: 'all', label: '전체' },
  { value: 'action', label: 'Action' },
  { value: 'api', label: 'API' },
  { value: 'sse', label: 'SSE' },
  { value: 'backend', label: 'Backend' },
  { value: 'system', label: 'System' },
];

function levelBadgeTone(level: LogLevel): BadgeTone {
  switch (level) {
    case 'error':
      return 'blocked';
    case 'warning':
      return 'wait';
    case 'success':
      return 'active';
    case 'info':
      return 'info';
    case 'debug':
    default:
      return 'idle';
  }
}

function formatTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return date.toLocaleTimeString('ko-KR', {
    hour12: false,
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function handleKeydown(event: KeyboardEvent): void {
  if (props.open && event.key === 'Escape') {
    emit('close');
  }
}

onMounted(() => {
  globalThis.addEventListener('keydown', handleKeydown);
});

onBeforeUnmount(() => {
  globalThis.removeEventListener('keydown', handleKeydown);
});
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      role="dialog"
      aria-modal="true"
      aria-label="이벤트 로그"
      class="fixed inset-0 z-40 flex justify-end bg-backdrop"
      @click.self="emit('close')"
    >
      <aside class="flex h-full w-full max-w-2xl flex-col border-l border-border-strong bg-surface shadow-2xl">
        <header class="flex items-center justify-between gap-3 border-b border-border-subtle px-4 py-3">
          <div class="flex min-w-0 items-center gap-2">
            <ScrollText class="h-4 w-4 shrink-0 text-status-info" />
            <h2 class="text-section-title font-semibold text-fg-primary">
              이벤트 로그
            </h2>
            <span class="rounded-badge border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-meta text-fg-secondary">
              {{ logs.length }} / {{ totalCount }}
            </span>
          </div>

          <div class="flex items-center gap-2">
            <button
              type="button"
              aria-label="로그 초기화"
              class="inline-flex items-center gap-1 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-meta text-fg-secondary hover:bg-surface-hover hover:text-fg-primary"
              @click="emit('clear')"
            >
              <Trash2 class="h-3.5 w-3.5" />
              <span>초기화</span>
            </button>
            <button
              type="button"
              aria-label="이벤트 로그 닫기"
              class="rounded-control p-1 text-fg-secondary hover:bg-surface-hover hover:text-fg-primary"
              @click="emit('close')"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
        </header>

        <div class="space-y-2 border-b border-border-subtle bg-canvas px-4 py-3">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="mr-1 text-meta font-medium text-fg-muted">레벨</span>
            <button
              v-for="item in LEVEL_FILTERS"
              :key="item.value"
              type="button"
              :aria-pressed="levelFilter === item.value"
              class="rounded-badge border px-2.5 py-0.5 text-meta font-medium transition-colors"
              :class="
                levelFilter === item.value
                  ? 'border-status-info-border bg-status-info-bg text-status-info'
                  : 'border-border-subtle bg-surface text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
              "
              @click="emit('selectLevelFilter', item.value)"
            >
              {{ item.label }}
            </button>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <span class="mr-1 text-meta font-medium text-fg-muted">카테고리</span>
            <button
              v-for="item in CATEGORY_FILTERS"
              :key="item.value"
              type="button"
              :aria-pressed="categoryFilter === item.value"
              class="rounded-badge border px-2.5 py-0.5 text-meta font-medium transition-colors"
              :class="
                categoryFilter === item.value
                  ? 'border-status-info-border bg-status-info-bg text-status-info'
                  : 'border-border-subtle bg-surface text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
              "
              @click="emit('selectCategoryFilter', item.value)"
            >
              {{ item.label }}
            </button>
          </div>
        </div>

        <div class="min-h-0 flex-1 overflow-y-auto p-4">
          <p
            v-if="logs.length === 0"
            class="rounded-panel border border-border-subtle bg-canvas p-6 text-center text-body text-fg-muted"
          >
            표시할 이벤트 로그가 없습니다.
          </p>

          <ul
            v-else
            class="space-y-2"
          >
            <li
              v-for="entry in logs"
              :key="entry.id"
              class="space-y-1.5 rounded-panel border border-border-subtle bg-canvas p-3"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div class="flex flex-wrap items-center gap-1.5">
                  <StatusBadge
                    :label="entry.level"
                    :tone="levelBadgeTone(entry.level)"
                  />
                  <span class="rounded-control border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code uppercase text-fg-secondary">
                    {{ entry.category }}
                  </span>
                  <span
                    v-if="entry.code"
                    class="rounded-control border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-muted"
                  >
                    {{ entry.code }}
                  </span>
                </div>
                <span class="font-mono text-code text-fg-muted">
                  {{ formatTime(entry.timestamp) }}
                </span>
              </div>

              <p class="text-body font-medium text-fg-primary">
                {{ entry.title }}
              </p>

              <p
                v-if="entry.detail"
                class="break-words text-meta text-fg-secondary"
              >
                {{ entry.detail }}
              </p>

              <div
                v-if="entry.requestId"
                class="flex items-center gap-1.5 pt-0.5 font-mono text-code text-fg-muted"
              >
                <span>request_id:</span>
                <span class="rounded-control bg-surface px-1.5 py-0.5 text-fg-secondary">
                  {{ entry.requestId }}
                </span>
              </div>
            </li>
          </ul>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
