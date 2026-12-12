<script setup lang="ts">
import { Check, ChevronDown, Folder, Pencil, Pin, Plus, Trash2, X } from 'lucide-vue-next';
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import type { VaultSwitcherEmits, VaultSwitcherProps } from '../../contract/components';
import type { VaultSummary } from '../../contract/schema';

const props = defineProps<VaultSwitcherProps>();
const emit = defineEmits<VaultSwitcherEmits>();

const dropdownOpen = ref(false);
const containerRef = ref<HTMLElement | null>(null);
const editingVaultId = ref<string | null>(null);
const editingName = ref('');

const activeVault = computed<VaultSummary | null>(() => {
  if (!props.activeVaultId) {
    return props.vaults[0] ?? null;
  }
  return props.vaults.find((v) => v.id === props.activeVaultId) ?? props.vaults[0] ?? null;
});

const buttonLabel = computed<string>(() => {
  if (activeVault.value) {
    return activeVault.value.name;
  }
  if (props.fallbackWorkspaceRoot) {
    const parts = props.fallbackWorkspaceRoot.split('/').filter(Boolean);
    return parts[parts.length - 1] ?? props.fallbackWorkspaceRoot;
  }
  return '워크스페이스 선택';
});

const buttonTitle = computed<string>(
  () => activeVault.value?.path ?? props.fallbackWorkspaceRoot ?? '',
);

function toggleDropdown(): void {
  dropdownOpen.value = !dropdownOpen.value;
  if (!dropdownOpen.value) {
    cancelRename();
  }
}

function closeDropdown(): void {
  dropdownOpen.value = false;
  cancelRename();
}

function handleSelect(id: string): void {
  if (editingVaultId.value === id) {
    return;
  }
  closeDropdown();
  if (id !== props.activeVaultId) {
    emit('selectVault', id);
  }
}

function handleTogglePin(vault: VaultSummary): void {
  emit('updateVault', vault.id, { pinned: !vault.pinned });
}

function startRename(vault: VaultSummary): void {
  editingVaultId.value = vault.id;
  editingName.value = vault.name;
}

function cancelRename(): void {
  editingVaultId.value = null;
  editingName.value = '';
}

function submitRename(vault: VaultSummary): void {
  const nextName = editingName.value.trim();
  cancelRename();
  emit('updateVault', vault.id, { name: nextName });
}

function handleUnregister(id: string): void {
  if (editingVaultId.value === id) {
    cancelRename();
  }
  emit('unregisterVault', id);
}

function handleOpenAdd(): void {
  closeDropdown();
  emit('openAddVault');
}

function handleDocumentClick(event: MouseEvent): void {
  if (!dropdownOpen.value || !containerRef.value) {
    return;
  }
  const target = event.target;
  if (target instanceof Node && !containerRef.value.contains(target)) {
    closeDropdown();
  }
}

function handleDocumentKeydown(event: KeyboardEvent): void {
  if (dropdownOpen.value && event.key === 'Escape') {
    closeDropdown();
  }
}

onMounted(() => {
  document.addEventListener('mousedown', handleDocumentClick);
  document.addEventListener('keydown', handleDocumentKeydown);
});

onBeforeUnmount(() => {
  document.removeEventListener('mousedown', handleDocumentClick);
  document.removeEventListener('keydown', handleDocumentKeydown);
});
</script>

