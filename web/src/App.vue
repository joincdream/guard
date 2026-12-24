<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { DEFAULT_LABEL_MODES } from './contract/components';
import type { MainViewMode, PolicyCatalogTab, ThemeMode } from './contract/components';
import type {
  ApplyModeSemanticsPresetRequest,
  ApplyWorkflowPresetRequest,
  ImportModeSemanticsYAMLRequest,
  ImportWorkflowYAMLRequest,
  Message,
  RegisterVaultRequest,
  RollbackModeSemanticsRequest,
  RollbackWorkflowRequest,
  SaveApprovePresetRequest,
  ThreadBoxFilter,
  UpdateModeSemanticsRequest,
  UpdateTrustPolicyRequest,
  UpdateVaultRequest,
  UpdateWorkflowPolicyRequest,
  WorkflowSimulateRequest,
} from './contract/schema';
import FilePreviewDrawer from './components/file/FilePreviewDrawer.vue';
import AddVaultModal from './components/layout/AddVaultModal.vue';
import AppShell from './components/layout/AppShell.vue';
import SidebarPane from './components/layout/SidebarPane.vue';
import PolicyCatalogPane from './components/policy/PolicyCatalogPane.vue';
import SessionDetailPane from './components/session/SessionDetailPane.vue';
import SessionListPane from './components/session/SessionListPane.vue';
import TerminalDrawer from './components/session/TerminalDrawer.vue';
import ApproveModal from './components/thread/ApproveModal.vue';
import ConfirmDeleteModal from './components/thread/ConfirmDeleteModal.vue';
import RejectModal from './components/thread/RejectModal.vue';
import ThreadDetailPane from './components/thread/ThreadDetailPane.vue';
import ThreadListPane from './components/thread/ThreadListPane.vue';
import EventLogDrawer from './components/ui/EventLogDrawer.vue';
import ToastContainer from './components/ui/ToastContainer.vue';
import { mapErrorToLog } from './logging/errorMapper';
import { getOptionalLogger } from './stores/registry';
import { useEventSync } from './stores/useEventSync';
import { useFileStore } from './stores/useFileStore';
import { useLogStore } from './stores/useLogStore';
import { usePolicyStore } from './stores/usePolicyStore';
import { useSemanticsStore } from './stores/useSemanticsStore';
import { useSessionStore } from './stores/useSessionStore';
import { useThreadStore } from './stores/useThreadStore';
import { useVaultStore } from './stores/useVaultStore';
import { useWorkflowStore } from './stores/useWorkflowStore';

const threadStore = useThreadStore();
const sessionStore = useSessionStore();
const policyStore = usePolicyStore();
const semanticsStore = useSemanticsStore();
const fileStore = useFileStore();
const eventSync = useEventSync();
const logStore = useLogStore();
const vaultStore = useVaultStore();
const workflowStore = useWorkflowStore();

const activeView = ref<MainViewMode>('thread_list');
const policyActiveMode = ref<string>('dev');
const highlightRuleName = ref<string | null>(null);
const policyInitialTab = ref<PolicyCatalogTab | null>(null);
const initialFocusStage = ref<string | null>(null);

const THEME_STORAGE_KEY = 'guard-web-theme';

function readInitialTheme(): ThemeMode {
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      const saved = globalThis.localStorage.getItem(THEME_STORAGE_KEY);
      if (saved === 'dark' || saved === 'light') {
        return saved;
      }
    }
  } catch {
    // Ignore storage access failures in restricted environments.
  }
  return 'light';
}

function applyThemeToDocument(next: ThemeMode): void {
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.dataset.theme = next;
  }
  try {
    if (typeof globalThis !== 'undefined' && 'localStorage' in globalThis) {
      globalThis.localStorage.setItem(THEME_STORAGE_KEY, next);
    }
  } catch {
    // Ignore storage access failures.
  }
}

const theme = ref<ThemeMode>(readInitialTheme());
applyThemeToDocument(theme.value);

function handleToggleTheme(): void {
  theme.value = theme.value === 'dark' ? 'light' : 'dark';
  applyThemeToDocument(theme.value);
}

const approveOpen = ref(false);
const submittingApprove = ref(false);
const presetSaving = ref(false);
const rejectOpen = ref(false);
const activeTargetMessage = ref<Message | null>(null);
const deleteConfirmOpen = ref(false);
const deleteTargetType = ref<'thread' | 'message'>('thread');
const deleteTargetId = ref('');
const deleteTargetSummary = ref('');
const modalError = ref<string | null>(null);
const resettingSession = ref(false);
const mutatingSession = ref(false);
const sessionOutputLoadingId = ref<string | null>(null);
const sendingPromptSessionId = ref<string | null>(null);
const promptError = ref<string | null>(null);
const addVaultOpen = ref(false);
const submittingVault = ref(false);
const vaultModalError = ref<string | null>(null);
const terminalDrawerOpen = ref(false);
const terminalSessionId = ref<string | null>(null);

function handleOpenTerminal(sessionId: string): void {
  const sid = sessionId.trim();
  if (!sid) {
    return;
  }
  terminalSessionId.value = sid;
  terminalDrawerOpen.value = true;
}

function handleCloseTerminal(): void {
  terminalDrawerOpen.value = false;
}

function handleSelectTerminalSession(sessionId: string): void {
  const sid = sessionId.trim();
  if (!sid) {
    return;
  }
  terminalSessionId.value = sid;
}

function handleOpenSessionDetailFromTerminal(sessionId: string): void {
  void handleSelectSession(sessionId);
}

const notificationPermission = ref<string>(readNotificationPermission());

