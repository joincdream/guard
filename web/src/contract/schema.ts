// PLAN-owned transport DTOs and SSE event contracts mirroring
// internal/adapters/web/contract/schema/*.go 1:1.
// DEV/TEST read-only.

export const ERROR_CODES = [
  'INVALID_INPUT',
  'FORBIDDEN_ORIGIN',
  'PATH_OUTSIDE_WORKSPACE',
  'NOT_FOUND',
  'INVALID_TRANSITION',
  'FILE_TOO_LARGE',
  'INTERNAL_ERROR',
] as const;

export type ErrorCode = (typeof ERROR_CODES)[number];

export interface ErrorDetail {
  code: ErrorCode;
  message: string;
  request_id?: string;
  details?: Record<string, unknown>;
}

export interface ErrorResponse {
  error: ErrorDetail;
}

export interface NodeRef {
  mode?: string;
  session_id?: string;
}

export interface StatusTransition {
  from?: string;
  to: string;
  actor: string;
  note?: string;
  timestamp: string;
}

export interface MessageDetails {
  // task
  goal?: string;
  acceptance_criteria?: string[];
  out_of_scope?: string[];
  // verify
  changes_summary?: string;
  test_commands?: string[];
  verification_focus?: string[];
  // fix
  defect_id?: string;
  severity?: string;
  repro_steps?: string[];
  expected?: string;
  actual?: string;
  // review
  questions?: string[];
  options?: string[];
  // escalation
  escalation?: boolean;
}

export interface MessageResolution {
  outcome: string;
  summary: string;
  artifacts?: string[];
  next_recommended_action?: string;
  resolved_by?: string;
  resolved_at: string;
}

export type MessageStatus = 'pending_approval' | 'sent' | 'rejected';

export type ThreadStatus = 'open' | 'closed';

export type MessageType = 'task' | 'verify' | 'fix' | 'review';

export interface Message {
  id: string;
  root_id: string;
  parent_id?: string;
  waiting_for_id?: string;
  board_path: string;
  type: string;
  from: NodeRef;
  to: NodeRef;
  summary: string;
  details?: MessageDetails;
  references?: string[];
  targets?: string[];
  payload?: string;
  status: string;
  resolution?: MessageResolution;
  approve_comment?: string;
  reject_reason?: string;
  history?: StatusTransition[];
  created_at: string;
  updated_at: string;
}

export interface OverviewResponse {
  workspace_root: string;
  active_sessions: number;
  blocked_sessions: number;
  pending_approval_count: number;
  active_threads_count: number; // Count of open threads in v3
  closed_threads_count: number; // Count of closed threads in v3
  status_counts: Record<string, number>;
  workflow?: WorkflowOverviewBadge;
}

export type ThreadBoxFilter = 'open' | 'pending_approval' | 'closed';

export interface ThreadFilter {
  box?: ThreadBoxFilter;
  mode?: string;
  to_mode?: string;
  session_id?: string;
}

export type PipelineStageState =
  | 'passed'
  | 'running'
  | 'paused'
  | 'invalidated'
  | 'blocked'
  | 'idle';

export type AttentionLevel = 'none' | 'wait' | 'blocked';

export type GuardrailKind = 'deterministic' | 'semantic';

export type GuardrailCheckStatus = 'applied' | 'violated' | 'pending' | 'unobserved';

export interface StageGuardrailCheck {
  kind: GuardrailKind;
  category: string;
  label: string;
  status: GuardrailCheckStatus;
  detail?: string;
  rule_name?: string;
}

export interface StageArtifact {
  direction?: 'outgoing' | 'incoming';
  message_id: string;
  from_mode: string;
  to_mode: string;
  handoff_type: string;
  status: string;
  attempt_count?: number;
  description: string;
  details_summary?: string;
  details?: MessageDetails;
  payload?: string;
  references?: string[];
  targets?: string[];
  approve_comment?: string;
  reject_reason?: string;
  approval_mode?: string;
  board_path?: string;
  created_at?: string;
}

export interface PipelineStageNode {
  step_id?: string;
  step_index?: number;
  mode: string;
  state: PipelineStageState;
  is_current?: boolean;
  handoff_type?: string;
  session_id?: string;
  active_tool?: string;
  gate_name?: string;
  gate_invalidated?: boolean;
  deny_count?: number;
  latest_message_id?: string;
  reason?: string;
  guardrails?: StageGuardrailCheck[];
  artifact?: StageArtifact;
  incoming_artifact?: StageArtifact;
  outgoing_artifact?: StageArtifact;
}

