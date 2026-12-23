import type {
  ConfigView,
  CredentialRequest,
  DashboardData,
  ExecListParams,
  ExecResult,
  Health,
  LogEntry,
  LogListParams,
  NodeDetail,
  NodeListParams,
  NodeView,
  PageMeta,
  Report,
  ReportListParams,
} from '@/types/api'
import { getJSON, request } from './request'

/**
 * 过滤首尾空白与空串，返回 undefined 表示不传该参数。
 * `omitAll` 仅用于后端将 `all` 视为“不过滤”的枚举参数（如 status），
 * 避免丢弃自由文本 q / machine_id 以及其他参数的字面量 `all`。
 */
function clean(value?: string | null, omitAll = false): string | undefined {
  if (value === undefined || value === null) return undefined
  const trimmed = value.trim()
  if (trimmed === '' || (omitAll && trimmed === 'all')) return undefined
  return trimmed
}

function nodePath(id: string): string {
  return `/nodes/${encodeURIComponent(id)}`
}

export function fetchDashboard(): Promise<DashboardData> {
  return request<DashboardData>('/dashboard')
}

export function fetchNodes(p: NodeListParams): Promise<{ nodes: NodeView[] } & PageMeta> {
  return getJSON<{ nodes: NodeView[] } & PageMeta>('/nodes', {
    q: clean(p.q),
    status: clean(p.status, true),
    sort: clean(p.sort),
    page: p.page ?? 1,
    page_size: p.page_size ?? 10,
  })
}

export function fetchNode(id: string): Promise<NodeDetail> {
  return request<NodeDetail>(nodePath(id))
}

export function saveNodeCredentials(
  id: string,
  body: CredentialRequest,
): Promise<{ ok: boolean; machine_id: string; username: string; auth_type: string }> {
  return request<{ ok: boolean; machine_id: string; username: string; auth_type: string }>(
    `${nodePath(id)}/credentials`,
    {
      method: 'POST',
      body: JSON.stringify(body),
    },
  )
}

export function deleteNode(id: string): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>(nodePath(id), { method: 'DELETE' })
}

export function fetchExecs(p: ExecListParams): Promise<{ results: ExecResult[] } & PageMeta> {
  return getJSON<{ results: ExecResult[] } & PageMeta>('/exec', {
    q: clean(p.q),
    status: clean(p.status, true),
    machine_id: clean(p.machine_id),
    sort: clean(p.sort),
    page: p.page ?? 1,
    page_size: p.page_size ?? 10,
  })
}

export function fetchExec(id: number): Promise<ExecResult> {
  return request<ExecResult>(`/exec/${id}`)
}

export function deleteExec(id: number): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>(`/exec/${id}`, { method: 'DELETE' })
}

export function retryExec(id: number): Promise<ExecResult> {
  return request<ExecResult>(`/exec/${id}/retry`, { method: 'POST' })
}

export function fetchReports(p: ReportListParams): Promise<{ reports: Report[] } & PageMeta> {
  return getJSON<{ reports: Report[] } & PageMeta>('/reports', {
    q: clean(p.q),
    machine_id: clean(p.machine_id),
    page: p.page ?? 1,
    page_size: p.page_size ?? 10,
  })
}

export function fetchReport(id: number): Promise<Report> {
  return request<Report>(`/reports/${id}`)
}

export function deleteReport(id: number): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>(`/reports/${id}`, { method: 'DELETE' })
}

export function fetchLogs(p: LogListParams): Promise<{ logs: LogEntry[] } & PageMeta> {
  return getJSON<{ logs: LogEntry[] } & PageMeta>('/logs', {
    q: clean(p.q),
    level: clean(p.level),
    source: clean(p.source),
    page: p.page ?? 1,
    page_size: p.page_size ?? 50,
  })
}

export function fetchConfig(): Promise<ConfigView> {
  return request<ConfigView>('/config')
}

export function updateConfig(body: {
  online_window_s?: number
  exec_timeout_s?: number
}): Promise<ConfigView> {
  return request<ConfigView>('/config', {
    method: 'PUT',
    body: JSON.stringify(body),
  })
}

export function fetchHealth(): Promise<Health> {
  return request<Health>('/health')
}
