<script setup lang="ts">
import { computed } from 'vue';

export type BadgeTone = 'wait' | 'blocked' | 'active' | 'info' | 'waiting' | 'idle';

const props = defineProps<{
  label: string;
  tone?: BadgeTone;
}>();

const resolvedTone = computed<BadgeTone>(() => {
  if (props.tone) {
    return props.tone;
  }
  const key = props.label.trim().toLowerCase();
  switch (key) {
    case 'wait':
    case 'paused':
    case 'pending_approval':
    case '승인 대기':
    case 'reconnecting':
      return 'wait';
    case 'blocked':
    case 'rejected':
    case '반려됨':
    case 'cancelled':
    case 'disconnected':
    case 'deny':
      return 'blocked';
    case 'active':
    case 'working':
    case 'sent':
    case '전달 완료':
    case 'resolved':
    case 'connected':
    case 'allow':
      return 'active';
    case 'open':
    case '진행 중':
    case 'queued':
    case 'delivered':
    case 'in_progress':
    case 'connecting':
    case 'task':
    case 'verify':
      return 'info';
    case 'closed':
    case '종료됨':
      return 'idle';
    case 'waiting_response':
    case 'review':
      return 'waiting';
    default:
      return 'idle';
  }
});

const toneClasses = computed<string>(() => {
  switch (resolvedTone.value) {
    case 'wait':
      return 'bg-status-wait-bg text-status-wait border-status-wait-border';
    case 'blocked':
      return 'bg-status-blocked-bg text-status-blocked border-status-blocked-border';
    case 'active':
      return 'bg-status-active-bg text-status-active border-status-active-border';
    case 'info':
      return 'bg-status-info-bg text-status-info border-status-info-border';
    case 'waiting':
      return 'bg-status-waiting-bg text-status-waiting border-status-waiting-border';
    default:
      return 'bg-status-idle-bg text-status-idle border-status-idle-border';
  }
});
</script>

<template>
  <span
    class="inline-flex items-center rounded-badge border px-2 py-0.5 font-mono text-meta font-medium uppercase tracking-wide"
    :class="toneClasses"
  >
    {{ label }}
  </span>
</template>
