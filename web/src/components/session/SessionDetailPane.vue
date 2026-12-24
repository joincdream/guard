<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  ArrowLeft,
  ExternalLink,
  Lock,
  Pause,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  Terminal,
  Unlock,
  X,
} from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  SessionDetailPaneEmits,
  SessionDetailPaneProps,
} from '../../contract/components';
import { formatElapsed, isSessionWorking } from '../../utils/format';
import ActionButton from '../ui/ActionButton.vue';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import SessionEventAccordion from './SessionEventAccordion.vue';

const props = defineProps<SessionDetailPaneProps>();

const emit = defineEmits<SessionDetailPaneEmits>();

const OUTPUT_PREVIEW_LINES = 8;
const MAX_PROMPT_LENGTH = 2000;

const eventFilter = ref<'ALL' | 'DENY'>('ALL');
const nowMs = ref(Date.now());
const selectedMode = ref<string>('');
const newScopePath = ref<string>('');
const pauseReason = ref<string>('');
const resumeNotify = ref<boolean>(true);
const localScopeError = ref<string | null>(null);
const outputExpanded = ref<boolean>(false);
const quickPrompt = ref<string>('');
let elapsedTimer: ReturnType<typeof setInterval> | undefined;

onMounted(() => {
  elapsedTimer = setInterval(() => {
    nowMs.value = Date.now();
  }, 1000);
});

onBeforeUnmount(() => {
  if (elapsedTimer !== undefined) {
    clearInterval(elapsedTimer);
    elapsedTimer = undefined;
  }
});

watch(
  () => props.session?.id,
  () => {
    selectedMode.value = props.session?.mode.trim().toUpperCase() ?? '';
    pauseReason.value = '';
    newScopePath.value = '';
    localScopeError.value = null;
    outputExpanded.value = false;
    quickPrompt.value = '';
  },
  { immediate: true },
);

watch(
  () => props.sendingPrompt,
  (next, prev) => {
    if (prev && !next) {
      quickPrompt.value = '';
    }
  },
);

watch(
  () => props.session?.mode,
  (nextMode) => {
    if (nextMode) {
      selectedMode.value = nextMode.trim().toUpperCase();
    }
  },
);

const isPaused = computed(() =>
  Boolean(props.session && (props.session.paused || props.session.state === 'PAUSED')),
);

const isWorking = computed(() =>
  props.session && !isPaused.value ? isSessionWorking(props.session) : false,
);

const modeOptions = computed<string[]>(() => {
  const seen = new Set<string>();
  const out: string[] = [];
  const add = (m: string): void => {
    const norm = m.trim().toUpperCase();
    if (norm && !seen.has(norm)) {
      seen.add(norm);
      out.push(norm);
    }
  };
  for (const m of props.availableModes ?? DEFAULT_LABEL_MODES) {
    add(m);
  }
  add('ALL');
  if (props.session?.mode) {
    add(props.session.mode);
  }
  return out;
});

const workingElapsed = computed(() => {
  if (!props.session) {
    return '';
  }
  return formatElapsed(props.session.last_activity_at ?? props.session.updated_at, nowMs.value);
});

const lastActivityTimestamp = computed(() => {
  if (!props.session) {
    return '';
  }
  return props.session.last_activity_at ?? props.session.updated_at;
});

const filteredEvents = computed(() => {
  if (!props.session) {
    return [];
  }
  const reversed = [...props.session.events].reverse();
  if (eventFilter.value === 'DENY') {
    return reversed.filter((ev) => ev.decision.toLowerCase() === 'deny');
  }
  return reversed;
});

function handleReset(): void {
  if (!props.session || props.resetting) {
    return;
  }
  emit('resetViolations', props.session.id);
}

function handleApplyMode(): void {
  if (!props.session || props.mutating) {
    return;
  }
  const next = selectedMode.value.trim();
  if (!next || next.toUpperCase() === props.session.mode.trim().toUpperCase()) {
    return;
  }
  emit('updateMode', props.session.id, next);
}

