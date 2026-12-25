# 交付流程页重设计（方向 A）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 `/nodes/:id/delivery` 重写为“顶部交付总览 + 左侧步骤流水线 + 右侧步骤详情 + 验收报告 + 任务记录”，让操作员、验收人、排障者一眼看懂状态、异常与下一步。

**Architecture:** `NodeDeliveryView.vue` 继续持有全部 API 数据和操作状态；所有展示派生（整体状态、下一步主操作、步骤说明、耗时、任务关联、异常模块、日志截断判断）放进 `web/src/utils/delivery.ts` 纯函数并由 Node 内置测试覆盖；展示层拆成 `web/src/components/delivery/` 下 6 个展示组件。不改后端和 API 契约。

**Tech Stack:** Vue 3.5.48 + TypeScript 5.9.3 + Element Plus 2.14.10 + Vite 7.3.8；无新增依赖；纯函数测试用 Node 26 内置 `node --test` 直接加载 `.ts`。

**Spec:** `docs/superpowers/specs/2026-12-25-delivery-flow-redesign-design.md`

## Global Constraints

- 只改 `web/`。不得改 `internal/`、`web/src/types/api.ts`、`web/src/api/index.ts`、`web/src/views/CollectReportView.vue`，不得动另一会话的 Go WIP 或提交它；`npm run build` 会更新 `internal/gfserver/dist/`（已跟踪），提交时不要包含该目录。
- 不新增 npm 依赖，不改 `package-lock.json`；沿用 Element Plus、`web/src/styles/tokens.css` 与现有页面风格。
- `pending` 步骤不得显示任何时间/耗时（后端 `handleListSteps` 会合成 `updated_at=now`）；`review` 状态只显示“等待人工复核”，不显示耗时。
- `second-collect` 不提供“查看采集结果”，不调用 `fetchReport(id,'second-collect')`；是否支持采集结果/任务精确绑定只经 `collectReportStep(step)` / `taskForStep(step, tasks, taskDetail)` 两个入口判断，联调时只改这两个函数及其中规则表。
- 采集报告接口仅 `admin/operator` 可调用；进入本页的采集报告只按权限与状态请求 `fetchReport(machineId,'collect')`。`reviewer` / `viewer` 不显示执行按钮和采集结果链接。
- 任务日志只保留尾部 8KB；含 `…(截断)…` 时必须显示“仅显示最近 8KB 日志”，不得声称完整日志；所有未识别的 `detail` 必须原样出现在“服务端说明”。
- 提交中或有活动任务时所有执行按钮禁用；节点缺少凭据（`detail.has_credentials === false`）时所有执行类按钮禁用并提示“请先登记 SSH 凭据”，不得伪造可点按钮（无权限用文字提示）。
- 步骤项用原生 `<button type="button">` + `aria-current="step"`；状态同时用图标 + 文案 + 颜色表达；支持 1440/1024/768/375px 无页面级横向溢出。
- 文案规则以 spec 的“数据与派生逻辑 → 整体状态 / 下一步主操作 / 步骤详情文案规则”表为准；实现时所有固定中文文案与 spec 完全一致。

## Review Focus

- `pending` 步骤即使后端带 `started_at/updated_at`，也不得显示时间或耗时；`review` 状态不显示耗时。测试：`normalizeSteps` / `stepTiming` 的 pending、review 用例。
- 旧失败记录 `执行失败（退出码 2）` 的 `collect` / `second-collect` 没有报告：不得显示“查看采集结果”或“重试异常模块”，只能全量重试并有“旧记录”说明。测试：`isExitCode2Failure`、`deriveNextAction`、`deriveStepExplanation`。
- `second-collect` 任何状态都没有采集结果入口/报告请求；只有 `collect` 能返回 `'collect'`。测试：`collectReportStep`。
- reviewer/viewer 不出现执行或查看采集结果按钮；主操作退化为说明文字。测试：`deriveNextAction` 的 `canRunFlow:false` / `canReview:false` 用例。
- 日志截断识别不能漏（`…(截断)…` 前缀）；任务关联必须按最新 `id` 取对应 kind，`stress-plan`/`stress` 都映射 `stress`，`review` 没有关联任务。测试：`isTruncatedLog`、`taskForStep`。
- 无凭据时执行类主操作必须 `disabled:true, disabledReason:'请先登记 SSH 凭据'`，有权限但无凭据不能提交。测试：`deriveNextAction`。
- 初始步骤选择优先级（running > failed > partial > review 状态 > 第一个非 success > 最后一步）不能被轮询/刷新重置；机器切换必须重置选择、日志、表单与档位。测试：`deriveDefaultSelectedStep`；浏览器验收覆盖刷新行为。
- 采集 `partial_success` 无报告时只能“全量重新采集”，重试异常模块前必须重新拉取报告确认非 `ok` 模块（`error/missing/warning/unsupported`）。测试：`deriveStepExplanation` 无报告用例、`errorModulesForStep`；浏览器验收覆盖按钮显隐。

---

### Task 1: 纯视图模型与单元测试

**Files:**
- Modify: `web/src/utils/delivery.ts`
- Create: `web/tests/delivery-view.test.mjs`
- Modify: `web/package.json`（仅加 `"test": "node --test tests/*.test.mjs"`）

