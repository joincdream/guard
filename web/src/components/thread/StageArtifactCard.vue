<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import { ArrowRight, ChevronDown, ChevronUp, Lock, Repeat } from 'lucide-vue-next';
import type { StageArtifact } from '../../contract/schema';
import ReferenceChipList from './ReferenceChipList.vue';

const PAYLOAD_COLLAPSE_THRESHOLD = 600;

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
});

const props = defineProps<{
  artifact: StageArtifact;
}>();

const emit = defineEmits<{
  openFile: [path: string];
}>();

const payloadExpanded = ref<boolean>(false);

watch(
  () => props.artifact.message_id,
  () => {
    payloadExpanded.value = false;
  },
);

const trimmedPayload = computed<string>(() => props.artifact.payload?.trim() ?? '');
const isLongPayload = computed<boolean>(
  () => trimmedPayload.value.length > PAYLOAD_COLLAPSE_THRESHOLD,
);

const payloadHtml = computed<string>(() => {
  if (trimmedPayload.value === '') {
    return '';
  }
  return DOMPurify.sanitize(md.render(trimmedPayload.value));
});

const hasStructuredDetails = computed<boolean>(() => {
  const d = props.artifact.details;
  if (!d) {
    return false;
  }
  return Boolean(
    d.goal ||
      d.changes_summary ||
      d.defect_id ||
      d.expected ||
      d.actual ||
      (d.acceptance_criteria && d.acceptance_criteria.length > 0) ||
      (d.out_of_scope && d.out_of_scope.length > 0) ||
      (d.test_commands && d.test_commands.length > 0) ||
      (d.verification_focus && d.verification_focus.length > 0) ||
      (d.repro_steps && d.repro_steps.length > 0) ||
      (d.questions && d.questions.length > 0) ||
      (d.options && d.options.length > 0),
  );
});

function approvalModeLabel(mode?: string): string {
  switch (mode) {
    case 'auto':
      return 'HOTL 자동 승인';
    case 'manual':
      return '수동 승인';
    case 'pending':
      return '승인 대기';
    case 'rejected':
      return '반려됨';
    default:
      return '';
  }
}

function approvalBadgeClass(mode?: string): string {
  switch (mode) {
    case 'auto':
    case 'manual':
      return 'border-status-active-border bg-status-active-bg text-status-active';
    case 'pending':
      return 'border-status-wait-border bg-status-wait-bg text-status-wait';
    case 'rejected':
      return 'border-status-blocked-border bg-status-blocked-bg text-status-blocked';
    default:
      return 'border-border-subtle bg-surface text-fg-secondary';
  }
}
</script>

