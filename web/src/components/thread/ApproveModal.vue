<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { X } from 'lucide-vue-next';
import type { ApproveModalEmits, ApproveModalProps } from '../../contract/components';
import type { ApprovePreset, SaveApprovePresetRequest } from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const MAX_COMMENT_LENGTH = 2000;

type PresetScopeChoice = 'route' | 'to_only' | 'all';

const props = defineProps<ApproveModalProps>();
const emit = defineEmits<ApproveModalEmits>();

const comment = ref('');
const saveAsPreset = ref(false);
const scopeChoice = ref<PresetScopeChoice>('route');
const showAllPresets = ref(false);
const validationError = ref<string | null>(null);

const resolvedFromMode = computed<string>(() => {
  const raw = props.targetMessage?.from.mode?.trim().toLowerCase() ?? '';
  return raw !== '' ? raw : '*';
});

const resolvedToMode = computed<string>(() => {
  const direct = props.targetMessage?.to.mode?.trim().toLowerCase() ?? '';
  if (direct !== '') {
    return direct;
  }
  const sid = props.targetMessage?.to.session_id?.trim() ?? '';
  if (sid !== '') {
    const matched = props.sessions.find((s) => s.id === sid);
    const mode = matched?.mode?.trim().toLowerCase() ?? '';
    if (mode !== '') {
      return mode;
    }
  }
  return '*';
});

const routeDisplayLabel = computed<string>(() => {
  const from = resolvedFromMode.value === '*' ? '*' : resolvedFromMode.value.toUpperCase();
  const to = resolvedToMode.value === '*' ? '*' : resolvedToMode.value.toUpperCase();
  return `${from} → ${to}`;
});

const toOnlyDisplayLabel = computed<string>(() => {
  const to = resolvedToMode.value === '*' ? '*' : resolvedToMode.value.toUpperCase();
  return `* → ${to}`;
});

const commentCharCount = computed<number>(() => Array.from(comment.value.trim()).length);

function presetMatchRank(preset: ApprovePreset): number {
  const pFrom = preset.from_mode.trim().toLowerCase() || '*';
  const pTo = preset.to_mode.trim().toLowerCase() || '*';
  const from = resolvedFromMode.value;
  const to = resolvedToMode.value;

  if (from !== '*' && to !== '*' && pFrom === from && pTo === to) {
    return 0;
  }
  if (to !== '*' && pFrom === '*' && pTo === to) {
    return 1;
  }
  if (pFrom === '*' && pTo === '*') {
    return 2;
  }
  return 3;
}

const sortedPresets = computed<ApprovePreset[]>(() => {
  return [...props.presets].sort((a, b) => {
    const rankDiff = presetMatchRank(a) - presetMatchRank(b);
    if (rankDiff !== 0) {
      return rankDiff;
    }
    return b.updated_at.localeCompare(a.updated_at);
  });
});

const matchedPresets = computed<ApprovePreset[]>(() =>
  sortedPresets.value.filter((p) => presetMatchRank(p) < 3),
);

const otherPresetsCount = computed<number>(
  () => sortedPresets.value.length - matchedPresets.value.length,
);

const visiblePresets = computed<ApprovePreset[]>(() =>
  showAllPresets.value ? sortedPresets.value : matchedPresets.value,
);

function formatPresetBadge(preset: ApprovePreset): string {
  const from = preset.from_mode.trim().toLowerCase() || '*';
  const to = preset.to_mode.trim().toLowerCase() || '*';
  if (from === '*' && to === '*') {
    return 'ALL';
  }
  return `${from === '*' ? '*' : from.toUpperCase()} → ${to === '*' ? '*' : to.toUpperCase()}`;
}

function applyPreset(preset: ApprovePreset): void {
  const existing = comment.value.trim();
  if (existing === '') {
    comment.value = preset.comment;
  } else {
    comment.value = `${comment.value.replace(/\s+$/, '')}\n${preset.comment}`;
  }
  validationError.value = null;
}

function buildSavePresetRequest(trimmedComment: string): SaveApprovePresetRequest {
  if (scopeChoice.value === 'route') {
    return {
      from_mode: resolvedFromMode.value,
      to_mode: resolvedToMode.value,
      comment: trimmedComment,
    };
  }
  if (scopeChoice.value === 'to_only') {
    return {
      from_mode: '*',
      to_mode: resolvedToMode.value,
      comment: trimmedComment,
    };
  }
  return {
    from_mode: '*',
    to_mode: '*',
    comment: trimmedComment,
  };
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      comment.value = '';
      saveAsPreset.value = false;
      scopeChoice.value = 'route';
      showAllPresets.value = false;
      validationError.value = null;
    }
  },
);

