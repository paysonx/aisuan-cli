import test from 'node:test'
import assert from 'node:assert/strict'
import {
  normalizeSteps, formatElapsedSeconds, stepTiming, totalDurationSeconds,
  parseErrorModules, collectErrorModules, errorModulesForStep, parseReviewDetail,
  isExitCode2Failure, isTruncatedLog, extractRunId, taskForStep, collectReportStep,
  deriveDefaultSelectedStep, STEP_RUN_KINDS, stepRunLabel, deriveOverallState,
  deliveryProgress, errorModuleCount, deriveNextAction, deriveStepExplanation,
} from '../src/utils/delivery.ts'

const T0 = '2026-12-25T00:22:53Z'
const T1 = '2026-12-25T00:26:05Z'
const st = (step, status, detail = '', started_at, updated_at) => ({
  machine_id: 'n-1', step, status, detail, started_at, updated_at: updated_at ?? '',
})
const allPending = () => normalizeSteps([], 'n-1')
const withSteps = (patch) => {
  const list = allPending()
  for (const [step, state] of Object.entries(patch)) {
    const i = list.findIndex((s) => s.step === step)
    list[i] = { ...list[i], ...state }
  }
  return list
}
const allSuccess = () => withSteps(Object.fromEntries(
  ['precheck', 'collect', 'stress-plan', 'stress', 'second-collect', 'review']
    .map((step) => [step, { status: 'success', detail: '命令完成（退出码 0）', started_at: T0, updated_at: T1 }]),
))
const ctx = (over = {}) => ({
  canRunFlow: true, canReview: true, hasCredentials: true,
  collectReport: null, hasLatestReport: false, ...over,
})

test('normalizeSteps 固定六步且 pending 丢弃时间', () => {
  const out = normalizeSteps([st('collect', 'pending', '', T0, T1)], 'n-1')
  assert.deepEqual(out.map((s) => s.step), [
    'precheck', 'collect', 'stress-plan', 'stress', 'second-collect', 'review',
  ])
  const collect = out.find((s) => s.step === 'collect')
  assert.equal(collect.started_at, undefined)
  assert.equal(collect.updated_at, '')
  assert.equal(out[0].status, 'pending')
})

test('formatElapsedSeconds', () => {
  assert.equal(formatElapsedSeconds(0), '0 秒')
  assert.equal(formatElapsedSeconds(12), '12 秒')
  assert.equal(formatElapsedSeconds(192), '3 分 12 秒')
  assert.equal(formatElapsedSeconds(3725), '1 小时 2 分 5 秒')
})

test('stepTiming 只展示真实耗时', () => {
  assert.equal(stepTiming(st('collect', 'pending', '', T0, T1), Date.parse(T0)), null)
  assert.equal(stepTiming(st('review', 'review', '', T0, T1), Date.parse(T0)), null)
  assert.equal(stepTiming(st('collect', 'success', '', undefined, T1), Date.parse(T1)), null)
  assert.equal(stepTiming(st('collect', 'success', '', T1, T0), Date.parse(T1)), null)
  const running = stepTiming(st('collect', 'running', '', T0, T0), Date.parse(T0) + 105_000)
  assert.equal(running.durationSeconds, 105)
  assert.equal(running.durationText, '1 分 45 秒')
  assert.equal(running.live, true)
  const done = stepTiming(st('collect', 'success', '', T0, '2026-12-25T00:24:54Z'), Date.parse(T0))
  assert.equal(done.durationSeconds, 121)
  assert.equal(done.durationText, '2 分 1 秒')
  assert.equal(done.live, false)
})

test('totalDurationSeconds 累加已知耗时', () => {
  const steps = withSteps({
    precheck: { status: 'success', started_at: T0, updated_at: T1 },
    collect: { status: 'running', started_at: T0 },
    'stress-plan': { status: 'pending', started_at: T0, updated_at: T1 },
  })
  assert.equal(totalDurationSeconds(steps, Date.parse(T0) + 105_000), 297)
})

