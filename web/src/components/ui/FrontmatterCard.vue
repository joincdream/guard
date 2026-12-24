<script setup lang="ts">
import { computed, ref } from 'vue';
import { ChevronDown, ChevronRight, FileSliders } from 'lucide-vue-next';
import type { FrontmatterEntry } from '../../utils/markdown';

const props = withDefaults(
  defineProps<{
    entries: FrontmatterEntry[];
    compact?: boolean;
  }>(),
  {
    compact: false,
  },
);

const expanded = ref<boolean>(true);

const verdictEntry = computed<FrontmatterEntry | null>(
  () =>
    props.entries.find(
      (e) => e.key.trim().toLowerCase() === 'verdict' && !Array.isArray(e.value),
    ) ?? null,
);

const verdictValue = computed<string>(() =>
  verdictEntry.value && typeof verdictEntry.value.value === 'string'
    ? verdictEntry.value.value
    : '',
);

function verdictBadgeClass(raw: string): string {
  const upper = raw.trim().toUpperCase();
  if (upper === 'APPROVED' || upper === 'PASS' || upper === 'PASSED') {
    return 'border-status-active-border bg-status-active-bg text-status-active';
  }
  if (
    upper === 'REQUEST_CHANGES' ||
    upper === 'CHANGES_REQUESTED' ||
    upper === 'REJECTED' ||
    upper === 'FAIL' ||
    upper === 'FAILED'
  ) {
    return 'border-status-blocked-border bg-status-blocked-bg text-status-blocked';
  }
  return 'border-status-info-border bg-status-info-bg text-status-info';
}

function severityValueClass(key: string, val: string): string {
  const lowerKey = key.trim().toLowerCase();
  if (lowerKey !== 'p0' && lowerKey !== 'p1' && lowerKey !== 'p2') {
    return 'text-fg-primary';
  }
  const num = Number(val.trim());
  if (Number.isNaN(num)) {
    return 'text-fg-primary';
  }
  if (num === 0) {
    return 'text-fg-muted';
  }
  if (num > 0 && (lowerKey === 'p0' || lowerKey === 'p1')) {
    return 'font-semibold text-status-blocked';
  }
  if (num > 0 && lowerKey === 'p2') {
    return 'font-semibold text-status-wait';
  }
  return 'text-fg-primary';
}
</script>

<template>
  <section
    aria-label="문서 속성"
    class="overflow-hidden rounded-panel border border-border-subtle bg-surface-subtle"
  >
    <button
      type="button"
      class="flex w-full cursor-pointer flex-wrap items-center justify-between gap-2 px-3.5 py-2 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      <span class="inline-flex items-center gap-1.5 text-meta font-semibold text-fg-secondary">
        <ChevronDown
          v-if="expanded"
          class="h-3.5 w-3.5 text-fg-muted"
        />
        <ChevronRight
          v-else
          class="h-3.5 w-3.5 text-fg-muted"
        />
        <FileSliders class="h-3.5 w-3.5 text-status-info" />
        <span>문서 속성 ({{ entries.length }})</span>
      </span>

      <span
        v-if="verdictValue !== ''"
        class="rounded-tag border px-2 py-0.5 font-mono text-code font-semibold"
        :class="verdictBadgeClass(verdictValue)"
      >
        {{ verdictValue }}
      </span>
    </button>

    <dl
      v-if="expanded"
      class="grid gap-x-4 gap-y-2 border-t border-border-subtle bg-surface px-3.5 py-3"
      :class="compact ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-2'"
    >
      <div
        v-for="entry in entries"
        :key="entry.key"
        class="flex min-w-0 items-start gap-2"
      >
        <dt
          class="w-28 shrink-0 truncate font-mono text-code text-fg-muted"
          :title="entry.key"
        >
          {{ entry.key }}
        </dt>
        <dd class="min-w-0 flex-1">
          <div
            v-if="Array.isArray(entry.value)"
            class="flex flex-wrap gap-1"
          >
            <span
              v-for="(item, idx) in entry.value"
              :key="`${entry.key}-${idx}`"
              class="rounded-badge border border-border-subtle bg-surface-subtle px-2 py-0.5 font-mono text-code text-fg-secondary"
            >
              {{ item }}
            </span>
          </div>
          <span
            v-else-if="entry.key.trim().toLowerCase() === 'verdict'"
            class="inline-block rounded-tag border px-1.5 py-0.5 font-mono text-code font-semibold"
            :class="verdictBadgeClass(entry.value)"
          >
            {{ entry.value }}
          </span>
          <span
            v-else
            class="break-words font-mono text-code"
            :class="severityValueClass(entry.key, entry.value)"
          >
            {{ entry.value }}
          </span>
        </dd>
      </div>
    </dl>
  </section>
</template>
