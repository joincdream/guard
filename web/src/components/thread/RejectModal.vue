<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import type { Message } from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const props = defineProps<{
  open: boolean;
  mode: 'reject' | 'cancel';
  targetMessage: Message | null;
  submitting: boolean;
  submitError?: string | null;
}>();

const emit = defineEmits<{
  close: [];
  submitReject: [id: string, reason: string];
  submitCancel: [id: string, reason?: string];
}>();

const reason = ref('');
const validationError = ref<string | null>(null);

const dialogTitle = computed(() =>
  props.mode === 'reject' ? '승인 대기 메시지 반려' : '작업 취소',
);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      reason.value = '';
      validationError.value = null;
    }
  },
);

function handleSubmit(): void {
  if (!props.targetMessage) {
    return;
  }
  const trimmed = reason.value.trim();
  if (props.mode === 'reject' && trimmed === '') {
    validationError.value = '반려 사유는 필수 입력입니다.';
    return;
  }
  validationError.value = null;
  if (props.mode === 'reject') {
    emit('submitReject', props.targetMessage.id, trimmed);
    return;
  }
  emit('submitCancel', props.targetMessage.id, trimmed !== '' ? trimmed : undefined);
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
        v-if="mode === 'cancel'"
        class="rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
      >
        메시지가 삭제되지 않고 CANCELLED 상태로 중단되며, 연결된 파일 수정 잠금(Scope Lock)이 해제됩니다.
      </div>

      <div
        v-if="validationError || submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ validationError ?? submitError }}
      </div>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>{{ mode === 'reject' ? '반려 사유 (필수) *' : '취소 사유 (선택)' }}</span>
        <textarea
          v-model="reason"
          rows="3"
          :placeholder="
            mode === 'reject' ? '반려 사유를 구체적으로 입력하세요' : '취소 사유를 입력하세요 (선택)'
          "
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
        variant="danger"
        :loading="submitting"
        @click="handleSubmit"
      >
        {{ mode === 'reject' ? '반려 확정' : '작업 취소 확정' }}
      </ActionButton>
    </template>
  </ModalDialog>
</template>
