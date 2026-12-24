<template>
  <div class="delivery-view">
    <PageHeader title="交付流程" :subtitle="machineId ? `机器：${machineId}` : '未指定机器'">
      <template #extra>
        <el-button :icon="Refresh" :loading="loading" @click="loadAll(true)">刷新</el-button>
        <el-button v-if="machineId" :icon="Key" @click="credentialDrawer = true">节点详情</el-button>
        <el-button :icon="ArrowLeft" @click="goBack">返回列表</el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="roleHint"
      type="info"
      :closable="false"
      show-icon
      :title="roleHint"
      class="role-hint"
    />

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

    <el-skeleton v-if="loading && !detail && steps.length === 0" :rows="8" animated />

    <template v-else-if="detail || steps.length > 0">
      <el-alert
        v-if="detail && !detail.has_credentials"
        type="warning"
        :closable="false"
        show-icon
        title="该节点尚未登记 SSH 凭据，执行交付步骤前请先登记。"
        class="credential-warning"
      >
        <div class="credential-warning-actions">
          <el-button
            v-if="appStore.canRunFlow"
            size="small"
            type="primary"
            plain
            @click="credentialDrawer = true"
          >
            去登记凭据
          </el-button>
          <span v-else class="credential-warning-text">凭据登记需由管理员或操作员完成。</span>
        </div>
      </el-alert>

      <section class="steps-panel">
        <el-steps
          :active="activeStepIndex"
          align-center
          finish-status="success"
          class="delivery-steps"
        >
          <el-step
            v-for="item in orderedSteps"
            :key="item.step"
            :title="STEP_LABELS[item.step]"
            :description="STEP_STATUS_LABELS[item.state.status]"
            :status="stepElStatus(item.state.status)"
          />
        </el-steps>
      </section>

      <div class="step-grid">
        <article
          v-for="item in orderedSteps"
          :key="item.step"
          class="step-card"
          :class="`status-${item.state.status}`"
        >
          <header class="step-head">
            <div class="step-head-main">
              <span class="step-index">{{ stepIndex(item.step) }}</span>
              <h3 class="step-title">{{ STEP_LABELS[item.step] }}</h3>
            </div>
            <el-tag
              :type="stepStatusTagType(item.state.status)"
              size="small"
              effect="light"
            >
              {{ STEP_STATUS_LABELS[item.state.status] }}
            </el-tag>
          </header>

          <p v-if="item.state.detail" class="step-detail">{{ item.state.detail }}</p>

          <p class="step-meta">
            <span v-if="item.state.started_at">开始：{{ formatTime(item.state.started_at) }}</span>
            <span v-if="item.state.updated_at">更新：{{ formatTime(item.state.updated_at) }}</span>
            <span v-if="!item.state.started_at && !item.state.updated_at">尚无记录</span>
          </p>

          <div class="step-body">
            <template v-if="item.step === 'stress-plan'">
              <div class="preset-row">
                <span class="field-label">压测档位</span>
                <el-select
                  v-model="presetName"
                  class="preset-select"
                  placeholder="选择压测档位"
                  :loading="presetsLoading"
                  :disabled="busy || !appStore.canRunFlow"
                >
                  <el-option
                    v-for="preset in presets"
                    :key="preset.name"
                    :label="preset.name"
                    :value="preset.name"
                  />
                </el-select>
              </div>
              <p v-if="selectedPreset" class="preset-tools">
                <span class="field-label">工具组合：</span>
                {{ describeProfileTools(selectedPreset.profile.tools) }}
              </p>
              <p v-else-if="presetsError" class="step-hint">
                {{ presetsError }}
                <el-button link type="primary" size="small" @click="loadPresets">重试</el-button>
              </p>
              <p v-else-if="!presetsLoading" class="step-hint">
                暂无可用档位，压测将使用默认档位 burn-30m。
              </p>
            </template>

            <template v-else-if="item.step === 'review'">
              <template v-if="item.state.status === 'pending' || item.state.status === 'running'">
                <p class="step-hint">等待前序步骤完成后进入待复核状态。</p>
              </template>
              <template v-else-if="appStore.canReview">
                <div class="review-form">
                  <el-radio-group v-model="reviewForm.conclusion" :disabled="reviewSubmitting">
                    <el-radio value="pass">复核通过</el-radio>
                    <el-radio value="fail">复核不通过</el-radio>
                  </el-radio-group>
                  <el-input
                    v-model="reviewForm.note"
                    type="textarea"
                    :rows="2"
                    maxlength="500"
                    show-word-limit
                    placeholder="复核备注（选填）"
                    :disabled="reviewSubmitting"
                  />
                  <div class="step-actions">
                    <el-button
                      type="primary"
                      :loading="reviewSubmitting"
                      :disabled="busy"
                      @click="handleReview"
                    >
                      {{ item.state.status === 'review' ? '提交复核结论' : '重新提交复核结论' }}
                    </el-button>
                  </div>
                </div>
              </template>
              <p v-else class="step-hint">复核结论需由管理员或审核员填写。</p>
            </template>

            <template v-else>
              <div class="step-actions">
                <el-button
                  v-if="canViewCollectReport(item.step, item.state.status)"
                  link
                  type="primary"
                  @click="viewCollectReport"
                >
                  查看采集结果
                </el-button>
                <template v-if="isPartialCollectStep(item.step, item.state.status)">
                  <template v-if="appStore.canRunFlow">
                    <el-button
                      type="primary"
                      :loading="runningKey === item.step"
                      :disabled="busy || runningKey !== null"
                      @click="retryPartialCollect"
                    >
                      重试异常模块
                    </el-button>
                    <el-button
                      :loading="runningKey === item.step"
                      :disabled="busy || runningKey !== null"
                      @click="handleRun(item.step, '全量重新采集')"
                    >
                      全量重新采集
                    </el-button>
                  </template>
                  <el-button
                    v-else-if="appStore.canRunFlow"
                    type="primary"
                    :loading="runningKey === item.step"
                    :disabled="busy || runningKey !== null"
                    @click="handleRun(item.step, runActionLabel(item.step, item.state.status))"
                  >
                    {{ runActionLabel(item.step, item.state.status) }}
                  </el-button>
                  <span v-else class="step-hint">需要管理员或操作员权限执行此步骤。</span>
                </template>
                <template v-else>
                  <el-button
                    v-if="appStore.canRunFlow"
                    type="primary"
                    :loading="runningKey === item.step"
                    :disabled="busy || runningKey !== null"
                    @click="handleRun(item.step, runActionLabel(item.step, item.state.status))"
                  >
                    {{ runActionLabel(item.step, item.state.status) }}
                  </el-button>
                  <span v-else class="step-hint">需要管理员或操作员权限执行此步骤。</span>
                </template>
              </div>
              <p v-if="item.step === 'stress'" class="step-hint">
                当前选择档位：{{ presetName || 'burn-30m（默认）' }}
              </p>
            </template>
          </div>
        </article>
      </div>

      <section class="report-panel">
        <div class="report-info">
          <h3 class="section-title">验收报告</h3>
          <p class="report-desc">可随时基于最新采集与压测数据生成并归档验收报告。</p>
          <p v-if="latestReport" class="report-latest">
            最新报告：<span class="mono">{{ latestReport.filename }}</span>
            <span class="muted">（{{ formatTime(latestReport.uploaded_at) }}）</span>
          </p>
          <p v-else class="report-latest muted">尚未生成验收报告。</p>
        </div>
        <div class="report-actions">
          <el-button
            v-if="latestReport"
            :icon="Download"
            :loading="downloadingId === latestReport.id"
            @click="handleDownload(latestReport)"
          >
            下载报告
          </el-button>
          <el-button
            v-if="appStore.canRunFlow"
            type="primary"
            :loading="runningKey === 'report'"
            :disabled="busy || runningKey !== null"
            @click="handleRun('report', '生成报告')"
          >
            生成验收报告
          </el-button>
        </div>
      </section>

      <section class="task-panel">
        <header class="task-head">
          <div class="task-head-main">
            <h3 class="section-title">任务与日志</h3>
            <span v-if="hasActiveWork" class="task-polling">
              <span class="poll-dot"></span>执行中，自动刷新
            </span>
          </div>
          <el-button size="small" :icon="Refresh" :loading="tasksRefreshing" @click="refreshTasks">
            刷新
          </el-button>
        </header>

        <div v-if="taskError" class="task-error">
          <el-alert type="error" :closable="false" show-icon :title="taskError" />
          <el-button size="small" @click="refreshTasks">重试</el-button>
        </div>

        <div v-else-if="!tasks.length" class="task-empty">
          <el-empty description="暂无任务记录" :image-size="64" />
        </div>

        <div v-else class="task-body">
          <ul class="task-list">
            <li v-for="task in tasks" :key="task.id">
              <button
                type="button"
                class="task-item"
                :class="{ 'is-active': task.id === taskId }"
                @click="taskId = task.id"
              >
                <span class="task-item-top">
                  <span class="task-id mono">#{{ task.id }}</span>
                  <el-tag :type="taskStatusTagType(task.status)" size="small" effect="light">
                    {{ taskStatusLabel(task.status) }}
                  </el-tag>
                </span>
                <span class="task-item-kind">{{ taskKindLabel(task.kind) }}</span>
                <span class="task-item-time">{{ formatTime(task.updated_at) }}</span>
              </button>
            </li>
          </ul>

          <div class="task-log">
            <div class="task-log-head">
              <span v-if="selectedTask" class="task-log-title">
                任务 #{{ selectedTask.id }} · {{ taskKindLabel(selectedTask.kind) }}
              </span>
              <span v-else class="task-log-title">任务日志</span>
              <el-button
                v-if="
                  selectedTask &&
                  isTaskActive(selectedTask.status) &&
                  appStore.canRunFlow
                "
                type="danger"
                size="small"
                plain
                :loading="cancellingId === selectedTask.id"
                :disabled="cancellingId !== null && cancellingId !== selectedTask.id"
                @click="handleCancel(selectedTask)"
              >
                取消任务
              </el-button>
            </div>
            <pre v-if="taskDetailLoading && !selectedTask?.log" class="log-block">日志加载中…</pre>
            <pre v-else class="log-block">{{ selectedTask?.log?.trim() || '暂无日志输出' }}</pre>
          </div>
        </div>
      </section>
    </template>

    <NodeDetailDrawer
      v-if="machineId"
      v-model="credentialDrawer"
      :node-id="machineId"
      @changed="handleCredentialChanged"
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
import {
  cancelTask,
  downloadReport,
  fetchNode,
  fetchPresets,
  fetchReport,
  fetchSteps,
  fetchTask,
  fetchTasks,
  runStep,
  submitReview,
} from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type {
  DeliveryStep,
  DeliveryStepState,
  NodeDetail,
  Report,
  ReviewRequest,
  RunStepKind,
  StepStatus,
  StressPreset,
  Task,
} from '@/types/api'
import {
  DELIVERY_STEPS,
  STEP_LABELS,
  STEP_STATUS_LABELS,
  describeProfileTools,
  isTaskActive,
  stepStatusTagType,
  taskKindLabel,
  taskStatusLabel,
  taskStatusTagType,
} from '@/utils/delivery'
import { formatTime } from '@/utils/format'

