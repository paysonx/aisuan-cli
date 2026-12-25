import type {
  DeliveryStep,
  StepStatus,
  DeliveryStepState,
  Task,
  RunStepKind,
  CollectReport,
  TaskStatus,
} from '@/types/api'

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

export interface StepTiming {
  startedAt: string
  updatedAt: string
  durationSeconds: number
  durationText: string
  live: boolean
}

export interface OverallState {
  status: 'running' | 'failed' | 'awaiting_review' | 'partial' | 'done' | 'in_progress' | 'idle'
  label: string
  tagType: 'primary' | 'success' | 'info' | 'warning' | 'danger'
  description: string
}

export interface NextActionContext {
  canRunFlow: boolean
  canReview: boolean
  hasCredentials: boolean
  collectReport?: CollectReport | null
  hasLatestReport: boolean
}

export type DeliveryActionKind =
  | 'view-log'
  | 'focus-step'
  | 'run-step'
  | 'retry-error-modules'
  | 'download-report'
  | 'none'

export interface DeliveryAction {
  kind: DeliveryActionKind
  label: string
  step: DeliveryStep | null
  runKind?: RunStepKind
  disabled: boolean
  disabledReason: string
  hint: string
}

export interface StepExplanation {
  what: string
  impact: string
  next: string
  serverDetail: string
}

export const STEP_RUN_KINDS: Record<DeliveryStep, RunStepKind> = {
  precheck: 'precheck',
  collect: 'collect',
  'stress-plan': 'stress',
  stress: 'stress',
  'second-collect': 'second-collect',
  review: 'report',
}

type RunLabelSet = { pending: string; retry: string; rerun: string; partial?: string }

const STEP_RUN_LABELS: Record<DeliveryStep, RunLabelSet> = {
  precheck: { pending: '执行预检查', retry: '重试预检查', rerun: '重新预检查' },
  collect: {
    pending: '开始首次采集',
    retry: '重试首次采集',
    rerun: '重新首次采集',
    partial: '重试异常模块',
  },
  'stress-plan': { pending: '开始压力测试', retry: '重试压力测试', rerun: '重新压力测试' },
  stress: { pending: '开始压力测试', retry: '重试压力测试', rerun: '重新压力测试' },
  'second-collect': {
    pending: '开始二次采集',
    retry: '重试二次采集',
    rerun: '重新二次采集',
  },
  review: { pending: '生成验收报告', retry: '重新生成验收报告', rerun: '重新生成验收报告' },
}

const STEP_TASK_KINDS: Record<DeliveryStep, string[]> = {
  precheck: ['precheck'],
  collect: ['collect'],
  'stress-plan': ['stress'],
  stress: ['stress'],
  'second-collect': ['second-collect'],
  review: [],
}

function parseTimestamp(value?: string): number | null {
  if (!value) return null
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : null
}

function emptyState(step: DeliveryStep): DeliveryStepState {
  return { machine_id: '', step, status: 'pending', updated_at: '' }
}

function orderedDeliveryStates(steps: DeliveryStepState[]): DeliveryStepState[] {
  const byStep = new Map<DeliveryStep, DeliveryStepState>()
  for (const state of steps) {
    if (DELIVERY_STEPS.includes(state.step)) byStep.set(state.step, state)
  }
  return DELIVERY_STEPS.map((step) => byStep.get(step) ?? emptyState(step))
}

function lastPathSegment(path: string): string {
  const cleaned = path.trim().replace(/[\\/]+$/, '').replace(/[，。；;,）)】\]]+$/, '')
  if (!cleaned) return ''
  const segments = cleaned.split(/[\\/]/)
  const segment = segments[segments.length - 1] ?? ''
  return segment === '.' || segment === '..' ? '' : segment
}

export function normalizeSteps(steps: DeliveryStepState[], machineId: string): DeliveryStepState[] {
  const byStep = new Map<DeliveryStep, DeliveryStepState>()
  for (const state of steps) {
    if (DELIVERY_STEPS.includes(state.step)) byStep.set(state.step, state)
  }
  return DELIVERY_STEPS.map((step) => {
    const state = byStep.get(step)
    if (!state) return { machine_id: machineId, step, status: 'pending', updated_at: '' }
    if (state.status === 'pending') {
      return { ...state, machine_id: state.machine_id || machineId, started_at: undefined, updated_at: '' }
    }
    return { ...state, machine_id: state.machine_id || machineId }
  })
}

