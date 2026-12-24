<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { Code2, Eye, GitBranch } from 'lucide-vue-next';
import {
  renderMermaidDiagram,
  type MermaidTheme,
} from '../../utils/mermaidRenderer';

type MermaidStatus = 'loading' | 'ready' | 'error';

const props = defineProps<{
  source: string;
}>();

const status = ref<MermaidStatus>('loading');
const svgHtml = ref<string>('');
const errorMessage = ref<string>('');
const showSource = ref<boolean>(false);

let renderGen = 0;
let unmounted = false;
let currentTheme: MermaidTheme = readCurrentTheme();
let themeObserver: MutationObserver | null = null;

function readCurrentTheme(): MermaidTheme {
  if (
    typeof document !== 'undefined' &&
    document.documentElement?.dataset?.theme === 'dark'
  ) {
    return 'dark';
  }
  return 'default';
}

function extractRenderError(err: unknown): string {
  if (err instanceof Error && err.message.trim() !== '') {
    return err.message.trim();
  }
  if (typeof err === 'string' && err.trim() !== '') {
    return err.trim();
  }
  return '알 수 없는 Mermaid 렌더링 오류가 발생했습니다.';
}

async function renderDiagram(): Promise<void> {
  if (unmounted) {
    return;
  }
  renderGen += 1;
  const reqGen = renderGen;
  status.value = 'loading';
  errorMessage.value = '';

  try {
    const svg = await renderMermaidDiagram(props.source, currentTheme);
    if (unmounted || reqGen !== renderGen) {
      return;
    }
    svgHtml.value = svg;
    status.value = 'ready';
  } catch (err: unknown) {
    if (unmounted || reqGen !== renderGen) {
      return;
    }
    svgHtml.value = '';
    errorMessage.value = extractRenderError(err);
    status.value = 'error';
  }
}

watch(
  () => props.source,
  () => {
    showSource.value = false;
    void renderDiagram();
  },
);

onMounted(() => {
  currentTheme = readCurrentTheme();
  void renderDiagram();

  if (typeof MutationObserver !== 'undefined' && typeof document !== 'undefined' && document.documentElement) {
    themeObserver = new MutationObserver(() => {
      const nextTheme = readCurrentTheme();
      if (nextTheme !== currentTheme) {
        currentTheme = nextTheme;
        void renderDiagram();
      }
    });
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    });
  }
});

onBeforeUnmount(() => {
  unmounted = true;
  renderGen += 1;
  if (themeObserver !== null) {
    themeObserver.disconnect();
    themeObserver = null;
  }
});
</script>

<template>
  <div class="overflow-hidden rounded-panel border border-border-subtle bg-surface">
    <div class="flex items-center justify-between gap-2 border-b border-border-subtle bg-surface-subtle px-3 py-1.5">
      <span class="inline-flex items-center gap-1.5 font-mono text-code font-medium text-fg-secondary">
        <GitBranch class="h-3.5 w-3.5 text-status-info" />
        <span>Mermaid</span>
      </span>
      <button
        type="button"
        class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
        :aria-pressed="showSource"
        @click="showSource = !showSource"
      >
        <Eye
          v-if="showSource"
          class="h-3 w-3"
        />
        <Code2
          v-else
          class="h-3 w-3"
        />
        <span>{{ showSource ? '차트 보기' : '코드 보기' }}</span>
      </button>
    </div>

    <pre
      v-if="showSource"
      class="overflow-x-auto whitespace-pre-wrap break-words bg-code-bg p-4 font-mono text-code text-fg-primary"
    >{{ source }}</pre>

    <div
      v-else-if="status === 'loading'"
      class="bg-surface p-4 text-meta text-fg-muted"
    >
      다이어그램을 렌더링하는 중...
    </div>

    <div
      v-else-if="status === 'error'"
      class="flex flex-col"
    >
      <div class="flex flex-col gap-1 border-b border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked">
        <span class="font-semibold">Mermaid 차트를 렌더링할 수 없습니다</span>
        <span
          v-if="errorMessage"
          class="font-mono text-code break-words"
        >
          {{ errorMessage }}
        </span>
      </div>
      <pre class="overflow-x-auto whitespace-pre-wrap break-words bg-code-bg p-4 font-mono text-code text-fg-primary">{{ source }}</pre>
    </div>

    <!-- eslint-disable vue/no-v-html -->
    <div
      v-else
      class="overflow-x-auto bg-surface p-4 [&_svg]:mx-auto [&_svg]:h-auto [&_svg]:max-w-full"
      v-html="svgHtml"
    />
    <!-- eslint-enable vue/no-v-html -->
  </div>
</template>
