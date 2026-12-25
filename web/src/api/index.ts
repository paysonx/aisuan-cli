import type {
  AuditEntry,
  AuditListParams,
  ConfigView,
  CreateUserRequest,
  CredentialRequest,
  DashboardData,
  DeliveryStepState,
  ExecListParams,
  ExecResult,
  Health,
  LogEntry,
  LogListParams,
  LoginResponse,
  MeResponse,
  NodeDetail,
  NodeListParams,
  NodeView,
  PageMeta,
  PresetRequest,
  Report,
  ReportListParams,
  ReportResponse,
  ReviewRequest,
  RunStepKind,
  StressPreset,
  Task,
  TaskListParams,
  UpdateUserRequest,
  User,
} from '@/types/api'
import { getJSON, request, requestBlob } from './request'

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

// ---- 认证 ----

export function login(username: string, password: string): Promise<LoginResponse> {
  return request<LoginResponse>('/auth/login', {
    method: 'POST',
    body: JSON.stringify({ username, password }),
  })
}

export function logout(): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>('/auth/logout', { method: 'POST' })
}

export function fetchMe(): Promise<MeResponse> {
  return request<MeResponse>('/auth/me')
}

// ---- 账号管理（仅 admin） ----

export function fetchUsers(): Promise<{ users: User[] }> {
  return request<{ users: User[] }>('/users')
}

export function createUser(body: CreateUserRequest): Promise<{ user: User }> {
  return request<{ user: User }>('/users', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export function updateUser(id: number, body: UpdateUserRequest): Promise<{ user: User }> {
  return request<{ user: User }>(`/users/${id}`, {
    method: 'PUT',
    body: JSON.stringify(body),
  })
}

export function deleteUser(id: number): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>(`/users/${id}`, { method: 'DELETE' })
}

// ---- 压测档位 ----

export function fetchPresets(): Promise<{ presets: StressPreset[] }> {
  return request<{ presets: StressPreset[] }>('/presets')
}

export function createPreset(
  body: PresetRequest & { name: string },
): Promise<{ preset: StressPreset }> {
  return request<{ preset: StressPreset }>('/presets', {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export function updatePreset(name: string, body: PresetRequest): Promise<{ preset: StressPreset }> {
  return request<{ preset: StressPreset }>(`/presets/${encodeURIComponent(name)}`, {
    method: 'PUT',
    body: JSON.stringify(body),
  })
}

export function deletePreset(name: string): Promise<{ ok: boolean }> {
  return request<{ ok: boolean }>(`/presets/${encodeURIComponent(name)}`, { method: 'DELETE' })
}

// ---- 交付流程 ----

export function fetchSteps(machineId: string): Promise<{ steps: DeliveryStepState[] }> {
  return request<{ steps: DeliveryStepState[] }>(
    `/nodes/${encodeURIComponent(machineId)}/steps`,
  )
}

/**
 * 兼容两种调用：
 * - `fetchReport(id)`：按归档报告 id 读取证据包详情（GET /reports/:id）；
 * - `fetchReport(machineId, step)`：读取节点交付采集报告及模块字段 schema
 *   （GET /nodes/:id/report?step=...，默认 step='collect'）。
 */
export function fetchReport(id: number): Promise<Report>
export function fetchReport(machineId: string, step?: string): Promise<ReportResponse>
export function fetchReport(
  idOrMachineId: number | string,
  step: string = 'collect',
): Promise<Report | ReportResponse> {
  if (typeof idOrMachineId === 'number') {
    return request<Report>(`/reports/${idOrMachineId}`)
  }
  return getJSON<ReportResponse>(
    `/nodes/${encodeURIComponent(idOrMachineId)}/report`,
    { step },
  )
}

export function runStep(
  machineId: string,
  step: RunStepKind,
  body?: { preset?: string; modules?: string[] },
): Promise<{ task: Task }> {
  return request<{ task: Task }>(
    `/nodes/${encodeURIComponent(machineId)}/steps/${encodeURIComponent(step)}/run`,
    {
      method: 'POST',
      body: body ? JSON.stringify(body) : undefined,
    },
  )
}

export function submitReview(
  machineId: string,
  body: ReviewRequest,
): Promise<{ ok?: boolean }> {
  return request<{ ok?: boolean }>(`/nodes/${encodeURIComponent(machineId)}/review`, {
    method: 'POST',
    body: JSON.stringify(body),
  })
}

export function fetchTasks(p: TaskListParams): Promise<{ tasks: Task[] }> {
  return getJSON<{ tasks: Task[] }>('/tasks', {
    machine_id: clean(p.machine_id),
    limit: p.limit,
  })
}

export function fetchTask(id: number): Promise<{ task: Task }> {
  return request<{ task: Task }>(`/tasks/${id}`)
}

export function cancelTask(id: number): Promise<{ task: Task }> {
  return request<{ task: Task }>(`/tasks/${id}/cancel`, { method: 'POST' })
}

/** 立即同步运行中压测任务的远端完整日志，返回最新 Task。 */
export function refreshTaskLog(id: number): Promise<{ task: Task }> {
  return request<{ task: Task }>(`/tasks/${id}/log/refresh`, { method: 'POST' })
}

/** 下载服务端归档的完整任务日志（比页面日志字段更可靠）。 */
export async function downloadTaskLog(id: number, filename?: string): Promise<void> {
  const blob = await requestBlob(`/tasks/${id}/log/download`)
  const url = URL.createObjectURL(blob)
  try {
    const link = document.createElement('a')
    link.href = url
    link.download = filename || `task-${id}.log`
    link.style.display = 'none'
    document.body.appendChild(link)
    link.click()
    link.remove()
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

// ---- 审计（仅 admin） ----

export function fetchAudit(p: AuditListParams): Promise<{ entries: AuditEntry[] }> {
  return getJSON<{ entries: AuditEntry[] }>('/audit', {
    limit: p.limit,
    actor: clean(p.actor),
    action: clean(p.action),
  })
}

// ---- 报告下载（携带鉴权头） ----

export async function downloadReport(id: number, filename?: string): Promise<void> {
  const blob = await requestBlob(`/reports/${id}/download`)
  const url = URL.createObjectURL(blob)
  try {
    const link = document.createElement('a')
    link.href = url
    link.download = filename || `report-${id}`
    link.style.display = 'none'
    document.body.appendChild(link)
    link.click()
    link.remove()
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}