test('异常模块解析、排序与报告优先', () => {
  assert.deepEqual(parseErrorModules('部分成功：异常模块 psu、bmc'), ['bmc', 'psu'])
  assert.deepEqual(parseErrorModules('部分成功（退出码 2）'), [])
  assert.deepEqual(
    collectErrorModules({ modules: { raid: { status: 'error' }, bmc: { status: 'missing' }, psu: { status: 'error' }, cpu: { status: 'ok' } } }),
    ['bmc', 'psu', 'raid'],
  )
  assert.deepEqual(collectErrorModules({ modules: { bmc: { status: 'warning' }, gpu: { status: 'unsupported' } } }), ['bmc', 'gpu'])
  assert.deepEqual(
    errorModulesForStep('collect', '部分成功：异常模块 bmc', { modules: { psu: { status: 'error' } } }),
    ['psu'],
  )
  assert.deepEqual(errorModulesForStep('collect', '部分成功：异常模块 bmc', null), ['bmc'])
  assert.deepEqual(errorModulesForStep('second-collect', '部分成功：异常模块 bmc、psu', null), ['bmc', 'psu'])
})

test('复核 detail 解析、退出码 2 与日志截断', () => {
  assert.deepEqual(parseReviewDetail('复核结论：fail；缺少 BMC 证据'), { conclusion: 'fail', note: '缺少 BMC 证据' })
  assert.deepEqual(parseReviewDetail('复核结论：pass'), { conclusion: 'pass', note: '' })
  assert.deepEqual(parseReviewDetail(''), { conclusion: '', note: '' })
  assert.equal(isExitCode2Failure('执行失败（退出码 2）'), true)
  assert.equal(isExitCode2Failure('执行失败（退出码 1）'), false)
  assert.equal(isTruncatedLog('…(截断)…\nlog'), true)
  assert.equal(isTruncatedLog('plain log'), false)
  assert.equal(extractRunId(st('collect', 'success'), { run_dir: '/var/lib/aisuan/runs/delivery/07E5910_P11B057522/001' }), '001')
  assert.equal(extractRunId(st('stress-plan', 'success', '档位 burn-30m，运行目录 /var/lib/aisuan/runs/delivery/07E5910_P11B057522/002')), '002')
  assert.equal(extractRunId(st('stress', 'running'), null), '')
})

test('taskForStep 按 kind 取最新任务并优先 taskDetail；collectReportStep 仅 collect', () => {
  const tasks = [
    { id: 6, machine_id: 'n-1', kind: 'stress', status: 'failed', created_at: T0, updated_at: T1, log: 'old' },
    { id: 9, machine_id: 'n-1', kind: 'collect', status: 'success', created_at: T0, updated_at: T1, log: 'c' },
    { id: 3, machine_id: 'n-1', kind: 'stress', status: 'failed', created_at: T0, updated_at: T1, log: 'older' },
  ]
  assert.equal(taskForStep('stress-plan', tasks).id, 6)
  assert.equal(taskForStep('stress', tasks).id, 6)
  assert.equal(taskForStep('collect', tasks).id, 9)
  assert.equal(taskForStep('review', tasks), null)
  const detail = { ...tasks[0], log: 'fresh' }
  assert.equal(taskForStep('stress', tasks, detail).log, 'fresh')
  assert.equal(collectReportStep('collect'), 'collect')
  assert.equal(collectReportStep('second-collect'), null)
  assert.equal(collectReportStep('review'), null)
})

test('run 按钮文案与 runKind 映射', () => {
  assert.equal(STEP_RUN_KINDS['stress-plan'], 'stress')
  assert.equal(STEP_RUN_KINDS.review, 'report')
  assert.equal(stepRunLabel('collect', 'pending'), '开始首次采集')
  assert.equal(stepRunLabel('collect', 'partial_success'), '重试异常模块')
  assert.equal(stepRunLabel('second-collect', 'failed'), '重试二次采集')
  assert.equal(stepRunLabel('stress-plan', 'success'), '重新压力测试')
})

