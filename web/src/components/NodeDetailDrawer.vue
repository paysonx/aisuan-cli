<template>
  <el-drawer
    :model-value="modelValue"
    size="560px"
    :destroy-on-close="false"
    class="node-detail-drawer"
    title="节点详情"
    @update:model-value="handleModelUpdate"
  >
    <template #header="{ titleId }">
      <div class="drawer-head">
        <div class="drawer-head-main">
          <div class="drawer-head-row">
            <span :id="titleId" class="drawer-machine mono" :title="headerMachineId">
              {{ headerMachineId }}
            </span>
            <el-tag
              v-if="detail"
              :type="detail.online ? 'success' : 'info'"
              size="small"
              effect="light"
              round
            >
              {{ detail.online ? '在线' : '离线' }}
            </el-tag>
          </div>
          <div v-if="detail" class="drawer-hostname" :title="detail.hostname">
            {{ detail.hostname || '—' }}
          </div>
        </div>
      </div>
    </template>

    <div class="drawer-body">
      <el-alert
        v-if="error"
        type="error"
        :closable="false"
        show-icon
        :title="`节点详情加载失败：${error}`"
        class="drawer-error"
      >
        <el-button size="small" type="primary" plain :loading="loading" @click="reload">
          重试
        </el-button>
      </el-alert>

      <el-skeleton v-if="loading" :rows="8" animated class="drawer-skeleton" />

      <el-empty v-else-if="!error && !detail" description="未选择节点" :image-size="72" />

      <div v-else-if="detail" class="node-detail">
        <el-descriptions :column="1" border class="node-desc">
          <el-descriptions-item label="机器 ID">
            <span class="mono">{{ detail.machine_id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="主机名">{{ detail.hostname || '—' }}</el-descriptions-item>
          <el-descriptions-item label="IP">
            <div v-if="detail.ips.length" class="ip-list">
              <span v-for="ip in detail.ips" :key="ip" class="mono ip-line">{{ ip }}</span>
            </div>
            <span v-else>—</span>
          </el-descriptions-item>
          <el-descriptions-item label="操作系统">{{ detail.os || '—' }}</el-descriptions-item>
          <el-descriptions-item label="最近心跳">
            {{ formatTime(detail.last_seen) }}
            <span class="muted">（{{ formatRelativeTime(detail.last_seen) }}）</span>
          </el-descriptions-item>
          <el-descriptions-item label="首次上报">
            {{ formatTime(detail.created_at) }}
          </el-descriptions-item>
          <el-descriptions-item label="SSH 凭据">
            <el-tag
              :type="detail.has_credentials ? 'success' : 'info'"
              size="small"
              effect="light"
            >
              {{ detail.has_credentials ? '已登记' : '未登记' }}
            </el-tag>
          </el-descriptions-item>
        </el-descriptions>

        <div class="credential-bar">
          <el-button type="primary" @click="openDelivery">进入交付流程</el-button>
          <el-button v-if="appStore.canRunFlow" plain @click="toggleForm">
            登记/更新 SSH 凭据
          </el-button>
        </div>

        <el-form
          v-if="formOpen"
          ref="formRef"
          :model="form"
          :rules="rules"
          label-position="top"
          class="credential-form"
          @submit.prevent="submitCredentials"
        >
          <el-alert
            type="info"
            :closable="false"
            show-icon
            :title="CREDENTIAL_HINT"
            class="credential-alert"
          />

          <el-form-item label="用户名" prop="username">
            <el-input
              v-model="form.username"
              placeholder="请输入 SSH 用户名"
              clearable
              autocomplete="off"
            />
          </el-form-item>

          <el-form-item label="认证方式" prop="auth_type">
            <el-radio-group v-model="form.auth_type" @change="handleAuthTypeChange">
              <el-radio value="password">密码认证</el-radio>
              <el-radio value="key">密钥认证</el-radio>
            </el-radio-group>
          </el-form-item>

          <el-form-item v-if="form.auth_type === 'password'" label="密码" prop="password">
            <el-input
              v-model="form.password"
              type="password"
              show-password
              placeholder="请输入密码"
              autocomplete="new-password"
            />
          </el-form-item>

          <el-form-item v-else label="私钥" prop="private_key">
            <el-input
              v-model="form.private_key"
              type="textarea"
              :rows="5"
              placeholder="请输入私钥"
            />
          </el-form-item>

          <div class="form-actions">
            <el-button :disabled="saving" @click="closeForm">取消</el-button>
            <el-button type="primary" native-type="submit" :loading="saving">保存凭据</el-button>
          </div>
        </el-form>

        <section class="drawer-section">
          <h3 class="section-title">
            最近执行
            <span class="section-count">{{ recentExecs.length }}/10</span>
          </h3>
          <el-table
            v-if="recentExecs.length"
            :data="recentExecs"
            size="small"
            class="exec-table"
            @row-click="handleExecRowClick"
          >
            <el-table-column label="命令" min-width="150">
              <template #default="{ row }">
                <span class="mono exec-cmd" :title="row.cmd">{{ truncate(row.cmd, 36) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="结果" width="80">
              <template #default="{ row }">
                <el-tag
                  :type="row.exit_code === 0 ? 'success' : 'danger'"
                  size="small"
                  effect="light"
                  :title="`退出码 ${row.exit_code}`"
                >
                  {{ row.exit_code === 0 ? '成功' : '失败' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="耗时" width="80">
              <template #default="{ row }">
                <span class="time-cell">{{ formatDuration(row.duration_ms) }}</span>
              </template>
            </el-table-column>
            <el-table-column label="时间" width="150">
              <template #default="{ row }">
                <span class="time-cell">{{ formatTime(row.created_at) }}</span>
              </template>
            </el-table-column>
          </el-table>
          <el-empty v-else description="暂无执行记录" :image-size="60" />
        </section>

        <section class="drawer-section">
          <h3 class="section-title">
            最近报告
            <span class="section-count">{{ recentReports.length }}/5</span>
          </h3>
          <ul v-if="recentReports.length" class="report-list">
            <li v-for="report in recentReports" :key="report.id" class="report-row">
              <div class="report-main">
                <span class="report-name mono" :title="report.filename">
                  {{ truncate(report.filename, 30) }}
                </span>
                <span class="report-meta">
                  {{ formatBytes(report.size) }} · {{ formatTime(report.uploaded_at) }}
                </span>
              </div>
              <el-button
                link
                type="primary"
                size="small"
                class="report-download"
                :loading="downloadingReportId === report.id"
                @click="handleReportDownload(report)"
              >
                下载
              </el-button>
            </li>
          </ul>
          <el-empty v-else description="暂无报告" :image-size="60" />
        </section>
      </div>
    </div>

    <template #footer>
      <div class="drawer-footer">
        <el-button
          v-if="appStore.canRunFlow"
          type="danger"
          plain
          :loading="deleting"
          :disabled="!nodeId"
          @click="handleDelete"
        >
          删除节点
        </el-button>
        <el-button @click="closeDrawer">关闭</el-button>
      </div>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import { deleteNode, downloadReport as apiDownloadReport, fetchNode, saveNodeCredentials } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { CredentialRequest, ExecResult, NodeDetail, Report } from '@/types/api'
import {
  formatBytes,
  formatDuration,
  formatRelativeTime,
  formatTime,
  truncate,
} from '@/utils/format'

const CREDENTIAL_HINT =
  '凭据只写不回显；种子演示节点 IP 为占位 10.10.0.x，登记后重跑仍会返回真实 SSH 连接失败（502/504）；要演示重跑成功需先 beacon 上报真实可达主机再登记凭据。'
const DELETE_CONFIRM_PREFIX = '将同时删除该节点的 SSH 凭据，历史执行记录与报告保留。'

const props = defineProps<{
  modelValue: boolean
  nodeId: string | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'changed'): void
  (e: 'open-exec', id: number): void
  (e: 'open-delivery', machineId: string): void
}>()

const appStore = useAppStore()

const detail = ref<NodeDetail | null>(null)
const loading = ref(false)
const error = ref('')
const formOpen = ref(false)
const saving = ref(false)
const deleting = ref(false)
const downloadingReportId = ref<number | null>(null)

const formRef = ref<FormInstance>()
const form = reactive<{
  username: string
  auth_type: 'password' | 'key'
  password: string
  private_key: string
}>({
  username: '',
  auth_type: 'password',
  password: '',
  private_key: '',
})

const rules: FormRules = {
  username: [
    {
      validator: (_rule, value: string, callback) => {
        if (typeof value !== 'string' || value.trim() === '') {
          callback(new Error('请输入 SSH 用户名'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
  password: [
    {
      validator: (_rule, value: string, callback) => {
        if (form.auth_type !== 'password') {
          callback()
          return
        }
        if (typeof value !== 'string' || value === '') {
          callback(new Error('请输入密码'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
  private_key: [
    {
      validator: (_rule, value: string, callback) => {
        if (form.auth_type !== 'key') {
          callback()
          return
        }
        if (typeof value !== 'string' || value.trim() === '') {
          callback(new Error('请输入私钥'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
}

const headerMachineId = computed(() => detail.value?.machine_id ?? props.nodeId ?? '节点详情')
const recentExecs = computed(() => (detail.value ? detail.value.recent_execs.slice(0, 10) : []))
const recentReports = computed(() => (detail.value ? detail.value.recent_reports.slice(0, 5) : []))

let loadSeq = 0

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function resetForm(): void {
  formRef.value?.clearValidate()
  form.username = ''
  form.auth_type = 'password'
  form.password = ''
  form.private_key = ''
}

function closeForm(): void {
  resetForm()
  formOpen.value = false
}

function toggleForm(): void {
  if (!appStore.canRunFlow) return
  if (formOpen.value) {
    closeForm()
  } else {
    resetForm()
    formOpen.value = true
  }
}

function handleAuthTypeChange(): void {
  if (form.auth_type === 'password') {
    form.private_key = ''
  } else {
    form.password = ''
  }
  formRef.value?.clearValidate(['password', 'private_key'])
}

async function loadNode(id: string): Promise<void> {
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const res = await fetchNode(id)
    if (seq !== loadSeq) return
    detail.value = res
  } catch (err) {
    if (seq !== loadSeq) return
    detail.value = null
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function reload(): void {
  if (props.nodeId) {
    void loadNode(props.nodeId)
  }
}

function resetForOpen(): void {
  closeForm()
  detail.value = null
  error.value = ''
  saving.value = false
  deleting.value = false
}

function resetAll(): void {
  loadSeq += 1
  loading.value = false
  resetForOpen()
}

watch(
  () => [props.modelValue, props.nodeId] as const,
  ([open, id], prev) => {
    if (!open) {
      resetAll()
      return
    }
    const prevOpen = prev?.[0] ?? false
    const prevId = prev?.[1] ?? null
    if (!prevOpen || prevId !== id) {
      resetForOpen()
      if (id) {
        void loadNode(id)
      }
    }
  },
  { immediate: true },
)

async function submitCredentials(): Promise<void> {
  const id = props.nodeId
  if (!appStore.canRunFlow) return
  if (saving.value || !id) return
  const formEl = formRef.value
  if (!formEl) return
  try {
    await formEl.validate()
  } catch {
    return
  }

  const payload: CredentialRequest = {
    username: form.username.trim(),
    auth_type: form.auth_type,
  }
  if (form.auth_type === 'password') {
    payload.password = form.password
  } else {
    payload.private_key = form.private_key
  }

  saving.value = true
  try {
    await saveNodeCredentials(id, payload)
    ElMessage.success('SSH 凭据已登记')
    emit('changed')
    if (props.nodeId === id) {
      closeForm()
      await loadNode(id)
    }
  } catch (err) {
    ElMessage.error(errorText(err, '保存凭据失败'))
  } finally {
    saving.value = false
  }
}

async function handleDelete(): Promise<void> {
  const id = props.nodeId
  if (!appStore.canRunFlow) return
  if (!id || deleting.value) return
  try {
    await ElMessageBox.confirm(
      `${DELETE_CONFIRM_PREFIX}确认删除节点 ${id}？`,
      '删除节点',
      {
        type: 'warning',
        confirmButtonText: '删除',
        cancelButtonText: '取消',
      },
    )
  } catch {
    return
  }
  deleting.value = true
  try {
    await deleteNode(id)
    ElMessage.success('节点已删除')
    emit('changed')
    emit('update:modelValue', false)
  } catch (err) {
    ElMessage.error(errorText(err, '删除节点失败'))
  } finally {
    deleting.value = false
  }
}

function handleExecRowClick(row: ExecResult): void {
  if (!appStore.isAdmin) return
  emit('open-exec', row.id)
}

function openDelivery(): void {
  const id = props.nodeId
  if (!id) return
  emit('open-delivery', id)
}

async function handleReportDownload(report: Report): Promise<void> {
  if (downloadingReportId.value !== null) return
  downloadingReportId.value = report.id
  try {
    await apiDownloadReport(report.id, report.filename)
    ElMessage.success('报告下载已开始')
  } catch (err) {
    ElMessage.error(errorText(err, '报告下载失败'))
  } finally {
    downloadingReportId.value = null
  }
}

function closeDrawer(): void {
  emit('update:modelValue', false)
}

function handleModelUpdate(value: boolean): void {
  emit('update:modelValue', value)
}
</script>

<style scoped>
.drawer-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  min-width: 0;
}

.drawer-head-main {
  min-width: 0;
}

.drawer-head-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.drawer-machine {
  font-size: 16px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--ink);
  word-break: break-all;
}

.drawer-hostname {
  margin-top: 2px;
  overflow: hidden;
  font-size: 13px;
  color: var(--muted);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.drawer-body {
  min-width: 0;
}

.drawer-error {
  margin-bottom: 16px;
}

.drawer-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.drawer-skeleton {
  padding: 4px 0;
}

.node-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.node-desc :deep(.el-descriptions__label) {
  width: 96px;
  font-weight: 500;
  color: var(--muted);
}

.node-desc :deep(.el-descriptions__content) {
  color: var(--text);
  word-break: break-word;
}

.ip-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ip-line {
  word-break: break-all;
}

.muted {
  color: var(--muted);
}

.credential-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.credential-form {
  padding: 14px;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.credential-form :deep(.el-form-item) {
  margin-bottom: 14px;
}

.credential-form :deep(.el-alert__title) {
  font-size: 12px;
  line-height: 1.6;
  white-space: normal;
  word-break: break-word;
}

.credential-alert {
  margin-bottom: 14px;
}

.form-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.drawer-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.section-title {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.section-count {
  font-size: 12px;
  font-weight: 400;
  color: var(--muted);
}

.exec-table {
  width: 100%;
}

.exec-table :deep(th.el-table__cell) {
  padding: 6px 0;
  font-weight: 500;
  color: var(--muted);
  background: var(--bg);
}

.exec-table :deep(td.el-table__cell) {
  padding: 6px 0;
}

.exec-table :deep(.el-table__row) {
  cursor: pointer;
}

.exec-cmd {
  font-size: 12px;
}

.time-cell {
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
}

.report-list {
  display: flex;
  flex-direction: column;
}

.report-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px dashed var(--border);
}

.report-row:last-child {
  padding-bottom: 0;
  border-bottom: none;
}

.report-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.report-name {
  overflow: hidden;
  font-size: 13px;
  color: var(--text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.report-meta {
  font-size: 12px;
  color: var(--muted);
}

.report-download {
  flex-shrink: 0;
}

.drawer-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}

:global(.node-detail-drawer .el-drawer__header) {
  align-items: flex-start;
  padding: 14px 20px;
  margin-bottom: 0;
  border-bottom: 1px solid var(--border);
}

:global(.node-detail-drawer .el-drawer__body) {
  padding: 16px 20px;
}

:global(.node-detail-drawer .el-drawer__footer) {
  padding: 12px 20px;
  border-top: 1px solid var(--border);
}
</style>
