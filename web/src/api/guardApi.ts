import type { ApiClient } from '../contract/api';
import type {
  ApproveMessageResponse,
  AskMessageRequest,
  AskMessageResponse,
  CancelMessageRequest,
  FileContentResponse,
  Message,
  OverviewResponse,
  RejectMessageRequest,
  ReplyMessageRequest,
  ReplyMessageResponse,
  ResetViolationsResponse,
  ResolveMessageRequest,
  ResolveMessageResponse,
  SendMessageRequest,
  SessionListResponse,
  SessionPolicyResponse,
  ThreadDetailResponse,
  ThreadFilter,
  ThreadListResponse,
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

    askMessage(id: string, req: AskMessageRequest): Promise<AskMessageResponse> {
      return http.post<AskMessageResponse>(`/api/messages/${encodeURIComponent(id)}/ask`, req);
    },

    replyMessage(id: string, req: ReplyMessageRequest): Promise<ReplyMessageResponse> {
      return http.post<ReplyMessageResponse>(`/api/messages/${encodeURIComponent(id)}/reply`, req);
    },

    resolveMessage(id: string, req?: ResolveMessageRequest): Promise<ResolveMessageResponse> {
      return http.post<ResolveMessageResponse>(
        `/api/messages/${encodeURIComponent(id)}/resolve`,
        req ?? {},
      );
    },

    approveMessage(id: string): Promise<ApproveMessageResponse> {
      return http.post<ApproveMessageResponse>(`/api/messages/${encodeURIComponent(id)}/approve`);
    },

    rejectMessage(id: string, req: RejectMessageRequest): Promise<Message> {
      return http.post<Message>(`/api/messages/${encodeURIComponent(id)}/reject`, req);
    },

    cancelMessage(id: string, req?: CancelMessageRequest): Promise<Message> {
      return http.post<Message>(`/api/messages/${encodeURIComponent(id)}/cancel`, req ?? {});
    },

    listSessions(): Promise<SessionListResponse> {
      return http.get<SessionListResponse>('/api/sessions');
    },

    getSessionPolicy(id: string): Promise<SessionPolicyResponse> {
      return http.get<SessionPolicyResponse>(`/api/sessions/${encodeURIComponent(id)}/policy`);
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
