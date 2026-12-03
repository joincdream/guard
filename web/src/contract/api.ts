// PLAN-owned Transport/API client interfaces for guard-web frontend.
// DEV/TEST read-only.

import type {
  ApproveMessageResponse,
  ApprovalRequiredEventData,
  AskMessageRequest,
  AskMessageResponse,
  CancelMessageRequest,
  ErrorCode,
  FileContentResponse,
  HandoffsUpdatedEventData,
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
  SessionsUpdatedEventData,
  SnapshotEventData,
  ThreadDetailResponse,
  ThreadFilter,
  ThreadListResponse,
} from './schema';

export interface ApiErrorShape {
  readonly status: number;
  readonly code: ErrorCode;
  readonly message: string;
}

export interface ApiClient {
  getOverview(): Promise<OverviewResponse>;
  listThreads(filter?: ThreadFilter): Promise<ThreadListResponse>;
  getThread(rootId: string): Promise<ThreadDetailResponse>;
  sendMessage(req: SendMessageRequest): Promise<Message>;
  askMessage(id: string, req: AskMessageRequest): Promise<AskMessageResponse>;
  replyMessage(id: string, req: ReplyMessageRequest): Promise<ReplyMessageResponse>;
  resolveMessage(id: string, req?: ResolveMessageRequest): Promise<ResolveMessageResponse>;
  approveMessage(id: string): Promise<ApproveMessageResponse>;
  rejectMessage(id: string, req: RejectMessageRequest): Promise<Message>;
  cancelMessage(id: string, req?: CancelMessageRequest): Promise<Message>;
  listSessions(): Promise<SessionListResponse>;
  getSessionPolicy(id: string): Promise<SessionPolicyResponse>;
  resetViolations(id: string): Promise<ResetViolationsResponse>;
  readFile(path: string): Promise<FileContentResponse>;
}

export type SSEConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export interface EventStreamHandlers {
  onStateChange?: (state: SSEConnectionState) => void;
  onSnapshot?: (data: SnapshotEventData) => void;
  onHandoffsUpdated?: (data: HandoffsUpdatedEventData) => void;
  onApprovalRequired?: (data: ApprovalRequiredEventData) => void;
  onSessionsUpdated?: (data: SessionsUpdatedEventData) => void;
}

export interface EventStreamClient {
  connect(handlers: EventStreamHandlers): () => void;
}
