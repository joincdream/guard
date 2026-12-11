<script setup lang="ts">
import { computed } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import {
  ArrowRight,
  Check,
  FileText,
  Lock,
  MessageSquarePlus,
  Trash2,
  XCircle,
} from 'lucide-vue-next';
import type { Message } from '../../contract/schema';
import {
  formatNodeLabel,
  formatNodeTooltip,
  normalizeMessageStatus,
} from '../../utils/format';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
});

const props = defineProps<{
  message: Message;
  actionPendingId: string | null;
}>();

const emit = defineEmits<{
  approve: [id: string];
  approveWithComment: [message: Message];
  reject: [message: Message];
  deleteMessage: [message: Message];
  openFile: [path: string];
}>();

const isPending = computed(() => props.actionPendingId === props.message.id);
const normalizedStatus = computed(() => normalizeMessageStatus(props.message.status));
const canApproveOrReject = computed(() => normalizedStatus.value === 'pending_approval');

const statusBadge = computed<{ label: string; tone: 'wait' | 'active' | 'blocked' | 'idle' }>(() => {
  switch (normalizedStatus.value) {
    case 'pending_approval':
      return { label: '승인 대기', tone: 'wait' };
    case 'sent':
      return { label: '전달 완료', tone: 'active' };
    case 'rejected':
      return { label: '반려됨', tone: 'blocked' };
    default:
      return { label: normalizedStatus.value, tone: 'idle' };
  }
});

const payloadHtml = computed<string>(() => {
  const raw = props.message.payload?.trim() ?? '';
  if (raw === '') {
    return '';
  }
  return DOMPurify.sanitize(md.render(raw));
});

const resolutionSummaryHtml = computed<string>(() => {
  const raw = props.message.resolution?.summary?.trim() ?? '';
  if (raw === '') {
    return '';
  }
  return DOMPurify.sanitize(md.render(raw));
});

const isLongLegacySummary = computed<boolean>(() => {
  const hasPayload = (props.message.payload?.trim() ?? '') !== '';
  return !hasPayload && props.message.summary.length > 100;
});
</script>

