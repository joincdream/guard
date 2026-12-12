<script setup lang="ts">
import { ref, watch } from 'vue';
import type { AddVaultModalEmits, AddVaultModalProps } from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const props = defineProps<AddVaultModalProps>();
const emit = defineEmits<AddVaultModalEmits>();

const pathInput = ref('');
const nameInput = ref('');
const pinnedInput = ref(false);
const validationError = ref<string | null>(null);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      pathInput.value = '';
      nameInput.value = '';
      pinnedInput.value = false;
      validationError.value = null;
    }
  },
);

function handleSubmit(): void {
  const trimmedPath = pathInput.value.trim();
  if (trimmedPath === '') {
    validationError.value = '프로젝트 디렉토리 경로를 입력하세요.';
    return;
  }
  validationError.value = null;
  const trimmedName = nameInput.value.trim();
  emit('submit', {
    path: trimmedPath,
    ...(trimmedName !== '' ? { name: trimmedName } : {}),
    ...(pinnedInput.value ? { pinned: true } : {}),
  });
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="프로젝트(Vault) 추가"
    @close="emit('close')"
  >
    <form
      class="flex flex-col gap-3.5"
      @submit.prevent="handleSubmit"
    >
      <div
        v-if="validationError || submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ validationError ?? submitError }}
      </div>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>프로젝트 경로 (필수) *</span>
        <input
          v-model="pathInput"
          type="text"
          placeholder="~/work/my-project"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 font-mono text-code text-fg-primary placeholder:text-fg-muted focus-visible:outline-2 focus-visible:outline-focus-ring"
        >
        <span class="text-meta text-fg-muted">
          로컬 프로젝트 디렉토리의 절대 경로 또는 ~/로 시작하는 홈 상대 경로를 입력하세요.
        </span>
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>표시 이름 (선택)</span>
        <input
          v-model="nameInput"
          type="text"
          placeholder="비워 두면 폴더 이름이 사용됩니다"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary placeholder:text-fg-muted focus-visible:outline-2 focus-visible:outline-focus-ring"
        >
      </label>

      <label class="flex cursor-pointer items-center gap-2 text-meta text-fg-secondary">
        <input
          v-model="pinnedInput"
          type="checkbox"
          class="h-4 w-4 rounded-control border-border-strong bg-canvas"
        >
        <span>Vault 목록 상단에 고정</span>
      </label>

      <div class="flex items-center justify-end gap-2 pt-2">
        <ActionButton
          variant="ghost"
          :disabled="submitting"
          @click="emit('close')"
        >
          취소
        </ActionButton>
        <ActionButton
          variant="primary"
          type="submit"
          :loading="submitting"
          :disabled="submitting"
        >
          추가
        </ActionButton>
      </div>
    </form>
  </ModalDialog>
</template>