export interface ThreadPipelineSummary {
  attention_level: AttentionLevel;
  attention_reason?: string;
  has_escalation?: boolean;
  total_deny_count?: number;
  focus_stage?: string;
  focus_step_id?: string;
  total_steps?: number;
  stages: PipelineStageNode[];
}

export interface SensitiveBoundarySummary {
  touched_files_count: number;
  boundary_tags?: string[];
  sensitive_paths?: string[];
}

export interface ThreadSummary {
  root_id: string;
  subject: string;
  thread_status: ThreadStatus;
  closed_by?: string;
  closed_at?: string;
  latest_message_id: string;
  latest_type: string;
  latest_status: string;
  latest_from: NodeRef;
  latest_to: NodeRef;
  has_pending_approval: boolean;
  /** @deprecated Always false in v3 Fire-and-Forget model */
  has_waiting_response: boolean;
  message_count: number;
  updated_at: string;
  pipeline?: ThreadPipelineSummary;
}

export interface ThreadListResponse {
  threads: ThreadSummary[];
}

export interface GitDiffFileStat {
  path: string;
  old_path?: string;
  status: string;
  additions: number;
  deletions: number;
  binary?: boolean;
}

export interface GitDiffStat {
  available: boolean;
  summary?: string;
  files?: string[];
  file_stats?: GitDiffFileStat[];
}

export type ChangeAuditRiskTag =
  | 'contract'
  | 'policy'
  | 'tokens'
  | 'dependency'
  | 'test_deleted'
  | 'mass_deletion';

export type ChangeAuditGroup = 'out_of_targets' | 'high_risk' | 'in_targets';

export type ChangeAuditRole = 'production' | 'test' | 'docs' | 'config';

export interface ChangeAuditFile {
  path: string;
  old_path?: string;
  status: string;
  additions: number;
  deletions: number;
  binary?: boolean;
  in_targets: boolean;
  group: ChangeAuditGroup;
  role: ChangeAuditRole;
  risk_tags?: ChangeAuditRiskTag[];
}

export interface VerificationEvidenceItem {
  category: string;
  label: string;
  command?: string;
  status: string;
  source: string;
}

export interface ChangeAuditSummary {
  available: boolean;
  has_targets: boolean;
  target_patterns?: string[];
  total_files: number;
  in_targets_count: number;
  out_of_targets_count: number;
  high_risk_count: number;
  total_additions: number;
  total_deletions: number;
  risk_tags?: ChangeAuditRiskTag[];
  files: ChangeAuditFile[];
  unrelated_untracked_count?: number;
  unrelated_untracked_files?: ChangeAuditFile[];
  verification_evidence?: VerificationEvidenceItem[];
}

export interface GitFileDiffResponse {
  path: string;
  base_ref?: string;
  status: string;
  additions: number;
  deletions: number;
  binary?: boolean;
  truncated?: boolean;
  diff: string;
}

export interface ThreadDetailResponse {
  root_id: string;
  subject: string;
  thread_status: ThreadStatus;
  closed_by?: string;
  closed_at?: string;
  board_path: string;
  board_markdown: string;
  git_diff_stat: GitDiffStat;
  change_audit?: ChangeAuditSummary;
  sender_violations: Record<string, number>;
  workflow_gates?: ThreadGateStatusResponse;
  pipeline?: ThreadPipelineSummary;
  sensitive_boundary?: SensitiveBoundarySummary;
  messages: Message[];
}

export interface ThreadStateResponse {
  root_id: string;
  status: ThreadStatus;
  closed_by?: string;
  closed_at?: string;
  updated_at: string;
}

export interface DeleteResponse {
  deleted_id: string;
  root_id?: string;
}

export interface SendMessageRequest {
  thread_id?: string;
  parent_id?: string;
  type: string;
  from: NodeRef;
  to: NodeRef;
  summary: string;
  details?: MessageDetails;
  references?: string[];
  targets?: string[];
  payload?: string;
}

export interface AskMessageRequest {
  from: NodeRef;
  to: NodeRef;
  summary: string;
  questions?: string[];
  options?: string[];
  references?: string[];
}

export interface AskMessageResponse {
  parent: Message;
  child: Message;
}

