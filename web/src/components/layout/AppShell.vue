<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { Bell, Moon, ScrollText, Shield, Sun } from 'lucide-vue-next';
import type { AppShellEmits, AppShellProps } from '../../contract/components';
import ActionButton from '../ui/ActionButton.vue';
import VaultSwitcher from './VaultSwitcher.vue';

const props = defineProps<AppShellProps>();
const emit = defineEmits<AppShellEmits>();

const confirmingUnlock = ref(false);
let unlockConfirmTimer: ReturnType<typeof setTimeout> | null = null;

const isStrictHitl = computed<boolean>(() => Boolean(props.trustPolicy?.strict_hitl));

const autoRuleCount = computed<number>(
  () => props.trustPolicy?.effective.auto_approve_rules.length ?? 0,
);

const baseAutoRuleCount = computed<number>(
  () => props.trustPolicy?.base.auto_approve_rules.length ?? 0,
);

const isHotlActive = computed<boolean>(() => {
  const tp = props.trustPolicy;
  if (!tp || tp.strict_hitl) {
    return false;
  }
  return tp.effective.default_approval === 'auto' || autoRuleCount.value > 0;
});

const hotlSegmentLabel = computed<string>(() => {
  if (isStrictHitl.value) {
    if (confirmingUnlock.value) {
      return '해제 확인?';
    }
    if (baseAutoRuleCount.value > 0) {
      return `HOTL · ${baseAutoRuleCount.value}`;
    }
    return 'HOTL';
  }
  if (autoRuleCount.value > 0) {
    return `HOTL · ${autoRuleCount.value}`;
  }
  if (props.trustPolicy?.effective.default_approval === 'auto') {
    return 'HOTL';
  }
  return 'HITL';
});

const workflowBadge = computed(() => props.overview?.workflow ?? null);

const workflowHasAlert = computed<boolean>(() => {
  const wf = workflowBadge.value;
  if (!wf) {
    return false;
  }
  return wf.yaml_drift || wf.recent_deny_count > 0;
});

const workflowQuietLabel = computed<string>(() => {
  const wf = workflowBadge.value;
  if (!wf || !wf.enabled) {
    return 'WF OFF';
  }
  if (wf.source === 'db') {
    return `WF v${wf.version}`;
  }
  if (wf.source === 'yaml') {
    return 'WF YAML';
  }
  return 'WF OFF';
});

const pendingCount = computed<number>(() => props.overview?.pending_approval_count ?? 0);

const sseConnected = computed<boolean>(() => props.connectionState === 'connected');

const sseTitle = computed<string>(() => {
  switch (props.connectionState) {
    case 'connected':
      return 'SSE 실시간 연결 정상';
    case 'reconnecting':
      return 'SSE 재연결 중';
    case 'connecting':
      return 'SSE 연결 중';
    default:
      return 'SSE 연결 끊김';
  }
});

const sseDotClass = computed<string>(() => {
  switch (props.connectionState) {
    case 'connected':
      return 'bg-status-active';
    case 'reconnecting':
    case 'connecting':
      return 'bg-status-wait-bar animate-pulse';
    default:
      return 'bg-status-blocked-bar';
  }
});

const currentTheme = computed(() => props.theme ?? 'light');

function clearUnlockTimer(): void {
  if (unlockConfirmTimer !== null) {
    clearTimeout(unlockConfirmTimer);
    unlockConfirmTimer = null;
  }
  confirmingUnlock.value = false;
}

function handleClickStrictLock(): void {
  if (props.togglingStrictHitl || isStrictHitl.value) {
    return;
  }
  clearUnlockTimer();
  emit('toggleStrictHitl');
}

function handleClickHotlUnlock(): void {
  if (props.togglingStrictHitl || !isStrictHitl.value) {
    return;
  }
  if (!confirmingUnlock.value) {
    confirmingUnlock.value = true;
    unlockConfirmTimer = setTimeout(() => {
      confirmingUnlock.value = false;
      unlockConfirmTimer = null;
    }, 3000);
    return;
  }
  clearUnlockTimer();
  emit('toggleStrictHitl');
}

watch(isStrictHitl, (next) => {
  if (!next) {
    clearUnlockTimer();
  }
});

