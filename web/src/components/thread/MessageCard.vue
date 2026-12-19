<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import DOMPurify from 'dompurify';
import MarkdownIt from 'markdown-it';
import {
  ArrowRight,
  Check,
  ChevronDown,
  FileText,
  Lock,
  Pencil,
  Plus,
  RotateCcw,
  Settings2,
  Trash2,
  X,
  XCircle,
} from 'lucide-vue-next';
import type {
  ApprovePreset,
  Message,
  SaveApprovePresetRequest,
  SessionView,
} from '../../contract/schema';
import {
  formatNodeLabel,
  formatNodeTooltip,
  normalizeMessageStatus,
} from '../../utils/format';
import {
  findAutoApplyPreset,
  formatPresetBadge,
  formatRouteLabel,
  isConcreteRoute,
  presetMatchRank,
  resolveMessageModes,
  sortPresetsForRoute,
} from '../../utils/presetMatcher';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const MAX_COMMENT_LENGTH = 2000;

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
});

const props = withDefaults(
  defineProps<{
    message: Message;
    actionPendingId: string | null;
    sessions?: SessionView[];
    presets?: ApprovePreset[];
  }>(),
  {
    sessions: () => [],
    presets: () => [],
  },
);

const emit = defineEmits<{
  approve: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest];
  managePresets: [message: Message];
  reject: [message: Message];
  deleteMessage: [message: Message];
  openFile: [path: string];
}>();

const isPending = computed(() => props.actionPendingId === props.message.id);
const normalizedStatus = computed(() => normalizeMessageStatus(props.message.status));
const canApproveOrReject = computed(() => normalizedStatus.value === 'pending_approval');

interface EditSnapshot {
  draftComment: string;
  selectedPresetId: string | null;
  saveAsDefault: boolean;
  isDirty: boolean;
}

const resolvedModes = computed(() => resolveMessageModes(props.message, props.sessions));
const concreteRoute = computed(() =>
  isConcreteRoute(resolvedModes.value.fromMode, resolvedModes.value.toMode),
);
const routeLabel = computed(() =>
  formatRouteLabel(resolvedModes.value.fromMode, resolvedModes.value.toMode),
);
const sortedPresets = computed(() =>
  sortPresetsForRoute(props.presets, resolvedModes.value.fromMode, resolvedModes.value.toMode),
);
const matchedPresets = computed(() =>
  sortedPresets.value.filter(
    (p) => presetMatchRank(p, resolvedModes.value.fromMode, resolvedModes.value.toMode) < 3,
  ),
);
const otherPresets = computed(() =>
  sortedPresets.value.filter(
    (p) => presetMatchRank(p, resolvedModes.value.fromMode, resolvedModes.value.toMode) === 3,
  ),
);
const autoApplyPreset = computed(() =>
  findAutoApplyPreset(props.presets, resolvedModes.value.fromMode, resolvedModes.value.toMode),
);

const draftComment = ref<string>(autoApplyPreset.value?.comment ?? '');
const selectedPresetId = ref<string | null>(autoApplyPreset.value?.id ?? null);
const isEditing = ref(false);
const isDirty = ref(false);
const saveAsDefault = ref(false);
const pickerOpen = ref(false);
const validationError = ref<string | null>(null);
const editSnapshot = ref<EditSnapshot>({
  draftComment: '',
  selectedPresetId: null,
  saveAsDefault: false,
  isDirty: false,
});

watch(
  () => props.message.id,
  () => {
    draftComment.value = autoApplyPreset.value?.comment ?? '';
    selectedPresetId.value = autoApplyPreset.value?.id ?? null;
    isEditing.value = false;
    isDirty.value = false;
    saveAsDefault.value = false;
    pickerOpen.value = false;
    validationError.value = null;
  },
);

watch(autoApplyPreset, (nextPreset) => {
  if (!isDirty.value && !isEditing.value) {
    draftComment.value = nextPreset?.comment ?? '';
    selectedPresetId.value = nextPreset?.id ?? null;
  }
});

const trimmedDraft = computed(() => draftComment.value.trim());
const hasDirective = computed(() => trimmedDraft.value !== '');
const charCount = computed(() => Array.from(trimmedDraft.value).length);

