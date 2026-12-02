<script setup lang="ts">
import type { SessionPolicyResponse } from '../../contract/schema';
import StatusBadge from '../ui/StatusBadge.vue';

defineProps<{
  policy: SessionPolicyResponse | null;
}>();
</script>

<template>
  <div class="flex flex-col gap-4">
    <div
      v-if="!policy"
      class="rounded-panel border border-border-subtle bg-surface p-4 text-meta text-fg-muted"
    >
      정책 정보를 불러오는 중이거나 사용할 수 없습니다.
    </div>

    <template v-else>
      <div class="rounded-panel border border-border-subtle bg-surface p-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-section-title font-semibold text-fg-primary">
            활성 정책 및 Scope Lock
          </h3>
          <span class="font-mono text-code text-fg-secondary">
            {{ policy.policy_source }}
          </span>
        </div>

        <div
          v-if="policy.warnings && policy.warnings.length > 0"
          class="mt-3 rounded-control border border-status-wait-border bg-status-wait-bg p-2.5 text-meta text-status-wait"
        >
          <p
            v-for="warn in policy.warnings"
            :key="warn"
          >
            {{ warn }}
          </p>
        </div>

        <div class="mt-3">
          <p class="text-meta font-medium text-fg-secondary">
            Allowed Write Paths (Scope Lock)
          </p>
          <div
            v-if="policy.allowed_write_paths && policy.allowed_write_paths.length > 0"
            class="mt-1.5 flex flex-wrap gap-1.5"
          >
            <span
              v-for="path in policy.allowed_write_paths"
              :key="path"
              class="rounded-control border border-status-info-border bg-status-info-bg px-2 py-0.5 font-mono text-code text-status-info"
            >
              {{ path }}
            </span>
          </div>
          <p
            v-else
            class="mt-1 text-meta text-fg-muted"
          >
            별도 Scope Lock 없음 (모드 기본 정책 적용)
          </p>
        </div>
      </div>

      <div class="flex flex-col gap-2">
        <h3 class="text-section-title font-semibold text-fg-primary">
          적용 규칙 ({{ policy.rules.length }})
        </h3>
        <div
          v-for="rule in policy.rules"
          :key="`${rule.name}-${rule.mode}-${rule.type}`"
          class="rounded-panel border border-border-subtle bg-surface p-3"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="font-mono text-code font-semibold text-fg-primary">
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
            class="mt-1.5 text-meta text-fg-secondary"
          >
            {{ rule.message }}
          </p>
          <div
            v-if="rule.patterns && rule.patterns.length > 0"
            class="mt-2 flex flex-wrap gap-1"
          >
            <span
              v-for="pat in rule.patterns"
              :key="pat"
              class="rounded-control border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-code text-fg-secondary"
            >
              {{ pat }}
            </span>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
