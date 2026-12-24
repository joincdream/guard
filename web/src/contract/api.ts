// PLAN-owned Transport/API client interfaces for guard-web frontend.
// DEV/TEST read-only.

import type {
  ApplyModeSemanticsPresetRequest,
  ApplyWorkflowPresetRequest,
  ApproveMessageRequest,
  ApproveMessageResponse,
  ApprovePreset,
  ApprovePresetListResponse,
  ApprovalRequiredEventData,
  DeleteResponse,
  ErrorCode,
  FileContentResponse,
  GitFileDiffResponse,
  HandoffsUpdatedEventData,
  ImportModeSemanticsYAMLRequest,
  ImportWorkflowYAMLRequest,
  Message,
  ModeSemanticsExportResponse,
  ModeSemanticsPreviewResponse,
  ModeSemanticsResponse,
  ModeSemanticsRevisionsResponse,
  OverviewResponse,
  PauseSessionRequest,
  RegisterVaultRequest,
  RejectMessageRequest,
  RejectMessageResponse,
  ResetViolationsResponse,
  ResumeSessionRequest,
  ResumeSessionResponse,
  RollbackModeSemanticsRequest,
  RollbackWorkflowRequest,
  SaveApprovePresetRequest,
  SendMessageRequest,
  SendSessionPromptRequest,
  SendSessionPromptResponse,
  SessionListResponse,
  SessionOutputResponse,
  SessionPolicyResponse,
  SessionView,
  SessionsUpdatedEventData,
  SnapshotEventData,
  SystemLogEventData,
  ThreadDetailResponse,
  ThreadFilter,
  ThreadListResponse,
  ThreadStateResponse,
  TrustPolicyResponse,
  UpdateModeSemanticsRequest,
  UpdateSessionModeRequest,
  UpdateSessionScopeRequest,
  UpdateTrustPolicyRequest,
  UpdateVaultRequest,
  UpdateWorkflowPolicyRequest,
  VaultListResponse,
  VaultSummary,
  WorkflowAuditsResponse,
  WorkflowExportResponse,
  WorkflowPolicyResponse,
  WorkflowRevisionsResponse,
  WorkflowSimulateRequest,
  WorkflowSimulateResponse,
  WorkspacePoliciesResponse,
} from './schema';

export interface ApiErrorShape {
  readonly status: number;
  readonly code: ErrorCode;
  readonly message: string;
  readonly requestId?: string;
  readonly details?: Record<string, unknown>;
}

export interface WorkflowApiClient {
  getWorkflow(): Promise<WorkflowPolicyResponse>;
  updateWorkflow(req: UpdateWorkflowPolicyRequest): Promise<WorkflowPolicyResponse>;
  applyWorkflowPreset(req: ApplyWorkflowPresetRequest): Promise<WorkflowPolicyResponse>;
  resetWorkflowToYAML(): Promise<WorkflowPolicyResponse>;
  importWorkflowFromYAML(req?: ImportWorkflowYAMLRequest): Promise<WorkflowPolicyResponse>;
  exportWorkflowYAML(): Promise<WorkflowExportResponse>;
  simulateWorkflow(req: WorkflowSimulateRequest): Promise<WorkflowSimulateResponse>;
  listWorkflowRevisions(limit?: number): Promise<WorkflowRevisionsResponse>;
  rollbackWorkflow(req: RollbackWorkflowRequest): Promise<WorkflowPolicyResponse>;
  listWorkflowAudits(params?: { decision?: string; limit?: number }): Promise<WorkflowAuditsResponse>;
}

export interface SemanticsApiClient {
  getSemantics(): Promise<ModeSemanticsResponse>;
  updateSemantics(req: UpdateModeSemanticsRequest): Promise<ModeSemanticsResponse>;
  applySemanticsPreset(req: ApplyModeSemanticsPresetRequest): Promise<ModeSemanticsResponse>;
  resetSemanticsToYAML(): Promise<ModeSemanticsResponse>;
  importSemanticsFromYAML(req?: ImportModeSemanticsYAMLRequest): Promise<ModeSemanticsResponse>;
  exportSemanticsYAML(): Promise<ModeSemanticsExportResponse>;
  previewSemantics(mode: string): Promise<ModeSemanticsPreviewResponse>;
  listSemanticsRevisions(limit?: number): Promise<ModeSemanticsRevisionsResponse>;
  rollbackSemantics(req: RollbackModeSemanticsRequest): Promise<ModeSemanticsResponse>;
}

