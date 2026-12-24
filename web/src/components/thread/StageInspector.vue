<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  Clock,
  Compass,
  ExternalLink,
  FileCode2,
  Inbox,
  Lock,
  Pause,
  RefreshCw,
  Send,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Terminal,
} from 'lucide-vue-next';
import type {
  StageInspectorEmits,
  StageInspectorProps,
} from '../../contract/components';
import type {
  GuardrailCheckStatus,
  StageArtifact,
  StageGuardrailCheck,
} from '../../contract/schema';
import { formatElapsed, isSessionWorking } from '../../utils/format';
import { classifyReferences } from '../../utils/references';
import ReferenceChipList from './ReferenceChipList.vue';
import StageArtifactCard from './StageArtifactCard.vue';

const OUTPUT_PREVIEW_LINES = 6;
const MAX_PROMPT_LENGTH = 2000;

const props = defineProps<StageInspectorProps>();
const emit = defineEmits<StageInspectorEmits>();

const nowMs = ref<number>(Date.now());
const outputExpanded = ref<boolean>(false);
const quickPrompt = ref<string>('');
const guardrailsSectionRef = ref<HTMLElement | null>(null);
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

// --- Guardrails & Exception Promotion ---
const deterministicChecks = computed<StageGuardrailCheck[]>(() =>
  (props.stage.guardrails ?? []).filter((g) => g.kind === 'deterministic'),
);

const semanticChecks = computed<StageGuardrailCheck[]>(() =>
  (props.stage.guardrails ?? []).filter((g) => g.kind === 'semantic'),
);

const violatedGuardrailsCount = computed<number>(
  () => (props.stage.guardrails ?? []).filter((g) => g.status === 'violated').length,
);

const alertCount = computed<number>(() => {
  let count = violatedGuardrailsCount.value;
  if (count === 0 && props.stage.gate_invalidated) {
    count += 1;
  }
  return count;
});

const hasGuardrailAlert = computed<boolean>(
  () => violatedGuardrailsCount.value > 0 || Boolean(props.stage.gate_invalidated),
);

const guardrailsOpen = ref<boolean>(violatedGuardrailsCount.value > 0);

watch(
  [() => props.stage.step_id ?? props.stage.mode, violatedGuardrailsCount],
  ([, violated]) => {
    guardrailsOpen.value = violated > 0;
  },
);

watch(
  [() => props.boundSession?.id ?? null, () => props.stage.step_id ?? props.stage.mode],
  () => {
    quickPrompt.value = '';
    outputExpanded.value = false;
  },
);

watch(
  () => props.sendingPrompt,
  (next, prev) => {
    if (prev && !next && !props.promptError) {
      quickPrompt.value = '';
    }
  },
);

