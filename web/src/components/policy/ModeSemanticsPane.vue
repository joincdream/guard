<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  AlertTriangle,
  ArrowRight,
  BookOpen,
  Copy,
  Download,
  Eye,
  History,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Trash2,
  Upload,
} from 'lucide-vue-next';
import type {
  ModeSemanticsPaneEmits,
  ModeSemanticsPaneProps,
} from '../../contract/components';
import type {
  ModeRoutingGuidanceView,
  ModeSemanticSpecView,
  SemanticsWorkflowConflictView,
} from '../../contract/schema';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<ModeSemanticsPaneProps>();
const emit = defineEmits<ModeSemanticsPaneEmits>();

const HANDOFF_TYPES = ['task', 'verify', 'fix', 'review', 'reply'] as const;

type SemanticsTab = 'editor' | 'preview' | 'history';
const activeTab = ref<SemanticsTab>('editor');

const draftModes = ref<Record<string, ModeSemanticSpecView>>({});
const selectedMode = ref<string>('plan');
const changeNote = ref<string>('');
const hasLocalEdits = ref<boolean>(false);
const yamlCopied = ref<boolean>(false);

// Add custom mode inputs
const newModeName = ref<string>('');
const newModeTitle = ref<string>('');
const newModeRole = ref<string>('');

// Routing rule draft
const newRouteWhen = ref<string>('');
const newRouteTo = ref<string>('review');
const newRouteType = ref<string>('review');

function cloneModesMap(src: Record<string, ModeSemanticSpecView> | undefined): Record<string, ModeSemanticSpecView> {
  const out: Record<string, ModeSemanticSpecView> = {};
  if (!src) {
    return out;
  }
  for (const [k, v] of Object.entries(src)) {
    out[k] = {
      title: v.title ?? '',
      role: v.role ?? '',
      responsibilities: v.responsibilities ? [...v.responsibilities] : [],
      exit_criteria: v.exit_criteria ? [...v.exit_criteria] : [],
      routing_rules: v.routing_rules
        ? v.routing_rules.map((r) => ({ when: r.when, to: r.to, type: r.type }))
        : [],
      escalate_to_human_when: v.escalate_to_human_when ? [...v.escalate_to_human_when] : [],
    };
  }
  return out;
}

watch(
  () => props.semantics?.effective?.modes,
  (next) => {
    draftModes.value = cloneModesMap(next);
    hasLocalEdits.value = false;
    const keys = Object.keys(draftModes.value).sort();
    const first = keys[0];
    if (first && !draftModes.value[selectedMode.value]) {
      selectedMode.value = first;
    }
  },
  { immediate: true, deep: true },
);

const modeKeys = computed<string[]>(() => Object.keys(draftModes.value).sort());

const activeSpec = computed<ModeSemanticSpecView | null>(() => {
  return draftModes.value[selectedMode.value] ?? null;
});

const sourceBadgeLabel = computed<string>(() => {
  const s = props.semantics;
  if (!s) {
    return 'OFF';
  }
  if (s.source === 'db') {
    return `DB v${s.version}`;
  }
  if (s.source === 'yaml') {
    return 'YAML';
  }
  return 'OFF';
});

const allTargetModes = computed<string[]>(() => {
  const set = new Set<string>(['plan', 'dev', 'test', 'review', 'human']);
  for (const k of modeKeys.value) {
    set.add(k);
  }
  for (const m of props.semantics?.available_modes ?? []) {
    if (m.trim()) {
      set.add(m.trim().toLowerCase());
    }
  }
  return Array.from(set).sort();
});

const conflicts = computed<SemanticsWorkflowConflictView[]>(
  () => props.semantics?.workflow_conflicts ?? [],
);

function findRouteConflict(rule: ModeRoutingGuidanceView): SemanticsWorkflowConflictView | undefined {
  const from = selectedMode.value.toLowerCase();
  const to = rule.to.trim().toLowerCase();
  const typ = (rule.type ?? 'review').trim().toLowerCase() || 'review';
  return conflicts.value.find(
    (c) =>
      c.from_mode.toLowerCase() === from &&
      c.to_mode.toLowerCase() === to &&
      c.handoff_type.toLowerCase() === typ,
  );
}

function listText(items: string[] | undefined): string {
  return (items ?? []).join('\n');
}

function updateListField(
  field: 'responsibilities' | 'exit_criteria' | 'escalate_to_human_when',
  raw: string,
): void {
  const spec = activeSpec.value;
  if (!spec) {
    return;
  }
  spec[field] = raw
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
  hasLocalEdits.value = true;
}