export interface SessionLiveApiClient {
  getSessionOutput(id: string, lines?: number): Promise<SessionOutputResponse>;
  sendSessionPrompt(id: string, req: SendSessionPromptRequest): Promise<SendSessionPromptResponse>;
}

export interface GitDiffApiClient {
  getGitFileDiff(path: string, baseRef?: string): Promise<GitFileDiffResponse>;
}

export interface ApiClient
  extends Partial<WorkflowApiClient>,
    Partial<SemanticsApiClient>,
    Partial<SessionLiveApiClient>,
    Partial<GitDiffApiClient> {
  getOverview(): Promise<OverviewResponse>;
  listThreads(filter?: ThreadFilter): Promise<ThreadListResponse>;
  getThread(rootId: string): Promise<ThreadDetailResponse>;
  sendMessage(req: SendMessageRequest): Promise<Message>;
  approveMessage(id: string, req?: ApproveMessageRequest): Promise<ApproveMessageResponse>;
  rejectMessage(id: string, req: RejectMessageRequest): Promise<RejectMessageResponse>;
  listApprovePresets(): Promise<ApprovePresetListResponse>;
  saveApprovePreset(req: SaveApprovePresetRequest): Promise<ApprovePreset>;
  deleteApprovePreset(id: string): Promise<DeleteResponse>;
  closeThread(rootId: string): Promise<ThreadStateResponse>;
  reopenThread(rootId: string): Promise<ThreadStateResponse>;
  deleteThread(rootId: string): Promise<DeleteResponse>;
  deleteMessage(id: string): Promise<DeleteResponse>;
  listSessions(): Promise<SessionListResponse>;
  getSessionPolicy(id: string): Promise<SessionPolicyResponse>;
  getPolicies(): Promise<WorkspacePoliciesResponse>;
  getTrustPolicy(): Promise<TrustPolicyResponse>;
  updateTrustPolicy(req: UpdateTrustPolicyRequest): Promise<TrustPolicyResponse>;
  resetTrustPolicyOverride(): Promise<TrustPolicyResponse>;
  resetViolations(id: string): Promise<ResetViolationsResponse>;
  updateSessionMode(id: string, req: UpdateSessionModeRequest): Promise<SessionView>;
  updateSessionScope(id: string, req: UpdateSessionScopeRequest): Promise<SessionView>;
  pauseSession(id: string, req?: PauseSessionRequest): Promise<SessionView>;
  resumeSession(id: string, req?: ResumeSessionRequest): Promise<ResumeSessionResponse>;
  readFile(path: string): Promise<FileContentResponse>;
  listVaults(): Promise<VaultListResponse>;
  getVault(id: string): Promise<VaultSummary>;
  registerVault(req: RegisterVaultRequest): Promise<VaultSummary>;
  updateVault(id: string, req: UpdateVaultRequest): Promise<VaultSummary>;
  unregisterVault(id: string): Promise<DeleteResponse>;
}

export type SSEConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export interface EventStreamHandlers {
  onStateChange?: (state: SSEConnectionState) => void;
  onSnapshot?: (data: SnapshotEventData) => void;
  onHandoffsUpdated?: (data: HandoffsUpdatedEventData) => void;
  onApprovalRequired?: (data: ApprovalRequiredEventData) => void;
  onSessionsUpdated?: (data: SessionsUpdatedEventData) => void;
  onSystemLog?: (data: SystemLogEventData) => void;
  onVaultsUpdated?: (data: VaultListResponse) => void;
}

export interface EventStreamClient {
  connect(handlers: EventStreamHandlers): () => void;
}
