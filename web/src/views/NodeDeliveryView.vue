<template>
  <div class="delivery-view">
    <PageHeader title="交付流程" :subtitle="machineId ? `机器：${machineId}` : '未指定机器'">
      <template #extra>
        <el-button :icon="Refresh" :loading="loading" @click="handleRefresh">刷新</el-button>
        <el-button v-if="machineId" :icon="Key" @click="credentialDrawer = true">节点详情</el-button>
        <el-button :icon="ArrowLeft" @click="goBack">返回列表</el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`交付流程加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="loading" @click="loadAll(true)">
        重试
      </el-button>
    </el-alert>

    <div v-if="loading && !detail && steps.length === 0" class="skeleton-wrap">
      <el-skeleton :rows="4" animated />
      <div class="skeleton-cards">
        <el-skeleton :rows="4" animated />
        <el-skeleton :rows="4" animated />
      </div>
    </div>

    <template v-else-if="detail || steps.length > 0">
      <DeliverySummaryCard
        v-if="detail"
        :detail="detail"
        :steps="orderedSteps"
        :collect-report="collectReport"
        :action="summaryAction"
        :role-hint="roleHint"
        :can-run-flow="appStore.canRunFlow"
        :has-credentials="hasCredentials"
        :busy="busy"
        :now-ms="nowMs"
        @action="handleAction(summaryAction)"
        @register="credentialDrawer = true"
      />

      <div class="delivery-workspace">
        <DeliveryStepRail
          :steps="orderedSteps"
          :active-step="selectedStep"
          :collect-report="collectReport"
          :can-run-flow="appStore.canRunFlow"
          :can-review="appStore.canReview"
          :now-ms="nowMs"
          @select="selectStep"
        />

        <DeliveryStepPanel
          v-if="selectedState"
          :state="selectedState"
          :tasks="tasks"
          :task-detail="taskDetail"
          :task-detail-loading="taskDetailLoading"
          :task-error="taskError"
          :log-expanded="logExpanded"
          :now-ms="nowMs"
          :busy="busy"
          :can-run-flow="appStore.canRunFlow"
          :can-review="appStore.canReview"
          :has-credentials="hasCredentials"
          :presets="presets"
          :presets-loading="presetsLoading"
          :presets-error="presetsError"
          v-model:preset-name="presetName"
          :collect-report="collectReport"
          v-model:review-conclusion="reviewForm.conclusion"
          v-model:review-note="reviewForm.note"
          :review-submitting="reviewSubmitting"
          :cancelling-id="cancellingId"
          @run="handleRunFromPanel"
          @retry-partial="handlePartialRetry"
          @view-report="viewCollectReport"
          @toggle-log="handleToggleLog"
          @retry-task="handleRetryTask"
          @cancel-task="handleCancel"
          @load-presets="loadPresets"
          @submit-review="handleReview"
        />
      </div>

      <div class="delivery-bottom">
        <section class="report-card">
          <header class="report-head">
            <div class="report-head-main">
              <h3 class="section-title">验收报告</h3>
              <p class="report-desc">二次采集完成后生成验收报告，并进入人工复核。</p>
            </div>
            <el-tag :type="latestReport ? 'success' : 'info'" size="small" effect="light">
              {{ latestReport ? '已生成' : '未生成' }}
            </el-tag>
          </header>

          <div v-if="latestReport" class="report-body">
            <p class="report-file">
              <span class="report-label">最新报告</span>
              <span class="report-name mono">{{ latestReport.filename }}</span>
            </p>
            <p class="report-meta">
              上传时间 {{ formatTime(latestReport.uploaded_at) }} · 大小 {{ formatBytes(latestReport.size) }}
            </p>
            <div class="report-actions">
              <el-button
                :icon="Download"
                :loading="downloadingId === latestReport.id"
                :disabled="downloadingId !== null && downloadingId !== latestReport.id"
                @click="handleDownload(latestReport)"
              >
                下载最新报告
              </el-button>
              <el-button
                v-if="appStore.canRunFlow"
                type="primary"
                :loading="runningKey === 'report'"
                :disabled="busy"
                @click="handleRun('report', 'review', '生成验收报告')"
              >
                生成验收报告
              </el-button>
            </div>
          </div>

          <div v-else class="report-empty">
            <p class="report-empty-title">尚未生成验收报告</p>
            <p class="report-empty-hint">
              {{ appStore.canRunFlow ? '二次采集完成后点击“生成验收报告”。' : '需由管理员或操作员生成验收报告。' }}
            </p>
            <el-button
              v-if="appStore.canRunFlow"
              type="primary"
              :loading="runningKey === 'report'"
              :disabled="busy"
              @click="handleRun('report', 'review', '生成验收报告')"
            >
              生成验收报告
            </el-button>
          </div>
        </section>

        <DeliveryTaskRecords
          :tasks="tasks"
          :loading="tasksRefreshing"
          :error="tasksError"
          :has-active-work="hasActiveWork"
          :tasks-refreshing="tasksRefreshing"
          @open="openTaskDrawer"
          @refresh="refreshTasks"
          @retry="refreshTasks"
        />
      </div>
    </template>

    <NodeDetailDrawer
      v-if="machineId"
      v-model="credentialDrawer"
      :node-id="machineId"
      @changed="handleCredentialChanged"
    />

    <DeliveryTaskDrawer
      :model-value="drawerOpen"
      :task="drawerTask"
      :loading="drawerLoading"
      :error="drawerError"
      :can-run-flow="appStore.canRunFlow"
      :cancelling="cancellingId !== null"
      @update:model-value="handleDrawerModelUpdate"
      @retry="loadDrawerTask"
      @cancel="handleDrawerCancel"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Download, Key, Refresh } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import NodeDetailDrawer from '@/components/NodeDetailDrawer.vue'
import DeliverySummaryCard from '@/components/delivery/DeliverySummaryCard.vue'
import DeliveryStepRail from '@/components/delivery/DeliveryStepRail.vue'
import DeliveryStepPanel from '@/components/delivery/DeliveryStepPanel.vue'
import DeliveryTaskRecords from '@/components/delivery/DeliveryTaskRecords.vue'
import DeliveryTaskDrawer from '@/components/delivery/DeliveryTaskDrawer.vue'
import {
  cancelTask,
  downloadReport,
  fetchNode,
  fetchPresets,
  fetchReport,
  fetchSteps,
  fetchTask,
  fetchTasks,
  refreshTaskLog,
  runStep,
  submitReview,
} from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type {
  CollectReport,
  DeliveryStep,
  DeliveryStepState,
  NodeDetail,
  Report,
  ReviewRequest,
  RunStepKind,
  StressPreset,
  Task,
} from '@/types/api'
import {
  collectErrorModules,
  collectReportStep,
  deriveDefaultSelectedStep,
  deriveNextAction,
  isTaskActive,
  normalizeSteps,
  taskForStep,
  type DeliveryAction,
} from '@/utils/delivery'
import { formatBytes, formatTime } from '@/utils/format'

const DEFAULT_PRESET = 'burn-30m'
const POLL_INTERVAL_MS = 3000
const TASK_LIMIT = 30

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()

const machineId = computed(() => {
  const raw = route.params.id
  return typeof raw === 'string' ? raw : ''
})

const detail = ref<NodeDetail | null>(null)
const steps = ref<DeliveryStepState[]>([])
const tasks = ref<Task[]>([])
const loading = ref(false)
const error = ref('')
const tasksError = ref('')

const presets = ref<StressPreset[]>([])
const presetsLoading = ref(false)
const presetsError = ref('')
const presetName = ref('')

const runningKey = ref<RunStepKind | null>(null)
const reviewSubmitting = ref(false)
const reviewForm = reactive<{ conclusion: 'pass' | 'fail'; note: string }>({
  conclusion: 'pass',
  note: '',
})

const selectedStep = ref<DeliveryStep>('precheck')
const selectionInitialized = ref(false)
const logExpanded = ref(false)
const collectReport = ref<CollectReport | null>(null)
const taskDetail = ref<Task | null>(null)
const taskDetailLoading = ref(false)
const taskError = ref('')
const tasksRefreshing = ref(false)

const drawerOpen = ref(false)
const drawerTask = ref<Task | null>(null)
const drawerLoading = ref(false)
const drawerError = ref('')
const drawerTaskId = ref<number | null>(null)
const cancellingId = ref<number | null>(null)

const downloadingId = ref<number | null>(null)
const credentialDrawer = ref(false)
const nowMs = ref(Date.now())

let loadSeq = 0
let collectReportSeq = 0
let presetSeq = 0
let taskDetailSeq = 0
let drawerSeq = 0
let pollTimer: ReturnType<typeof setInterval> | null = null
let pollBusy = false
let clockTimer: ReturnType<typeof setInterval> | null = null

const orderedSteps = computed(() => normalizeSteps(steps.value, machineId.value))
const selectedState = computed(
  () => orderedSteps.value.find((state) => state.step === selectedStep.value)!,
)
const latestReport = computed<Report | null>(() => detail.value?.recent_reports?.[0] ?? null)

const hasActiveWork = computed(
  () =>
    tasks.value.some((task) => isTaskActive(task.status)) ||
    steps.value.some((state) => state.status === 'running'),
)

const busy = computed(
  () => hasActiveWork.value || runningKey.value !== null || reviewSubmitting.value,
)

const hasCredentials = computed(() => detail.value?.has_credentials !== false)

const summaryAction = computed<DeliveryAction>(() =>
  deriveNextAction(orderedSteps.value, {
    canRunFlow: appStore.canRunFlow,
    canReview: appStore.canReview,
    hasCredentials: hasCredentials.value,
    collectReport: collectReport.value,
    hasLatestReport: latestReport.value !== null,
  }),
)

const roleHint = computed(() => {
  const role = appStore.role
  if (!role || role === 'admin') return ''
  if (role === 'operator') {
    return '当前为操作员角色：可执行交付步骤、取消任务与登记凭据；人工复核需由管理员或审核员完成。'
  }
  if (role === 'reviewer') {
    return '当前为审核员角色：可填写人工复核结论并管理压测档位；交付步骤执行需由管理员或操作员完成。'
  }
  return '当前为只读角色：仅可查看交付进度与日志，不能执行任何写操作。'
})

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function startClock(): void {
  if (clockTimer !== null) return
  clockTimer = setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
}

function stopClock(): void {
  if (clockTimer !== null) {
    clearInterval(clockTimer)
    clockTimer = null
  }
}

function stopPolling(): void {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function startPolling(): void {
  if (pollTimer !== null) return
  pollTimer = setInterval(() => {
    void pollTick()
  }, POLL_INTERVAL_MS)
}

async function loadPresets(): Promise<void> {
  const id = machineId.value
  const seq = ++presetSeq
  presetsLoading.value = true
  presetsError.value = ''
  try {
    const res = await fetchPresets()
    if (seq !== presetSeq || id !== machineId.value) return
    presets.value = res.presets
    if (!presets.value.some((preset) => preset.name === presetName.value)) {
      presetName.value =
        presets.value.find((preset) => preset.name === DEFAULT_PRESET)?.name ?? ''
    }
  } catch (err) {
    if (seq !== presetSeq || id !== machineId.value) return
    presetsError.value = errorText(err, '压测档位加载失败')
  } finally {
    if (seq === presetSeq) presetsLoading.value = false
  }
}

async function refreshCollectReport(): Promise<void> {
  const id = machineId.value
  const seq = ++collectReportSeq
  const collectState = orderedSteps.value.find((state) => state.step === 'collect')
  const shouldLoad =
    !!id &&
    appStore.canRunFlow &&
    collectState !== undefined &&
    collectReportStep(collectState.step) === 'collect' &&
    (collectState.status === 'success' || collectState.status === 'partial_success')
  if (!shouldLoad) {
    collectReport.value = null
    return
  }
  try {
    const res = await fetchReport(id, collectReportStep(collectState.step) ?? 'collect')
    if (seq !== collectReportSeq || id !== machineId.value) return
    collectReport.value = res.report
  } catch {
    if (seq !== collectReportSeq || id !== machineId.value) return
    collectReport.value = null
  }
}

async function refreshActiveStressLogs(): Promise<void> {
  const active = tasks.value.filter(
    (task) => task.kind === 'stress' && isTaskActive(task.status),
  )
  if (active.length === 0) return
  const results = await Promise.allSettled(active.map((task) => refreshTaskLog(task.id)))
  for (const outcome of results) {
    if (outcome.status !== 'fulfilled') continue
    const updated = outcome.value.task
    const index = tasks.value.findIndex((task) => task.id === updated.id)
    if (index >= 0) tasks.value[index] = updated
    if (taskDetail.value?.id === updated.id) taskDetail.value = updated
    if (drawerTask.value?.id === updated.id) drawerTask.value = updated
  }
}

async function handleRefresh(): Promise<void> {
  loading.value = true
  try {
    await refreshActiveStressLogs()
  } finally {
    await loadAll(true)
  }
}

async function loadAll(showSpinner = false): Promise<void> {
  const id = machineId.value
  if (!id) return
  const seq = ++loadSeq
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    const [nodeRes, stepsRes, tasksRes] = await Promise.all([
      fetchNode(id),
      fetchSteps(id),
      fetchTasks({ machine_id: id, limit: TASK_LIMIT }),
    ])
    if (seq !== loadSeq || id !== machineId.value) return
    detail.value = nodeRes
    steps.value = stepsRes.steps
    tasks.value = tasksRes.tasks
    tasksError.value = ''
    if (!selectionInitialized.value) {
      const ordered = normalizeSteps(stepsRes.steps, id)
      selectedStep.value = deriveDefaultSelectedStep(ordered)
      const selected = ordered.find((state) => state.step === selectedStep.value)
      logExpanded.value = selected?.status === 'failed'
      taskDetail.value = null
      taskError.value = ''
      selectionInitialized.value = true
    }
    void refreshCollectReport()
    if (logExpanded.value) {
      void loadTaskDetail(selectedStep.value)
    } else {
      taskDetailSeq += 1
      taskDetail.value = null
      taskDetailLoading.value = false
      taskError.value = ''
    }
  } catch (err) {
    if (seq !== loadSeq || id !== machineId.value) return
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function loadNodeDetail(): Promise<void> {
  const id = machineId.value
  if (!id) return
  try {
    const res = await fetchNode(id)
    if (id !== machineId.value) return
    detail.value = res
  } catch {
    // 节点详情刷新失败不打断轮询
  }
}

async function loadTaskDetail(step: DeliveryStep = selectedStep.value): Promise<void> {
  const seq = ++taskDetailSeq
  const recent = taskForStep(step, tasks.value, null)
  if (!recent) {
    taskDetail.value = null
    taskDetailLoading.value = false
    taskError.value = ''
    return
  }
  taskDetailLoading.value = true
  try {
    const res = await fetchTask(recent.id)
    if (seq !== taskDetailSeq || step !== selectedStep.value) return
    taskDetail.value = res.task
    taskError.value = ''
  } catch (err) {
    if (seq !== taskDetailSeq || step !== selectedStep.value) return
    taskDetail.value = null
    taskError.value = errorText(err, '任务日志加载失败')
  } finally {
    if (seq === taskDetailSeq) taskDetailLoading.value = false
  }
}

async function refreshTasks(): Promise<void> {
  if (tasksRefreshing.value) return
  const id = machineId.value
  if (!id) return
  tasksRefreshing.value = true
  try {
    await refreshActiveStressLogs()
    const [stepsRes, tasksRes] = await Promise.all([
      fetchSteps(id),
      fetchTasks({ machine_id: id, limit: TASK_LIMIT }),
    ])
    if (id !== machineId.value) return
    steps.value = stepsRes.steps
    tasks.value = tasksRes.tasks
    tasksError.value = ''
    void loadNodeDetail()
    void refreshCollectReport()
    if (logExpanded.value) void loadTaskDetail(selectedStep.value)
  } catch (err) {
    if (id !== machineId.value) return
    tasksError.value = errorText(err, '任务加载失败')
  } finally {
    if (id === machineId.value) tasksRefreshing.value = false
  }
}

async function pollTick(): Promise<void> {
  if (pollBusy) return
  const id = machineId.value
  if (!id) return
  pollBusy = true
  const prevActiveIds = new Set(
    tasks.value.filter((task) => isTaskActive(task.status)).map((task) => task.id),
  )
  const prevRunningSteps = new Set(
    steps.value.filter((state) => state.status === 'running').map((state) => state.step),
  )
  try {
    const [stepsRes, tasksRes] = await Promise.all([
      fetchSteps(id),
      fetchTasks({ machine_id: id, limit: TASK_LIMIT }),
    ])
    if (id !== machineId.value) return
    steps.value = stepsRes.steps
    tasks.value = tasksRes.tasks
    const hasActiveTask = tasksRes.tasks.some((task) => isTaskActive(task.status))
    const hasRunningStep = stepsRes.steps.some((state) => state.status === 'running')
    const activeTaskFinished = [...prevActiveIds].some((activeId) => {
      const found = tasksRes.tasks.find((task) => task.id === activeId)
      return !found || !isTaskActive(found.status)
    })
    const runningStepFinished = [...prevRunningSteps].some((step) => {
      const found = stepsRes.steps.find((state) => state.step === step)
      return !found || found.status !== 'running'
    })
    if (activeTaskFinished || runningStepFinished) {
      void loadNodeDetail()
      void refreshCollectReport()
    }
    if (logExpanded.value) void loadTaskDetail(selectedStep.value)
    if (!hasActiveTask && !hasRunningStep) stopPolling()
  } catch {
    // 轮询请求失败时保持当前视图，下次轮询自动重试
  } finally {
    pollBusy = false
  }
}

function selectStep(step: DeliveryStep, expand?: boolean): void {
  selectedStep.value = step
  taskDetailSeq += 1
  taskDetail.value = null
  taskDetailLoading.value = false
  taskError.value = ''
  const state = orderedSteps.value.find((item) => item.step === step)
  logExpanded.value = expand ?? (state?.status === 'failed')
  if (logExpanded.value) void loadTaskDetail(step)
}

function handleToggleLog(): void {
  logExpanded.value = !logExpanded.value
  if (logExpanded.value) {
    void loadTaskDetail(selectedStep.value)
  } else {
    taskDetailSeq += 1
    taskDetailLoading.value = false
    taskError.value = ''
  }
}

function handleRetryTask(): void {
  void loadTaskDetail(selectedStep.value)
}

function handleAction(action: DeliveryAction): void {
  if (action.kind === 'none' || action.disabled) return
  if (busy.value && action.kind !== 'view-log') return
  switch (action.kind) {
    case 'view-log':
      if (action.step) selectStep(action.step, true)
      break
    case 'focus-step':
      if (action.step) selectStep(action.step)
      break
    case 'run-step':
      if (action.step && action.runKind) {
        selectStep(action.step)
        void handleRun(action.runKind, action.step, action.label)
      }
      break
    case 'retry-error-modules':
      selectStep('collect')
      void retryPartialCollect()
      break
    case 'download-report':
      if (latestReport.value) void handleDownload(latestReport.value)
      break
  }
}

function handleRunFromPanel(payload: {
  step: DeliveryStep
  runKind: RunStepKind
  label: string
}): void {
  selectStep(payload.step)
  void handleRun(payload.runKind, payload.step, payload.label)
}

async function handleRun(
  runKind: RunStepKind,
  step: DeliveryStep,
  label: string,
  extra?: { modules?: string[] },
): Promise<void> {
  if (!appStore.canRunFlow || busy.value || runningKey.value !== null) return
  const id = machineId.value
  if (!id) return
  if (detail.value?.has_credentials === false) {
    ElMessage.warning('请先登记 SSH 凭据')
    return
  }
  runningKey.value = runKind
  selectStep(step)
  try {
    let body: { preset?: string; modules?: string[] } | undefined
    if (runKind === 'stress' && presetName.value) {
      body = { preset: presetName.value }
    } else if (runKind === 'collect' && extra?.modules?.length) {
      body = { modules: extra.modules }
    }
    const res = await runStep(id, runKind, body)
    ElMessage.success(`${label}已提交，任务 #${res.task.id}`)
    await loadAll(false)
  } catch (err) {
    ElMessage.error(errorText(err, `${label}失败`))
  } finally {
    runningKey.value = null
  }
}

