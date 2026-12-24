// PLAN-owned UI Component contracts for guard-web frontend.
// DEV/TEST read-only.
//
// Components MUST consume these Props/Emits interfaces directly via
// defineProps<...>() / defineEmits<...>() rather than redefining shadow
// interfaces inside .vue files.

import type { SSEConnectionState } from './api';
import type { LogCategoryFilter, LogEntry, LogLevelFilter } from './logging';
import type {
  ApplyModeSemanticsPresetRequest,
  ApplyWorkflowPresetRequest,
  ApprovePreset,
  AttentionLevel,
  ChangeAuditSummary,
  GitDiffStat,
  GitFileDiffResponse,
  ImportModeSemanticsYAMLRequest,
  ImportWorkflowYAMLRequest,
  Message,
  ModeSemanticsExportResponse,
  ModeSemanticsPreviewResponse,
  ModeSemanticsResponse,
  ModeSemanticsRevisionView,
  OverviewResponse,
  PipelineStageNode,
  RegisterVaultRequest,
  RollbackModeSemanticsRequest,
  RollbackWorkflowRequest,
  SaveApprovePresetRequest,
  SessionEvent,
  SessionOutputResponse,
  SessionView,
  ThreadBoxFilter,
  ThreadDetailResponse,
  ThreadGateStatusResponse,
  ThreadStatus,
  ThreadSummary,
  TrustPolicyResponse,
  UpdateModeSemanticsRequest,
  UpdateTrustPolicyRequest,
  UpdateVaultRequest,
  UpdateWorkflowPolicyRequest,
  VaultSummary,
  WorkflowAuditView,
  WorkflowExportResponse,
  WorkflowPolicyResponse,
  WorkflowRevisionView,
  WorkflowSimulateRequest,
  WorkflowSimulateResponse,
  WorkspacePoliciesResponse,
} from './schema';
import type { ToastItem } from './store';

export type LabelMode = 'plan' | 'dev' | 'test' | 'review';

export type ThemeMode = 'light' | 'dark';

export type PolicyCatalogTab = 'workflow' | 'semantics' | 'trust' | 'rules';

export type MainViewMode =
  | 'thread_list'
  | 'thread_detail'
  | 'session_list'
  | 'session_detail'
  | 'policy_catalog';

export const DEFAULT_LABEL_MODES: readonly LabelMode[] = [
  'plan',
  'dev',
  'test',
  'review',
] as const;

export interface SidebarBoxItem {
  id: ThreadBoxFilter;
  label: string;
}

export interface SidebarPaneProps {
  overview: OverviewResponse | null;
  activeView: MainViewMode;
  boxFilter: ThreadBoxFilter;
  selectedSessionId: string | null;
  sessions: SessionView[];
  policyRuleCount?: number;
}

export interface SidebarPaneEmits {
  selectBox: [box: ThreadBoxFilter];
  selectSessionOverview: [];
  selectSession: [sessionId: string];
  selectPolicies: [];
  openTerminal: [sessionId: string];
}

export interface ThreadListPaneProps {
  viewTitle: string;
  threads: ThreadSummary[];
  loading: boolean;
  modeFilter: string;
  labelModes?: readonly string[];
  selectedRootId?: string | null;
}

export interface ThreadListPaneEmits {
  /** focusStage accepts a step_id (AG-21, e.g. "step-4") or legacy mode name. */
  selectThread: [rootId: string, focusStage?: string];
  selectModeFilter: [mode: string];
}

export interface PipelineGraphProps {
  stages: PipelineStageNode[];
  focusedStage?: string | null;
  focusedStepId?: string | null;
  totalSteps?: number;
  maxVisibleSteps?: number;
  attentionLevel?: AttentionLevel;
  compact?: boolean;
  interactive?: boolean;
}

export interface PipelineGraphEmits {
  selectStage: [stageKey: string];
  expandTrail: [];
}

