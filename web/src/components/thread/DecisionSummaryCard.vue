<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  Lock,
  MessageSquarePlus,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  XCircle,
} from 'lucide-vue-next';
import type {
  DecisionSummaryCardEmits,
  DecisionSummaryCardProps,
} from '../../contract/components';
import type {
  ApprovePreset,
  SaveApprovePresetRequest,
} from '../../contract/schema';
import { formatNodeLabel } from '../../utils/format';
import {
  findAutoApplyPreset,
  formatPresetBadge,
  formatRouteLabel,
  isConcreteRoute,
  resolveMessageModes,
  sortPresetsForRoute,
} from '../../utils/presetMatcher';
import ActionButton from '../ui/ActionButton.vue';
import ReferenceChipList from './ReferenceChipList.vue';

const MAX_COMMENT_LENGTH = 2000;

const props = defineProps<DecisionSummaryCardProps>();
const emit = defineEmits<DecisionSummaryCardEmits>();

type DecisionKind = 'agent_handoff' | 'final_report' | 'escalation';

const isHumanTarget = computed<boolean>(() => {
  const mode = (props.targetMessage.to.mode ?? '').trim().toLowerCase();
  return mode === 'human' || mode === 'user';
});

const isEscalation = computed<boolean>(() =>
  Boolean(props.targetMessage.details?.escalation),
);

const decisionKind = computed<DecisionKind>(() => {
  if (!isHumanTarget.value) {
    return 'agent_handoff';
  }
  return isEscalation.value ? 'escalation' : 'final_report';
});

const fromLabel = computed<string>(() => formatNodeLabel(props.targetMessage.from));
const toLabel = computed<string>(() => formatNodeLabel(props.targetMessage.to));

const isBusy = computed<boolean>(
  () =>
    props.actionPendingId === props.targetMessage.id ||
    props.actionPendingId === props.thread.root_id,
);

// --- AG-14 Preset & Inline Directive State ---
const resolvedModes = computed(() =>
  resolveMessageModes(props.targetMessage, props.sessions),
);
const concreteRoute = computed(() => {
  const { fromMode, toMode } = resolvedModes.value;
  return (
    isConcreteRoute(fromMode, toMode) &&
    fromMode !== 'all' &&
    toMode !== 'all'
  );
});
const routeLabel = computed(() =>
  formatRouteLabel(resolvedModes.value.fromMode, resolvedModes.value.toMode),
);
const sortedPresets = computed(() =>
  sortPresetsForRoute(
    props.presets,
    resolvedModes.value.fromMode,
    resolvedModes.value.toMode,
  ),
);
const autoApplyPreset = computed(() => {
  if (decisionKind.value !== 'agent_handoff') {
    return null;
  }
  return findAutoApplyPreset(
    props.presets,
    resolvedModes.value.fromMode,
    resolvedModes.value.toMode,
  );
});

const draftComment = ref<string>(autoApplyPreset.value?.comment ?? '');
const selectedPresetId = ref<string | null>(autoApplyPreset.value?.id ?? null);
const isDirty = ref<boolean>(false);
const saveAsDefault = ref<boolean>(false);
const pickerOpen = ref<boolean>(false);
const showFinalReportReply = ref<boolean>(false);
const validationError = ref<string | null>(null);
const directiveInputRef = ref<HTMLInputElement | HTMLTextAreaElement | null>(null);

watch(
  () => props.targetMessage.id,
  () => {
    draftComment.value = autoApplyPreset.value?.comment ?? '';
    selectedPresetId.value = autoApplyPreset.value?.id ?? null;
    isDirty.value = false;
    saveAsDefault.value = false;
    pickerOpen.value = false;
    showFinalReportReply.value = false;
    validationError.value = null;
  },
);

watch(autoApplyPreset, (nextPreset) => {
  if (decisionKind.value === 'agent_handoff' && !isDirty.value) {
    draftComment.value = nextPreset?.comment ?? '';
    selectedPresetId.value = nextPreset?.id ?? null;
  }
});

const trimmedDraft = computed<string>(() => draftComment.value.trim());

const activePresetLabel = computed<string>(() => {
  if (selectedPresetId.value) {
    const found = props.presets.find((p) => p.id === selectedPresetId.value);
    if (found) {
      return formatPresetBadge(found);
    }
  }
  return '프리셋';
});