function handlePartialRetry(): void {
  selectStep('collect')
  void retryPartialCollect()
}

async function retryPartialCollect(): Promise<void> {
  if (!appStore.canRunFlow || busy.value || runningKey.value !== null) return
  const id = machineId.value
  if (!id) return
  if (detail.value?.has_credentials === false) {
    ElMessage.warning('请先登记 SSH 凭据')
    return
  }
  try {
    const res = await fetchReport(id, collectReportStep('collect') ?? 'collect')
    collectReport.value = res.report
    const modules = collectErrorModules(res.report)
    if (modules.length === 0) {
      ElMessage.warning('未发现异常模块，将执行全量采集')
      await handleRun('collect', 'collect', '全量重新采集')
      return
    }
    await handleRun('collect', 'collect', '重试异常模块', { modules })
  } catch (err) {
    ElMessage.error(errorText(err, '读取采集报告失败'))
  }
}

async function handleReview(): Promise<void> {
  if (!appStore.canReview || busy.value || reviewSubmitting.value) return
  const id = machineId.value
  if (!id) return
  reviewSubmitting.value = true
  try {
    const payload: ReviewRequest = {
      conclusion: reviewForm.conclusion,
      note: reviewForm.note.trim() || undefined,
    }
    await submitReview(id, payload)
    ElMessage.success(
      payload.conclusion === 'pass' ? '复核结论已提交：通过' : '复核结论已提交：不通过',
    )
    reviewForm.note = ''
    await loadAll(false)
  } catch (err) {
    ElMessage.error(errorText(err, '提交复核结论失败'))
  } finally {
    reviewSubmitting.value = false
  }
}

