// PLAN-owned UI Component contracts for guard-web frontend.
// DEV/TEST read-only.
//
// Components MUST consume these Props/Emits interfaces directly via
// defineProps<...>() / defineEmits<...>() rather than redefining shadow
// interfaces inside .vue files.

import type {
  OverviewResponse,
  SessionView,
  ThreadBoxFilter,
  ThreadSummary,
} from './schema';

export type LabelMode = 'plan' | 'dev' | 'test' | 'review';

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
  selectedSessionId: string | null;
  labelModes?: readonly string[];
}

export interface SidebarPaneEmits {
  compose: [];
  selectBox: [box: ThreadBoxFilter];
  selectLabel: [mode: string];
  selectSession: [sessionId: string];
}

export interface ThreadListPaneProps {
  viewTitle: string;
  threads: ThreadSummary[];
  selectedRootId: string | null;
  loading: boolean;
}

export interface ThreadListPaneEmits {
  selectThread: [rootId: string];
}