export interface ReplyMessageRequest {
  outcome: string;
  summary: string;
  artifacts?: string[];
  next_recommended_action?: string;
  forward_to?: NodeRef;
  forward_type?: string;
  forward_targets?: string[];
  forward_details?: MessageDetails;
}

export interface ReplyMessageResponse {
  resolved: Message;
  woken_parent?: Message;
  forwarded?: Message;
}

export interface ResolveMessageRequest {
  outcome?: string;
  summary?: string;
  artifacts?: string[];
  next_recommended_action?: string;
}

export interface ResolveMessageResponse {
  resolved: Message;
  woken_parent?: Message;
}

export interface ApproveMessageRequest {
  comment?: string;
}

export interface ApproveMessageResponse {
  message: Message;
  session_id?: string;
  scope_locked: boolean;
  buffered: boolean;
  pushed: boolean;
  push_reason?: string;
}

export interface ApprovePreset {
  id: string;
  from_mode: string;
  to_mode: string;
  comment: string;
  auto_apply: boolean;
  updated_at: string;
}

export interface ApprovePresetListResponse {
  presets: ApprovePreset[];
}

export interface SaveApprovePresetRequest {
  from_mode?: string;
  to_mode?: string;
  comment: string;
  auto_apply?: boolean;
}

export interface RejectMessageRequest {
  reason: string;
}

export interface RejectMessageResponse {
  message: Message;
  session_id?: string;
  pushed: boolean;
  push_reason?: string;
}

export interface CancelMessageRequest {
  reason?: string;
}

export type SessionState = 'PAUSED' | 'WAIT' | 'BLOCKED' | 'ACTIVE' | 'IDLE';

export type SessionActivityState = 'working' | 'idle';

export interface SessionEvent {
  timestamp: string;
  tool_call_id?: string;
  decision: string;
  tool: string;
  target: string;
  rule_name?: string;
  reason?: string;
}

export interface SessionView {
  id: string;
  mode: string;
  state: SessionState;
  activity_state?: SessionActivityState;
  current_tool?: string;
  last_activity_at?: string;
  pid: number;
  workspace: string;
  active_handoff_id?: string;
  active_root_id?: string;
  active_task_summary?: string;
  allowed_write_paths?: string[];
  manual_scope_lock?: boolean;
  paused?: boolean;
  pause_reason?: string;
  paused_at?: string;
  violation_count: number;
  created_at: string;
  updated_at: string;
  events: SessionEvent[];
}

export interface SessionListResponse {
  sessions: SessionView[];
}

export interface UpdateSessionModeRequest {
  mode: string;
}

export interface UpdateSessionScopeRequest {
  allowed_write_paths: string[];
}

export interface PauseSessionRequest {
  reason?: string;
}

export interface ResumeSessionRequest {
  notify?: boolean;
}

export interface ResumeSessionResponse {
  session: SessionView;
  pushed: boolean;
  push_reason?: string;
}

export interface SessionOutputResponse {
  session_id: string;
  available: boolean;
  reason?: string;
  lines: string[];
  updated_at?: string;
  can_prompt: boolean;
}

export interface SendSessionPromptRequest {
  text: string;
}

export interface SendSessionPromptResponse {
  session_id: string;
  pushed: boolean;
  push_reason?: string;
}

export interface AutoApproveRuleView {
  from?: string;
  to?: string;
  type?: string;
}

export interface TrustPolicySnapshot {
  default_approval: string;
  auto_approve_rules: AutoApproveRuleView[];
  require_manual_if_scope_lock: boolean;
  max_auto_hops: number;
}

export interface TrustPolicyResponse {
  workspace_root: string;
  strict_hitl: boolean;
  has_override: boolean;
  effective: TrustPolicySnapshot;
  base: TrustPolicySnapshot;
  available_modes: string[];
  updated_at?: string;
}

export interface UpdateTrustPolicyRequest {
  strict_hitl: boolean;
  default_approval?: string;
  auto_approve_rules: AutoApproveRuleView[];
  require_manual_if_scope_lock: boolean;
  max_auto_hops?: number;
}

export interface PolicyRuleView {
  name: string;
  mode: string;
  type: string;
  patterns?: string[];
  exclude_patterns?: string[];
  message?: string;
}

