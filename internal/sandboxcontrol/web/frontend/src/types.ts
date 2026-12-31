export interface SandboxInfo {
  name: string;
  uid?: string;
  owner?: string;
  templateName: string;
  claimName?: string;
  operatingMode: string;
  phase: string;
  ready: boolean;
  readyReason: string;
  suspended: boolean;
  podName?: string;
  nodeName?: string;
  persistent: boolean;
  warmPoolStandby?: boolean;
  workspaceVolumeName?: string;
  shutdownTime?: string;
  createdAt: string;
}

export interface WarmPoolInfo {
  name: string;
  templateName: string;
  desiredReplicas: number;
  currentReplicas: number;
  readyReplicas: number;
}

export interface CheckpointInfo {
  name: string;
  owner?: string;
  sourcePvc: string;
  sandboxName?: string;
  snapshotClassName: string;
  readyToUse: boolean;
  restoreSize?: string;
  createdAt: string;
}

export interface ClaimInfo {
  name: string;
  warmPoolName: string;
  sandboxName: string;
  owner?: string;
  ready: boolean;
  reason: string;
  shutdownTime?: string;
  createdAt: string;
}

export interface CronJobInfo {
  name: string;
  namespace: string;
  schedule: string;
  time_zone?: string;
  suspend: boolean;
  active_count: number;
  last_schedule_time?: string;
  last_successful_time?: string;
}

export interface AgentStatus {
  state: string;
  app?: string;
  kind?: string;
  msg?: string;
  updated_at: string;
  idle_seconds: number;
  can_suspend: boolean;
  has_resume_state: boolean;
  running: boolean;
  pid?: number;
}

export interface Grant {
  sandbox_id: string;
  owner: string;
  provider: string;
  profile?: string;
  repositories?: string[];
  permissions?: Record<string, string>;
  gcp_sa?: string;
  allowed_tools?: string[];
  allowed_namespaces?: string[];
  expires_at?: string;
}

export interface GitHubFlowStatus {
  state: string;
  sandbox_id?: string;
  user_code?: string;
  verification_uri?: string;
  expires_at?: string;
  error?: string;
}

export interface GitHubAuthStatus {
  device_flow_enabled: boolean;
  proxy?: {
    mode?: string;
    user_token_expires_at?: number;
    app_configured?: boolean;
  };
  proxy_error?: string;
  flow: GitHubFlowStatus;
}

export interface Run {
  id: string;
  source: string;
  rule_name: string;
  dedupe_key: string;
  title: string;
  severity: string;
  scope?: Record<string, string>;
  payload_json?: string;
  sandbox_name?: string;
  sandbox_uid?: string;
  status: string;
  summary_md?: string;
  created_at: string;
  updated_at: string;
}

export interface Approval {
  id: string;
  run_id: string;
  status: string;
  root_cause_md: string;
  plan_md: string;
  rollback_md: string;
  requested_grants: Record<string, string[]>;
  approved_grants?: Record<string, string[]>;
  approved_by?: string;
  feedback?: string;
  grant_expires_at?: string;
  decided_at?: string;
  created_at: string;
}

export interface DurableEvent {
  id: number;
  run_id: string;
  timestamp: string;
  kind: string;
  title: string;
  detail: string;
}

export interface DashboardData {
  namespace: string;
  user_login: string;
  sandboxes: SandboxInfo[];
  warm_pools: WarmPoolInfo[];
  checkpoints: CheckpointInfo[];
  claims: ClaimInfo[];
  agent_statuses: Record<string, AgentStatus>;
  sandbox_grants: Record<string, Grant[]>;
  has_durable_runner: boolean;
  runs: Run[];
  pending_approvals: Approval[];
  cron_jobs: CronJobInfo[];
  push_enabled: boolean;
  slack_auth_enabled: boolean;
  github_auth?: GitHubAuthStatus;
  active_preview?: string;
  ephemeral_template: string;
  persistent_template: string;
  opencode_port: number;
}

export interface RunDetailData {
  run: Run;
  approvals: Approval[];
  target_namespace?: string;
  scope_json: string;
  opencode_port: number;
  has_durable_runner: boolean;
  is_run_active: boolean;
}

export interface RunEventsResponse {
  events: DurableEvent[];
  total: number;
  older_count: number;
  run_status?: string;
  is_active?: boolean;
}

export type DashboardTab = 'durable' | 'persistent' | 'ephemeral' | 'settings';
