<template>
  <section class="step-panel">
    <header class="step-panel-head">
      <div class="step-head-main">
        <h2 class="step-title">{{ STEP_LABELS[state.step] }}</h2>
        <el-tag :type="stepStatusTagType(state.status)" size="small" effect="light">
          {{ STEP_STATUS_LABELS[state.status] }}
        </el-tag>
        <span class="step-index">步骤 {{ stepIndex }}/6</span>
      </div>

      <div
        v-if="state.step === 'collect'"
        class="step-actions"
      >
        <el-button
          v-if="canViewReport"
          link
          type="primary"
          @click="emit('view-report')"
        >
          查看采集结果
        </el-button>
        <template v-if="canRunFlow">
          <template v-if="state.status === 'partial_success'">
            <el-button
              v-if="hasReportErrors"
              type="primary"
              :disabled="busy || !hasCredentials"
              :title="noCredentialHint"
              @click="emit('retry-partial')"
            >
              重试异常模块
            </el-button>
            <el-button
              :type="hasReportErrors ? 'default' : 'primary'"
              :disabled="busy || !hasCredentials"
              :title="noCredentialHint"
              @click="runStep('collect', 'collect', '全量重新采集')"
            >
              全量重新采集
            </el-button>
          </template>
          <el-button
            v-else
            type="primary"
            :disabled="busy || !hasCredentials"
            :title="noCredentialHint"
            @click="runStep('collect', 'collect', stepRunLabel('collect', state.status))"
          >
            {{ stepRunLabel('collect', state.status) }}
          </el-button>
        </template>
        <span v-else class="permission-note">需要管理员或操作员权限执行此步骤。</span>
      </div>

      <div
        v-else-if="state.step === 'precheck' || state.step === 'second-collect'"
        class="step-actions"
      >
        <el-button
          v-if="canRunFlow"
          type="primary"
          :disabled="busy || !hasCredentials"
          :title="noCredentialHint"
          @click="runStep(state.step, STEP_RUN_KINDS[state.step], stepRunLabel(state.step, state.status))"
        >
          {{ stepRunLabel(state.step, state.status) }}
        </el-button>
        <span v-else class="permission-note">需要管理员或操作员权限执行此步骤。</span>
      </div>

      <div v-else-if="state.step === 'stress'" class="step-actions">
        <el-button
          v-if="canRunFlow"
          type="primary"
          :disabled="busy || !hasCredentials"
          :title="noCredentialHint"
          @click="runStep('stress', 'stress', stepRunLabel('stress', state.status))"
        >
          {{ stepRunLabel('stress', state.status) }}
        </el-button>
        <span v-else class="permission-note">需要管理员或操作员权限执行此步骤。</span>
      </div>
    </header>

    <div v-if="timing || runId || state.status === 'review'" class="step-meta">
      <template v-if="timing">
        <span>耗时 {{ timing.durationText }}</span>
        <span>开始 {{ formatTime(timing.startedAt) }}</span>
        <span v-if="!timing.live">更新 {{ formatTime(timing.updatedAt) }}</span>
      </template>
      <span v-if="state.status === 'review'">等待人工复核</span>
      <span v-if="runId">run {{ runId }}</span>
    </div>

    <div class="explanation">
      <p>
        <span class="exp-label">发生了什么：</span>{{ explanation.what }}
      </p>
      <p v-if="explanation.impact">
        <span class="exp-label">影响：</span>{{ explanation.impact }}
      </p>
      <p class="exp-next">
        <span class="exp-label">下一步：</span>{{ explanation.next }}
      </p>
      <p class="server-detail">
        <span class="exp-label">服务端说明：</span>{{ explanation.serverDetail }}
      </p>
    </div>

    <section v-if="state.step === 'stress-plan'" class="step-operations">
      <div class="preset-field">
        <label class="field-label" for="delivery-preset-select">压测档位</label>
        <el-select
          id="delivery-preset-select"
          class="preset-select"
          :model-value="presetName"
          :loading="presetsLoading"
          :disabled="busy || !canRunFlow"
          :placeholder="`默认档位 ${DEFAULT_PRESET}`"
          @update:model-value="handlePresetUpdate"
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
        工具组合：{{ describeProfileTools(selectedPreset.profile.tools) }}
      </p>
      <p v-else-if="!presetsLoading && !presets.length" class="preset-empty">
        {{ presetEmptyText }}
      </p>
      <div v-if="presetsError" class="preset-error">
        <el-alert
          type="error"
          :closable="false"
          show-icon
          :title="`压测档位加载失败：${presetsError}`"
        />
        <el-button size="small" :loading="presetsLoading" @click="emit('load-presets')">
          重试
        </el-button>
      </div>
    </section>

    <section v-if="state.step === 'stress'" class="step-operations">
      <div class="operation-row">
        <span class="preset-current">
          当前选择档位：{{ presetName || `${DEFAULT_PRESET}（默认）` }}
        </span>
      </div>
    </section>

    <section v-if="state.step === 'review'" class="step-operations review-section">
      <p v-if="state.status === 'pending' || state.status === 'running'" class="review-wait">
        等待前序步骤完成后进入待复核状态。
      </p>

      <template v-else-if="canReview">
        <div v-if="state.status === 'success' && !editingReview" class="review-result">
          <span class="review-result-text">{{ reviewSummary }}</span>
          <el-button size="small" @click="editingReview = true">修改复核结论</el-button>
        </div>

        <form v-else class="review-form" @submit.prevent="emit('submit-review')">
          <div class="form-field">
            <span class="field-label">复核结论</span>
            <el-radio-group :model-value="reviewConclusion" @update:model-value="handleReviewConclusion">
              <el-radio value="pass">复核通过</el-radio>
              <el-radio value="fail">复核不通过</el-radio>
            </el-radio-group>
          </div>
          <div class="form-field">
            <label class="field-label" for="delivery-review-note">复核备注</label>
            <el-input
              id="delivery-review-note"
              type="textarea"
              :model-value="reviewNote"
              :rows="3"
              maxlength="500"
              show-word-limit
              placeholder="复核备注（选填）"
              @update:model-value="handleReviewNoteUpdate"
            />
          </div>
          <div class="form-actions">
            <el-button
              type="primary"
              native-type="submit"
              :loading="reviewSubmitting"
              :disabled="busy || reviewSubmitting"
            >
              {{ reviewSubmitLabel }}
            </el-button>
            <el-button v-if="state.status === 'success'" @click="editingReview = false">
              取消
            </el-button>
          </div>
        </form>
      </template>

      <template v-else>
        <p class="permission-note">复核结论需由管理员或审核员填写。</p>
        <p v-if="state.status === 'success' || state.status === 'failed'" class="review-readonly">
          {{ reviewReadonlyText }}
        </p>
      </template>
    </section>

    <section class="log-section">
      <header class="log-head">
        <h3 class="log-title">
          {{ task ? `任务日志（#${task.id} · ${taskKindLabel(task.kind)}）` : '任务日志' }}
        </h3>
        <el-button v-if="task" size="small" @click="emit('toggle-log')">
          {{ logExpanded ? '收起日志' : '展开日志' }}
        </el-button>
      </header>
      <DeliveryTaskLog
        v-if="logExpanded"
        :task="task"
        :loading="taskDetailLoading"
        :error="taskError"
        :can-run-flow="canRunFlow"
        :cancelling="cancellingId === task?.id"
        :show-title="false"
        @retry="emit('retry-task')"
        @cancel="handleCancelTask"
      />
      <p v-else-if="!task" class="log-empty">该步骤暂无任务记录</p>
    </section>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import DeliveryTaskLog from '@/components/delivery/DeliveryTaskLog.vue'