**Interfaces:**
- Consumes: 现有 `DeliveryStep`, `StepStatus`, `DeliveryStepState`, `Task`, `RunStepKind`, `CollectReport`（`@/types/api`），现有导出 `DELIVERY_STEPS`, `STEP_LABELS`, `STEP_STATUS_LABELS`, `stepStatusTagType`, `taskKindLabel`, `taskStatusLabel`, `isTaskActive`, `describeProfileTools`。
- Produces（`web/src/utils/delivery.ts` 新增导出，签名固定）:
  - `normalizeSteps(steps: DeliveryStepState[], machineId: string): DeliveryStepState[]`
  - `formatElapsedSeconds(seconds: number): string`
  - `stepTiming(state: DeliveryStepState, nowMs: number): StepTiming | null`；`StepTiming = { startedAt: string; updatedAt: string; durationSeconds: number; durationText: string; live: boolean }`
  - `totalDurationSeconds(steps: DeliveryStepState[], nowMs: number): number`
  - `parseErrorModules(detail?: string): string[]`
  - `collectErrorModules(report?: CollectReport | null): string[]`
  - `errorModulesForStep(step: DeliveryStep, detail: string | undefined, report?: CollectReport | null): string[]`
  - `parseReviewDetail(detail?: string): { conclusion: 'pass' | 'fail' | ''; note: string }`
  - `isExitCode2Failure(detail?: string): boolean`
  - `isTruncatedLog(log?: string): boolean`
  - `extractRunId(state: DeliveryStepState, collectReport?: CollectReport | null): string`
  - `taskForStep(step: DeliveryStep, tasks: Task[], taskDetail?: Task | null): Task | null`
  - `collectReportStep(step: DeliveryStep): 'collect' | null`
  - `STEP_RUN_KINDS: Record<DeliveryStep, RunStepKind>`（`precheck`→`precheck`、`collect`→`collect`、`stress-plan`→`stress`、`stress`→`stress`、`second-collect`→`second-collect`、`review`→`report`）
  - `stepRunLabel(step: DeliveryStep, status: StepStatus): string`
  - `deriveDefaultSelectedStep(steps: DeliveryStepState[]): DeliveryStep`
  - `deriveOverallState(steps: DeliveryStepState[], collectReport?: CollectReport | null): OverallState`；`OverallState = { status: 'running'|'failed'|'awaiting_review'|'partial'|'done'|'in_progress'|'idle'; label: string; tagType: 'primary'|'success'|'info'|'warning'|'danger'; description: string }`
  - `deliveryProgress(steps: DeliveryStepState[]): { done: number; total: number; percent: number }`
  - `errorModuleCount(steps: DeliveryStepState[], collectReport?: CollectReport | null): number`
  - `deriveNextAction(steps: DeliveryStepState[], ctx: NextActionContext): DeliveryAction`；`NextActionContext = { canRunFlow: boolean; canReview: boolean; hasCredentials: boolean; collectReport?: CollectReport | null; hasLatestReport: boolean }`；`DeliveryAction = { kind: 'view-log'|'focus-step'|'run-step'|'retry-error-modules'|'download-report'|'none'; label: string; step: DeliveryStep | null; runKind?: RunStepKind; disabled: boolean; disabledReason: string; hint: string }`
  - `deriveStepExplanation(state: DeliveryStepState, ctx: { canRunFlow: boolean; canReview: boolean; collectReport?: CollectReport | null }): StepExplanation`；`StepExplanation = { what: string; impact: string; next: string; serverDetail: string }`

- [ ] **Step 1: 写失败测试 `web/tests/delivery-view.test.mjs`，并在 `web/package.json` 添加 `"test": "node --test tests/*.test.mjs"`**

```js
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
```

- [ ] **Step 2: 运行测试确认红色**

Run: `cd /root/cli-aisuan/web && npm test`
Expected: FAIL — 缺失导出 `normalizeSteps`, `stepTiming` 等（或 `npm test` 脚本不存在）。

- [ ] **Step 3: 实现 `web/src/utils/delivery.ts` 纯函数**

