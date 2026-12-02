<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import type {
  AskMessageRequest,
  Message,
  ReplyMessageRequest,
  SendMessageRequest,
  ThreadBoxFilter,
} from './contract/schema';
import FilePreviewDrawer from './components/file/FilePreviewDrawer.vue';
import AppShell from './components/layout/AppShell.vue';
import SidebarPane from './components/layout/SidebarPane.vue';
import SessionDetailPane from './components/session/SessionDetailPane.vue';
import ComposeModal from './components/thread/ComposeModal.vue';
import RejectModal from './components/thread/RejectModal.vue';
import ReplyAskModal from './components/thread/ReplyAskModal.vue';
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
const replyAskOpen = ref(false);
const replyAskMode = ref<'reply' | 'ask'>('reply');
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
  await threadStore.setBoxFilter(box);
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

function openReplyModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  replyAskMode.value = 'reply';
  replyAskOpen.value = true;
}

function openAskModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  replyAskMode.value = 'ask';
  replyAskOpen.value = true;
}

async function handleSendMessage(req: SendMessageRequest): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.sendMessage(req);
    composeOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '메시지 발송에 실패했습니다.';
  }
}

async function handleSubmitReply(id: string, req: ReplyMessageRequest): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.replyMessage(id, req);
    replyAskOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '답장 전송에 실패했습니다.';
  }
}

async function handleSubmitAsk(parentId: string, req: AskMessageRequest): Promise<void> {
  modalError.value = null;
  try {
    await threadStore.askMessage(parentId, req);
    replyAskOpen.value = false;
  } catch {
    modalError.value = threadStore.error ?? '질문 전송에 실패했습니다.';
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
        :sessions="sessionStore.sessions"
        :selected-session-id="sessionStore.selectedSessionId"
        @compose="openComposeModal"
        @select-box="handleSelectBox"
        @select-session="handleSelectSession"
      />
    </template>

    <template #list>
      <ThreadListPane
        :threads="threadStore.threads"
        :selected-root-id="threadStore.selectedRootId"
        :to-mode-filter="threadStore.toModeFilter"
        :loading="threadStore.loading"
        @select-thread="handleSelectThread"
        @change-to-mode="threadStore.setToModeFilter"
      />
    </template>

    <template #detail>
      <SessionDetailPane
        v-if="sessionStore.selectedSessionId"
        :session="selectedSession"
        :policy="sessionStore.selectedPolicy"
        :loading="sessionStore.loading"
        :resetting="resettingSession"
        :error="sessionStore.error"
        @reset-violations="handleResetViolations"
      />
      <ThreadDetailPane
        v-else
        :thread="threadStore.selectedThread"
        :loading="threadStore.loading"
        :action-pending-id="threadStore.actionPendingId"
        :error="threadStore.error"
        @approve="handleApprove"
        @reject="openRejectModal"
        @cancel="openCancelModal"
        @reply="openReplyModal"
        @ask="openAskModal"
        @open-file="fileStore.openFile"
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

  <ReplyAskModal
    :open="replyAskOpen"
    :mode="replyAskMode"
    :target-message="activeTargetMessage"
    :submitting="
      activeTargetMessage !== null && threadStore.actionPendingId === activeTargetMessage.id
    "
    :submit-error="modalError"
    @close="replyAskOpen = false"
    @submit-reply="handleSubmitReply"
    @submit-ask="handleSubmitAsk"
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