const availableModes = computed<string[]>(() => {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const mode of DEFAULT_LABEL_MODES) {
    seen.add(mode);
    out.push(mode);
  }
  for (const sess of sessionStore.sessions) {
    const norm = sess.mode.trim().toLowerCase();
    if (norm && norm !== 'all' && !seen.has(norm)) {
      seen.add(norm);
      out.push(norm);
    }
  }
  if (policyStore.policies?.rules) {
    for (const rule of policyStore.policies.rules) {
      const norm = rule.mode.trim().toLowerCase();
      if (norm && norm !== 'all' && !seen.has(norm)) {
        seen.add(norm);
        out.push(norm);
      }
    }
  }
  return out;
});

const selectedSession = computed(() => {
  if (!sessionStore.selectedSessionId) {
    return null;
  }
  return (
    sessionStore.sessions.find((sess) => sess.id === sessionStore.selectedSessionId) ?? null
  );
});

const currentListTitle = computed(() => {
  switch (threadStore.boxFilter) {
    case 'pending_approval':
      return '승인 대기';
    case 'closed':
      return '종료됨';
    case 'open':
    default:
      return '진행 중';
  }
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

function logActionError(err: unknown, contextTitle: string): void {
  const logger = getOptionalLogger();
  if (!logger) {
    return;
  }
  const mapped = mapErrorToLog(err, contextTitle);
  logger.log({
    level: mapped.level,
    category: 'action',
    title: mapped.title,
    detail: mapped.detail,
    code: mapped.code,
    requestId: mapped.requestId,
    meta: mapped.meta,
    toast: true,
    dedupeKey: mapped.requestId ? `api:${mapped.requestId}` : undefined,
  });
}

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
  highlightRuleName.value = null;
  initialFocusStage.value = null;
  activeView.value = 'thread_list';
  await threadStore.setBoxFilter(box);
}

async function handleSelectModeFilter(mode: string): Promise<void> {
  await threadStore.setModeFilter(mode);
}

function handleBackFromThread(): void {
  threadStore.clearSelection();
  initialFocusStage.value = null;
  activeView.value = 'thread_list';
}

function handleSelectSessionOverview(): void {
  threadStore.clearSelection();
  sessionStore.clearSelection();
  highlightRuleName.value = null;
  activeView.value = 'session_list';
}

function handleBackFromSession(): void {
  sessionStore.clearSelection();
  activeView.value = 'session_list';
}

async function handleSelectThread(rootId: string, focusStage?: string): Promise<void> {
  sessionStore.clearSelection();
  highlightRuleName.value = null;
  initialFocusStage.value = focusStage ?? null;
  activeView.value = 'thread_detail';
  await threadStore.selectThread(rootId);
}

async function handleSelectSession(sessionId: string): Promise<void> {
  threadStore.clearSelection();
  highlightRuleName.value = null;
  promptError.value = null;
  activeView.value = 'session_detail';
  await sessionStore.selectSession(sessionId);
  void handleRefreshSessionOutput(sessionId);
}

async function handleRefreshSessionOutput(sessionId: string): Promise<void> {
  const sid = sessionId.trim();
  if (!sid || sessionOutputLoadingId.value === sid) {
    return;
  }
  sessionOutputLoadingId.value = sid;
  try {
    await sessionStore.fetchSessionOutput(sid, 20);
  } catch (err: unknown) {
    // Only record non-404 errors silently in logger without spamming toasts on auto-refresh.
    const logger = getOptionalLogger();
    if (logger) {
      const mapped = mapErrorToLog(err, '세션 터미널 출력 조회에 실패했습니다');
      logger.log({
        level: 'warning',
        category: 'action',
        title: mapped.title,
        detail: mapped.detail,
        code: mapped.code,
        requestId: mapped.requestId,
        meta: { ...(mapped.meta ?? {}), session_id: sid },
        toast: false,
      });
    }
  } finally {
    if (sessionOutputLoadingId.value === sid) {
      sessionOutputLoadingId.value = null;
    }
  }
}

async function handleSendSessionPrompt(sessionId: string, text: string): Promise<void> {
  const sid = sessionId.trim();
  const trimmed = text.trim();
  if (!sid || !trimmed || sendingPromptSessionId.value !== null) {
    return;
  }
  const logger = getOptionalLogger();
  sendingPromptSessionId.value = sid;
  promptError.value = null;
  try {
    const res = await sessionStore.sendSessionPrompt(sid, trimmed);
    if (res.pushed) {
      logger?.success('action', '세션으로 빠른 프롬프트를 전송했습니다', {
        detail: `세션 ${sid.slice(0, 8)} PTY로 전달되었습니다.`,
        meta: { session_id: sid, pushed: true },
        toast: true,
      });
      void handleRefreshSessionOutput(sid);
    } else {
      const reason = res.push_reason || 'socket_unavailable';
      promptError.value = `프롬프트 전송 실패 (${reason})`;
      logger?.warn('action', '빠른 프롬프트 전송에 실패했습니다', {
        detail: `세션 ${sid.slice(0, 8)} (${reason})`,
        meta: { session_id: sid, pushed: false, push_reason: reason },
        toast: true,
      });
    }
  } catch (err: unknown) {
    const mapped = mapErrorToLog(err, '빠른 프롬프트 전송에 실패했습니다');
    promptError.value = mapped.detail ?? mapped.title;
    logActionError(err, '빠른 프롬프트 전송에 실패했습니다');
  } finally {
    sendingPromptSessionId.value = null;
  }
}

async function handleSelectPolicies(tab?: PolicyCatalogTab): Promise<void> {
  threadStore.clearSelection();
  sessionStore.clearSelection();
  highlightRuleName.value = null;
  policyInitialTab.value = null;
  activeView.value = 'policy_catalog';
  if (tab) {
    await nextTick();
    policyInitialTab.value = tab;
  }
  await Promise.all([
    policyStore.fetchPolicies(),
    policyStore.fetchTrustPolicy(),
    workflowStore.fetchWorkflow(),
    workflowStore.fetchRevisions(),
    workflowStore.fetchAudits(),
    semanticsStore.fetchSemantics(),
    semanticsStore.fetchRevisions(),
  ]);
}

async function handleJumpPending(): Promise<void> {
  await handleSelectBox('pending_approval');
}

async function handleJumpWorkflow(): Promise<void> {
  await handleSelectPolicies('workflow');
}

async function handleOpenPolicyRule(mode: string, ruleName: string): Promise<void> {
  threadStore.clearSelection();
  sessionStore.clearSelection();
  policyActiveMode.value = mode.trim().toLowerCase() || 'dev';
  highlightRuleName.value = ruleName;
  policyInitialTab.value = null;
  activeView.value = 'policy_catalog';
  await nextTick();
  policyInitialTab.value = 'rules';
  await policyStore.fetchPolicies();
}

function handleSelectPolicyMode(mode: string): void {
  policyActiveMode.value = mode;
  highlightRuleName.value = null;
}

async function handleApprove(id: string, comment?: string): Promise<boolean> {
  const logger = getOptionalLogger();
  try {
    const req = comment && comment.trim() !== '' ? { comment: comment.trim() } : undefined;
    const res = await threadStore.approveMessage(id, req);
    if (res.pushed) {
      logger?.success('action', '승인 및 실시간 Push 전달 완료', {
        detail: res.session_id
          ? `대상 세션(${res.session_id})으로 즉시 전달되었습니다.`
          : '대상 세션으로 즉시 전달되었습니다.',
        meta: { message_id: id, session_id: res.session_id, pushed: true },
        toast: true,
      });
    } else if (res.push_reason === 'human_ack_only') {
      logger?.success('action', '최종 보고 확인 완료', {
        detail: '에이전트를 재깨우지 않고 확인 처리했습니다.',
        meta: { message_id: id, push_reason: res.push_reason },
        toast: true,
      });
    } else if (res.push_reason === 'session_paused') {
      logger?.warn('action', '승인 완료 (세션 일시정지 중 — Push 보류)', {
        detail: '대상 세션이 일시정지 상태여서 인박스에만 적재되었습니다.',
        meta: { message_id: id, session_id: res.session_id, push_reason: res.push_reason },
        toast: true,
      });
    } else if (res.buffered) {
      logger?.warn('action', '승인 완료 (오프라인 버퍼 대기)', {
        detail: '대상 모드의 활성 세션이 없어 오프라인 큐에 적재되었습니다.',
        meta: { message_id: id, buffered: true, push_reason: res.push_reason },
        toast: true,
      });
    } else {
      logger?.info('action', '승인 완료 (실시간 Push 미전달)', {
        detail: `대상 세션에 즉시 Push되지 않았습니다 (${res.push_reason ?? 'unknown'}).`,
        meta: {
          message_id: id,
          session_id: res.session_id,
          pushed: false,
          push_reason: res.push_reason,
        },
        toast: true,
      });
    }
    return true;
  } catch (err: unknown) {
    logActionError(err, '승인 처리에 실패했습니다');
    return false;
  }
}

function openApproveModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  approveOpen.value = true;
  void threadStore.fetchApprovePresets();
}

