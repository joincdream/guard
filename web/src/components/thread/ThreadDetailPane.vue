<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { Message, ThreadDetailResponse } from '../../contract/schema';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import BoardViewer from './BoardViewer.vue';
import GitDiffPanel from './GitDiffPanel.vue';
import MessageCard from './MessageCard.vue';

const props = defineProps<{
  thread: ThreadDetailResponse | null;
  loading: boolean;
  actionPendingId: string | null;
  error: string | null;
}>();

const emit = defineEmits<{
  approve: [id: string];
  reject: [message: Message];
  cancel: [message: Message];
  reply: [message: Message];
  ask: [message: Message];
  openFile: [path: string];
}>();

type DetailTab = 'messages' | 'board' | 'diff';
const activeTab = ref<DetailTab>('messages');

watch(
  () => props.thread?.root_id,
  () => {
    activeTab.value = 'messages';
  },
);

const violationEntries = computed(() => {
  if (!props.thread) {
    return [];
  }
  return Object.entries(props.thread.sender_violations);
});
</script>

<template>
  <EmptyState
    v-if="!thread && !loading"
    title="스레드를 선택하세요"
    description="중앙 목록에서 스레드를 선택하면 메시지 타래, 공유 보드, Git Diff를 한 번에 검토할 수 있습니다."
  />

  <div
    v-else-if="!thread && loading"
    class="p-6 text-body text-fg-secondary"
  >
    스레드 상세를 불러오는 중...
  </div>

  <div
    v-else-if="thread"
    class="flex flex-col gap-4 p-5"
  >
    <header class="flex flex-col gap-2 border-b border-border-subtle pb-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="text-page-title font-semibold text-fg-primary">
          {{ thread.subject }}
        </h2>
        <span class="font-mono text-code text-fg-muted">
          {{ thread.root_id }}
        </span>
      </div>

      <div
        v-if="violationEntries.length > 0"
        class="flex flex-wrap items-center gap-2"
      >
        <StatusBadge
          v-for="[sid, count] in violationEntries"
          :key="sid"
          :label="`Session ${sid.slice(0, 8)} DENY: ${count}`"
          :tone="count > 0 ? 'blocked' : 'idle'"
        />
      </div>

      <nav class="mt-1 flex items-center gap-2">
        <button
          type="button"
          class="rounded-control px-3 py-1.5 text-body font-medium transition-colors"
          :class="
            activeTab === 'messages'
              ? 'bg-surface-active text-fg-primary'
              : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
          "
          @click="activeTab = 'messages'"
        >
          메시지 타래 ({{ thread.messages.length }})
        </button>
        <button
          type="button"
          class="rounded-control px-3 py-1.5 text-body font-medium transition-colors"
          :class="
            activeTab === 'board'
              ? 'bg-surface-active text-fg-primary'
              : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
          "
          @click="activeTab = 'board'"
        >
          공유 보드
        </button>
        <button
          type="button"
          class="rounded-control px-3 py-1.5 text-body font-medium transition-colors"
          :class="
            activeTab === 'diff'
              ? 'bg-surface-active text-fg-primary'
              : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
          "
          @click="activeTab = 'diff'"
        >
          Git Diff
        </button>
      </nav>
    </header>

    <div
      v-if="error"
      class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="activeTab === 'messages'"
      class="flex flex-col gap-3"
    >
      <MessageCard
        v-for="msg in thread.messages"
        :key="msg.id"
        :message="msg"
        :action-pending-id="actionPendingId"
        @approve="emit('approve', $event)"
        @reject="emit('reject', $event)"
        @cancel="emit('cancel', $event)"
        @reply="emit('reply', $event)"
        @ask="emit('ask', $event)"
        @open-file="emit('openFile', $event)"
      />
    </div>

    <BoardViewer
      v-else-if="activeTab === 'board'"
      :board-path="thread.board_path"
      :markdown="thread.board_markdown"
    />

    <GitDiffPanel
      v-else
      :diff="thread.git_diff_stat"
    />
  </div>
</template>