async function handleCancel(task: Task): Promise<void> {
  if (cancellingId.value !== null || !appStore.canRunFlow) return
  cancellingId.value = task.id
  try {
    await cancelTask(task.id)
    ElMessage.success(`任务 #${task.id} 已取消`)
    await loadAll(false)
    if (drawerOpen.value && drawerTaskId.value === task.id) {
      await loadDrawerTask()
    }
  } catch (err) {
    ElMessage.error(errorText(err, '取消任务失败'))
  } finally {
    cancellingId.value = null
  }
}

async function handleDownload(report: Report): Promise<void> {
  if (downloadingId.value !== null) return
  downloadingId.value = report.id
  try {
    await downloadReport(report.id, report.filename)
  } catch (err) {
    ElMessage.error(errorText(err, '报告下载失败'))
  } finally {
    downloadingId.value = null
  }
}

function openTaskDrawer(task: Task): void {
  drawerOpen.value = true
  drawerTask.value = task
  drawerTaskId.value = task.id
  drawerError.value = ''
  void loadDrawerTask()
  if (task.kind === 'stress' && isTaskActive(task.status)) {
    void refreshTaskLog(task.id)
      .then((res) => {
        if (!drawerOpen.value || drawerTaskId.value !== task.id) return
        drawerTask.value = res.task
      })
      .catch(() => {
        // 手动刷新失败时保留已加载的日志
      })
  }
}