onBeforeUnmount(() => {
  clearUnlockTimer();
});
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-canvas text-fg-primary">
    <header class="flex h-topbar shrink-0 items-center justify-between gap-3 border-b border-border-subtle bg-surface px-4">
      <div class="flex min-w-0 items-center gap-3">
        <div class="flex shrink-0 items-center gap-2 text-section-title font-semibold text-fg-primary">
          <Shield class="h-4 w-4 text-fg-primary" />
          <span>Guard</span>
        </div>

        <span
          class="h-4 w-px shrink-0 bg-border-subtle"
          aria-hidden="true"
        />

        <div class="flex min-w-0 items-center gap-2">
          <span
            class="inline-flex shrink-0 items-center gap-1.5"
            :title="sseTitle"
            :aria-label="sseTitle"
          >
            <span
              class="h-2 w-2 rounded-badge"
              :class="sseDotClass"
            />
            <span
              v-if="!sseConnected"
              class="font-mono text-code text-status-wait"
            >
              {{ connectionState }}
            </span>
          </span>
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
      </div>

      <div class="flex shrink-0 items-center gap-2">
        <div
          v-if="trustPolicy"
          role="group"
          aria-label="승인 제어 모드"
          class="inline-flex items-center rounded-control border border-border-subtle bg-canvas p-0.5"
        >
          <button
            type="button"
            class="inline-flex cursor-pointer items-center rounded-tag px-2.5 py-1 font-mono text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-50"
            :class="
              !isStrictHitl
                ? isHotlActive
                  ? 'bg-surface text-fg-primary shadow-xs'
                  : 'bg-surface text-fg-secondary shadow-xs'
                : confirmingUnlock
                  ? 'bg-status-wait-bg text-status-wait font-semibold'
                  : 'text-fg-muted hover:text-fg-primary'
            "
            :disabled="Boolean(togglingStrictHitl)"
            :title="
              isStrictHitl
                ? confirmingUnlock
                  ? '한 번 더 클릭하면 Strict HITL이 해제됩니다'
                  : 'Strict HITL 해제 (2단계 확인)'
                : '현재 자동 승인 모드 활성'
            "
            @click="handleClickHotlUnlock"
          >
            {{ hotlSegmentLabel }}
          </button>
          <button
            type="button"
            class="inline-flex cursor-pointer items-center rounded-tag px-2.5 py-1 font-mono text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-50"
            :class="
              isStrictHitl
                ? 'bg-action-danger text-fg-on-accent font-semibold'
                : 'text-fg-muted hover:bg-surface-hover hover:text-fg-primary'
            "
            :disabled="Boolean(togglingStrictHitl)"
            title="모든 핸드오프를 수동 승인으로 즉시 잠금"
            @click="handleClickStrictLock"
          >
            Strict HITL
          </button>
        </div>

        <button
          v-if="workflowBadge"
          type="button"
          class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border px-2.5 py-1 font-mono text-code font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
          :class="
            workflowHasAlert
              ? workflowBadge.recent_deny_count > 0
                ? 'border-status-blocked-border bg-status-blocked-bg text-status-blocked'
                : 'border-status-wait-border bg-status-wait-bg text-status-wait'
              : 'border-transparent bg-transparent text-fg-muted hover:bg-surface-hover hover:text-fg-primary'
          "
          :title="
            workflowHasAlert
              ? '워크플로우 가드 이상 감지 — 클릭하여 관리 패널로 이동'
              : '워크플로우 가드 정상 — 클릭하여 관리 패널로 이동'
          "
          @click="emit('jumpWorkflow')"
        >
          <span
            v-if="workflowHasAlert"
            class="h-2 w-2 rounded-badge"
            :class="
              workflowBadge.recent_deny_count > 0
                ? 'bg-status-blocked-bar'
                : 'bg-status-wait-bar'
            "
            aria-hidden="true"
          />
          <span>{{ workflowQuietLabel }}</span>
          <span
            v-if="workflowBadge.recent_deny_count > 0"
            class="rounded-tag bg-surface px-1 font-mono text-code text-status-blocked"
          >
            {{ workflowBadge.recent_deny_count }}
          </span>
        </button>

        <button
          type="button"
          class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border px-2.5 py-1 text-meta font-medium transition-colors focus-visible:outline-2 focus-visible:outline-focus-ring"
          :class="
            pendingCount > 0
              ? 'border-status-wait-border bg-status-wait-bg text-status-wait'
              : 'border-border-subtle bg-canvas text-fg-muted hover:bg-surface-hover hover:text-fg-primary'
          "
          title="승인 대기 핸드오프 목록으로 이동"
          @click="emit('jumpPending')"
        >
          <span
            class="h-2 w-2 rounded-badge"
            :class="pendingCount > 0 ? 'bg-status-wait-bar' : 'bg-border-strong'"
            aria-hidden="true"
          />
          <span>개입</span>
          <span class="font-mono text-code font-semibold">{{ pendingCount }}</span>
        </button>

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
            class="font-mono text-code text-fg-muted"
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

        <button
          type="button"
          class="inline-flex cursor-pointer items-center gap-1.5 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-meta font-medium text-fg-secondary transition-colors hover:border-border-strong hover:bg-surface-hover hover:text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
          aria-label="라이트/다크 테마 전환"
          :title="currentTheme === 'dark' ? '라이트 모드로 전환' : '다크 모드로 전환'"
          @click="emit('toggleTheme')"
        >
          <Sun
            v-if="currentTheme === 'dark'"
            class="h-3.5 w-3.5"
          />
          <Moon
            v-else
            class="h-3.5 w-3.5"
          />
          <span>{{ currentTheme === 'dark' ? '라이트' : '다크' }}</span>
        </button>
      </div>
    </header>

    <div class="flex min-h-0 flex-1 overflow-hidden">
      <aside class="w-sidebar shrink-0 overflow-y-auto border-r border-border-subtle bg-surface">
        <slot name="sidebar" />
      </aside>
      <div
        class="flex min-w-0 flex-1 overflow-hidden"
        :class="terminalDock === 'right' ? 'flex-row' : 'flex-col'"
      >
        <main class="min-h-0 min-w-0 flex-1 overflow-y-auto bg-canvas">
          <slot name="main" />
        </main>
        <slot name="terminal" />
      </div>
    </div>
  </div>
</template>
