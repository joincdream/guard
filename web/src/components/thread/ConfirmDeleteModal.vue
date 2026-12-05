<script setup lang="ts">
import { computed } from 'vue';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const props = defineProps<{
  open: boolean;
  targetType: 'thread' | 'message';
  targetId: string;
  targetSummary?: string;
  submitting: boolean;
  submitError?: string | null;
}>();

const emit = defineEmits<{
  close: [];
  confirm: [];
}>();

const dialogTitle = computed(() =>
  props.targetType === 'thread' ? '스레드 삭제 확인' : '메시지 삭제 확인',
);

const warningText = computed(() =>
  props.targetType === 'thread'
    ? '이 스레드의 모든 메시지와 공유 보드 파일이 영구 삭제되며, 연결된 파일 수정 잠금(Scope Lock)이 재계산됩니다.'
    : '이 메시지가 영구 삭제됩니다. 스레드의 마지막 메시지인 경우 스레드와 공유 보드 파일도 함께 삭제됩니다.',
);
</script>

<template>
  <ModalDialog
    :open="open"
    :title="dialogTitle"
    @close="emit('close')"
  >
    <div class="flex flex-col gap-3">
      <p class="font-mono text-code text-fg-muted">
        대상 ID: {{ targetId }}
      </p>
      <p
        v-if="targetSummary"
        class="rounded-control border border-border-subtle bg-canvas px-3 py-2 text-body text-fg-primary"
      >
        {{ targetSummary }}
      </p>
      <div class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked">
        {{ warningText }}
      </div>
      <div
        v-if="submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ submitError }}
      </div>
    </div>

    <template #footer>
      <ActionButton
        variant="ghost"
        :disabled="submitting"
        @click="emit('close')"
      >
        취소
      </ActionButton>
      <ActionButton
        variant="danger"
        :loading="submitting"
        @click="emit('confirm')"
      >
        삭제 확정
      </ActionButton>
    </template>
  </ModalDialog>
</template>