const DEFAULT_PRESET = 'burn-30m'
const POLL_INTERVAL_MS = 3000
const TASK_LIMIT = 30

const RUN_LABELS: Partial<
  Record<DeliveryStep, { pending: string; retry: string; rerun: string; partial?: string }>
> = {
  precheck: { pending: '执行预检查', retry: '重试预检查', rerun: '重新预检查' },
  collect: {
    pending: '开始首次采集',
    retry: '重试首次采集',
    rerun: '重新首次采集',
    partial: '重试异常模块',
  },
  stress: { pending: '开始压力测试', retry: '重试压力测试', rerun: '重新压力测试' },
  'second-collect': {
    pending: '开始二次采集',
    retry: '重试二次采集',
    rerun: '重新二次采集',
  },
}

const RUN_KIND: Partial<Record<DeliveryStep | 'report', RunStepKind>> = {
  precheck: 'precheck',
  collect: 'collect',
  stress: 'stress',
  'second-collect': 'second-collect',
  report: 'report',
}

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

const taskId = ref<number | null>(null)
const taskDetail = ref<Task | null>(null)
const taskDetailLoading = ref(false)
const taskError = ref('')
const tasksRefreshing = ref(false)
const cancellingId = ref<number | null>(null)

const downloadingId = ref<number | null>(null)
const credentialDrawer = ref(false)

