<script setup lang="ts">
import { computed, ref } from 'vue';
import { ChevronRight, MessageSquare } from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  ThreadListPaneEmits,
  ThreadListPaneProps,
} from '../../contract/components';
import type { PipelineStageNode, ThreadSummary } from '../../contract/schema';
import { formatNodeLabel } from '../../utils/format';
import EmptyState from '../ui/EmptyState.vue';
import PipelineGraph from './PipelineGraph.vue';

const props = defineProps<ThreadListPaneProps>();
const emit = defineEmits<ThreadListPaneEmits>();

type BoardGroupFilter = 'all' | 'attention' | 'autonomous';

const boardFilter = ref<BoardGroupFilter>('all');

const resolvedModes = computed(() => props.labelModes ?? DEFAULT_LABEL_MODES);

const isClosedBox = computed<boolean>(
  () =>
    props.viewTitle === '종료됨' ||
    (props.threads.length > 0 && props.threads.every((t) => t.thread_status === 'closed')),
);

const isPendingOnlyBox = computed<boolean>(() => props.viewTitle === '승인 대기');

const isOpenBoard = computed<boolean>(() => !isClosedBox.value && !isPendingOnlyBox.value);

function isAttentionThread(thread: ThreadSummary): boolean {
  if (thread.thread_status === 'closed') {
    return false;
  }
  if (thread.has_pending_approval) {
    return true;
  }
  if (thread.pipeline) {
    return thread.pipeline.attention_level !== 'none';
  }
  return false;
}

const attentionThreads = computed<ThreadSummary[]>(() =>
  props.threads.filter((t) => isAttentionThread(t)),
);

const autonomousThreads = computed<ThreadSummary[]>(() =>
  props.threads.filter((t) => !isAttentionThread(t)),
);

const showAttentionGroup = computed<boolean>(
  () =>
    isOpenBoard.value &&
    attentionThreads.value.length > 0 &&
    (boardFilter.value === 'all' || boardFilter.value === 'attention'),
);

const showAutonomousGroup = computed<boolean>(
  () =>
    isOpenBoard.value &&
    autonomousThreads.value.length > 0 &&
    (boardFilter.value === 'all' || boardFilter.value === 'autonomous'),
);

const hasVisibleOpenRows = computed<boolean>(
  () => showAttentionGroup.value || showAutonomousGroup.value,
);

function resolvedStages(thread: ThreadSummary): PipelineStageNode[] {
  if (thread.pipeline && thread.pipeline.stages.length > 0) {
    return thread.pipeline.stages;
  }
  const fromMode = (thread.latest_from.mode ?? '').toLowerCase();
  const toMode = (thread.latest_to.mode ?? '').toLowerCase();
  const hasReceiver = Boolean(toMode && toMode !== 'all');
  const stages: PipelineStageNode[] = [];

  if (fromMode) {
    stages.push({
      step_id: 'step-1',
      step_index: 1,
      mode: fromMode,
      state: !hasReceiver && thread.has_pending_approval ? 'paused' : 'passed',
      is_current: !hasReceiver,
    });
  }
  if (hasReceiver) {
    const idx = stages.length + 1;
    let state: PipelineStageNode['state'] = 'running';
    if (thread.thread_status === 'closed') {
      state = 'passed';
    } else if (thread.has_pending_approval) {
      state = 'paused';
    } else if (toMode === 'human') {
      state = 'passed';
    }
    stages.push({
      step_id: `step-${idx}`,
      step_index: idx,
      mode: toMode,
      state,
      is_current: true,
    });
  }
  return stages;
}

function isBlockedThread(thread: ThreadSummary): boolean {
  return thread.pipeline?.attention_level === 'blocked';
}

function primaryCtaLabel(thread: ThreadSummary): string {
  if (isBlockedThread(thread)) {
    return '원인 · 판단';
  }
  if (thread.pipeline?.focus_stage === 'human' || thread.latest_to.mode?.toLowerCase() === 'human') {
    return '확인 · 종료';
  }
  return '검토 · 전달';
}

