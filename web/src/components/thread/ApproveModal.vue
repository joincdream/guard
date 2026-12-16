<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { X } from 'lucide-vue-next';
import type { ApproveModalEmits, ApproveModalProps } from '../../contract/components';
import type { ApprovePreset, SaveApprovePresetRequest } from '../../contract/schema';
import { normalizeMessageStatus } from '../../utils/format';
import {
  formatPresetBadge,
  formatRouteLabel,
  isConcreteRoute,
  presetMatchRank,
  resolveMessageModes,
  sortPresetsForRoute,
} from '../../utils/presetMatcher';
import ActionButton from '../ui/ActionButton.vue';
import ModalDialog from '../ui/ModalDialog.vue';

const MAX_COMMENT_LENGTH = 2000;

type PresetScopeChoice = 'route' | 'to_only' | 'all';

const props = defineProps<ApproveModalProps>();
const emit = defineEmits<ApproveModalEmits>();

const comment = ref('');
const autoApplyPreset = ref(true);
const showAllPresets = ref(false);
const validationError = ref<string | null>(null);

const resolvedModes = computed(() => resolveMessageModes(props.targetMessage, props.sessions));
const resolvedFromMode = computed<string>(() => resolvedModes.value.fromMode);
const resolvedToMode = computed<string>(() => resolvedModes.value.toMode);
const concreteRoute = computed<boolean>(() =>
  isConcreteRoute(resolvedFromMode.value, resolvedToMode.value),
);

function defaultScopeChoice(): PresetScopeChoice {
  if (concreteRoute.value) {
    return 'route';
  }
  if (resolvedToMode.value !== '*') {
    return 'to_only';
  }
  return 'all';
}

const scopeChoice = ref<PresetScopeChoice>(defaultScopeChoice());

const canApproveTarget = computed<boolean>(
  () =>
    props.targetMessage !== null &&
    normalizeMessageStatus(props.targetMessage.status) === 'pending_approval',
);

const isBusy = computed<boolean>(() => props.submitting || Boolean(props.savingPreset));

const routeDisplayLabel = computed<string>(() =>
  formatRouteLabel(resolvedFromMode.value, resolvedToMode.value),
);

const toOnlyDisplayLabel = computed<string>(() => formatRouteLabel('*', resolvedToMode.value));

const commentCharCount = computed<number>(() => Array.from(comment.value.trim()).length);

const sortedPresets = computed<ApprovePreset[]>(() =>
  sortPresetsForRoute(props.presets, resolvedFromMode.value, resolvedToMode.value),
);

const matchedPresets = computed<ApprovePreset[]>(() =>
  sortedPresets.value.filter(
    (p) => presetMatchRank(p, resolvedFromMode.value, resolvedToMode.value) < 3,
  ),
);

const otherPresetsCount = computed<number>(
  () => sortedPresets.value.length - matchedPresets.value.length,
);

const visiblePresets = computed<ApprovePreset[]>(() =>
  showAllPresets.value ? sortedPresets.value : matchedPresets.value,
);

function applyPreset(preset: ApprovePreset): void {
  const existing = comment.value.trim();
  if (existing === '') {
    comment.value = preset.comment;
  } else {
    comment.value = `${comment.value.replace(/\s+$/, '')}\n${preset.comment}`;
  }
  validationError.value = null;
}

function togglePresetAutoApply(preset: ApprovePreset): void {
  if (isBusy.value) {
    return;
  }
  validationError.value = null;
  emit('savePreset', {
    from_mode: preset.from_mode,
    to_mode: preset.to_mode,
    comment: preset.comment,
    auto_apply: !preset.auto_apply,
  });
}

function buildSavePresetRequest(trimmedComment: string): SaveApprovePresetRequest {
  if (scopeChoice.value === 'route' && concreteRoute.value) {
    return {
      from_mode: resolvedFromMode.value,
      to_mode: resolvedToMode.value,
      comment: trimmedComment,
      auto_apply: autoApplyPreset.value,
    };
  }
  if (scopeChoice.value === 'to_only' && resolvedToMode.value !== '*') {
    return {
      from_mode: '*',
      to_mode: resolvedToMode.value,
      comment: trimmedComment,
      auto_apply: autoApplyPreset.value,
    };
  }
  return {
    from_mode: '*',
    to_mode: '*',
    comment: trimmedComment,
    auto_apply: autoApplyPreset.value,
  };
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      comment.value = '';
      autoApplyPreset.value = true;
      scopeChoice.value = defaultScopeChoice();
      showAllPresets.value = false;
      validationError.value = null;
    }
  },
);

watch([concreteRoute, resolvedToMode], () => {
  if (
    (scopeChoice.value === 'route' && !concreteRoute.value) ||
    (scopeChoice.value === 'to_only' && resolvedToMode.value === '*')
  ) {
    scopeChoice.value = defaultScopeChoice();
  }
});

function handleSavePreset(): void {
  const trimmed = comment.value.trim();
  if (trimmed === '') {
    validationError.value = '프리셋으로 저장하려면 지시어를 입력하세요.';
    return;
  }
  if (Array.from(trimmed).length > MAX_COMMENT_LENGTH) {
    validationError.value = `승인 코멘트는 최대 ${MAX_COMMENT_LENGTH}자까지 입력할 수 있습니다.`;
    return;
  }
  validationError.value = null;
  emit('savePreset', buildSavePresetRequest(trimmed));
}