规则全部照 spec；关键实现点：
- `normalizeSteps`：按 `DELIVERY_STEPS` 顺序找队列记录；缺失生成 `{machine_id, step, status:'pending', updated_at:''}`；`status==='pending'` 时清空 `started_at`（设为 `undefined`）和 `updated_at`（设为 `''`）。
- `stepTiming`：`pending`/`review` 返回 `null`；`running` 只要求合法 `started_at`，耗时 `max(0, nowMs - start)`，`updatedAt=startedAt`，`live=true`；其余状态要求 `started_at`、`updated_at` 合法且 `end >= start`；`durationSeconds=Math.floor(ms/1000)`。
- `extractRunId`：仅 `collect` 从 `collectReport.run_dir` 取路径最后一段，`stress-plan` 从 detail 匹配 `运行目录\s+(\S+)` 后取路径最后一段；其余或缺失返回 `''`，不得编造。
- `taskForStep`：kind 表 `precheck:['precheck'], collect:['collect'], stress-plan:['stress'], stress:['stress'], second-collect:['second-collect'], review:[]`；合并 `tasks` 与 `taskDetail`（同 id 用 `taskDetail`），过滤 kind，按 `id` 降序取第一条。
- `collectReportStep`：仅 `step==='collect'` 返回 `'collect'`，否则 `null`。
- `stepRunLabel`：沿用现有 `RUN_LABELS`（`precheck` 执行预检查/重试预检查/重新预检查；`collect` 开始首次采集/重试首次采集/重新首次采集/partial 重试异常模块；`stress-plan` 与 `stress` 开始压力测试/重试压力测试/重新压力测试；`second-collect` 开始二次采集/重试二次采集/重新二次采集；`review` 生成验收报告/重新生成验收报告）；`partial_success` 优先 `partial` 否则 `retry`。
- `deriveDefaultSelectedStep`：按 1 running → 2 failed → 3 partial_success → 4 review 步 status==='review' → 5 第一个 status!=='success' → 6 `'review'`。
- `deriveOverallState`：严格按 spec 7 条优先级；failed 摘要用 `failureBrief`（review 失败→`人工复核未通过`；含 `任务已取消`→`任务已取消`；连接失败/超时→`无法连接节点`；`执行超时`→`执行超时`；`执行失败（退出码 N）`→`命令返回退出码 N`；`执行失败：<x>`→`<x>`；其余原 detail 或`步骤执行失败`）；partial 模块来自 `errorModulesForStep`。
- `deriveNextAction`：严格按 spec 7 条下一步规则；“无权限”返回 `kind:'none', label:'', hint:'等待管理员或操作员…'`；有权限的执行类动作在 `!hasCredentials` 时 `disabled:true, disabledReason:'请先登记 SSH 凭据'`；pending 的 `stress-plan`/`stress` 都返回 `step:'stress', runKind:'stress'`；primary `review` pending 返回 `step:'review', runKind:'report', label:'生成验收报告'`；`download-report` 返回 `step:null`；`focus-step`/`view-log` 始终可点。
- `deriveStepExplanation`：严格按 spec 文案表；`serverDetail = detail?.trim() || '服务端未提供补充说明'`；`partial_success` 的 `collect` 按“canRunFlow 且有报告非 ok 模块 / 无报告或有报告无异常 / 无权限”生成 next；`second-collect` 固定说明当前后端限制；失败的 review 只有在 detail 以 `复核结论：` 开头时按复核失败处理，否则走通用失败规则；`复核成功` 文案 `复核通过。`，有备注补 `备注：<note>`；失败 `人工复核未通过。`，有备注补 `备注：<note>`；未识别 detail 的 what 原样使用；旧退出码 2 在 canRunFlow 时按 spec 文案，无权限时 next 改为 `等待管理员或操作员重试首次采集。` / `等待管理员或操作员重试二次采集。`。

- [ ] **Step 4: 运行测试与类型检查确认绿色**

Run: `cd /root/cli-aisuan/web && npm test && npm run build`
Expected: 测试全 PASS；`vue-tsc --noEmit && vite build` 成功。若 `npm run build` 写出 `internal/gfserver/dist/`，不计入本任务提交。

- [ ] **Step 5: 提交本任务**

```bash
cd /root/cli-aisuan
git add web/src/utils/delivery.ts web/tests/delivery-view.test.mjs web/package.json
git commit -m "feat(web): add delivery view model helpers and tests"
```

---

### Task 2: 任务日志组件（日志块 / 抽屉 / 任务记录）

**Files:**
- Create: `web/src/components/delivery/DeliveryTaskLog.vue`
- Create: `web/src/components/delivery/DeliveryTaskDrawer.vue`
- Create: `web/src/components/delivery/DeliveryTaskRecords.vue`

**Interfaces:**
- Consumes: `Task`, `taskKindLabel`, `taskStatusLabel`, `taskStatusTagType`, `isTaskActive`, `isTruncatedLog`, `formatTime`。
- Produces:
  - `DeliveryTaskLog.vue` props `{ task: Task | null; loading: boolean; error: string; canRunFlow: boolean; cancelling: boolean; showTitle?: boolean }`（默认 `showTitle=true`），emits `{ retry: []; cancel: [] }`。
  - `DeliveryTaskDrawer.vue` props `{ modelValue: boolean; task: Task | null; loading: boolean; error: string; canRunFlow: boolean; cancelling: boolean }`，emits `{ 'update:modelValue': [boolean]; retry: []; cancel: [] }`。
  - `DeliveryTaskRecords.vue` props `{ tasks: Task[]; loading: boolean; error: string; hasActiveWork: boolean; tasksRefreshing: boolean }`，emits `{ open: [Task]; refresh: []; retry: [] }`。

- [ ] **Step 1: 实现 `DeliveryTaskLog.vue`**
  - `showTitle` 时头部显示 `任务 #{{ task.id }} · {{ taskKindLabel(task.kind) }}`；`pre.log-block` 显示 `task.log?.trim() || '暂无日志输出'`；`loading` 显示 `日志加载中…`；`error` 显示 `el-alert` + “重试”按钮（emit retry）；无 task 显示 `该步骤暂无任务记录`。
  - 工具按钮：`复制日志`（`navigator.clipboard.writeText(task.log ?? '')`，失败 `ElMessage.error('复制失败，请手动选择日志')`）；`下载日志`（`Blob` + `task-${task.id}.log`）；有 `canRunFlow && task && isTaskActive(task.status)` 时显示 `取消任务`（danger plain，`:loading="cancelling"`，emit cancel）。
  - `isTruncatedLog(task?.log)` 时显示徽标/提示 `仅显示最近 8KB 日志`；日志区 `pre.log-block` 等宽、可滚动、`word-break: break-word`。
- [ ] **Step 2: 实现 `DeliveryTaskDrawer.vue`**
  - `el-drawer` `:model-value="modelValue"` `@update:model-value="emit('update:modelValue', $event)"`，`size="640px"`（窄屏 CSS 92%）。
  - 标题 `任务 #{{ task?.id ?? '' }} · {{ task ? taskKindLabel(task.kind) : '' }}`；元信息行：`el-tag` 状态 `taskStatusLabel` / `taskStatusTagType`，`创建 {{ formatTime(task.created_at) }}`、`更新 {{ formatTime(task.updated_at) }}`；空态 `任务不存在或已被清理`。
  - 内嵌 `DeliveryTaskLog`（`:show-title="false"`）传 loading/error/canRunFlow/cancelling，转发 retry/cancel。
