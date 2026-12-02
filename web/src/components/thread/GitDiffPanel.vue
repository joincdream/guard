<script setup lang="ts">
import { FileDiff } from 'lucide-vue-next';
import type { GitDiffStat } from '../../contract/schema';
import EmptyState from '../ui/EmptyState.vue';

defineProps<{
  diff: GitDiffStat;
}>();
</script>

<template>
  <EmptyState
    v-if="!diff.available"
    title="Git Diff 정보를 사용할 수 없습니다"
    description="워크스페이스가 Git 저장소가 아니거나 diff 조회 시간이 초과되었습니다."
  />

  <EmptyState
    v-else-if="!diff.summary && (!diff.files || diff.files.length === 0)"
    title="커밋되지 않은 변경 사항이 없습니다"
    description="현재 워크스페이스는 깨끗한 상태입니다."
  />

  <div
    v-else
    class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4"
  >
    <div class="flex items-center gap-2 text-section-title font-semibold text-fg-primary">
      <FileDiff class="h-4 w-4 text-status-info" />
      <span>Uncommitted Changes</span>
    </div>

    <p
      v-if="diff.summary"
      class="font-mono text-code text-status-info"
    >
      {{ diff.summary }}
    </p>

    <ul
      v-if="diff.files && diff.files.length > 0"
      class="flex flex-col gap-1 border-t border-border-subtle pt-3"
    >
      <li
        v-for="file in diff.files"
        :key="file"
        class="rounded-control bg-canvas px-2.5 py-1 font-mono text-code text-fg-secondary"
      >
        {{ file }}
      </li>
    </ul>
  </div>
</template>