let loadSeq = 0
let taskDetailSeq = 0
let pollTimer: ReturnType<typeof setInterval> | null = null
let pollBusy = false

const orderedSteps = computed(() =>
  DELIVERY_STEPS.map((step) => {
    const found = steps.value.find((item) => item.step === step)
    const state: DeliveryStepState = found ?? {
      machine_id: machineId.value,
      step,
      status: 'pending',
      updated_at: '',
    }
    return { step, state }
  }),
)

const activeStepIndex = computed(() => {
  const index = orderedSteps.value.findIndex((item) => item.state.status !== 'success')
  return index === -1 ? orderedSteps.value.length : index
})

const selectedPreset = computed(
  () => presets.value.find((preset) => preset.name === presetName.value) ?? null,
)

const latestReport = computed<Report | null>(() => detail.value?.recent_reports?.[0] ?? null)

const selectedTask = computed<Task | null>(() => {
  if (taskId.value === null) return null
  if (taskDetail.value && taskDetail.value.id === taskId.value) return taskDetail.value
  return tasks.value.find((task) => task.id === taskId.value) ?? null
})

const hasActiveWork = computed(
  () =>
    tasks.value.some((task) => isTaskActive(task.status)) ||
    steps.value.some((step) => step.status === 'running'),
)

const busy = computed(() => hasActiveWork.value)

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

