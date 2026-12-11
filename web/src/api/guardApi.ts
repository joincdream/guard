import type { ApiClient } from '../contract/api';
import type {
  ApproveMessageRequest,
  ApproveMessageResponse,
  ApprovePreset,
  ApprovePresetListResponse,
  DeleteResponse,
  FileContentResponse,
  Message,
  OverviewResponse,
  RejectMessageRequest,
  ResetViolationsResponse,
  SaveApprovePresetRequest,
  SendMessageRequest,
  SessionListResponse,
  SessionPolicyResponse,
  ThreadDetailResponse,
  ThreadFilter,
  ThreadListResponse,
  ThreadStateResponse,
  WorkspacePoliciesResponse,
} from '../contract/schema';
import { createHttpClient, type HttpClientOptions } from './httpClient';

export function createGuardApi(options: HttpClientOptions = {}): ApiClient {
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

    rejectMessage(id: string, req: RejectMessageRequest): Promise<Message> {
      return http.post<Message>(`/api/messages/${encodeURIComponent(id)}/reject`, req);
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

    resetViolations(id: string): Promise<ResetViolationsResponse> {
      return http.post<ResetViolationsResponse>(`/api/sessions/${encodeURIComponent(id)}/reset`);
    },

    readFile(path: string): Promise<FileContentResponse> {
      const params = new URLSearchParams({ path });
      return http.get<FileContentResponse>(`/api/files?${params.toString()}`);
    },
  };
}