function handleAddScopePath(): void {
  if (!props.session || props.mutating) {
    return;
  }
  const trimmed = newScopePath.value.trim();
  if (!trimmed) {
    return;
  }
  const norm = trimmed.replaceAll('\\', '/');
  if (norm.startsWith('/') || norm.split('/').includes('..')) {
    localScopeError.value = '워크스페이스 상대 경로만 입력할 수 있으며 ".."는 사용할 수 없습니다.';
    return;
  }
  localScopeError.value = null;
  const current = props.session.allowed_write_paths ?? [];
  if (current.includes(trimmed)) {
    newScopePath.value = '';
    return;
  }
  emit('updateScope', props.session.id, [...current, trimmed]);
  newScopePath.value = '';
}

function handleRemoveScopePath(pathToRemove: string): void {
  if (!props.session || props.mutating) {
    return;
  }
  localScopeError.value = null;
  const next = (props.session.allowed_write_paths ?? []).filter((p) => p !== pathToRemove);
  emit('updateScope', props.session.id, next);
}

function handleClearScope(): void {
  if (!props.session || props.mutating) {
    return;
  }
  localScopeError.value = null;
  emit('updateScope', props.session.id, []);
}

function handlePause(): void {
  if (!props.session || props.mutating) {
    return;
  }
  const reason = pauseReason.value.trim();
  emit('pauseSession', props.session.id, reason || undefined);
}

function handleResume(): void {
  if (!props.session || props.mutating) {
    return;
  }
  emit('resumeSession', props.session.id, resumeNotify.value);
}

const allOutputLines = computed<string[]>(() => props.sessionOutput?.lines ?? []);

const visibleOutputLines = computed<string[]>(() => {
  if (outputExpanded.value || allOutputLines.value.length <= OUTPUT_PREVIEW_LINES) {
    return allOutputLines.value;
  }
  return allOutputLines.value.slice(-OUTPUT_PREVIEW_LINES);
});

const outputUnavailableNotice = computed<string>(() => {
  const reason = props.sessionOutput?.reason;
  if (reason === 'unsupported_launcher') {
    return '구버전 런처 세션 · 재시작 시 실시간 PTY 출력 활성화';
  }
  if (reason === 'socket_unavailable' || reason === 'no_active_session') {
    return 'PTY 제어 소켓 미연결';
  }
  return '실시간 PTY 출력을 아직 불러오지 못했습니다';
});

const canSendPrompt = computed<boolean>(
  () => Boolean(props.session) && props.sessionOutput?.can_prompt !== false,
);

function handleSendQuickPrompt(): void {
  if (!props.session || props.sendingPrompt) {
    return;
  }
  const text = quickPrompt.value.trim();
  if (!text) {
    return;
  }
  emit('sendPrompt', props.session.id, text);
}
</script>