export interface DecisionSummaryCardProps {
  thread: ThreadDetailResponse;
  targetMessage: Message;
  extraPendingCount?: number;
  sessions: SessionView[];
  presets: ApprovePreset[];
  actionPendingId: string | null;
  /** Compact action-bar mode integrated above the StageInspector Left/Right I/O view (AG-22). */
  compact?: boolean;
}

export interface DecisionSummaryCardEmits {
  approve: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest];
  approveAndClose: [id: string, rootId: string];
  reject: [message: Message];
  managePresets: [message: Message];
  openFile: [path: string];
  openSession: [sessionId: string];
}

export interface StageInspectorProps {
  stage: PipelineStageNode;
  threadStatus: ThreadStatus;
  prevStage?: PipelineStageNode | null;
  threadSubject?: string;
  gitDiff?: GitDiffStat | null;
  boundSession?: SessionView | null;
  sessionOutput?: SessionOutputResponse | null;
  sessionOutputLoading?: boolean;
  sendingPrompt?: boolean;
  promptError?: string | null;
}

export interface StageInspectorEmits {
  openFile: [path: string];
  openPolicyRule: [mode: string, ruleName: string];
  openSession: [sessionId: string];
  refreshOutput: [sessionId: string];
  sendPrompt: [sessionId: string, text: string];
  pauseSession: [sessionId: string];
  openTerminal: [sessionId: string];
}

export interface SessionEventAccordionProps {
  events: SessionEvent[];
  sessionMode: string;
}

export interface SessionEventAccordionEmits {
  openPolicyRule: [mode: string, ruleName: string];
}

export interface GitDiffPanelProps {
  diff: GitDiffStat;
  audit?: ChangeAuditSummary | null;
  loadFileDiff?: (path: string, baseRef?: string) => Promise<GitFileDiffResponse>;
}

export interface GitDiffPanelEmits {
  openFile: [path: string];
}

export interface ThreadDetailPaneProps {
  thread: ThreadDetailResponse | null;
  loading: boolean;
  actionPendingId: string | null;
  error: string | null;
  sessions: SessionView[];
  presets: ApprovePreset[];
  backLabel?: string;
  prevRootId?: string | null;
  nextRootId?: string | null;
  /** Accepts a step_id (AG-21, e.g. "step-4") or legacy mode name. */
  initialFocusStage?: string | null;
  sessionOutputs?: Record<string, SessionOutputResponse>;
  sessionOutputLoadingId?: string | null;
  sendingPromptSessionId?: string | null;
  promptError?: string | null;
  loadFileDiff?: (path: string, baseRef?: string) => Promise<GitFileDiffResponse>;
}

export interface ThreadDetailPaneEmits {
  back: [];
  navigate: [rootId: string];
  approve: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest];
  approveAndClose: [id: string, rootId: string];
  managePresets: [message: Message];
  reject: [message: Message];
  closeThread: [rootId: string];
  reopenThread: [rootId: string];
  deleteThread: [rootId: string];
  deleteMessage: [message: Message];
  openFile: [path: string];
  openSession: [sessionId: string];
  openPolicyRule: [mode: string, ruleName: string];
  refreshSessionOutput: [sessionId: string];
  sendSessionPrompt: [sessionId: string, text: string];
  pauseSession: [sessionId: string];
  openTerminal: [sessionId: string];
}

export interface ApproveModalProps {
  open: boolean;
  targetMessage: Message | null;
  sessions: SessionView[];
  presets: ApprovePreset[];
  submitting: boolean;
  savingPreset?: boolean;
  submitError?: string | null;
}

export interface ApproveModalEmits {
  close: [];
  savePreset: [req: SaveApprovePresetRequest];
  submitApprove: [id: string, comment?: string, savePreset?: SaveApprovePresetRequest];
  deletePreset: [id: string];
}

export interface SessionListPaneProps {
  sessions: SessionView[];
  loading: boolean;
}

