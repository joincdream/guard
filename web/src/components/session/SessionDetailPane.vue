<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { ArrowLeft, ExternalLink, Lock, RotateCcw } from 'lucide-vue-next';
import type {
  SessionDetailPaneEmits,
  SessionDetailPaneProps,
} from '../../contract/components';
import { formatElapsed, isSessionWorking } from '../../utils/format';
import ActionButton from '../ui/ActionButton.vue';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<SessionDetailPaneProps>();

const emit = defineEmits<SessionDetailPaneEmits>();

const eventFilter = ref<'ALL' | 'DENY'>('ALL');
const nowMs = ref(Date.now());
let elapsedTimer: ReturnType<typeof setInterval> | undefined;

onMounted(() => {
  elapsedTimer = setInterval(() => {
    nowMs.value = Date.now();
  }, 1000);
});

onBeforeUnmount(() => {
  if (elapsedTimer !== undefined) {
    clearInterval(elapsedTimer);
    elapsedTimer = undefined;
  }
});

const isWorking = computed(() => (props.session ? isSessionWorking(props.session) : false));

const workingElapsed = computed(() => {
  if (!props.session) {
    return '';
  }
  return formatElapsed(props.session.last_activity_at ?? props.session.updated_at, nowMs.value);
});

const lastActivityTimestamp = computed(() => {
  if (!props.session) {
    return '';
  }
  return props.session.last_activity_at ?? props.session.updated_at;
});

const filteredEvents = computed(() => {
  if (!props.session) {
    return [];
  }
  const reversed = [...props.session.events].reverse();
  if (eventFilter.value === 'DENY') {
    return reversed.filter((ev) => ev.decision.toLowerCase() === 'deny');
  }
  return reversed;
});

function isDenyDecision(decision: string): boolean {
  return decision.trim().toLowerCase() === 'deny';
}

function handleReset(): void {
  if (!props.session || props.resetting) {
    return;
  }
  emit('resetViolations', props.session.id);
}
</script>

