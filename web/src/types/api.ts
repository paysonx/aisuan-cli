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