export function formatElapsedSeconds(seconds: number): string {
  const total = Math.max(0, Math.floor(seconds))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const secs = total % 60
  const parts: string[] = []
  if (hours > 0) parts.push(`${hours} 小时`)
  if (minutes > 0) parts.push(`${minutes} 分`)
  if (secs > 0 || parts.length === 0) parts.push(`${secs} 秒`)
  return parts.join(' ')
}

export function stepTiming(state: DeliveryStepState, nowMs: number): StepTiming | null {
  if (state.status === 'pending' || state.status === 'review') return null
  const startMs = parseTimestamp(state.started_at)
  if (startMs === null) return null
  if (state.status === 'running') {
    const durationSeconds = Math.max(0, Math.floor((nowMs - startMs) / 1000))
    return {
      startedAt: state.started_at as string,
      updatedAt: state.started_at as string,
      durationSeconds,
      durationText: formatElapsedSeconds(durationSeconds),
      live: true,
    }
  }
  const endMs = parseTimestamp(state.updated_at)
  if (endMs === null || endMs < startMs) return null
  const durationSeconds = Math.floor((endMs - startMs) / 1000)
  return {
    startedAt: state.started_at as string,
    updatedAt: state.updated_at,
    durationSeconds,
    durationText: formatElapsedSeconds(durationSeconds),
    live: false,
  }
}

export function totalDurationSeconds(steps: DeliveryStepState[], nowMs: number): number {
  return steps.reduce((sum, state) => {
    const timing = stepTiming(state, nowMs)
    return sum + (timing ? timing.durationSeconds : 0)
  }, 0)
}

