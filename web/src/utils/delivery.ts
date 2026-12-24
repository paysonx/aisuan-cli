import type { DeliveryStep, StepStatus, TaskStatus } from '@/types/api'

export const DELIVERY_STEPS: DeliveryStep[] = [
  'precheck',
  'collect',
  'stress-plan',
  'stress',
  'second-collect',
  'review',
]

export const STEP_LABELS: Record<DeliveryStep, string> = {
  precheck: '预检查',
  collect: '首次采集',
  'stress-plan': '压测计划',
  stress: '压力测试',
  'second-collect': '二次采集',
  review: '人工复核',
}

export const STEP_STATUS_LABELS: Record<StepStatus, string> = {
  pending: '待执行',
  running: '进行中',
  success: '已完成',
  failed: '失败',
  review: '待复核',
  partial_success: '部分成功',
}

export function stepStatusTagType(
  status: StepStatus,
): 'primary' | 'success' | 'info' | 'warning' | 'danger' {
  switch (status) {
    case 'running':
      return 'primary'
    case 'success':
      return 'success'
    case 'failed':
      return 'danger'
    case 'review':
      return 'warning'
    case 'partial_success':
      return 'warning'
    default:
      return 'info'
  }
}

export const TASK_KIND_LABELS: Record<string, string> = {
  precheck: '预检查',
  collect: '首次采集',
  'stress-plan': '压测计划',
  stress: '压力测试',
  'second-collect': '二次采集',
  report: '生成报告',
}

export const TASK_STATUS_LABELS: Record<TaskStatus, string> = {
  pending: '排队中',
  running: '运行中',
  success: '成功',
  failed: '失败',
  canceled: '已取消',
  partial_success: '部分成功',
}

export function taskStatusTagType(
  status: TaskStatus,
): 'primary' | 'success' | 'info' | 'warning' | 'danger' {
  switch (status) {
    case 'pending':
      return 'info'
    case 'running':
      return 'primary'
    case 'success':
      return 'success'
    case 'failed':
      return 'danger'
    case 'canceled':
      return 'info'
    case 'partial_success':
      return 'warning'
    default:
      return 'info'
  }
}

export function taskKindLabel(kind: string): string {
  return TASK_KIND_LABELS[kind] ?? kind
}

export function taskStatusLabel(status: TaskStatus): string {
  return TASK_STATUS_LABELS[status] ?? status
}

export function isTaskActive(status: TaskStatus): boolean {
  return status === 'pending' || status === 'running'
}

/** 档位时长秒数的中文展示：整小时/整分钟优先。 */
export function formatDurationSeconds(seconds?: number): string {
  if (!seconds || seconds <= 0) return '默认时长'
  if (seconds >= 3600 && seconds % 3600 === 0) return `${seconds / 3600} 小时`
  if (seconds >= 60 && seconds % 60 === 0) return `${seconds / 60} 分钟`
  return `${seconds} 秒`
}

export function describeProfileTools(
  tools: { name: string; duration?: number; args?: string[] }[],
): string {
  if (!tools.length) return '—'
  return tools
    .map((tool) => {
      const duration = tool.duration && tool.duration > 0 ? `（${formatDurationSeconds(tool.duration)}）` : ''
      const args = tool.args && tool.args.length ? ` ${tool.args.join(' ')}` : ''
      return `${tool.name}${duration}${args}`
    })
    .join(' + ')
}
