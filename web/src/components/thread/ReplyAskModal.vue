<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type {
  AskMessageRequest,
  Message,
  ReplyMessageRequest,
} from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const props = defineProps<{
  open: boolean;
  mode: 'reply' | 'ask';
  targetMessage: Message | null;
  submitting: boolean;
  submitError?: string | null;
}>();

const emit = defineEmits<{
  close: [];
  submitReply: [id: string, req: ReplyMessageRequest];
  submitAsk: [parentId: string, req: AskMessageRequest];
}>();

const outcome = ref('completed');
const toMode = ref('plan');
const summary = ref('');
const questionsText = ref('');
const validationError = ref<string | null>(null);

const dialogTitle = computed(() =>
  props.mode === 'reply' ? '메시지 답장 / 완료 처리' : '하위 질문(Ask) 보내기',
);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      summary.value = '';
      questionsText.value = '';
      validationError.value = null;
      if (props.targetMessage?.from.mode) {
        toMode.value = props.targetMessage.from.mode;
      }
    }
  },
);

function handleSubmit(): void {
  if (!props.targetMessage) {
    return;
  }
  if (summary.value.trim() === '') {
    validationError.value = '요약(summary)은 필수 입력입니다.';
    return;
  }
  validationError.value = null;

  if (props.mode === 'reply') {
    emit('submitReply', props.targetMessage.id, {
      outcome: outcome.value,
      summary: summary.value.trim(),
    });
    return;
  }

  const questions = questionsText.value
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');

  emit('submitAsk', props.targetMessage.id, {
    from: { mode: props.targetMessage.to.mode || 'dev' },
    to: { mode: toMode.value.trim() || 'plan' },
    summary: summary.value.trim(),
    questions: questions.length > 0 ? questions : undefined,
  });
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
        v-if="validationError || submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ validationError ?? submitError }}
      </div>

      <label
        v-if="mode === 'reply'"
        class="flex flex-col gap-1 text-meta text-fg-secondary"
      >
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

      <label
        v-else
        class="flex flex-col gap-1 text-meta text-fg-secondary"
      >
        <span>질문 대상 모드 (To)</span>
        <input
          v-model="toMode"
          type="text"
          class="rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        >
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>요약 (Summary) *</span>
        <textarea
          v-model="summary"
          rows="3"
          placeholder="답장 또는 질문 내용을 입력하세요"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>

      <label
        v-if="mode === 'ask'"
        class="flex flex-col gap-1 text-meta text-fg-secondary"
      >
        <span>세부 질문 목록 (줄바꿈 구분)</span>
        <textarea
          v-model="questionsText"
          rows="2"
          placeholder="선택 사항"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>
    </div>

    <template #footer>
      <ActionButton
        variant="ghost"
        @click="emit('close')"
      >
        취소
      </ActionButton>
      <ActionButton
        variant="primary"
        :loading="submitting"
        @click="handleSubmit"
      >
        {{ mode === 'reply' ? '답장 전송' : '질문 전송' }}
      </ActionButton>
    </template>
  </ModalDialog>
</template>