<template>
  <div
    ref="containerRef"
    class="relative"
  >
    <button
      type="button"
      class="inline-flex max-w-xs cursor-pointer items-center gap-2 rounded-control border border-border-subtle bg-canvas px-2.5 py-1 text-meta font-medium text-fg-primary transition-colors hover:border-border-strong hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-focus-ring"
      :title="buttonTitle"
      :aria-expanded="dropdownOpen"
      aria-haspopup="listbox"
      @click="toggleDropdown"
    >
      <Folder class="h-3.5 w-3.5 shrink-0 text-status-info" />
      <span class="truncate">{{ buttonLabel }}</span>
      <span
        v-if="(otherVaultsPendingCount ?? 0) > 0"
        class="shrink-0 rounded-badge border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 font-mono text-code text-status-wait"
        title="다른 프로젝트에 승인 대기 핸드오프가 있습니다"
      >
        +{{ otherVaultsPendingCount }}
      </span>
      <ChevronDown class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
    </button>

    <div
      v-if="dropdownOpen"
      role="listbox"
      aria-label="프로젝트 Vault 목록"
      class="absolute left-0 z-40 mt-1.5 w-96 overflow-hidden rounded-panel border border-border-strong bg-surface-elevated shadow-lg"
    >
      <div class="border-b border-border-subtle px-3 py-2 text-meta font-medium text-fg-secondary">
        프로젝트 Vault ({{ vaults.length }})
      </div>

      <div class="max-h-80 overflow-y-auto py-1">
        <div
          v-if="vaults.length === 0"
          class="px-3 py-4 text-center text-meta text-fg-muted"
        >
          등록되거나 감지된 Vault가 없습니다.
        </div>

        <div
          v-for="vault in vaults"
          :key="vault.id"
          role="option"
          :aria-selected="vault.id === activeVaultId"
          class="flex items-start justify-between gap-2 px-3 py-2 transition-colors hover:bg-surface-hover"
          :class="vault.id === activeVaultId ? 'bg-surface-active' : ''"
        >
          <div class="min-w-0 flex-1">
            <div
              v-if="editingVaultId === vault.id"
              class="flex items-center gap-1"
            >
              <input
                v-model="editingName"
                type="text"
                aria-label="Vault 별칭 편집"
                class="min-w-0 flex-1 rounded-control border border-border-strong bg-canvas px-2 py-0.5 text-meta text-fg-primary focus-visible:outline-2 focus-visible:outline-focus-ring"
                @keydown.enter.prevent="submitRename(vault)"
                @keydown.escape.stop="cancelRename"
              >
              <button
                type="button"
                aria-label="별칭 저장"
                class="cursor-pointer rounded-control p-1 text-status-active hover:bg-surface"
                @click.stop="submitRename(vault)"
              >
                <Check class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                aria-label="별칭 취소"
                class="cursor-pointer rounded-control p-1 text-fg-muted hover:bg-surface"
                @click.stop="cancelRename"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>

            <button
              v-else
              type="button"
              class="flex w-full cursor-pointer flex-col text-left"
              @click="handleSelect(vault.id)"
            >
              <div class="flex items-center gap-1.5">
                <span class="truncate text-body font-medium text-fg-primary">
                  {{ vault.name }}
                </span>
                <span
                  v-if="vault.is_default"
                  class="shrink-0 rounded-badge border border-status-info-border bg-status-info-bg px-1.5 py-0.5 font-mono text-code text-status-info"
                >
                  기본
                </span>
                <span
                  v-else-if="vault.source === 'active_session'"
                  class="shrink-0 rounded-badge border border-status-active-border bg-status-active-bg px-1.5 py-0.5 font-mono text-code text-status-active"
                >
                  감지됨
                </span>
              </div>

              <span
                class="truncate font-mono text-code text-fg-muted"
                :title="vault.path"
              >
                {{ vault.path }}
              </span>

              <div class="mt-1 flex flex-wrap items-center gap-1.5">
                <span class="rounded-badge border border-border-subtle bg-canvas px-1.5 py-0.5 font-mono text-code text-fg-secondary">
                  활성 세션 {{ vault.active_sessions }}
                </span>
                <span
                  v-if="vault.pending_approval_count > 0"
                  class="rounded-badge border border-status-wait-border bg-status-wait-bg px-1.5 py-0.5 font-mono text-code text-status-wait"
                >
                  승인 대기 {{ vault.pending_approval_count }}
                </span>
                <span
                  v-if="vault.blocked_sessions > 0"
                  class="rounded-badge border border-status-blocked-border bg-status-blocked-bg px-1.5 py-0.5 font-mono text-code text-status-blocked"
                >
                  DENY {{ vault.blocked_sessions }}
                </span>
              </div>
            </button>
          </div>

          <div class="flex shrink-0 items-center gap-0.5 pt-0.5">
            <button
              type="button"
              :title="vault.pinned ? '고정 해제' : '상단 고정'"
              :aria-label="vault.pinned ? '고정 해제' : '상단 고정'"
              class="cursor-pointer rounded-control p-1 transition-colors hover:bg-surface"
              :class="vault.pinned ? 'text-status-info' : 'text-fg-muted hover:text-fg-primary'"
              @click.stop="handleTogglePin(vault)"
            >
              <Pin class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              title="표시 이름 변경"
              aria-label="표시 이름 변경"
              class="cursor-pointer rounded-control p-1 text-fg-muted transition-colors hover:bg-surface hover:text-fg-primary"
              @click.stop="startRename(vault)"
            >
              <Pencil class="h-3.5 w-3.5" />
            </button>
            <button
              v-if="vault.removable"
              type="button"
              title="목록에서 제거 (디스크 파일은 유지됩니다)"
              aria-label="목록에서 제거"
              class="cursor-pointer rounded-control p-1 text-fg-muted transition-colors hover:bg-surface hover:text-status-blocked"
              @click.stop="handleUnregister(vault.id)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>

      <div class="border-t border-border-subtle bg-surface p-2">
        <button
          type="button"
          class="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-control border border-border-subtle bg-canvas px-3 py-1.5 text-meta font-medium text-fg-primary transition-colors hover:border-border-strong hover:bg-surface-hover"
          @click="handleOpenAdd"
        >
          <Plus class="h-3.5 w-3.5 text-status-info" />
          <span>프로젝트(Vault) 추가</span>
        </button>
      </div>
    </div>
  </div>
</template>
