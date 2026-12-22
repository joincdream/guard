<script setup lang="ts">
import { computed } from 'vue';
import {
  ArrowRight,
  ExternalLink,
  FileText,
  Lock,
  Repeat,
  ShieldCheck,
  Sparkles,
} from 'lucide-vue-next';
import type {
  StageInspectorEmits,
  StageInspectorProps,
} from '../../contract/components';
import type {
  GuardrailCheckStatus,
  StageGuardrailCheck,
} from '../../contract/schema';

const props = defineProps<StageInspectorProps>();
const emit = defineEmits<StageInspectorEmits>();

const deterministicChecks = computed<StageGuardrailCheck[]>(() =>
  (props.stage.guardrails ?? []).filter((g) => g.kind === 'deterministic'),
);

const semanticChecks = computed<StageGuardrailCheck[]>(() =>
  (props.stage.guardrails ?? []).filter((g) => g.kind === 'semantic'),
);

const artifact = computed(() => props.stage.artifact ?? null);

const artifactSectionTitle = computed<string>(() =>
  artifact.value?.direction === 'incoming'
    ? '수신 Handoff Artifact (현재 작업 컨텍스트)'
    : '전달 Handoff Artifact (다음 단계 컨텍스트)',
);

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

function approvalModeLabel(mode?: string): string {
  switch (mode) {
    case 'auto':
      return 'HOTL 자동 승인';
    case 'manual':
      return '수동 승인';
    case 'pending':
      return '승인 대기';
    case 'rejected':
      return '반려됨';
    default:
      return '';
  }
}
</script>

<template>
  <section
    aria-label="단계별 가드레일 및 Artifact 인스펙터"
    class="overflow-hidden rounded-panel border border-border-subtle bg-surface"
  >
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

    <div class="grid grid-cols-1 gap-4 p-4 lg:grid-cols-2">
      <!-- Left Column: Guardrails (Deterministic vs Semantic 2-Track) -->
      <div class="flex flex-col gap-3">
        <div class="flex items-center gap-1.5 text-meta font-semibold text-fg-primary">
          <ShieldCheck class="h-4 w-4 text-status-active" />
          <span>적용·실행된 가드레일</span>
        </div>

        <div
          v-if="deterministicChecks.length === 0 && semanticChecks.length === 0"
          class="rounded-control border border-border-subtle bg-canvas p-3 text-meta text-fg-muted"
        >
          이 단계에 기록된 가드레일 정보가 아직 없습니다.
        </div>

        <template v-else>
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
                v-if="chk.rule_name"
                class="pt-0.5"
              >
                <button
                  type="button"
                  class="inline-flex cursor-pointer items-center gap-1 rounded-tag border border-status-blocked-border bg-surface px-1.5 py-0.5 font-mono text-code text-status-blocked hover:opacity-85 focus-visible:outline-2 focus-visible:outline-focus-ring"
                  @click="emit('openPolicyRule', stage.mode, chk.rule_name)"
                >
                  <span>규칙: {{ chk.rule_name }}</span>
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
        </template>
      </div>

      <!-- Right Column: Handoff Artifact (= Next Agent Context) -->
      <div class="flex flex-col gap-3">
        <div class="flex items-center justify-between gap-2">
          <span class="text-meta font-semibold text-fg-primary">
            {{ artifactSectionTitle }}
          </span>
          <span
            v-if="artifact && (artifact.attempt_count ?? 1) > 1"
            class="inline-flex items-center gap-1 rounded-tag border border-status-wait-border bg-status-wait-bg px-2 py-0.5 font-mono text-code text-status-wait"
          >
            <Repeat class="h-3 w-3" />
            <span>{{ artifact.attempt_count }}차 전달 · 이전 {{ (artifact.attempt_count ?? 1) - 1 }}건은 하단 메시지 타래 참조</span>
          </span>
        </div>

        <div
          v-if="!artifact"
          class="rounded-control border border-border-subtle bg-canvas p-3 text-meta text-fg-muted"
        >
          이 단계에서 다음 단계로 전달된 Handoff Artifact가 아직 없습니다.
        </div>

        <div
          v-else
          class="flex flex-col gap-3 rounded-control border border-border-subtle bg-canvas p-3.5"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="inline-flex items-center gap-1.5 font-mono text-code font-semibold text-fg-primary">
              <span class="uppercase">{{ artifact.from_mode }}</span>
              <ArrowRight class="h-3.5 w-3.5 text-fg-muted" />
              <span class="uppercase text-status-info">{{ artifact.to_mode }}</span>
              <span class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 text-fg-secondary">
                {{ artifact.handoff_type.toUpperCase() }}
              </span>
            </div>
            <span
              v-if="approvalModeLabel(artifact.approval_mode)"
              class="rounded-tag border border-border-subtle bg-surface px-1.5 py-0.5 font-mono text-code text-fg-secondary"
            >
              {{ approvalModeLabel(artifact.approval_mode) }}
            </span>
          </div>

          <div class="flex flex-col gap-1">
            <p class="text-body font-medium text-fg-primary">
              {{ artifact.description }}
            </p>
            <p
              v-if="artifact.details_summary"
              class="text-meta text-fg-secondary"
            >
              {{ artifact.details_summary }}
            </p>
          </div>

          <div
            v-if="artifact.references && artifact.references.length > 0"
            class="flex flex-col gap-1.5"
          >
            <span class="text-code font-semibold text-fg-secondary">참조 문서 (References)</span>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="refPath in artifact.references"
                :key="refPath"
                type="button"
                class="inline-flex max-w-full cursor-pointer items-center gap-1 rounded-tag border border-border-subtle bg-surface px-2 py-0.5 font-mono text-code text-fg-secondary transition-colors hover:border-border-strong hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                :title="refPath"
                @click="emit('openFile', refPath)"
              >
                <FileText class="h-3 w-3 shrink-0 text-status-info" />
                <span class="truncate">{{ refPath }}</span>
              </button>
            </div>
          </div>

          <div
            v-if="artifact.targets && artifact.targets.length > 0"
            class="flex flex-col gap-1.5"
          >
            <span class="inline-flex items-center gap-1 text-code font-semibold text-fg-secondary">
              <Lock class="h-3 w-3 text-status-wait" />
              <span>Scope Lock 대상 (Targets)</span>
            </span>
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="target in artifact.targets"
                :key="target"
                class="rounded-tag border border-status-wait-border bg-status-wait-bg px-2 py-0.5 font-mono text-code text-status-wait"
              >
                {{ target }}
              </span>
            </div>
          </div>

          <div
            v-if="artifact.approve_comment"
            class="flex flex-col gap-1 rounded-control border border-border-subtle bg-surface p-2.5"
          >
            <span class="text-code font-semibold text-fg-secondary">운영자 승인 지시어</span>
            <p class="text-meta text-fg-primary">
              {{ artifact.approve_comment }}
            </p>
          </div>

          <div
            v-if="artifact.reject_reason"
            class="flex flex-col gap-1 rounded-control border border-status-blocked-border bg-status-blocked-bg p-2.5"
          >
            <span class="text-code font-semibold text-status-blocked">반려 사유</span>
            <p class="text-meta text-fg-primary">
              {{ artifact.reject_reason }}
            </p>
          </div>

          <div
            v-if="artifact.board_path"
            class="flex items-center justify-between gap-2 border-t border-border-subtle pt-2 font-mono text-code text-fg-muted"
          >
            <span class="truncate">공유 보드: {{ artifact.board_path }}</span>
            <span class="shrink-0">{{ artifact.message_id }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
