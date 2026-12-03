<script setup lang="ts">
import { computed } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import {
  ArrowRight,
  Ban,
  Check,
  CheckCircle2,
  FileText,
  Lock,
  XCircle,
} from 'lucide-vue-next';
import type { Message } from '../../contract/schema';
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
  reject: [message: Message];
  cancel: [message: Message];
  resolve: [message: Message];
  openFile: [path: string];
}>();

const isPending = computed(() => props.actionPendingId === props.message.id);
const canApproveOrReject = computed(() => props.message.status === 'pending_approval');
const canResolve = computed(() =>
  ['delivered', 'in_progress'].includes(props.message.status),
);
const isChildInquiry = computed(
  () => Boolean(props.message.parent_id && props.message.parent_id.trim() !== ''),
);
const resolveLabel = computed(() => (isChildInquiry.value ? '완료 및 회신' : '완료 처리'));
const canCancel = computed(() =>
  ['pending_approval', 'queued', 'delivered', 'in_progress', 'waiting_response'].includes(
    props.message.status,
  ),
);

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

function formatNode(mode?: string, sessionId?: string): string {
  if (mode && sessionId) {
    return `${mode.toUpperCase()}(${sessionId.slice(0, 8)})`;
  }
  if (mode) {
    return mode.toUpperCase();
  }
  return sessionId ?? 'UNKNOWN';
}
</script>

<template>
  <article class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4">
    <header class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle pb-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <StatusBadge :label="message.status" />
        <StatusBadge :label="message.type" />
        <span class="flex items-center gap-1 font-mono text-code font-semibold text-fg-primary">
          <span>{{ formatNode(message.from.mode, message.from.session_id) }}</span>
          <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
          <span>{{ formatNode(message.to.mode, message.to.session_id) }}</span>
        </span>
      </div>
      <div class="flex items-center gap-2 font-mono text-code text-fg-muted">
        <span>{{ message.id }}</span>
        <span>{{ message.created_at }}</span>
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
      v-if="canApproveOrReject || canResolve || canCancel"
      class="flex flex-wrap items-center gap-2 border-t border-border-subtle pt-3"
    >
      <ActionButton
        v-if="canApproveOrReject"
        variant="approve"
        :loading="isPending"
        @click="emit('approve', message.id)"
      >
        <Check class="h-4 w-4" />
        <span>승인</span>
      </ActionButton>
      <ActionButton
        v-if="canApproveOrReject"
        variant="danger"
        :disabled="isPending"
        @click="emit('reject', message)"
      >
        <XCircle class="h-4 w-4" />
        <span>반려</span>
      </ActionButton>
      <ActionButton
        v-if="canResolve"
        variant="primary"
        :disabled="isPending"
        @click="emit('resolve', message)"
      >
        <CheckCircle2 class="h-4 w-4" />
        <span>{{ resolveLabel }}</span>
      </ActionButton>
      <ActionButton
        v-if="canCancel"
        variant="ghost"
        :disabled="isPending"
        title="메시지가 삭제되지 않고 CANCELLED 상태로 중단되며, 연결된 파일 수정 잠금(Scope Lock)이 해제됩니다."
        @click="emit('cancel', message)"
      >
        <Ban class="h-4 w-4" />
        <span>작업 취소</span>
      </ActionButton>
    </footer>
  </article>
</template>