function jumpToGuardrails(): void {
  guardrailsOpen.value = true;
  void nextTick(() => {
    guardrailsSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
}

// --- Live Session Output & Quick Prompt ---
const showLiveSessionBar = computed<boolean>(
  () =>
    Boolean(props.stage.is_current) &&
    props.threadStatus !== 'closed' &&
    Boolean(props.boundSession),
);

const boundIsPaused = computed<boolean>(() =>
  Boolean(
    props.boundSession &&
      (props.boundSession.paused || props.boundSession.state === 'PAUSED'),
  ),
);

const boundIsWorking = computed<boolean>(() =>
  props.boundSession && !boundIsPaused.value
    ? isSessionWorking(props.boundSession)
    : false,
);

const boundElapsed = computed<string>(() => {
  if (!props.boundSession) {
    return '';
  }
  return formatElapsed(
    props.boundSession.last_activity_at ?? props.boundSession.updated_at,
    nowMs.value,
  );
});

const allOutputLines = computed<string[]>(() => props.sessionOutput?.lines ?? []);

const visibleOutputLines = computed<string[]>(() => {
  if (outputExpanded.value || allOutputLines.value.length <= OUTPUT_PREVIEW_LINES) {
    return allOutputLines.value;
  }
  return allOutputLines.value.slice(-OUTPUT_PREVIEW_LINES);
});

const fallbackRecentEvents = computed(() => {
  if (!props.boundSession?.events || props.boundSession.events.length === 0) {
    return [];
  }
  return [...props.boundSession.events].reverse().slice(0, 3);
});

const progressRecentEvents = computed(() => {
  if (!props.boundSession?.events || props.boundSession.events.length === 0) {
    return [];
  }
  return [...props.boundSession.events].reverse().slice(0, 5);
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
  () =>
    showLiveSessionBar.value &&
    props.sessionOutput?.can_prompt !== false,
);

function handleSendQuickPrompt(): void {
  if (!props.boundSession || props.sendingPrompt) {
    return;
  }
  const text = quickPrompt.value.trim();
  if (!text) {
    return;
  }
  emit('sendPrompt', props.boundSession.id, text);
}

// --- Left/Right Dual Artifact Resolution (6 Stage States) ---
const incomingArtifact = computed<StageArtifact | null>(
  () =>
    props.stage.incoming_artifact ??
    (props.stage.artifact?.direction === 'incoming' ? props.stage.artifact : null),
);

const outgoingArtifact = computed<StageArtifact | null>(
  () =>
    props.stage.outgoing_artifact ??
    (props.stage.artifact && props.stage.artifact.direction !== 'incoming'
      ? props.stage.artifact
      : null),
);

const prevIncomingArtifact = computed<StageArtifact | null>(
  () =>
    props.prevStage?.incoming_artifact ??
    (props.prevStage?.artifact?.direction === 'incoming'
      ? props.prevStage.artifact
      : null),
);

const isHumanStage = computed<boolean>(
  () => props.stage.mode.trim().toLowerCase() === 'human',
);

const isFirstStep = computed<boolean>(
  () => props.stage.step_index === 1 && !incomingArtifact.value,
);

const isPendingReceivingStep = computed<boolean>(
  () =>
    !isHumanStage.value &&
    incomingArtifact.value !== null &&
    incomingArtifact.value.status === 'pending_approval' &&
    outgoingArtifact.value === null,
);

const isRunningStep = computed<boolean>(
  () =>
    !isHumanStage.value &&
    incomingArtifact.value !== null &&
    incomingArtifact.value.status !== 'pending_approval' &&
    outgoingArtifact.value === null,
);

type LeftPanelKind = 'origin' | 'artifact' | 'empty';
type RightPanelKind = 'artifact' | 'pre_approval' | 'in_progress' | 'empty';

const leftPanel = computed<{
  kind: LeftPanelKind;
  title: string;
  artifact: StageArtifact | null;
}>(() => {
  // State 5: HUMAN stage
  if (isHumanStage.value) {
    if (prevIncomingArtifact.value) {
      return {
        kind: 'artifact',
        title: `이전 단계 요청 (${prevIncomingArtifact.value.from_mode.toUpperCase()} → ${prevIncomingArtifact.value.to_mode.toUpperCase()})`,
        artifact: prevIncomingArtifact.value,
      };
    }
    return {
      kind: 'origin',
      title: '작업 기점 & 레퍼런스 (Origin Context)',
      artifact: null,
    };
  }

  // State 1: First step (#1 without incoming)
  if (isFirstStep.value) {
    return {
      kind: 'origin',
      title: '작업 기점 & 레퍼런스 (Origin Context)',
      artifact: null,
    };
  }

  // State 3: Pending approval receiving step
  if (isPendingReceivingStep.value) {
    if (prevIncomingArtifact.value) {
      const prevIdx = props.prevStage?.step_index;
      return {
        kind: 'artifact',
        title: prevIdx
          ? `이전 단계 요청 (#${prevIdx}이 받은 지시)`
          : '이전 단계 요청',
        artifact: prevIncomingArtifact.value,
      };
    }
    return {
      kind: 'artifact',
      title: `수신 예정 작업 (${incomingArtifact.value!.from_mode.toUpperCase()} → ${props.stage.mode.toUpperCase()})`,
      artifact: incomingArtifact.value,
    };
  }

  // State 2 & State 4: Completed intermediate or running step
  if (incomingArtifact.value) {
    return {
      kind: 'artifact',
      title: `받은 작업 (${incomingArtifact.value.from_mode.toUpperCase()} → ${props.stage.mode.toUpperCase()})`,
      artifact: incomingArtifact.value,
    };
  }

  return {
    kind: 'empty',
    title: '받은 작업 (Input)',
    artifact: null,
  };
});

const rightPanel = computed<{
  kind: RightPanelKind;
  title: string;
  artifact: StageArtifact | null;
}>(() => {
  // State 5: HUMAN stage
  if (isHumanStage.value) {
    const report = incomingArtifact.value ?? outgoingArtifact.value;
    if (report) {
      return {
        kind: 'artifact',
        title: report.details?.escalation
          ? '에스컬레이션 판단 요청 내용'
          : '최종 완료 보고 내용',
        artifact: report,
      };
    }
    return {
      kind: 'empty',
      title: '최종 보고 / 에스컬레이션',
      artifact: null,
    };
  }

  // State 3: Pending approval receiving step
  if (isPendingReceivingStep.value) {
    if (prevIncomingArtifact.value) {
      return {
        kind: 'artifact',
        title: `승인 대기 제출 결과 (${incomingArtifact.value!.from_mode.toUpperCase()} → ${props.stage.mode.toUpperCase()})`,
        artifact: incomingArtifact.value,
      };
    }
    return {
      kind: 'pre_approval',
      title: '승인 전 실행 컨텍스트',
      artifact: incomingArtifact.value,
    };
  }

  // State 1 & State 2: Has outgoing artifact
  if (outgoingArtifact.value) {
    return {
      kind: 'artifact',
      title: `넘긴 작업 (${props.stage.mode.toUpperCase()} → ${outgoingArtifact.value.to_mode.toUpperCase()})`,
      artifact: outgoingArtifact.value,
    };
  }

  // State 4: Running step (incoming without outgoing)
  if (isRunningStep.value) {
    return {
      kind: 'in_progress',
      title: '진행 중 작업 현황',
      artifact: null,
    };
  }

  return {
    kind: 'empty',
    title: '넘긴 작업 (Output)',
    artifact: null,
  };
});

// Origin Context helpers (extracted from outgoing or incoming artifact)
const originSourceArtifact = computed<StageArtifact | null>(
  () => outgoingArtifact.value ?? incomingArtifact.value ?? null,
);

const originExternalRefs = computed<string[]>(() => {
  const classified = classifyReferences(originSourceArtifact.value?.references);
  return classified
    .filter((item) => item.kind === 'url' || item.kind === 'ticket')
    .map((item) => item.raw);
});

const originDocRefs = computed<string[]>(() => {
  const classified = classifyReferences(originSourceArtifact.value?.references);
  return classified
    .filter((item) => item.kind === 'file')
    .map((item) => item.raw);
});

const gitDiffFiles = computed<string[]>(() => props.gitDiff?.files ?? []);

// --- Guardrail Styling Helpers ---
function statusLabel(status: GuardrailCheckStatus): string {
  switch (status) {
    case 'applied':
      return '적용됨';
    case 'violated':
      return '위반/무효화';
    case 'pending':
      return '대기';
    case 'unobserved':
    default:
      return '미관측';
  }
}

function checkCardClass(status: GuardrailCheckStatus): string {
  switch (status) {
    case 'applied':
      return 'border-border-subtle bg-canvas';
    case 'violated':
      return 'border-status-blocked-border bg-status-blocked-bg';
    case 'pending':
      return 'border-status-wait-border bg-status-wait-bg';
    case 'unobserved':
    default:
      return 'border-dashed border-border-strong bg-surface-subtle';
  }
}

function statusPillClass(status: GuardrailCheckStatus): string {
  switch (status) {
    case 'applied':
      return 'border-status-active-border bg-status-active-bg text-status-active';
    case 'violated':
      return 'border-status-blocked-border bg-surface text-status-blocked';
    case 'pending':
      return 'border-status-wait-border bg-surface text-status-wait';
    case 'unobserved':
    default:
      return 'border-border-strong bg-surface text-fg-muted';
  }
}
</script>

<template>
  <section
    aria-label="단계별 Input/Output 및 가드레일 인스펙터"
    class="overflow-hidden rounded-panel border border-border-subtle bg-surface"
  >
    <!-- Top Header -->
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle bg-surface-subtle px-4 py-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <span class="font-mono text-section-title font-semibold uppercase text-fg-primary">
          <template v-if="stage.step_index">#{{ stage.step_index }} </template>{{ stage.mode }} 단계 인스펙터
        </span>
        <span
          v-if="stage.step_index"
          class="rounded-tag border px-1.5 py-0.5 font-mono text-code font-medium"
          :class="
            stage.is_current
              ? 'border-status-info-border bg-status-info-bg text-status-info'
              : 'border-border-subtle bg-canvas text-fg-muted'
          "
        >
          {{ stage.is_current ? '현재 단계' : '과거 단계' }}
        </span>
        <span
          v-if="stage.reason"
          class="text-meta text-fg-secondary"
        >
          · {{ stage.reason }}
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          v-if="hasGuardrailAlert"
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-status-blocked-border bg-status-blocked-bg px-2 py-0.5 font-mono text-code font-semibold text-status-blocked transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
          @click="jumpToGuardrails"
        >
          <ShieldAlert class="h-3.5 w-3.5" />
          <span>가드레일 경고 {{ alertCount }}건</span>
        </button>
        <span
          v-if="threadStatus === 'closed'"
          class="rounded-tag border border-border-subtle bg-canvas px-2 py-0.5 text-code text-fg-muted"
        >
          현재 워크스페이스 정책 기준 · 실시간 세션 종료
        </span>
        <button
          v-if="stage.session_id"
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-status-info hover:border-border-strong focus-visible:outline-2 focus-visible:outline-focus-ring"
          @click="emit('openSession', stage.session_id)"
        >
          <span>세션 {{ stage.session_id.slice(0, 8) }}</span>
          <ExternalLink class="h-3 w-3" />
        </button>
      </div>
    </div>

    <!-- Live Session Output & Quick Prompt Bar -->
    <div
      v-if="showLiveSessionBar && boundSession"
      aria-label="라이브 세션 출력 미리보기"
      class="flex flex-col gap-2.5 border-b border-border-subtle bg-canvas px-4 py-3"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2 font-mono text-code">
          <span
            class="h-2 w-2 shrink-0 rounded-badge"
            :class="
              boundIsPaused
                ? 'bg-status-wait'
                : boundIsWorking
                  ? 'bg-status-active animate-pulse'
                  : 'bg-status-idle'
            "
          />
          <span
            class="font-semibold"
            :class="
              boundIsPaused
                ? 'text-status-wait'
                : boundIsWorking
                  ? 'text-status-active'
                  : 'text-status-idle'
            "
          >
            {{ boundIsPaused ? 'PAUSED' : boundIsWorking ? 'WORKING' : 'IDLE' }}
          </span>
          <span class="text-fg-secondary">· session {{ boundSession.id.slice(0, 8) }}</span>
          <span
            v-if="boundIsWorking && boundSession.current_tool"
            class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 text-fg-primary"
          >
            {{ boundSession.current_tool }}
          </span>
          <span
            v-if="boundElapsed"
            class="text-fg-muted"
          >
            · {{ boundElapsed }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-info-border bg-status-info-bg px-2 py-1 text-code font-medium text-status-info transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="emit('openTerminal', boundSession.id)"
          >
            <Terminal class="h-3 w-3" />
            <span>터미널 열기</span>
          </button>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-1 text-code font-medium text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-focus-ring"
            :disabled="Boolean(sessionOutputLoading)"
            @click="emit('refreshOutput', boundSession.id)"
          >
            <RefreshCw
              class="h-3 w-3"
              :class="sessionOutputLoading ? 'animate-spin' : ''"
            />
            <span>새로고침</span>
          </button>
          <button
            v-if="!boundIsPaused"
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-status-wait-border bg-status-wait-bg px-2 py-1 text-code font-medium text-status-wait transition-opacity hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="emit('pauseSession', boundSession.id)"
          >
            <Pause class="h-3 w-3" />
            <span>일시정지</span>
          </button>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border border-border-subtle bg-surface px-2 py-1 text-code font-medium text-status-info transition-colors hover:border-border-strong focus-visible:outline-2 focus-visible:outline-focus-ring"
            @click="emit('openSession', boundSession.id)"
          >
            <span>세션</span>
            <ExternalLink class="h-3 w-3" />
          </button>
        </div>
      </div>

      <!-- PTY Snapshot Box -->
      <div class="flex flex-col gap-1.5 rounded-control border border-border-subtle bg-code-bg p-3 font-mono text-code">
        <div class="flex items-center justify-between gap-2 text-fg-muted">
          <span class="inline-flex items-center gap-1.5 font-sans text-code font-medium text-fg-secondary">
            <Terminal class="h-3.5 w-3.5 text-fg-muted" />
            <span>마지막 터미널 출력 (PTY 링버퍼 스냅샷)</span>
          </span>
          <div class="flex items-center gap-2">
            <span v-if="sessionOutput?.updated_at">
              {{ sessionOutput.updated_at }}
            </span>
            <button
              v-if="sessionOutput?.available && allOutputLines.length > OUTPUT_PREVIEW_LINES"
              type="button"
              class="cursor-pointer font-sans text-code font-medium text-status-info hover:underline"
              @click="outputExpanded = !outputExpanded"
            >
              {{ outputExpanded ? '접기' : `전체 펼치기 (${allOutputLines.length}줄)` }}
            </button>
          </div>
        </div>

        <template v-if="sessionOutput?.available">
          <p
            v-if="allOutputLines.length === 0"
            class="py-1 font-sans text-meta text-fg-muted"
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
          class="py-1 font-sans text-meta text-fg-muted"
        >
          터미널 출력을 불러오는 중...
        </p>

        <div
          v-else
          class="flex flex-col gap-2"
        >
          <p class="font-sans text-code text-fg-muted">
            {{ outputUnavailableNotice }}
          </p>
          <div
            v-if="fallbackRecentEvents.length > 0"
            class="flex flex-col gap-1 border-t border-border-subtle pt-2"
          >
            <span class="font-sans text-code font-medium text-fg-secondary">
              최근 도구 호출 (폴백 타임라인)
            </span>
            <div
              v-for="(ev, idx) in fallbackRecentEvents"
              :key="`${ev.timestamp}-${idx}`"
              class="flex flex-wrap items-center gap-2 text-code"
            >
              <span
                class="rounded-tag border px-1 py-0.5 uppercase"
                :class="
                  ev.decision.toLowerCase() === 'deny'
                    ? 'border-border-subtle bg-surface-subtle text-fg-muted'
                    : 'border-status-active-border bg-status-active-bg text-status-active'
                "
              >
                {{ ev.decision }}
              </span>
              <span class="font-semibold text-fg-primary">{{ ev.tool }}</span>
              <span class="truncate text-fg-secondary">{{ ev.target }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Quick Prompt Input Bar -->
      <div
        v-if="canSendPrompt"
        class="flex flex-col gap-1"
      >
        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="quickPrompt"
            type="text"
            :maxlength="MAX_PROMPT_LENGTH"
            :disabled="Boolean(sendingPrompt)"
            placeholder="에이전트에게 빠른 프롬프트 전송... (Enter)"
            class="min-w-0 flex-1 rounded-control border border-border-strong bg-surface px-3 py-1.5 text-meta text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring disabled:opacity-60"
            @keydown.enter.prevent="handleSendQuickPrompt"
          >
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-control bg-action-primary px-3 py-1.5 text-meta font-medium text-fg-inverse transition-colors hover:bg-action-primary-hover disabled:cursor-not-allowed disabled:opacity-50 focus-visible:outline-2 focus-visible:outline-focus-ring"
            :disabled="Boolean(sendingPrompt) || quickPrompt.trim() === ''"
            @click="handleSendQuickPrompt"
          >
            <Send class="h-3.5 w-3.5" />
            <span>{{ sendingPrompt ? '전송 중...' : '전송' }}</span>
          </button>
        </div>
        <p
          v-if="promptError"
          class="text-code text-status-blocked"
        >
          {{ promptError }}
        </p>
      </div>
    </div>

    <!-- Main 2-Column Input / Output Comparison Grid -->
    <div class="grid grid-cols-1 gap-4 p-4 lg:grid-cols-2">
      <!-- Left Column: Input / Origin Context -->
      <div class="flex flex-col gap-2.5">
        <div class="flex items-center gap-1.5 text-meta font-semibold text-fg-primary">
          <Compass
            v-if="leftPanel.kind === 'origin'"
            class="h-4 w-4 text-status-info"
          />
          <Inbox
            v-else
            class="h-4 w-4 text-status-info"
          />
          <span>{{ leftPanel.title }}</span>
        </div>

        <StageArtifactCard
          v-if="leftPanel.kind === 'artifact' && leftPanel.artifact"
          :artifact="leftPanel.artifact"
          @open-file="emit('openFile', $event)"
        />

        <!-- Origin Context Card (#1 first step or HUMAN without prev incoming) -->
        <div
          v-else-if="leftPanel.kind === 'origin'"
          class="flex flex-col gap-3 rounded-control border border-border-subtle bg-canvas p-3.5"
        >
          <div
            v-if="threadSubject"
            class="flex flex-col gap-1"
          >
            <span class="text-code font-semibold text-fg-secondary">스레드 주제</span>
            <p class="text-body font-medium text-fg-primary">
              {{ threadSubject }}
            </p>
          </div>

          <div
            v-if="originSourceArtifact?.details?.goal"
            class="flex flex-col gap-1"
          >
            <span class="text-code font-semibold text-fg-secondary">초기 목표</span>
            <p class="text-meta text-fg-primary">
              {{ originSourceArtifact.details.goal }}
            </p>
          </div>

          <div
            v-if="
              originSourceArtifact?.details?.acceptance_criteria &&
                originSourceArtifact.details.acceptance_criteria.length > 0
            "
            class="flex flex-col gap-1"
          >
            <span class="text-code font-semibold text-fg-secondary">수용 기준</span>
            <ul class="list-disc space-y-0.5 pl-4 text-meta text-fg-primary">
              <li
                v-for="item in originSourceArtifact.details.acceptance_criteria"
                :key="item"
              >
                {{ item }}
              </li>
            </ul>
          </div>

          <div
            v-if="
              originSourceArtifact?.details?.out_of_scope &&
                originSourceArtifact.details.out_of_scope.length > 0
            "
            class="flex flex-col gap-1"
          >
            <span class="text-code font-semibold text-fg-secondary">제외 범위</span>
            <ul class="list-disc space-y-0.5 pl-4 text-meta text-fg-muted">
              <li
                v-for="item in originSourceArtifact.details.out_of_scope"
                :key="item"
              >
                {{ item }}
              </li>
            </ul>
          </div>

          <div
            v-if="originExternalRefs.length > 0"
            class="flex flex-col gap-1.5"
          >
            <span class="text-code font-semibold text-fg-secondary">외부 티켓 · 링크</span>
            <ReferenceChipList
              :references="originExternalRefs"
              @open-file="emit('openFile', $event)"
            />
          </div>

          <div
            v-if="originDocRefs.length > 0"
            class="flex flex-col gap-1.5"
          >
            <span class="text-code font-semibold text-fg-secondary">작업계획서 · 참조 문서</span>
            <ReferenceChipList
              :references="originDocRefs"
              @open-file="emit('openFile', $event)"
            />
          </div>

          <p
            v-if="
              !threadSubject &&
                !originSourceArtifact?.details?.goal &&
                originExternalRefs.length === 0 &&
                originDocRefs.length === 0
            "
            class="text-meta text-fg-muted"
          >
            스레드 최초 시작 단계입니다.
          </p>
        </div>

        <div
          v-else
          class="rounded-control border border-border-subtle bg-canvas p-3 text-meta text-fg-muted"
        >
          이 단계에 수신된 Handoff 입력이 없습니다.
        </div>
      </div>

      <!-- Right Column: Output / In-Progress / Pre-Approval Context -->
      <div class="flex flex-col gap-2.5">
        <div class="flex items-center gap-1.5 text-meta font-semibold text-fg-primary">
          <Clock
            v-if="rightPanel.kind === 'in_progress'"
            class="h-4 w-4 text-status-active"
          />
          <Lock
            v-else-if="rightPanel.kind === 'pre_approval'"
            class="h-4 w-4 text-status-wait"
          />
          <Send
            v-else
            class="h-4 w-4 text-status-active"
          />
          <span>{{ rightPanel.title }}</span>
        </div>

        <StageArtifactCard
          v-if="rightPanel.kind === 'artifact' && rightPanel.artifact"
          :artifact="rightPanel.artifact"
          @open-file="emit('openFile', $event)"
        />

        <!-- Pre-Approval Context (#1 -> #2 first pending approval) -->
        <div
          v-else-if="rightPanel.kind === 'pre_approval'"
          class="flex flex-col gap-3 rounded-control border border-status-wait-border bg-canvas p-3.5"
        >
          <div class="flex flex-col gap-1">
            <span class="text-code font-semibold text-fg-secondary">대상 세션 상태</span>
            <p
              v-if="boundSession"
              class="font-mono text-code text-fg-primary"
            >
              {{ boundSession.mode.toUpperCase() }} · {{ boundSession.id.slice(0, 8) }} ({{ boundSession.state }})
            </p>
            <p
              v-else
              class="text-meta text-fg-muted"
            >
              현재 연결된 활성 대상 세션 없음 (승인 시 오프라인 큐에 적재됩니다)
            </p>
          </div>

          <div
            v-if="rightPanel.artifact?.targets && rightPanel.artifact.targets.length > 0"
            class="flex flex-col gap-1.5"
          >
            <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
              <Lock class="h-3 w-3 text-status-wait" />
              <span>승인 시 적용될 Scope Lock 미리보기</span>
            </span>
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="target in rightPanel.artifact.targets"
                :key="target"
                class="rounded-tag border border-status-wait-border bg-status-wait-bg px-2 py-0.5 font-mono text-code text-status-wait"
              >
                {{ target }}
              </span>
            </div>
          </div>

          <div class="flex flex-col gap-1.5">
            <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
              <FileCode2 class="h-3.5 w-3.5 text-fg-muted" />
              <span>워크스페이스 미커밋 변경 파일 ({{ gitDiffFiles.length }} files)</span>
            </span>
            <div
              v-if="gitDiffFiles.length > 0"
              class="flex flex-col gap-1 font-mono text-code text-fg-secondary"
            >
              <span
                v-for="f in gitDiffFiles.slice(0, 8)"
                :key="f"
                class="truncate"
              >
                {{ f }}
              </span>
              <span
                v-if="gitDiffFiles.length > 8"
                class="text-fg-muted"
              >
                외 {{ gitDiffFiles.length - 8 }}개 파일...
              </span>
            </div>
            <p
              v-else
              class="text-meta text-fg-muted"
            >
              미커밋 변경 파일 없음
            </p>
          </div>
        </div>

        <!-- In-Progress Status (running step without outgoing handoff yet) -->
        <div
          v-else-if="rightPanel.kind === 'in_progress'"
          class="flex flex-col gap-3 rounded-control border border-border-subtle bg-canvas p-3.5"
        >
          <p class="rounded-control border border-status-info-border bg-status-info-bg px-3 py-2 text-meta text-status-info">
            {{
              threadStatus === 'closed'
                ? '스레드가 종료되어 후속 Handoff가 생성되지 않았습니다.'
                : '다음 Handoff 작성 대기 중입니다.'
            }}
          </p>

          <div class="flex flex-col gap-1.5">
            <span class="text-code font-semibold text-fg-secondary">
              연결 세션 최근 도구 호출 (최대 5건)
            </span>
            <div
              v-if="progressRecentEvents.length > 0"
              class="flex flex-col gap-1.5 rounded-control border border-border-subtle bg-surface p-2.5 font-mono text-code"
            >
              <div
                v-for="(ev, idx) in progressRecentEvents"
                :key="`${ev.timestamp}-${idx}`"
                class="flex flex-wrap items-center gap-2"
              >
                <span
                  class="rounded-tag border px-1 py-0.5 uppercase"
                  :class="
                    ev.decision.toLowerCase() === 'deny'
                      ? 'border-border-subtle bg-surface-subtle text-fg-muted'
                      : 'border-status-active-border bg-status-active-bg text-status-active'
                  "
                >
                  {{ ev.decision }}
                </span>
                <span class="font-semibold text-fg-primary">{{ ev.tool }}</span>
                <span class="truncate text-fg-secondary">{{ ev.target }}</span>
              </div>
            </div>
            <p
              v-else
              class="text-meta text-fg-muted"
            >
              최근 관측된 도구 호출이 없습니다.
            </p>
          </div>

          <div class="flex flex-col gap-1.5">
            <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
              <FileCode2 class="h-3.5 w-3.5 text-fg-muted" />
              <span>현재 워크스페이스 변경 파일 ({{ gitDiffFiles.length }} files)</span>
            </span>
            <div
              v-if="gitDiffFiles.length > 0"
              class="flex flex-col gap-1 rounded-control border border-border-subtle bg-surface p-2.5 font-mono text-code text-fg-secondary"
            >
              <span
                v-for="f in gitDiffFiles.slice(0, 8)"
                :key="f"
                class="truncate"
              >
                {{ f }}
              </span>
              <span
                v-if="gitDiffFiles.length > 8"
                class="text-fg-muted"
              >
                외 {{ gitDiffFiles.length - 8 }}개 파일...
              </span>
            </div>
            <p
              v-else
              class="text-meta text-fg-muted"
            >
              변경된 파일 없음
            </p>
          </div>
        </div>

        <div
          v-else
          class="rounded-control border border-border-subtle bg-canvas p-3 text-meta text-fg-muted"
        >
          이 단계에서 다음 단계로 전달된 Handoff Artifact가 아직 없습니다.
        </div>
      </div>
    </div>

    <!-- Bottom Collapsible Guardrails Section (Collapsed by default; auto-open on violated) -->
    <div
      ref="guardrailsSectionRef"
      class="border-t border-border-subtle"
    >
      <button
        type="button"
        class="flex w-full cursor-pointer flex-wrap items-center justify-between gap-2 bg-surface-subtle px-4 py-2.5 text-left transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
        :aria-expanded="guardrailsOpen"
        @click="guardrailsOpen = !guardrailsOpen"
      >
        <div class="flex flex-wrap items-center gap-2">
          <ChevronDown
            v-if="guardrailsOpen"
            class="h-4 w-4 text-fg-muted"
          />
          <ChevronRight
            v-else
            class="h-4 w-4 text-fg-muted"
          />
          <AlertTriangle
            v-if="hasGuardrailAlert"
            class="h-4 w-4 text-status-blocked"
          />
          <ShieldCheck
            v-else
            class="h-4 w-4 text-status-active"
          />
          <span class="text-meta font-semibold text-fg-primary">
            적용된 가드레일
          </span>
          <span class="font-mono text-code text-fg-secondary">
            결정론적 {{ deterministicChecks.length }}건 · 시맨틱 {{ semanticChecks.length }}건
          </span>
          <span
            class="rounded-tag border px-1.5 py-0.5 font-mono text-code font-medium"
            :class="
              hasGuardrailAlert
                ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                : 'border-status-active-border bg-status-active-bg text-status-active'
            "
          >
            {{ hasGuardrailAlert ? `경고 ${alertCount}건` : '정상' }}
          </span>
        </div>
        <span class="font-mono text-code text-fg-muted">
          {{ guardrailsOpen ? '접기' : '펼치기' }}
        </span>
      </button>

      <div
        v-if="guardrailsOpen"
        class="border-t border-border-subtle bg-surface p-4"
      >
        <div
          v-if="deterministicChecks.length === 0 && semanticChecks.length === 0"
          class="rounded-control border border-border-subtle bg-canvas p-3 text-meta text-fg-muted"
        >
          이 단계에 기록된 가드레일 정보가 아직 없습니다.
        </div>

        <div
          v-else
          class="grid grid-cols-1 gap-4 lg:grid-cols-2"
        >
          <!-- Track 1: Deterministic -->
          <div
            v-if="deterministicChecks.length > 0"
            class="flex flex-col gap-2"
          >
            <span class="text-code font-semibold text-fg-secondary">
              결정론적 가드레일 (엔진 강제)
            </span>
            <div
              v-for="(chk, idx) in deterministicChecks"
              :key="`det-${chk.category}-${idx}`"
              class="flex flex-col gap-1 rounded-control border p-2.5"
              :class="checkCardClass(chk.status)"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-meta font-medium text-fg-primary">
                  {{ chk.label }}
                </span>
                <span
                  class="rounded-tag border px-1.5 py-0.5 font-mono text-code"
                  :class="statusPillClass(chk.status)"
                >
                  {{ statusLabel(chk.status) }}
                </span>
              </div>
              <p
                v-if="chk.detail"
                class="text-code text-fg-secondary"
              >
                {{ chk.detail }}
              </p>
              <div
                v-if="
                  chk.rule_name ||
                    (chk.category === 'policy' && (stage.deny_count ?? 0) > 0 && stage.session_id)
                "
                class="flex flex-wrap items-center gap-1.5 pt-0.5"
              >
                <button
                  v-if="chk.rule_name"
                  type="button"
                  class="inline-flex cursor-pointer items-center gap-1 rounded-tag border px-1.5 py-0.5 font-mono text-code transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
                  :class="
                    chk.category === 'policy'
                      ? 'border-border-subtle bg-surface text-fg-muted hover:border-border-strong hover:text-fg-primary'
                      : 'border-status-blocked-border bg-surface text-status-blocked hover:opacity-85'
                  "
                  @click="emit('openPolicyRule', stage.mode, chk.rule_name)"
                >
                  <span>규칙: {{ chk.rule_name }}</span>
                  <ExternalLink class="h-3 w-3" />
                </button>
                <button
                  v-if="chk.category === 'policy' && (stage.deny_count ?? 0) > 0 && stage.session_id"
                  type="button"
                  class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-muted transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                  @click="emit('openSession', stage.session_id)"
                >
                  <span>정책 차단 {{ stage.deny_count }}건 (세션 감사)</span>
                  <ExternalLink class="h-3 w-3" />
                </button>
              </div>
            </div>
          </div>

          <!-- Track 2: Semantic -->
          <div
            v-if="semanticChecks.length > 0"
            class="flex flex-col gap-2"
          >
            <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
              <Sparkles class="h-3.5 w-3.5 text-status-info" />
              <span>비결정론적 가드레일 (시맨틱 · 지시어 · AI 보고)</span>
            </span>
            <div
              v-for="(chk, idx) in semanticChecks"
              :key="`sem-${chk.category}-${idx}`"
              class="flex flex-col gap-1 rounded-control border p-2.5"
              :class="checkCardClass(chk.status)"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-meta font-medium text-fg-primary">
                  {{ chk.label }}
                </span>
                <span
                  class="rounded-tag border px-1.5 py-0.5 font-mono text-code"
                  :class="statusPillClass(chk.status)"
                >
                  {{ statusLabel(chk.status) }}
                </span>
              </div>
              <p
                v-if="chk.detail"
                class="text-code text-fg-secondary"
              >
                {{ chk.detail }}
              </p>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