- [ ] **Step 3: 实现 `DeliveryTaskRecords.vue`**
  - 卡片标题 `任务记录`；头部有执行中自动刷新提示（`hasActiveWork` 时显示脉冲点 + `执行中，自动刷新`）和 `刷新` 按钮（`:loading="tasksRefreshing"` emit refresh）。
  - `error` 时 `el-alert` + 重试按钮；空列表显示 `暂无任务记录`；列表项展示 `#id`、`taskKindLabel`、状态 tag、`formatTime(task.updated_at)` 和 `查看日志` 链接按钮（emit open(task)）。
  - 列表不在组件内轮询；父组件负责数据。
- [ ] **Step 4: 构建验证并提交**

Run: `cd /root/cli-aisuan/web && npm run build`
Expected: 成功。
```bash
cd /root/cli-aisuan
git add web/src/components/delivery/DeliveryTaskLog.vue web/src/components/delivery/DeliveryTaskDrawer.vue web/src/components/delivery/DeliveryTaskRecords.vue
git commit -m "feat(web): add delivery task log components"
```

---

### Task 3: 交付总览与步骤流水线

**Files:**
- Create: `web/src/components/delivery/DeliverySummaryCard.vue`
- Create: `web/src/components/delivery/DeliveryStepRail.vue`

**Interfaces:**
- `DeliverySummaryCard.vue` props `{ detail: NodeDetail | null; steps: DeliveryStepState[]; collectReport: CollectReport | null; action: DeliveryAction; roleHint: string; canRunFlow: boolean; hasCredentials: boolean; busy: boolean; nowMs: number }`，emits `{ action: []; register: [] }`。
- `DeliveryStepRail.vue` props `{ steps: DeliveryStepState[]; activeStep: DeliveryStep; collectReport: CollectReport | null; canRunFlow: boolean; canReview: boolean; nowMs: number }`，emits `{ select: [DeliveryStep] }`。

- [ ] **Step 1: 实现 `DeliverySummaryCard.vue`**
  - 用纯函数计算 `overall = deriveOverallState(steps, collectReport)`、`progress = deliveryProgress(steps)`、`totalDurationSeconds(steps, nowMs)`、`errorModuleCount(steps, collectReport)`。
  - 卡片根类 `summary-card status-${overall.status}`，左侧 4px 状态色边条；标题 `交付总览`；展示 `detail.hostname`、`detail.machine_id`、`detail.ips.join('、')`、在线状态（`detail.online`）、凭据状态（`detail.has_credentials`），以及 `el-tag :type="overall.tagType"` 的 `overall.label` 与说明 `overall.description`。
  - 指标区：`进度 {{ progress.done }}/6` + `el-progress :percentage="progress.percent" :show-text="false"`；`步骤累计耗时` 值 `total > 0 ? formatElapsedSeconds(total) : '—'`，用 `el-tooltip` 说明“按各步骤开始/更新时间累计，不含人工复核等待；仅统计已知耗时的步骤”；`异常模块` 值 `errorModuleCount`。
  - 主操作：`action.kind === 'none'` 显示 `<span class="summary-hint">{{ action.hint || '暂无可执行的下一步' }}</span>`；否则渲染唯一实心主按钮 `<el-button type="primary" :disabled="busy || action.disabled" :title="action.disabledReason || undefined" @click="emit('action')">{{ action.label }}</el-button>`；`action.disabled && action.disabledReason` 时在按钮旁/下方显示原因小字。
  - 凭据警告：`detail && !hasCredentials` 时显示 warning 行 `该节点尚未登记 SSH 凭据，执行交付步骤前请先登记。`，`canRunFlow` 时显示 `去登记凭据` 按钮（emit register），否则显示 `凭据登记需由管理员或操作员完成。`；`roleHint` 非空时在卡片底部显示小字。
  - 加载/空态由父页面控制，不在卡片内请求接口。
- [ ] **Step 2: 实现 `DeliveryStepRail.vue`**
  - `items = computed(() => props.steps.map(state => ({ state, what: deriveStepExplanation(state, {canRunFlow, canReview, collectReport}).what, timing: stepTiming(state, nowMs) })))`。
  - 每项是原生 `<button type="button" class="rail-item" :class="'status-' + state.status" :aria-current="state.step===activeStep ? 'step' : undefined" @click="emit('select', state.step)">`：状态图标符号（`success` ✓、`failed` ✕、`running` ●、`partial_success` !、`review` ◷、`pending` ○，`aria-hidden="true"`）、`STEP_LABELS[step]`、`STEP_STATUS_LABELS[status]` 标签、单行摘要 `what`（省略号）、右侧耗时 `timing?.durationText`（`pending`/`review` 无 timing 不显示；`running` 可显示当前耗时）。
  - 样式：纵向时间线，选中项 `--brand-soft` 背景 + 左侧 3px `--brand` 边；失败/部分成功/待复核用 `--danger`/`--warning` 边框强调；`@media (max-width: 1023.98px)` 改为横向可滚动步骤标签（`overflow-x:auto`，隐藏摘要/耗时或限制宽度，不产生页面级横向滚动）；`prefers-reduced-motion` 下取消动画。
- [ ] **Step 3: 构建验证并提交**