function handleSubmit(): void {
  if (!props.targetMessage) {
    return;
  }
  const trimmed = comment.value.trim();
  if (Array.from(trimmed).length > MAX_COMMENT_LENGTH) {
    validationError.value = `승인 코멘트는 최대 ${MAX_COMMENT_LENGTH}자까지 입력할 수 있습니다.`;
    return;
  }
  if (saveAsPreset.value && trimmed === '') {
    validationError.value = '프리셋으로 저장하려면 코멘트를 입력하세요.';
    return;
  }
  validationError.value = null;

  const presetReq = saveAsPreset.value ? buildSavePresetRequest(trimmed) : undefined;
  emit('submitApprove', props.targetMessage.id, trimmed !== '' ? trimmed : undefined, presetReq);
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="코멘트와 함께 승인"
    @close="emit('close')"
  >
    <div class="flex flex-col gap-3.5">
      <div
        v-if="targetMessage"
        class="flex flex-wrap items-center justify-between gap-2 font-mono text-code text-fg-muted"
      >
        <span>대상 티켓: {{ targetMessage.id }}</span>
        <span class="rounded-badge border border-border-subtle bg-canvas px-2 py-0.5 text-fg-secondary">
          {{ routeDisplayLabel }}
        </span>
      </div>

      <div
        v-if="presets.length > 0"
        class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="text-meta font-medium text-fg-secondary">
            저장된 프리셋 ({{ visiblePresets.length }})
          </span>
          <button
            v-if="otherPresetsCount > 0"
            type="button"
            class="text-meta text-status-info hover:underline"
            @click="showAllPresets = !showAllPresets"
          >
            {{ showAllPresets ? '현재 경로만 보기' : `전체 프리셋 보기 (+${otherPresetsCount})` }}
          </button>
        </div>

        <p
          v-if="visiblePresets.length === 0"
          class="text-meta text-fg-muted"
        >
          현재 경로에 일치하는 프리셋이 없습니다.
        </p>

        <div
          v-else
          class="flex max-h-36 flex-col gap-1.5 overflow-y-auto"
        >
          <div
            v-for="preset in visiblePresets"
            :key="preset.id"
            class="flex items-center justify-between gap-2 rounded-control border border-border-subtle bg-surface px-2.5 py-1.5"
          >
            <button
              type="button"
              class="flex min-w-0 flex-1 items-center gap-2 text-left text-meta text-fg-primary transition-colors hover:text-status-active"
              @click="applyPreset(preset)"
            >
              <span class="shrink-0 rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-code text-fg-secondary">
                {{ formatPresetBadge(preset) }}
              </span>
              <span class="truncate">{{ preset.comment }}</span>
            </button>
            <button
              type="button"
              class="shrink-0 rounded-control p-1 text-fg-muted transition-colors hover:bg-surface-hover hover:text-status-blocked"
              aria-label="프리셋 삭제"
              @click="emit('deletePreset', preset.id)"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>

      <div
        v-if="validationError || submitError"
        class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
      >
        {{ validationError ?? submitError }}
      </div>

      <label class="flex flex-col gap-1 text-meta text-fg-secondary">
        <span class="flex items-center justify-between">
          <span>승인 코멘트 / 추가 지시사항 (선택)</span>
          <span
            class="font-mono text-code"
            :class="commentCharCount > MAX_COMMENT_LENGTH ? 'text-status-blocked' : 'text-fg-muted'"
          >
            {{ commentCharCount }} / {{ MAX_COMMENT_LENGTH }}
          </span>
        </span>
        <textarea
          v-model="comment"
          rows="4"
          placeholder="다음 에이전트에게 전달할 추가 지시사항이나 조건부 승인 내용을 입력하세요 (선택)"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>

      <div class="flex flex-wrap items-center justify-between gap-2 rounded-control border border-border-subtle bg-canvas px-3 py-2">
        <label class="flex cursor-pointer items-center gap-2 text-meta text-fg-secondary">
          <input
            v-model="saveAsPreset"
            type="checkbox"
            class="rounded-control border border-border-strong"
          >
          <span>이 코멘트를 프리셋으로 저장</span>
        </label>

        <select
          v-if="saveAsPreset"
          v-model="scopeChoice"
          aria-label="프리셋 저장 스코프"
          class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        >
          <option value="route">
            현재 경로 ({{ routeDisplayLabel }})
          </option>
          <option value="to_only">
            수신 대상 ({{ toOnlyDisplayLabel }})
          </option>
          <option value="all">
            공통 (* → *)
          </option>
        </select>
      </div>
    </div>

    <template #footer>
      <ActionButton
        variant="ghost"
        @click="emit('close')"
      >
        닫기
      </ActionButton>
      <ActionButton
        variant="approve"
        :loading="submitting"
        @click="handleSubmit"
      >
        승인 확정
      </ActionButton>
    </template>
  </ModalDialog>
</template>
