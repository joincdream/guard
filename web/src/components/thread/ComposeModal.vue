<script setup lang="ts">
import { ref, watch } from 'vue';
import type { MessageType, SendMessageRequest } from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const props = defineProps<{
  open: boolean;
  submitting: boolean;
  submitError?: string | null;
}>();

const emit = defineEmits<{
  close: [];
  submit: [req: SendMessageRequest];
}>();

const type = ref<MessageType>('task');
const fromMode = ref('plan');
const toMode = ref('dev');
const summary = ref('');
const payload = ref('');
const goal = ref('');
const referencesText = ref('');
const targetsText = ref('');
const validationError = ref<string | null>(null);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      type.value = 'task';
      fromMode.value = 'plan';
      toMode.value = 'dev';
      summary.value = '';
      payload.value = '';
      goal.value = '';
      referencesText.value = '';
      targetsText.value = '';
      validationError.value = null;
    }
  },
);

function parseLines(raw: string): string[] | undefined {
  const list = raw
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '');
  return list.length > 0 ? list : undefined;
}

function handleSubmit(): void {
  if (summary.value.trim() === '') {
    validationError.value = '요약(summary)은 필수 입력입니다.';
    return;
  }
  if (toMode.value.trim() === '') {
    validationError.value = '수신 모드(to.mode)는 필수 입력입니다.';
    return;
  }
  validationError.value = null;
  const req: SendMessageRequest = {
    type: type.value,
    from: { mode: fromMode.value.trim() || 'plan' },
    to: { mode: toMode.value.trim() },
    summary: summary.value.trim(),
    references: parseLines(referencesText.value),
    targets: parseLines(targetsText.value),
  };
  if (payload.value.trim() !== '') {
    req.payload = payload.value.trim();
  }
  if (goal.value.trim() !== '') {
    req.details = { goal: goal.value.trim() };
  }
  emit('submit', req);
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="새 Handoff 메시지 발송"
    @close="emit('close')"
  >
    <form
      id="compose-form"
      class="flex flex-col gap-3.5"
      @submit.prevent="handleSubmit"
    >
      <div
        v-if="validationError || submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ validationError ?? submitError }}
      </div>

      <div class="grid grid-cols-3 gap-3">
        <label class="flex flex-col gap-1 text-meta text-fg-secondary">
          <span>유형 (Type)</span>
          <select
            v-model="type"
            class="rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
            <option value="task">task</option>
            <option value="verify">verify</option>
            <option value="fix">fix</option>
            <option value="review">review</option>
          </select>
        </label>

        <label class="flex flex-col gap-1 text-meta text-fg-secondary">
          <span>발신 모드 (From)</span>
          <input
            v-model="fromMode"
            type="text"
            class="rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
        </label>

        <label class="flex flex-col gap-1 text-meta text-fg-secondary">
          <span>수신 모드 (To)</span>
          <input
            v-model="toMode"
            type="text"
            class="rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
        </label>
      </div>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>제목 (1줄 요약) *</span>
        <input
          v-model="summary"
          type="text"
          placeholder="예: [Stage 4] 프론트엔드 마크다운 본문 렌더링 구현"
          class="rounded-control border border-border-strong bg-canvas px-3 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        >
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>본문 (Markdown 지원)</span>
        <textarea
          v-model="payload"
          rows="5"
          placeholder="### 목표&#10;- 상세 요구사항, 체크리스트, 코드 블록 등을 마크다운으로 작성하세요"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>목표 (Details Goal)</span>
        <input
          v-model="goal"
          type="text"
          placeholder="선택 사항"
          class="rounded-control border border-border-strong bg-canvas px-3 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        >
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>참고 문서 (References, 줄바꿈 구분)</span>
        <textarea
          v-model="referencesText"
          rows="2"
          placeholder="doc/17_web_control_tower_frontend_design.md"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span>수정 허용 범위 (Targets / Scope Lock, 줄바꿈 구분)</span>
        <textarea
          v-model="targetsText"
          rows="2"
          placeholder="web/src/components/**"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>
    </form>

    <template #footer>
      <ActionButton
        variant="ghost"
        @click="emit('close')"
      >
        취소
      </ActionButton>
      <ActionButton
        type="submit"
        variant="primary"
        :loading="submitting"
        @click="handleSubmit"
      >
        발송
      </ActionButton>
    </template>
  </ModalDialog>
</template>
