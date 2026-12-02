<script setup lang="ts">
import { computed, ref } from 'vue';
import { RotateCcw } from 'lucide-vue-next';
import type { SessionPolicyResponse, SessionView } from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import PolicyRuleList from './PolicyRuleList.vue';

const props = defineProps<{
  session: SessionView | null;
  policy: SessionPolicyResponse | null;
  loading: boolean;
  resetting?: boolean;
  error: string | null;
}>();

const emit = defineEmits<{
  resetViolations: [sessionId: string];
}>();

const eventFilter = ref<'ALL' | 'DENY'>('ALL');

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

function handleReset(): void {
  if (!props.session || props.resetting) {
    return;
  }
  emit('resetViolations', props.session.id);
}
</script>

<template>
  <EmptyState
    v-if="!session"
    title="세션을 선택하세요"
    description="좌측 활성 세션 목록에서 세션을 선택하면 이벤트 로그와 적용 정책을 확인할 수 있습니다."
  />

  <div
    v-else
    class="flex flex-col gap-5 p-5"
  >
    <header class="flex flex-wrap items-start justify-between gap-3 border-b border-border-subtle pb-4">
      <div class="flex flex-col gap-1.5">
        <div class="flex items-center gap-2">
          <h2 class="font-mono text-page-title font-semibold text-fg-primary">
            {{ session.mode }} · {{ session.id }}
          </h2>
          <StatusBadge :label="session.state" />
        </div>
        <div class="flex flex-wrap items-center gap-3 font-mono text-code text-fg-secondary">
          <span>PID: {{ session.pid }}</span>
          <span>Violations: {{ session.violation_count }}</span>
          <span v-if="session.active_handoff_id">Active: {{ session.active_handoff_id }}</span>
        </div>
        <p class="font-mono text-code text-fg-muted">
          {{ session.workspace }}
        </p>
      </div>

      <ActionButton
        variant="danger"
        :loading="resetting"
        :disabled="session.violation_count === 0"
        @click="handleReset"
      >
        <RotateCcw class="h-4 w-4" />
        <span>위반 초기화</span>
      </ActionButton>
    </header>

    <div
      v-if="error"
      class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <section class="flex flex-col gap-3">
      <div class="flex items-center justify-between">
        <h3 class="text-section-title font-semibold text-fg-primary">
          최근 이벤트 ({{ filteredEvents.length }})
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
            <div class="flex items-center gap-2">
              <StatusBadge :label="ev.decision" />
              <span class="font-mono text-code font-semibold text-fg-primary">
                {{ ev.tool }}
              </span>
              <span
                v-if="ev.rule_name"
                class="font-mono text-code text-fg-muted"
              >
                [{{ ev.rule_name }}]
              </span>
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

    <section>
      <PolicyRuleList :policy="policy" />
    </section>
  </div>
</template>
