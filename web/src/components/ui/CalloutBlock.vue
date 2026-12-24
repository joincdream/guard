<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  AlertOctagon,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileText,
  Info,
  Lightbulb,
} from 'lucide-vue-next';
import {
  getMarkdownProseClass,
  type CalloutFold,
  type CalloutTone,
} from '../../utils/markdown';

const props = withDefaults(
  defineProps<{
    calloutType: string;
    tone: CalloutTone;
    titleHtml: string;
    fold: CalloutFold;
    bodyHtml: string;
    compact?: boolean;
  }>(),
  {
    compact: false,
  },
);

const isFoldable = computed<boolean>(() => props.fold !== 'none');
const expanded = ref<boolean>(props.fold !== 'closed');

watch(
  [() => props.fold, () => props.titleHtml, () => props.bodyHtml],
  () => {
    expanded.value = props.fold !== 'closed';
  },
);

const containerToneClass = computed<string>(() => {
  switch (props.tone) {
    case 'danger':
      return 'border-status-blocked-border bg-status-blocked-bg';
    case 'warning':
      return 'border-status-wait-border bg-status-wait-bg';
    case 'success':
      return 'border-status-active-border bg-status-active-bg';
    case 'tip':
      return 'border-status-waiting-border bg-status-waiting-bg';
    case 'info':
      return 'border-status-info-border bg-status-info-bg';
    case 'note':
    default:
      return 'border-border-strong bg-surface-subtle';
  }
});

const titleToneClass = computed<string>(() => {
  switch (props.tone) {
    case 'danger':
      return 'text-status-blocked';
    case 'warning':
      return 'text-status-wait';
    case 'success':
      return 'text-status-active';
    case 'tip':
      return 'text-status-waiting';
    case 'info':
      return 'text-status-info';
    case 'note':
    default:
      return 'text-fg-secondary';
  }
});

const bodyProseClass = computed<string>(() =>
  getMarkdownProseClass(Boolean(props.compact)),
);
</script>

<template>
  <aside
    :data-callout="calloutType"
    :data-callout-tone="tone"
    class="overflow-hidden rounded-panel border border-l-4"
    :class="containerToneClass"
  >
    <button
      v-if="isFoldable"
      type="button"
      class="flex w-full cursor-pointer items-center justify-between gap-2 px-3.5 py-2.5 text-left transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
      :aria-expanded="expanded"
      @click="expanded = !expanded"
    >
      <span
        class="flex min-w-0 items-center gap-2 text-meta font-semibold"
        :class="titleToneClass"
      >
        <AlertOctagon
          v-if="tone === 'danger'"
          class="h-4 w-4 shrink-0"
        />
        <AlertTriangle
          v-else-if="tone === 'warning'"
          class="h-4 w-4 shrink-0"
        />
        <CheckCircle2
          v-else-if="tone === 'success'"
          class="h-4 w-4 shrink-0"
        />
        <Lightbulb
          v-else-if="tone === 'tip'"
          class="h-4 w-4 shrink-0"
        />
        <Info
          v-else-if="tone === 'info'"
          class="h-4 w-4 shrink-0"
        />
        <FileText
          v-else
          class="h-4 w-4 shrink-0"
        />
        <!-- eslint-disable vue/no-v-html -->
        <span
          class="min-w-0 break-words [&_a]:underline [&_code]:rounded-tag [&_code]:bg-surface [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code"
          v-html="titleHtml"
        />
        <!-- eslint-enable vue/no-v-html -->
      </span>

      <ChevronDown
        v-if="expanded"
        class="h-4 w-4 shrink-0"
        :class="titleToneClass"
      />
      <ChevronRight
        v-else
        class="h-4 w-4 shrink-0"
        :class="titleToneClass"
      />
    </button>

    <div
      v-else
      class="flex items-center gap-2 px-3.5 py-2.5 text-meta font-semibold"
      :class="titleToneClass"
    >
      <AlertOctagon
        v-if="tone === 'danger'"
        class="h-4 w-4 shrink-0"
      />
      <AlertTriangle
        v-else-if="tone === 'warning'"
        class="h-4 w-4 shrink-0"
      />
      <CheckCircle2
        v-else-if="tone === 'success'"
        class="h-4 w-4 shrink-0"
      />
      <Lightbulb
        v-else-if="tone === 'tip'"
        class="h-4 w-4 shrink-0"
      />
      <Info
        v-else-if="tone === 'info'"
        class="h-4 w-4 shrink-0"
      />
      <FileText
        v-else
        class="h-4 w-4 shrink-0"
      />
      <!-- eslint-disable vue/no-v-html -->
      <span
        class="min-w-0 break-words [&_a]:underline [&_code]:rounded-tag [&_code]:bg-surface [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code"
        v-html="titleHtml"
      />
      <!-- eslint-enable vue/no-v-html -->
    </div>

    <!-- eslint-disable vue/no-v-html -->
    <div
      v-if="bodyHtml !== '' && (!isFoldable || expanded)"
      class="border-t border-border-subtle bg-surface px-3.5 py-3"
      :class="bodyProseClass"
      v-html="bodyHtml"
    />
    <!-- eslint-enable vue/no-v-html -->
  </aside>
</template>