Run: `cd /root/cli-aisuan/web && npm run build`
Expected: 成功。
```bash
cd /root/cli-aisuan
git add web/src/components/delivery/DeliverySummaryCard.vue web/src/components/delivery/DeliveryStepRail.vue
git commit -m "feat(web): add delivery summary card and step rail"
```

---

### Task 4: 步骤详情面板

**Files:**
- Create: `web/src/components/delivery/DeliveryStepPanel.vue`

**Interfaces:**
- Consumes: `DeliveryTaskLog.vue`、`STEP_LABELS`、`STEP_STATUS_LABELS`、`stepStatusTagType`、`DELIVERY_STEPS`、`STEP_RUN_KINDS`、`stepRunLabel`、`isTaskActive`（给日志组件用）、`deriveStepExplanation`、`stepTiming`、`extractRunId`、`taskForStep`、`collectReportStep`、`collectErrorModules`、`errorModulesForStep`、`parseReviewDetail`、`describeProfileTools`、`formatTime` 等。
- Produces props:
```ts
{
  state: DeliveryStepState
  tasks: Task[]
  taskDetail: Task | null
  taskDetailLoading: boolean
  taskError: string
  logExpanded: boolean
  nowMs: number
  busy: boolean
  canRunFlow: boolean
  canReview: boolean
  hasCredentials: boolean
  presets: StressPreset[]
  presetsLoading: boolean
  presetsError: string
  presetName: string
  collectReport: CollectReport | null
  reviewConclusion: 'pass' | 'fail'
  reviewNote: string
  reviewSubmitting: boolean
  cancellingId: number | null
}
```
emits:
```ts
{
  run: [{ step: DeliveryStep; runKind: RunStepKind; label: string }]
  'retry-partial': []
  'view-report': []
  'toggle-log': []
  'retry-task': []
  'cancel-task': [task: Task]
  'load-presets': []
  'update:presetName': [value: string]
  'update:reviewConclusion': [value: 'pass' | 'fail']
  'update:reviewNote': [value: string]
  'submit-review': []
}
```
- [ ] **Step 1: 实现面板展示与派生**
  - 顶部标题 `{{ STEP_LABELS[state.step] }}` + 状态 tag（`STEP_STATUS_LABELS[state.status]` / `stepStatusTagType(state.status)`）+ `步骤 {{ DELIVERY_STEPS.indexOf(state.step) + 1 }}/6`。
  - 时间行：`timing = stepTiming(state, nowMs)`；`timing` 非空显示 `耗时 {{ timing.durationText }} · 开始 {{ formatTime(timing.startedAt) }}`，非 running（或 `live`）显示 `更新 {{ formatTime(timing.updatedAt) }}`；`runId = extractRunId(state, collectReport)` 非空时在同一行显示 `· run {{ runId }}`；`state.status==='review'` 显示 `等待人工复核`；`pending` 不显示任何时间/耗时。
  - `explanation = deriveStepExplanation(state, {canRunFlow, canReview, collectReport})`；固定“说明”块四行：`发生了什么：{{ explanation.what }}`、`影响：{{ explanation.impact }}`（为空不显示该行）、`下一步：{{ explanation.next }}`、`服务端说明：{{ explanation.serverDetail }}`（始终显示，含原始 detail）。
  - 任务日志区：`task = taskForStep(state.step, tasks, taskDetail)`；标题行显示 `任务日志（#{{ task.id }} · {{ taskKindLabel(task.kind) }}）` 或 `任务日志`，有 task 时显示 `展开日志`/`收起日志` 按钮（emit toggle-log）；`logExpanded` 时渲染 `<DeliveryTaskLog :show-title="false" ...>`，透传 loading/error/canRunFlow/cancelling=`cancellingId === task?.id`，转发 retry-task/cancel-task；未展开且无 task 显示 `该步骤暂无任务记录`。
