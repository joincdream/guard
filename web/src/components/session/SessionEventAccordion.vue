<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ExternalLink,
} from 'lucide-vue-next';
import type {
  SessionEventAccordionEmits,
  SessionEventAccordionProps,
} from '../../contract/components';
import type { SessionEvent } from '../../contract/schema';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<SessionEventAccordionProps>();
const emit = defineEmits<SessionEventAccordionEmits>();

interface DenyEntry {
  kind: 'deny';
  key: string;
  event: SessionEvent;
}

interface AllowGroupEntry {
  kind: 'allow_group';
  key: string;
  events: SessionEvent[];
  toolSummary: string;
}

type AccordionItem = DenyEntry | AllowGroupEntry;

const expandedGroups = ref<Record<string, boolean>>({});

function isDenyEvent(ev: SessionEvent): boolean {
  return ev.decision.trim().toLowerCase() === 'deny';
}

function summarizeTools(events: SessionEvent[]): string {
  const counts = new Map<string, number>();
  for (const ev of events) {
    const name = ev.tool.trim() || 'tool';
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return Array.from(counts.entries())
    .map(([name, count]) => `${name} ${count}`)
    .join(' · ');
}

const groupedItems = computed<AccordionItem[]>(() => {
  const items: AccordionItem[] = [];
  let allowBuffer: SessionEvent[] = [];
  let allowStartIdx = 0;

  const flushAllows = (): void => {
    if (allowBuffer.length === 0) {
      return;
    }
    const first = allowBuffer[0];
    items.push({
      kind: 'allow_group',
      key: `allow-${allowStartIdx}-${first?.timestamp ?? ''}-${allowBuffer.length}`,
      events: allowBuffer,
      toolSummary: summarizeTools(allowBuffer),
    });
    allowBuffer = [];
  };

  props.events.forEach((ev, idx) => {
    if (isDenyEvent(ev)) {
      flushAllows();
      items.push({
        kind: 'deny',
        key: `deny-${idx}-${ev.timestamp}-${ev.tool_call_id ?? ''}`,
        event: ev,
      });
    } else {
      if (allowBuffer.length === 0) {
        allowStartIdx = idx;
      }
      allowBuffer.push(ev);
    }
  });
  flushAllows();

  return items;
});

function toggleGroup(key: string): void {
  expandedGroups.value = {
    ...expandedGroups.value,
    [key]: !expandedGroups.value[key],
  };
}

function isGroupOpen(key: string): boolean {
  return Boolean(expandedGroups.value[key]);
}
</script>

<template>
  <div class="flex flex-col gap-2">
    <template
      v-for="item in groupedItems"
      :key="item.key"
    >
      <!-- Always-expanded DENY Card -->
      <article
        v-if="item.kind === 'deny'"
        class="rounded-panel border border-status-blocked-border bg-status-blocked-bg p-3.5"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2">
            <StatusBadge
              :label="item.event.decision"
              tone="blocked"
            />
            <span class="font-mono text-code font-semibold text-fg-primary">
              {{ item.event.tool }}
            </span>
            <button
              v-if="item.event.rule_name"
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-status-blocked-border bg-surface px-1.5 py-0.5 font-mono text-code text-status-blocked transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
              :title="`정책 규칙 ${item.event.rule_name} 보기`"
              @click="emit('openPolicyRule', sessionMode, item.event.rule_name)"
            >
              <span>[{{ item.event.rule_name }}]</span>
              <ExternalLink class="h-3 w-3" />
            </button>
          </div>
          <span class="font-mono text-code text-fg-muted">
            {{ item.event.timestamp }}
          </span>
        </div>
        <p class="mt-1.5 break-all font-mono text-code text-fg-primary">
          {{ item.event.target }}
        </p>
        <p
          v-if="item.event.reason"
          class="mt-1 text-meta text-status-blocked"
        >
          {{ item.event.reason }}
        </p>
      </article>

      <!-- Collapsed Consecutive ALLOW Group Accordion -->
      <div
        v-else
        class="overflow-hidden rounded-panel border border-border-subtle bg-surface"
      >
        <button
          type="button"
          class="flex w-full cursor-pointer items-center justify-between gap-2 px-3.5 py-2.5 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
          :aria-expanded="isGroupOpen(item.key)"
          @click="toggleGroup(item.key)"
        >
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <ChevronDown
              v-if="isGroupOpen(item.key)"
              class="h-4 w-4 shrink-0 text-fg-muted"
            />
            <ChevronRight
              v-else
              class="h-4 w-4 shrink-0 text-fg-muted"
            />
            <CheckCircle2 class="h-3.5 w-3.5 shrink-0 text-status-active" />
            <span class="text-meta font-medium text-fg-secondary">
              정상 도구 호출 {{ item.events.length }}건 {{ isGroupOpen(item.key) ? '펼침' : '접힘' }}
            </span>
            <span class="truncate font-mono text-code text-fg-muted">
              ({{ item.toolSummary }})
            </span>
          </div>
          <span class="shrink-0 font-mono text-code text-fg-muted">
            {{ isGroupOpen(item.key) ? '접기' : '펼치기' }}
          </span>
        </button>

        <div
          v-if="isGroupOpen(item.key)"
          class="divide-y divide-border-subtle border-t border-border-subtle bg-canvas"
        >
          <div
            v-for="(ev, idx) in item.events"
            :key="`${item.key}-${idx}`"
            class="flex flex-col gap-1 px-3.5 py-2.5"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex items-center gap-2">
                <StatusBadge
                  :label="ev.decision"
                  tone="active"
                />
                <span class="font-mono text-code font-medium text-fg-primary">
                  {{ ev.tool }}
                </span>
              </div>
              <span class="font-mono text-code text-fg-muted">
                {{ ev.timestamp }}
              </span>
            </div>
            <p class="break-all font-mono text-code text-fg-secondary">
              {{ ev.target }}
            </p>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
