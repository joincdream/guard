<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue';
import { X } from 'lucide-vue-next';

const props = defineProps<{
  open: boolean;
  title: string;
}>();

const emit = defineEmits<{
  close: [];
}>();

function handleKeydown(event: KeyboardEvent): void {
  if (props.open && event.key === 'Escape') {
    emit('close');
  }
}

onMounted(() => {
  globalThis.addEventListener('keydown', handleKeydown);
});

onBeforeUnmount(() => {
  globalThis.removeEventListener('keydown', handleKeydown);
});
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      role="dialog"
      aria-modal="true"
      :aria-label="title"
      class="fixed inset-0 z-50 flex items-center justify-center bg-backdrop p-4"
      @click.self="emit('close')"
    >
      <div class="w-full max-w-xl rounded-panel border border-border-strong bg-surface shadow-xl">
        <header class="flex items-center justify-between border-b border-border-subtle px-5 py-3.5">
          <h2 class="text-page-title font-semibold text-fg-primary">
            {{ title }}
          </h2>
          <button
            type="button"
            aria-label="Close modal"
            class="rounded-control p-1 text-fg-secondary hover:bg-surface-hover hover:text-fg-primary focus:outline-none focus:ring-2 focus:ring-focus-ring"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </header>
        <div class="max-h-[75vh] overflow-y-auto px-5 py-4">
          <slot />
        </div>
        <footer
          v-if="$slots.footer"
          class="flex items-center justify-end gap-2 border-t border-border-subtle px-5 py-3"
        >
          <slot name="footer" />
        </footer>
      </div>
    </div>
  </Teleport>
</template>