<template>
  <article class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4">
    <header class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle pb-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <StatusBadge
          :label="statusBadge.label"
          :tone="statusBadge.tone"
        />
        <StatusBadge :label="message.type" />
        <span class="flex items-center gap-1 font-mono text-code font-semibold text-fg-primary">
          <span :title="formatNodeTooltip(message.from)">
            {{ formatNodeLabel(message.from) }}
          </span>
          <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
          <span :title="formatNodeTooltip(message.to)">
            {{ formatNodeLabel(message.to) }}
          </span>
        </span>
      </div>
      <div class="flex items-center gap-2 font-mono text-code text-fg-muted">
        <span>{{ message.id }}</span>
        <span>{{ message.created_at }}</span>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-control border border-border-subtle px-2 py-0.5 font-sans text-meta text-fg-secondary transition-colors hover:border-status-blocked-border hover:bg-status-blocked-bg hover:text-status-blocked disabled:cursor-not-allowed disabled:opacity-50"
          :disabled="isPending"
          title="이 메시지만 삭제합니다"
          @click="emit('deleteMessage', message)"
        >
          <Trash2 class="h-3 w-3" />
          <span>삭제</span>
        </button>
      </div>
    </header>

    <h3
      class="whitespace-pre-wrap break-words text-fg-primary"
      :class="
        isLongLegacySummary
          ? 'text-body leading-relaxed font-medium'
          : 'text-section-title font-semibold'
      "
    >
      {{ message.summary }}
    </h3>

    <!-- eslint-disable vue/no-v-html -->
    <div
      v-if="payloadHtml !== ''"
      class="space-y-2.5 rounded-control border border-border-subtle bg-canvas p-3.5 text-body leading-relaxed text-fg-primary [&_code]:rounded-control [&_code]:bg-surface [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:text-page-title [&_h1]:font-bold [&_h2]:text-section-title [&_h2]:font-semibold [&_h3]:text-section-title [&_h3]:font-semibold [&_ol]:list-decimal [&_ol]:space-y-1 [&_ol]:pl-5 [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-surface [&_pre]:p-3 [&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-5"
      v-html="payloadHtml"
    />
    <!-- eslint-enable vue/no-v-html -->

    <div
      v-if="message.details"
      class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3 text-meta"
    >
      <div v-if="message.details.goal">
        <span class="font-semibold text-fg-secondary">Goal: </span>
        <span class="text-fg-primary">{{ message.details.goal }}</span>
      </div>
      <div v-if="message.details.changes_summary">
        <span class="font-semibold text-fg-secondary">Changes: </span>
        <span class="text-fg-primary">{{ message.details.changes_summary }}</span>
      </div>
      <div v-if="message.details.acceptance_criteria && message.details.acceptance_criteria.length > 0">
        <p class="font-semibold text-fg-secondary">
          Acceptance Criteria
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="item in message.details.acceptance_criteria"
            :key="item"
          >
            {{ item }}
          </li>
        </ul>
      </div>
      <div v-if="message.details.questions && message.details.questions.length > 0">
        <p class="font-semibold text-fg-secondary">
          Questions
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="q in message.details.questions"
            :key="q"
          >
            {{ q }}
          </li>
        </ul>
      </div>
    </div>

    <div
      v-if="message.targets && message.targets.length > 0"
      class="flex flex-col gap-1.5"
    >
      <span class="flex items-center gap-1 text-meta font-medium text-fg-secondary">
        <Lock class="h-3.5 w-3.5 text-status-wait" />
        <span>Scope Lock Targets</span>
      </span>
      <div class="flex flex-wrap gap-1.5">
        <span
          v-for="target in message.targets"
          :key="target"
          class="rounded-control border border-status-wait-border bg-status-wait-bg px-2 py-0.5 font-mono text-code text-status-wait"
        >
          {{ target }}
        </span>
      </div>
    </div>

    <div
      v-if="message.references && message.references.length > 0"
      class="flex flex-col gap-1.5"
    >
      <span class="text-meta font-medium text-fg-secondary">
        References
      </span>
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="refPath in message.references"
          :key="refPath"
          type="button"
          class="inline-flex items-center gap-1 rounded-control border border-border-strong bg-surface-elevated px-2 py-1 font-mono text-code text-status-info hover:bg-surface-active"
          @click="emit('openFile', refPath)"
        >
          <FileText class="h-3.5 w-3.5" />
          <span>{{ refPath }}</span>
        </button>
      </div>
    </div>

    <div
      v-if="message.approve_comment"
      class="rounded-control border border-status-active-border bg-status-active-bg px-3 py-2 text-meta text-status-active"
    >
      <span class="font-semibold">승인 코멘트:</span>
      <span class="whitespace-pre-wrap break-words">{{ message.approve_comment }}</span>
    </div>

    <div
      v-if="message.reject_reason"
      class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      반려 사유: {{ message.reject_reason }}
    </div>

    <div
      v-if="message.resolution"
      class="flex flex-col gap-1.5 rounded-control border border-status-active-border bg-status-active-bg px-3 py-2 text-meta text-status-active"
    >
      <span class="font-mono text-code font-semibold">[{{ message.resolution.outcome }}]</span>
      <!-- eslint-disable vue/no-v-html -->
      <div
        v-if="resolutionSummaryHtml !== ''"
        class="space-y-1.5 text-body leading-relaxed text-fg-primary [&_code]:rounded-control [&_code]:bg-canvas [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_ol]:list-decimal [&_ol]:space-y-0.5 [&_ol]:pl-5 [&_pre]:overflow-x-auto [&_pre]:rounded-panel [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-canvas [&_pre]:p-2.5 [&_ul]:list-disc [&_ul]:space-y-0.5 [&_ul]:pl-5"
        v-html="resolutionSummaryHtml"
      />
      <!-- eslint-enable vue/no-v-html -->
    </div>

    <details
      v-if="message.history && message.history.length > 0"
      class="rounded-control border border-border-subtle bg-canvas px-3 py-2"
    >
      <summary class="cursor-pointer text-meta font-medium text-fg-secondary">
        상태 변경 이력 ({{ message.history.length }})
      </summary>
      <ul class="mt-2 space-y-1 font-mono text-code text-fg-muted">
        <li
          v-for="(tr, idx) in message.history"
          :key="`${tr.timestamp}-${idx}`"
        >
          {{ tr.timestamp }} · {{ tr.from || 'init' }} → {{ tr.to }} ({{ tr.actor }})
          <span v-if="tr.note">· {{ tr.note }}</span>
        </li>
      </ul>
    </details>

    <footer
      v-if="canApproveOrReject"
      class="flex flex-wrap items-center gap-2 border-t border-border-subtle pt-3"
    >
      <ActionButton
        variant="approve"
        :loading="isPending"
        @click="emit('approve', message.id)"
      >
        <Check class="h-4 w-4" />
        <span>승인</span>
      </ActionButton>
      <ActionButton
        variant="ghost"
        :disabled="isPending"
        @click="emit('approveWithComment', message)"
      >
        <MessageSquarePlus class="h-4 w-4" />
        <span>코멘트 승인</span>
      </ActionButton>
      <ActionButton
        variant="danger"
        :disabled="isPending"
        @click="emit('reject', message)"
      >
        <XCircle class="h-4 w-4" />
        <span>반려</span>
      </ActionButton>
    </footer>
  </article>
</template>