const activePresetBadge = computed<string>(() => {
  if (saveAsDefault.value && concreteRoute.value && hasDirective.value) {
    return `${routeLabel.value} 기본 저장 예정`;
  }
  if (selectedPresetId.value) {
    const found = props.presets.find((p) => p.id === selectedPresetId.value);
    if (found) {
      const scope = formatPresetBadge(found);
      return found.auto_apply ? `${scope} 기본` : scope;
    }
  }
  return '직접 입력';
});

function startEditing(): void {
  editSnapshot.value = {
    draftComment: draftComment.value,
    selectedPresetId: selectedPresetId.value,
    saveAsDefault: saveAsDefault.value,
    isDirty: isDirty.value,
  };
  pickerOpen.value = false;
  validationError.value = null;
  isEditing.value = true;
}

function cancelEditing(): void {
  draftComment.value = editSnapshot.value.draftComment;
  selectedPresetId.value = editSnapshot.value.selectedPresetId;
  saveAsDefault.value = editSnapshot.value.saveAsDefault;
  isDirty.value = editSnapshot.value.isDirty;
  validationError.value = null;
  isEditing.value = false;
}

function applyEditing(): void {
  if (charCount.value > MAX_COMMENT_LENGTH) {
    validationError.value = `운영자 지시어는 최대 ${MAX_COMMENT_LENGTH}자까지 입력할 수 있습니다.`;
    return;
  }
  if (draftComment.value !== editSnapshot.value.draftComment) {
    selectedPresetId.value = null;
    isDirty.value = true;
  }
  if (trimmedDraft.value === '' || !concreteRoute.value) {
    saveAsDefault.value = false;
  } else if (saveAsDefault.value) {
    selectedPresetId.value = null;
    isDirty.value = true;
  }
  validationError.value = null;
  isEditing.value = false;
}

function handleDraftInput(): void {
  isDirty.value = true;
  selectedPresetId.value = null;
  validationError.value = null;
}

function clearDirectiveOnce(): void {
  draftComment.value = '';
  selectedPresetId.value = null;
  saveAsDefault.value = false;
  isDirty.value = true;
  isEditing.value = false;
  pickerOpen.value = false;
  validationError.value = null;
}

function restoreDefaultDirective(): void {
  if (!autoApplyPreset.value) {
    return;
  }
  draftComment.value = autoApplyPreset.value.comment;
  selectedPresetId.value = autoApplyPreset.value.id;
  saveAsDefault.value = false;
  isDirty.value = false;
  isEditing.value = false;
  pickerOpen.value = false;
  validationError.value = null;
}

function selectPresetFromPicker(preset: ApprovePreset): void {
  draftComment.value = preset.comment;
  selectedPresetId.value = preset.id;
  saveAsDefault.value = false;
  isDirty.value = true;
  isEditing.value = false;
  pickerOpen.value = false;
  validationError.value = null;
}

function openPresetManager(): void {
  pickerOpen.value = false;
  emit('managePresets', props.message);
}

function handleApproveClick(): void {
  if (charCount.value > MAX_COMMENT_LENGTH) {
    validationError.value = `운영자 지시어는 최대 ${MAX_COMMENT_LENGTH}자까지 입력할 수 있습니다.`;
    isEditing.value = true;
    return;
  }
  validationError.value = null;
  pickerOpen.value = false;

  const comment = trimmedDraft.value !== '' ? trimmedDraft.value : undefined;
  const savePreset: SaveApprovePresetRequest | undefined =
    saveAsDefault.value && concreteRoute.value && comment !== undefined
      ? {
          from_mode: resolvedModes.value.fromMode,
          to_mode: resolvedModes.value.toMode,
          comment,
          auto_apply: true,
        }
      : undefined;

  emit('approve', props.message.id, comment, savePreset);
}

const statusBadge = computed<{ label: string; tone: 'wait' | 'active' | 'blocked' | 'idle' }>(() => {
  switch (normalizedStatus.value) {
    case 'pending_approval':
      return { label: '승인 대기', tone: 'wait' };
    case 'sent':
      return { label: '전달 완료', tone: 'active' };
    case 'rejected':
      return { label: '반려됨', tone: 'blocked' };
    default:
      return { label: normalizedStatus.value, tone: 'idle' };
  }
});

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
</script>

