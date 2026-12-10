<script setup lang="ts">
import { computed } from 'vue';
import { AlertTriangle, ShieldCheck } from 'lucide-vue-next';
import { DEFAULT_LABEL_MODES } from '../../contract/components';
import type {
  PolicyCatalogPaneEmits,
  PolicyCatalogPaneProps,
} from '../../contract/components';
import type { PolicyRuleView } from '../../contract/schema';
import EmptyState from '../ui/EmptyState.vue';
import StatusBadge from '../ui/StatusBadge.vue';

const props = defineProps<PolicyCatalogPaneProps>();

const emit = defineEmits<PolicyCatalogPaneEmits>();

const resolvedModes = computed<string[]>(() => {
  const seen = new Set<string>();
  const modes: string[] = [];
  const base = props.labelModes ?? DEFAULT_LABEL_MODES;
  for (const m of base) {
    const norm = m.trim().toLowerCase();
    if (norm && !seen.has(norm)) {
      seen.add(norm);
      modes.push(norm);
    }
  }
  if (props.policies?.rules) {
    for (const rule of props.policies.rules) {
      const norm = rule.mode.trim().toLowerCase();
      if (norm && norm !== 'all' && !seen.has(norm)) {
        seen.add(norm);
        modes.push(norm);
      }
    }
  }
  const activeNorm = props.activeMode.trim().toLowerCase();
  if (activeNorm && activeNorm !== 'all' && !seen.has(activeNorm)) {
    seen.add(activeNorm);
    modes.push(activeNorm);
  }
  return modes;
});

function ruleMatchesMode(rule: PolicyRuleView, mode: string): boolean {
  const rm = rule.mode.trim().toLowerCase();
  if (rm === '' || rm === 'all') {
    return true;
  }
  return rm === mode.trim().toLowerCase();
}

function ruleCountForMode(mode: string): number {
  if (!props.policies) {
    return 0;
  }
  return props.policies.rules.filter((rule) => ruleMatchesMode(rule, mode)).length;
}

const filteredRules = computed<PolicyRuleView[]>(() => {
  if (!props.policies) {
    return [];
  }
  return props.policies.rules.filter((rule) => ruleMatchesMode(rule, props.activeMode));
});

const isMissingHighlightedRule = computed<boolean>(() => {
  const target = props.highlightRuleName?.trim();
  if (!target || !props.policies) {
    return false;
  }
  return !props.policies.rules.some((rule) => rule.name === target);
});

function isHighlighted(rule: PolicyRuleView): boolean {
  const target = props.highlightRuleName?.trim();
  return Boolean(target && rule.name === target);
}
</script>

<template>
  <div class="flex h-full flex-col">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border-subtle bg-surface px-4 py-3">
      <div class="flex items-center gap-2">
        <ShieldCheck class="h-5 w-5 text-status-info" />
        <h2 class="text-page-title font-semibold text-fg-primary">
          가드레일 정책
        </h2>
      </div>
      <span
        v-if="policies?.policy_source"
        class="rounded-control border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-fg-secondary"
      >
        {{ policies.policy_source }}
      </span>
    </div>

    <div class="flex flex-wrap items-center gap-1.5 border-b border-border-subtle bg-surface px-4 py-2">
      <button
        v-for="mode in resolvedModes"
        :key="mode"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-control px-3 py-1.5 font-mono text-code font-medium uppercase transition-colors"
        :class="
          activeMode.toLowerCase() === mode.toLowerCase()
            ? 'bg-surface-active text-fg-primary'
            : 'text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
        "
        @click="emit('selectMode', mode)"
      >
        <span>{{ mode.toUpperCase() }}</span>
        <span class="text-fg-muted">{{ ruleCountForMode(mode) }}</span>
      </button>
    </div>

    <div
      v-if="error"
      class="mx-5 mt-4 rounded-control border border-status-blocked-border bg-status-blocked-bg px-3 py-2 text-meta text-status-blocked"
    >
      {{ error }}
    </div>

    <div
      v-if="policies?.warnings && policies.warnings.length > 0"
      class="mx-5 mt-4 flex flex-col gap-1 rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
    >
      <p
        v-for="warn in policies.warnings"
        :key="warn"
      >
        {{ warn }}
      </p>
    </div>

    <div
      v-if="isMissingHighlightedRule"
      class="mx-5 mt-4 flex items-center gap-2 rounded-control border border-status-wait-border bg-status-wait-bg px-3 py-2 text-meta text-status-wait"
    >
      <AlertTriangle class="h-4 w-4 shrink-0" />
      <span>
        내장 보호 규칙이거나 guard-policy.yaml에 정의되지 않은 규칙입니다:
        <code class="font-mono font-semibold">{{ highlightRuleName }}</code>
      </span>
    </div>

    <div
      v-if="loading && !policies"
      class="p-6 text-body text-fg-secondary"
    >
      가드레일 정책을 불러오는 중...
    </div>

    <EmptyState
      v-else-if="filteredRules.length === 0"
      title="적용된 정책 규칙이 없습니다"
      description="선택한 모드에 해당하는 guard-policy.yaml 규칙이 없거나 정책 파일이 비어 있습니다."
    />

    <div
      v-else
      class="flex flex-col gap-3 p-5"
    >
      <div class="flex flex-wrap items-center justify-between gap-2 text-meta text-fg-secondary">
        <span>
          <strong class="font-mono text-fg-primary">{{ activeMode.toUpperCase() }}</strong>
          모드 적용 규칙 ({{ filteredRules.length }}건)
        </span>
        <span
          v-if="policies?.workspace_root"
          class="font-mono text-code text-fg-muted"
        >
          {{ policies.workspace_root }}
        </span>
      </div>

      <article
        v-for="rule in filteredRules"
        :key="`${rule.name}-${rule.mode}-${rule.type}`"
        class="rounded-panel border p-4 transition-colors"
        :class="
          isHighlighted(rule)
            ? 'border-status-wait bg-status-wait-bg ring-1 ring-status-wait-border'
            : 'border-border-subtle bg-surface'
        "
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-mono text-section-title font-semibold text-fg-primary">
            {{ rule.name }}
          </span>
          <div class="flex items-center gap-1.5">
            <StatusBadge
              :label="rule.mode || 'ALL'"
              tone="info"
            />
            <StatusBadge
              :label="rule.type"
              tone="idle"
            />
          </div>
        </div>

        <p
          v-if="rule.message"
          class="mt-2 text-body text-fg-secondary"
        >
          {{ rule.message }}
        </p>

        <div
          v-if="rule.patterns && rule.patterns.length > 0"
          class="mt-3 flex flex-col gap-1"
        >
          <span class="text-meta font-medium text-fg-muted">차단 패턴</span>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="pat in rule.patterns"
              :key="pat"
              class="rounded-control border border-border-subtle bg-canvas px-2 py-0.5 font-mono text-code text-fg-secondary"
            >
              {{ pat }}
            </span>
          </div>
        </div>

        <div
          v-if="rule.exclude_patterns && rule.exclude_patterns.length > 0"
          class="mt-2.5 flex flex-col gap-1"
        >
          <span class="text-meta font-medium text-fg-muted">예외 패턴</span>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="pat in rule.exclude_patterns"
              :key="pat"
              class="rounded-control border border-status-active-border bg-status-active-bg px-2 py-0.5 font-mono text-code text-status-active"
            >
              {{ pat }}
            </span>
          </div>
        </div>
      </article>
    </div>
  </div>
</template>
