// PLAN-owned Store contracts for guard-web frontend (Pinia Setup Stores).
// DEV/TEST read-only.

import type { ApiClient, EventStreamClient, SSEConnectionState } from './api';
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
  SessionPolicyResponse,
  SessionView,
  ThreadBoxFilter,
  ThreadDetailResponse,
  ThreadSummary,
} from './schema';

export interface StoreDependencies {
  api: ApiClient;
  events: EventStreamClient;
}

export interface ThreadStoreContract {
  overview: OverviewResponse | null;
  threads: ThreadSummary[];
  selectedRootId: string | null;
  selectedThread: ThreadDetailResponse | null;
  boxFilter: ThreadBoxFilter;
  toModeFilter: string;
  loading: boolean;
  actionPendingId: string | null;
  error: string | null;

  fetchOverview(): Promise<void>;
  fetchThreads(): Promise<void>;
  selectThread(rootId: string): Promise<void>;
  clearSelection(): void;
  setBoxFilter(box: ThreadBoxFilter): Promise<void>;
  setToModeFilter(mode: string): Promise<void>;
  sendMessage(req: SendMessageRequest): Promise<Message>;
  askMessage(id: string, req: AskMessageRequest): Promise<AskMessageResponse>;
  replyMessage(id: string, req: ReplyMessageRequest): Promise<ReplyMessageResponse>;
  resolveMessage(id: string, req?: ResolveMessageRequest): Promise<ResolveMessageResponse>;
  approveMessage(id: string): Promise<ApproveMessageResponse>;
  rejectMessage(id: string, req: RejectMessageRequest): Promise<Message>;
  cancelMessage(id: string, req?: CancelMessageRequest): Promise<Message>;
}

export interface SessionStoreContract {
  sessions: SessionView[];
  selectedSessionId: string | null;
  selectedPolicy: SessionPolicyResponse | null;
  loading: boolean;
  error: string | null;

  fetchSessions(): Promise<void>;
  selectSession(sessionId: string): Promise<void>;
  clearSelection(): void;
  resetViolations(sessionId: string): Promise<ResetViolationsResponse>;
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
}
