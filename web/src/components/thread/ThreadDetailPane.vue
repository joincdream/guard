<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  ArrowLeft,
  CheckCircle2,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  RotateCcw,
  Trash2,
} from 'lucide-vue-next';
import type {
  ThreadDetailPaneEmits,
  ThreadDetailPaneProps,
} from '../../contract/components';
import type {
  Message,
  PipelineStageNode,
  SessionOutputResponse,
  SessionView,
} from '../../contract/schema';
import { normalizeMessageStatus } from '../../utils/format';
import ActionButton from '../ui/ActionButton.vue';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import BoardViewer from './BoardViewer.vue';
import DecisionSummaryCard from './DecisionSummaryCard.vue';
import GitDiffPanel from './GitDiffPanel.vue';
import MessageCard from './MessageCard.vue';
import PipelineGraph from './PipelineGraph.vue';
import StageInspector from './StageInspector.vue';
import WorkflowGateStrip from './WorkflowGateStrip.vue';

const props = defineProps<ThreadDetailPaneProps>();
const emit = defineEmits<ThreadDetailPaneEmits>();

const focusedStepKey = ref<string | null>(null);
const messagesOpen = ref<boolean>(false);
const diffOpen = ref<boolean>(false);
const boardOpen = ref<boolean>(false);

const pipelineStages = computed<PipelineStageNode[]>(
  () => props.thread?.pipeline?.stages ?? [],
);

function findStageByKey(
  key: string | null,
  stages: PipelineStageNode[],
): PipelineStageNode | null {
  if (!key || stages.length === 0) {
    return null;
  }
  const byStepId = stages.find((s) => s.step_id === key);
  if (byStepId) {
    return byStepId;
  }
  const norm = key.toLowerCase();
  for (let i = stages.length - 1; i >= 0; i -= 1) {
    if (stages[i]!.mode.toLowerCase() === norm) {
      return stages[i]!;
    }
  }
  return null;
}

function resolveDefaultFocusStepKey(): string | null {
  if (props.initialFocusStage) {
    return props.initialFocusStage;
  }
  const focusStepId = props.thread?.pipeline?.focus_step_id;
  if (focusStepId) {
    return focusStepId;
  }
  const focusStage = props.thread?.pipeline?.focus_stage;
  if (focusStage) {
    return focusStage;
  }
  const stages = pipelineStages.value;
  if (stages.length > 0) {
    const last = stages[stages.length - 1]!;
    return last.step_id ?? last.mode;
  }
  return null;
}

watch(
  [() => props.thread?.root_id, () => props.initialFocusStage],
  () => {
    focusedStepKey.value = resolveDefaultFocusStepKey();
    messagesOpen.value = false;
    diffOpen.value = false;
    boardOpen.value = false;
  },
  { immediate: true },
);

watch(
  () => pipelineStages.value,
  (nextStages, prevStages) => {
    if (nextStages.length === 0) {
      return;
    }
    const prevLast =
      prevStages && prevStages.length > 0 ? prevStages[prevStages.length - 1] ?? null : null;
    const prevFocusedNode = prevStages ? findStageByKey(focusedStepKey.value, prevStages) : null;
    const wasViewingLatest =
      prevLast !== null &&
      prevFocusedNode !== null &&
      ((prevLast.step_id && prevFocusedNode.step_id === prevLast.step_id) ||
        prevFocusedNode === prevLast);
    const stillExists = findStageByKey(focusedStepKey.value, nextStages) !== null;

    if (!focusedStepKey.value || !stillExists || wasViewingLatest) {
      const nextDefault =
        props.thread?.pipeline?.focus_step_id ??
        nextStages[nextStages.length - 1]?.step_id ??
        props.thread?.pipeline?.focus_stage ??
        nextStages[nextStages.length - 1]?.mode ??
        null;
      focusedStepKey.value = nextDefault;
    }
  },
);

const isThreadClosed = computed(() => props.thread?.thread_status === 'closed');
const isThreadActionPending = computed(
  () => props.thread !== null && props.actionPendingId === props.thread.root_id,
);

function parseTimestampMs(raw: string | undefined): number {
  if (!raw) {
    return 0;
  }
  const ms = Date.parse(raw);
  return Number.isNaN(ms) ? 0 : ms;
}