test('deriveDefaultSelectedStep 的优先级', () => {
  assert.equal(deriveDefaultSelectedStep(withSteps({
    collect: { status: 'failed' },
    stress: { status: 'running' },
  })), 'stress')
  assert.equal(deriveDefaultSelectedStep(withSteps({
    precheck: { status: 'success' },
    collect: { status: 'failed' },
    'stress-plan': { status: 'partial_success' },
  })), 'collect')
  assert.equal(deriveDefaultSelectedStep(withSteps({
    precheck: { status: 'success' },
    collect: { status: 'success' },
    'stress-plan': { status: 'success' },
    stress: { status: 'success' },
    'second-collect': { status: 'success' },
    review: { status: 'review' },
  })), 'review')
  assert.equal(deriveDefaultSelectedStep(allSuccess()), 'review')
  assert.equal(deriveDefaultSelectedStep(allPending()), 'precheck')
})

test('deriveOverallState 七条优先级', () => {
  assert.equal(deriveOverallState(allPending()).status, 'idle')
  const running = withSteps({ collect: { status: 'running' } })
  assert.deepEqual(deriveOverallState(running), {
    status: 'running', label: '执行中', tagType: 'primary',
    description: '首次采集正在执行，完成后自动刷新',
  })
  const failed = withSteps({ collect: { status: 'failed', detail: '执行失败（退出码 2）' } })
  assert.deepEqual(deriveOverallState(failed), {
    status: 'failed', label: '需要处理', tagType: 'danger',
    description: '首次采集失败：命令返回退出码 2',
  })
  const review = withSteps({
    precheck: { status: 'success' }, collect: { status: 'success' }, 'stress-plan': { status: 'success' },
    stress: { status: 'success' }, 'second-collect': { status: 'success' }, review: { status: 'review' },
  })
  assert.equal(deriveOverallState(review).status, 'awaiting_review')
  assert.equal(deriveOverallState(review).label, '待人工复核')
  const partial = withSteps({ collect: { status: 'partial_success', detail: '部分成功（退出码 2）' } })
  const report = { modules: { bmc: { status: 'error' }, psu: { status: 'error' } } }
  assert.deepEqual(deriveOverallState(partial, report), {
    status: 'partial', label: '有异常模块', tagType: 'warning',
    description: '首次采集部分成功：bmc、psu',
  })
  assert.equal(deriveOverallState(allSuccess()).status, 'done')
  assert.equal(deriveOverallState(allSuccess()).label, '交付完成')
  const inProgress = withSteps({ precheck: { status: 'success' } })
  assert.equal(deriveOverallState(inProgress).status, 'in_progress')
  assert.equal(deriveOverallState(inProgress).description, '已完成 1/6，下一步：首次采集')
})

test('deliveryProgress 与 errorModuleCount', () => {
  const steps = withSteps({
    precheck: { status: 'success' },
    collect: { status: 'partial_success', detail: '部分成功：异常模块 bmc、psu' },
    'second-collect': { status: 'partial_success', detail: '部分成功：异常模块 raid、bmc' },
  })
  assert.deepEqual(deliveryProgress(steps), { done: 3, total: 6, percent: 50 })
  assert.equal(errorModuleCount(steps, { modules: { bmc: { status: 'error' }, psu: { status: 'error' } } }), 3)
})