export interface SessionPolicyResponse {
  session_id: string;
  mode: string;
  policy_source: string;
  warnings?: string[];
  allowed_write_paths?: string[];
  rules: PolicyRuleView[];
}

export interface WorkspacePoliciesResponse {
  workspace_root: string;
  policy_source: string;
  warnings?: string[];
  rules: PolicyRuleView[];
}

export interface ResetViolationsResponse {
  session_id: string;
  violation_count: number;
}

export interface FileContentResponse {
  path: string;
  size_bytes: number;
  content_type: string;
  content: string;
}

export const SSE_EVENT_TYPES = [
  'snapshot',
  'handoffs_updated',
  'approval_required',
  'sessions_updated',
  'system_log',
  'vaults_updated',
] as const;

export type SSEEventType = (typeof SSE_EVENT_TYPES)[number];

export type SystemLogLevel = 'debug' | 'info' | 'warning' | 'error';

export type SystemLogCategory = 'handoff' | 'session' | 'sse' | 'system';

export interface SystemLogEventData {
  level: SystemLogLevel;
  category: SystemLogCategory;
  code?: ErrorCode;
  title: string;
  detail?: string;
  request_id?: string;
  meta?: Record<string, unknown>;
  timestamp: string;
}

export interface SnapshotEventData {
  pending_approval_count: number;
  active_sessions: number;
  timestamp: string;
}

export interface HandoffsUpdatedEventData {
  pending_approval_count: number;
  updated_root_ids: string[];
  timestamp: string;
}

export interface ApprovalRequiredEventData {
  message_id: string;
  root_id: string;
  from: string;
  to: string;
  type: string;
  summary: string;
  timestamp: string;
}

export interface SessionsUpdatedEventData {
  active_sessions: number;
  blocked_session_ids: string[];
  working_session_ids?: string[];
  timestamp: string;
}

export type VaultSource = 'default' | 'registered' | 'active_session';

export interface VaultSummary {
  id: string;
  name: string;
  path: string;
  source: VaultSource;
  pinned: boolean;
  is_default: boolean;
  removable: boolean;
  active_sessions: number;
  blocked_sessions: number;
  pending_approval_count: number;
  last_opened_at?: string;
}

export interface VaultListResponse {
  default_vault_id: string;
  vaults: VaultSummary[];
}

export interface RegisterVaultRequest {
  path: string;
  name?: string;
  pinned?: boolean;
}

export interface UpdateVaultRequest {
  name?: string;
  pinned?: boolean;
}

export type WorkflowSource = 'db' | 'yaml' | 'none';

export interface WorkflowTransitionRuleView {
  from: string;
  to: string[];
  types?: string[];
  hint?: string;
}

export interface WorkflowGateRuleView {
  name: string;
  from: string;
  to?: string;
  types?: string[];
  when_participated?: string[];
  invalidated_by_types: string[];
  hint?: string;
}

export interface WorkflowFinalReportPolicyView {
  allowed_from?: string[];
  allow_escalation_from?: string[];
  required_gates?: WorkflowGateRuleView[];
}

export interface WorkflowPolicyView {
  strict_transitions: boolean;
  allowed_transitions: WorkflowTransitionRuleView[];
  final_report: WorkflowFinalReportPolicyView;
}

export interface WorkflowPresetView {
  id: string;
  name: string;
  description: string;
  policy: WorkflowPolicyView;
}

export interface WorkflowOverviewBadge {
  enabled: boolean;
  source: WorkflowSource;
  preset_id?: string;
  version: number;
  yaml_drift: boolean;
  recent_deny_count: number;
}

export interface WorkflowGateStatusView {
  name: string;
  from: string;
  to?: string;
  types?: string[];
  when_participated?: string[];
  hint?: string;
  applicable: boolean;
  satisfied: boolean;
  invalidated: boolean;
  satisfied_by_ticket_id?: string;
  satisfied_at?: string;
  invalidated_by_ticket_id?: string;
  invalidated_at?: string;
}

export interface ThreadGateStatusResponse {
  enabled: boolean;
  source: WorkflowSource;
  preset_id?: string;
  version: number;
  all_satisfied: boolean;
  final_report_modes?: string[];
  gates: WorkflowGateStatusView[];
}

