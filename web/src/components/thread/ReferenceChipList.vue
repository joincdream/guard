<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { Check, ExternalLink, FileText, Tag } from 'lucide-vue-next';
import { getOptionalLogger } from '../../stores/registry';
import {
  classifyReferences,
  copyTextToClipboard,
  shortFileName,
  type ClassifiedReference,
} from '../../utils/references';

const props = withDefaults(
  defineProps<{
    references: readonly string[];
    compact?: boolean;
    maxItems?: number;
  }>(),
  {
    compact: false,
    maxItems: 0,
  },
);

const emit = defineEmits<{
  openFile: [path: string];
}>();

const copiedKey = ref<string | null>(null);
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;

onBeforeUnmount(() => {
  if (copyResetTimer !== undefined) {
    clearTimeout(copyResetTimer);
    copyResetTimer = undefined;
  }
});

const items = computed<ClassifiedReference[]>(() => {
  const classified = classifyReferences(props.references);
  if (props.maxItems > 0) {
    return classified.slice(0, props.maxItems);
  }
  return classified;
});

async function handleCopyTicket(item: ClassifiedReference): Promise<void> {
  const target = item.ticketKey ?? item.raw;
  const ok = await copyTextToClipboard(target);
  const logger = getOptionalLogger();
  if (ok) {
    copiedKey.value = target;
    if (copyResetTimer !== undefined) {
      clearTimeout(copyResetTimer);
    }
    copyResetTimer = setTimeout(() => {
      if (copiedKey.value === target) {
        copiedKey.value = null;
      }
    }, 1500);
    logger?.info('action', `티켓 키 ${target} 복사 완료`, {
      detail: '클립보드에 복사되었습니다.',
      toast: true,
    });
  } else {
    logger?.warn('action', `티켓 키 ${target} 복사 실패`, {
      detail: '브라우저 클립보드 권한을 확인하세요.',
      toast: true,
    });
  }
}
</script>

<template>
  <div
    v-if="items.length > 0"
    class="flex flex-wrap gap-1.5"
  >
    <template
      v-for="item in items"
      :key="`${item.kind}-${item.raw}`"
    >
      <a
        v-if="item.kind === 'url' && item.href"
        :href="item.href"
        target="_blank"
        rel="noopener noreferrer"
        class="inline-flex max-w-full items-center gap-1 rounded-tag border border-status-info-border bg-status-info-bg px-2 py-0.5 font-mono text-code text-status-info transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
        :title="item.raw"
      >
        <ExternalLink class="h-3 w-3 shrink-0" />
        <span
          v-if="item.ticketKey"
          class="rounded-tag border border-status-info-border bg-surface px-1 text-code font-semibold text-status-info"
        >
          {{ item.ticketKey }}
        </span>
        <span class="truncate">{{ item.label }}</span>
      </a>

      <button
        v-else-if="item.kind === 'ticket'"
        type="button"
        class="inline-flex max-w-full cursor-pointer items-center gap-1 rounded-tag border border-status-waiting-border bg-status-waiting-bg px-2 py-0.5 font-mono text-code font-medium text-status-waiting transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
        :title="`${item.label} 클릭하여 복사`"
        @click="handleCopyTicket(item)"
      >
        <Check
          v-if="copiedKey === (item.ticketKey ?? item.raw)"
          class="h-3 w-3 shrink-0 text-status-active"
        />
        <Tag
          v-else
          class="h-3 w-3 shrink-0"
        />
        <span class="truncate">{{ item.label }}</span>
      </button>

      <button
        v-else
        type="button"
        class="inline-flex max-w-full cursor-pointer items-center gap-1 rounded-tag border border-border-subtle bg-surface px-2 py-0.5 font-mono text-code text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
        :title="item.raw"
        @click="emit('openFile', item.raw)"
      >
        <FileText class="h-3 w-3 shrink-0 text-status-info" />
        <span class="truncate">{{ compact ? shortFileName(item.raw) : item.label }}</span>
      </button>
    </template>
  </div>
</template>
