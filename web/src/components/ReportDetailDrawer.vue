<template>
  <el-drawer
    :model-value="modelValue"
    size="560px"
    :destroy-on-close="false"
    class="report-detail-drawer"
    title="报告详情"
    @update:model-value="handleModelUpdate"
  >
    <div class="drawer-body">
      <el-alert
        v-if="error"
        type="error"
        :closable="false"
        show-icon
        :title="`报告详情加载失败：${error}`"
        class="drawer-error"
      >
        <el-button size="small" type="primary" plain :loading="loading" @click="reload">
          重试
        </el-button>
      </el-alert>

      <el-skeleton v-if="loading" :rows="8" animated class="drawer-skeleton" />

      <el-empty v-else-if="!error && !detail" description="未选择报告" :image-size="72" />

      <div v-else-if="detail" class="report-detail">
        <el-descriptions :column="1" border class="report-desc">
          <el-descriptions-item label="ID">
            <span class="mono">#{{ detail.id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="机器">
            <span class="mono">{{ detail.machine_id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="文件名">
            <span class="mono filename">{{ detail.filename }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="大小">{{ formatBytes(detail.size) }}</el-descriptions-item>
          <el-descriptions-item label="上传时间">
            {{ formatTime(detail.uploaded_at) }}
          </el-descriptions-item>
        </el-descriptions>

        <section class="detail-section">
          <h3 class="section-title">Manifest</h3>
          <pre class="json-block">{{ manifestText }}</pre>
        </section>
      </div>
    </div>

    <template #footer>
      <div class="drawer-footer">
        <div class="footer-actions">
          <el-button
            type="primary"
            :loading="downloading"
            :disabled="!canAct"
            @click="handleDownload"
          >
            下载
          </el-button>
          <el-button
            v-if="appStore.canRunFlow"
            type="danger"
            plain
            :loading="deleting"
            :disabled="!canAct"
            @click="handleDelete"
          >
            删除
          </el-button>
        </div>
        <el-button @click="closeDrawer">关闭</el-button>
      </div>
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { deleteReport, downloadReport, fetchReport } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { Report } from '@/types/api'
import { formatBytes, formatTime } from '@/utils/format'

const DELETE_CONFIRM_TEXT = '确认删除该报告及其归档文件？此操作不可恢复。'

const appStore = useAppStore()

const props = defineProps<{
  modelValue: boolean
  reportId: number | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'changed'): void
}>()

const detail = ref<Report | null>(null)
const loading = ref(false)
const error = ref('')
const confirmingDelete = ref(false)
const pendingDeleteId = ref<number | null>(null)
const downloading = ref(false)

let loadSeq = 0

const deleting = computed(
  () => props.reportId !== null && pendingDeleteId.value === props.reportId,
)

const actionBusy = computed(
  () => confirmingDelete.value || pendingDeleteId.value !== null || downloading.value,
)

const canAct = computed(
  () =>
    props.reportId !== null &&
    detail.value !== null &&
    !loading.value &&
    !error.value &&
    !actionBusy.value,
)

const manifestText = computed(() => JSON.stringify(detail.value?.manifest ?? {}, null, 2))

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

async function loadReport(id: number): Promise<void> {
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const res = await fetchReport(id)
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
  if (props.reportId !== null) {
    void loadReport(props.reportId)
  }
}

function resetForOpen(): void {
  detail.value = null
  error.value = ''
}

function resetAll(): void {
  loadSeq += 1
  loading.value = false
  confirmingDelete.value = false
  resetForOpen()
}

watch(
  () => [props.modelValue, props.reportId] as const,
  ([open, id], prev) => {
    if (!open) {
      resetAll()
      return
    }
    const prevOpen = prev?.[0] ?? false
    const prevId = prev?.[1] ?? null
    if (!prevOpen || prevId !== id) {
      resetForOpen()
      if (id !== null) {
        void loadReport(id)
      }
    }
  },
  { immediate: true },
)

async function handleDownload(): Promise<void> {
  const report = detail.value
  if (!report || downloading.value) return
  downloading.value = true
  try {
    await downloadReport(report.id, report.filename)
    ElMessage.success('报告下载已开始')
  } catch (err) {
    ElMessage.error(errorText(err, '报告下载失败'))
  } finally {
    downloading.value = false
  }
}

async function handleDelete(): Promise<void> {
  const id = props.reportId
  if (!appStore.canRunFlow) return
  if (id === null || !detail.value || actionBusy.value) return
  confirmingDelete.value = true
  try {
    await ElMessageBox.confirm(DELETE_CONFIRM_TEXT, '删除报告', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  } finally {
    confirmingDelete.value = false
  }
  if (!props.modelValue || props.reportId !== id || pendingDeleteId.value !== null) return
  pendingDeleteId.value = id
  try {
    await deleteReport(id)
    ElMessage.success('报告已删除')
    emit('changed')
    if (props.modelValue && props.reportId === id) {
      emit('update:modelValue', false)
    }
  } catch (err) {
    ElMessage.error(errorText(err, '删除报告失败'))
  } finally {
    if (pendingDeleteId.value === id) pendingDeleteId.value = null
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

.report-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.report-desc :deep(.el-descriptions__label) {
  width: 96px;
  font-weight: 500;
  color: var(--muted);
}

.report-desc :deep(.el-descriptions__content) {
  color: var(--text);
  word-break: break-word;
}

.filename {
  word-break: break-all;
}

.detail-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.section-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.json-block {
  max-height: 360px;
  margin: 0;
  padding: 10px 12px;
  overflow: auto;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  white-space: pre;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.drawer-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}

.footer-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

:global(.report-detail-drawer .el-drawer__header) {
  align-items: flex-start;
  padding: 14px 20px;
  margin-bottom: 0;
  border-bottom: 1px solid var(--border);
}

:global(.report-detail-drawer .el-drawer__body) {
  padding: 16px 20px;
}

:global(.report-detail-drawer .el-drawer__footer) {
  padding: 12px 20px;
  border-top: 1px solid var(--border);
}
</style>