function openThreadWithStage(thread: ThreadSummary, stageKey?: string): void {
  const targetStage =
    stageKey ?? thread.pipeline?.focus_step_id ?? thread.pipeline?.focus_stage;
  emit('selectThread', thread.root_id, targetStage);
}
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-border-subtle bg-surface px-5 py-3.5">
      <div class="flex min-w-0 items-baseline gap-3">
        <h2 class="truncate text-page-title font-semibold text-fg-primary">
          {{ viewTitle }}
        </h2>
        <span
          v-if="isOpenBoard"
          class="shrink-0 text-meta text-fg-muted"
        >
          개입 필요 {{ attentionThreads.length }}건 · 자율 진행 {{ autonomousThreads.length }}건
        </span>
        <span
          v-else
          class="shrink-0 font-mono text-meta text-fg-muted"
        >
          {{ threads.length }}건
        </span>
      </div>

      <div
        v-if="isOpenBoard"
        role="group"
        aria-label="보드 필터"
        class="inline-flex items-center rounded-control border border-border-subtle bg-canvas p-0.5"
      >
        <button
          type="button"
          class="cursor-pointer rounded-tag px-2.5 py-1 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
          :class="
            boardFilter === 'all'
              ? 'bg-surface text-fg-primary shadow-xs'
              : 'text-fg-muted hover:text-fg-primary'
          "
          @click="boardFilter = 'all'"
        >
          전체 {{ threads.length }}
        </button>
        <button
          type="button"
          class="cursor-pointer rounded-tag px-2.5 py-1 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
          :class="
            boardFilter === 'attention'
              ? 'bg-surface text-fg-primary shadow-xs'
              : 'text-fg-muted hover:text-fg-primary'
          "
          @click="boardFilter = 'attention'"
        >
          개입 필요 {{ attentionThreads.length }}
        </button>
        <button
          type="button"
          class="cursor-pointer rounded-tag px-2.5 py-1 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
          :class="
            boardFilter === 'autonomous'
              ? 'bg-surface text-fg-primary shadow-xs'
              : 'text-fg-muted hover:text-fg-primary'
          "
          @click="boardFilter = 'autonomous'"
        >
          자율 진행 {{ autonomousThreads.length }}
        </button>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-1.5 border-b border-border-subtle bg-surface px-5 py-2">
      <button
        type="button"
        class="cursor-pointer rounded-badge border px-2.5 py-0.5 font-mono text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          modeFilter === ''
            ? 'border-status-info-border bg-status-info-bg text-status-info'
            : 'border-border-subtle bg-canvas text-fg-secondary hover:border-border-strong hover:text-fg-primary'
        "
        @click="emit('selectModeFilter', '')"
      >
        전체
      </button>
      <button
        v-for="mode in resolvedModes"
        :key="mode"
        type="button"
        class="cursor-pointer rounded-badge border px-2.5 py-0.5 font-mono text-code font-medium uppercase transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
        :class="
          modeFilter.toLowerCase() === mode.toLowerCase()
            ? 'border-status-info-border bg-status-info-bg text-status-info'
            : 'border-border-subtle bg-canvas text-fg-secondary hover:border-border-strong hover:text-fg-primary'
        "
        @click="emit('selectModeFilter', mode)"
      >
        {{ mode.toUpperCase() }}
      </button>
    </div>

    <div
      v-if="loading && threads.length === 0"
      class="p-5 text-meta text-fg-muted"
    >
      스레드 목록을 불러오는 중...
    </div>

    <EmptyState
      v-else-if="threads.length === 0"
      title="표시할 스레드가 없습니다"
      description="필터를 변경하거나 CLI(guard handoff send)로 새 Handoff를 발행해 보세요."
    />

    <!-- OPEN BOARD: 2-Group Split (Attention Cards + Autonomous Unified Panel) -->
    <div
      v-else-if="isOpenBoard"
      class="flex flex-col gap-6 p-5"
    >
      <EmptyState
        v-if="!hasVisibleOpenRows"
        title="선택한 필터에 해당하는 스레드가 없습니다"
        description="상단 필터 탭을 전환해 다른 작업을 확인하세요."
      />

      <section
        v-if="showAttentionGroup"
        aria-label="개입 필요 작업"
        class="flex flex-col gap-3"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-meta font-semibold text-fg-primary">
            <span
              class="h-2 w-2 rounded-badge bg-status-wait-bar"
              aria-hidden="true"
            />
            <span>개입 필요 ({{ attentionThreads.length }})</span>
          </div>
          <span class="text-meta text-fg-muted">
            멈춘 단계를 클릭해 상세 검토로 이동합니다
          </span>
        </div>

        <article
          v-for="thread in attentionThreads"
          :key="thread.root_id"
          class="flex overflow-hidden rounded-panel border bg-surface transition-colors"
          :class="
            selectedRootId === thread.root_id
              ? 'border-focus-ring'
              : 'border-border-subtle hover:border-border-strong'
          "
        >
          <div
            class="w-1 shrink-0"
            :class="isBlockedThread(thread) ? 'bg-status-blocked-bar' : 'bg-status-wait-bar'"
            aria-hidden="true"
          />

          <div class="flex min-w-0 flex-1 flex-col gap-3 px-4 py-3.5">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <button
                type="button"
                class="flex min-w-0 flex-1 cursor-pointer flex-wrap items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-focus-ring"
                @click="openThreadWithStage(thread)"
              >
                <span class="truncate text-section-title font-semibold text-fg-primary">
                  {{ thread.subject }}
                </span>
                <span
                  v-if="thread.pipeline?.has_escalation"
                  class="shrink-0 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked"
                >
                  ESCALATION
                </span>
                <span
                  v-if="(thread.pipeline?.total_deny_count ?? 0) > 0"
                  class="shrink-0 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked"
                >
                  DENY {{ thread.pipeline?.total_deny_count }}
                </span>
                <span
                  v-else-if="thread.pipeline?.attention_reason"
                  class="shrink-0 rounded-tag border px-1.5 py-0.5 text-code font-medium"
                  :class="
                    isBlockedThread(thread)
                      ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                      : 'border-status-wait-border bg-status-wait-bg text-status-wait'
                  "
                >
                  {{ thread.pipeline.attention_reason }}
                </span>
              </button>

              <button
                type="button"
                class="inline-flex shrink-0 cursor-pointer items-center rounded-control px-3 py-1.5 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus-ring"
                :class="
                  isBlockedThread(thread)
                    ? 'bg-action-danger hover:bg-action-danger-hover text-fg-on-accent'
                    : 'bg-action-primary hover:bg-action-primary-hover text-fg-inverse'
                "
                @click="openThreadWithStage(thread)"
              >
                {{ primaryCtaLabel(thread) }}
              </button>
            </div>

            <div class="flex flex-wrap items-center justify-between gap-3">
              <PipelineGraph
                :stages="resolvedStages(thread)"
                :focused-step-id="thread.pipeline?.focus_step_id"
                :attention-level="thread.pipeline?.attention_level"
                :total-steps="thread.pipeline?.total_steps"
                :max-visible-steps="5"
                @select-stage="(stageKey) => openThreadWithStage(thread, stageKey)"
                @expand-trail="openThreadWithStage(thread)"
              />

              <div class="flex shrink-0 items-center gap-2 font-mono text-code text-fg-muted">
                <span>{{ formatNodeLabel(thread.latest_from) }} → {{ formatNodeLabel(thread.latest_to) }}</span>
                <span>·</span>
                <span class="hidden sm:inline">{{ thread.root_id }}</span>
                <span class="hidden sm:inline">·</span>
                <span class="inline-flex items-center gap-1">
                  <MessageSquare class="h-3 w-3" />
                  {{ thread.message_count }}
                </span>
              </div>
            </div>
          </div>
        </article>
      </section>

      <section
        v-if="showAutonomousGroup"
        aria-label="자율 진행 중 작업"
        class="flex flex-col gap-2.5"
      >
        <div class="flex items-center gap-2 text-meta font-semibold text-fg-secondary">
          <span
            class="h-2 w-2 rounded-badge bg-status-active"
            aria-hidden="true"
          />
          <span>자율 진행 중 ({{ autonomousThreads.length }})</span>
        </div>

        <div class="divide-y divide-border-subtle overflow-hidden rounded-panel border border-border-subtle bg-surface">
          <div
            v-for="thread in autonomousThreads"
            :key="thread.root_id"
            class="flex flex-col gap-2.5 px-4 py-3 transition-colors lg:flex-row lg:items-center lg:justify-between"
            :class="
              selectedRootId === thread.root_id
                ? 'bg-surface-active'
                : 'hover:bg-surface-hover'
            "
          >
            <button
              type="button"
              class="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="openThreadWithStage(thread)"
            >
              <span class="truncate text-body font-medium text-fg-primary">
                {{ thread.subject }}
              </span>
            </button>

            <div class="flex flex-wrap items-center justify-between gap-3 lg:justify-end">
              <PipelineGraph
                :stages="resolvedStages(thread)"
                :focused-step-id="thread.pipeline?.focus_step_id"
                :attention-level="thread.pipeline?.attention_level"
                :total-steps="thread.pipeline?.total_steps"
                :max-visible-steps="4"
                compact
                @select-stage="(stageKey) => openThreadWithStage(thread, stageKey)"
                @expand-trail="openThreadWithStage(thread)"
              />

              <button
                type="button"
                class="inline-flex shrink-0 cursor-pointer items-center gap-1 text-meta text-fg-muted hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                @click="openThreadWithStage(thread)"
              >
                <span class="hidden font-mono text-code xl:inline">{{ thread.root_id }}</span>
                <span>상세</span>
                <ChevronRight class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- PENDING APPROVAL ONLY BOX -->
    <div
      v-else-if="isPendingOnlyBox"
      class="flex flex-col gap-3 p-5"
    >
      <article
        v-for="thread in threads"
        :key="thread.root_id"
        class="flex overflow-hidden rounded-panel border bg-surface transition-colors"
        :class="
          selectedRootId === thread.root_id
            ? 'border-focus-ring'
            : 'border-border-subtle hover:border-border-strong'
        "
      >
        <div
          class="w-1 shrink-0"
          :class="isBlockedThread(thread) ? 'bg-status-blocked-bar' : 'bg-status-wait-bar'"
          aria-hidden="true"
        />
        <div class="flex min-w-0 flex-1 flex-col gap-3 px-4 py-3.5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <button
              type="button"
              class="flex min-w-0 flex-1 cursor-pointer flex-wrap items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="openThreadWithStage(thread)"
            >
              <span class="truncate text-section-title font-semibold text-fg-primary">
                {{ thread.subject }}
              </span>
              <span
                v-if="thread.pipeline?.has_escalation"
                class="shrink-0 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked"
              >
                ESCALATION
              </span>
              <span
                v-if="(thread.pipeline?.total_deny_count ?? 0) > 0"
                class="shrink-0 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked"
              >
                DENY {{ thread.pipeline?.total_deny_count }}
              </span>
              <span
                v-else-if="thread.pipeline?.attention_reason"
                class="shrink-0 rounded-tag border px-1.5 py-0.5 text-code font-medium"
                :class="
                  isBlockedThread(thread)
                    ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                    : 'border-status-wait-border bg-status-wait-bg text-status-wait'
                "
              >
                {{ thread.pipeline.attention_reason }}
              </span>
            </button>
            <button
              type="button"
              class="inline-flex shrink-0 cursor-pointer items-center rounded-control px-3 py-1.5 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-focus-ring"
              :class="
                isBlockedThread(thread)
                  ? 'bg-action-danger hover:bg-action-danger-hover text-fg-on-accent'
                  : 'bg-action-primary hover:bg-action-primary-hover text-fg-inverse'
              "
              @click="openThreadWithStage(thread)"
            >
              {{ primaryCtaLabel(thread) }}
            </button>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-3">
            <PipelineGraph
              :stages="resolvedStages(thread)"
              :focused-step-id="thread.pipeline?.focus_step_id"
              :attention-level="thread.pipeline?.attention_level"
              :total-steps="thread.pipeline?.total_steps"
              :max-visible-steps="5"
              @select-stage="(stageKey) => openThreadWithStage(thread, stageKey)"
              @expand-trail="openThreadWithStage(thread)"
            />
            <div class="flex shrink-0 items-center gap-2 font-mono text-code text-fg-muted">
              <span>{{ formatNodeLabel(thread.latest_from) }} → {{ formatNodeLabel(thread.latest_to) }}</span>
              <span>·</span>
              <span>{{ thread.root_id }}</span>
            </div>
          </div>
        </div>
      </article>
    </div>

    <!-- CLOSED BOX -->
    <div
      v-else
      class="p-5"
    >
      <div class="divide-y divide-border-subtle overflow-hidden rounded-panel border border-border-subtle bg-surface">
        <div
          v-for="thread in threads"
          :key="thread.root_id"
          class="flex flex-col gap-2.5 px-4 py-3 transition-colors lg:flex-row lg:items-center lg:justify-between"
          :class="
            selectedRootId === thread.root_id
              ? 'bg-surface-active'
              : 'hover:bg-surface-hover'
          "
        >
          <button
            type="button"
            class="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-left focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="openThreadWithStage(thread)"
          >
            <span class="truncate text-body font-medium text-fg-secondary">
              {{ thread.subject }}
            </span>
          </button>

          <div class="flex flex-wrap items-center justify-between gap-3 lg:justify-end">
            <PipelineGraph
              :stages="resolvedStages(thread)"
              :focused-step-id="thread.pipeline?.focus_step_id"
              :attention-level="thread.pipeline?.attention_level"
              :total-steps="thread.pipeline?.total_steps"
              :max-visible-steps="4"
              compact
              @select-stage="(stageKey) => openThreadWithStage(thread, stageKey)"
              @expand-trail="openThreadWithStage(thread)"
            />
            <button
              type="button"
              class="inline-flex shrink-0 cursor-pointer items-center gap-1 font-mono text-code text-fg-muted hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="openThreadWithStage(thread)"
            >
              <span>{{ thread.root_id }}</span>
              <ChevronRight class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