test('deriveNextAction 主操作与权限/凭据', () => {
  const running = withSteps({ collect: { status: 'running' } })
  assert.deepEqual(
    (({ kind, label, step }) => ({ kind, label, step }))(deriveNextAction(running, ctx())),
    { kind: 'view-log', label: '查看运行日志', step: 'collect' },
  )
  const failed = withSteps({ collect: { status: 'failed' } })
  assert.equal(deriveNextAction(failed, ctx()).label, '重试首次采集')
  assert.equal(deriveNextAction(failed, ctx()).runKind, 'collect')
  assert.equal(deriveNextAction(failed, ctx()).disabled, false)
  assert.equal(deriveNextAction(failed, ctx({ canRunFlow: false })).label, '查看失败原因')
  assert.equal(deriveNextAction(failed, ctx({ canRunFlow: false })).kind, 'focus-step')
  assert.equal(deriveNextAction(failed, ctx({ hasCredentials: false })).disabled, true)
  assert.equal(deriveNextAction(failed, ctx({ hasCredentials: false })).disabledReason, '请先登记 SSH 凭据')

  const partial = withSteps({ collect: { status: 'partial_success' } })
  const report = { modules: { bmc: { status: 'error' }, psu: { status: 'error' } } }
  const retry = deriveNextAction(partial, ctx({ collectReport: report }))
  assert.equal(retry.kind, 'retry-error-modules')
  assert.equal(retry.label, '重试异常模块')
  assert.equal(retry.step, 'collect')
  assert.equal(deriveNextAction(partial, ctx()).label, '全量重新采集')

  const review = withSteps({
    precheck: { status: 'success' }, collect: { status: 'success' }, 'stress-plan': { status: 'success' },
    stress: { status: 'success' }, 'second-collect': { status: 'success' }, review: { status: 'review' },
  })
  assert.equal(deriveNextAction(review, ctx()).label, '填写复核结论')
  assert.equal(deriveNextAction(review, ctx({ canReview: false })).label, '查看复核要求')
  assert.equal(deriveNextAction(review, ctx({ canReview: false })).kind, 'focus-step')

  assert.equal(deriveNextAction(allPending(), ctx({ canRunFlow: false })).kind, 'none')
  assert.equal(deriveNextAction(allPending(), ctx({ canRunFlow: false })).hint, '等待管理员或操作员执行预检查。')

  const done = allSuccess()
  assert.equal(deriveNextAction(done, ctx({ hasLatestReport: true })).label, '下载最新报告')
  assert.equal(deriveNextAction(done, ctx({ hasLatestReport: true })).kind, 'download-report')
  const gen = deriveNextAction(done, ctx())
  assert.equal(gen.label, '生成验收报告')
  assert.equal(gen.step, 'review')
  assert.equal(gen.runKind, 'report')
})

test('deriveStepExplanation 文案、影响与权限', () => {
  const c = { canRunFlow: true, canReview: true, collectReport: null }
  assert.deepEqual(deriveStepExplanation(st('collect', 'pending'), c), {
    what: '尚未执行。', impact: '', next: '预检查完成后可开始首次采集。',
    serverDetail: '服务端未提供补充说明',
  })
  assert.equal(deriveStepExplanation(st('collect', 'running', '执行中：aisuan collect --json'), c).what,
    '正在执行：aisuan collect --json')
  assert.equal(deriveStepExplanation(st('collect', 'failed', '执行失败（退出码 2）'), c).what,
    '首次采集命令返回退出码 2（存在异常模块），但本次未生成结构化报告（旧记录）。')
  const report = { modules: { bmc: { status: 'error' }, psu: { status: 'error' } } }
  const partial = deriveStepExplanation(st('collect', 'partial_success', '部分成功（退出码 2）'), { ...c, collectReport: report })
  assert.equal(partial.what, '部分模块采集异常：bmc、psu；其余模块已完成。')
  assert.equal(partial.impact, '验收报告会缺少这些模块的证据；重试异常模块只会重采这些模块，不会覆盖已成功模块。')
  assert.equal(partial.next, '点击“重试异常模块”只重采 bmc、psu；或“全量重新采集”。')
  assert.equal(deriveStepExplanation(st('collect', 'partial_success', '部分成功（退出码 2）'), c).next,
    '未读取到采集结果，无法只重试异常模块，请“全量重新采集”。')
  const second = deriveStepExplanation(st('second-collect', 'partial_success', '部分成功：异常模块 bmc、psu'), c)
  assert.equal(second.what, '部分模块二次采集异常：bmc、psu')
  assert.equal(second.impact, '二次采集未完全成功；当前后端不保存二次采集报告，也不支持只重试异常模块。')
  const review = deriveStepExplanation(st('review', 'review'), c)
  assert.equal(review.what, '报告已生成，等待人工复核。')
  assert.equal(deriveStepExplanation(st('review', 'review'), { ...c, canReview: false }).next, '等待管理员或审核员复核。')
  const failedReview = deriveStepExplanation(st('review', 'failed', '复核结论：fail；缺少证据'), c)
  assert.equal(failedReview.what, '人工复核未通过。备注：缺少证据')
  assert.equal(failedReview.next, '修改后重新提交复核结论。')
  const unknown = deriveStepExplanation(st('stress', 'failed', '自定义错误'), c)
  assert.equal(unknown.what, '自定义错误')
  assert.equal(unknown.serverDetail, '自定义错误')
  assert.equal(unknown.next, '查看任务日志后重试。')
})