const pendingMessages = computed<Message[]>(() => {
  if (!props.thread || isThreadClosed.value) {
    return [];
  }
  return props.thread.messages
    .filter((m) => normalizeMessageStatus(m.status) === 'pending_approval')
    .sort((a, b) => {
      const createdDiff = parseTimestampMs(b.created_at) - parseTimestampMs(a.created_at);
      if (createdDiff !== 0) {
        return createdDiff;
      }
      const updatedDiff = parseTimestampMs(b.updated_at) - parseTimestampMs(a.updated_at);
      if (updatedDiff !== 0) {
        return updatedDiff;
      }
      return b.id.localeCompare(a.id);
    });
});

const primaryPendingMessage = computed<Message | null>(
  () => pendingMessages.value[0] ?? null,
);

const extraPendingCount = computed<number>(() =>
  Math.max(0, pendingMessages.value.length - 1),
);

const closedPendingCount = computed<number>(() => {
  if (!props.thread || !isThreadClosed.value) {
    return 0;
  }
  return props.thread.messages.filter(
    (m) => normalizeMessageStatus(m.status) === 'pending_approval',
  ).length;
});

const resolvedFocusedNode = computed<PipelineStageNode | null>(() =>
  findStageByKey(focusedStepKey.value, pipelineStages.value),
);

const selectedStageNode = computed<PipelineStageNode | null>(
  () => resolvedFocusedNode.value,
);

const selectedStageIndex = computed<number>(() => {
  const node = selectedStageNode.value;
  if (!node) {
    return -1;
  }
  return pipelineStages.value.findIndex((s) =>
    node.step_id ? s.step_id === node.step_id : s === node,
  );
});

const prevStageNode = computed<PipelineStageNode | null>(() => {
  const idx = selectedStageIndex.value;
  if (idx <= 0) {
    return null;
  }
  return pipelineStages.value[idx - 1] ?? null;
});

const boundSession = computed<SessionView | null>(() => {
  const sid = selectedStageNode.value?.session_id?.trim();
  if (!sid) {
    return null;
  }
  return props.sessions.find((s) => s.id === sid) ?? null;
});

const boundSessionOutput = computed<SessionOutputResponse | null>(() => {
  const sid = boundSession.value?.id;
  if (!sid || !props.sessionOutputs) {
    return null;
  }
  return props.sessionOutputs[sid] ?? null;
});

watch(
  [() => selectedStageNode.value?.is_current, () => boundSession.value?.id, isThreadClosed],
  ([isCurrent, sid, closed]) => {
    if (isCurrent && sid && !closed) {
      emit('refreshSessionOutput', sid);
    }
  },
  { immediate: true },
);

const totalStepsCount = computed<number>(
  () => props.thread?.pipeline?.total_steps ?? pipelineStages.value.length,
);

const currentStepNode = computed<PipelineStageNode | null>(() => {
  const stages = pipelineStages.value;
  if (stages.length === 0) {
    return null;
  }
  return stages.find((s) => s.is_current) ?? stages[stages.length - 1] ?? null;
});

const diffFilesCount = computed<number>(() => {
  if (props.thread?.change_audit?.available) {
    return props.thread.change_audit.total_files;
  }
  return props.thread?.git_diff_stat.files?.length ?? 0;
});

const allLevel3Expanded = computed<boolean>(
  () => messagesOpen.value && diffOpen.value && boardOpen.value,
);

function handleSelectStage(stageKey: string): void {
  focusedStepKey.value = stageKey;
}

function toggleAllLevel3(): void {
  const next = !allLevel3Expanded.value;
  messagesOpen.value = next;
  diffOpen.value = next;
  boardOpen.value = next;
}
</script>