function stepIndex(step: DeliveryStep): number {
  return DELIVERY_STEPS.indexOf(step) + 1
}

function stepElStatus(status: StepStatus): 'wait' | 'process' | 'finish' | 'error' {
  switch (status) {
    case 'success':
      return 'finish'
    case 'failed':
      return 'error'
    case 'running':
      return 'process'
    case 'review':
      return 'process'
    case 'partial_success':
      return 'process'
    default:
      return 'wait'
  }
}

function runActionLabel(step: DeliveryStep, status: StepStatus): string {
  const labels = RUN_LABELS[step]
  if (!labels) return '执行'
  if (status === 'partial_success') return labels.partial ?? labels.retry
  if (status === 'success') return labels.rerun
  if (status === 'failed') return labels.retry
  return labels.pending
}

function canViewCollectReport(step: DeliveryStep, status: StepStatus): boolean {
  return step === 'collect' && (status === 'success' || status === 'partial_success')
}

function isPartialCollectStep(step: DeliveryStep, status: StepStatus): boolean {
  return status === 'partial_success' && step === 'collect'
}

async function loadPresets(): Promise<void> {
  presetsLoading.value = true
  presetsError.value = ''
  try {
    const res = await fetchPresets()
    presets.value = res.presets
    if (!presets.value.some((preset) => preset.name === presetName.value)) {
      presetName.value =
        presets.value.find((preset) => preset.name === DEFAULT_PRESET)?.name ?? ''
    }
  } catch (err) {
    presetsError.value = errorText(err, '压测档位加载失败')
  } finally {
    presetsLoading.value = false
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
    if (seq !== loadSeq) return
    detail.value = nodeRes
    steps.value = stepsRes.steps
    tasks.value = tasksRes.tasks
    if (taskId.value === null || !tasksRes.tasks.some((task) => task.id === taskId.value)) {
      taskId.value = tasksRes.tasks[0]?.id ?? null
    } else {
      void loadTaskDetail(taskId.value)
    }
    taskError.value = ''
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function loadNodeDetail(): Promise<void> {
  const id = machineId.value
  if (!id) return
  try {
    detail.value = await fetchNode(id)
  } catch {
    // 节点详情刷新失败不打断轮询
  }
}

async function loadTaskDetail(id: number | null): Promise<void> {
  const seq = ++taskDetailSeq
  if (id === null) {
    taskDetail.value = null
    taskDetailLoading.value = false
    return
  }
  taskDetailLoading.value = true
  try {
    const res = await fetchTask(id)
    if (seq !== taskDetailSeq) return
    taskDetail.value = res.task
    taskError.value = ''
  } catch (err) {
    if (seq !== taskDetailSeq) return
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
    const [stepsRes, tasksRes] = await Promise.all([
      fetchSteps(id),
      fetchTasks({ machine_id: id, limit: TASK_LIMIT }),
    ])
    steps.value = stepsRes.steps
    tasks.value = tasksRes.tasks
    if (taskId.value === null || !tasksRes.tasks.some((task) => task.id === taskId.value)) {
      taskId.value = tasksRes.tasks[0]?.id ?? null
    } else {
      await loadTaskDetail(taskId.value)
    }
    taskError.value = ''
  } catch (err) {
    taskError.value = errorText(err, '任务加载失败')
  } finally {
    tasksRefreshing.value = false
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

async function pollTick(): Promise<void> {
  if (pollBusy) return
  const id = machineId.value
  if (!id) return
  pollBusy = true
  const prevActiveIds = new Set(
    tasks.value.filter((task) => isTaskActive(task.status)).map((task) => task.id),
  )
  try {
    const [stepsRes, tasksRes] = await Promise.all([
      fetchSteps(id),
      fetchTasks({ machine_id: id, limit: TASK_LIMIT }),
    ])
    if (id !== machineId.value) return
    steps.value = stepsRes.steps
    tasks.value = tasksRes.tasks
    if (
      taskId.value === null ||
      !tasksRes.tasks.some((task) => task.id === taskId.value)
    ) {
      taskId.value = tasksRes.tasks[0]?.id ?? null
    }
    const hasActiveTask = tasksRes.tasks.some((task) => isTaskActive(task.status))
    const hasRunningStep = stepsRes.steps.some((step) => step.status === 'running')
    const finished = [...prevActiveIds].some((activeId) => {
      const found = tasksRes.tasks.find((task) => task.id === activeId)
      return !found || !isTaskActive(found.status)
    })
    if (finished) {
      void loadNodeDetail()
    }
    if (taskId.value !== null && (hasActiveTask || finished || taskDetailLoading.value)) {
      void loadTaskDetail(taskId.value)
    }
    if (!hasActiveTask && !hasRunningStep) {
      stopPolling()
    }
  } catch {
    // 轮询请求失败时保持当前视图，下次轮询自动重试
  } finally {
    pollBusy = false
  }
}

async function handleRun(
  step: DeliveryStep | 'report',
  label: string,
  extra?: { modules?: string[] },
): Promise<void> {
  if (!appStore.canRunFlow || busy.value || runningKey.value !== null) return
  const id = machineId.value
  const kind = RUN_KIND[step]
  if (!id || !kind) return
  runningKey.value = kind
  try {
    let body: { preset?: string; modules?: string[] } | undefined
    if (kind === 'stress' && presetName.value) {
      body = { preset: presetName.value }
    } else if (kind === 'collect' && extra?.modules?.length) {
      body = { modules: extra.modules }
    }
    const res = await runStep(id, kind, body)
    ElMessage.success(`${label}已提交，任务 #${res.task.id}`)
    taskId.value = res.task.id
    await loadAll(false)
  } catch (err) {
    ElMessage.error(errorText(err, `${label}失败`))
  } finally {
    runningKey.value = null
  }
}

async function retryPartialCollect(): Promise<void> {
  if (!appStore.canRunFlow || busy.value || runningKey.value !== null) return
  const id = machineId.value
  if (!id) return
  try {
    const res = await fetchReport(id, 'collect')
    const modules = Object.entries(res.report.modules ?? {})
      .filter(([, mod]) => mod.status === 'error')
      .map(([name]) => name)
    if (modules.length === 0) {
      ElMessage.warning('未发现异常模块，将执行全量采集')
      await handleRun('collect', '全量重新采集')
      return
    }
    await handleRun('collect', '重试异常模块', { modules })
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

function handleCredentialChanged(): void {
  void loadAll(false)
}

function goBack(): void {
  void router.push({ path: '/delivery' })
}

function viewCollectReport(): void {
  void router.push({ name: 'node-collect-report', params: { id: machineId.value } })
}

watch(taskId, (id) => {
  void loadTaskDetail(id)
})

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
  taskDetailSeq += 1
  detail.value = null
  steps.value = []
  tasks.value = []
  taskId.value = null
  taskDetail.value = null
  reviewForm.conclusion = 'pass'
  reviewForm.note = ''
  void loadAll(true)
})

onMounted(() => {
  if (!machineId.value) {
    error.value = '缺少机器 ID'
    return
  }
  void loadPresets()
  void loadAll(true)
})

onUnmounted(() => {
  stopPolling()
  loadSeq += 1
  taskDetailSeq += 1
})
</script>

<style scoped>
.delivery-view {
  min-width: 0;
}

.role-hint,
.credential-warning,
.load-error {
  margin-bottom: 16px;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.credential-warning-actions {
  margin-top: 8px;
}

.credential-warning-text {
  font-size: 12px;
  color: var(--muted);
}

.steps-panel {
  padding: 20px 16px 12px;
  margin-bottom: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
  overflow-x: auto;
}

.delivery-steps {
  min-width: 680px;
}

.delivery-steps :deep(.el-step__title) {
  font-size: 13px;
}

.delivery-steps :deep(.el-step__description) {
  font-size: 12px;
}

.step-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

.step-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
  padding: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.step-card.status-running {
  border-color: var(--brand);
  box-shadow: 0 0 0 2px var(--brand-soft);
}

.step-card.status-failed {
  border-color: var(--danger);
}

.step-card.status-review {
  border-color: var(--warning);
}

.step-card.status-partial_success {
  border-color: var(--warning);
}

.step-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.step-head-main {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.step-index {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  font-size: 12px;
  font-weight: 600;
  color: #fff;
  background: var(--ink);
  border-radius: 50%;
}

.step-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--ink);
}

.step-detail {
  margin: 0;
  padding: 8px 10px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--text);
  word-break: break-word;
  background: var(--bg);
  border-radius: var(--radius);
}

.step-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

.step-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 2px;
}

.step-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.step-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
}

.field-label {
  flex-shrink: 0;
  font-size: 13px;
  color: var(--muted);
}

.preset-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.preset-select {
  width: 220px;
  max-width: 100%;
}

.preset-tools {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  word-break: break-word;
}

.review-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.section-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--ink);
}