function addCustomMode(): void {
  const key = newModeName.value.trim().toLowerCase();
  const role = newModeRole.value.trim();
  if (!key || !role) {
    return;
  }
  if (draftModes.value[key] || ['all', 'qa', 'human', 'user'].includes(key)) {
    return;
  }
  draftModes.value[key] = {
    title: newModeTitle.value.trim(),
    role,
    responsibilities: [],
    exit_criteria: [],
    routing_rules: [],
    escalate_to_human_when: [],
  };
  selectedMode.value = key;
  newModeName.value = '';
  newModeTitle.value = '';
  newModeRole.value = '';
  hasLocalEdits.value = true;
}

function removeMode(key: string): void {
  const next = cloneModesMap(draftModes.value);
  delete next[key];
  draftModes.value = next;
  const remaining = Object.keys(next).sort();
  selectedMode.value = remaining[0] ?? '';
  hasLocalEdits.value = true;
}

function addRoutingRule(): void {
  const spec = activeSpec.value;
  const when = newRouteWhen.value.trim();
  const to = newRouteTo.value.trim().toLowerCase();
  if (!spec || !when || !to) {
    return;
  }
  const rules = spec.routing_rules ? [...spec.routing_rules] : [];
  rules.push({
    when,
    to,
    type: newRouteType.value.trim().toLowerCase() || undefined,
  });
  spec.routing_rules = rules;
  newRouteWhen.value = '';
  hasLocalEdits.value = true;
}

function removeRoutingRule(index: number): void {
  const spec = activeSpec.value;
  if (!spec || !spec.routing_rules) {
    return;
  }
  spec.routing_rules = spec.routing_rules.filter((_, idx) => idx !== index);
  hasLocalEdits.value = true;
}

function handleSave(): void {
  emit('saveSemantics', {
    preset_id: 'custom',
    policy: {
      modes: cloneModesMap(draftModes.value),
    },
    note: changeNote.value.trim() || undefined,
  });
  changeNote.value = '';
}

function handleApplyPreset(presetId: string): void {
  emit('applyPreset', {
    preset_id: presetId,
    note: `apply preset ${presetId}`,
  });
}

function handleOpenPreview(): void {
  activeTab.value = 'preview';
  if (selectedMode.value) {
    emit('previewSemantics', selectedMode.value);
  }
}

function handleCopyYAML(): void {
  const text = props.exportedYAML?.yaml;
  if (!text) {
    emit('exportSemanticsYAML');
    return;
  }
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    void navigator.clipboard.writeText(text).then(() => {
      yamlCopied.value = true;
      setTimeout(() => {
        yamlCopied.value = false;
      }, 2000);
    });
  }
}
</script>

