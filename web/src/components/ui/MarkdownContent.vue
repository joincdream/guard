<script setup lang="ts">
import { computed } from 'vue';
import {
  getMarkdownProseClass,
  parseMarkdownSegments,
  type MarkdownSegment,
} from '../../utils/markdown';
import CalloutBlock from './CalloutBlock.vue';
import FrontmatterCard from './FrontmatterCard.vue';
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

const htmlProseClass = computed<string>(() =>
  getMarkdownProseClass(props.compact),
);
</script>

<template>
  <div
    v-if="segments.length > 0"
    :class="containerClass"
  >
    <template
      v-for="(seg, idx) in segments"
      :key="
        seg.kind === 'mermaid'
          ? `mermaid-${seg.index}`
          : `${seg.kind}-${idx}`
      "
    >
      <FrontmatterCard
        v-if="seg.kind === 'frontmatter'"
        :entries="seg.entries"
        :compact="compact"
      />
      <CalloutBlock
        v-else-if="seg.kind === 'callout'"
        :callout-type="seg.calloutType"
        :tone="seg.tone"
        :title-html="seg.titleHtml"
        :fold="seg.fold"
        :body-html="seg.bodyHtml"
        :compact="compact"
      />
      <!-- eslint-disable vue/no-v-html -->
      <div
        v-else-if="seg.kind === 'html'"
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