import type {
  CollectReport,
  DeliveryStep,
  DeliveryStepState,
  RunStepKind,
  StressPreset,
  Task,
} from '@/types/api'
import {
  DELIVERY_STEPS,
  STEP_LABELS,
  STEP_RUN_KINDS,
  STEP_STATUS_LABELS,
  collectErrorModules,
  collectReportStep,
  describeProfileTools,
  deriveStepExplanation,
  extractRunId,
  parseReviewDetail,
  stepRunLabel,
  stepStatusTagType,
  stepTiming,
  taskForStep,
  taskKindLabel,
} from '@/utils/delivery'
import { formatTime } from '@/utils/format'

const DEFAULT_PRESET = 'burn-30m'

const props = defineProps<{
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
}>()

const emit = defineEmits<{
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
}>()

const editingReview = ref(false)

watch(
  () => [props.state.step, props.state.machine_id],
  () => {
    editingReview.value = false
  },
)

watch(
  () => props.state.status,
  (status) => {
    if (status === 'success') editingReview.value = false
  },
)

const stepIndex = computed(() => DELIVERY_STEPS.indexOf(props.state.step) + 1)
const timing = computed(() => stepTiming(props.state, props.nowMs))
const runId = computed(() => extractRunId(props.state, props.collectReport))
const task = computed(() => taskForStep(props.state.step, props.tasks, props.taskDetail))
const explanation = computed(() =>
  deriveStepExplanation(props.state, {
    canRunFlow: props.canRunFlow,
    canReview: props.canReview,
    collectReport: props.collectReport,
  }),
)