export interface SessionListPaneEmits {
  selectSession: [sessionId: string];
}

export interface SessionDetailPaneProps {
  session: SessionView | null;
  loading: boolean;
  resetting?: boolean;
  mutating?: boolean;
  availableModes?: readonly string[];
  error: string | null;
  backLabel?: string;
  sessionOutput?: SessionOutputResponse | null;
  sessionOutputLoading?: boolean;
  sendingPrompt?: boolean;
}

export interface SessionDetailPaneEmits {
  back: [];
  resetViolations: [sessionId: string];
  updateMode: [sessionId: string, mode: string];
  updateScope: [sessionId: string, paths: string[]];
  pauseSession: [sessionId: string, reason?: string];
  resumeSession: [sessionId: string, notify?: boolean];
  openThread: [rootId: string];
  openPolicyRule: [mode: string, ruleName: string];
  refreshOutput: [sessionId: string];
  sendPrompt: [sessionId: string, text: string];
  openTerminal: [sessionId: string];
}

export interface TerminalDrawerProps {
  open: boolean;
  sessionId: string | null;
  sessions: SessionView[];
  vaultId?: string | null;
  theme?: ThemeMode;
}

export interface TerminalDrawerEmits {
  close: [];
  selectSession: [sessionId: string];
  openSessionDetail: [sessionId: string];
}

export interface WorkflowGateStripProps {
  workflowGates: ThreadGateStatusResponse | null | undefined;
}

export interface WorkflowGuardPaneProps {
  workflow: WorkflowPolicyResponse | null;
  revisions: WorkflowRevisionView[];
  audits: WorkflowAuditView[];
  simulationResult?: WorkflowSimulateResponse | null;
  exportedYAML?: WorkflowExportResponse | null;
  threads?: ThreadSummary[];
  loading?: boolean;
  saving?: boolean;
  simulating?: boolean;
  error?: string | null;
}

export interface WorkflowGuardPaneEmits {
  saveWorkflow: [req: UpdateWorkflowPolicyRequest];
  applyPreset: [req: ApplyWorkflowPresetRequest];
  resetWorkflowToYAML: [];
  importWorkflowFromYAML: [req?: ImportWorkflowYAMLRequest];
  exportWorkflowYAML: [];
  simulateWorkflow: [req: WorkflowSimulateRequest];
  rollbackWorkflow: [req: RollbackWorkflowRequest];
  refreshAudits: [decision?: string];
  refreshRevisions: [];
}

export interface ModeSemanticsPaneProps {
  semantics: ModeSemanticsResponse | null;
  revisions: ModeSemanticsRevisionView[];
  preview?: ModeSemanticsPreviewResponse | null;
  exportedYAML?: ModeSemanticsExportResponse | null;
  loading?: boolean;
  saving?: boolean;
  previewing?: boolean;
  error?: string | null;
}

export interface ModeSemanticsPaneEmits {
  saveSemantics: [req: UpdateModeSemanticsRequest];
  applyPreset: [req: ApplyModeSemanticsPresetRequest];
  resetSemanticsToYAML: [];
  importSemanticsFromYAML: [req?: ImportModeSemanticsYAMLRequest];
  exportSemanticsYAML: [];
  previewSemantics: [mode: string];
  rollbackSemantics: [req: RollbackModeSemanticsRequest];
  refreshRevisions: [];
}

