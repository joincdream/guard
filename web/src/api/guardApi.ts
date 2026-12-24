import type {
  ApiClient,
  GitDiffApiClient,
  SemanticsApiClient,
  SessionLiveApiClient,
  WorkflowApiClient,
} from '../contract/api';
import type {
  ApplyModeSemanticsPresetRequest,
  ApplyWorkflowPresetRequest,
  ApproveMessageRequest,
  ApproveMessageResponse,
  ApprovePreset,
  ApprovePresetListResponse,
  DeleteResponse,
  FileContentResponse,
  GitFileDiffResponse,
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
} from '../contract/schema';
import { createHttpClient, type HttpClientOptions } from './httpClient';

export function createGuardApi(
  options: HttpClientOptions = {},
): ApiClient & WorkflowApiClient & SemanticsApiClient & SessionLiveApiClient & GitDiffApiClient {
  const http = createHttpClient(options);

  return {
    getOverview(): Promise<OverviewResponse> {
      return http.get<OverviewResponse>('/api/overview');
    },

    listThreads(filter?: ThreadFilter): Promise<ThreadListResponse> {
      const params = new URLSearchParams();
      if (filter?.box) {
        params.set('box', filter.box);
      }
      if (filter?.mode) {
        params.set('mode', filter.mode);
      }
      if (filter?.to_mode) {
        params.set('to_mode', filter.to_mode);
      }
      if (filter?.session_id) {
        params.set('session_id', filter.session_id);
      }
      const query = params.toString();
      const path = query ? `/api/threads?${query}` : '/api/threads';
      return http.get<ThreadListResponse>(path);
    },

    getThread(rootId: string): Promise<ThreadDetailResponse> {
      return http.get<ThreadDetailResponse>(`/api/threads/${encodeURIComponent(rootId)}`);
    },

    sendMessage(req: SendMessageRequest): Promise<Message> {
      return http.post<Message>('/api/messages', req);
    },

    approveMessage(id: string, req?: ApproveMessageRequest): Promise<ApproveMessageResponse> {
      const comment = req?.comment?.trim();
      if (comment) {
        return http.post<ApproveMessageResponse>(
          `/api/messages/${encodeURIComponent(id)}/approve`,
          { comment },
        );
      }
      return http.post<ApproveMessageResponse>(`/api/messages/${encodeURIComponent(id)}/approve`);
    },

    rejectMessage(id: string, req: RejectMessageRequest): Promise<RejectMessageResponse> {
      return http.post<RejectMessageResponse>(`/api/messages/${encodeURIComponent(id)}/reject`, req);
    },

    listApprovePresets(): Promise<ApprovePresetListResponse> {
      return http.get<ApprovePresetListResponse>('/api/approve-presets');
    },

    saveApprovePreset(req: SaveApprovePresetRequest): Promise<ApprovePreset> {
      return http.post<ApprovePreset>('/api/approve-presets', req);
    },

    deleteApprovePreset(id: string): Promise<DeleteResponse> {
      return http.del<DeleteResponse>(`/api/approve-presets/${encodeURIComponent(id)}`);
    },

    closeThread(rootId: string): Promise<ThreadStateResponse> {
      return http.post<ThreadStateResponse>(`/api/threads/${encodeURIComponent(rootId)}/close`);
    },

    reopenThread(rootId: string): Promise<ThreadStateResponse> {
      return http.post<ThreadStateResponse>(`/api/threads/${encodeURIComponent(rootId)}/reopen`);
    },

    deleteThread(rootId: string): Promise<DeleteResponse> {
      return http.del<DeleteResponse>(`/api/threads/${encodeURIComponent(rootId)}`);
    },

    deleteMessage(id: string): Promise<DeleteResponse> {
      return http.del<DeleteResponse>(`/api/messages/${encodeURIComponent(id)}`);
    },

    listSessions(): Promise<SessionListResponse> {
      return http.get<SessionListResponse>('/api/sessions');
    },

    getSessionPolicy(id: string): Promise<SessionPolicyResponse> {
      return http.get<SessionPolicyResponse>(`/api/sessions/${encodeURIComponent(id)}/policy`);
    },

    getPolicies(): Promise<WorkspacePoliciesResponse> {
      return http.get<WorkspacePoliciesResponse>('/api/policies');
    },

    getTrustPolicy(): Promise<TrustPolicyResponse> {
      return http.get<TrustPolicyResponse>('/api/trust-policy');
    },

    updateTrustPolicy(req: UpdateTrustPolicyRequest): Promise<TrustPolicyResponse> {
      return http.put<TrustPolicyResponse>('/api/trust-policy', req);
    },

    resetTrustPolicyOverride(): Promise<TrustPolicyResponse> {
      return http.del<TrustPolicyResponse>('/api/trust-policy/override');
    },

    resetViolations(id: string): Promise<ResetViolationsResponse> {
      return http.post<ResetViolationsResponse>(`/api/sessions/${encodeURIComponent(id)}/reset`);
    },

    updateSessionMode(id: string, req: UpdateSessionModeRequest): Promise<SessionView> {
      return http.patch<SessionView>(`/api/sessions/${encodeURIComponent(id)}/mode`, req);
    },

    updateSessionScope(id: string, req: UpdateSessionScopeRequest): Promise<SessionView> {
      return http.patch<SessionView>(`/api/sessions/${encodeURIComponent(id)}/scope`, req);
    },

    pauseSession(id: string, req?: PauseSessionRequest): Promise<SessionView> {
      const reason = req?.reason?.trim();
      if (reason) {
        return http.post<SessionView>(`/api/sessions/${encodeURIComponent(id)}/pause`, { reason });
      }
      return http.post<SessionView>(`/api/sessions/${encodeURIComponent(id)}/pause`, {});
    },

    resumeSession(id: string, req?: ResumeSessionRequest): Promise<ResumeSessionResponse> {
      return http.post<ResumeSessionResponse>(
        `/api/sessions/${encodeURIComponent(id)}/resume`,
        { notify: Boolean(req?.notify) },
      );
    },

    getSessionOutput(id: string, lines?: number): Promise<SessionOutputResponse> {
      const path =
        lines && lines > 0
          ? `/api/sessions/${encodeURIComponent(id)}/output?lines=${encodeURIComponent(String(lines))}`
          : `/api/sessions/${encodeURIComponent(id)}/output`;
      return http.get<SessionOutputResponse>(path);
    },

    sendSessionPrompt(
      id: string,
      req: SendSessionPromptRequest,
    ): Promise<SendSessionPromptResponse> {
      return http.post<SendSessionPromptResponse>(
        `/api/sessions/${encodeURIComponent(id)}/prompt`,
        req,
      );
    },

    readFile(path: string): Promise<FileContentResponse> {
      const params = new URLSearchParams({ path });
      return http.get<FileContentResponse>(`/api/files?${params.toString()}`);
    },

    getGitFileDiff(path: string, baseRef?: string): Promise<GitFileDiffResponse> {
      const params = new URLSearchParams({ path });
      const trimmedBase = baseRef?.trim();
      if (trimmedBase) {
        params.set('base', trimmedBase);
      }
      return http.get<GitFileDiffResponse>(`/api/git/diff?${params.toString()}`);
    },

    listVaults(): Promise<VaultListResponse> {
      return http.get<VaultListResponse>('/api/vaults');
    },

    getVault(id: string): Promise<VaultSummary> {
      return http.get<VaultSummary>(`/api/vaults/${encodeURIComponent(id)}`);
    },

    registerVault(req: RegisterVaultRequest): Promise<VaultSummary> {
      return http.post<VaultSummary>('/api/vaults', req);
    },

    updateVault(id: string, req: UpdateVaultRequest): Promise<VaultSummary> {
      return http.patch<VaultSummary>(`/api/vaults/${encodeURIComponent(id)}`, req);
    },

    unregisterVault(id: string): Promise<DeleteResponse> {
      return http.del<DeleteResponse>(`/api/vaults/${encodeURIComponent(id)}`);
    },

    getWorkflow(): Promise<WorkflowPolicyResponse> {
      return http.get<WorkflowPolicyResponse>('/api/workflow');
    },

    updateWorkflow(req: UpdateWorkflowPolicyRequest): Promise<WorkflowPolicyResponse> {
      return http.put<WorkflowPolicyResponse>('/api/workflow', req);
    },

    applyWorkflowPreset(req: ApplyWorkflowPresetRequest): Promise<WorkflowPolicyResponse> {
      return http.post<WorkflowPolicyResponse>('/api/workflow/preset', req);
    },

    resetWorkflowToYAML(): Promise<WorkflowPolicyResponse> {
      return http.del<WorkflowPolicyResponse>('/api/workflow');
    },

    importWorkflowFromYAML(req?: ImportWorkflowYAMLRequest): Promise<WorkflowPolicyResponse> {
      return http.post<WorkflowPolicyResponse>('/api/workflow/import', req ?? {});
    },

    exportWorkflowYAML(): Promise<WorkflowExportResponse> {
      return http.get<WorkflowExportResponse>('/api/workflow/export');
    },

    simulateWorkflow(req: WorkflowSimulateRequest): Promise<WorkflowSimulateResponse> {
      return http.post<WorkflowSimulateResponse>('/api/workflow/simulate', req);
    },

    listWorkflowRevisions(limit?: number): Promise<WorkflowRevisionsResponse> {
      const path = limit && limit > 0
        ? `/api/workflow/revisions?limit=${encodeURIComponent(String(limit))}`
        : '/api/workflow/revisions';
      return http.get<WorkflowRevisionsResponse>(path);
    },

    rollbackWorkflow(req: RollbackWorkflowRequest): Promise<WorkflowPolicyResponse> {
      return http.post<WorkflowPolicyResponse>('/api/workflow/rollback', req);
    },

    listWorkflowAudits(params?: { decision?: string; limit?: number }): Promise<WorkflowAuditsResponse> {
      const qs = new URLSearchParams();
      if (params?.decision) {
        qs.set('decision', params.decision);
      }
      if (params?.limit && params.limit > 0) {
        qs.set('limit', String(params.limit));
      }
      const query = qs.toString();
      const path = query ? `/api/workflow/audit?${query}` : '/api/workflow/audit';
      return http.get<WorkflowAuditsResponse>(path);
    },

    getSemantics(): Promise<ModeSemanticsResponse> {
      return http.get<ModeSemanticsResponse>('/api/semantics');
    },

    updateSemantics(req: UpdateModeSemanticsRequest): Promise<ModeSemanticsResponse> {
      return http.put<ModeSemanticsResponse>('/api/semantics', req);
    },

    applySemanticsPreset(req: ApplyModeSemanticsPresetRequest): Promise<ModeSemanticsResponse> {
      return http.post<ModeSemanticsResponse>('/api/semantics/preset', req);
    },

    resetSemanticsToYAML(): Promise<ModeSemanticsResponse> {
      return http.del<ModeSemanticsResponse>('/api/semantics');
    },

    importSemanticsFromYAML(req?: ImportModeSemanticsYAMLRequest): Promise<ModeSemanticsResponse> {
      return http.post<ModeSemanticsResponse>('/api/semantics/import', req ?? {});
    },

    exportSemanticsYAML(): Promise<ModeSemanticsExportResponse> {
      return http.get<ModeSemanticsExportResponse>('/api/semantics/export');
    },

    previewSemantics(mode: string): Promise<ModeSemanticsPreviewResponse> {
      return http.get<ModeSemanticsPreviewResponse>(
        `/api/semantics/preview?mode=${encodeURIComponent(mode)}`,
      );
    },

    listSemanticsRevisions(limit?: number): Promise<ModeSemanticsRevisionsResponse> {
      const path = limit && limit > 0
        ? `/api/semantics/revisions?limit=${encodeURIComponent(String(limit))}`
        : '/api/semantics/revisions';
      return http.get<ModeSemanticsRevisionsResponse>(path);
    },

    rollbackSemantics(req: RollbackModeSemanticsRequest): Promise<ModeSemanticsResponse> {
      return http.post<ModeSemanticsResponse>('/api/semantics/rollback', req);
    },
  };
}
