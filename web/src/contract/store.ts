// PLAN-owned Store contracts for guard-web frontend (Pinia Setup Stores).
// DEV/TEST read-only.

import type { ApiClient, EventStreamClient, SSEConnectionState } from './api';
import type {
  FrontendLogger,
  LogCategory,
  LogCategoryFilter,
  LogEntry,
  LogLevel,
  LogLevelFilter,
} from './logging';
import type {
  ApplyModeSemanticsPresetRequest,
  ApplyWorkflowPresetRequest,
  ApproveMessageRequest,
  ApproveMessageResponse,
  ApprovePreset,
  DeleteResponse,
  FileContentResponse,
  GitFileDiffResponse,
  ImportModeSemanticsYAMLRequest,
  ImportWorkflowYAMLRequest,
  Message,
  ModeSemanticsExportResponse,
  ModeSemanticsPreviewResponse,
  ModeSemanticsResponse,
  ModeSemanticsRevisionView,
  OverviewResponse,
  RegisterVaultRequest,
  RejectMessageRequest,
  RejectMessageResponse,
  ResetViolationsResponse,
  ResumeSessionResponse,
  RollbackModeSemanticsRequest,
  RollbackWorkflowRequest,
  SaveApprovePresetRequest,
  SendMessageRequest,
  SendSessionPromptResponse,
  SessionOutputResponse,
  SessionView,
  ThreadBoxFilter,
  ThreadDetailResponse,
  ThreadStateResponse,
  ThreadSummary,
  TrustPolicyResponse,
  UpdateModeSemanticsRequest,
  UpdateTrustPolicyRequest,
  UpdateVaultRequest,
  UpdateWorkflowPolicyRequest,
  VaultListResponse,
  VaultSummary,
  WorkflowAuditView,
  WorkflowExportResponse,
  WorkflowPolicyResponse,
  WorkflowRevisionView,
  WorkflowSimulateRequest,
  WorkflowSimulateResponse,
  WorkspacePoliciesResponse,
} from './schema';

export interface StoreDependencies {
  api: ApiClient;
  events: EventStreamClient;
  logger?: FrontendLogger;
}

export interface ThreadStoreContract {
  overview: OverviewResponse | null;
  threads: ThreadSummary[];
  selectedRootId: string | null;
  selectedThread: ThreadDetailResponse | null;
  boxFilter: ThreadBoxFilter;
  modeFilter: string;
  approvePresets: ApprovePreset[];
  loading: boolean;
  actionPendingId: string | null;
  error: string | null;

  fetchOverview(): Promise<void>;
  fetchThreads(): Promise<void>;
  selectThread(rootId: string): Promise<void>;
  clearSelection(): void;
  setBoxFilter(box: ThreadBoxFilter): Promise<void>;
  setModeFilter(mode: string): Promise<void>;
  sendMessage(req: SendMessageRequest): Promise<Message>;
  approveMessage(id: string, req?: ApproveMessageRequest): Promise<ApproveMessageResponse>;
  rejectMessage(id: string, req: RejectMessageRequest): Promise<RejectMessageResponse>;
  fetchApprovePresets(): Promise<void>;
  saveApprovePreset(req: SaveApprovePresetRequest): Promise<ApprovePreset>;
  deleteApprovePreset(id: string): Promise<DeleteResponse>;
  closeThread(rootId: string): Promise<ThreadStateResponse>;
  reopenThread(rootId: string): Promise<ThreadStateResponse>;
  deleteThread(rootId: string): Promise<DeleteResponse>;
  deleteMessage(id: string): Promise<DeleteResponse>;
  fetchGitFileDiff(path: string, baseRef?: string): Promise<GitFileDiffResponse>;
}

export interface SessionStoreContract {
  sessions: SessionView[];
  selectedSessionId: string | null;
  sessionOutputs: Record<string, SessionOutputResponse>;
  loading: boolean;
  error: string | null;

  fetchSessions(): Promise<void>;
  selectSession(sessionId: string): Promise<void>;
  clearSelection(): void;
  resetViolations(sessionId: string): Promise<ResetViolationsResponse>;
  updateMode(sessionId: string, mode: string): Promise<SessionView>;
  updateScope(sessionId: string, paths: string[]): Promise<SessionView>;
  pauseSession(sessionId: string, reason?: string): Promise<SessionView>;
  resumeSession(sessionId: string, notify?: boolean): Promise<ResumeSessionResponse>;
  fetchSessionOutput(sessionId: string, lines?: number): Promise<SessionOutputResponse>;
  sendSessionPrompt(sessionId: string, text: string): Promise<SendSessionPromptResponse>;
}

export interface PolicyStoreContract {
  policies: WorkspacePoliciesResponse | null;
  trustPolicy: TrustPolicyResponse | null;
  loading: boolean;
  savingTrustPolicy: boolean;
  error: string | null;