export interface PolicyCatalogPaneProps {
  policies: WorkspacePoliciesResponse | null;
  trustPolicy?: TrustPolicyResponse | null;
  savingTrustPolicy?: boolean;
  workflow?: WorkflowPolicyResponse | null;
  workflowRevisions?: WorkflowRevisionView[];
  workflowAudits?: WorkflowAuditView[];
  workflowSimulation?: WorkflowSimulateResponse | null;
  workflowExportedYAML?: WorkflowExportResponse | null;
  workflowLoading?: boolean;
  workflowSaving?: boolean;
  workflowSimulating?: boolean;
  workflowError?: string | null;
  semantics?: ModeSemanticsResponse | null;
  semanticsRevisions?: ModeSemanticsRevisionView[];
  semanticsPreview?: ModeSemanticsPreviewResponse | null;
  semanticsExportedYAML?: ModeSemanticsExportResponse | null;
  semanticsLoading?: boolean;
  semanticsSaving?: boolean;
  semanticsPreviewing?: boolean;
  semanticsError?: string | null;
  threads?: ThreadSummary[];
  initialFocusSection?: PolicyCatalogTab | null;
  activeMode: string;
  highlightRuleName?: string | null;
  loading: boolean;
  error: string | null;
  labelModes?: readonly string[];
}

export interface PolicyCatalogPaneEmits {
  selectMode: [mode: string];
  updateTrustPolicy: [req: UpdateTrustPolicyRequest];
  resetTrustPolicyOverride: [];
  saveWorkflow: [req: UpdateWorkflowPolicyRequest];
  applyWorkflowPreset: [req: ApplyWorkflowPresetRequest];
  resetWorkflowToYAML: [];
  importWorkflowFromYAML: [req?: ImportWorkflowYAMLRequest];
  exportWorkflowYAML: [];
  simulateWorkflow: [req: WorkflowSimulateRequest];
  rollbackWorkflow: [req: RollbackWorkflowRequest];
  refreshWorkflowAudits: [decision?: string];
  refreshWorkflowRevisions: [];
  saveSemantics: [req: UpdateModeSemanticsRequest];
  applySemanticsPreset: [req: ApplyModeSemanticsPresetRequest];
  resetSemanticsToYAML: [];
  importSemanticsFromYAML: [req?: ImportModeSemanticsYAMLRequest];
  exportSemanticsYAML: [];
  previewSemantics: [mode: string];
  rollbackSemantics: [req: RollbackModeSemanticsRequest];
  refreshSemanticsRevisions: [];
}

export interface AppShellProps {
  overview: OverviewResponse | null;
  connectionState: SSEConnectionState;
  notificationPermission: string;
  logCount?: number;
  unreadAlertCount?: number;
  vaults?: VaultSummary[];
  activeVaultId?: string | null;
  otherVaultsPendingCount?: number;
  trustPolicy?: TrustPolicyResponse | null;
  togglingStrictHitl?: boolean;
  theme?: ThemeMode;
}

export interface AppShellEmits {
  requestNotification: [];
  toggleLogDrawer: [];
  jumpPending: [];
  jumpWorkflow: [];
  toggleStrictHitl: [];
  toggleTheme: [];
  selectVault: [id: string];
  openAddVault: [];
  updateVault: [id: string, req: UpdateVaultRequest];
  unregisterVault: [id: string];
}

export interface VaultSwitcherProps {
  vaults: VaultSummary[];
  activeVaultId: string | null;
  fallbackWorkspaceRoot?: string | null;
  otherVaultsPendingCount?: number;
}

export interface VaultSwitcherEmits {
  selectVault: [id: string];
  openAddVault: [];
  updateVault: [id: string, req: UpdateVaultRequest];
  unregisterVault: [id: string];
}

export interface AddVaultModalProps {
  open: boolean;
  submitting: boolean;
  submitError?: string | null;
}

export interface AddVaultModalEmits {
  close: [];
  submit: [req: RegisterVaultRequest];
}

export interface ToastContainerProps {
  toasts: ToastItem[];
}

export interface ToastContainerEmits {
  dismiss: [id: string];
}

export interface EventLogDrawerProps {
  open: boolean;
  logs: LogEntry[];
  totalCount: number;
  levelFilter: LogLevelFilter;
  categoryFilter: LogCategoryFilter;
}

export interface EventLogDrawerEmits {
  close: [];
  clear: [];
  selectLevelFilter: [filter: LogLevelFilter];
  selectCategoryFilter: [filter: LogCategoryFilter];
}
