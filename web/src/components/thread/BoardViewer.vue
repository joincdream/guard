<script setup lang="ts">
import { computed } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import EmptyState from '../ui/EmptyState.vue';

const props = defineProps<{
  boardPath: string;
  markdown: string;
}>();

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
});

const sanitizedHtml = computed<string>(() => {
  if (props.markdown.trim() === '') {
    return '';
  }
  return DOMPurify.sanitize(md.render(props.markdown));
});
</script>

<template>
  <div class="flex flex-col gap-3">
    <p class="font-mono text-code text-fg-muted">
      {{ boardPath }}
    </p>

    <EmptyState
      v-if="sanitizedHtml === ''"
      title="공유 보드 내용이 아직 없습니다"
      description="Handoff 진행 기록이 누적되면 이 영역에 마크다운 보드가 표시됩니다."
    />

    <!-- eslint-disable vue/no-v-html -->
    <article
      v-else
      class="space-y-3 rounded-panel border border-border-subtle bg-surface p-4 text-body leading-relaxed text-fg-primary [&_code]:rounded-control [&_code]:bg-canvas [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:text-page-title [&_h1]:font-bold [&_h2]:text-section-title [&_h2]:font-semibold [&_hr]:border-border-subtle [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-canvas [&_pre]:p-3"
      v-html="sanitizedHtml"
    />
    <!-- eslint-enable vue/no-v-html -->
  </div>
</template>