async function handleSubmitApprove(
  id: string,
  comment?: string,
  savePreset?: SaveApprovePresetRequest,
): Promise<void> {
  if (submittingApprove.value) {
    return;
  }
  const logger = getOptionalLogger();
  modalError.value = null;
  submittingApprove.value = true;
  try {
    if (savePreset) {
      try {
        await threadStore.saveApprovePreset(savePreset);
        void threadStore.fetchApprovePresets();
      } catch (err: unknown) {
        const mapped = mapErrorToLog(err, '프리셋 저장에 실패했습니다');
        logger?.warn('action', '프리셋 저장에 실패했습니다 (승인은 계속 진행)', {
          detail: mapped.detail,
          code: mapped.code,
          requestId: mapped.requestId,
          meta: mapped.meta,
          toast: true,
        });
      }
    }
    const ok = await handleApprove(id, comment);
    if (ok) {
      approveOpen.value = false;
    } else {
      modalError.value = threadStore.error ?? '승인 처리에 실패했습니다.';
    }
  } finally {
    submittingApprove.value = false;
  }
}

async function handleSavePresetOnly(req: SaveApprovePresetRequest): Promise<void> {
  if (presetSaving.value) {
    return;
  }
  const logger = getOptionalLogger();
  modalError.value = null;
  presetSaving.value = true;
  try {
    const saved = await threadStore.saveApprovePreset(req);
    await threadStore.fetchApprovePresets();
    logger?.success(
      'action',
      saved.auto_apply
        ? '기본 승인 지시어 프리셋을 저장했습니다'
        : '승인 지시어 프리셋을 저장했습니다',
      {
        detail: `${saved.from_mode} → ${saved.to_mode}`,
        meta: {
          preset_id: saved.id,
          from_mode: saved.from_mode,
          to_mode: saved.to_mode,
          auto_apply: saved.auto_apply,
        },
        toast: true,
      },
    );
  } catch (err: unknown) {
    modalError.value = threadStore.error ?? '프리셋 저장에 실패했습니다.';
    logActionError(err, '프리셋 저장에 실패했습니다');
  } finally {
    presetSaving.value = false;
  }
}

async function handleDeletePreset(id: string): Promise<void> {
  try {
    await threadStore.deleteApprovePreset(id);
  } catch (err: unknown) {
    modalError.value = threadStore.error ?? '프리셋 삭제에 실패했습니다.';
    logActionError(err, '프리셋 삭제에 실패했습니다');
  }
}

function openRejectModal(msg: Message): void {
  modalError.value = null;
  activeTargetMessage.value = msg;
  rejectOpen.value = true;
}

