<script setup lang="ts">
import { computed } from 'vue';
import { AlertTriangle, FileWarning, RotateCcw } from 'lucide-vue-next';
import type { GitFileDiffResponse } from '../../contract/schema';

type DiffLineKind = 'add' | 'del' | 'hunk' | 'meta' | 'context';

interface ParsedDiffLine {
  kind: DiffLineKind;
  oldNum: string;
  newNum: string;
  text: string;
}

const HUNK_HEADER_RE = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/;

const props = withDefaults(
  defineProps<{
    diff: GitFileDiffResponse | null;
    loading?: boolean;
    error?: string | null;
  }>(),
  {
    loading: false,
    error: null,
  },
);

const emit = defineEmits<{
  retry: [];
}>();

const parsedLines = computed<ParsedDiffLine[]>(() => {
  const raw = props.diff?.diff ?? '';
  if (raw.trim() === '') {
    return [];
  }

  const lines = raw.split('\n');
  if (lines.length > 0 && lines[lines.length - 1] === '') {
    lines.pop();
  }

  const out: ParsedDiffLine[] = [];
  let oldLine = 0;
  let newLine = 0;
  let inHunk = false;

  for (const line of lines) {
    if (line.startsWith('@@')) {
      const match = HUNK_HEADER_RE.exec(line);
      if (match) {
        oldLine = Number.parseInt(match[1] ?? '0', 10);
        newLine = Number.parseInt(match[2] ?? '0', 10);
        inHunk = true;
      }
      out.push({ kind: 'hunk', oldNum: '…', newNum: '…', text: line });
      continue;
    }

    if (
      !inHunk ||
      line.startsWith('diff --git ') ||
      line.startsWith('index ') ||
      line.startsWith('--- ') ||
      line.startsWith('+++ ') ||
      line.startsWith('new file mode ') ||
      line.startsWith('deleted file mode ') ||
      line.startsWith('rename from ') ||
      line.startsWith('rename to ') ||
      line.startsWith('\\ No newline')
    ) {
      out.push({ kind: 'meta', oldNum: '', newNum: '', text: line });
      continue;
    }

    if (line.startsWith('+')) {
      out.push({ kind: 'add', oldNum: '', newNum: String(newLine), text: line });
      newLine += 1;
      continue;
    }

    if (line.startsWith('-')) {
      out.push({ kind: 'del', oldNum: String(oldLine), newNum: '', text: line });
      oldLine += 1;
      continue;
    }

    out.push({
      kind: 'context',
      oldNum: String(oldLine),
      newNum: String(newLine),
      text: line,
    });
    oldLine += 1;
    newLine += 1;
  }

  return out;
});

function rowClass(kind: DiffLineKind): string {
  switch (kind) {
    case 'add':
      return 'bg-status-active-bg text-status-active';
    case 'del':
      return 'bg-status-blocked-bg text-status-blocked';
    case 'hunk':
      return 'bg-status-info-bg text-status-info font-semibold';
    case 'meta':
      return 'bg-surface-subtle text-fg-muted';
    case 'context':
    default:
      return 'text-fg-secondary';
  }
}
</script>

<template>
  <div class="overflow-hidden rounded-control border border-border-subtle bg-code-bg">
    <div
      v-if="loading"
      class="px-3.5 py-3 text-meta text-fg-muted"
    >
      Diff를 불러오는 중...
    </div>

    <div
      v-else-if="error"
      class="flex flex-wrap items-center justify-between gap-2 bg-status-blocked-bg px-3.5 py-2.5 text-meta text-status-blocked"
    >
      <span class="inline-flex items-center gap-1.5">
        <AlertTriangle class="h-4 w-4 shrink-0" />
        <span>{{ error }}</span>
      </span>
      <button
        type="button"
        class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-blocked-border bg-surface px-2 py-0.5 text-code font-medium text-status-blocked transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
        @click="emit('retry')"
      >
        <RotateCcw class="h-3 w-3" />
        <span>재시도</span>
      </button>
    </div>

    <div
      v-else-if="diff?.binary"
      class="flex items-center gap-2 px-3.5 py-3 text-meta text-fg-muted"
    >
      <FileWarning class="h-4 w-4 shrink-0 text-status-wait" />
      <span>바이너리 파일은 인라인 텍스트 Diff를 표시할 수 없습니다.</span>
    </div>

    <div
      v-else-if="!diff || parsedLines.length === 0"
      class="px-3.5 py-3 text-meta text-fg-muted"
    >
      선택한 기준({{ diff?.base_ref || 'HEAD' }}) 대비 변경 내용이 없습니다.
    </div>

    <div
      v-else
      class="flex flex-col"
    >
      <div
        v-if="diff.truncated"
        class="flex items-center gap-1.5 border-b border-status-wait-border bg-status-wait-bg px-3.5 py-1.5 text-code font-medium text-status-wait"
      >
        <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
        <span>출력 크기 상한(512 KiB / 4,000줄)을 초과하여 일부만 표시됩니다.</span>
      </div>

      <div class="overflow-x-auto">
        <table class="w-full border-collapse font-mono text-code">
          <tbody>
            <tr
              v-for="(line, idx) in parsedLines"
              :key="idx"
              :class="rowClass(line.kind)"
            >
              <td class="w-10 select-none border-r border-border-subtle px-2 py-0.5 text-right text-fg-muted">
                {{ line.oldNum }}
              </td>
              <td class="w-10 select-none border-r border-border-subtle px-2 py-0.5 text-right text-fg-muted">
                {{ line.newNum }}
              </td>
              <td class="whitespace-pre px-3 py-0.5">
                {{ line.text }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