- [ ] **Step 2: 实现各步骤专属操作（严格按 spec）**
  - `stress-plan`：`el-select` 档位（`:model-value="presetName"` emit update:presetName，`:loading="presetsLoading"`，`:disabled="busy || !canRunFlow"`）；显示 `selectedPreset` 的 `describeProfileTools(selectedPreset.profile.tools)`；`presetsError` 显示错误 + 重试（emit load-presets）；无预设时显示 `暂无可用档位，压测将使用默认档位 burn-30m。`；`el-select` 使用 `DEFAULT_PRESET='burn-30m'` 文案；本步骤不放执行按钮。
  - `stress`：显示 `当前选择档位：{{ presetName || 'burn-30m（默认）' }}`；`canRunFlow` 时显示运行按钮（label=`stepRunLabel('stress', state.status)`；`:disabled="busy || !hasCredentials"`；`:title="!hasCredentials ? '请先登记 SSH 凭据' : undefined"`；emit run `{step:'stress', runKind:'stress', label}`）；否则显示 `需要管理员或操作员权限执行此步骤。`。
  - `precheck` / `second-collect`：`canRunFlow` 时一个运行按钮（label=`stepRunLabel(state.step, state.status)`，runKind=`STEP_RUN_KINDS[state.step]`，disabled/title 同上）；否则显示权限说明；`second-collect` 任何状态都不显示“查看采集结果”。
  - `collect`：
    - `canViewReport = collectReportStep(state.step) === 'collect' && (state.status === 'success' || state.status === 'partial_success') && canRunFlow && collectReport !== null`；`canViewReport` 显示 `查看采集结果` 链接按钮（emit view-report）。
    - `canRunFlow` 时：`state.status === 'partial_success'` 时，`hasReportErrors = collectReport !== null && collectErrorModules(collectReport).length > 0`；`hasReportErrors` 显示 `重试异常模块`（primary，emit retry-partial，disabled busy/!hasCredentials），并显示 `全量重新采集` 按钮（若已有重试按钮则 default，否则 primary；emit run `{step:'collect', runKind:'collect', label:'全量重新采集'}`）；无报告错误时只显示 `全量重新采集`（primary）；非 partial 时显示普通运行按钮 label=`stepRunLabel('collect', state.status)`，emit run `{step:'collect', runKind:'collect', label}`。所有执行按钮 `:disabled="busy || !hasCredentials"`，无凭据标题 `请先登记 SSH 凭据`。
    - `!canRunFlow` 时显示 `需要管理员或操作员权限执行此步骤。`（也不显示查看结果）。
  - `review`：
    - 本地 `editingReview = ref(false)`，切换 step 时置 false。
    - `pending`/`running`：显示 `等待前序步骤完成后进入待复核状态。`
    - `canReview` 且非 pending/running：`state.status==='success'` 且未 `editingReview` 时，显示只读结论（解析 `parseReviewDetail(state.detail)`：`复核通过（备注：…）` 或 `复核通过`）和 `修改复核结论` 按钮（点击 `editingReview=true`）；`state.status==='review'` 或 `'failed'` 或 editingReview 时显示表单：`el-radio-group`（复核通过/复核不通过，`:model-value="reviewConclusion"` emit update）、textarea（`:model-value="reviewNote"` emit update，maxlength=500，show-word-limit，placeholder `复核备注（选填）`）、提交按钮（`:loading="reviewSubmitting"`，`:disabled="busy || reviewSubmitting"`，emit submit-review；label：`state.status==='success' ? '重新提交复核结论' : state.status==='failed' ? '重新提交复核结论' : '提交复核结论'`）。
    - `!canReview`：显示 `复核结论需由管理员或审核员填写。`；`success`/`failed` 时显示只读结论（若 failed detail 以 `复核结论：` 开头显示 `复核未通过` + 备注）。
- [ ] **Step 3: 构建验证并提交**

Run: `cd /root/cli-aisuan/web && npm run build`
Expected: 成功。
```bash
cd /root/cli-aisuan
git add web/src/components/delivery/DeliveryStepPanel.vue
git commit -m "feat(web): add delivery step detail panel"
```

---

### Task 5: 重写 `NodeDeliveryView.vue` 数据与布局

**Files:**
- Modify: `web/src/views/NodeDeliveryView.vue`

**Interfaces:**
- Consumes: `fetchNode`, `fetchSteps`, `fetchTasks`, `fetchTask`, `fetchPresets`, `fetchReport`, `runStep`, `submitReview`, `cancelTask`, `downloadReport`；`useAppStore`；新纯函数与 6 个子组件；`NodeDetailDrawer`。
- Produces: 完整交付控制台页面（无新 API）。

- [ ] **Step 1: 数据与派生状态**
  - 保留 `machineId`, `detail`, `steps`, `tasks`, `loading`, `error`, `presets`, `presetsLoading`, `presetsError`, `presetName`, `runningKey: RunStepKind | null`, `reviewSubmitting`, `reviewForm`, `credentialDrawer`；新增 `selectedStep: DeliveryStep`（初值 `'precheck'`）、`selectionInitialized`、`logExpanded`、`collectReport: CollectReport | null`、`taskDetail`, `taskDetailLoading`, `taskError`, `drawerOpen`, `drawerTask`, `drawerLoading`, `drawerError`, `drawerTaskId`, `cancellingId`, `downloadingId`, `tasksRefreshing`, `nowMs = ref(Date.now())`。
  - `orderedSteps = computed(() => normalizeSteps(steps.value, machineId.value))`；`selectedState = computed(() => orderedSteps.value.find(s => s.step === selectedStep.value)!)`；`latestReport = computed(() => detail.value?.recent_reports?.[0] ?? null)`；`hasActiveWork` 用 `tasks.some(isTaskActive) || steps.some(status==='running')`；`busy = computed(() => hasActiveWork.value || runningKey.value !== null || reviewSubmitting.value)`。
  - `summaryAction = computed(() => deriveNextAction(orderedSteps.value, { canRunFlow: appStore.canRunFlow, canReview: appStore.canReview, hasCredentials: detail.value?.has_credentials !== false, collectReport: collectReport.value, hasLatestReport: latestReport.value !== null }))`。
  - `roleHint` 保持现有四角色中文提示（admin 空串；operator/reviewer/viewer 原文保留）。
  - 时钟 `clockTimer` 每秒更新 `nowMs`（onMounted 启动、onUnmounted 清理）。