function openDeleteThreadModal(rootId: string): void {
  modalError.value = null;
  deleteTargetType.value = 'thread';
  deleteTargetId.value = rootId;
  deleteTargetSummary.value = threadStore.selectedThread?.subject ?? '';
  deleteConfirmOpen.value = true;
}

function openDeleteMessageModal(msg: Message): void {
  modalError.value = null;
  deleteTargetType.value = 'message';
  deleteTargetId.value = msg.id;
  deleteTargetSummary.value = msg.summary;
  deleteConfirmOpen.value = true;
}

async function handleApproveAndClose(id: string, rootId: string): Promise<void> {
  if (submittingApprove.value) {
    return;
  }
  submittingApprove.value = true;
  try {
    const ok = await handleApprove(id, '');
    if (!ok) {
      return;
    }
    await handleCloseThread(rootId);
  } finally {
    submittingApprove.value = false;
  }
}

async function handleCloseThread(rootId: string): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await threadStore.closeThread(rootId);
    logger?.info('action', '스레드를 종료했습니다', {
      detail: rootId,
      meta: { root_id: rootId },
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '스레드 종료에 실패했습니다');
  }
}

async function handleReopenThread(rootId: string): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await threadStore.reopenThread(rootId);
    logger?.info('action', '스레드를 다시 열었습니다', {
      detail: rootId,
      meta: { root_id: rootId },
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '스레드 재개에 실패했습니다');
  }
}

async function handleConfirmDelete(): Promise<void> {
  const logger = getOptionalLogger();
  modalError.value = null;
  const targetType = deleteTargetType.value;
  const targetId = deleteTargetId.value;
  const targetSummary = deleteTargetSummary.value;
  try {
    if (targetType === 'thread') {
      await threadStore.deleteThread(targetId);
    } else {
      await threadStore.deleteMessage(targetId);
    }
    deleteConfirmOpen.value = false;
    if (threadStore.selectedRootId === null && activeView.value === 'thread_detail') {
      activeView.value = 'thread_list';
    }
    logger?.info(
      'action',
      targetType === 'thread' ? '스레드를 삭제했습니다' : '메시지를 삭제했습니다',
      {
        detail: targetSummary || targetId,
        meta: { target_type: targetType, target_id: targetId },
        toast: true,
      },
    );
  } catch (err: unknown) {
    modalError.value = threadStore.error ?? '삭제 처리에 실패했습니다.';
    logActionError(err, '삭제 처리에 실패했습니다');
  }
}

async function handleSubmitReject(id: string, reason: string): Promise<void> {
  const logger = getOptionalLogger();
  modalError.value = null;
  try {
    const res = await threadStore.rejectMessage(id, { reason });
    rejectOpen.value = false;
    if (res.pushed) {
      logger?.success('action', '반려 및 발신 세션 Push 전달 완료', {
        detail: res.session_id
          ? `발신 세션(${res.session_id})으로 반려 사유가 즉시 전달되었습니다.`
          : '발신 세션으로 반려 사유가 즉시 전달되었습니다.',
        meta: { message_id: id, session_id: res.session_id, pushed: true },
        toast: true,
      });
    } else {
      logger?.info('action', '반려 완료 (발신 세션 Push 미전달)', {
        detail: `발신 세션에 즉시 Push되지 않았습니다 (${res.push_reason ?? 'unknown'}).`,
        meta: {
          message_id: id,
          session_id: res.session_id,
          pushed: false,
          push_reason: res.push_reason,
        },
        toast: true,
      });
    }
  } catch (err: unknown) {
    modalError.value = threadStore.error ?? '반려 처리에 실패했습니다.';
    logActionError(err, '반려 처리에 실패했습니다');
  }
}

async function handleResetViolations(sessionId: string): Promise<void> {
  const logger = getOptionalLogger();
  resettingSession.value = true;
  try {
    await sessionStore.resetViolations(sessionId);
    await threadStore.fetchOverview();
    logger?.success('action', '세션 DENY 횟수를 초기화했습니다', {
      detail: sessionId,
      meta: { session_id: sessionId },
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, 'DENY 횟수 초기화에 실패했습니다');
  } finally {
    resettingSession.value = false;
  }
}

async function handleToggleStrictHitl(): Promise<void> {
  const tp = policyStore.trustPolicy;
  if (!tp || policyStore.savingTrustPolicy) {
    return;
  }
  const logger = getOptionalLogger();
  const nextStrict = !tp.strict_hitl;
  const req: UpdateTrustPolicyRequest = nextStrict
    ? {
        strict_hitl: true,
        default_approval: tp.effective.default_approval,
        auto_approve_rules: [...tp.effective.auto_approve_rules],
        require_manual_if_scope_lock: tp.effective.require_manual_if_scope_lock,
        max_auto_hops: tp.effective.max_auto_hops,
      }
    : {
        strict_hitl: false,
        default_approval: '',
        auto_approve_rules: [],
        require_manual_if_scope_lock: tp.effective.require_manual_if_scope_lock,
        max_auto_hops: tp.effective.max_auto_hops,
      };
  try {
    await policyStore.updateTrustPolicy(req);
    logger?.info(
      'action',
      nextStrict ? 'Strict HITL을 활성화했습니다' : 'Strict HITL을 해제했습니다',
      {
        detail: nextStrict
          ? '모든 핸드오프가 수동 승인 대기로 전환됩니다.'
          : '설정한 자동 승인 규칙이 다시 적용됩니다.',
        toast: true,
      },
    );
  } catch (err: unknown) {
    logActionError(err, 'Strict HITL 전환에 실패했습니다');
  }
}

async function handleUpdateTrustPolicy(req: UpdateTrustPolicyRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await policyStore.updateTrustPolicy(req);
    logger?.success('action', '핸드오프 자동 승인 정책을 저장했습니다', {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '핸드오프 자동 승인 정책 저장에 실패했습니다');
  }
}

async function handleResetTrustPolicyOverride(): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await policyStore.resetTrustPolicyOverride();
    logger?.info('action', 'guard-policy.yaml 기본값으로 복원했습니다', {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '오버라이드 초기화에 실패했습니다');
  }
}

