<template>
  <el-drawer
    :model-value="modelValue"
    size="560px"
    :destroy-on-close="false"
    class="exec-detail-drawer"
    title="执行详情"
    @update:model-value="handleModelUpdate"
  >
    <div class="drawer-body">
      <el-alert
        v-if="error"
        type="error"
        :closable="false"
        show-icon
        :title="`执行详情加载失败：${error}`"
        class="drawer-error"
      >
        <el-button size="small" type="primary" plain :loading="loading" @click="reload">
          重试
        </el-button>
      </el-alert>

      <el-skeleton v-if="loading" :rows="8" animated class="drawer-skeleton" />

      <el-empty v-else-if="!error && !detail" description="未选择执行记录" :image-size="72" />

      <div v-else-if="detail" class="exec-detail">
        <section class="detail-section">
          <h3 class="section-title">完整命令</h3>
          <pre class="cmd-block">{{ detail.cmd }}</pre>
        </section>

        <el-descriptions :column="1" border class="exec-desc">
          <el-descriptions-item label="ID">
            <span class="mono">#{{ detail.id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="机器">
            <span class="mono">{{ detail.machine_id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="退出码">
            <el-tag
              :type="detail.exit_code === 0 ? 'success' : 'danger'"
              size="small"
              effect="light"
            >
              {{ detail.exit_code }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="耗时">
            {{ formatDuration(detail.duration_ms) }}
          </el-descriptions-item>
          <el-descriptions-item label="执行时间">
            {{ formatTime(detail.created_at) }}
          </el-descriptions-item>
        </el-descriptions>

        <section class="detail-section">
          <h3 class="section-title">标准输出 stdout</h3>
          <pre class="output-block" :class="{ 'is-empty': !detail.stdout }">{{
            detail.stdout || '（无输出）'
          }}</pre>
        </section>

        <section class="detail-section">
          <h3 class="section-title">标准错误 stderr</h3>
          <pre class="output-block" :class="{ 'is-empty': !detail.stderr }">{{
            detail.stderr || '（无输出）'
          }}</pre>
        </section>
      </div>
    </div>

    <template #footer>
      <div class="drawer-footer">
        <div class="footer-actions">
          <el-button
            type="primary"
            :loading="retrying"
            :disabled="!canAct || actionBusy"
            @click="handleRetry"
          >
            重跑
          </el-button>
          <el-button
            type="danger"
            plain
            :loading="deleting"
            :disabled="!canAct || actionBusy"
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
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { deleteExec, fetchExec, retryExec } from '@/api'
import { ApiError } from '@/api/request'
import type { ExecResult } from '@/types/api'
import { formatDuration, formatTime } from '@/utils/format'

const DELETE_CONFIRM_TEXT = '确认删除该条执行记录？此操作不可恢复。'

const props = defineProps<{
  modelValue: boolean
  execId: number | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'changed'): void
}>()

const detail = ref<ExecResult | null>(null)
const loading = ref(false)
const error = ref('')

interface PendingAction {
  kind: 'retry' | 'delete'
  token: number
}

const pendingActions = reactive(new Map<number, PendingAction>())
const confirmingDelete = ref(false)

let loadSeq = 0
let actionSeq = 0

const canAct = computed(
  () => props.execId !== null && detail.value !== null && !loading.value && !error.value,
)

const retrying = computed(
  () => props.execId !== null && pendingActions.get(props.execId)?.kind === 'retry',
)

const deleting = computed(
  () => props.execId !== null && pendingActions.get(props.execId)?.kind === 'delete',
)

const actionBusy = computed(() => confirmingDelete.value || retrying.value || deleting.value)

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

async function loadExec(id: number): Promise<void> {
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const res = await fetchExec(id)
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
  if (props.execId !== null) {
    void loadExec(props.execId)
  }
}

function resetForOpen(): void {
  detail.value = null
  error.value = ''
}

function resetAll(): void {
  loadSeq += 1
  loading.value = false
  resetForOpen()
}

watch(
  () => [props.modelValue, props.execId] as const,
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
        void loadExec(id)
      }
    }
  },
  { immediate: true },
)

async function handleRetry(): Promise<void> {
  const id = props.execId
  if (id === null || !detail.value || pendingActions.has(id)) return
  const token = ++actionSeq
  pendingActions.set(id, { kind: 'retry', token })
  try {
    const res = await retryExec(id)
    const current = pendingActions.get(id)
    if (
      current &&
      current.token === token &&
      props.modelValue &&
      props.execId === id
    ) {
      detail.value = res
      error.value = ''
      loadSeq += 1
      loading.value = false
    }
    ElMessage.success('重跑完成，已生成新的执行记录')
    emit('changed')
  } catch (err) {
    ElMessage.error(errorText(err, '重跑失败'))
  } finally {
    const current = pendingActions.get(id)
    if (current && current.token === token) pendingActions.delete(id)
  }
}

async function handleDelete(): Promise<void> {
  const id = props.execId
  if (id === null || !detail.value || pendingActions.has(id) || confirmingDelete.value) return
  confirmingDelete.value = true
  try {
    await ElMessageBox.confirm(DELETE_CONFIRM_TEXT, '删除执行记录', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  } finally {
    confirmingDelete.value = false
  }
  if (!props.modelValue || props.execId !== id || pendingActions.has(id)) return
  const token = ++actionSeq
  pendingActions.set(id, { kind: 'delete', token })
  try {
    await deleteExec(id)
    ElMessage.success('执行记录已删除')
    emit('changed')
    const current = pendingActions.get(id)
    if (
      current &&
      current.token === token &&
      props.modelValue &&
      props.execId === id
    ) {
      emit('update:modelValue', false)
    }
  } catch (err) {
    ElMessage.error(errorText(err, '删除执行记录失败'))
  } finally {
    const current = pendingActions.get(id)
    if (current && current.token === token) pendingActions.delete(id)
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

.exec-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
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

.cmd-block,
.output-block {
  margin: 0;
  padding: 10px 12px;
  overflow: auto;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.cmd-block {
  max-height: 180px;
}

.output-block {
  max-height: 240px;
}

.output-block.is-empty {
  color: var(--muted);
}

.exec-desc :deep(.el-descriptions__label) {
  width: 96px;
  font-weight: 500;
  color: var(--muted);
}

.exec-desc :deep(.el-descriptions__content) {
  color: var(--text);
  word-break: break-word;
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

:global(.exec-detail-drawer .el-drawer__header) {
  align-items: flex-start;
  padding: 14px 20px;
  margin-bottom: 0;
  border-bottom: 1px solid var(--border);
}

:global(.exec-detail-drawer .el-drawer__body) {
  padding: 16px 20px;
}

:global(.exec-detail-drawer .el-drawer__footer) {
  padding: 12px 20px;
  border-top: 1px solid var(--border);
}
</style>