function selectPreset(preset: ApprovePreset): void {
  draftComment.value = preset.comment;
  selectedPresetId.value = preset.id;
  isDirty.value = true;
  pickerOpen.value = false;
  validationError.value = null;
}

function handleDirectiveInput(): void {
  isDirty.value = true;
  selectedPresetId.value = null;
  validationError.value = null;
}

function buildSavePresetPayload(): SaveApprovePresetRequest | undefined {
  if (
    decisionKind.value !== 'agent_handoff' ||
    !saveAsDefault.value ||
    !concreteRoute.value ||
    trimmedDraft.value === ''
  ) {
    return undefined;
  }
  return {
    from_mode: resolvedModes.value.fromMode,
    to_mode: resolvedModes.value.toMode,
    comment: trimmedDraft.value,
    auto_apply: true,
  };
}

function validateCommentLength(): boolean {
  if (Array.from(trimmedDraft.value).length > MAX_COMMENT_LENGTH) {
    validationError.value = `지시어는 최대 ${MAX_COMMENT_LENGTH}자까지 입력할 수 있습니다.`;
    return false;
  }
  validationError.value = null;
  return true;
}

function handleAgentApprove(): void {
  if (isBusy.value || !validateCommentLength()) {
    return;
  }
  emit(
    'approve',
    props.targetMessage.id,
    trimmedDraft.value || undefined,
    buildSavePresetPayload(),
  );
}

function handleApproveAndClose(): void {
  if (isBusy.value) {
    return;
  }
  emit('approveAndClose', props.targetMessage.id, props.thread.root_id);
}

function handleAckOnly(): void {
  if (isBusy.value) {
    return;
  }
  emit('approve', props.targetMessage.id, '');
}

function handleFinalReportReply(): void {
  if (isBusy.value || !validateCommentLength()) {
    return;
  }
  if (trimmedDraft.value === '') {
    validationError.value = `${fromLabel.value}에게 전달할 추가 지시 내용을 입력하세요.`;
    void nextTick(() => directiveInputRef.value?.focus());
    return;
  }
  emit('approve', props.targetMessage.id, trimmedDraft.value);
}

function handleEscalationReply(): void {
  if (isBusy.value || !validateCommentLength()) {
    return;
  }
  if (trimmedDraft.value === '') {
    validationError.value = `${fromLabel.value}에게 회신할 판단·지시 내용을 입력하세요.`;
    void nextTick(() => directiveInputRef.value?.focus());
    return;
  }
  emit('approve', props.targetMessage.id, trimmedDraft.value);
}

// --- 3-Signal Evidence Strip Helpers ---
const sensitiveBoundary = computed(() => props.thread.sensitive_boundary ?? null);

const touchedFilesCount = computed<number>(
  () =>
    sensitiveBoundary.value?.touched_files_count ??
    props.thread.git_diff_stat.files?.length ??
    0,
);

const boundaryTags = computed<string[]>(
  () => sensitiveBoundary.value?.boundary_tags ?? [],
);

const keyReferences = computed<string[]>(() => {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const r of props.targetMessage.references ?? []) {
    const trimmed = r.trim();
    if (trimmed && !seen.has(trimmed)) {
      seen.add(trimmed);
      out.push(trimmed);
    }
  }
  return out.slice(0, 6);
});

const applicableGates = computed(() =>
  (props.thread.workflow_gates?.gates ?? []).filter((g) => g.applicable),
);

function isSessionBoundToCurrentThread(sess: { active_root_id?: string }): boolean {
  const activeRoot = sess.active_root_id?.trim() ?? '';
  return activeRoot === '' || activeRoot === props.thread.root_id;
}

const activeSenderSession = computed(() => {
  const sid = props.targetMessage.from.session_id?.trim();
  if (!sid) {
    return null;
  }
  const found = props.sessions.find((s) => s.id === sid) ?? null;
  if (!found || !isSessionBoundToCurrentThread(found)) {
    return null;
  }
  return found;
});

const senderDenyEntries = computed(() =>
  Object.entries(props.thread.sender_violations).filter(([sid, count]) => {
    if (count <= 0) {
      return false;
    }
    const found = props.sessions.find((s) => s.id === sid);
    return !found || isSessionBoundToCurrentThread(found);
  }),
);