async function handleSaveWorkflow(req: UpdateWorkflowPolicyRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await workflowStore.updateWorkflow(req);
    await Promise.all([
      workflowStore.fetchRevisions(),
      threadStore.fetchOverview(),
      semanticsStore.fetchSemantics(),
    ]);
    logger?.success('action', `워크플로우 가드 v${resp.version} 저장 완료`, { toast: true });
  } catch (err: unknown) {
    logActionError(err, '워크플로우 가드 저장에 실패했습니다');
  }
}

async function handleApplyWorkflowPreset(req: ApplyWorkflowPresetRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await workflowStore.applyPreset(req);
    await Promise.all([
      workflowStore.fetchRevisions(),
      threadStore.fetchOverview(),
      semanticsStore.fetchSemantics(),
    ]);
    logger?.success('action', `워크플로우 프리셋 '${resp.preset_id}' 적용 완료 (v${resp.version})`, {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '워크플로우 프리셋 적용에 실패했습니다');
  }
}

async function handleResetWorkflowToYAML(): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await workflowStore.resetToYAML();
    await Promise.all([
      threadStore.fetchOverview(),
      semanticsStore.fetchSemantics(),
    ]);
    logger?.info('action', '워크플로우 가드를 YAML 기본값으로 복원했습니다', { toast: true });
  } catch (err: unknown) {
    logActionError(err, '워크플로우 YAML 복원에 실패했습니다');
  }
}

async function handleImportWorkflowFromYAML(req?: ImportWorkflowYAMLRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await workflowStore.importFromYAML(req);
    await Promise.all([
      workflowStore.fetchRevisions(),
      threadStore.fetchOverview(),
      semanticsStore.fetchSemantics(),
    ]);
    logger?.success('action', `guard-policy.yaml을 DB v${resp.version}로 불러왔습니다`, {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, 'YAML 불러오기에 실패했습니다');
  }
}

async function handleExportWorkflowYAML(): Promise<void> {
  try {
    await workflowStore.exportYAML();
  } catch (err: unknown) {
    logActionError(err, 'YAML 내보내기에 실패했습니다');
  }
}

async function handleSimulateWorkflow(req: WorkflowSimulateRequest): Promise<void> {
  try {
    await workflowStore.simulate(req);
  } catch (err: unknown) {
    logActionError(err, '시뮬레이션 실행에 실패했습니다');
  }
}

async function handleRollbackWorkflow(req: RollbackWorkflowRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await workflowStore.rollback(req);
    await Promise.all([
      workflowStore.fetchRevisions(),
      threadStore.fetchOverview(),
      semanticsStore.fetchSemantics(),
    ]);
    logger?.success('action', `v${req.version}로 롤백 완료 (활성 v${resp.version})`, {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '워크플로우 롤백에 실패했습니다');
  }
}

async function handleRefreshWorkflowAudits(decision?: string): Promise<void> {
  await workflowStore.fetchAudits(decision ? { decision } : undefined);
}

async function handleRefreshWorkflowRevisions(): Promise<void> {
  await workflowStore.fetchRevisions();
}

async function syncAfterSemanticsChange(): Promise<void> {
  await Promise.all([
    semanticsStore.fetchRevisions(),
    workflowStore.fetchWorkflow(),
    policyStore.fetchTrustPolicy(),
  ]);
}

async function handleSaveSemantics(req: UpdateModeSemanticsRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await semanticsStore.updateSemantics(req);
    await syncAfterSemanticsChange();
    logger?.success('action', `모드 시맨틱 v${resp.version} 저장 완료`, { toast: true });
  } catch (err: unknown) {
    logActionError(err, '모드 시맨틱 저장에 실패했습니다');
  }
}

async function handleApplySemanticsPreset(req: ApplyModeSemanticsPresetRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await semanticsStore.applyPreset(req);
    await syncAfterSemanticsChange();
    logger?.success('action', `모드 시맨틱 프리셋 '${resp.preset_id}' 적용 완료 (v${resp.version})`, {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '모드 시맨틱 프리셋 적용에 실패했습니다');
  }
}

async function handleResetSemanticsToYAML(): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await semanticsStore.resetToYAML();
    await syncAfterSemanticsChange();
    logger?.info('action', '모드 시맨틱을 YAML 기본값으로 복원했습니다', { toast: true });
  } catch (err: unknown) {
    logActionError(err, '모드 시맨틱 YAML 복원에 실패했습니다');
  }
}

async function handleImportSemanticsFromYAML(req?: ImportModeSemanticsYAMLRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await semanticsStore.importFromYAML(req);
    await syncAfterSemanticsChange();
    logger?.success('action', `guard-policy.yaml modes를 DB v${resp.version}로 불러왔습니다`, {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '모드 시맨틱 YAML 불러오기에 실패했습니다');
  }
}

async function handleExportSemanticsYAML(): Promise<void> {
  try {
    await semanticsStore.exportYAML();
  } catch (err: unknown) {
    logActionError(err, '모드 시맨틱 YAML 내보내기에 실패했습니다');
  }
}

async function handlePreviewSemantics(mode: string): Promise<void> {
  try {
    await semanticsStore.fetchPreview(mode);
  } catch (err: unknown) {
    logActionError(err, '프롬프트 미리보기 조회에 실패했습니다');
  }
}

