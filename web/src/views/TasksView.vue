<template>
  <div class="tasks-view">
    <PageHeader title="任务与日志" subtitle="查看交付流程任务状态与执行日志，并可取消进行中的任务">
      <template #extra>
        <el-button :icon="Refresh" :loading="refreshing" @click="refresh(false)">刷新</el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="!appStore.canRunFlow"
      type="info"
      :closable="false"
      show-icon
      title="当前角色仅可查看任务与日志；取消任务需由管理员或操作员操作。"
      class="role-hint"
    />

    <section class="filter-panel">
      <el-input
        v-model="machineFilter"
        class="filter-item filter-machine"
        placeholder="按机器 ID 筛选（支持模糊匹配）"
        clearable
        :prefix-icon="Search"
      />
      <el-select
        v-model="statusFilter"
        class="filter-item filter-status"
        placeholder="全部状态"
      >
        <el-option label="全部状态" value="" />
        <el-option
          v-for="option in STATUS_OPTIONS"
          :key="option.value"
          :label="option.label"
          :value="option.value"
        />
      </el-select>
      <span v-if="hasActiveTasks" class="polling-note">
        <span class="poll-dot"></span>有进行中的任务，自动刷新中
      </span>
    </section>

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`任务列表加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="refreshing" @click="refresh(false)">
        重试
      </el-button>
    </el-alert>

    <section class="table-panel">
      <el-table
        v-loading="loading && !loaded"
        :data="filteredTasks"
        row-key="id"
        border
        stripe
        class="task-table"
        @row-click="handleRowClick"
      >
        <template #empty>
          <el-empty
            :description="tasks.length ? '没有符合筛选条件的任务' : '暂无任务记录'"
            :image-size="68"
          />
        </template>

        <el-table-column label="任务 ID" width="96">
          <template #default="{ row }">
            <span class="mono task-id">#{{ row.id }}</span>
          </template>
        </el-table-column>

        <el-table-column label="机器" min-width="170">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              class="machine-link mono"
              @click.stop="goDelivery(row.machine_id)"
            >
              {{ row.machine_id || '—' }}
            </el-button>
          </template>
        </el-table-column>

        <el-table-column label="类型" min-width="110">
          <template #default="{ row }">{{ taskKindLabel(row.kind) }}</template>
        </el-table-column>

        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="taskStatusTagType(row.status)" size="small" effect="light">
              {{ taskStatusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="创建时间" min-width="165">
          <template #default="{ row }">
            <span class="time-text">{{ formatTime(row.created_at) }}</span>
          </template>
        </el-table-column>

        <el-table-column label="更新时间" min-width="165">
          <template #default="{ row }">
            <span class="time-text">{{ formatTime(row.updated_at) }}</span>
          </template>
        </el-table-column>

        <el-table-column label="操作" width="180" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button link type="primary" :icon="View" @click.stop="openLog(row)">
                日志
              </el-button>
              <el-button
                v-if="appStore.canRunFlow && isTaskActive(row.status)"
                link
                type="danger"
                :icon="CircleClose"
                :loading="cancellingId === row.id"
                :disabled="cancellingId !== null && cancellingId !== row.id"
                @click.stop="handleCancel(row)"
              >
                取消
              </el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <footer class="table-foot">
        <span>
          共 {{ filteredTasks.length }} 条
          <template v-if="filteredTasks.length !== tasks.length">
            （全部 {{ tasks.length }} 条）
          </template>
          任务，最多显示最近 {{ TASK_LIMIT }} 条
        </span>
        <span v-if="lastUpdatedAt">最近刷新：{{ lastUpdatedAt }}</span>
      </footer>
    </section>

    <el-drawer
      v-model="drawerVisible"
      :title="activeTask ? `任务 #${activeTask.id} 日志` : '任务日志'"
      size="640px"
      :destroy-on-close="false"
      @closed="handleDrawerClosed"
    >
      <template v-if="activeTask">
        <el-descriptions :column="2" border size="small" class="task-desc">
          <el-descriptions-item label="任务 ID">
            <span class="mono">#{{ activeTask.id }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="状态">
            <el-tag :type="taskStatusTagType(activeTask.status)" size="small" effect="light">
              {{ taskStatusLabel(activeTask.status) }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="机器">
            <el-button
              link
              type="primary"
              class="machine-link mono"
              @click="goDelivery(activeTask.machine_id)"
            >
              {{ activeTask.machine_id || '—' }}
            </el-button>
          </el-descriptions-item>
          <el-descriptions-item label="类型">
            {{ taskKindLabel(activeTask.kind) }}
          </el-descriptions-item>
          <el-descriptions-item label="远程任务 ID">
            <span class="mono">{{ activeTask.remote_id || '—' }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="更新时间">
            {{ formatTime(activeTask.updated_at) }}
          </el-descriptions-item>
          <el-descriptions-item label="创建时间" :span="2">
            {{ formatTime(activeTask.created_at) }}
          </el-descriptions-item>
        </el-descriptions>

        <div class="log-head">
          <span class="log-title">执行日志</span>
          <span v-if="isTaskActive(activeTask.status)" class="polling-note">
            <span class="poll-dot"></span>任务进行中，日志自动刷新
          </span>
        </div>
        <pre v-if="detailLoading && !detailLog" class="log-block">日志加载中…</pre>
        <pre v-else class="log-block">{{ detailLog || '暂无日志输出' }}</pre>
      </template>
      <template #footer>
        <div class="drawer-footer">
          <el-button @click="drawerVisible = false">关闭</el-button>
          <el-button
            v-if="activeTask && appStore.canRunFlow && isTaskActive(activeTask.status)"
            type="danger"
            :icon="CircleClose"
            :loading="cancellingId === activeTask.id"
            :disabled="cancellingId !== null && cancellingId !== activeTask.id"
            @click="handleCancel(activeTask)"
          >
            取消任务
          </el-button>
        </div>
      </template>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { CircleClose, Refresh, Search, View } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { cancelTask, fetchTask, fetchTasks } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { Task, TaskStatus } from '@/types/api'
import {
  TASK_STATUS_LABELS,
  isTaskActive,
  taskKindLabel,
  taskStatusLabel,
  taskStatusTagType,
} from '@/utils/delivery'
import { formatTime } from '@/utils/format'

const TASK_LIMIT = 100
const POLL_INTERVAL_MS = 3000

const STATUS_OPTIONS = (Object.keys(TASK_STATUS_LABELS) as TaskStatus[]).map((value) => ({
  value,
  label: TASK_STATUS_LABELS[value],
}))

const router = useRouter()
const appStore = useAppStore()

const tasks = ref<Task[]>([])
const loading = ref(false)
const loaded = ref(false)
const refreshing = ref(false)
const error = ref('')
const lastUpdatedAt = ref('')

const machineFilter = ref('')
const statusFilter = ref<TaskStatus | ''>('')

const drawerVisible = ref(false)
const activeTaskId = ref<number | null>(null)
const activeTask = ref<Task | null>(null)
const detailLog = ref('')
const detailLoading = ref(false)
const cancellingId = ref<number | null>(null)

let refreshSeq = 0
let detailSeq = 0
let pollTimer: ReturnType<typeof setInterval> | null = null
let refreshInFlight = false

const filteredTasks = computed(() => {
  const keyword = machineFilter.value.trim().toLowerCase()
  return tasks.value.filter((task) => {
    if (statusFilter.value && task.status !== statusFilter.value) return false
    if (keyword && !task.machine_id.toLowerCase().includes(keyword)) return false
    return true
  })
})

const hasActiveTasks = computed(() => tasks.value.some((task) => isTaskActive(task.status)))

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function nowLabel(): string {
  const date = new Date()
  const pad = (value: number): string => String(value).padStart(2, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`
}

async function loadDetail(id: number, silent = false): Promise<void> {
  const seq = ++detailSeq
  if (!silent) detailLoading.value = true
  try {
    const res = await fetchTask(id)
    if (seq !== detailSeq) return
    activeTask.value = res.task
    detailLog.value = res.task.log ?? ''
  } catch (err) {
    if (seq !== detailSeq) return
    if (!silent) {
      detailLog.value = ''
      ElMessage.error(errorText(err, '任务日志加载失败'))
    }
  } finally {
    if (seq === detailSeq) detailLoading.value = false
  }
}

async function refresh(silent = false): Promise<void> {
  if (refreshInFlight) return
  refreshInFlight = true
  const seq = ++refreshSeq
  if (!silent) {
    loading.value = !loaded.value
    refreshing.value = true
  }
  try {
    const res = await fetchTasks({ limit: TASK_LIMIT })
    if (seq !== refreshSeq) return
    tasks.value = res.tasks
    loaded.value = true
    error.value = ''
    lastUpdatedAt.value = nowLabel()
    if (activeTaskId.value !== null) {
      const found = res.tasks.find((task) => task.id === activeTaskId.value)
      if (found) {
        activeTask.value = found
        if (!isTaskActive(found.status) && !drawerVisible.value) {
          // 抽屉已关闭时无需刷新详情
        }
      }
      if (drawerVisible.value) {
        await loadDetail(activeTaskId.value, true)
      }
    }
  } catch (err) {
    if (seq !== refreshSeq) return
    if (!silent) error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === refreshSeq) {
      refreshInFlight = false
      loading.value = false
      refreshing.value = false
    }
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
    void refresh(true)
  }, POLL_INTERVAL_MS)
}

function handleRowClick(row: Task): void {
  openLog(row)
}

function openLog(task: Task): void {
  activeTaskId.value = task.id
  activeTask.value = task
  detailLog.value = task.log ?? ''
  detailLoading.value = true
  drawerVisible.value = true
  void loadDetail(task.id)
}

function handleDrawerClosed(): void {
  activeTaskId.value = null
  activeTask.value = null
  detailLog.value = ''
  detailLoading.value = false
  detailSeq += 1
}

function goDelivery(machineId: string): void {
  if (!machineId) return
  drawerVisible.value = false
  void router.push({ name: 'node-delivery', params: { id: machineId } })
}

async function handleCancel(task: Task): Promise<void> {
  if (!appStore.canRunFlow || cancellingId.value !== null) return
  try {
    await ElMessageBox.confirm(
      `确定取消任务 #${task.id}（${taskKindLabel(task.kind)}）吗？取消后任务将停止执行。`,
      '取消任务',
      {
        type: 'warning',
        confirmButtonText: '取消任务',
        cancelButtonText: '暂不取消',
      },
    )
  } catch {
    return
  }
  cancellingId.value = task.id
  try {
    await cancelTask(task.id)
    ElMessage.success(`任务 #${task.id} 已取消`)
    await refresh(false)
  } catch (err) {
    ElMessage.error(errorText(err, '取消任务失败'))
  } finally {
    cancellingId.value = null
  }
}

watch(hasActiveTasks, (active) => {
  if (active) {
    startPolling()
  } else {
    stopPolling()
  }
})

onMounted(() => {
  void refresh(false)
})

onUnmounted(() => {
  stopPolling()
  refreshSeq += 1
  detailSeq += 1
})
</script>

<style scoped>
.tasks-view {
  min-width: 0;
}

.role-hint,
.load-error {
  margin-bottom: 16px;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.filter-panel {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 14px 16px;
  margin-bottom: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.filter-machine {
  width: 300px;
  max-width: 100%;
}

.filter-status {
  width: 160px;
  max-width: 100%;
}

.polling-note {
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

.table-panel {
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.task-table {
  width: 100%;
}

.task-table :deep(.el-table__row) {
  cursor: pointer;
}

.task-id {
  font-size: 12px;
  color: var(--ink);
}

.machine-link {
  max-width: 100%;
  font-size: 13px;
}

.machine-link :deep(span) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.time-text {
  font-size: 12px;
  color: var(--muted);
}

.row-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.table-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 12px;
  padding: 10px 16px;
  font-size: 12px;
  color: var(--muted);
  border-top: 1px solid var(--border);
}

.task-desc {
  margin-bottom: 16px;
}

.log-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.log-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.log-block {
  min-height: 220px;
  max-height: 420px;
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
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.drawer-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
