<script setup lang="ts">
import { computed } from 'vue';
import { AlertTriangle, Bell, GitBranch, Lock, ScrollText, Shield, ShieldAlert, Zap } from 'lucide-vue-next';
import type { AppShellEmits, AppShellProps } from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import StatusBadge from '../ui/StatusBadge.vue';
import VaultSwitcher from './VaultSwitcher.vue';

const props = defineProps<AppShellProps>();
const emit = defineEmits<AppShellEmits>();

const isStrictHitl = computed<boolean>(() => Boolean(props.trustPolicy?.strict_hitl));

const isHotlActive = computed<boolean>(() => {
  const tp = props.trustPolicy;
  if (!tp || tp.strict_hitl) {
    return false;
  }
  return (
    tp.effective.default_approval === 'auto' ||
    tp.effective.auto_approve_rules.length > 0
  );
});

const controlModeLabel = computed<string>(() => {
  if (isStrictHitl.value) {
    return 'STRICT HITL';
  }
  if (isHotlActive.value) {
    return `HOTL (${props.trustPolicy?.effective.auto_approve_rules.length ?? 0})`;
  }
  return 'HITL';
});

const workflowBadge = computed(() => props.overview?.workflow ?? null);

const workflowBadgeLabel = computed<string>(() => {
  const wf = workflowBadge.value;
  if (!wf || !wf.enabled) {
    return 'WF: OFF';
  }
  const preset = wf.preset_id ? wf.preset_id : 'CUSTOM';
  if (wf.source === 'db') {
    return `WF: ${preset} v${wf.version}`;
  }
  if (wf.source === 'yaml') {
    return `WF: ${preset} (YAML)`;
  }
  return 'WF: OFF';
});
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-canvas text-fg-primary">
    <header class="flex h-topbar shrink-0 items-center justify-between border-b border-border-subtle bg-surface px-4">
      <div class="flex min-w-0 items-center gap-3">
        <div class="flex items-center gap-2 text-page-title font-semibold text-fg-primary">
          <Shield class="h-5 w-5 text-status-info" />
          <span>Guard Control Tower</span>
        </div>
        <VaultSwitcher
          :vaults="vaults ?? []"
          :active-vault-id="activeVaultId ?? null"
          :fallback-workspace-root="overview?.workspace_root ?? null"
          :other-vaults-pending-count="otherVaultsPendingCount ?? 0"
          @select-vault="emit('selectVault', $event)"
          @open-add-vault="emit('openAddVault')"
          @update-vault="(id, req) => emit('updateVault', id, req)"
          @unregister-vault="emit('unregisterVault', $event)"
        />
      </div>

      <div class="flex shrink-0 items-center gap-3">
        <div
          v-if="trustPolicy"
          class="flex items-center gap-1.5"
        >
          <span
            class="inline-flex items-center gap-1 rounded-badge border px-2 py-0.5 font-mono text-meta font-medium uppercase tracking-wide"
            :class="
              isStrictHitl
                ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                : isHotlActive
                  ? 'border-status-active-border bg-status-active-bg text-status-active'
                  : 'border-status-idle-border bg-status-idle-bg text-status-idle'
            "
          >
            <ShieldAlert
              v-if="isStrictHitl"
              class="h-3 w-3"
            />
            <Zap
              v-else-if="isHotlActive"
              class="h-3 w-3"
            />
            <Lock
              v-else
              class="h-3 w-3"
            />
            <span>{{ controlModeLabel }}</span>
          </span>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center gap-1 rounded-control border px-2 py-0.5 text-meta font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50"
            :class="
              isStrictHitl
                ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked hover:bg-surface-hover'
                : 'border-border-strong bg-canvas text-fg-secondary hover:bg-surface-hover hover:text-fg-primary'
            "
            :disabled="Boolean(togglingStrictHitl)"
            :title="isStrictHitl ? 'Strict HITL 해제' : '모든 경로를 즉시 수동 승인으로 잠금'"
            @click="emit('toggleStrictHitl')"
          >
            <span>{{ isStrictHitl ? 'Strict HITL 해제' : 'Strict HITL' }}</span>
          </button>
        </div>

        <button
          v-if="workflowBadge"
          type="button"
          class="inline-flex cursor-pointer items-center gap-1 rounded-badge border px-2 py-0.5 font-mono text-meta font-medium tracking-wide transition-opacity hover:opacity-85"
          :class="
            workflowBadge.yaml_drift || workflowBadge.recent_deny_count > 0
              ? 'border-status-wait-border bg-status-wait-bg text-status-wait'
              : workflowBadge.enabled
                ? 'border-status-info-border bg-status-info-bg text-status-info'
                : 'border-status-idle-border bg-status-idle-bg text-status-idle'
          "
          title="워크플로우 가드 관리 패널로 이동"
          @click="emit('jumpWorkflow')"
        >
          <AlertTriangle
            v-if="workflowBadge.yaml_drift"
            class="h-3 w-3 shrink-0"
          />
          <GitBranch
            v-else
            class="h-3 w-3 shrink-0"
          />
          <span>{{ workflowBadgeLabel }}</span>
          <span
            v-if="workflowBadge.recent_deny_count > 0"
            class="rounded-badge border border-status-blocked-border bg-status-blocked-bg px-1 font-mono text-code text-status-blocked"
          >
            {{ workflowBadge.recent_deny_count }}
          </span>
        </button>

        <div class="flex items-center gap-2">
          <StatusBadge :label="connectionState" />
          <button
            type="button"
            class="inline-flex cursor-pointer items-center rounded-badge border px-2 py-0.5 font-mono text-meta font-medium tracking-wide transition-opacity hover:opacity-85"
            :class="
              (overview?.pending_approval_count ?? 0) > 0
                ? 'border-status-wait-border bg-status-wait-bg text-status-wait'
                : 'border-status-idle-border bg-status-idle-bg text-status-idle'
            "
            title="승인 대기 핸드오프 목록으로 이동"
            @click="emit('jumpPending')"
          >
            승인 대기: {{ overview?.pending_approval_count ?? 0 }}
          </button>
        </div>

        <ActionButton
          variant="ghost"
          aria-label="이벤트 로그 열기"
          @click="emit('toggleLogDrawer')"
        >
          <ScrollText class="h-3.5 w-3.5" />
          <span>로그</span>
          <span
            v-if="(unreadAlertCount ?? 0) > 0"
            class="rounded-badge border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code text-status-blocked"
          >
            {{ unreadAlertCount }}
          </span>
          <span
            v-else-if="(logCount ?? 0) > 0"
            class="rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-code text-fg-muted"
          >
            {{ logCount }}
          </span>
        </ActionButton>

        <ActionButton
          v-if="notificationPermission === 'default'"
          variant="ghost"
          @click="emit('requestNotification')"
        >
          <Bell class="h-3.5 w-3.5" />
          <span>알림 허용</span>
        </ActionButton>
      </div>
    </header>

    <div class="flex min-h-0 flex-1 overflow-hidden">
      <aside class="w-sidebar shrink-0 overflow-y-auto border-r border-border-subtle bg-surface">
        <slot name="sidebar" />
      </aside>
      <main class="min-w-0 flex-1 overflow-y-auto bg-canvas">
        <slot name="main" />
      </main>
    </div>
  </div>
</template>
