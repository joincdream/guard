<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import { Check, Copy, FileText, X } from 'lucide-vue-next';
import type { FileContentResponse } from '../../contract/schema';

type DrawerWidthMode = 'default' | 'wide' | 'full';
type PreviewViewMode = 'preview' | 'raw';
type CopyFeedbackStatus = 'idle' | 'copied' | 'failed';

const WIDTH_STORAGE_KEY = 'guard-web-file-preview-width';
const COPY_FEEDBACK_MS = 2000;
const SAFE_EXTERNAL_URL_RE = /^https?:\/\/[^/\\\s]\S*$/i;

const WIDTH_OPTIONS: readonly { id: DrawerWidthMode; label: string }[] = [
  { id: 'default', label: '기본' },
  { id: 'wide', label: '넓게' },
  { id: 'full', label: '전체' },
] as const;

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

function isValidWidthMode(raw: string | null): raw is DrawerWidthMode {
  return raw === 'default' || raw === 'wide' || raw === 'full';
}

function readInitialWidthMode(): DrawerWidthMode {
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      const saved = globalThis.localStorage.getItem(WIDTH_STORAGE_KEY);
      if (isValidWidthMode(saved)) {
        return saved;
      }
    }
  } catch {
    // Fallback to default when storage is unavailable or restricted.
  }
  return 'default';
}

const widthMode = ref<DrawerWidthMode>(readInitialWidthMode());
const viewMode = ref<PreviewViewMode>('preview');
const copyStatus = ref<CopyFeedbackStatus>('idle');
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;
let copyGen = 0;

function setWidthMode(next: DrawerWidthMode): void {
  widthMode.value = next;
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(WIDTH_STORAGE_KEY, next);
    }
  } catch {
    // Ignore storage write failures in restricted environments.
  }
}

function clearCopyFeedback(): void {
  copyGen += 1;
  if (copyResetTimer !== undefined) {
    clearTimeout(copyResetTimer);
    copyResetTimer = undefined;
  }
  copyStatus.value = 'idle';
}

async function handleCopyContent(): Promise<void> {
  if (!props.file || props.loading) {
    return;
  }
  clearCopyFeedback();
  const reqGen = copyGen;
  let ok = false;
  try {
    const clipboard = globalThis.navigator?.clipboard;
    if (clipboard && typeof clipboard.writeText === 'function') {
      await clipboard.writeText(props.file.content);
      ok = true;
    }
  } catch {
    ok = false;
  }
  if (reqGen !== copyGen) {
    return;
  }
  copyStatus.value = ok ? 'copied' : 'failed';
  copyResetTimer = setTimeout(() => {
    if (reqGen === copyGen) {
      copyStatus.value = 'idle';
      copyResetTimer = undefined;
    }
  }, COPY_FEEDBACK_MS);
}

function isSafeExternalUrl(rawHref: string): boolean {
  const trimmed = rawHref.trim();
  if (!trimmed || trimmed.includes('\\') || !SAFE_EXTERNAL_URL_RE.test(trimmed)) {
    return false;
  }
  try {
    const parsed = new URL(trimmed);
    return (
      (parsed.protocol === 'http:' || parsed.protocol === 'https:') &&
      parsed.hostname.length > 0
    );
  } catch {
    return false;
  }
}

function createMarkdownRenderer(): MarkdownIt {
  const renderer = new MarkdownIt({
    html: false,
    linkify: true,
    breaks: true,
  });

  const defaultTableOpen = renderer.renderer.rules.table_open;
  renderer.renderer.rules.table_open = (tokens, idx, options, env, self) => {
    const rendered = defaultTableOpen
      ? defaultTableOpen(tokens, idx, options, env, self)
      : self.renderToken(tokens, idx, options);
    return `<div class="overflow-x-auto">${rendered}`;
  };

  const defaultTableClose = renderer.renderer.rules.table_close;
  renderer.renderer.rules.table_close = (tokens, idx, options, env, self) => {
    const rendered = defaultTableClose
      ? defaultTableClose(tokens, idx, options, env, self)
      : self.renderToken(tokens, idx, options);
    return `${rendered}</div>`;
  };

  const defaultLinkOpen = renderer.renderer.rules.link_open;
  renderer.renderer.rules.link_open = (tokens, idx, options, env, self) => {
    const token = tokens[idx];
    if (token) {
      const href = token.attrGet('href') ?? '';
      if (isSafeExternalUrl(href)) {
        token.attrSet('target', '_blank');
        token.attrSet('rel', 'noopener noreferrer');
      }
    }
    return defaultLinkOpen
      ? defaultLinkOpen(tokens, idx, options, env, self)
      : self.renderToken(tokens, idx, options);
  };

  return renderer;
}

const md = createMarkdownRenderer();

const isMarkdown = computed<boolean>(() => {
  const target = (props.file?.path ?? props.path ?? '').toLowerCase();
  const contentType = (props.file?.content_type ?? '').toLowerCase();
  return target.endsWith('.md') || target.endsWith('.markdown') || contentType.includes('markdown');
});

const drawerWidthClass = computed<string>(() => {
  switch (widthMode.value) {
    case 'wide':
      return 'max-w-6xl border-l border-border-strong';
    case 'full':
      return 'max-w-none border-l-0';
    case 'default':
    default:
      return 'max-w-4xl border-l border-border-strong';
  }
});

const sanitizedHtml = computed<string>(() => {
  if (!props.file || !isMarkdown.value) {
    return '';
  }
  return DOMPurify.sanitize(md.render(props.file.content), {
    ADD_ATTR: ['target', 'rel'],
  });
});