- [ ] **Step 2: 加载、轮询与机器切换**
  - `loadAll(showSpinner=false)`：并行 `fetchNode` / `fetchSteps` / `fetchTasks({machine_id, limit:30})`；成功后赋值；若 !selectionInitialized：`selectedStep = deriveDefaultSelectedStep(orderedSteps.value)`、`logExpanded = selectedState.status === 'failed'`、`taskDetail=null`、`selectionInitialized=true`；`void refreshCollectReport()`；若 `logExpanded` 调用 `loadTaskDetail(selectedStep)`；失败设全局 `error`。
  - `refreshCollectReport()`：仅当 `appStore.canRunFlow`、`collectReportStep('collect')==='collect'` 且 collect 步状态为 `success`/`partial_success` 时调用 `fetchReport(machineId, 'collect')`，成功赋值 `collectReport`，否则设 null；静默失败（不设全局错误）；用请求序号防旧机器结果覆盖。
  - `loadTaskDetail(step = selectedStep)`：`recent = taskForStep(step, tasks.value, null)`；无 recent 设 `taskDetail=null`；否则 `fetchTask(recent.id)` 并防竞态，成功设 `taskDetail`/清 `taskError`，失败设 `taskError`；loading 状态维护。
  - `refreshTasks()`：拉 steps+tasks，更新状态；不重置 `selectedStep`；若 `logExpanded` 刷新当前步骤 taskDetail；若任务完成刷新 node 与 collect 报告；失败设 `tasksError`（新增 `tasksError` 供任务记录区使用）。
  - 轮询：`hasActiveWork` 变 true 启动 3s 轮询；`pollTick` 拉 steps+tasks；不改变 `selectedStep`；任务由活动变非活动时刷新 node（`loadNodeDetail`）和 `refreshCollectReport`；`logExpanded` 时刷新当前步骤 detail；无活动任务且无 running 步停止；轮询失败静默。
  - `watch(machineId)`：停止轮询，重置 detail/steps/tasks/selectedStep/logExpanded/taskDetail/taskError/collectReport/reviewForm/presets/presetName/drawer/selectionInitialized，然后 `loadPresets()` + `loadAll(true)`；`watch(hasActiveWork)` 启动/停止轮询。
  - `loadPresets()` 沿用原逻辑：保留用户已选且仍存在的 `presetName`，否则默认 `burn-30m`。
- [ ] **Step 3: 操作处理器（统一动作）**
  - `selectStep(step, expand?)`：设置 `selectedStep`，清空 `taskDetail`/`taskError`；`logExpanded = expand ?? (orderedSteps 中该步状态 === 'failed')`；若展开调用 `loadTaskDetail(step)`。
  - `handleAction(action)`：若 `busy || action.disabled` 返回；`view-log` → `selectStep(action.step!, true)`；`focus-step` → `selectStep(action.step!)`；`run-step` → `selectStep(action.step!)` 后 `handleRun(action.runKind!, action.step!, action.label)`；`retry-error-modules` → `selectStep('collect')` 后 `retryPartialCollect()`；`download-report` → 有 `latestReport` 时 `handleDownload(latestReport)`；`none` 忽略。
  - `handleRun(runKind, step, label, extra?)`：前置 `canRunFlow`、`!busy`、`runningKey===null`、`detail?.has_credentials !== false`（否则 ElMessage.warning `请先登记 SSH 凭据` 后 return）；`runningKey=runKind`；`selectStep(step)`；body：`runKind==='stress' && presetName` → `{preset: presetName}`，`runKind==='collect' && extra?.modules?.length` → `{modules: extra.modules}`；调用 `runStep(machineId, runKind, body)`；成功 `ElMessage.success(`${label}已提交，任务 #${res.task.id}`)`；`await loadAll(false)`；失败 `ElMessage.error(errorText(err, `${label}失败`))`；finally `runningKey=null`。
  - `retryPartialCollect()`：前置 canRunFlow/!busy/凭据；`fetchReport(machineId, collectReportStep('collect') ?? 'collect')`；`collectReport=res.report`；`modules=collectErrorModules(res.report)`；为空时 `ElMessage.warning('未发现异常模块，将执行全量采集')` 并 `handleRun('collect','collect','全量重新采集')`；否则 `handleRun('collect','collect','重试异常模块',{modules})`；读取失败 ElMessage.error `读取采集报告失败`。
  - `handleReview()`：前置 `canReview && !busy && !reviewSubmitting`；`submitReview(machineId, {conclusion: reviewForm.conclusion, note: reviewForm.note.trim() || undefined})`；成功提示“复核结论已提交：通过/不通过”，清空 `reviewForm.note`，`await loadAll(false)`；失败提示。
  - `handleCancel(task)`：前置 `canRunFlow`、无进行中的取消；`cancelTask(task.id)`；成功提示 `任务 #id 已取消`；`await loadAll(false)`；drawer 打开时刷新 drawerTask；finally 清 cancellingId。
  - `handleDownload(report)`、`handleCredentialChanged()`、`goBack()`、`viewCollectReport()` 沿用；`viewCollectReport` 使用 `collectReportStep('collect')` 判断并发往 `node-collect-report`。
  - Drawer：`openTaskDrawer(task)` 设置 `drawerOpen=true`、`drawerTaskId=task.id`、`loadDrawerTask()`；`loadDrawerTask()` 调 `fetchTask(id)`，维护 `drawerTask`/`drawerLoading`/`drawerError`；取消抽屉任务后重新加载抽屉任务；关闭抽屉可在 `@update:modelValue` 清理。
