<script setup lang="ts">
import { computed } from 'vue';
import {
  parseMarkdownSegments,
  type MarkdownSegment,
} from '../../utils/markdown';
import MermaidBlock from './MermaidBlock.vue';

const props = withDefaults(
  defineProps<{
    content: string;
    compact?: boolean;
  }>(),
  {
    compact: false,
  },
);

const segments = computed<MarkdownSegment[]>(() =>
  parseMarkdownSegments(props.content),
);

const containerClass = computed<string>(() =>
  props.compact ? 'flex flex-col gap-2.5' : 'flex flex-col gap-4',
);

const htmlProseClass = computed<string>(() => {
  const base =
    'leading-relaxed text-fg-primary [&_a]:text-status-info [&_a]:underline [&_a]:underline-offset-2 [&_a]:hover:opacity-85 [&_blockquote]:rounded-r-control [&_blockquote]:border-l-4 [&_blockquote]:border-border-strong [&_blockquote]:bg-surface-subtle [&_blockquote]:px-4 [&_blockquote]:py-2 [&_blockquote]:text-fg-secondary [&_code]:rounded-control [&_code]:bg-code-bg [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:border-b [&_h1]:border-border-subtle [&_h1]:pb-2 [&_h1]:font-bold [&_h2]:border-b [&_h2]:border-border-subtle [&_h2]:pb-1 [&_h2]:pt-2 [&_h2]:font-semibold [&_h3]:pt-1 [&_h3]:font-semibold [&_h4]:pt-1 [&_h4]:font-semibold [&_hr]:my-4 [&_hr]:border-border-subtle [&_li]:leading-relaxed [&_ol]:list-decimal [&_ol]:space-y-1 [&_ol]:pl-6 [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-code-bg [&_pre]:p-4 [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_table]:w-full [&_table]:border-collapse [&_table]:text-meta [&_td]:border [&_td]:border-border-subtle [&_td]:px-3 [&_td]:py-2 [&_td]:align-top [&_td]:text-fg-secondary [&_th]:border [&_th]:border-border-subtle [&_th]:bg-surface-subtle [&_th]:px-3 [&_th]:py-2 [&_th]:text-left [&_th]:font-semibold [&_th]:text-fg-primary [&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-6';
  if (props.compact) {
    return `space-y-2 text-meta [&_h1]:text-section-title [&_h2]:text-body [&_h3]:text-meta [&_h4]:text-meta ${base}`;
  }
  return `space-y-4 text-body [&_h1]:text-page-title [&_h2]:text-section-title [&_h3]:text-body [&_h4]:text-body ${base}`;
});
</script>

<template>
  <div
    v-if="segments.length > 0"
    :class="containerClass"
  >
    <template
      v-for="(seg, idx) in segments"
      :key="seg.kind === 'mermaid' ? `mermaid-${seg.index}` : `html-${idx}`"
    >
      <!-- eslint-disable vue/no-v-html -->
      <div
        v-if="seg.kind === 'html'"
        :class="htmlProseClass"
        v-html="seg.html"
      />
      <!-- eslint-enable vue/no-v-html -->
      <MermaidBlock
        v-else
        :source="seg.source"
      />
    </template>
  </div>
</template>
