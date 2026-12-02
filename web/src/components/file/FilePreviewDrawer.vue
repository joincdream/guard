<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import { FileText, X } from 'lucide-vue-next';
import type { FileContentResponse } from '../../contract/schema';

const props = defineProps<{
  open: boolean;
  path: string | null;
  file: FileContentResponse | null;
  loading: boolean;
  error: string | null;
}>();

const emit = defineEmits<{
  close: [];
}>();

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
});

const isMarkdown = computed<boolean>(() => {
  const target = (props.file?.path ?? props.path ?? '').toLowerCase();
  const contentType = (props.file?.content_type ?? '').toLowerCase();
  return target.endsWith('.md') || target.endsWith('.markdown') || contentType.includes('markdown');
});

const sanitizedHtml = computed<string>(() => {
  if (!props.file || !isMarkdown.value) {
    return '';
  }
  return DOMPurify.sanitize(md.render(props.file.content));
});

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
      aria-label="File Preview"
      class="fixed inset-0 z-40 flex justify-end bg-backdrop"
      @click.self="emit('close')"
    >
      <aside class="flex h-full w-full max-w-2xl flex-col border-l border-border-strong bg-surface shadow-2xl">
        <header class="flex items-center justify-between gap-3 border-b border-border-subtle px-4 py-3">
          <div class="flex min-w-0 items-center gap-2">
            <FileText class="h-4 w-4 shrink-0 text-status-info" />
            <span class="truncate font-mono text-code font-semibold text-fg-primary">
              {{ file?.path ?? path ?? '' }}
            </span>
            <span
              v-if="file"
              class="shrink-0 font-mono text-code text-fg-muted"
            >
              ({{ file.size_bytes }} B)
            </span>
          </div>
          <button
            type="button"
            aria-label="Close file preview"
            class="rounded-control p-1 text-fg-secondary hover:bg-surface-hover hover:text-fg-primary"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </header>

        <div class="min-h-0 flex-1 overflow-y-auto p-4">
          <p
            v-if="loading"
            class="text-body text-fg-secondary"
          >
            파일을 불러오는 중...
          </p>
          <div
            v-else-if="error"
            class="rounded-control border border-status-blocked-border bg-status-blocked-bg p-3 text-body text-status-blocked"
          >
            {{ error }}
          </div>
          <!-- eslint-disable vue/no-v-html -->
          <div
            v-else-if="file && isMarkdown"
            class="space-y-3 text-body leading-relaxed text-fg-primary [&_code]:rounded-control [&_code]:bg-canvas [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:text-page-title [&_h1]:font-bold [&_h2]:text-section-title [&_h2]:font-semibold [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-canvas [&_pre]:p-3"
            v-html="sanitizedHtml"
          />
          <!-- eslint-enable vue/no-v-html -->
          <pre
            v-else-if="file"
            class="overflow-x-auto whitespace-pre-wrap break-words rounded-panel border border-border-subtle bg-canvas p-4 font-mono text-code text-fg-primary"
          >{{ file.content }}</pre>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
