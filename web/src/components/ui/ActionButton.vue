<script setup lang="ts">
import { computed } from 'vue';
import { Loader2 } from 'lucide-vue-next';

export type ButtonVariant = 'primary' | 'approve' | 'danger' | 'ghost';

const props = withDefaults(
  defineProps<{
    variant?: ButtonVariant;
    type?: 'button' | 'submit' | 'reset';
    loading?: boolean;
    disabled?: boolean;
  }>(),
  {
    variant: 'primary',
    type: 'button',
    loading: false,
    disabled: false,
  },
);

const emit = defineEmits<{
  click: [event: MouseEvent];
}>();

const variantClasses = computed<string>(() => {
  switch (props.variant) {
    case 'approve':
      return 'bg-action-approve hover:bg-action-approve-hover text-fg-on-accent border-transparent';
    case 'danger':
      return 'bg-status-blocked-bg text-status-blocked border-status-blocked-border hover:bg-action-danger hover:text-fg-on-accent hover:border-transparent';
    case 'ghost':
      return 'bg-transparent hover:bg-surface-hover text-fg-secondary hover:text-fg-primary border-border-strong';
    default:
      return 'bg-action-primary hover:bg-action-primary-hover text-fg-inverse border-transparent';
  }
});

function handleClick(event: MouseEvent): void {
  if (props.disabled || props.loading) {
    return;
  }
  emit('click', event);
}
</script>

<template>
  <button
    :type="type"
    :disabled="disabled || loading"
    class="inline-flex items-center justify-center gap-1.5 rounded-control border px-3 py-1.5 text-body font-medium transition-colors focus:outline-none focus:ring-2 focus:ring-focus-ring disabled:cursor-not-allowed disabled:opacity-50"
    :class="variantClasses"
    @click="handleClick"
  >
    <Loader2
      v-if="loading"
      class="h-4 w-4 animate-spin"
    />
    <slot />
  </button>
</template>
