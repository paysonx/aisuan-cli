// 后端 API 数据契约（见 docs/superpowers/specs/2026-12-23-aisuan-enterprise-admin-design.md 6.4）

export interface PageMeta {
  total: number
  page: number
  page_size: number
}

export interface NodeView {
  machine_id: string
  hostname: string
  ips: string[]
  os: string
  last_seen: string
  created_at: string
  online: boolean
  has_credentials: boolean
}

export interface ExecResult {
  id: number
  machine_id: string
  cmd: string
  exit_code: number
  stdout: string
  stderr: string
  duration_ms: number
  created_at: string
}

export interface ReportManifest {
  device?: Record<string, unknown>
  modules?: Record<string, unknown>
  [key: string]: unknown
}

export interface Report {
  id: number
  machine_id: string
  filename: string
  size: number
  uploaded_at: string
  manifest?: ReportManifest
}

export type LogLevel = 'info' | 'success' | 'warning' | 'error'

export interface LogEntry {
  time: string
  level: LogLevel
  source: string
  message: string
}

export interface NodeDetail extends NodeView {
  recent_reports: Report[]
  recent_execs: ExecResult[]
}

export interface ConfigView {
  listen: string
  data_dir: string
  online_window_s: number
  exec_timeout_s: number
  version: string
  uptime_s: number
  server_time: string
}

export interface Health {
  ok: boolean
  server_time: string
}

export interface TrendPoint {
  date: string
  execs: number
  success: number
  failed: number
  success_rate: number
}

export interface OsDistItem {
  name: string
  count: number
}

export interface DashboardDelivery {
  machine_id: string
  hostname: string
  ips: string[]
  online: boolean
  has_credentials: boolean
  stage: string
  current_step: string
  step_status: string
  needs_attention: boolean
  steps: DeliveryStepState[]
}

export interface DashboardData {
  generated_at: string
  nodes: {
    total: number
    online: number
    offline: number
    online_rate: number
  }
  execs: {
    total: number
    success: number
    failed: number
    success_rate: number
  }
  reports: {
    total: number
    total_size: number
  }
  trend: TrendPoint[]
  os_distribution: OsDistItem[]
  recent_execs: ExecResult[]
  recent_reports: Report[]
  recent_logs: LogEntry[]
  deliveries: DashboardDelivery[]
}

export interface CredentialRequest {
  username: string
  auth_type: 'password' | 'key'
  password?: string
  private_key?: string
}

export interface NodeListParams {
  q?: string
  status?: string
  sort?: string
  page?: number
  page_size?: number
}

export interface ExecListParams {
  q?: string
  status?: string
  machine_id?: string
  sort?: string
  page?: number
  page_size?: number
}

export interface ReportListParams {
  q?: string
  machine_id?: string
  page?: number
  page_size?: number
}

export interface LogListParams {
  q?: string
  level?: string
  source?: string
  page?: number
  page_size?: number
}

// ---- 认证与角色（2026-12-24 Web 平台） ----

export type Role = 'admin' | 'operator' | 'reviewer' | 'viewer'

export interface LoginResponse {
  token: string
  username: string
  role: Role
}

export interface MeResponse {
  username: string
  role: Role
}

// ---- 账号管理 ----

export interface User {
  id: number
  username: string
  role: Role
  created_at: string
  updated_at?: string
}

export interface CreateUserRequest {
  username: string
  password: string
  role: Role
}

export interface UpdateUserRequest {
  role?: Role
  password?: string
}

// ---- 审计 ----

export interface AuditEntry {
  id: number
  actor: string
  action: string
  target?: string
  machine_id?: string
  detail?: string
  result?: string
  created_at: string
}

export interface AuditListParams {
  limit?: number
  actor?: string
  action?: string
}

// ---- 交付流程 ----

export type DeliveryStep = 'precheck' | 'collect' | 'stress' | 'second-collect' | 'review'

export type StepStatus = 'pending' | 'running' | 'success' | 'failed' | 'review' | 'partial_success'

export interface DeliveryStepState {
  machine_id: string
  step: DeliveryStep
  status: StepStatus
  detail?: string
  started_at?: string
  updated_at: string
}

export type RunStepKind = 'precheck' | 'collect' | 'stress' | 'second-collect' | 'report'

export type TaskStatus = 'pending' | 'running' | 'success' | 'failed' | 'canceled' | 'partial_success'

export interface TaskResultTool {
  name: string
  present: boolean
  version?: string
}

export interface TaskResultModule {
  name: string
  status: string
  warnings?: string[]
}

export interface TaskResultRow {
  field: string
  first: string
  second: string
  diff: boolean
}

export interface TaskResult {
  kind: string
  status: TaskStatus
  summary?: string
  error?: string
  tools?: TaskResultTool[]
  required?: string[]
  missing?: string[]
  ok?: boolean
  modules?: TaskResultModule[]
  modules_total?: number
  abnormal_modules?: string[]
  rows?: TaskResultRow[]
  diff_count?: number
  gpu_status?: string
  run_dir?: string
  config_sheet_items?: number
  anomaly_count?: number
  unverified_count?: number
}

export interface Task {
  id: number
  machine_id: string
  kind: string
  status: TaskStatus
  remote_id?: string
  log?: string
  result?: TaskResult
  created_at: string
  updated_at: string
}

export interface TaskListParams {
  machine_id?: string
  limit?: number
}

export interface ReviewRequest {
  conclusion: 'pass' | 'fail'
  note?: string
}

// ---- 采集报告（contract.Report JSON + 模块字段 schema） ----

export interface CollectMeasurement {
  value?: unknown
  unit?: string
  source?: string
  status?: string
  detail?: string
}

export interface CollectModule {
  status: string
  data: Record<string, unknown>
  warnings?: string[]
}

export interface CollectReport {
  schema_version?: string
  mode?: string
  run_dir?: string
  device?: { identity?: string; hostname?: string; os?: string; collected_at?: string }
  toolchain?: Record<string, { present: boolean; version?: string }>
  modules?: Record<string, CollectModule>
}

export interface ModuleField {
  key: string
  label: string
  /** 可选显示格式提示（如 "human_bytes"）；缺省按纯文本渲染。 */
  format?: string
}

export interface ReportResponse {
  report: CollectReport
  schema: Record<string, ModuleField[]>
}

// ---- 压测档位 ----

export interface StressTool {
  name: string
  duration?: number
  args?: string[]
}

export interface StressProfile {
  name: string
  tools: StressTool[]
}

export interface StressPreset {
  name: string
  profile: StressProfile
  builtin: boolean
  created_at: string
  updated_at: string
}

export interface PresetRequest {
  name?: string
  profile: StressProfile
}

// ---- 心跳进度摘要（contract.ProgressSummary） ----

export interface ProgressSummary {
  phase: string
  step: string
  status: string
  detail?: string
  percent: number
}