function handleSubmitApprove(): void {
  if (!props.targetMessage || !canApproveTarget.value) {
    return;
  }
  const trimmed = comment.value.trim();
  if (Array.from(trimmed).length > MAX_COMMENT_LENGTH) {
    validationError.value = `승인 코멘트는 최대 ${MAX_COMMENT_LENGTH}자까지 입력할 수 있습니다.`;
    return;
  }
  validationError.value = null;
  emit('submitApprove', props.targetMessage.id, trimmed !== '' ? trimmed : undefined, undefined);
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="승인 지시어 프리셋 관리"
    @close="emit('close')"
  >
    <div class="flex flex-col gap-3.5">
      <p class="rounded-control border border-status-info-border bg-status-info-bg px-3 py-2 text-meta text-status-info">
        저장된 프리셋은 모든 프로젝트(Vault)에 공통 적용됩니다.
      </p>

      <div
        v-if="targetMessage"
        class="flex flex-wrap items-center justify-between gap-2 font-mono text-code text-fg-muted"
      >
        <span>대상 티켓: {{ targetMessage.id }}</span>
        <span class="rounded-badge border border-border-subtle bg-canvas px-2 py-0.5 text-fg-secondary">
          {{ routeDisplayLabel }}
        </span>
      </div>

      <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3">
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
          v-if="presets.length === 0"
          class="text-meta text-fg-muted"
        >
          저장된 프리셋이 없습니다. 아래에서 새 프리셋을 등록할 수 있습니다.
        </p>

        <p
          v-else-if="visiblePresets.length === 0"
          class="text-meta text-fg-muted"
        >
          현재 경로에 일치하는 프리셋이 없습니다.
        </p>

        <div
          v-else
          class="flex max-h-40 flex-col gap-1.5 overflow-y-auto"
        >
          <div
            v-for="preset in visiblePresets"
            :key="preset.id"
            class="flex items-center justify-between gap-2 rounded-control border border-border-subtle bg-surface px-2.5 py-1.5"
          >
            <button
              type="button"
              class="flex min-w-0 flex-1 items-center gap-2 text-left text-meta text-fg-primary transition-colors hover:text-status-active"
              title="클릭하여 아래 편집 입력창에 복사"
              @click="applyPreset(preset)"
            >
              <span class="shrink-0 rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-code text-fg-secondary">
                {{ formatPresetBadge(preset) }}
              </span>
              <span
                v-if="preset.auto_apply"
                class="shrink-0 rounded-badge border border-status-active-border bg-status-active-bg px-1.5 py-0.5 text-meta text-status-active"
              >
                기본
              </span>
              <span class="truncate">{{ preset.comment }}</span>
            </button>
            <div class="flex shrink-0 items-center gap-1">
              <button
                type="button"
                class="rounded-control border border-border-subtle bg-canvas px-2 py-0.5 text-meta transition-colors hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50"
                :class="
                  preset.auto_apply
                    ? 'text-fg-secondary hover:text-fg-primary'
                    : 'text-status-info hover:text-fg-primary'
                "
                :disabled="isBusy"
                @click="togglePresetAutoApply(preset)"
              >
                {{ preset.auto_apply ? '기본 해제' : '기본 지정' }}
              </button>
              <button
                type="button"
                class="rounded-control p-1 text-fg-muted transition-colors hover:bg-surface-hover hover:text-status-blocked disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="isBusy"
                aria-label="프리셋 삭제"
                @click="emit('deletePreset', preset.id)"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>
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
          <span>프리셋 추가 / 편집 지시어</span>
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
          placeholder="프리셋으로 저장하거나 승인 시 전달할 운영자 지시어를 입력하세요"
          class="rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
        />
      </label>

      <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas px-3 py-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-meta font-medium text-fg-secondary">저장 스코프</span>
          <select
            v-model="scopeChoice"
            aria-label="프리셋 저장 스코프"
            class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
            <option
              v-if="concreteRoute"
              value="route"
            >
              현재 경로 ({{ routeDisplayLabel }})
            </option>
            <option
              v-if="resolvedToMode !== '*'"
              value="to_only"
            >
              수신 대상 ({{ toOnlyDisplayLabel }})
            </option>
            <option value="all">
              공통 (* → *)
            </option>
          </select>
        </div>

        <label class="flex cursor-pointer items-center gap-2 text-meta text-fg-secondary">
          <input
            v-model="autoApplyPreset"
            type="checkbox"
            class="rounded-control border border-border-strong"
          >
          <span>이 경로의 기본 지시어로 자동 프리필</span>
        </label>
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
        variant="primary"
        :loading="Boolean(savingPreset)"
        :disabled="submitting || commentCharCount === 0"
        @click="handleSavePreset"
      >
        프리셋만 저장
      </ActionButton>
      <ActionButton
        v-if="canApproveTarget"
        variant="approve"
        :loading="submitting"
        :disabled="Boolean(savingPreset)"
        @click="handleSubmitApprove"
      >
        이 지시어로 승인
      </ActionButton>
    </template>
  </ModalDialog>
</template>