<template>
  <div class="flex flex-col">
    <!-- Top Action Bar -->
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-2.5">
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="flex cursor-pointer items-center gap-1.5 rounded-control px-2.5 py-1 text-body font-medium text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
          @click="emit('back')"
        >
          <ArrowLeft class="h-4 w-4" />
          <span>{{ backLabel ?? '보드' }}</span>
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
          class="flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle px-2.5 py-1 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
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
          class="flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle px-2.5 py-1 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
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
      description="목록에서 스레드를 선택하면 파이프라인 단계, 의사결정 카드, 심층 근거를 한 번에 검토할 수 있습니다."
    />

    <div
      v-else-if="thread"
      class="flex flex-col gap-5 p-5"
    >
      <!-- Thread Header & Integrated Pipeline Stepper -->
      <header class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-page-title font-semibold text-fg-primary">
            {{ thread.subject }}
          </h2>
          <span class="font-mono text-code text-fg-muted">
            {{ thread.root_id }}
          </span>
        </div>

        <div
          v-if="pipelineStages.length > 0"
          class="flex flex-col gap-2"
        >
          <div
            v-if="pipelineStages.length >= 2 && currentStepNode"
            class="flex items-center justify-between gap-2 text-code text-fg-muted"
          >
            <span>실행 트레일</span>
            <span class="font-mono">
              총 {{ totalStepsCount }}단계 · 현재 #{{ currentStepNode.step_index ?? pipelineStages.length }} {{ currentStepNode.mode.toUpperCase() }}
            </span>
          </div>
          <PipelineGraph
            :stages="pipelineStages"
            :focused-step-id="resolvedFocusedNode?.step_id ?? null"
            :focused-stage="resolvedFocusedNode ? null : focusedStepKey"
            @select-stage="handleSelectStage"
          />
        </div>

        <WorkflowGateStrip :workflow-gates="thread.workflow_gates" />
      </header>

      <!-- Closed thread notice when unresolved agent pending_approval tickets remain (AG-20) -->
      <div
        v-if="isThreadClosed && closedPendingCount > 0"
        role="status"
        class="flex flex-wrap items-center justify-between gap-3 rounded-panel border border-status-wait-border bg-status-wait-bg px-4 py-3 text-meta text-status-wait"
      >
        <span>
          이 스레드는 종료 상태이며 미처리 승인 대기 핸드오프 {{ closedPendingCount }}건이 있습니다. 처리가 필요하면 스레드를 다시 열어주세요.
        </span>
        <ActionButton
          variant="ghost"
          :loading="isThreadActionPending"
          @click="emit('reopenThread', thread.root_id)"
        >
          <RotateCcw class="h-3.5 w-3.5" />
          <span>다시 열기</span>
        </ActionButton>
      </div>

      <!-- Level 2-A: Compact Decision Action Bar (integrated above StageInspector Left/Right I/O) -->
      <DecisionSummaryCard
        v-if="primaryPendingMessage"
        :thread="thread"
        :target-message="primaryPendingMessage"
        :extra-pending-count="extraPendingCount"
        :sessions="sessions"
        :presets="presets"
        :action-pending-id="actionPendingId"
        :compact="Boolean(selectedStageNode)"
        @approve="(id, comment, savePreset) => emit('approve', id, comment, savePreset)"
        @approve-and-close="(id, rootId) => emit('approveAndClose', id, rootId)"
        @reject="emit('reject', $event)"
        @manage-presets="emit('managePresets', $event)"
        @open-file="emit('openFile', $event)"
        @open-session="emit('openSession', $event)"
      />

      <!-- Level 2-B: Stage Inspector (Left/Right I/O Comparison + Live Session Output + Bottom Guardrails) -->
      <StageInspector
        v-if="selectedStageNode"
        :stage="selectedStageNode"
        :thread-status="thread.thread_status"
        :prev-stage="prevStageNode"
        :thread-subject="thread.subject"
        :git-diff="thread.git_diff_stat"
        :bound-session="boundSession"
        :session-output="boundSessionOutput"
        :session-output-loading="boundSession !== null && sessionOutputLoadingId === boundSession.id"
        :sending-prompt="boundSession !== null && sendingPromptSessionId === boundSession.id"
        :prompt-error="promptError ?? null"
        @open-file="emit('openFile', $event)"
        @open-policy-rule="(mode, ruleName) => emit('openPolicyRule', mode, ruleName)"
        @open-session="emit('openSession', $event)"
        @refresh-output="emit('refreshSessionOutput', $event)"
        @send-prompt="(sid, text) => emit('sendSessionPrompt', sid, text)"
        @pause-session="emit('pauseSession', $event)"
        @open-terminal="emit('openTerminal', $event)"
      />

      <!-- Level 3: Deep Evidence Accordions (Collapsed by default) -->
      <section
        aria-label="심층 근거"
        class="flex flex-col gap-2.5"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="text-meta font-semibold text-fg-secondary">
            심층 근거 (필요 시 펼침)
          </span>
          <button
            type="button"
            class="cursor-pointer rounded-control border border-border-subtle bg-surface px-2.5 py-1 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="toggleAllLevel3"
          >
            {{ allLevel3Expanded ? '모두 접기' : '모두 펼치기' }}
          </button>
        </div>

        <!-- Accordion 1: Raw Message Thread -->
        <div class="overflow-hidden rounded-panel border border-border-subtle bg-surface">
          <button
            type="button"
            class="flex w-full cursor-pointer items-center justify-between gap-2 px-4 py-3 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
            :aria-expanded="messagesOpen"
            @click="messagesOpen = !messagesOpen"
          >
            <div class="flex items-center gap-2">
              <ChevronDown
                v-if="messagesOpen"
                class="h-4 w-4 text-fg-muted"
              />
              <ChevronRight
                v-else
                class="h-4 w-4 text-fg-muted"
              />
              <span class="text-body font-medium text-fg-primary">
                메시지 타래 원문 ({{ thread.messages.length }}건)
              </span>
            </div>
            <span class="font-mono text-code text-fg-muted">
              {{ messagesOpen ? '접기' : '펼치기' }}
            </span>
          </button>
          <div
            v-if="messagesOpen"
            class="flex flex-col gap-3 border-t border-border-subtle bg-canvas p-4"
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
        </div>

        <!-- Accordion 2: Change Audit & On-Demand Git Diff (AG-13) -->
        <div class="overflow-hidden rounded-panel border border-border-subtle bg-surface">
          <button
            type="button"
            class="flex w-full cursor-pointer items-center justify-between gap-2 px-4 py-3 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
            :aria-expanded="diffOpen"
            @click="diffOpen = !diffOpen"
          >
            <div class="flex flex-wrap items-center gap-2">
              <ChevronDown
                v-if="diffOpen"
                class="h-4 w-4 text-fg-muted"
              />
              <ChevronRight
                v-else
                class="h-4 w-4 text-fg-muted"
              />
              <span class="text-body font-medium text-fg-primary">
                변경 감사 &amp; Diff ({{ diffFilesCount }} files)
              </span>
              <span
                v-if="(thread.change_audit?.out_of_targets_count ?? 0) > 0"
                class="rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked"
              >
                범위 외 {{ thread.change_audit?.out_of_targets_count }}건
              </span>
              <span
                v-if="(thread.change_audit?.high_risk_count ?? 0) > 0"
                class="rounded-tag border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-wait"
              >
                민감 경계 {{ thread.change_audit?.high_risk_count }}건
              </span>
              <span
                v-if="
                  thread.change_audit?.has_targets &&
                    (thread.change_audit?.total_files ?? 0) > 0 &&
                    (thread.change_audit?.out_of_targets_count ?? 0) === 0 &&
                    (thread.change_audit?.high_risk_count ?? 0) === 0
                "
                class="rounded-tag border border-status-active-border bg-status-active-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-active"
              >
                범위 내 {{ thread.change_audit.in_targets_count }}/{{ thread.change_audit.total_files }}
              </span>
            </div>
            <span class="font-mono text-code text-fg-muted">
              {{ diffOpen ? '접기' : '펼치기' }}
            </span>
          </button>
          <div
            v-if="diffOpen"
            class="border-t border-border-subtle bg-canvas p-4"
          >
            <GitDiffPanel
              :diff="thread.git_diff_stat"
              :audit="thread.change_audit ?? null"
              :load-file-diff="loadFileDiff"
              @open-file="emit('openFile', $event)"
            />
          </div>
        </div>

        <!-- Accordion 3: Shared Board Markdown -->
        <div class="overflow-hidden rounded-panel border border-border-subtle bg-surface">
          <button
            type="button"
            class="flex w-full cursor-pointer items-center justify-between gap-2 px-4 py-3 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
            :aria-expanded="boardOpen"
            @click="boardOpen = !boardOpen"
          >
            <div class="flex items-center gap-2">
              <ChevronDown
                v-if="boardOpen"
                class="h-4 w-4 text-fg-muted"
              />
              <ChevronRight
                v-else
                class="h-4 w-4 text-fg-muted"
              />
              <span class="text-body font-medium text-fg-primary">
                공유 보드 원문
              </span>
              <span class="hidden font-mono text-code text-fg-muted sm:inline">
                ({{ thread.board_path }})
              </span>
            </div>
            <span class="font-mono text-code text-fg-muted">
              {{ boardOpen ? '접기' : '펼치기' }}
            </span>
          </button>
          <div
            v-if="boardOpen"
            class="border-t border-border-subtle bg-canvas p-4"
          >
            <BoardViewer
              :board-path="thread.board_path"
              :markdown="thread.board_markdown"
            />
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
