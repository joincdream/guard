<script setup lang="ts">
import { Inbox } from 'lucide-vue-next';

defineProps<{
  title: string;
  description?: string;
}>();
</script>

<template>
  <div class="flex flex-col items-center justify-center gap-2 px-6 py-12 text-center">
    <Inbox class="h-8 w-8 text-fg-muted" />
    <p class="text-section-title font-medium text-fg-secondary">
      {{ title }}
    </p>
    <p
      v-if="description"
      class="max-w-sm text-meta text-fg-muted"
    >
      {{ description }}
    </p>
  </div>
</template>
