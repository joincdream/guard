<script setup lang="ts">
import { computed } from 'vue';
import EmptyState from '../ui/EmptyState.vue';
import MarkdownContent from '../ui/MarkdownContent.vue';

const props = defineProps<{
  boardPath: string;
  markdown: string;
}>();

const hasMarkdown = computed<boolean>(() => props.markdown.trim() !== '');
</script>

<template>
  <div class="flex flex-col gap-3">
    <p class="font-mono text-code text-fg-muted">
      {{ boardPath }}
    </p>

    <EmptyState
      v-if="!hasMarkdown"
      title="공유 보드 내용이 아직 없습니다"
      description="Handoff 진행 기록이 누적되면 이 영역에 마크다운 보드가 표시됩니다."
    />

    <article
      v-else
      class="rounded-panel border border-border-subtle bg-surface p-4"
    >
      <MarkdownContent :content="markdown" />
    </article>
  </div>
</template>