  fetchPolicies(): Promise<void>;
  fetchTrustPolicy(): Promise<void>;
  updateTrustPolicy(req: UpdateTrustPolicyRequest): Promise<TrustPolicyResponse>;
  resetTrustPolicyOverride(): Promise<TrustPolicyResponse>;
}

export interface WorkflowStoreContract {
  workflow: WorkflowPolicyResponse | null;
  revisions: WorkflowRevisionView[];
  audits: WorkflowAuditView[];
  recentDenyCount: number;
  simulationResult: WorkflowSimulateResponse | null;
  exportedYAML: WorkflowExportResponse | null;
  loading: boolean;
  saving: boolean;
  simulating: boolean;
  error: string | null;

  fetchWorkflow(): Promise<void>;
  updateWorkflow(req: UpdateWorkflowPolicyRequest): Promise<WorkflowPolicyResponse>;
  applyPreset(req: ApplyWorkflowPresetRequest): Promise<WorkflowPolicyResponse>;
  resetToYAML(): Promise<WorkflowPolicyResponse>;
  importFromYAML(req?: ImportWorkflowYAMLRequest): Promise<WorkflowPolicyResponse>;
  exportYAML(): Promise<WorkflowExportResponse>;
  simulate(req: WorkflowSimulateRequest): Promise<WorkflowSimulateResponse>;
  fetchRevisions(limit?: number): Promise<void>;
  rollback(req: RollbackWorkflowRequest): Promise<WorkflowPolicyResponse>;
  fetchAudits(params?: { decision?: string; limit?: number }): Promise<void>;
  clearSimulation(): void;
}

export interface SemanticsStoreContract {
  semantics: ModeSemanticsResponse | null;
  revisions: ModeSemanticsRevisionView[];
  preview: ModeSemanticsPreviewResponse | null;
  exportedYAML: ModeSemanticsExportResponse | null;
  loading: boolean;
  saving: boolean;
  previewing: boolean;
  error: string | null;

  fetchSemantics(): Promise<void>;
  updateSemantics(req: UpdateModeSemanticsRequest): Promise<ModeSemanticsResponse>;
  applyPreset(req: ApplyModeSemanticsPresetRequest): Promise<ModeSemanticsResponse>;
  resetToYAML(): Promise<ModeSemanticsResponse>;
  importFromYAML(req?: ImportModeSemanticsYAMLRequest): Promise<ModeSemanticsResponse>;
  exportYAML(): Promise<ModeSemanticsExportResponse>;
  fetchPreview(mode: string): Promise<ModeSemanticsPreviewResponse>;
  fetchRevisions(limit?: number): Promise<void>;
  rollback(req: RollbackModeSemanticsRequest): Promise<ModeSemanticsResponse>;
  clear(): void;
}

export interface FileStoreContract {
  isOpen: boolean;
  currentPath: string | null;
  file: FileContentResponse | null;
  loading: boolean;
  error: string | null;

  openFile(path: string): Promise<void>;
  close(): void;
}

export interface EventSyncContract {
  connectionState: SSEConnectionState;
  start(): void;
  stop(): void;
  restart(): void;
}

export interface VaultStoreContract {
  vaults: VaultSummary[];
  activeVaultId: string | null;
  defaultVaultId: string | null;
  activeVault: VaultSummary | null;
  otherVaultsPendingCount: number;
  loading: boolean;
  error: string | null;

  fetchVaults(): Promise<void>;
  selectVault(id: string): Promise<void>;
  registerVault(req: RegisterVaultRequest): Promise<VaultSummary>;
  updateVault(id: string, req: UpdateVaultRequest): Promise<VaultSummary>;
  unregisterVault(id: string): Promise<DeleteResponse>;
  applyVaultsSnapshot(data: VaultListResponse): void;
}

export interface ToastItem {
  id: string;
  logId: string;
  level: LogLevel;
  category: LogCategory;
  title: string;
  detail?: string;
  createdAt: string;
  dedupeKey?: string;
}

export interface LogStoreContract {
  logs: LogEntry[];
  toasts: ToastItem[];
  drawerOpen: boolean;
  levelFilter: LogLevelFilter;
  categoryFilter: LogCategoryFilter;
  unreadAlertCount: number;
  filteredLogs: LogEntry[];

  attachToLogger(logger: FrontendLogger): () => void;
  dismissToast(id: string): void;
  clearToasts(): void;
  clearLogs(): void;
  setLevelFilter(filter: LogLevelFilter): void;
  setCategoryFilter(filter: LogCategoryFilter): void;
  openDrawer(): void;
  closeDrawer(): void;
  toggleDrawer(): void;
}