async function handleRollbackSemantics(req: RollbackModeSemanticsRequest): Promise<void> {
  const logger = getOptionalLogger();
  try {
    const resp = await semanticsStore.rollback(req);
    await syncAfterSemanticsChange();
    logger?.success('action', `모드 시맨틱 v${req.version}로 롤백 완료 (활성 v${resp.version})`, {
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '모드 시맨틱 롤백에 실패했습니다');
  }
}

async function handleRefreshSemanticsRevisions(): Promise<void> {
  await semanticsStore.fetchRevisions();
}

async function handleUpdateSessionMode(sessionId: string, mode: string): Promise<void> {
  const logger = getOptionalLogger();
  mutatingSession.value = true;
  try {
    const updated = await sessionStore.updateMode(sessionId, mode);
    logger?.success('action', `세션 모드를 ${updated.mode}로 변경했습니다`, {
      detail: sessionId,
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '세션 모드 변경에 실패했습니다');
  } finally {
    mutatingSession.value = false;
  }
}

async function handleUpdateSessionScope(sessionId: string, paths: string[]): Promise<void> {
  const logger = getOptionalLogger();
  mutatingSession.value = true;
  try {
    const updated = await sessionStore.updateScope(sessionId, paths);
    logger?.success(
      'action',
      updated.manual_scope_lock ? '수동 Scope Lock을 저장했습니다' : 'Scope Lock을 해제했습니다',
      {
        detail: sessionId,
        toast: true,
      },
    );
  } catch (err: unknown) {
    logActionError(err, 'Scope Lock 변경에 실패했습니다');
  } finally {
    mutatingSession.value = false;
  }
}

async function handlePauseSession(sessionId: string, reason?: string): Promise<void> {
  const logger = getOptionalLogger();
  mutatingSession.value = true;
  try {
    await sessionStore.pauseSession(sessionId, reason);
    logger?.warn('action', '세션을 긴급 일시정지했습니다', {
      detail: reason ? `${sessionId} (${reason})` : sessionId,
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '세션 일시정지에 실패했습니다');
  } finally {
    mutatingSession.value = false;
  }
}

async function handleResumeSession(sessionId: string, notify?: boolean): Promise<void> {
  const logger = getOptionalLogger();
  mutatingSession.value = true;
  try {
    const res = await sessionStore.resumeSession(sessionId, notify);
    logger?.success('action', '세션 일시정지를 해제했습니다', {
      detail: res.pushed
        ? `${sessionId} (재개 안내 Push 완료)`
        : sessionId,
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, '세션 재개에 실패했습니다');
  } finally {
    mutatingSession.value = false;
  }
}

function resetVaultScopedUiState(): void {
  approveOpen.value = false;
  rejectOpen.value = false;
  deleteConfirmOpen.value = false;
  terminalDrawerOpen.value = false;
  terminalSessionId.value = null;
  activeTargetMessage.value = null;
  modalError.value = null;
  highlightRuleName.value = null;
  initialFocusStage.value = null;
  promptError.value = null;
  sessionStore.sessionOutputs = {};
  workflowStore.workflow = null;
  workflowStore.revisions = [];
  workflowStore.audits = [];
  workflowStore.recentDenyCount = 0;
  workflowStore.clearSimulation();
  workflowStore.exportedYAML = null;
  workflowStore.error = null;
  semanticsStore.clear();
  if (activeView.value === 'thread_detail' || activeView.value === 'session_detail') {
    activeView.value = 'thread_list';
  }
}

watch(
  () => sessionStore.sessions,
  (nextSessions) => {
    if (activeView.value === 'session_detail' && selectedSession.value) {
      void handleRefreshSessionOutput(selectedSession.value.id);
      return;
    }
    if (
      activeView.value === 'thread_detail' &&
      threadStore.selectedThread &&
      threadStore.selectedThread.thread_status !== 'closed'
    ) {
      const stages = threadStore.selectedThread.pipeline?.stages ?? [];
      const currentStage =
        stages.find((s) => s.is_current) ?? stages[stages.length - 1] ?? null;
      const sid = currentStage?.session_id?.trim();
      if (sid && nextSessions.some((s) => s.id === sid)) {
        void handleRefreshSessionOutput(sid);
      }
    }
  },
);

watch(
  () => vaultStore.activeVaultId,
  (next, prev) => {
    if (prev && next !== prev) {
      resetVaultScopedUiState();
      if (next && activeView.value === 'policy_catalog') {
        void Promise.all([
          workflowStore.fetchWorkflow(),
          workflowStore.fetchRevisions(),
          workflowStore.fetchAudits(),
          semanticsStore.fetchSemantics(),
          semanticsStore.fetchRevisions(),
        ]);
      }
    }
  },
);

async function handleSelectVault(id: string): Promise<void> {
  resetVaultScopedUiState();
  await vaultStore.selectVault(id);
  await Promise.all([
    workflowStore.fetchWorkflow(),
    workflowStore.fetchRevisions(),
    workflowStore.fetchAudits(),
    semanticsStore.fetchSemantics(),
    semanticsStore.fetchRevisions(),
  ]);
}

function handleOpenAddVault(): void {
  vaultModalError.value = null;
  addVaultOpen.value = true;
}

async function handleSubmitAddVault(req: RegisterVaultRequest): Promise<void> {
  if (submittingVault.value) {
    return;
  }
  const logger = getOptionalLogger();
  vaultModalError.value = null;
  submittingVault.value = true;
  try {
    const summary = await vaultStore.registerVault(req);
    addVaultOpen.value = false;
    await handleSelectVault(summary.id);
    logger?.success('action', '프로젝트 Vault를 추가했습니다', {
      detail: `${summary.name} (${summary.path})`,
      toast: true,
    });
  } catch (err: unknown) {
    vaultModalError.value = vaultStore.error ?? 'Vault 등록에 실패했습니다.';
    logActionError(err, 'Vault 등록에 실패했습니다');
  } finally {
    submittingVault.value = false;
  }
}

async function handleUpdateVault(id: string, req: UpdateVaultRequest): Promise<void> {
  try {
    await vaultStore.updateVault(id, req);
  } catch (err: unknown) {
    logActionError(err, 'Vault 정보 수정에 실패했습니다');
  }
}

async function handleUnregisterVault(id: string): Promise<void> {
  const logger = getOptionalLogger();
  try {
    await vaultStore.unregisterVault(id);
    logger?.info('action', 'Vault를 목록에서 제거했습니다', {
      detail: '로컬 프로젝트 파일은 변경되지 않았습니다.',
      toast: true,
    });
  } catch (err: unknown) {
    logActionError(err, 'Vault 제거에 실패했습니다');
  }
}

onMounted(async () => {
  await vaultStore.fetchVaults();
  void Promise.all([
    threadStore.fetchOverview(),
    threadStore.fetchThreads(),
    threadStore.fetchApprovePresets(),
    sessionStore.fetchSessions(),
    policyStore.fetchPolicies(),
    policyStore.fetchTrustPolicy(),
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
    :log-count="logStore.logs.length"
    :unread-alert-count="logStore.unreadAlertCount"
    :vaults="vaultStore.vaults"
    :active-vault-id="vaultStore.activeVaultId"
    :other-vaults-pending-count="vaultStore.otherVaultsPendingCount"
    :trust-policy="policyStore.trustPolicy"
    :toggling-strict-hitl="policyStore.savingTrustPolicy"
    :theme="theme"
    @request-notification="handleRequestNotification"
    @toggle-log-drawer="logStore.toggleDrawer"
    @jump-pending="handleJumpPending"
    @jump-workflow="handleJumpWorkflow"
    @toggle-strict-hitl="handleToggleStrictHitl"
    @toggle-theme="handleToggleTheme"
    @select-vault="handleSelectVault"
    @open-add-vault="handleOpenAddVault"
    @update-vault="handleUpdateVault"
    @unregister-vault="handleUnregisterVault"
  >
    <template #sidebar>
      <SidebarPane
        :overview="threadStore.overview"
        :active-view="activeView"
        :box-filter="threadStore.boxFilter"
        :selected-session-id="sessionStore.selectedSessionId"
        :sessions="sessionStore.sessions"
        :policy-rule-count="policyStore.policies?.rules.length"
        @select-box="handleSelectBox"
        @select-session-overview="handleSelectSessionOverview"
        @select-session="handleSelectSession"
        @select-policies="handleSelectPolicies"
        @open-terminal="handleOpenTerminal"
      />
    </template>

    <template #main>
      <SessionDetailPane
        v-if="activeView === 'session_detail'"
        :session="selectedSession"
        :loading="sessionStore.loading"
        :resetting="resettingSession"
        :mutating="mutatingSession"
        :available-modes="availableModes"
        :error="sessionStore.error"
        back-label="전체 세션"
        :session-output="selectedSession ? (sessionStore.sessionOutputs[selectedSession.id] ?? null) : null"
        :session-output-loading="selectedSession !== null && sessionOutputLoadingId === selectedSession.id"
        :sending-prompt="selectedSession !== null && sendingPromptSessionId === selectedSession.id"
        @back="handleBackFromSession"
        @reset-violations="handleResetViolations"
        @update-mode="handleUpdateSessionMode"
        @update-scope="handleUpdateSessionScope"
        @pause-session="handlePauseSession"
        @resume-session="handleResumeSession"
        @open-thread="handleSelectThread"
        @open-policy-rule="handleOpenPolicyRule"
        @refresh-output="handleRefreshSessionOutput"
        @send-prompt="handleSendSessionPrompt"
        @open-terminal="handleOpenTerminal"
      />
      <SessionListPane
        v-else-if="activeView === 'session_list'"
        :sessions="sessionStore.sessions"
        :loading="sessionStore.loading"
        @select-session="handleSelectSession"
      />
      <PolicyCatalogPane
        v-else-if="activeView === 'policy_catalog'"
        :policies="policyStore.policies"
        :trust-policy="policyStore.trustPolicy"
        :saving-trust-policy="policyStore.savingTrustPolicy"
        :workflow="workflowStore.workflow"
        :workflow-revisions="workflowStore.revisions"
        :workflow-audits="workflowStore.audits"
        :workflow-simulation="workflowStore.simulationResult"
        :workflow-exported-y-a-m-l="workflowStore.exportedYAML"
        :workflow-loading="workflowStore.loading"
        :workflow-saving="workflowStore.saving"
        :workflow-simulating="workflowStore.simulating"
        :workflow-error="workflowStore.error"
        :semantics="semanticsStore.semantics"
        :semantics-revisions="semanticsStore.revisions"
        :semantics-preview="semanticsStore.preview"
        :semantics-exported-y-a-m-l="semanticsStore.exportedYAML"
        :semantics-loading="semanticsStore.loading"
        :semantics-saving="semanticsStore.saving"
        :semantics-previewing="semanticsStore.previewing"
        :semantics-error="semanticsStore.error"
        :threads="threadStore.threads"
        :initial-focus-section="policyInitialTab"
        :active-mode="policyActiveMode"
        :highlight-rule-name="highlightRuleName"
        :loading="policyStore.loading"
        :error="policyStore.error"
        :label-modes="availableModes"
        @select-mode="handleSelectPolicyMode"
        @update-trust-policy="handleUpdateTrustPolicy"
        @reset-trust-policy-override="handleResetTrustPolicyOverride"
        @save-workflow="handleSaveWorkflow"
        @apply-workflow-preset="handleApplyWorkflowPreset"
        @reset-workflow-to-y-a-m-l="handleResetWorkflowToYAML"
        @import-workflow-from-y-a-m-l="handleImportWorkflowFromYAML"
        @export-workflow-y-a-m-l="handleExportWorkflowYAML"
        @simulate-workflow="handleSimulateWorkflow"
        @rollback-workflow="handleRollbackWorkflow"
        @refresh-workflow-audits="handleRefreshWorkflowAudits"
        @refresh-workflow-revisions="handleRefreshWorkflowRevisions"
        @save-semantics="handleSaveSemantics"
        @apply-semantics-preset="handleApplySemanticsPreset"
        @reset-semantics-to-y-a-m-l="handleResetSemanticsToYAML"
        @import-semantics-from-y-a-m-l="handleImportSemanticsFromYAML"
        @export-semantics-y-a-m-l="handleExportSemanticsYAML"
        @preview-semantics="handlePreviewSemantics"
        @rollback-semantics="handleRollbackSemantics"
        @refresh-semantics-revisions="handleRefreshSemanticsRevisions"
      />
      <ThreadDetailPane
        v-else-if="activeView === 'thread_detail'"
        :thread="threadStore.selectedThread"
        :loading="threadStore.loading"
        :action-pending-id="threadStore.actionPendingId"
        :error="threadStore.error"
        :sessions="sessionStore.sessions"
        :presets="threadStore.approvePresets"
        :back-label="currentListTitle"
        :prev-root-id="prevRootId"
        :next-root-id="nextRootId"
        :initial-focus-stage="initialFocusStage"
        :session-outputs="sessionStore.sessionOutputs"
        :session-output-loading-id="sessionOutputLoadingId"
        :sending-prompt-session-id="sendingPromptSessionId"
        :prompt-error="promptError"
        :load-file-diff="threadStore.fetchGitFileDiff"
        @back="handleBackFromThread"
        @navigate="handleSelectThread"
        @approve="handleSubmitApprove"
        @approve-and-close="handleApproveAndClose"
        @manage-presets="openApproveModal"
        @reject="openRejectModal"
        @close-thread="handleCloseThread"
        @reopen-thread="handleReopenThread"
        @delete-thread="openDeleteThreadModal"
        @delete-message="openDeleteMessageModal"
        @open-file="fileStore.openFile"
        @open-session="handleSelectSession"
        @open-policy-rule="handleOpenPolicyRule"
        @refresh-session-output="handleRefreshSessionOutput"
        @send-session-prompt="handleSendSessionPrompt"
        @pause-session="handlePauseSession"
        @open-terminal="handleOpenTerminal"
      />
      <ThreadListPane
        v-else
        :view-title="currentListTitle"
        :threads="threadStore.threads"
        :loading="threadStore.loading"
        :mode-filter="threadStore.modeFilter"
        :label-modes="availableModes"
        :selected-root-id="threadStore.selectedRootId"
        @select-thread="handleSelectThread"
        @select-mode-filter="handleSelectModeFilter"
      />
    </template>
  </AppShell>

  <ApproveModal
    :open="approveOpen"
    :target-message="activeTargetMessage"
    :sessions="sessionStore.sessions"
    :presets="threadStore.approvePresets"
    :submitting="
      submittingApprove ||
        (activeTargetMessage !== null && threadStore.actionPendingId === activeTargetMessage.id)
    "
    :saving-preset="presetSaving"
    :submit-error="modalError"
    @close="approveOpen = false"
    @save-preset="handleSavePresetOnly"
    @submit-approve="handleSubmitApprove"
    @delete-preset="handleDeletePreset"
  />

  <RejectModal
    :open="rejectOpen"
    mode="reject"
    :target-message="activeTargetMessage"
    :submitting="
      activeTargetMessage !== null && threadStore.actionPendingId === activeTargetMessage.id
    "
    :submit-error="modalError"
    @close="rejectOpen = false"
    @submit-reject="handleSubmitReject"
  />

  <ConfirmDeleteModal
    :open="deleteConfirmOpen"
    :target-type="deleteTargetType"
    :target-id="deleteTargetId"
    :target-summary="deleteTargetSummary"
    :submitting="deleteTargetId !== '' && threadStore.actionPendingId === deleteTargetId"
    :submit-error="modalError"
    @close="deleteConfirmOpen = false"
    @confirm="handleConfirmDelete"
  />

  <FilePreviewDrawer
    :open="fileStore.isOpen"
    :path="fileStore.currentPath"
    :file="fileStore.file"
    :loading="fileStore.loading"
    :error="fileStore.error"
    @close="fileStore.close"
  />

  <EventLogDrawer
    :open="logStore.drawerOpen"
    :logs="logStore.filteredLogs"
    :total-count="logStore.logs.length"
    :level-filter="logStore.levelFilter"
    :category-filter="logStore.categoryFilter"
    @close="logStore.closeDrawer"
    @clear="logStore.clearLogs"
    @select-level-filter="logStore.setLevelFilter"
    @select-category-filter="logStore.setCategoryFilter"
  />

  <ToastContainer
    :toasts="logStore.toasts"
    @dismiss="logStore.dismissToast"
  />

  <AddVaultModal
    :open="addVaultOpen"
    :submitting="submittingVault"
    :submit-error="vaultModalError"
    @close="addVaultOpen = false"
    @submit="handleSubmitAddVault"
  />

  <TerminalDrawer
    :open="terminalDrawerOpen"
    :session-id="terminalSessionId"
    :sessions="sessionStore.sessions"
    :vault-id="vaultStore.activeVaultId"
    :theme="theme"
    @close="handleCloseTerminal"
    @select-session="handleSelectTerminalSession"
    @open-session-detail="handleOpenSessionDetailFromTerminal"
  />
</template>