export function parseErrorModules(detail?: string): string[] {
  if (!detail) return []
  const match = detail.match(/异常模块(?:为)?\s*[：:]?\s*([^；;。（(]+)/)
  if (!match) return []
  const modules = match[1]
    .split(/[、,，\s]+/)
    .map((item) => item.trim())
    .filter(Boolean)
  return Array.from(new Set(modules)).sort()
}

export function collectErrorModules(report?: CollectReport | null): string[] {
  if (!report?.modules) return []
  return Object.entries(report.modules)
    .filter(([, module]) => Boolean(module?.status) && module.status !== 'ok')
    .map(([name]) => name)
    .sort()
}

export function errorModulesForStep(
  step: DeliveryStep,
  detail: string | undefined,
  report?: CollectReport | null,
): string[] {
  if (step === 'collect' && report) {
    const reportErrors = collectErrorModules(report)
    if (reportErrors.length > 0) return reportErrors
    if (report.modules) return []
  }
  return parseErrorModules(detail)
}

export function parseReviewDetail(detail?: string): { conclusion: 'pass' | 'fail' | ''; note: string } {
  const raw = detail?.trim() ?? ''
  const match = raw.match(/^复核结论[：:]\s*(pass|fail)(?:\s*[；;]\s*([\s\S]*))?/)
  if (!match) return { conclusion: '', note: '' }
  return {
    conclusion: match[1] as 'pass' | 'fail',
    note: (match[2] ?? '').trim(),
  }
}

export function isExitCode2Failure(detail?: string): boolean {
  return /执行失败[（(]退出码\s*2[）)]/.test(detail ?? '')
}

export function isTruncatedLog(log?: string): boolean {
  return typeof log === 'string' && (log.includes('…(截断)…') || log.includes('...(截断)...'))
}

export function extractRunId(state: DeliveryStepState, collectReport?: CollectReport | null): string {
  if (state.step === 'collect') {
    const runDir = collectReport?.run_dir?.trim() ?? ''
    return runDir ? lastPathSegment(runDir) : ''
  }
  if (state.step === 'stress-plan') {
    const match = state.detail?.match(/运行目录\s+(\S+)/)
    return match ? lastPathSegment(match[1]) : ''
  }
  return ''
}

export function taskForStep(step: DeliveryStep, tasks: Task[], taskDetail?: Task | null): Task | null {
  const kinds = STEP_TASK_KINDS[step]
  if (!kinds || kinds.length === 0) return null
  const merged = new Map<number, Task>()
  for (const task of tasks) merged.set(task.id, task)
  if (taskDetail) merged.set(taskDetail.id, taskDetail)
  return Array.from(merged.values())
    .filter((task) => kinds.includes(task.kind))
    .sort((a, b) => b.id - a.id)[0] ?? null
}

export function collectReportStep(step: DeliveryStep): 'collect' | null {
  return step === 'collect' ? 'collect' : null
}

export function stepRunLabel(step: DeliveryStep, status: StepStatus): string {
  const labels = STEP_RUN_LABELS[step]
  if (status === 'pending') return labels.pending
  if (status === 'partial_success') return labels.partial ?? labels.retry
  if (status === 'success' || status === 'review') return labels.rerun
  return labels.retry
}

export function deriveDefaultSelectedStep(steps: DeliveryStepState[]): DeliveryStep {
  const ordered = orderedDeliveryStates(steps)
  for (const status of ['running', 'failed', 'partial_success'] as const) {
    const found = ordered.find((state) => state.status === status)
    if (found) return found.step
  }
  if (ordered.find((state) => state.step === 'review')?.status === 'review') return 'review'
  const next = ordered.find((state) => state.status !== 'success')
  return next ? next.step : 'review'
}

function failureBrief(state: DeliveryStepState): string {
  const detail = state.detail?.trim() ?? ''
  if (state.step === 'review' && detail.startsWith('复核结论：') && parseReviewDetail(detail).conclusion === 'fail') {
    return '人工复核未通过'
  }
  if (detail.includes('任务已取消')) return '任务已取消'
  if (detail.startsWith('连接节点失败') || detail.startsWith('连接节点超时')) return '无法连接节点'
  if (detail.startsWith('执行超时')) return '执行超时'
  const exitCode = detail.match(/执行失败（退出码\s*(\d+)）/)
  if (exitCode) return `命令返回退出码 ${exitCode[1]}`
  if (detail.startsWith('执行失败：')) {
    return detail.slice('执行失败：'.length).trim() || '执行失败'
  }
  return detail || '步骤执行失败'
}

export function deriveOverallState(
  steps: DeliveryStepState[],
  collectReport?: CollectReport | null,
): OverallState {
  const ordered = orderedDeliveryStates(steps)
  const running = ordered.find((state) => state.status === 'running')
  if (running) {
    return {
      status: 'running',
      label: '执行中',
      tagType: 'primary',
      description: `${STEP_LABELS[running.step]}正在执行，完成后自动刷新`,
    }
  }
  const failed = ordered.find((state) => state.status === 'failed')
  if (failed) {
    return {
      status: 'failed',
      label: '需要处理',
      tagType: 'danger',
      description: `${STEP_LABELS[failed.step]}失败：${failureBrief(failed)}`,
    }
  }
  if (ordered.find((state) => state.step === 'review')?.status === 'review') {
    return {
      status: 'awaiting_review',
      label: '待人工复核',
      tagType: 'warning',
      description: '报告已生成，等待管理员或审核员复核',
    }
  }
  const partial = ordered.find(
    (state) => (state.step === 'collect' || state.step === 'second-collect') && state.status === 'partial_success',
  )
  if (partial) {
    const modules = errorModulesForStep(partial.step, partial.detail, partial.step === 'collect' ? collectReport : null)
    return {
      status: 'partial',
      label: '有异常模块',
      tagType: 'warning',
      description: `${STEP_LABELS[partial.step]}部分成功：${modules.length ? modules.join('、') : '部分模块采集异常'}`,
    }
  }
  if (ordered.every((state) => state.status === 'success')) {
    return {
      status: 'done',
      label: '交付完成',
      tagType: 'success',
      description: '全部 6 步已完成',
    }
  }
  const finished = ordered.filter((state) => state.status === 'success').length
  if (finished > 0) {
    const next = ordered.find((state) => state.status !== 'success')
    return {
      status: 'in_progress',
      label: '进行中',
      tagType: 'info',
      description: `已完成 ${finished}/6，下一步：${next ? STEP_LABELS[next.step] : STEP_LABELS.review}`,
    }
  }
  return {
    status: 'idle',
    label: '待开始',
    tagType: 'info',
    description: '尚未执行交付步骤',
  }
}

export function deliveryProgress(steps: DeliveryStepState[]): { done: number; total: number; percent: number } {
  const ordered = orderedDeliveryStates(steps)
  const total = DELIVERY_STEPS.length
  const done = ordered.filter((state) => state.status === 'success' || state.status === 'partial_success').length
  return { done, total, percent: Math.round((done / total) * 100) }
}

export function errorModuleCount(steps: DeliveryStepState[], collectReport?: CollectReport | null): number {
  const ordered = orderedDeliveryStates(steps)
  const modules = new Set<string>()
  for (const step of ['collect', 'second-collect'] as const) {
    const state = ordered.find((item) => item.step === step)
    if (!state || (state.status !== 'partial_success' && state.status !== 'failed')) continue
    for (const name of errorModulesForStep(step, state.detail, step === 'collect' ? collectReport : null)) {
      modules.add(name)
    }
  }
  return modules.size
}

function noAction(hint: string, step: DeliveryStep | null = null): DeliveryAction {
  return { kind: 'none', label: '', step, disabled: false, disabledReason: '', hint }
}

export function deriveNextAction(steps: DeliveryStepState[], ctx: NextActionContext): DeliveryAction {
  if (!steps.length) return noAction('暂无可执行的下一步')
  const ordered = orderedDeliveryStates(steps)
  const stateOf = (step: DeliveryStep): DeliveryStepState =>
    ordered.find((state) => state.step === step) ?? emptyState(step)
  const plain = (kind: DeliveryAction['kind'], label: string, step: DeliveryStep | null, hint = ''): DeliveryAction => ({
    kind, label, step, disabled: false, disabledReason: '', hint,
  })
  const gated = (action: DeliveryAction): DeliveryAction => {
    if (!ctx.hasCredentials) {
      return { ...action, disabled: true, disabledReason: '请先登记 SSH 凭据' }
    }
    return action
  }
  const runAction = (step: DeliveryStep, label: string, runKind: RunStepKind, hint = ''): DeliveryAction =>
    gated({
      kind: 'run-step', label, step, runKind,
      disabled: false, disabledReason: '', hint,
    })

  const running = ordered.find((state) => state.status === 'running')
  if (running) {
    return plain('view-log', '查看运行日志', running.step, `${STEP_LABELS[running.step]}正在执行，完成后自动刷新`)
  }
  const failed = ordered.find((state) => state.status === 'failed')
  if (failed) {
    if (failed.step === 'review') {
      return plain('focus-step', ctx.canReview ? '重新提交复核结论' : '查看复核结果', 'review')
    }
    if (ctx.canRunFlow) {
      return runAction(failed.step, `重试${STEP_LABELS[failed.step]}`, STEP_RUN_KINDS[failed.step])
    }
    return plain('focus-step', '查看失败原因', failed.step)
  }
  const collect = stateOf('collect')
  if (collect.status === 'partial_success') {
    if (!ctx.canRunFlow) return plain('focus-step', '查看异常模块', 'collect')
    const errors = ctx.collectReport ? collectErrorModules(ctx.collectReport) : []
    if (errors.length > 0) {
      return gated({
        kind: 'retry-error-modules',
        label: '重试异常模块',
        step: 'collect',
        runKind: STEP_RUN_KINDS.collect,
        disabled: false,
        disabledReason: '',
        hint: '',
      })
    }
    return runAction(
      'collect',
      '全量重新采集',
      STEP_RUN_KINDS.collect,
      '未读取到采集结果，无法只重试异常模块，将全量重新采集。',
    )
  }
  const second = stateOf('second-collect')
  if (second.status === 'partial_success') {
    if (!ctx.canRunFlow) return plain('focus-step', '查看异常模块', 'second-collect')
    return runAction('second-collect', '重试二次采集', STEP_RUN_KINDS['second-collect'])
  }
  const review = stateOf('review')
  if (review.status === 'review') {
    return plain('focus-step', ctx.canReview ? '填写复核结论' : '查看复核要求', 'review')
  }
  const pending = ordered.find((state) => state.status === 'pending')
  if (pending) {
    let label: string
    let target: DeliveryStep = pending.step
    let runKind: RunStepKind = STEP_RUN_KINDS[pending.step]
    switch (pending.step) {
      case 'precheck':
        label = '执行预检查'
        break
      case 'collect':
        label = '开始首次采集'
        break
      case 'stress-plan':
      case 'stress':
        label = '开始压力测试'
        target = 'stress'
        runKind = 'stress'
        break
      case 'second-collect':
        label = '开始二次采集'
        break
      case 'review':
        label = '生成验收报告'
        runKind = 'report'
        break
    }
    if (!ctx.canRunFlow) {
      return noAction(`等待管理员或操作员${label}。`, target)
    }
    return runAction(target, label, runKind)
  }
  if (ctx.hasLatestReport) {
    return plain('download-report', '下载最新报告', null)
  }
  if (ctx.canRunFlow) {
    return runAction('review', '生成验收报告', 'report')
  }
  return noAction('等待管理员或操作员生成验收报告。', 'review')
}

function extractTechnicalFailure(detail: string): string | null {
  const prefixes = [
    '采集报告解析失败',
    '读取历史采集报告失败',
    '合并采集报告失败',
    '采集报告生成失败',
    '采集报告保存失败',
    '采集报告写入失败',
  ]
  for (const prefix of prefixes) {
    if (detail.startsWith(prefix)) {
      return detail.slice(prefix.length).replace(/^[：:]\s*/, '').trim()
    }
  }
  return null
}

export function deriveStepExplanation(
  state: DeliveryStepState,
  ctx: { canRunFlow: boolean; canReview: boolean; collectReport?: CollectReport | null },
): StepExplanation {
  const { step, status } = state
  const detail = state.detail?.trim() ?? ''
  const serverDetail = detail || '服务端未提供补充说明'
  const canRunFlow = ctx.canRunFlow
  const canReview = ctx.canReview
  const report = ctx.collectReport ?? null
  let what = ''
  let impact = ''
  let next = ''

  if (status === 'pending') {
    what = '尚未执行。'
    if (!canRunFlow) {
      next = '需管理员或操作员处理。'
    } else {
      switch (step) {
        case 'precheck':
          next = '点击“执行预检查”开始交付。'
          break
        case 'collect':
          next = '预检查完成后可开始首次采集。'
          break
        case 'stress-plan':
          next = '先在“压测计划”选择压测档位。'
          break
        case 'stress':
          next = '档位选定后可开始压力测试。'
          break
        case 'second-collect':
          next = '压力测试完成后可执行二次采集。'
          break
        case 'review':
          next = '生成验收报告后进入人工复核。'
          break
      }
    }
  } else if (status === 'running') {
    const stripped = detail.replace(/^执行中[：:]\s*/, '').trim()
    what = stripped ? `正在执行：${stripped}` : '正在执行。'
    next = '等待完成，页面会自动刷新；可在下方任务日志查看输出。'
  } else if (status === 'success') {
    switch (step) {
      case 'precheck':
        what = '预检查已完成。'
        next = canRunFlow ? '可开始首次采集。' : '等待管理员或操作员开始首次采集。'
        break
      case 'collect': {
        what = '采集命令已完成（退出码 0）。'
        if (report?.modules && Object.keys(report.modules).length > 0) {
          what += `${Object.keys(report.modules).length} 个模块，异常 ${collectErrorModules(report).length} 个。`
        }
        next = canRunFlow
          ? report
            ? '可“查看采集结果”，或继续下一步。'
            : '可继续下一步。'
          : '等待管理员或操作员查看采集结果并继续后续步骤。'
        break
      }
      case 'stress-plan':
        what = detail ? `压测计划已生成：${detail}` : '压测计划已生成。'
        next = canRunFlow ? '可开始压力测试。' : '等待管理员或操作员开始压力测试。'
        break
      case 'stress':
        what = '压力测试已完成。'
        next = canRunFlow ? '可继续二次采集。' : '等待管理员或操作员继续二次采集。'
        break
      case 'second-collect':
        what = '二次采集已完成。'
        next = canRunFlow ? '可继续后续流程；报告生成后进入人工复核。' : '等待管理员或操作员继续后续流程。'
        break
      case 'review': {
        const parsed = parseReviewDetail(detail)
        what = '复核通过。' + (parsed.note ? `备注：${parsed.note}` : '')
        next = '交付完成，可下载验收报告。'
        break
      }
    }
  } else if (status === 'partial_success') {
    if (step === 'collect') {
      const modules = errorModulesForStep('collect', detail, report)
      const reportErrors = report ? collectErrorModules(report) : []
      what = modules.length
        ? `部分模块采集异常：${modules.join('、')}；其余模块已完成。`
        : '部分模块采集异常（退出码 2）。'
      impact = '验收报告会缺少这些模块的证据；重试异常模块只会重采这些模块，不会覆盖已成功模块。'
      if (!canRunFlow) {
        next = '需管理员或操作员重试异常模块。'
      } else if (reportErrors.length > 0) {
        next = `点击“重试异常模块”只重采 ${reportErrors.join('、')}；或“全量重新采集”。`
      } else {
        next = '未读取到采集结果，无法只重试异常模块，请“全量重新采集”。'
      }
    } else if (step === 'second-collect') {
      const modules = parseErrorModules(detail)
      what = modules.length ? `部分模块二次采集异常：${modules.join('、')}` : '部分模块二次采集异常。'
      impact = '二次采集未完全成功；当前后端不保存二次采集报告，也不支持只重试异常模块。'
      next = canRunFlow ? '可重新执行二次采集；或回到首次采集查看/重试异常模块。' : '需管理员或操作员重试二次采集。'
    } else {
      what = '部分成功。'
      next = canRunFlow ? '可查看任务日志后重试。' : '需管理员或操作员处理。'
    }
  } else if (status === 'review') {
    if (step === 'review') {
      what = '报告已生成，等待人工复核。'
      impact = '复核通过后交付完成；复核不通过将标记失败并要求整改。'
      next = canReview ? '在下方填写复核结论与备注。' : '等待管理员或审核员复核。'
    } else {
      what = '等待人工复核。'
      next = canReview ? '填写复核结论。' : '等待管理员或审核员复核。'
    }
  } else if (status === 'failed') {
    const parsedReview = parseReviewDetail(detail)
    if (step === 'review' && detail.startsWith('复核结论：') && parsedReview.conclusion === 'fail') {
      what = '人工复核未通过。' + (parsedReview.note ? `备注：${parsedReview.note}` : '')
      impact = '交付未通过，需要按复核意见修正后重新复核。'
      next = canReview ? '修改后重新提交复核结论。' : '等待管理员或审核员处理。'
    } else if (isExitCode2Failure(detail) && (step === 'collect' || step === 'second-collect')) {
      if (step === 'collect') {
        what = '首次采集命令返回退出码 2（存在异常模块），但本次未生成结构化报告（旧记录）。'
        impact = '当前无法查看本次采集结果的模块明细。'
        next = canRunFlow ? '重试首次采集：新任务会按部分成功处理并保存采集结果。' : '等待管理员或操作员重试首次采集。'
      } else {
        what = '二次采集命令返回退出码 2（存在异常模块），但本次未生成结构化结果（旧记录）。'
        impact = '当前无法查看本次模块明细。'
        next = canRunFlow ? '重试二次采集。' : '等待管理员或操作员重试二次采集。'
      }
    } else if (detail.includes('任务已取消')) {
      what = '任务已取消，本步骤未完成。'
      next = canRunFlow ? `重新执行${STEP_LABELS[step]}。` : `需管理员或操作员重新执行${STEP_LABELS[step]}。`
    } else if (detail.startsWith('连接节点失败：') || detail.startsWith('连接节点超时')) {
      if (detail.startsWith('连接节点失败：')) {
        const reason = detail.slice('连接节点失败：'.length).trim()
        what = reason ? `无法连接节点：${reason}` : '无法连接节点。'
      } else {
        what = '连接节点超时。'
      }
      impact = '可能是节点离线、网络不可达或凭据失效。'
      next = canRunFlow ? '检查节点在线状态与 SSH 凭据后重试。' : '请管理员或操作员检查节点在线状态与 SSH 凭据后重试。'
    } else if (detail.startsWith('执行超时')) {
      what = '步骤执行超时。'
      impact = '该步骤尚未完成。'
      next = canRunFlow
        ? '查看任务日志定位耗时或卡住的命令，然后重试。'
        : '请管理员或操作员查看任务日志定位耗时或卡住的命令，然后重试。'
    } else if (detail.startsWith('执行失败：')) {
      what = detail
      impact = '该步骤未完成。'
      next = canRunFlow ? '查看任务日志，修复后重试。' : '请管理员或操作员查看任务日志，修复后重试。'
    } else if (/^执行失败（退出码\s*\d+）/.test(detail)) {
      const code = detail.match(/退出码\s*(\d+)/)?.[1] ?? ''
      what = `命令返回非零退出码 ${code}。`
      impact = '该步骤未完成。'
      next = canRunFlow ? '展开任务日志查看错误，修复后重试。' : '请管理员或操作员展开任务日志查看错误，修复后重试。'
    } else {
      const technicalReason = extractTechnicalFailure(detail)
      if (technicalReason !== null) {
        what = technicalReason ? `采集结果处理失败：${technicalReason}` : detail
        impact = '无法生成/更新结构化采集结果。'
        next = canRunFlow
          ? '查看任务日志并重试；若持续失败需排查采集输出。'
          : '请管理员或操作员查看任务日志并重试；若持续失败需排查采集输出。'
      } else {
        what = detail || '步骤执行失败。'
        impact = '该步骤未完成。'
        next = canRunFlow ? '查看任务日志后重试。' : '请管理员或操作员查看任务日志后重试。'
      }
    }
  } else {
    what = detail || '步骤状态未知。'
    next = canRunFlow ? '查看任务日志后重试。' : '需管理员或操作员处理。'
  }

  return { what, impact, next, serverDetail }
}