const decisionKeyPoints = computed<string[]>(() => {
  const pts: string[] = [];
  const d = props.targetMessage.details;
  if (d?.goal) {
    pts.push(d.goal);
  }
  if (d?.changes_summary) {
    pts.push(d.changes_summary);
  }
  if (d?.questions && d.questions.length > 0) {
    pts.push(...d.questions.slice(0, 2));
  }
  if (d?.options && d.options.length > 0) {
    pts.push(...d.options.slice(0, 2));
  }
  if (pts.length === 0 && props.targetMessage.summary) {
    pts.push(props.targetMessage.summary);
  }
  return pts.slice(0, 3);
});

function boundaryTagLabel(tag: string): string {
  switch (tag) {
    case 'contract':
      return 'contract 접촉';
    case 'policy':
      return 'guard-policy.yaml';
    case 'tokens':
      return 'tokens.css';
    default:
      return tag;
  }
}
</script>

<template>
  <!-- Compact Decision Action Bar Mode (AG-22: integrated above StageInspector Left/Right I/O) -->
  <section
    v-if="compact"
    aria-label="컴팩트 승인 액션 바"
    class="rounded-panel border bg-surface"
    :class="
      decisionKind === 'escalation'
        ? 'border-status-blocked-border'
        : 'border-status-wait-border'
    "
  >
    <!-- Row 1: Route & Key 3-Signal Summary Badges -->
    <div
      class="flex flex-wrap items-center justify-between gap-2 rounded-t-panel border-b px-3.5 py-2"
      :class="
        decisionKind === 'escalation'
          ? 'border-status-blocked-border bg-status-blocked-bg'
          : 'border-status-wait-border bg-status-wait-bg'
      "
    >
      <div class="flex flex-wrap items-center gap-1.5">
        <ShieldAlert
          v-if="decisionKind === 'escalation'"
          class="h-4 w-4 shrink-0 text-status-blocked"
        />
        <CheckCircle2
          v-else-if="decisionKind === 'final_report'"
          class="h-4 w-4 shrink-0 text-status-wait"
        />
        <Lock
          v-else
          class="h-4 w-4 shrink-0 text-status-wait"
        />
        <span
          class="text-meta font-semibold"
          :class="
            decisionKind === 'escalation' ? 'text-status-blocked' : 'text-status-wait'
          "
        >
          <template v-if="decisionKind === 'escalation'">
            에스컬레이션 판단 대기: {{ fromLabel }} → {{ toLabel }}
          </template>
          <template v-else-if="decisionKind === 'final_report'">
            최종 완료 보고 대기: {{ fromLabel }} → {{ toLabel }}
          </template>
          <template v-else>
            승인 대기: {{ fromLabel }} → {{ toLabel }}
          </template>
        </span>
        <span class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-secondary">
          {{ targetMessage.type.toUpperCase() }}
        </span>
        <span
          v-if="thread.git_diff_stat.available"
          class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-secondary"
        >
          {{ touchedFilesCount }} files
        </span>
        <span
          v-for="tag in boundaryTags"
          :key="tag"
          class="rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-blocked"
        >
          {{ boundaryTagLabel(tag) }}
        </span>
        <span
          v-if="(targetMessage.targets?.length ?? 0) > 0"
          class="rounded-tag border border-status-wait-border bg-surface px-1.5 py-0.5 font-mono text-code text-status-wait"
        >
          Scope Lock {{ targetMessage.targets?.length }}
        </span>
        <button
          v-for="[sid, count] in senderDenyEntries"
          :key="sid"
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked hover:opacity-85"
          @click="emit('openSession', sid)"
        >
          <AlertTriangle class="h-3 w-3" />
          <span>DENY {{ count }}</span>
        </button>
        <span
          v-if="senderDenyEntries.length === 0 && activeSenderSession"
          class="rounded-tag border border-status-active-border bg-surface px-1.5 py-0.5 font-mono text-code text-status-active"
        >
          DENY 0
        </span>
      </div>

      <span
        v-if="(extraPendingCount ?? 0) > 0"
        class="rounded-tag border border-status-wait-border bg-surface px-2 py-0.5 font-mono text-code font-medium text-status-wait"
      >
        +{{ extraPendingCount }}건 추가 대기
      </span>
    </div>

    <!-- Row 2: Compact Summary + Inline Controls & Actions -->
    <div class="flex flex-col gap-2 px-3.5 py-2.5">
      <p
        v-if="targetMessage.summary"
        class="truncate text-meta font-medium text-fg-primary"
        :title="targetMessage.summary"
      >
        {{ targetMessage.summary }}
      </p>
      <!-- Compact Type 1: Agent-to-Agent Handoff -->
      <template v-if="decisionKind === 'agent_handoff'">
        <div class="flex flex-wrap items-center gap-2">
          <input
            :id="`decision-compact-directive-${targetMessage.id}`"
            ref="directiveInputRef"
            v-model="draftComment"
            type="text"
            :maxlength="MAX_COMMENT_LENGTH"
            placeholder="승인 지시어 입력 (선택 · 비워두면 지시어 없이 승인)"
            class="min-w-0 flex-1 rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
            @input="handleDirectiveInput"
          >

          <div class="relative">
            <button
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-canvas px-2 py-1.5 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
              :aria-expanded="pickerOpen"
              @click="pickerOpen = !pickerOpen"
            >
              <span>{{ activePresetLabel }}</span>
              <ChevronDown class="h-3 w-3" />
            </button>
            <div
              v-if="pickerOpen"
              class="absolute right-0 z-30 mt-1 w-72 overflow-hidden rounded-panel border border-border-strong bg-surface shadow-lg"
            >
              <div
                v-if="sortedPresets.length === 0"
                class="px-3 py-2.5 text-code text-fg-muted"
              >
                저장된 프리셋이 없습니다.
              </div>
              <div
                v-else
                class="max-h-56 divide-y divide-border-subtle overflow-y-auto"
              >
                <button
                  v-for="preset in sortedPresets"
                  :key="preset.id"
                  type="button"
                  class="flex w-full cursor-pointer flex-col gap-0.5 px-3 py-2 text-left hover:bg-surface-hover"
                  @click="selectPreset(preset)"
                >
                  <span class="font-mono text-code font-semibold text-fg-primary">
                    {{ formatPresetBadge(preset) }}
                  </span>
                  <span class="line-clamp-2 text-code text-fg-secondary">
                    {{ preset.comment }}
                  </span>
                </button>
              </div>
            </div>
          </div>

          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-canvas px-2 py-1.5 text-code text-fg-secondary hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            title="프리셋 관리"
            @click="emit('managePresets', targetMessage)"
          >
            <Settings2 class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">프리셋 관리</span>
          </button>

          <label
            v-if="concreteRoute && trimmedDraft !== ''"
            class="inline-flex cursor-pointer items-center gap-1 text-code text-fg-secondary"
            :title="`${routeLabel} 경로 기본값으로 저장`"
          >
            <input
              v-model="saveAsDefault"
              type="checkbox"
              class="rounded-control border border-border-strong"
            >
            <span>기본 저장</span>
          </label>

          <div class="flex items-center gap-1.5">
            <ActionButton
              variant="danger"
              :disabled="isBusy"
              @click="emit('reject', targetMessage)"
            >
              <XCircle class="h-4 w-4" />
              <span>반려</span>
            </ActionButton>
            <ActionButton
              variant="approve"
              :loading="isBusy"
              @click="handleAgentApprove"
            >
              <Check class="h-4 w-4" />
              <span>승인</span>
            </ActionButton>
          </div>
        </div>
        <p
          v-if="validationError"
          class="text-code text-status-blocked"
        >
          {{ validationError }}
        </p>
      </template>

      <!-- Compact Type 2: Final Report Confirmation -->
      <template v-else-if="decisionKind === 'final_report'">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-meta text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="showFinalReportReply = !showFinalReportReply"
          >
            <MessageSquarePlus class="h-3.5 w-3.5" />
            <span>{{ showFinalReportReply ? '추가 지시 접기' : `+ ${fromLabel}에 추가 지시` }}</span>
          </button>

          <div class="flex flex-wrap items-center gap-1.5">
            <ActionButton
              variant="danger"
              :disabled="isBusy"
              @click="emit('reject', targetMessage)"
            >
              <XCircle class="h-4 w-4" />
              <span>반려</span>
            </ActionButton>
            <ActionButton
              variant="ghost"
              :disabled="isBusy"
              @click="handleAckOnly"
            >
              <span>확인만</span>
            </ActionButton>
            <ActionButton
              variant="approve"
              :loading="isBusy"
              @click="handleApproveAndClose"
            >
              <CheckCircle2 class="h-4 w-4" />
              <span>승인 후 종료</span>
            </ActionButton>
          </div>
        </div>

        <div
          v-if="showFinalReportReply"
          class="flex flex-wrap items-center gap-2 pt-1"
        >
          <input
            :id="`decision-compact-final-reply-${targetMessage.id}`"
            ref="directiveInputRef"
            v-model="draftComment"
            type="text"
            :maxlength="MAX_COMMENT_LENGTH"
            :placeholder="`${fromLabel}에게 전달할 추가 지시 내용을 입력하세요`"
            class="min-w-0 flex-1 rounded-control border border-border-strong bg-canvas px-2.5 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
          <ActionButton
            variant="primary"
            :loading="isBusy"
            @click="handleFinalReportReply"
          >
            <Check class="h-4 w-4" />
            <span>추가 지시 회신</span>
          </ActionButton>
        </div>
        <p
          v-if="validationError"
          class="text-code text-status-blocked"
        >
          {{ validationError }}
        </p>
      </template>

      <!-- Compact Type 3: Escalation Judgment -->
      <template v-else>
        <div class="flex flex-wrap items-center gap-2">
          <input
            :id="`decision-compact-escalation-${targetMessage.id}`"
            ref="directiveInputRef"
            v-model="draftComment"
            type="text"
            :maxlength="MAX_COMMENT_LENGTH"
            :placeholder="`${fromLabel}에게 회신할 판단·지시 내용을 입력하세요 (필수)`"
            class="min-w-0 flex-1 rounded-control border border-status-blocked-border bg-canvas px-2.5 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
          <div class="flex items-center gap-1.5">
            <ActionButton
              variant="danger"
              :disabled="isBusy"
              @click="emit('reject', targetMessage)"
            >
              <XCircle class="h-4 w-4" />
              <span>반려</span>
            </ActionButton>
            <ActionButton
              variant="ghost"
              :disabled="isBusy"
              @click="handleAckOnly"
            >
              <span>확인 완료</span>
            </ActionButton>
            <ActionButton
              variant="primary"
              :loading="isBusy"
              :disabled="trimmedDraft === ''"
              @click="handleEscalationReply"
            >
              <Check class="h-4 w-4" />
              <span>회신</span>
            </ActionButton>
          </div>
        </div>
        <p
          v-if="validationError"
          class="text-code text-status-blocked"
        >
          {{ validationError }}
        </p>
      </template>
    </div>
  </section>

  <!-- Full 10-Second Decision Card Mode (Default / Backward Compatible) -->
  <section
    v-else
    aria-label="10초 의사결정 카드"
    class="overflow-hidden rounded-panel border bg-surface"
    :class="
      decisionKind === 'escalation'
        ? 'border-status-blocked-border'
        : 'border-status-wait-border'
    "
  >
    <!-- Top Header Strip -->
    <div
      class="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
      :class="
        decisionKind === 'escalation'
          ? 'border-status-blocked-border bg-status-blocked-bg'
          : 'border-status-wait-border bg-status-wait-bg'
      "
    >
      <div class="flex flex-wrap items-center gap-2">
        <ShieldAlert
          v-if="decisionKind === 'escalation'"
          class="h-4 w-4 shrink-0 text-status-blocked"
        />
        <CheckCircle2
          v-else-if="decisionKind === 'final_report'"
          class="h-4 w-4 shrink-0 text-status-wait"
        />
        <Lock
          v-else
          class="h-4 w-4 shrink-0 text-status-wait"
        />
        <span
          class="text-section-title font-semibold"
          :class="
            decisionKind === 'escalation' ? 'text-status-blocked' : 'text-status-wait'
          "
        >
          <template v-if="decisionKind === 'escalation'">
            에스컬레이션 판단 요청
          </template>
          <template v-else-if="decisionKind === 'final_report'">
            최종 완료 보고 확인
          </template>
          <template v-else>
            {{ fromLabel }} → {{ toLabel }} 전달 승인 대기
          </template>
        </span>
        <span class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-secondary">
          {{ targetMessage.type.toUpperCase() }}
        </span>
        <span
          v-if="(targetMessage.targets?.length ?? 0) > 0"
          class="rounded-tag border border-status-wait-border bg-surface px-1.5 py-0.5 font-mono text-code text-status-wait"
        >
          Scope Lock {{ targetMessage.targets?.length }}
        </span>
      </div>

      <span
        v-if="(extraPendingCount ?? 0) > 0"
        class="rounded-tag border border-status-wait-border bg-surface px-2 py-0.5 font-mono text-code font-medium text-status-wait"
      >
        +{{ extraPendingCount }}건 추가 대기 (하단 메시지 타래 참조)
      </span>
    </div>

    <!-- 3-Signal Evidence Strip -->
    <div class="grid grid-cols-1 gap-3 border-b border-border-subtle bg-canvas p-4 lg:grid-cols-3">
      <!-- Column 1: Scope & Sensitive Boundary -->
      <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-surface p-3">
        <div class="flex items-center justify-between gap-2">
          <span class="text-meta font-semibold text-fg-primary">
            ① 변경 범위 · 민감 경계
          </span>
          <span class="font-mono text-code text-fg-muted">
            워크스페이스 미커밋 기준
          </span>
        </div>

        <p class="text-meta text-fg-secondary">
          <template v-if="!thread.git_diff_stat.available">
            Git diff 정보 없음
          </template>
          <template v-else-if="touchedFilesCount === 0">
            미커밋 0 files (커밋 완료 또는 변경 없음)
          </template>
          <template v-else>
            미커밋 <strong class="font-mono text-fg-primary">{{ touchedFilesCount }} files</strong>
            <span
              v-if="thread.git_diff_stat.summary"
              class="text-fg-muted"
            >
              · {{ thread.git_diff_stat.summary }}
            </span>
          </template>
        </p>

        <div
          v-if="boundaryTags.length > 0"
          class="flex flex-wrap gap-1.5"
        >
          <span
            v-for="tag in boundaryTags"
            :key="tag"
            class="rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-medium text-status-blocked"
          >
            {{ boundaryTagLabel(tag) }}
          </span>
        </div>
        <p
          v-else
          class="text-code text-fg-muted"
        >
          민감 계약·정책·토큰 파일 접촉 없음
        </p>

        <div
          v-if="keyReferences.length > 0"
          class="pt-1"
        >
          <ReferenceChipList
            :references="keyReferences"
            compact
            @open-file="emit('openFile', $event)"
          />
        </div>
      </div>

      <!-- Column 2: Verification / Gate / Safety (Deterministic vs AI Report) -->
      <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-surface p-3">
        <span class="text-meta font-semibold text-fg-primary">
          ② 검증 · 관문 · 안전 근거
        </span>

        <div class="flex flex-col gap-1">
          <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
            <ShieldCheck class="h-3.5 w-3.5 text-status-active" />
            <span>결정론적 (엔진·세션 관측)</span>
          </span>
          <div
            v-if="applicableGates.length > 0"
            class="flex flex-wrap gap-1"
          >
            <span
              v-for="g in applicableGates"
              :key="g.name"
              class="rounded-tag border px-1.5 py-0.5 font-mono text-code"
              :class="
                g.invalidated
                  ? 'border-status-wait-border bg-status-wait-bg text-status-wait'
                  : g.satisfied
                    ? 'border-status-active-border bg-status-active-bg text-status-active'
                    : 'border-border-subtle bg-canvas text-fg-muted'
              "
            >
              {{ g.name }}: {{ g.invalidated ? '무효화' : g.satisfied ? '통과' : '대기' }}
            </span>
          </div>
          <p
            v-else
            class="text-code text-fg-muted"
          >
            적용된 필수 워크플로우 관문 없음
          </p>

          <div
            v-if="senderDenyEntries.length > 0"
            class="flex flex-wrap gap-1.5 pt-0.5"
          >
            <button
              v-for="[sid, count] in senderDenyEntries"
              :key="sid"
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code font-semibold text-status-blocked hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="emit('openSession', sid)"
            >
              <AlertTriangle class="h-3 w-3" />
              <span>세션 {{ sid.slice(0, 8) }} DENY {{ count }}</span>
            </button>
          </div>
          <p
            v-else-if="activeSenderSession"
            class="font-mono text-code text-status-active"
          >
            활성 발신 세션 정책 위반 DENY 0건
          </p>
          <p
            v-else
            class="font-mono text-code text-fg-muted"
          >
            발신 세션 미관측 (종료 또는 타 스레드 전환)
          </p>
        </div>

        <div class="flex flex-col gap-1 border-t border-border-subtle pt-1.5">
          <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
            <Sparkles class="h-3.5 w-3.5 text-status-info" />
            <span>비결정론적 (AI 보고)</span>
          </span>
          <p class="line-clamp-2 text-meta text-fg-secondary">
            {{ targetMessage.summary }}
          </p>
        </div>
      </div>

      <!-- Column 3: Key Decision Points -->
      <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-surface p-3">
        <span class="text-meta font-semibold text-fg-primary">
          ③ 핵심 판단 포인트
        </span>
        <ul class="flex flex-col gap-1.5 text-meta text-fg-secondary">
          <li
            v-for="(point, idx) in decisionKeyPoints"
            :key="idx"
            class="flex items-start gap-1.5"
          >
            <span
              class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-badge bg-fg-muted"
              aria-hidden="true"
            />
            <span class="break-words">{{ point }}</span>
          </li>
        </ul>
      </div>
    </div>

    <!-- Action & Inline Directive Bar -->
    <div class="flex flex-col gap-3 p-4">
      <!-- Type 1: Agent-to-Agent Handoff Approval (Always visible AG-14 directive bar) -->
      <template v-if="decisionKind === 'agent_handoff'">
        <div class="flex flex-col gap-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <label
              :for="`decision-directive-${targetMessage.id}`"
              class="text-meta font-medium text-fg-secondary"
            >
              승인 지시어 (AG-14 · 선택)
            </label>
            <div class="flex flex-wrap items-center gap-2">
              <div class="relative">
                <button
                  type="button"
                  class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-canvas px-2 py-1 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                  :aria-expanded="pickerOpen"
                  @click="pickerOpen = !pickerOpen"
                >
                  <span>{{ activePresetLabel }}</span>
                  <ChevronDown class="h-3 w-3" />
                </button>
                <div
                  v-if="pickerOpen"
                  class="absolute right-0 z-30 mt-1 w-72 overflow-hidden rounded-panel border border-border-strong bg-surface shadow-lg"
                >
                  <div
                    v-if="sortedPresets.length === 0"
                    class="px-3 py-2.5 text-code text-fg-muted"
                  >
                    저장된 프리셋이 없습니다.
                  </div>
                  <div
                    v-else
                    class="max-h-56 divide-y divide-border-subtle overflow-y-auto"
                  >
                    <button
                      v-for="preset in sortedPresets"
                      :key="preset.id"
                      type="button"
                      class="flex w-full cursor-pointer flex-col gap-0.5 px-3 py-2 text-left hover:bg-surface-hover"
                      @click="selectPreset(preset)"
                    >
                      <span class="font-mono text-code font-semibold text-fg-primary">
                        {{ formatPresetBadge(preset) }}
                      </span>
                      <span class="line-clamp-2 text-code text-fg-secondary">
                        {{ preset.comment }}
                      </span>
                    </button>
                  </div>
                </div>
              </div>

              <label
                class="inline-flex items-center gap-1.5 text-code"
                :class="
                  concreteRoute
                    ? 'cursor-pointer text-fg-secondary'
                    : 'cursor-not-allowed text-fg-muted opacity-60'
                "
                :title="
                  concreteRoute
                    ? `${routeLabel} 경로 기본값으로 저장`
                    : '구체적인 발신/수신 모드가 지정된 경우에만 기본값 저장이 가능합니다'
                "
              >
                <input
                  v-model="saveAsDefault"
                  type="checkbox"
                  :disabled="!concreteRoute"
                  class="rounded-control border border-border-strong disabled:cursor-not-allowed"
                >
                <span>{{ concreteRoute ? `${routeLabel} 기본값 저장` : '기본값 저장' }}</span>
              </label>

              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-canvas px-2 py-1 text-code text-fg-secondary hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                @click="emit('managePresets', targetMessage)"
              >
                <Settings2 class="h-3 w-3" />
                <span>프리셋 관리</span>
              </button>
            </div>
          </div>

          <textarea
            :id="`decision-directive-${targetMessage.id}`"
            ref="directiveInputRef"
            v-model="draftComment"
            rows="2"
            :maxlength="MAX_COMMENT_LENGTH"
            placeholder="다음 세션에 함께 전달할 지시어를 입력하세요 (비워두면 지시어 없이 승인)"
            class="w-full rounded-control border border-border-strong bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
            @input="handleDirectiveInput"
          />
        </div>

        <p
          v-if="validationError"
          class="text-code text-status-blocked"
        >
          {{ validationError }}
        </p>

        <div class="flex flex-wrap items-center justify-end gap-2">
          <ActionButton
            variant="danger"
            :disabled="isBusy"
            @click="emit('reject', targetMessage)"
          >
            <XCircle class="h-4 w-4" />
            <span>반려</span>
          </ActionButton>
          <ActionButton
            variant="approve"
            :loading="isBusy"
            @click="handleAgentApprove"
          >
            <Check class="h-4 w-4" />
            <span>승인 및 {{ toLabel }}로 전달</span>
          </ActionButton>
        </div>
      </template>

      <!-- Type 2: Final Report Confirmation (Directive collapsed by default) -->
      <template v-else-if="decisionKind === 'final_report'">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-meta text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="showFinalReportReply = !showFinalReportReply"
          >
            <MessageSquarePlus class="h-3.5 w-3.5" />
            <span>{{ showFinalReportReply ? '추가 지시 접기' : `+ ${fromLabel}에 추가 지시 회신` }}</span>
          </button>

          <div class="flex flex-wrap items-center gap-2">
            <ActionButton
              variant="danger"
              :disabled="isBusy"
              @click="emit('reject', targetMessage)"
            >
              <XCircle class="h-4 w-4" />
              <span>반려 → {{ fromLabel }}</span>
            </ActionButton>
            <ActionButton
              variant="ghost"
              :disabled="isBusy"
              @click="handleAckOnly"
            >
              <span>확인만 처리</span>
            </ActionButton>
            <ActionButton
              variant="approve"
              :loading="isBusy"
              @click="handleApproveAndClose"
            >
              <CheckCircle2 class="h-4 w-4" />
              <span>확인 및 스레드 종료</span>
            </ActionButton>
          </div>
        </div>

        <div
          v-if="showFinalReportReply"
          class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3"
        >
          <label
            :for="`decision-final-reply-${targetMessage.id}`"
            class="text-meta font-medium text-fg-secondary"
          >
            {{ fromLabel }}에게 보낼 추가 지시 (입력 후 전송 시 {{ fromLabel }} 세션이 다시 깨어납니다)
          </label>
          <textarea
            :id="`decision-final-reply-${targetMessage.id}`"
            ref="directiveInputRef"
            v-model="draftComment"
            rows="2"
            :maxlength="MAX_COMMENT_LENGTH"
            placeholder="추가 작업 또는 수정 지시 내용을 입력하세요"
            class="w-full rounded-control border border-border-strong bg-surface px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          />
          <p
            v-if="validationError"
            class="text-code text-status-blocked"
          >
            {{ validationError }}
          </p>
          <div class="flex justify-end">
            <ActionButton
              variant="primary"
              :loading="isBusy"
              @click="handleFinalReportReply"
            >
              <Check class="h-4 w-4" />
              <span>{{ fromLabel }}에게 추가 지시 회신</span>
            </ActionButton>
          </div>
        </div>
      </template>

      <!-- Type 3: Escalation Judgment (Directive required for primary reply CTA) -->
      <template v-else>
        <div class="flex flex-col gap-2">
          <label
            :for="`decision-escalation-${targetMessage.id}`"
            class="text-meta font-semibold text-status-blocked"
          >
            판단·지시 내용 (필수 — {{ fromLabel }} 세션으로 즉시 회신됩니다)
          </label>
          <textarea
            :id="`decision-escalation-${targetMessage.id}`"
            ref="directiveInputRef"
            v-model="draftComment"
            rows="2"
            :maxlength="MAX_COMMENT_LENGTH"
            placeholder="에스컬레이션에 대한 결정 또는 해결 방향을 입력하세요"
            class="w-full rounded-control border border-status-blocked-border bg-canvas px-3 py-2 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          />
          <p
            v-if="validationError"
            class="text-code text-status-blocked"
          >
            {{ validationError }}
          </p>
        </div>

        <div class="flex flex-wrap items-center justify-end gap-2">
          <ActionButton
            variant="danger"
            :disabled="isBusy"
            @click="emit('reject', targetMessage)"
          >
            <XCircle class="h-4 w-4" />
            <span>반려</span>
          </ActionButton>
          <ActionButton
            variant="ghost"
            :disabled="isBusy"
            @click="handleAckOnly"
          >
            <span>확인 완료(수동 조치)</span>
          </ActionButton>
          <ActionButton
            variant="primary"
            :loading="isBusy"
            :disabled="trimmedDraft === ''"
            @click="handleEscalationReply"
          >
            <Check class="h-4 w-4" />
            <span>{{ fromLabel }}에게 결정 회신</span>
          </ActionButton>
        </div>
      </template>
    </div>
  </section>
</template>