<template>
  <div class="flex flex-col">
    <div class="flex items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-2.5">
      <button
        type="button"
        class="flex items-center gap-1.5 rounded-control px-2.5 py-1 text-body font-medium text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
        @click="emit('back')"
      >
        <ArrowLeft class="h-4 w-4" />
        <span>{{ backLabel ?? '전체 세션' }}</span>
      </button>
    </div>

    <div
      v-if="error"
      class="mx-5 mt-4 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="!session && loading"
      class="p-6 text-body text-fg-secondary"
    >
      세션 상세를 불러오는 중...
    </div>

    <EmptyState
      v-else-if="!session && !error"
      title="세션을 찾을 수 없습니다"
      description="조회 중인 세션이 종료되었거나 존재하지 않습니다. 전체 세션 목록으로 돌아가 다른 세션을 확인하세요."
    />

    <div
      v-else-if="session"
      class="flex flex-col gap-5 p-5"
    >
      <header class="flex flex-wrap items-start justify-between gap-3 border-b border-border-subtle pb-4">
        <div class="flex flex-col gap-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="font-mono text-page-title font-semibold text-fg-primary">
              {{ session.mode.toUpperCase() }} · {{ session.id }}
            </h2>
            <StatusBadge
              v-if="session.violation_count > 0"
              :label="`DENY ${session.violation_count}`"
              tone="blocked"
            />
            <StatusBadge :label="isWorking ? 'WORKING' : 'IDLE'" />
          </div>
          <div class="flex flex-wrap items-center gap-2 font-mono text-code">
            <span
              class="h-2 w-2 shrink-0 rounded-badge"
              :class="
                session.violation_count > 0
                  ? 'bg-status-blocked'
                  : isWorking
                    ? 'bg-status-active animate-pulse'
                    : 'bg-status-idle'
              "
            />
            <template v-if="isWorking">
              <span class="font-medium text-status-active">WORKING</span>
              <span
                v-if="session.current_tool"
                class="text-fg-primary"
              >
                {{ session.current_tool }}
              </span>
              <span
                v-if="workingElapsed"
                class="text-fg-secondary"
              >
                · {{ workingElapsed }}
              </span>
            </template>
            <template v-else>
              <span class="text-status-idle">IDLE</span>
              <span
                v-if="lastActivityTimestamp"
                class="text-fg-muted"
              >
                · last activity {{ lastActivityTimestamp }}
              </span>
            </template>
          </div>
          <div class="flex flex-wrap items-center gap-3 font-mono text-code text-fg-secondary">
            <span>PID: {{ session.pid }}</span>
            <span>DENY: {{ session.violation_count }}</span>
            <button
              v-if="session.active_handoff_id && session.active_root_id"
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 text-status-info hover:underline"
              @click="emit('openThread', session.active_root_id)"
            >
              <span>Active: {{ session.active_handoff_id }}</span>
              <ExternalLink class="h-3 w-3" />
            </button>
            <span v-else-if="session.active_handoff_id">
              Active: {{ session.active_handoff_id }}
            </span>
          </div>
          <p class="font-mono text-code text-fg-muted">
            {{ session.workspace }}
          </p>
          <div
            v-if="session.allowed_write_paths && session.allowed_write_paths.length > 0"
            class="mt-1 flex flex-wrap items-center gap-1.5"
          >
            <span class="inline-flex items-center gap-1 text-meta font-medium text-fg-secondary">
              <Lock class="h-3.5 w-3.5 text-status-wait" />
              <span>Scope Lock:</span>
            </span>
            <span
              v-for="path in session.allowed_write_paths"
              :key="path"
              class="rounded-control border border-status-info-border bg-status-info-bg px-2 py-0.5 font-mono text-code text-status-info"
            >
              {{ path }}
            </span>
          </div>
        </div>

        <ActionButton
          variant="danger"
          :loading="resetting"
          :disabled="session.violation_count === 0"
          @click="handleReset"
        >
          <RotateCcw class="h-4 w-4" />
          <span>DENY 초기화</span>
        </ActionButton>
      </header>

      <section class="flex flex-col gap-3">
        <div class="flex items-center justify-between">
          <h3 class="text-section-title font-semibold text-fg-primary">
            실시간 도구 호출 로그 ({{ filteredEvents.length }})
          </h3>
          <div class="flex items-center gap-1 rounded-control border border-border-subtle bg-surface p-0.5">
            <button
              type="button"
              class="rounded-control px-2.5 py-1 text-meta font-medium transition-colors"
              :class="
                eventFilter === 'ALL'
                  ? 'bg-surface-active text-fg-primary'
                  : 'text-fg-secondary hover:text-fg-primary'
              "
              @click="eventFilter = 'ALL'"
            >
              ALL
            </button>
            <button
              type="button"
              class="rounded-control px-2.5 py-1 text-meta font-medium transition-colors"
              :class="
                eventFilter === 'DENY'
                  ? 'bg-status-blocked-bg text-status-blocked'
                  : 'text-fg-secondary hover:text-fg-primary'
              "
              @click="eventFilter = 'DENY'"
            >
              DENY
            </button>
          </div>
        </div>

        <div
          v-if="filteredEvents.length === 0"
          class="rounded-panel border border-border-subtle bg-surface p-4 text-meta text-fg-muted"
        >
          표시할 이벤트가 없습니다.
        </div>

        <div
          v-else
          class="flex flex-col gap-2"
        >
          <article
            v-for="(ev, idx) in filteredEvents"
            :key="`${ev.timestamp}-${ev.tool_call_id ?? idx}`"
            class="rounded-panel border border-border-subtle bg-surface p-3"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-2">
                <StatusBadge :label="ev.decision" />
                <span class="font-mono text-code font-semibold text-fg-primary">
                  {{ ev.tool }}
                </span>
                <button
                  v-if="isDenyDecision(ev.decision) && ev.rule_name"
                  type="button"
                  class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code text-status-blocked transition-opacity hover:opacity-85"
                  :title="`정책 규칙 ${ev.rule_name} 보기`"
                  @click="emit('openPolicyRule', session.mode, ev.rule_name)"
                >
                  <span>[{{ ev.rule_name }}]</span>
                  <ExternalLink class="h-3 w-3" />
                </button>
              </div>
              <span class="font-mono text-code text-fg-muted">
                {{ ev.timestamp }}
              </span>
            </div>
            <p class="mt-1.5 break-all font-mono text-code text-fg-secondary">
              {{ ev.target }}
            </p>
            <p
              v-if="ev.reason"
              class="mt-1 text-meta text-status-blocked"
            >
              {{ ev.reason }}
            </p>
          </article>
        </div>
      </section>
    </div>
  </div>
</template>