- [ ] **Step 4: 模板与样式重写**
  - PageHeader 保留刷新/节点详情/返回列表；错误块保留重试。
  - 骨架：`loading && !detail && steps.length===0` 用 `el-skeleton`（至少 3 行 + 2 卡占位，可用现有组件）。
  - 有数据时布局：
    1. `<DeliverySummaryCard v-if="detail" ... @action="handleAction(summaryAction)" @register="credentialDrawer = true" />`
    2. `<div class="delivery-workspace"><DeliveryStepRail ... @select="selectStep" /><DeliveryStepPanel ref="stepPanelRef" v-if="selectedState" ... /></div>`（CSS `grid-template-columns: 280px minmax(0, 1fr); gap:16px`；`<1024px` 单列，rail 横向滚动；`<768px` 全单列）。
    3. 底部两卡 `.delivery-bottom`：左验收报告（`latestReport` 文件名、`formatTime(uploaded_at)`、`formatBytes(size)`；`下载最新报告` 按钮任意角色，loading `downloadingId===latestReport.id`；`生成验收报告` 按钮 `canRunFlow` 可见，`:loading="runningKey==='report'"`，`:disabled="busy"`，点击 `handleRun('report','review','生成验收报告')`；无报告显示 `尚未生成验收报告`）；右 `<DeliveryTaskRecords :tasks="tasks" :loading="tasksRefreshing" :error="tasksError" :has-active-work="hasActiveWork" :tasks-refreshing="tasksRefreshing" @open="openTaskDrawer" @refresh="refreshTasks" @retry="refreshTasks" />`。
    4. 复用 `NodeDetailDrawer`、`DeliveryTaskDrawer`：`:model-value="drawerOpen"`、`:task="drawerTask"`、`:loading="drawerLoading"`、`:error="drawerError"`、`:can-run-flow="appStore.canRunFlow"`、`:cancelling="cancellingId !== null"`，`@update:model-value="drawerOpen = $event"`、`@retry="loadDrawerTask"`、`@cancel="handleDrawerCancel"`（调用 handleCancel 并 reload）。
  - 移除旧 `el-steps` / `.step-grid` 六卡 / 旧内联 `.task-panel`；页面样式严格按 spec 视觉章节：品牌色主按钮唯一、总览状态色边条、流水线纵向时间线、说明块浅底、日志等宽 360px 可滚动、响应式断点 `1199.98px`/`1023.98px`/`767.98px`；无页面级横向滚动；`prefers-reduced-motion`。
- [ ] **Step 5: 构建、测试并提交**

Run: `cd /root/cli-aisuan/web && npm test && npm run build`
Expected: 全部 PASS；`vue-tsc --noEmit && vite build` 成功。
```bash
cd /root/cli-aisuan
git add web/src/views/NodeDeliveryView.vue
git commit -m "feat(web): redesign delivery flow console"
```

---

### Task 6: 浏览器验收与收尾

**Files:** 无源码改动（只用于验证）；如发现缺陷，回到对应任务修复并补测试。

- [ ] **Step 1: 自动化与构建复核**

Run:
```bash
cd /root/cli-aisuan/web && npm test && npm run build && git status --short
```
Expected: 测试/PASS；构建/PASS；`git status --short` 中本任务只出现 `web/` 路径（另一会话的 Go WIP 和 `web/src/views/CollectReportView.vue` 的既有改动允许保留，不要提交；`internal/gfserver/dist/` 构建产物如变化不回滚也不提交）。
- [ ] **Step 2: 启动本地前端并准备浏览器测试**
  - 后端演示 API 在 `http://127.0.0.1:18083`（`vite.config.ts` 已代理 `/api` 到该端口）或演示服务 `http://10.10.0.24:8765`。启动 `cd /root/cli-aisuan/web && npm run dev -- --host 127.0.0.1`（后台任务，记录端口 `5173`），用 Python Playwright（`/usr/local/bin/playwright`，已安装 Chromium）打开页面并登录（使用演示环境已有的 admin/operator/reviewer/viewer 账号；不要把密码写入仓库）。
  - 进入 `/nodes/<有交付记录的 machine_id>/delivery`，分别用四个角色截图检查。
- [ ] **Step 3: 验收清单（按 spec 执行）**
  - 操作员：首屏看到总览（状态/进度/累计耗时/异常模块）+ 六步流水线 + 当前步骤详情与主操作；点击主操作能选中正确步骤并触发请求，成功后任务出现在任务记录，提交期间按钮禁用；部分成功首次采集可查看采集结果/重试异常模块/全量重新采集；无报告时只显示全量重试。
  - 验收人：总览状态、步骤状态中文、失败/部分成功/待复核/复核通过/交付完成文案与权限提示准确；`second-collect` 无采集结果入口；reviewer/viewer 无执行按钮/无采集结果链接；reviewer 在 `review`/`failed` 看到复核表单，viewer 看到只读结论。
  - 排障：失败步骤默认选中并展开最近任务日志；成功/部分成功默认折叠可展开；日志可复制/下载，含截断时显示 `仅显示最近 8KB 日志`；任务记录可打开抽屉查看历史任务，活动任务可取消；旧记录 `执行失败（退出码 2）` 显示旧记录解释且只引导重试；未知 detail 在服务端说明原样显示。
  - 空/错：空步骤、空任务、空报告、接口 404/错误、轮询失败均有明确 UI，不白屏无 JS 异常。
  - 响应式：1440px、1024px、768px、375px 均无页面级横向溢出；步骤按钮键盘可用、焦点可见；`aria-current="step"` 只在选中项。
  - 机器切换：切换不同节点后选择/日志/表单/档位/轮询状态重置，不串页。
- [ ] **Step 4: 记录验收证据**
  - 保存截图/脚本输出到 `.superpowers/sdd/` 外部或不提交的临时目录，在交付说明中列出执行过的命令与结果；不要提交浏览器脚本、账号或临时文件。

---

## 与另一会话的后续联调（不在本计划执行）

- 后端增加 `second-collect` 报告保存/读取与按异常模块重试后，前端只改 `collectReportStep(step)` 返回值（`collect` + `second-collect` → API step）及 `deriveNextAction` / `deriveStepExplanation` 中的 `second-collect` 分支。
- 后端为步骤增加 `task_id`（及可选 `run_id`）后，前端只改 `taskForStep(step, tasks, taskDetail)` 优先取 `step.task_id`，缺失时回退按 kind 取最新任务；界面去除“最近任务”推断标注。