const canViewReport = computed(
  () =>
    collectReportStep(props.state.step) === 'collect' &&
    (props.state.status === 'success' || props.state.status === 'partial_success') &&
    props.canRunFlow &&
    props.collectReport !== null,
)

const hasReportErrors = computed(
  () => props.collectReport !== null && collectErrorModules(props.collectReport).length > 0,
)

const noCredentialHint = computed(() => (!props.hasCredentials ? '请先登记 SSH 凭据' : undefined))
const presetEmptyText = `暂无可用档位，压测将使用默认档位 ${DEFAULT_PRESET}。`
const selectedPreset = computed(
  () => props.presets.find((preset) => preset.name === props.presetName) ?? null,
)

const reviewSummary = computed(() => {
  const parsed = parseReviewDetail(props.state.detail)
  const base = parsed.conclusion === 'fail' ? '复核未通过' : '复核通过'
  return parsed.note ? `${base}（备注：${parsed.note}）` : base
})

const reviewReadonlyText = computed(() => {
  const parsed = parseReviewDetail(props.state.detail)
  const base = parsed.conclusion === 'fail' ? '复核未通过' : '复核通过'
  const withNote = parsed.note ? `${base}（备注：${parsed.note}）` : base
  if (props.state.status === 'failed' && props.state.detail?.startsWith('复核结论：')) {
    return parsed.conclusion === 'fail' ? withNote : base
  }
  if (props.state.status === 'failed') return parsed.note && parsed.conclusion ? withNote : base
  return withNote
})

const reviewSubmitLabel = computed(() =>
  props.state.status === 'success' || props.state.status === 'failed'
    ? '重新提交复核结论'
    : '提交复核结论',
)

function runStep(step: DeliveryStep, runKind: RunStepKind, label: string) {
  emit('run', { step, runKind, label })
}

function handleCancelTask() {
  if (task.value) emit('cancel-task', task.value)
}

function handlePresetUpdate(value: unknown) {
  if (typeof value === 'string') emit('update:presetName', value)
}

function handleReviewConclusion(value: unknown) {
  if (value === 'pass' || value === 'fail') emit('update:reviewConclusion', value)
}

function handleReviewNoteUpdate(value: string) {
  emit('update:reviewNote', value)
}
</script>

<style scoped>
.step-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.step-panel-head {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px 12px;
}

.step-head-main {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.step-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--ink);
}

.step-index {
  font-size: 12px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}

.step-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-left: auto;
}

.step-actions .el-button + .el-button {
  margin-left: 0;
}

.permission-note {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

.step-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 8px;
  font-size: 12px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}

.step-meta > span + span::before {
  margin-right: 8px;
  color: var(--border);
  content: '·';
}

.explanation {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px;
  font-size: 13px;
  line-height: 1.6;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.explanation p {
  margin: 0;
  color: var(--text);
  word-break: break-word;
}

.explanation .exp-label {
  font-weight: 600;
  color: var(--ink);
}

.explanation .exp-next {
  color: var(--brand-dark);
  font-weight: 500;
}

.explanation .exp-next .exp-label {
  color: var(--brand-dark);
}

.explanation .server-detail {
  font-size: 12px;
  color: var(--muted);
  white-space: pre-wrap;
}

.explanation .server-detail .exp-label {
  font-weight: 500;
  color: var(--muted);
}

.step-operations {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.preset-field {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.field-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ink);
}

.preset-select {
  width: 220px;
  max-width: 100%;
}

.preset-tools {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
  word-break: break-word;
}

.preset-empty {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

.preset-error {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.preset-error .el-alert {
  flex: 1 1 240px;
}

.operation-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.preset-current {
  font-size: 13px;
  color: var(--text);
}

.review-wait,
.review-readonly,
.review-result-text {
  margin: 0;
  font-size: 13px;
  color: var(--text);
}

.review-result {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.review-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.form-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.form-actions .el-button + .el-button {
  margin-left: 0;
}

.log-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  padding-top: 12px;
  border-top: 1px solid var(--border);
}

.log-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.log-title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
  word-break: break-word;
}

.log-empty {
  margin: 0;
  padding: 12px;
  font-size: 12px;
  color: var(--muted);
  background: var(--bg);
  border: 1px dashed var(--border);
  border-radius: var(--radius);
}

.log-section :deep(.task-log) {
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

@media (max-width: 767.98px) {
  .step-panel {
    padding: 12px;
  }

  .step-actions {
    justify-content: flex-start;
    width: 100%;
    margin-left: 0;
  }

  .preset-select {
    width: 100%;
  }

  .preset-field {
    align-items: stretch;
    flex-direction: column;
  }
}
</style>
