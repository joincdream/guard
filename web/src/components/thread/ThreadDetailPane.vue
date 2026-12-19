<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  ArrowLeft,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  RotateCcw,
  Trash2,
} from 'lucide-vue-next';
import type {
  ThreadDetailPaneEmits,
  ThreadDetailPaneProps,
} from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import BoardViewer from './BoardViewer.vue';
import GitDiffPanel from './GitDiffPanel.vue';
import MessageCard from './MessageCard.vue';
import WorkflowGateStrip from './WorkflowGateStrip.vue';

const props = defineProps<ThreadDetailPaneProps>();

const emit = defineEmits<ThreadDetailPaneEmits>();

type DetailTab = 'messages' | 'board' | 'diff';
const activeTab = ref<DetailTab>('messages');

watch(
  () => props.thread?.root_id,
  () => {
    activeTab.value = 'messages';
  },
);

const isThreadClosed = computed(() => props.thread?.thread_status === 'closed');
const isThreadActionPending = computed(
  () => props.thread !== null && props.actionPendingId === props.thread.root_id,
);

const violationEntries = computed(() => {
  if (!props.thread) {
    return [];
  }
  return Object.entries(props.thread.sender_violations).filter(([, count]) => count > 0);
});
</script>

<template>
  <div class="flex flex-col">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-2.5">
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="flex items-center gap-1.5 rounded-control px-2.5 py-1 text-body font-medium text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
          @click="emit('back')"
        >
          <ArrowLeft class="h-4 w-4" />
          <span>{{ backLabel ?? '목록으로' }}</span>
        </button>
        <StatusBadge
          v-if="thread"
          :label="isThreadClosed ? '종료됨' : '진행 중'"
          :tone="isThreadClosed ? 'idle' : 'info'"
        />
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <template v-if="thread">
          <ActionButton
            v-if="isThreadClosed"
            variant="ghost"
            :loading="isThreadActionPending"
            @click="emit('reopenThread', thread.root_id)"
          >
            <RotateCcw class="h-3.5 w-3.5" />
            <span>다시 열기</span>
          </ActionButton>
          <ActionButton
            v-else
            variant="primary"
            :loading="isThreadActionPending"
            @click="emit('closeThread', thread.root_id)"
          >
            <CheckCircle2 class="h-3.5 w-3.5" />
            <span>종료</span>
          </ActionButton>
          <ActionButton
            variant="danger"
            :disabled="isThreadActionPending"
            @click="emit('deleteThread', thread.root_id)"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>삭제</span>
          </ActionButton>
        </template>
        <button
          type="button"
          class="flex items-center gap-1 rounded-control border border-border-subtle px-2.5 py-1 text-meta font-medium transition-colors"
          :class="
            prevRootId
              ? 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
              : 'cursor-not-allowed text-fg-muted opacity-50'
          "
          :disabled="!prevRootId"
          @click="prevRootId && emit('navigate', prevRootId)"
        >
          <ChevronLeft class="h-3.5 w-3.5" />
          <span>이전</span>
        </button>
        <button
          type="button"
          class="flex items-center gap-1 rounded-control border border-border-subtle px-2.5 py-1 text-meta font-medium transition-colors"
          :class="
            nextRootId
              ? 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
              : 'cursor-not-allowed text-fg-muted opacity-50'
          "
          :disabled="!nextRootId"
          @click="nextRootId && emit('navigate', nextRootId)"
        >
          <span>다음</span>
          <ChevronRight class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <div
      v-if="error"
      class="mx-5 mt-4 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="!thread && loading"
      class="p-6 text-body text-fg-secondary"
    >
      스레드 상세를 불러오는 중...
    </div>

    <EmptyState
      v-else-if="!thread && !error"
      title="스레드를 선택하세요"
      description="목록에서 스레드를 선택하면 메시지 타래, 공유 보드, Git Diff를 한 번에 검토할 수 있습니다."
    />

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
          <button
            v-for="[sid, count] in violationEntries"
            :key="sid"
            type="button"
            class="inline-flex cursor-pointer items-center rounded-badge border border-status-blocked-border bg-status-blocked-bg px-2 py-0.5 font-mono text-meta font-medium text-status-blocked transition-opacity hover:opacity-85"
            :title="`세션 ${sid} 상세로 이동`"
            @click="emit('openSession', sid)"
          >
            Session {{ sid.slice(0, 8) }} DENY: {{ count }}
          </button>
        </div>

        <WorkflowGateStrip :workflow-gates="thread.workflow_gates" />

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
        v-if="activeTab === 'messages'"
        class="flex flex-col gap-3"
      >
        <MessageCard
          v-for="msg in thread.messages"
          :key="msg.id"
          :message="msg"
          :action-pending-id="actionPendingId"
          :sessions="sessions"
          :presets="presets"
          @approve="(id, comment, savePreset) => emit('approve', id, comment, savePreset)"
          @manage-presets="emit('managePresets', $event)"
          @reject="emit('reject', $event)"
          @delete-message="emit('deleteMessage', $event)"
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
  </div>
</template>