<template>
  <div class="flex flex-col">
    <div class="flex items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-2.5">
      <button
        type="button"
        class="flex items-center gap-1.5 rounded-control px-2.5 py-1 text-body font-medium text-fg-secondary transition-colors hover:bg-surface-hover hover:text-fg-primary"
        @click="emit('back')"
      >
        <ArrowLeft class="h-4 w-4" />
        <span>{{ backLabel ?? '전체 세션' }}</span>
      </button>
    </div>

    <div
      v-if="error"
      class="mx-5 mt-4 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="!session && loading"
      class="p-6 text-body text-fg-secondary"
    >
      세션 상세를 불러오는 중...
    </div>

    <EmptyState
      v-else-if="!session && !error"
      title="세션을 찾을 수 없습니다"
      description="조회 중인 세션이 종료되었거나 존재하지 않습니다. 전체 세션 목록으로 돌아가 다른 세션을 확인하세요."
    />

    <div
      v-else-if="session"
      class="flex flex-col gap-5 p-5"
    >
      <header class="flex flex-wrap items-start justify-between gap-3 border-b border-border-subtle pb-4">
        <div class="flex flex-col gap-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="font-mono text-page-title font-semibold text-fg-primary">
              {{ session.mode.toUpperCase() }} · {{ session.id }}
            </h2>
            <StatusBadge
              v-if="isPaused"
              label="PAUSED"
              tone="wait"
            />
            <StatusBadge
              v-if="session.violation_count > 0"
              :label="`DENY ${session.violation_count}`"
              tone="blocked"
            />
            <StatusBadge
              v-if="!isPaused"
              :label="isWorking ? 'WORKING' : 'IDLE'"
            />
          </div>
          <div class="flex flex-wrap items-center gap-2 font-mono text-code">
            <span
              class="h-2 w-2 shrink-0 rounded-badge"
              :class="
                isPaused
                  ? 'bg-status-wait'
                  : session.violation_count > 0
                    ? 'bg-status-blocked'
                    : isWorking
                      ? 'bg-status-active animate-pulse'
                      : 'bg-status-idle'
              "
            />
            <template v-if="isPaused">
              <span class="font-medium text-status-wait">PAUSED</span>
              <span
                v-if="session.pause_reason"
                class="text-fg-secondary"
              >
                · {{ session.pause_reason }}
              </span>
            </template>
            <template v-else-if="isWorking">
              <span class="font-medium text-status-active">WORKING</span>
              <span
                v-if="session.current_tool"
                class="text-fg-primary"
              >
                {{ session.current_tool }}
              </span>
              <span
                v-if="workingElapsed"
                class="text-fg-secondary"
              >
                · {{ workingElapsed }}
              </span>
            </template>
            <template v-else>
              <span class="text-status-idle">IDLE</span>
              <span
                v-if="lastActivityTimestamp"
                class="text-fg-muted"
              >
                · last activity {{ lastActivityTimestamp }}
              </span>
            </template>
          </div>
          <div class="flex flex-wrap items-center gap-3 font-mono text-code text-fg-secondary">
            <span>PID: {{ session.pid }}</span>
            <span>DENY: {{ session.violation_count }}</span>
            <button
              v-if="session.active_handoff_id && session.active_root_id"
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 text-status-info hover:underline"
              @click="emit('openThread', session.active_root_id)"
            >
              <span>Active: {{ session.active_handoff_id }}</span>
              <ExternalLink class="h-3 w-3" />
            </button>
            <span v-else-if="session.active_handoff_id">
              Active: {{ session.active_handoff_id }}
            </span>
          </div>
          <p class="font-mono text-code text-fg-muted">
            {{ session.workspace }}
          </p>
        </div>

        <ActionButton
          variant="danger"
          :loading="resetting"
          :disabled="session.violation_count === 0"
          @click="handleReset"
        >
          <RotateCcw class="h-4 w-4" />
          <span>DENY 초기화</span>
        </ActionButton>
      </header>

      <section class="flex flex-col gap-4 rounded-panel border border-border-subtle bg-surface p-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-section-title font-semibold text-fg-primary">
            실시간 세션 제어
          </h3>
          <span class="text-meta text-fg-muted">
            서버·세션 재시작 없이 다음 PreToolUse 훅부터 즉시 반영됩니다.
          </span>
        </div>

        <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3">
            <span class="text-meta font-semibold text-fg-secondary">긴급 일시정지 (Pause / Resume)</span>
            <div
              v-if="!isPaused"
              class="flex flex-wrap items-center gap-2"
            >
              <input
                v-model="pauseReason"
                type="text"
                maxlength="300"
                placeholder="일시정지 사유 (선택)"
                class="min-w-0 flex-1 rounded-control border border-border-strong bg-surface px-2.5 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              >
              <ActionButton
                variant="danger"
                :loading="Boolean(mutating)"
                @click="handlePause"
              >
                <Pause class="h-3.5 w-3.5" />
                <span>일시정지</span>
              </ActionButton>
            </div>
            <div
              v-else
              class="flex flex-col gap-2"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <label class="flex cursor-pointer items-center gap-2 text-meta text-fg-secondary">
                  <input
                    v-model="resumeNotify"
                    type="checkbox"
                    class="rounded-control border border-border-strong"
                  >
                  <span>재개 안내 프롬프트 PTY 전송</span>
                </label>
                <ActionButton
                  variant="approve"
                  :loading="Boolean(mutating)"
                  @click="handleResume"
                >
                  <Play class="h-3.5 w-3.5" />
                  <span>재개 (Resume)</span>
                </ActionButton>
              </div>
            </div>
          </div>

          <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3">
            <span class="text-meta font-semibold text-fg-secondary">가드레일 모드 전환</span>
            <div class="flex flex-wrap items-center gap-2">
              <select
                v-model="selectedMode"
                aria-label="세션 모드 선택"
                class="min-w-0 flex-1 rounded-control border border-border-strong bg-surface px-2.5 py-1.5 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              >
                <option
                  v-for="mode in modeOptions"
                  :key="mode"
                  :value="mode"
                >
                  {{ mode }}
                </option>
              </select>
              <ActionButton
                variant="primary"
                :loading="Boolean(mutating)"
                :disabled="!selectedMode || selectedMode.toUpperCase() === session.mode.trim().toUpperCase()"
                @click="handleApplyMode"
              >
                <span>모드 적용</span>
              </ActionButton>
            </div>
          </div>
        </div>

        <div class="flex flex-col gap-2 rounded-control border border-border-subtle bg-canvas p-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <span class="inline-flex items-center gap-1 text-meta font-semibold text-fg-secondary">
                <Lock class="h-3.5 w-3.5 text-status-wait" />
                <span>Scope Lock (허용 쓰기 경로)</span>
              </span>
              <StatusBadge
                v-if="session.manual_scope_lock"
                label="수동 잠금"
                tone="wait"
              />
              <span class="text-meta text-fg-muted">
                파일 쓰기/편집 도구 기준 적용
              </span>
            </div>
            <ActionButton
              v-if="session.allowed_write_paths && session.allowed_write_paths.length > 0"
              variant="ghost"
              :disabled="Boolean(mutating)"
              @click="handleClearScope"
            >
              <Unlock class="h-3.5 w-3.5" />
              <span>전체 해제</span>
            </ActionButton>
          </div>

          <div
            v-if="localScopeError"
            class="rounded-control border border-status-blocked-border bg-status-blocked-bg px-2.5 py-1.5 text-meta text-status-blocked"
          >
            {{ localScopeError }}
          </div>

          <div
            v-if="session.allowed_write_paths && session.allowed_write_paths.length > 0"
            class="flex flex-wrap items-center gap-1.5"
          >
            <span
              v-for="path in session.allowed_write_paths"
              :key="path"
              class="inline-flex items-center gap-1 rounded-control border border-status-info-border bg-status-info-bg px-2 py-0.5 font-mono text-code text-status-info"
            >
              <span>{{ path }}</span>
              <button
                type="button"
                class="rounded-control p-0.5 text-status-info transition-colors hover:bg-surface-hover hover:text-status-blocked disabled:opacity-50"
                :disabled="Boolean(mutating)"
                :aria-label="`${path} 경로 제거`"
                @click="handleRemoveScopePath(path)"
              >
                <X class="h-3 w-3" />
              </button>
            </span>
          </div>
          <p
            v-else
            class="text-meta text-fg-muted"
          >
            설정된 Scope Lock 경로가 없습니다.
          </p>

          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model="newScopePath"
              type="text"
              placeholder="상대 경로 또는 glob 패턴 추가 (예: internal/core/**)"
              class="min-w-0 flex-1 rounded-control border border-border-strong bg-surface px-2.5 py-1.5 font-mono text-code text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
              @keyup.enter="handleAddScopePath"
            >
            <ActionButton
              variant="ghost"
              :disabled="Boolean(mutating) || newScopePath.trim() === ''"
              @click="handleAddScopePath"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>추가</span>
            </ActionButton>
          </div>
        </div>
      </section>

      <!-- Live PTY Terminal Output Preview & Quick Prompt Bar (AG-22) -->
      <section
        aria-label="최근 PTY 터미널 출력 미리보기"
        class="flex flex-col gap-3 rounded-panel border border-border-subtle bg-surface p-4"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-1.5">
            <Terminal class="h-4 w-4 text-fg-muted" />
            <h3 class="text-section-title font-semibold text-fg-primary">
              최근 터미널 출력 (PTY 링버퍼)
            </h3>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span
              v-if="sessionOutput?.updated_at"
              class="font-mono text-code text-fg-muted"
            >
              {{ sessionOutput.updated_at }}
            </span>
            <button
              v-if="sessionOutput?.available && allOutputLines.length > OUTPUT_PREVIEW_LINES"
              type="button"
              class="cursor-pointer rounded-control border border-border-subtle bg-canvas px-2 py-1 text-code font-medium text-status-info hover:border-border-strong focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="outputExpanded = !outputExpanded"
            >
              {{ outputExpanded ? '접기' : `전체 펼치기 (${allOutputLines.length}줄)` }}
            </button>
            <button
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-info-border bg-status-info-bg px-2.5 py-1 text-code font-medium text-status-info transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
              @click="emit('openTerminal', session.id)"
            >
              <Terminal class="h-3.5 w-3.5" />
              <span>라이브 터미널 열기</span>
            </button>
            <button
              type="button"
              class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-focus-ring"
              :disabled="Boolean(sessionOutputLoading)"
              @click="emit('refreshOutput', session.id)"
            >
              <RefreshCw
                class="h-3.5 w-3.5"
                :class="sessionOutputLoading ? 'animate-spin' : ''"
              />
              <span>새로고침</span>
            </button>
          </div>
        </div>

        <div class="rounded-control border border-border-subtle bg-code-bg p-3 font-mono text-code">
          <template v-if="sessionOutput?.available">
            <p
              v-if="allOutputLines.length === 0"
              class="font-sans text-meta text-fg-muted"
            >
              아직 캡처된 터미널 출력이 없습니다.
            </p>
            <pre
              v-else
              class="overflow-x-auto whitespace-pre-wrap break-words text-fg-primary"
            >{{ visibleOutputLines.join('\n') }}</pre>
          </template>
          <p
            v-else-if="sessionOutputLoading && !sessionOutput"
            class="font-sans text-meta text-fg-muted"
          >
            터미널 출력을 불러오는 중...
          </p>
          <p
            v-else
            class="font-sans text-meta text-fg-muted"
          >
            {{ outputUnavailableNotice }}
          </p>
        </div>

        <div
          v-if="canSendPrompt"
          class="flex flex-wrap items-center gap-2"
        >
          <input
            v-model="quickPrompt"
            type="text"
            :maxlength="MAX_PROMPT_LENGTH"
            :disabled="Boolean(sendingPrompt)"
            placeholder="에이전트에게 빠른 프롬프트 전송... (Enter)"
            class="min-w-0 flex-1 rounded-control border border-border-strong bg-canvas px-3 py-1.5 text-body text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring disabled:opacity-60"
            @keydown.enter.prevent="handleSendQuickPrompt"
          >
          <ActionButton
            variant="primary"
            :loading="Boolean(sendingPrompt)"
            :disabled="quickPrompt.trim() === ''"
            @click="handleSendQuickPrompt"
          >
            <Send class="h-3.5 w-3.5" />
            <span>전송</span>
          </ActionButton>
        </div>
      </section>

      <section class="flex flex-col gap-3">
        <div class="flex items-center justify-between">
          <h3 class="text-section-title font-semibold text-fg-primary">
            실시간 도구 호출 로그 ({{ filteredEvents.length }})
          </h3>
          <div class="flex items-center gap-1 rounded-control border border-border-subtle bg-surface p-0.5">
            <button
              type="button"
              class="rounded-control px-2.5 py-1 text-meta font-medium transition-colors"
              :class="
                eventFilter === 'ALL'
                  ? 'bg-surface-active text-fg-primary'
                  : 'text-fg-secondary hover:text-fg-primary'
              "
              @click="eventFilter = 'ALL'"
            >
              ALL
            </button>
            <button
              type="button"
              class="rounded-control px-2.5 py-1 text-meta font-medium transition-colors"
              :class="
                eventFilter === 'DENY'
                  ? 'bg-status-blocked-bg text-status-blocked'
                  : 'text-fg-secondary hover:text-fg-primary'
              "
              @click="eventFilter = 'DENY'"
            >
              DENY
            </button>
          </div>
        </div>

        <div
          v-if="filteredEvents.length === 0"
          class="rounded-panel border border-border-subtle bg-surface p-4 text-meta text-fg-muted"
        >
          표시할 이벤트가 없습니다.
        </div>

        <SessionEventAccordion
          v-else
          :key="session.id"
          :events="filteredEvents"
          :session-mode="session.mode"
          @open-policy-rule="(mode, ruleName) => emit('openPolicyRule', mode, ruleName)"
        />
      </section>
    </div>
  </div>
</template>