<template>
  <div class="flex flex-col gap-3 rounded-control border border-border-subtle bg-canvas p-3.5">
    <!-- Route & Type & Approval Header -->
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="inline-flex flex-wrap items-center gap-1.5 font-mono text-code font-semibold text-fg-primary">
        <span class="uppercase">{{ artifact.from_mode }}</span>
        <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
        <span class="uppercase text-status-info">{{ artifact.to_mode }}</span>
        <span class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 text-fg-secondary">
          {{ artifact.handoff_type.toUpperCase() }}
        </span>
        <span
          v-if="artifact.details?.escalation"
          class="rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 text-status-blocked"
        >
          ESCALATION
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <span
          v-if="(artifact.attempt_count ?? 1) > 1"
          class="inline-flex items-center gap-1 rounded-tag border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 font-mono text-code text-status-wait"
        >
          <Repeat class="h-3 w-3" />
          <span>{{ artifact.attempt_count }}차 전달 · 이전 {{ (artifact.attempt_count ?? 1) - 1 }}건은 하단 메시지 타래 참조</span>
        </span>
        <span
          v-if="approvalModeLabel(artifact.approval_mode)"
          class="rounded-tag border px-1.5 py-0.5 font-mono text-code"
          :class="approvalBadgeClass(artifact.approval_mode)"
        >
          {{ approvalModeLabel(artifact.approval_mode) }}
        </span>
      </div>
    </div>

    <!-- Description / Summary -->
    <div class="flex flex-col gap-1">
      <p class="whitespace-pre-wrap break-words text-body font-medium text-fg-primary">
        {{ artifact.description }}
      </p>
      <p
        v-if="!hasStructuredDetails && artifact.details_summary"
        class="text-meta text-fg-secondary"
      >
        {{ artifact.details_summary }}
      </p>
    </div>

    <!-- Structured Details -->
    <div
      v-if="hasStructuredDetails && artifact.details"
      class="flex flex-col gap-2 rounded-control border border-border-subtle bg-surface p-2.5 text-meta"
    >
      <div v-if="artifact.details.goal">
        <span class="font-semibold text-fg-secondary">목표: </span>
        <span class="text-fg-primary">{{ artifact.details.goal }}</span>
      </div>
      <div v-if="artifact.details.changes_summary">
        <span class="font-semibold text-fg-secondary">변경 요약: </span>
        <span class="text-fg-primary">{{ artifact.details.changes_summary }}</span>
      </div>
      <div
        v-if="artifact.details.defect_id || artifact.details.severity"
        class="flex flex-wrap items-center gap-2 font-mono text-code"
      >
        <span
          v-if="artifact.details.defect_id"
          class="rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 text-status-blocked"
        >
          {{ artifact.details.defect_id }}
        </span>
        <span
          v-if="artifact.details.severity"
          class="text-fg-secondary"
        >
          심각도: {{ artifact.details.severity }}
        </span>
      </div>
      <div v-if="artifact.details.expected">
        <span class="font-semibold text-fg-secondary">기대 결과: </span>
        <span class="text-fg-primary">{{ artifact.details.expected }}</span>
      </div>
      <div v-if="artifact.details.actual">
        <span class="font-semibold text-fg-secondary">실제 결과: </span>
        <span class="text-fg-primary">{{ artifact.details.actual }}</span>
      </div>
      <div v-if="artifact.details.acceptance_criteria && artifact.details.acceptance_criteria.length > 0">
        <p class="font-semibold text-fg-secondary">
          수용 기준
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="item in artifact.details.acceptance_criteria"
            :key="item"
          >
            {{ item }}
          </li>
        </ul>
      </div>
      <div v-if="artifact.details.out_of_scope && artifact.details.out_of_scope.length > 0">
        <p class="font-semibold text-fg-secondary">
          제외 범위
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-muted">
          <li
            v-for="item in artifact.details.out_of_scope"
            :key="item"
          >
            {{ item }}
          </li>
        </ul>
      </div>
      <div v-if="artifact.details.verification_focus && artifact.details.verification_focus.length > 0">
        <p class="font-semibold text-fg-secondary">
          검증 중점
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="item in artifact.details.verification_focus"
            :key="item"
          >
            {{ item }}
          </li>
        </ul>
      </div>
      <div v-if="artifact.details.test_commands && artifact.details.test_commands.length > 0">
        <p class="font-semibold text-fg-secondary">
          검증 명령
        </p>
        <ul class="mt-1 space-y-0.5 font-mono text-code text-fg-primary">
          <li
            v-for="cmd in artifact.details.test_commands"
            :key="cmd"
            class="rounded-tag bg-code-bg px-2 py-0.5"
          >
            {{ cmd }}
          </li>
        </ul>
      </div>
      <div v-if="artifact.details.repro_steps && artifact.details.repro_steps.length > 0">
        <p class="font-semibold text-fg-secondary">
          재현 절차
        </p>
        <ol class="mt-1 list-decimal space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="step in artifact.details.repro_steps"
            :key="step"
          >
            {{ step }}
          </li>
        </ol>
      </div>
      <div v-if="artifact.details.questions && artifact.details.questions.length > 0">
        <p class="font-semibold text-fg-secondary">
          판단 요청 질문
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="q in artifact.details.questions"
            :key="q"
          >
            {{ q }}
          </li>
        </ul>
      </div>
      <div v-if="artifact.details.options && artifact.details.options.length > 0">
        <p class="font-semibold text-fg-secondary">
          검토 대안
        </p>
        <ul class="mt-1 list-disc space-y-0.5 pl-4 text-fg-primary">
          <li
            v-for="opt in artifact.details.options"
            :key="opt"
          >
            {{ opt }}
          </li>
        </ul>
      </div>
    </div>

    <!-- Markdown Payload Body (Collapsible when > 600 chars) -->
    <div
      v-if="payloadHtml !== ''"
      class="flex flex-col gap-1.5"
    >
      <!-- eslint-disable vue/no-v-html -->
      <div
        class="space-y-2 rounded-control border border-border-subtle bg-surface p-3 text-meta leading-relaxed text-fg-primary [&_code]:rounded-tag [&_code]:bg-code-bg [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-code [&_h1]:text-section-title [&_h1]:font-bold [&_h2]:text-body [&_h2]:font-semibold [&_h3]:text-meta [&_h3]:font-semibold [&_ol]:list-decimal [&_ol]:space-y-0.5 [&_ol]:pl-5 [&_pre]:overflow-x-auto [&_pre]:rounded-control [&_pre]:border [&_pre]:border-border-subtle [&_pre]:bg-code-bg [&_pre]:p-2.5 [&_ul]:list-disc [&_ul]:space-y-0.5 [&_ul]:pl-5"
        :class="isLongPayload && !payloadExpanded ? 'max-h-48 overflow-hidden' : ''"
        v-html="payloadHtml"
      />
      <!-- eslint-enable vue/no-v-html -->
      <button
        v-if="isLongPayload"
        type="button"
        class="inline-flex cursor-pointer items-center gap-1 self-start rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-code font-medium text-status-info transition-colors hover:border-border-strong focus-visible:outline-2 focus-visible:outline-focus-ring"
        @click="payloadExpanded = !payloadExpanded"
      >
        <ChevronUp
          v-if="payloadExpanded"
          class="h-3.5 w-3.5"
        />
        <ChevronDown
          v-else
          class="h-3.5 w-3.5"
        />
        <span>{{ payloadExpanded ? '본문 접기' : '본문 펼치기' }}</span>
      </button>
    </div>

    <!-- References (Auto-classified: URL / Ticket / File) -->
    <div
      v-if="artifact.references && artifact.references.length > 0"
      class="flex flex-col gap-1.5"
    >
      <span class="text-code font-semibold text-fg-secondary">참조 (References)</span>
      <ReferenceChipList
        :references="artifact.references"
        @open-file="emit('openFile', $event)"
      />
    </div>

    <!-- Scope Lock Targets -->
    <div
      v-if="artifact.targets && artifact.targets.length > 0"
      class="flex flex-col gap-1.5"
    >
      <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
        <Lock class="h-3 w-3 text-status-wait" />
        <span>Scope Lock 대상 (Targets)</span>
      </span>
      <div class="flex flex-wrap gap-1.5">
        <span
          v-for="target in artifact.targets"
          :key="target"
          class="rounded-tag border border-status-wait-border bg-status-wait-bg px-2 py-0.5 font-mono text-code text-status-wait"
        >
          {{ target }}
        </span>
      </div>
    </div>

    <!-- Operator Approve Comment -->
    <div
      v-if="artifact.approve_comment"
      class="flex flex-col gap-1 rounded-control border border-status-active-border bg-status-active-bg p-2.5"
    >
      <span class="text-code font-semibold text-status-active">운영자 승인 지시어</span>
      <p class="whitespace-pre-wrap break-words text-meta text-fg-primary">
        {{ artifact.approve_comment }}
      </p>
    </div>

    <!-- Reject Reason -->
    <div
      v-if="artifact.reject_reason"
      class="flex flex-col gap-1 rounded-control border border-status-blocked-border bg-status-blocked-bg p-2.5"
    >
      <span class="text-code font-semibold text-status-blocked">반려 사유</span>
      <p class="whitespace-pre-wrap break-words text-meta text-fg-primary">
        {{ artifact.reject_reason }}
      </p>
    </div>

    <!-- Footer Metadata -->
    <div
      v-if="artifact.board_path || artifact.message_id"
      class="flex flex-wrap items-center justify-between gap-2 border-t border-border-subtle pt-2 font-mono text-code text-fg-muted"
    >
      <span
        v-if="artifact.board_path"
        class="truncate"
        :title="artifact.board_path"
      >
        공유 보드: {{ artifact.board_path }}
      </span>
      <span class="shrink-0">{{ artifact.message_id }}</span>
    </div>
  </div>
</template>