<template>
  <section
    class="border-b border-border-subtle bg-surface px-5 py-4"
    aria-label="모드 시맨틱 레이어 관리"
  >
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <BookOpen class="h-4 w-4 text-status-info" />
        <h3 class="text-section-title font-semibold text-fg-primary">
          모드 시맨틱 레이어 (Mode Semantics)
        </h3>
        <StatusBadge
          :label="sourceBadgeLabel"
          :tone="semantics?.source === 'db' ? 'info' : 'idle'"
        />
        <StatusBadge
          v-if="semantics?.preset_id"
          :label="semantics.preset_id"
          tone="active"
        />
        <span
          v-if="conflicts.length > 0"
          class="inline-flex items-center gap-1 rounded-badge border border-status-wait-border bg-status-wait-bg px-2 py-0.5 font-mono text-code text-status-wait"
        >
          <AlertTriangle class="h-3 w-3" />
          <span>충돌 {{ conflicts.length }}건</span>
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="handleApplyPreset('standard-4mode')"
        >
          <span>Standard 4-Mode</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="handleApplyPreset('off')"
        >
          <span>Off</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          :disabled="Boolean(saving) || !semantics?.has_yaml_base"
          @click="emit('importSemanticsFromYAML')"
        >
          <Upload class="h-3.5 w-3.5" />
          <span>YAML 불러오기</span>
        </ActionButton>
        <ActionButton
          variant="ghost"
          @click="emit('exportSemanticsYAML')"
        >
          <Download class="h-3.5 w-3.5" />
          <span>YAML 내보내기</span>
        </ActionButton>
        <ActionButton
          v-if="semantics?.source === 'db'"
          variant="ghost"
          :disabled="Boolean(saving)"
          @click="emit('resetSemanticsToYAML')"
        >
          <RotateCcw class="h-3.5 w-3.5" />
          <span>YAML 기본값 복원</span>
        </ActionButton>
      </div>
    </div>

    <div
      v-if="semantics?.yaml_drift"
      class="mt-3 flex items-center gap-2 rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
    >
      <AlertTriangle class="h-4 w-4 shrink-0" />
      <span>guard-policy.yaml의 modes 섹션과 DB 시맨틱이 다릅니다. [YAML 불러오기] 또는 [YAML 내보내기]로 동기화하세요.</span>
    </div>

    <div
      v-if="error"
      class="mt-3 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="exportedYAML"
      class="mt-3 flex flex-col gap-2 rounded-panel border border-border-subtle bg-canvas p-3"
    >
      <div class="flex items-center justify-between gap-2">
        <span class="font-mono text-code text-fg-secondary">
          Exported YAML ({{ exportedYAML.source }} v{{ exportedYAML.version }})
        </span>
        <ActionButton
          variant="ghost"
          @click="handleCopyYAML"
        >
          <Copy class="h-3.5 w-3.5" />
          <span>{{ yamlCopied ? '복사됨' : '복사' }}</span>
        </ActionButton>
      </div>
      <pre class="overflow-x-auto rounded-control border border-border-subtle bg-surface p-2.5 font-mono text-code text-fg-primary">{{ exportedYAML.yaml }}</pre>
    </div>

    <nav class="mt-3 flex flex-wrap items-center gap-1.5 border-b border-border-subtle pb-2">
      <button
        type="button"
        class="rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'editor'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'editor'"
      >
        모드 역할 · 라우팅 ({{ modeKeys.length }})
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'preview'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="handleOpenPreview"
      >
        <Eye class="h-3 w-3" />
        <span>프롬프트 미리보기</span>
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded-control px-3 py-1 text-meta font-medium transition-colors"
        :class="
          activeTab === 'history'
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="activeTab = 'history'; emit('refreshRevisions')"
      >
        <History class="h-3 w-3" />
        <span>변경 이력 ({{ revisions.length }})</span>
      </button>
    </nav>

    <div
      v-if="activeTab === 'editor'"
      class="mt-3 flex flex-col gap-3"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="key in modeKeys"
            :key="key"
            type="button"
            class="rounded-control border px-2.5 py-1 font-mono text-code font-medium uppercase transition-colors"
            :class="
              selectedMode === key
                ? 'border-status-info-border bg-status-info-bg text-status-info'
                : 'border-border-subtle bg-canvas text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
            "
            @click="selectedMode = key"
          >
            {{ key }}
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="changeNote"
            type="text"
            placeholder="변경 메모 (선택)"
            class="rounded-control border border-border-strong bg-canvas px-2.5 py-1 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
          >
          <ActionButton
            variant="primary"
            :loading="Boolean(saving)"
            :disabled="!hasLocalEdits && changeNote.trim() === ''"
            @click="handleSave"
          >
            <Save class="h-3.5 w-3.5" />
            <span>DB 저장</span>
          </ActionButton>
        </div>
      </div>

      <div
        v-if="activeSpec"
        class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-canvas p-3.5"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-mono text-code font-semibold uppercase text-fg-primary">
            MODE: {{ selectedMode }}
          </span>
          <ActionButton
            variant="ghost"
            @click="removeMode(selectedMode)"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>모드 삭제</span>
          </ActionButton>
        </div>

        <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
          <label class="flex flex-col gap-1 text-meta">
            <span class="font-medium text-fg-secondary">제목 (Title, ≤80자)</span>
            <input
              v-model="activeSpec.title"
              type="text"
              class="rounded-control border border-border-strong bg-surface px-2.5 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              @input="hasLocalEdits = true"
            >
          </label>
          <label class="flex flex-col gap-1 text-meta">
            <span class="font-medium text-fg-secondary">역할 (Role, ≤240자, 필수)</span>
            <input
              v-model="activeSpec.role"
              type="text"
              class="rounded-control border border-border-strong bg-surface px-2.5 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              @input="hasLocalEdits = true"
            >
          </label>
        </div>

        <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
          <label class="flex flex-col gap-1 text-meta">
            <span class="font-medium text-fg-secondary">책임 (줄바꿈 구분, ≤8)</span>
            <textarea
              rows="3"
              :value="listText(activeSpec.responsibilities)"
              class="rounded-control border border-border-strong bg-surface px-2.5 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              @input="updateListField('responsibilities', ($event.target as HTMLTextAreaElement).value)"
            />
          </label>
          <label class="flex flex-col gap-1 text-meta">
            <span class="font-medium text-fg-secondary">완료 조건 (줄바꿈 구분, ≤8)</span>
            <textarea
              rows="3"
              :value="listText(activeSpec.exit_criteria)"
              class="rounded-control border border-border-strong bg-surface px-2.5 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              @input="updateListField('exit_criteria', ($event.target as HTMLTextAreaElement).value)"
            />
          </label>
          <label class="flex flex-col gap-1 text-meta">
            <span class="font-medium text-fg-secondary">에스컬레이션 기준 (줄바꿈 구분, ≤6)</span>
            <textarea
              rows="3"
              :value="listText(activeSpec.escalate_to_human_when)"
              class="rounded-control border border-border-strong bg-surface px-2.5 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              @input="updateListField('escalate_to_human_when', ($event.target as HTMLTextAreaElement).value)"
            />
          </label>
        </div>

        <div class="border-t border-border-subtle pt-3">
          <p class="mb-2 text-meta font-semibold text-fg-primary">
            상황별 핸드오프 라우팅 규칙 ({{ activeSpec.routing_rules?.length ?? 0 }}/10)
          </p>
          <div
            v-if="activeSpec.routing_rules && activeSpec.routing_rules.length > 0"
            class="mb-2.5 flex flex-col gap-1.5"
          >
            <div
              v-for="(rule, idx) in activeSpec.routing_rules"
              :key="`${idx}-${rule.to}-${rule.type ?? ''}`"
              class="flex flex-wrap items-center justify-between gap-2 rounded-control border px-3 py-1.5 text-meta"
              :class="
                findRouteConflict(rule)
                  ? 'border-status-wait-border bg-status-wait-bg'
                  : 'border-border-subtle bg-surface'
              "
            >
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-fg-primary">{{ rule.when }}</span>
                <ArrowRight class="h-3 w-3 text-fg-muted" />
                <span class="rounded-badge border border-status-info-border bg-status-info-bg px-1.5 py-0.5 font-mono text-code text-status-info">
                  {{ rule.to }}{{ rule.type ? ` (${rule.type})` : '' }}
                </span>
                <span
                  v-if="findRouteConflict(rule)"
                  class="inline-flex items-center gap-1 rounded-badge border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code text-status-blocked"
                  :title="findRouteConflict(rule)?.reason"
                >
                  <AlertTriangle class="h-3 w-3" />
                  <span>Workflow 충돌: {{ findRouteConflict(rule)?.violation_code }}</span>
                </span>
              </div>
              <button
                type="button"
                class="rounded-control p-1 text-fg-muted hover:bg-surface-hover hover:text-status-blocked"
                aria-label="라우팅 규칙 삭제"
                @click="removeRoutingRule(idx)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model="newRouteWhen"
              type="text"
              placeholder="상황 (예: 구현 및 빌드 통과)"
              class="min-w-0 flex-1 rounded-control border border-border-strong bg-surface px-2.5 py-1 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
            >
            <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
            <select
              v-model="newRouteTo"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
            >
              <option
                v-for="m in allTargetModes"
                :key="`rt-${m}`"
                :value="m"
              >
                {{ m }}
              </option>
            </select>
            <select
              v-model="newRouteType"
              class="rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
            >
              <option
                v-for="t in HANDOFF_TYPES"
                :key="`rtp-${t}`"
                :value="t"
              >
                {{ t }}
              </option>
            </select>
            <ActionButton
              variant="ghost"
              @click="addRoutingRule"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>규칙 추가</span>
            </ActionButton>
          </div>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 rounded-panel border border-dashed border-border-strong bg-canvas px-3 py-2.5">
        <span class="text-meta font-semibold text-fg-secondary">+ 커스텀 모드 추가:</span>
        <input
          v-model="newModeName"
          type="text"
          placeholder="키 (예: sec)"
          class="w-28 rounded-control border border-border-strong bg-surface px-2 py-1 font-mono text-code text-fg-primary"
        >
        <input
          v-model="newModeTitle"
          type="text"
          placeholder="제목 (예: 보안 감사관)"
          class="w-40 rounded-control border border-border-strong bg-surface px-2 py-1 text-meta text-fg-primary"
        >
        <input
          v-model="newModeRole"
          type="text"
          placeholder="역할 설명 (필수)"
          class="min-w-0 flex-1 rounded-control border border-border-strong bg-surface px-2 py-1 text-meta text-fg-primary"
        >
        <ActionButton
          variant="ghost"
          @click="addCustomMode"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>모드 추가</span>
        </ActionButton>
      </div>
    </div>

    <div
      v-else-if="activeTab === 'preview'"
      class="mt-3 flex flex-col gap-3 rounded-panel border border-border-subtle bg-canvas p-3.5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="key in modeKeys"
            :key="`pv-${key}`"
            type="button"
            class="rounded-control border px-2.5 py-1 font-mono text-code uppercase"
            :class="
              selectedMode === key
                ? 'border-status-info-border bg-status-info-bg text-status-info'
                : 'border-border-subtle bg-surface text-fg-secondary hover:text-fg-primary'
            "
            @click="selectedMode = key; emit('previewSemantics', key)"
          >
            {{ key }}
          </button>
        </div>
        <ActionButton
          variant="ghost"
          :loading="Boolean(previewing)"
          @click="selectedMode && emit('previewSemantics', selectedMode)"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          <span>새로고침</span>
        </ActionButton>
      </div>

      <div
        v-if="preview && preview.enabled"
        class="flex flex-col gap-2"
      >
        <p class="font-mono text-code text-fg-secondary">
          Envelope &lt;mode_semantics&gt; Block ({{ preview.source }} v{{ preview.version }} · {{ preview.mode }})
        </p>
        <pre class="overflow-x-auto rounded-control border border-border-subtle bg-surface p-3 font-mono text-code text-fg-primary">{{ preview.envelope_block }}</pre>
        <p class="font-mono text-code text-fg-secondary">
          Wakeup 1-Line Summary
        </p>
        <pre class="overflow-x-auto rounded-control border border-border-subtle bg-surface p-2.5 font-mono text-code text-fg-primary">{{ preview.wakeup_summary || '-' }}</pre>
      </div>
      <p
        v-else
        class="text-meta text-fg-muted"
      >
        선택한 모드에 활성화된 시맨틱 블록이 없습니다.
      </p>
    </div>

    <div
      v-else
      class="mt-3 flex flex-col gap-2"
    >
      <div class="flex justify-end">
        <ActionButton
          variant="ghost"
          @click="emit('refreshRevisions')"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          <span>새로고침</span>
        </ActionButton>
      </div>
      <div
        v-if="revisions.length === 0"
        class="rounded-control border border-border-subtle bg-canvas p-4 text-center text-meta text-fg-muted"
      >
        아직 저장된 모드 시맨틱 변경 이력이 없습니다.
      </div>
      <div
        v-else
        class="overflow-x-auto rounded-panel border border-border-subtle bg-canvas"
      >
        <table class="w-full border-collapse text-meta">
          <thead>
            <tr class="border-b border-border-subtle bg-surface text-left font-mono text-code text-fg-secondary">
              <th class="px-3 py-2">
                버전
              </th>
              <th class="px-3 py-2">
                프리셋
              </th>
              <th class="px-3 py-2">
                작성자
              </th>
              <th class="px-3 py-2">
                메모
              </th>
              <th class="px-3 py-2">
                시각
              </th>
              <th class="px-3 py-2 text-right">
                작업
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="rev in revisions"
              :key="rev.version"
              class="border-b border-border-subtle last:border-b-0"
            >
              <td class="px-3 py-2 font-mono text-code font-semibold text-fg-primary">
                v{{ rev.version }}
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-secondary">
                {{ rev.preset_id }}
              </td>
              <td class="px-3 py-2 text-fg-secondary">
                {{ rev.actor }}
              </td>
              <td class="px-3 py-2 text-fg-primary">
                {{ rev.note || '-' }}
              </td>
              <td class="px-3 py-2 font-mono text-code text-fg-muted">
                {{ rev.created_at }}
              </td>
              <td class="px-3 py-2 text-right">
                <ActionButton
                  variant="ghost"
                  :disabled="Boolean(saving) || (semantics?.source === 'db' && semantics?.version === rev.version)"
                  @click="emit('rollbackSemantics', { version: rev.version })"
                >
                  <RotateCcw class="h-3 w-3" />
                  <span>롤백</span>
                </ActionButton>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </section>
</template>