<template>
  <article class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4">
    <header class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle pb-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <StatusBadge
          :label="statusBadge.label"
          :tone="statusBadge.tone"
        />
        <StatusBadge
          v-if="message.details?.escalation"
          label="ESCALATION"
          tone="wait"
        />
        <StatusBadge :label="message.type" />
        <span class="flex items-center gap-1 font-mono text-code font-semibold text-fg-primary">
          <span :title="formatNodeTooltip(message.from)">
            {{ formatNodeLabel(message.from) }}
          </span>
          <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
          <span :title="formatNodeTooltip(message.to)">
            {{ formatNodeLabel(message.to) }}
          </span>
        </span>
      </div>
      <div class="flex items-center gap-2 font-mono text-code text-fg-muted">
        <span>{{ message.id }}</span>
        <span>{{ message.created_at }}</span>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-control border border-border-subtle px-2 py-0.5 font-sans text-meta text-fg-secondary transition-colors hover:border-status-blocked-border hover:bg-status-blocked-bg hover:text-status-blocked disabled:cursor-not-allowed disabled:opacity-50"
          :disabled="isPending"
          title="이 메시지만 삭제합니다"
          @click="emit('deleteMessage', message)"
        >
          <Trash2 class="h-3 w-3" />
          <span>삭제</span>
        </button>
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
      v-if="message.approve_comment"
      class="rounded-control border border-status-active-border bg-status-active-bg px-3 py-2 text-meta text-status-active"
    >
      <span class="font-semibold">승인 코멘트:</span>
      <span class="whitespace-pre-wrap break-words">{{ message.approve_comment }}</span>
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

    <section
      v-if="canApproveOrReject"
      class="flex flex-col gap-2"
      aria-label="운영자 지시어"
    >
      <div
        v-if="isEditing"
        class="flex flex-col gap-2.5 rounded-control border border-status-info-border bg-canvas p-3"
      >
        <div class="flex items-center justify-between gap-2 text-meta">
          <span class="font-semibold text-fg-primary">운영자 지시어 편집</span>
          <span
            class="font-mono text-code"
            :class="charCount > MAX_COMMENT_LENGTH ? 'text-status-blocked' : 'text-fg-muted'"
          >
            {{ charCount }} / {{ MAX_COMMENT_LENGTH }}
          </span>
        </div>

        <div
          v-if="validationError"
          class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-2.5 py-1.5 text-meta text-status-blocked"
        >
          {{ validationError }}
        </div>

        <textarea
          v-model="draftComment"
          rows="3"
          placeholder="승인 시 다음 에이전트에게 전달할 운영자 지시어를 입력하세요"
          class="w-full rounded-control border border-border-strong bg-surface px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          @input="handleDraftInput"
        />

        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="flex min-w-0 flex-1 flex-col gap-1">
            <label
              class="flex items-center gap-2 text-meta"
              :class="
                !hasDirective || !concreteRoute
                  ? 'cursor-not-allowed text-fg-muted'
                  : 'cursor-pointer text-fg-secondary'
              "
            >
              <input
                v-model="saveAsDefault"
                type="checkbox"
                :disabled="!hasDirective || !concreteRoute"
                class="rounded-control border border-border-strong disabled:cursor-not-allowed disabled:opacity-50"
              >
              <span>승인 시 이 경로({{ routeLabel }}) 기본 지시어로 함께 저장 (모든 Vault 공통)</span>
            </label>
            <p
              v-if="!concreteRoute"
              class="text-meta text-fg-muted"
            >
              발신·수신 모드가 확정된 경로에서만 인라인 기본 저장을 지원합니다. 와일드카드 프리셋은 '프리셋 관리...'에서 등록하세요.
            </p>
          </div>

          <div class="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              class="rounded-control border border-border-subtle px-2.5 py-1 text-meta font-medium text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
              @click="cancelEditing"
            >
              취소
            </button>
            <button
              type="button"
              class="rounded-control bg-action-primary px-2.5 py-1 text-meta font-medium text-fg-primary transition-colors hover:bg-action-primary-hover"
              @click="applyEditing"
            >
              적용
            </button>
          </div>
        </div>
      </div>

      <div
        v-else-if="hasDirective"
        class="relative flex flex-col gap-2 rounded-control border border-status-active-border bg-status-active-bg p-3"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5 text-meta">
            <span class="font-semibold text-status-active">운영자 지시어</span>
            <span class="rounded-badge border border-status-active-border bg-canvas px-2 py-0.5 font-mono text-code text-status-active">
              {{ activePresetBadge }}
            </span>
          </div>

          <div class="flex items-center gap-1">
            <button
              v-if="sortedPresets.length > 0"
              type="button"
              class="inline-flex items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-meta text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
              :disabled="isPending"
              @click="pickerOpen = !pickerOpen"
            >
              <span>변경</span>
              <ChevronDown class="h-3 w-3" />
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-meta text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
              :disabled="isPending"
              @click="startEditing"
            >
              <Pencil class="h-3 w-3" />
              <span>편집</span>
            </button>
            <button
              type="button"
              class="inline-flex items-center rounded-control border border-border-subtle bg-surface p-1 text-fg-secondary transition-colors hover:border-status-blocked-border hover:bg-status-blocked-bg hover:text-status-blocked"
              :disabled="isPending"
              title="이번 승인 건만 지시어 제외"
              aria-label="지시어 제외"
              @click="clearDirectiveOnce"
            >
              <X class="h-3 w-3" />
            </button>
          </div>
        </div>

        <button
          type="button"
          class="w-full cursor-pointer rounded-control text-left text-body text-fg-primary whitespace-pre-wrap break-words transition-opacity hover:opacity-85"
          :disabled="isPending"
          title="클릭하여 지시어 인라인 편집"
          @click="startEditing"
        >
          {{ draftComment }}
        </button>

        <div
          v-if="pickerOpen"
          class="flex flex-col gap-1 rounded-control border border-border-strong bg-surface p-2"
        >
          <div class="flex max-h-48 flex-col gap-1.5 overflow-y-auto">
            <div
              v-if="matchedPresets.length > 0"
              class="flex flex-col gap-1"
            >
              <p class="px-2 py-0.5 text-meta font-semibold text-fg-muted">
                현재 경로 매칭
              </p>
              <button
                v-for="preset in matchedPresets"
                :key="preset.id"
                type="button"
                class="flex items-center gap-2 rounded-control px-2 py-1.5 text-left text-meta text-fg-primary transition-colors hover:bg-surface-hover"
                @click="selectPresetFromPicker(preset)"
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
                <span class="min-w-0 flex-1 truncate">{{ preset.comment }}</span>
              </button>
            </div>
            <div
              v-if="otherPresets.length > 0"
              class="flex flex-col gap-1"
              :class="matchedPresets.length > 0 ? 'border-t border-border-subtle pt-1.5' : ''"
            >
              <p class="px-2 py-0.5 text-meta font-semibold text-fg-muted">
                다른 경로 프리셋
              </p>
              <button
                v-for="preset in otherPresets"
                :key="preset.id"
                type="button"
                class="flex items-center gap-2 rounded-control px-2 py-1.5 text-left text-meta text-fg-primary transition-colors hover:bg-surface-hover"
                @click="selectPresetFromPicker(preset)"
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
                <span class="min-w-0 flex-1 truncate">{{ preset.comment }}</span>
              </button>
            </div>
          </div>
          <div class="border-t border-border-subtle pt-1">
            <button
              type="button"
              class="flex w-full items-center gap-1.5 rounded-control px-2 py-1 text-meta text-status-info transition-colors hover:bg-surface-hover"
              @click="openPresetManager"
            >
              <Settings2 class="h-3.5 w-3.5" />
              <span>프리셋 관리...</span>
            </button>
          </div>
        </div>
      </div>

      <div
        v-else
        class="flex flex-col gap-1.5"
      >
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-control border border-dashed border-border-strong bg-canvas px-3 py-2">
          <button
            type="button"
            class="inline-flex min-w-0 flex-1 items-center gap-1.5 text-left text-meta text-fg-secondary transition-colors hover:text-fg-primary"
            :disabled="isPending"
            @click="startEditing"
          >
            <Plus class="h-3.5 w-3.5 shrink-0" />
            <span class="truncate">운영자 지시어 추가 (클릭하여 입력 · 승인 시 함께 전달)</span>
          </button>

          <div class="flex items-center gap-1.5">
            <button
              v-if="autoApplyPreset && isDirty"
              type="button"
              class="inline-flex items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-meta text-status-info transition-colors hover:bg-surface-hover"
              :disabled="isPending"
              @click="restoreDefaultDirective"
            >
              <RotateCcw class="h-3 w-3" />
              <span>기본 복원</span>
            </button>
            <button
              v-if="sortedPresets.length > 0"
              type="button"
              class="inline-flex items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-meta text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
              :disabled="isPending"
              @click="pickerOpen = !pickerOpen"
            >
              <span>프리셋</span>
              <ChevronDown class="h-3 w-3" />
            </button>
            <button
              v-else
              type="button"
              class="inline-flex items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-0.5 text-meta text-status-info transition-colors hover:bg-surface-hover"
              :disabled="isPending"
              @click="openPresetManager"
            >
              <Settings2 class="h-3 w-3" />
              <span>프리셋 관리</span>
            </button>
          </div>
        </div>

        <div
          v-if="pickerOpen"
          class="flex flex-col gap-1 rounded-control border border-border-strong bg-surface p-2"
        >
          <div class="flex max-h-48 flex-col gap-1.5 overflow-y-auto">
            <div
              v-if="matchedPresets.length > 0"
              class="flex flex-col gap-1"
            >
              <p class="px-2 py-0.5 text-meta font-semibold text-fg-muted">
                현재 경로 매칭
              </p>
              <button
                v-for="preset in matchedPresets"
                :key="preset.id"
                type="button"
                class="flex items-center gap-2 rounded-control px-2 py-1.5 text-left text-meta text-fg-primary transition-colors hover:bg-surface-hover"
                @click="selectPresetFromPicker(preset)"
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
                <span class="min-w-0 flex-1 truncate">{{ preset.comment }}</span>
              </button>
            </div>
            <div
              v-if="otherPresets.length > 0"
              class="flex flex-col gap-1"
              :class="matchedPresets.length > 0 ? 'border-t border-border-subtle pt-1.5' : ''"
            >
              <p class="px-2 py-0.5 text-meta font-semibold text-fg-muted">
                다른 경로 프리셋
              </p>
              <button
                v-for="preset in otherPresets"
                :key="preset.id"
                type="button"
                class="flex items-center gap-2 rounded-control px-2 py-1.5 text-left text-meta text-fg-primary transition-colors hover:bg-surface-hover"
                @click="selectPresetFromPicker(preset)"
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
                <span class="min-w-0 flex-1 truncate">{{ preset.comment }}</span>
              </button>
            </div>
          </div>
          <div class="border-t border-border-subtle pt-1">
            <button
              type="button"
              class="flex w-full items-center gap-1.5 rounded-control px-2 py-1 text-meta text-status-info transition-colors hover:bg-surface-hover"
              @click="openPresetManager"
            >
              <Settings2 class="h-3.5 w-3.5" />
              <span>프리셋 관리...</span>
            </button>
          </div>
        </div>
      </div>
    </section>

    <footer
      v-if="canApproveOrReject"
      class="flex flex-wrap items-center gap-2 border-t border-border-subtle pt-3"
    >
      <ActionButton
        variant="approve"
        :loading="isPending"
        @click="handleApproveClick"
      >
        <Check class="h-4 w-4" />
        <span>{{ hasDirective ? '승인 (지시어 포함)' : '승인' }}</span>
      </ActionButton>
      <ActionButton
        variant="danger"
        :disabled="isPending"
        @click="emit('reject', message)"
      >
        <XCircle class="h-4 w-4" />
        <span>반려</span>
      </ActionButton>
    </footer>
  </article>
</template>
