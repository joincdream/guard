// PLAN-owned UI Component contracts for guard-web frontend.
// DEV/TEST read-only.
//
// Components MUST consume these Props/Emits interfaces directly via
// defineProps<...>() / defineEmits<...>() rather than redefining shadow
// interfaces inside .vue files.

import type { SSEConnectionState } from './api';
import type { LogCategoryFilter, LogEntry, LogLevelFilter } from './logging';
import type {
  Message,
  OverviewResponse,
  SessionPolicyResponse,
  SessionView,
  ThreadBoxFilter,
  ThreadDetailResponse,
  ThreadSummary,
} from './schema';
import type { ToastItem } from './store';

export type LabelMode = 'plan' | 'dev' | 'test' | 'review';

export type MainViewMode = 'list' | 'thread' | 'session';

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
  boxFilter: ThreadBoxFilter;
  toModeFilter: string;
  sessions: SessionView[];
  labelModes?: readonly string[];
}

export interface SidebarPaneEmits {
  compose: [];
  selectBox: [box: ThreadBoxFilter];
  selectLabel: [mode: string];
}

export interface ThreadListPaneProps {
  viewTitle: string;
  threads: ThreadSummary[];
  loading: boolean;
  selectedRootId?: string | null;
  activeSessions?: SessionView[];
}

export interface ThreadListPaneEmits {
  selectThread: [rootId: string];
  selectSession: [sessionId: string];
}

export interface ThreadDetailPaneProps {
  thread: ThreadDetailResponse | null;
  loading: boolean;
  actionPendingId: string | null;
  error: string | null;
  backLabel?: string;
  prevRootId?: string | null;
  nextRootId?: string | null;
}

export interface ThreadDetailPaneEmits {
  back: [];
  navigate: [rootId: string];
  approve: [id: string];
  reject: [message: Message];
  closeThread: [rootId: string];
  reopenThread: [rootId: string];
  deleteThread: [rootId: string];
  deleteMessage: [message: Message];
  openFile: [path: string];
}

export interface SessionDetailPaneProps {
  session: SessionView | null;
  policy: SessionPolicyResponse | null;
  loading: boolean;
  resetting?: boolean;
  error: string | null;
  backLabel?: string;
}

export interface SessionDetailPaneEmits {
  back: [];
  resetViolations: [sessionId: string];
}

export interface AppShellProps {
  overview: OverviewResponse | null;
  connectionState: SSEConnectionState;
  notificationPermission: string;
  logCount?: number;
  unreadAlertCount?: number;
}

export interface AppShellEmits {
  requestNotification: [];
  toggleLogDrawer: [];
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