async function loadDrawerTask(): Promise<void> {
  const id = drawerTaskId.value
  if (id === null) return
  const seq = ++drawerSeq
  drawerLoading.value = true
  drawerError.value = ''
  try {
    const res = await fetchTask(id)
    if (seq !== drawerSeq) return
    drawerTask.value = res.task
  } catch (err) {
    if (seq !== drawerSeq) return
    drawerError.value = errorText(err, '任务日志加载失败')
  } finally {
    if (seq === drawerSeq) drawerLoading.value = false
  }
}

function handleDrawerModelUpdate(value: boolean): void {
  drawerOpen.value = value
  if (!value) {
    drawerTask.value = null
    drawerTaskId.value = null
    drawerError.value = ''
    drawerLoading.value = false
    drawerSeq += 1
  }
}

function handleDrawerCancel(): void {
  if (drawerTask.value) void handleCancel(drawerTask.value)
}

function handleCredentialChanged(): void {
  void loadAll(false)
}

function goBack(): void {
  void router.push({ path: '/delivery' })
}

function viewCollectReport(): void {
  if (collectReportStep(selectedState.value.step) !== 'collect') return
  void router.push({ name: 'node-collect-report', params: { id: machineId.value } })
}

watch(hasActiveWork, (active) => {
  if (active) {
    startPolling()
  } else {
    stopPolling()
  }
})