const copyButtonLabel = computed<string>(() => {
  switch (copyStatus.value) {
    case 'copied':
      return '복사됨';
    case 'failed':
      return '복사 실패';
    default:
      return '복사';
  }
});

watch(
  [() => props.path, () => props.file?.path],
  () => {
    viewMode.value = 'preview';
    clearCopyFeedback();
  },
);

watch(
  () => props.open,
  (nextOpen, prevOpen) => {
    if (nextOpen && !prevOpen) {
      viewMode.value = 'preview';
      clearCopyFeedback();
    } else if (!nextOpen) {
      clearCopyFeedback();
    }
  },
);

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
  clearCopyFeedback();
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
      <aside
        class="flex h-full w-full flex-col bg-surface shadow-2xl"
        :class="drawerWidthClass"
      >
        <header class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle px-4 py-3">
          <div class="flex min-w-0 flex-1 items-center gap-2">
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

          <div class="flex shrink-0 flex-wrap items-center gap-2">
            <!-- Preview / Raw Mode Toggle (Markdown files only) -->
            <div
              v-if="file && isMarkdown"
              role="group"
              aria-label="보기 모드"
              class="inline-flex items-center rounded-control border border-border-subtle bg-canvas p-0.5"
            >
              <button
                type="button"
                class="cursor-pointer rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
                :class="
                  viewMode === 'preview'
                    ? 'bg-surface text-fg-primary shadow-xs'
                    : 'text-fg-muted hover:text-fg-primary'
                "
                :aria-pressed="viewMode === 'preview'"
                @click="viewMode = 'preview'"
              >
                미리보기
              </button>
              <button
                type="button"
                class="cursor-pointer rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
                :class="
                  viewMode === 'raw'
                    ? 'bg-surface text-fg-primary shadow-xs'
                    : 'text-fg-muted hover:text-fg-primary'
                "
                :aria-pressed="viewMode === 'raw'"
                @click="viewMode = 'raw'"
              >
                원문
              </button>
            </div>

            <!-- Copy Content Button -->
            <button
              v-if="file && !loading"
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-control border px-2 py-1 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
              :class="
                copyStatus === 'copied'
                  ? 'border-status-active-border bg-status-active-bg text-status-active'
                  : copyStatus === 'failed'
                    ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                    : 'border-border-subtle bg-canvas text-fg-secondary hover:border-border-strong hover:text-fg-primary'
              "
              @click="handleCopyContent"
            >
              <Check
                v-if="copyStatus === 'copied'"
                class="h-3.5 w-3.5"
              />
              <Copy
                v-else
                class="h-3.5 w-3.5"
              />
              <span>{{ copyButtonLabel }}</span>
            </button>

            <!-- 3-Step Width Preset Switcher -->
            <div
              role="group"
              aria-label="뷰어 크기"
              class="inline-flex items-center rounded-control border border-border-subtle bg-canvas p-0.5"
            >
              <button
                v-for="opt in WIDTH_OPTIONS"
                :key="opt.id"
                type="button"
                class="cursor-pointer rounded-tag px-2 py-0.5 text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
                :class="
                  widthMode === opt.id
                    ? 'bg-surface text-fg-primary shadow-xs'
                    : 'text-fg-muted hover:text-fg-primary'
                "
                :aria-pressed="widthMode === opt.id"
                @click="setWidthMode(opt.id)"
              >
                {{ opt.label }}
              </button>
            </div>

            <!-- Close Button -->
            <button
              type="button"
              aria-label="Close file preview"
              class="cursor-pointer rounded-control p-1 text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="emit('close')"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
        </header>

        <div class="min-h-0 flex-1 overflow-y-auto p-6 sm:p-8">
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
            v-else-if="file && isMarkdown && viewMode === 'preview'"
            class="space-y-4 text-body leading-relaxed text-fg-primary [&_a]:text-status-info [&_a]:underline [&_a]:underline-offset-2 [&_a]:hover:opacity-85 [&_blockquote]:rounded-r-control [&_blockquote]:border-l-4 [&_blockquote]:border-border-strong [&_blockquote]:bg-surface-subtle [&_blockquote]:px-4 [&_blockquote]:py-2 [&_blockquote]:text-fg-secondary [&_code]:rounded-control [&_code]:bg-code-bg [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:border-b [&_h1]:border-border-subtle [&_h1]:pb-2 [&_h1]:text-page-title [&_h1]:font-bold [&_h2]:border-b [&_h2]:border-border-subtle [&_h2]:pb-1 [&_h2]:pt-2 [&_h2]:text-section-title [&_h2]:font-semibold [&_h3]:pt-1 [&_h3]:text-body [&_h3]:font-semibold [&_h4]:pt-1 [&_h4]:text-body [&_h4]:font-semibold [&_hr]:my-4 [&_hr]:border-border-subtle [&_li]:leading-relaxed [&_ol]:list-decimal [&_ol]:space-y-1 [&_ol]:pl-6 [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-code-bg [&_pre]:p-4 [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_table]:w-full [&_table]:border-collapse [&_table]:text-meta [&_td]:border [&_td]:border-border-subtle [&_td]:px-3 [&_td]:py-2 [&_td]:align-top [&_td]:text-fg-secondary [&_th]:border [&_th]:border-border-subtle [&_th]:bg-surface-subtle [&_th]:px-3 [&_th]:py-2 [&_th]:text-left [&_th]:font-semibold [&_th]:text-fg-primary [&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-6"
            v-html="sanitizedHtml"
          />
          <!-- eslint-enable vue/no-v-html -->
          <pre
            v-else-if="file"
            class="overflow-x-auto whitespace-pre-wrap break-words rounded-panel border border-border-subtle bg-code-bg p-4 font-mono text-code text-fg-primary"
          >{{ file.content }}</pre>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
