<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { Message, ResolveMessageRequest } from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const props = defineProps<{
  open: boolean;
  targetMessage: Message | null;
  submitting: boolean;
  submitError?: string | null;
}>();

const emit = defineEmits<{
  close: [];
  submitResolve: [id: string, req: ResolveMessageRequest];
}>();

const outcome = ref('completed');
const summary = ref('');

const isChildInquiry = computed(
  () => Boolean(props.targetMessage?.parent_id && props.targetMessage.parent_id.trim() !== ''),
);

const dialogTitle = computed(() => (isChildInquiry.value ? '완료 및 회신 처리' : '작업 완료 처리'));
const submitButtonLabel = computed(() => (isChildInquiry.value ? '완료 및 회신' : '완료 처리'));

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      outcome.value = 'completed';
      summary.value = '';
    }
  },
);

function handleSubmit(): void {
  if (!props.targetMessage) {
    return;
  }
  const trimmedSummary = summary.value.trim();
  const req: ResolveMessageRequest = {
    outcome: outcome.value || 'completed',
  };
  if (trimmedSummary !== '') {
    req.summary = trimmedSummary;
  }
  emit('submitResolve', props.targetMessage.id, req);
}
</script>

<template>
  <ModalDialog
    :open="open"
    :title="dialogTitle"
    @close="emit('close')"
  >
    <div class="flex flex-col gap-3.5">
      <p
        v-if="targetMessage"
        class="font-mono text-code text-fg-muted"
      >
        대상 티켓: {{ targetMessage.id }}
      </p>

      <div
        v-if="isChildInquiry"
        class="rounded-control border border-status-info-border bg-status-info-bg px-3 py-2 text-meta text-status-info"
      >
        완료 시 대기 중인 상위 티켓에 회신 알림이 전달됩니다.
      </div>

      <div
        v-if="submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ submitError }}
      </div>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>완료 결과 (Outcome)</span>
        <select
          v-model="outcome"
          class="rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        >
          <option value="completed">completed</option>
          <option value="answered">answered</option>
          <option value="fixed">fixed</option>
          <option value="verified_pass">verified_pass</option>
          <option value="verified_fail">verified_fail</option>
          <option value="blocked">blocked</option>
        </select>
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>완료 메모 (선택)</span>
        <textarea
          v-model="summary"
          rows="3"
          placeholder="비워두고 바로 완료 처리할 수 있습니다"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>
    </div>

    <template #footer>
      <ActionButton
        variant="ghost"
        @click="emit('close')"
      >
        닫기
      </ActionButton>
      <ActionButton
        variant="primary"
        :loading="submitting"
        @click="handleSubmit"
      >
        {{ submitButtonLabel }}
      </ActionButton>
    </template>
  </ModalDialog>
</template>
