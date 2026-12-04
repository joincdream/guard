<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import type {
  Message,
  ResolveMessageRequest,
  SendMessageRequest,
  ThreadBoxFilter,
} from './contract/schema';
import FilePreviewDrawer from './components/file/FilePreviewDrawer.vue';
import AppShell from './components/layout/AppShell.vue';
import SidebarPane from './components/layout/SidebarPane.vue';
import SessionDetailPane from './components/session/SessionDetailPane.vue';
import ComposeModal from './components/thread/ComposeModal.vue';
import RejectModal from './components/thread/RejectModal.vue';
import ResolveModal from './components/thread/ResolveModal.vue';
import ThreadDetailPane from './components/thread/ThreadDetailPane.vue';
import ThreadListPane from './components/thread/ThreadListPane.vue';
import { useEventSync } from './stores/useEventSync';
import { useFileStore } from './stores/useFileStore';
import { useSessionStore } from './stores/useSessionStore';
import { useThreadStore } from './stores/useThreadStore';

const threadStore = useThreadStore();
const sessionStore = useSessionStore();
const fileStore = useFileStore();
const eventSync = useEventSync();

const composeOpen = ref(false);
const resolveOpen = ref(false);
const rejectCancelOpen = ref(false);
const rejectCancelMode = ref<'reject' | 'cancel'>('reject');
const activeTargetMessage = ref<Message | null>(null);
const modalError = ref<string | null>(null);
const resettingSession = ref(false);

const notificationPermission = ref<string>(readNotificationPermission());

const selectedSession = computed(() => {
  if (!sessionStore.selectedSessionId) {
    return null;
  }
  return (
    sessionStore.sessions.find((sess) => sess.id === sessionStore.selectedSessionId) ?? null
  );
});

const currentListTitle = computed(() => {
  const mode = threadStore.toModeFilter.trim();
  if (mode !== '') {
    return `라벨 · ${mode.toUpperCase()}`;
  }
  switch (threadStore.boxFilter) {
    case 'pending_approval':
      return '승인 대기';
    case 'active':
      return '진행 중';
    case 'all':
    default:
      return '받은 편지함';
  }
});

const visibleActiveSessions = computed(() => {
  const mode = threadStore.toModeFilter.trim().toLowerCase();
  if (mode === '') {
    return sessionStore.sessions;
  }
  return sessionStore.sessions.filter((sess) => sess.mode.toLowerCase() === mode);
});

const currentThreadIndex = computed(() => {
  if (!threadStore.selectedRootId) {
    return -1;
  }
  return threadStore.threads.findIndex((t) => t.root_id === threadStore.selectedRootId);
});

const prevRootId = computed(() => {
  const idx = currentThreadIndex.value;
  if (idx <= 0) {
    return null;
  }
  return threadStore.threads[idx - 1]?.root_id ?? null;
});

const nextRootId = computed(() => {
  const idx = currentThreadIndex.value;
  if (idx < 0 || idx >= threadStore.threads.length - 1) {
    return null;
  }
  return threadStore.threads[idx + 1]?.root_id ?? null;
});

function readNotificationPermission(): string {
  if (typeof globalThis === 'undefined' || !('Notification' in globalThis)) {
    return 'unsupported';
  }
  return globalThis.Notification.permission;
}

async function handleRequestNotification(): Promise<void> {
  if (typeof globalThis === 'undefined' || !('Notification' in globalThis)) {
    return;
  }
  try {
    notificationPermission.value = await globalThis.Notification.requestPermission();
  } catch {
    notificationPermission.value = 'denied';
  }
}

async function handleSelectBox(box: ThreadBoxFilter): Promise<void> {
  sessionStore.clearSelection();
  threadStore.clearSelection();
  await threadStore.setBoxFilter(box);
}

async function handleSelectLabel(mode: string): Promise<void> {
  sessionStore.clearSelection();
  threadStore.clearSelection();
  await threadStore.setToModeFilter(mode);
}

function handleBackFromThread(): void {
  threadStore.clearSelection();
}

function handleBackFromSession(): void {
  sessionStore.clearSelection();
}

async function handleSelectThread(rootId: string): Promise<void> {
  sessionStore.clearSelection();
  await threadStore.selectThread(rootId);
}

async function handleSelectSession(sessionId: string): Promise<void> {
  threadStore.clearSelection();
  await sessionStore.selectSession(sessionId);
}

async function handleApprove(id: string): Promise<void> {
  try {
    await threadStore.approveMessage(id);
  } catch {
    // Error is stored on threadStore.error
  }
}

function openComposeModal(): void {
  modalError.value = null;
  composeOpen.value = true;
}

function openRejectModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  rejectCancelMode.value = 'reject';
  rejectCancelOpen.value = true;
}

function openCancelModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  rejectCancelMode.value = 'cancel';
  rejectCancelOpen.value = true;
}

function openResolveModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  resolveOpen.value = true;
}

async function handleSendMessage(req: SendMessageRequest): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.sendMessage(req);
    sessionStore.clearSelection();
    composeOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '메시지 발송에 실패했습니다.';
  }
}

async function handleSubmitResolve(id: string, req: ResolveMessageRequest): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.resolveMessage(id, req);
    resolveOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '완료 처리에 실패했습니다.';
  }
}

async function handleSubmitReject(id: string, reason: string): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.rejectMessage(id, { reason });
    rejectCancelOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '반려 처리에 실패했습니다.';
  }
}

async function handleSubmitCancel(id: string, reason?: string): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.cancelMessage(id, reason ? { reason } : undefined);
    rejectCancelOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '취소 처리에 실패했습니다.';
  }
}

async function handleResetViolations(sessionId: string): Promise<void> {
  resettingSession.value = true;
  try {
    await sessionStore.resetViolations(sessionId);
    await threadStore.fetchOverview();
  } catch {
    // Error is stored on sessionStore.error
  } finally {
    resettingSession.value = false;
  }
}

onMounted(() => {
  void Promise.all([
    threadStore.fetchOverview(),
    threadStore.fetchThreads(),
    sessionStore.fetchSessions(),
  ]);
  eventSync.start();
});

onBeforeUnmount(() => {
  eventSync.stop();
});
</script>

<template>
  <AppShell
    :overview="threadStore.overview"
    :connection-state="eventSync.connectionState"
    :notification-permission="notificationPermission"
    @request-notification="handleRequestNotification"
  >
    <template #sidebar>
      <SidebarPane
        :overview="threadStore.overview"
        :box-filter="threadStore.boxFilter"
        :to-mode-filter="threadStore.toModeFilter"
        :sessions="sessionStore.sessions"
        @compose="openComposeModal"
        @select-box="handleSelectBox"
        @select-label="handleSelectLabel"
      />
    </template>

    <template #main>
      <SessionDetailPane
        v-if="sessionStore.selectedSessionId"
        :session="selectedSession"
        :policy="sessionStore.selectedPolicy"
        :loading="sessionStore.loading"
        :resetting="resettingSession"
        :error="sessionStore.error"
        :back-label="currentListTitle"
        @back="handleBackFromSession"
        @reset-violations="handleResetViolations"
      />
      <ThreadDetailPane
        v-else-if="threadStore.selectedRootId"
        :thread="threadStore.selectedThread"
        :loading="threadStore.loading"
        :action-pending-id="threadStore.actionPendingId"
        :error="threadStore.error"
        :back-label="currentListTitle"
        :prev-root-id="prevRootId"
        :next-root-id="nextRootId"
        @back="handleBackFromThread"
        @navigate="handleSelectThread"
        @approve="handleApprove"
        @reject="openRejectModal"
        @cancel="openCancelModal"
        @resolve="openResolveModal"
        @open-file="fileStore.openFile"
      />
      <ThreadListPane
        v-else
        :view-title="currentListTitle"
        :threads="threadStore.threads"
        :selected-root-id="threadStore.selectedRootId"
        :active-sessions="visibleActiveSessions"
        :loading="threadStore.loading"
        @select-thread="handleSelectThread"
        @select-session="handleSelectSession"
      />
    </template>
  </AppShell>

  <ComposeModal
    :open="composeOpen"
    :submitting="threadStore.actionPendingId === 'send'"
    :submit-error="modalError"
    @close="composeOpen = false"
    @submit="handleSendMessage"
  />

  <ResolveModal
    :open="resolveOpen"
    :target-message="activeTargetMessage"
    :submitting="
      activeTargetMessage !== null && threadStore.actionPendingId === activeTargetMessage.id
    "
    :submit-error="modalError"
    @close="resolveOpen = false"
    @submit-resolve="handleSubmitResolve"
  />

  <RejectModal
    :open="rejectCancelOpen"
    :mode="rejectCancelMode"
    :target-message="activeTargetMessage"
    :submitting="
      activeTargetMessage !== null && threadStore.actionPendingId === activeTargetMessage.id
    "
    :submit-error="modalError"
    @close="rejectCancelOpen = false"
    @submit-reject="handleSubmitReject"
    @submit-cancel="handleSubmitCancel"
  />

  <FilePreviewDrawer
    :open="fileStore.isOpen"
    :path="fileStore.currentPath"
    :file="fileStore.file"
    :loading="fileStore.loading"
    :error="fileStore.error"
    @close="fileStore.close"
  />
</template>