export interface WorkflowPolicyResponse {
  workspace_root: string;
  source: WorkflowSource;
  version: number;
  preset_id?: string;
  yaml_drift: boolean;
  effective: WorkflowPolicyView;
  has_yaml_base: boolean;
  yaml_base?: WorkflowPolicyView;
  presets: WorkflowPresetView[];
  available_modes: string[];
  recent_deny_count: number;
  updated_by?: string;
  note?: string;
  updated_at?: string;
}

export interface UpdateWorkflowPolicyRequest {
  preset_id?: string;
  policy: WorkflowPolicyView;
  note?: string;
}

export interface ApplyWorkflowPresetRequest {
  preset_id: string;
  note?: string;
}

export interface ImportWorkflowYAMLRequest {
  note?: string;
}

export interface WorkflowExportResponse {
  yaml: string;
  source: WorkflowSource;
  version: number;
  preset_id?: string;
}

export interface WorkflowSimulateRequest {
  from_mode: string;
  to_mode: string;
  type: string;
  thread_id?: string;
  escalate?: boolean;
}

export interface WorkflowSimulateResponse {
  allowed: boolean;
  violation_code?: string;
  reason?: string;
  suggested_routes?: string[];
  gates?: WorkflowGateStatusView[];
  policy_source: WorkflowSource;
  policy_version: number;
  preset_id?: string;
}

export interface WorkflowRevisionView {
  version: number;
  preset_id: string;
  policy: WorkflowPolicyView;
  actor: string;
  note?: string;
  created_at: string;
}

export interface WorkflowRevisionsResponse {
  revisions: WorkflowRevisionView[];
}

export interface RollbackWorkflowRequest {
  version: number;
  note?: string;
}

export interface WorkflowAuditView {
  id: number;
  thread_id?: string;
  from_mode: string;
  to_mode: string;
  handoff_type: string;
  escalate: boolean;
  decision: string;
  violation_code?: string;
  reason?: string;
  policy_version: number;
  policy_source: WorkflowSource;
  created_at: string;
}

export interface WorkflowAuditsResponse {
  audits: WorkflowAuditView[];
  recent_deny_count: number;
}

export type SemanticsSource = 'db' | 'yaml' | 'none';

export interface ModeRoutingGuidanceView {
  when: string;
  to: string;
  type?: string;
}

export interface ModeSemanticSpecView {
  title?: string;
  role: string;
  responsibilities?: string[];
  exit_criteria?: string[];
  routing_rules?: ModeRoutingGuidanceView[];
  escalate_to_human_when?: string[];
}

export interface ModeSemanticsPolicyView {
  modes: Record<string, ModeSemanticSpecView>;
}

export interface ModeSemanticsPresetView {
  id: string;
  name: string;
  description: string;
  policy: ModeSemanticsPolicyView;
}

export interface SemanticsWorkflowConflictView {
  from_mode: string;
  to_mode: string;
  handoff_type: string;
  when: string;
  violation_code: string;
  reason: string;
}

export interface ModeSemanticsResponse {
  workspace_root: string;
  source: SemanticsSource;
  version: number;
  preset_id?: string;
  yaml_drift: boolean;
  effective: ModeSemanticsPolicyView;
  has_yaml_base: boolean;
  yaml_base?: ModeSemanticsPolicyView;
  presets: ModeSemanticsPresetView[];
  available_modes: string[];
  workflow_conflicts: SemanticsWorkflowConflictView[];
  updated_by?: string;
  note?: string;
  updated_at?: string;
}

export interface UpdateModeSemanticsRequest {
  preset_id?: string;
  policy: ModeSemanticsPolicyView;
  note?: string;
}

export interface ApplyModeSemanticsPresetRequest {
  preset_id: string;
  note?: string;
}

export interface ImportModeSemanticsYAMLRequest {
  note?: string;
}

export interface ModeSemanticsExportResponse {
  yaml: string;
  source: SemanticsSource;
  version: number;
  preset_id?: string;
}

export interface ModeSemanticsPreviewResponse {
  mode: string;
  enabled: boolean;
  source: SemanticsSource;
  version: number;
  preset_id?: string;
  envelope_block: string;
  wakeup_summary: string;
}

export interface ModeSemanticsRevisionView {
  version: number;
  preset_id: string;
  policy: ModeSemanticsPolicyView;
  actor: string;
  note?: string;
  created_at: string;
}

export interface ModeSemanticsRevisionsResponse {
  revisions: ModeSemanticsRevisionView[];
}

export interface RollbackModeSemanticsRequest {
  version: number;
  note?: string;
}