watch(machineId, (id, prev) => {
  if (!id || id === prev) return
  stopPolling()
  loadSeq += 1
  collectReportSeq += 1
  taskDetailSeq += 1
  drawerSeq += 1
  detail.value = null
  steps.value = []
  tasks.value = []
  error.value = ''
  tasksError.value = ''
  selectedStep.value = 'precheck'
  selectionInitialized.value = false
  logExpanded.value = false
  collectReport.value = null
  taskDetail.value = null
  taskDetailLoading.value = false
  taskError.value = ''
  drawerOpen.value = false
  drawerTask.value = null
  drawerTaskId.value = null
  drawerLoading.value = false
  drawerError.value = ''
  cancellingId.value = null
  downloadingId.value = null
  runningKey.value = null
  reviewSubmitting.value = false
  reviewForm.conclusion = 'pass'
  reviewForm.note = ''
  presets.value = []
  presetsLoading.value = false
  presetsError.value = ''
  presetName.value = ''
  nowMs.value = Date.now()
  tasksRefreshing.value = false
  void loadPresets()
  void loadAll(true)
})

onMounted(() => {
  if (!machineId.value) {
    error.value = '缺少机器 ID'
    return
  }
  startClock()
  void loadPresets()
  void loadAll(true)
})

onUnmounted(() => {
  stopPolling()
  stopClock()
  loadSeq += 1
  collectReportSeq += 1
  taskDetailSeq += 1
  drawerSeq += 1
})
</script>