.report-panel {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 16px;
  margin-bottom: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.report-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.report-desc {
  margin: 0;
  font-size: 13px;
  color: var(--muted);
}

.report-latest {
  margin: 0;
  font-size: 13px;
  color: var(--text);
  word-break: break-all;
}

.report-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.muted {
  color: var(--muted);
}

.task-panel {
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.task-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--border);
}

.task-head-main {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}

.task-polling {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--brand-dark);
}

.poll-dot {
  width: 7px;
  height: 7px;
  background: var(--brand);
  border-radius: 50%;
  animation: poll-pulse 1.2s ease-in-out infinite;
}

@keyframes poll-pulse {
  0%,
  100% {
    opacity: 0.35;
  }
  50% {
    opacity: 1;
  }
}

.task-error {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
}

.task-empty {
  padding: 8px 16px;
}

.task-body {
  display: grid;
  grid-template-columns: 300px minmax(0, 1fr);
  min-height: 260px;
}

.task-list {
  max-height: 360px;
  padding: 8px;
  overflow-y: auto;
  border-right: 1px solid var(--border);
}

.task-list li + li {
  margin-top: 4px;
}

.task-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: 100%;
  padding: 8px 10px;
  font: inherit;
  color: var(--text);
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--radius);
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.task-item:hover {
  background: var(--bg);
}

.task-item.is-active {
  background: var(--brand-soft);
  border-color: var(--brand);
}

.task-item:focus-visible {
  outline: 2px solid var(--brand);
  outline-offset: -2px;
}

.task-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.task-id {
  font-size: 12px;
  color: var(--ink);
}

.task-item-kind {
  font-size: 13px;
  font-weight: 500;
  color: var(--ink);
}

.task-item-time {
  font-size: 12px;
  color: var(--muted);
}

.task-log {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.task-log-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border);
}

.task-log-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--ink);
}

.log-block {
  flex: 1;
  min-height: 200px;
  max-height: 360px;
  margin: 0;
  padding: 12px;
  overflow: auto;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-word;
  background: var(--bg);
}

@media (max-width: 900px) {
  .step-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .task-body {
    grid-template-columns: minmax(0, 1fr);
  }

  .task-list {
    max-height: 200px;
    border-right: none;
    border-bottom: 1px solid var(--border);
  }
}
</style>