<style scoped>
.delivery-view {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.skeleton-wrap {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.skeleton-cards {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}

.delivery-workspace {
  display: grid;
  grid-template-columns: 280px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
  min-width: 0;
}

.delivery-bottom {
  display: grid;
  grid-template-columns: minmax(0, 5fr) minmax(0, 7fr);
  gap: 16px;
  align-items: start;
  min-width: 0;
}

.report-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 16px;
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.report-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.report-head-main {
  min-width: 0;
}

.section-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.report-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted);
}

.report-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.report-file {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 8px;
  align-items: baseline;
  min-width: 0;
  margin: 0;
  font-size: 13px;
  color: var(--text);
}

.report-label {
  flex: none;
  font-size: 12px;
  color: var(--muted);
}

.report-name {
  min-width: 0;
  word-break: break-all;
}

.mono {
  font-family: var(--font-mono);
}

.report-meta {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

.report-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 4px;
}

.report-empty {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
  min-width: 0;
  padding: 12px;
  background: var(--bg);
  border: 1px dashed var(--border);
  border-radius: var(--radius);
}

.report-empty-title {
  margin: 0;
  font-size: 13px;
  color: var(--text);
}

.report-empty-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted);
}

@media (max-width: 1023.98px) {
  .delivery-workspace,
  .delivery-bottom {
    grid-template-columns: minmax(0, 1fr);
  }

  .skeleton-cards {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 767.98px) {
  .delivery-view {
    gap: 12px;
  }

  .report-head {
    flex-direction: column;
  }

  .report-actions {
    width: 100%;
  }
}
</style>
