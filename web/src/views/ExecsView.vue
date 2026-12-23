<template>
  <div class="execs-view">
    <PageHeader title="任务管理" />

    <section class="filter-bar" aria-label="任务筛选">
      <el-input
        v-model="searchInput"
        class="search-input"
        placeholder="搜索命令或机器"
        clearable
        :prefix-icon="Search"
        aria-label="搜索命令或机器"
        @input="handleSearchInput"
      />
      <el-radio-group
        v-model="status"
        class="status-filter"
        aria-label="状态筛选"
        @change="handleFilterChange"
      >
        <el-radio-button value="all">全部</el-radio-button>
        <el-radio-button value="success">成功</el-radio-button>
        <el-radio-button value="failed">失败</el-radio-button>
      </el-radio-group>
      <el-select
        v-model="sort"
        class="sort-select"
        aria-label="排序方式"
        @change="handleFilterChange"
      >
        <el-option label="时间新→旧" value="created_desc" />
        <el-option label="时间旧→新" value="created_asc" />
        <el-option label="耗时降序" value="duration_desc" />
        <el-option label="耗时升序" value="duration_asc" />
      </el-select>
      <el-select
        v-model="machineId"
        class="machine-select"
        placeholder="全部机器"
        aria-label="机器筛选"
        :loading="machinesLoading"
        @change="handleFilterChange"
      >
        <el-option label="全部机器" value="" />
        <el-option v-for="id in machines" :key="id" :label="id" :value="id" />
      </el-select>
      <el-button class="reset-btn" :icon="RefreshLeft" @click="resetFilters">重置</el-button>
    </section>

    <div v-if="selection.length > 0" class="batch-bar" aria-live="polite">
      <span class="batch-count">已选 {{ selection.length }} 条</span>
      <el-button type="danger" size="small" :loading="batchDeleting" @click="handleBatchDelete">
        批量删除
      </el-button>
    </div>

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`执行列表加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="loading" @click="load">
        重试
      </el-button>
    </el-alert>

    <section v-else class="table-panel">
      <el-table
        ref="tableRef"
        :data="rows"
        v-loading="loading"
        class="execs-table"
        row-key="id"
        @selection-change="handleSelectionChange"
      >
        <el-table-column type="selection" width="48" />
        <el-table-column label="机器" min-width="150">
          <template #default="{ row }">
            <span class="mono machine-id">{{ row.machine_id }}</span>
          </template>
        </el-table-column>
        <el-table-column label="命令" min-width="240" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono cmd-cell">{{ row.cmd }}</span>
          </template>
        </el-table-column>
        <el-table-column label="结果" min-width="140">
          <template #default="{ row }">
            <el-tag v-if="row.exit_code === 0" type="success" size="small" effect="light">
              成功
            </el-tag>
            <el-tag v-else type="danger" size="small" effect="light">
              失败（退出码 {{ row.exit_code }}）
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="耗时" width="96">
          <template #default="{ row }">
            <span class="time-cell">{{ formatDuration(row.duration_ms) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="时间" min-width="168">
          <template #default="{ row }">
            <span class="time-cell">{{ formatTime(row.created_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="160" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button link type="primary" size="small" @click="openDetail(row)">查看</el-button>
              <el-button
                link
                type="primary"
                size="small"
                :loading="retryingId === row.id"
                :disabled="retryingId !== null && retryingId !== row.id"
                @click="handleRetry(row)"
              >
                重跑
              </el-button>
              <el-button
                link
                type="danger"
                size="small"
                :loading="deletingRowId === row.id"
                :disabled="deletingRowId !== null && deletingRowId !== row.id"
                @click="handleDelete(row)"
              >
                删除
              </el-button>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <el-empty
            :description="hasActiveFilters ? '没有符合筛选条件的执行记录' : '暂无执行记录'"
            :image-size="72"
          >
            <el-button v-if="hasActiveFilters" size="small" @click="resetFilters">
              清除筛选
            </el-button>
          </el-empty>
        </template>
      </el-table>

      <div class="table-footer">
        <el-pagination
          :current-page="page"
          :page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50]"
          layout="total, sizes, prev, pager, next"
          background
          @current-change="handlePageChange"
          @size-change="handleSizeChange"
        />
      </div>
    </section>

    <ExecDetailDrawer
      v-model="detailVisible"
      :exec-id="detailExecId"
      @changed="handleDetailChanged"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { RefreshLeft, Search } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import ExecDetailDrawer from '@/components/ExecDetailDrawer.vue'
import { deleteExec, fetchExecs, fetchNodes, retryExec } from '@/api'
import { ApiError } from '@/api/request'
import type { ExecListParams, ExecResult } from '@/types/api'
import { formatDuration, formatTime } from '@/utils/format'

const DEFAULT_SORT = 'created_desc'
const SEARCH_DEBOUNCE_MS = 300
const DELETE_CONFIRM_TEXT = '确认删除该条执行记录？此操作不可恢复。'

const route = useRoute()

const rows = ref<ExecResult[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const loading = ref(false)
const error = ref('')

const searchInput = ref('')
const q = ref('')
const status = ref<'all' | 'success' | 'failed'>('all')
const sort = ref(DEFAULT_SORT)
const machineId = ref('')

const machines = ref<string[]>([])
const machinesLoading = ref(false)

const tableRef = ref<{ clearSelection: () => void } | null>(null)
const selection = ref<ExecResult[]>([])
const retryingId = ref<number | null>(null)
const deletingRowId = ref<number | null>(null)
const batchDeleting = ref(false)

const detailVisible = ref(false)
const detailExecId = ref<number | null>(null)

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let requestSeq = 0

const hasActiveFilters = computed(
  () =>
    q.value !== '' ||
    status.value !== 'all' ||
    sort.value !== DEFAULT_SORT ||
    machineId.value !== '',
)

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function clearSelection(): void {
  tableRef.value?.clearSelection()
  selection.value = []
}

function handleSelectionChange(value: ExecResult[]): void {
  selection.value = value
}

async function load(): Promise<void> {
  const seq = ++requestSeq
  clearSelection()
  loading.value = true
  error.value = ''
  try {
    const params: ExecListParams = {
      q: q.value.trim() || undefined,
      status: status.value === 'all' ? undefined : status.value,
      machine_id: machineId.value || undefined,
      sort: sort.value,
      page: page.value,
      page_size: pageSize.value,
    }
    const res = await fetchExecs(params)
    if (seq !== requestSeq) return
    rows.value = res.results
    total.value = res.total
    if (res.results.length === 0 && page.value > 1) {
      const maxPage = Math.max(1, Math.ceil(res.total / pageSize.value))
      if (page.value !== maxPage) {
        page.value = maxPage
        void load()
      }
    }
  } catch (err) {
    if (seq !== requestSeq) return
    rows.value = []
    total.value = 0
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

async function loadMachines(): Promise<void> {
  machinesLoading.value = true
  try {
    const res = await fetchNodes({ page: 1, page_size: 100 })
    const ids = res.nodes.map((node) => node.machine_id).filter((id) => id !== '')
    machines.value = Array.from(new Set(ids))
  } catch {
    machines.value = []
  } finally {
    machinesLoading.value = false
  }
}

function commitPendingSearch(): void {
  if (!debounceTimer) return
  clearTimeout(debounceTimer)
  debounceTimer = null
  q.value = searchInput.value.trim()
}

function handleSearchInput(value: string): void {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => {
    debounceTimer = null
    const next = value.trim()
    if (q.value === next) return
    q.value = next
    page.value = 1
    void load()
  }, SEARCH_DEBOUNCE_MS)
}

function handleFilterChange(): void {
  commitPendingSearch()
  page.value = 1
  void load()
}

function resetFilters(): void {
  if (debounceTimer) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  searchInput.value = ''
  q.value = ''
  status.value = 'all'
  sort.value = DEFAULT_SORT
  machineId.value = ''
  page.value = 1
  void load()
}

function handlePageChange(next: number): void {
  if (next === page.value) return
  page.value = next
  void load()
}

function handleSizeChange(next: number): void {
  if (next === pageSize.value) return
  pageSize.value = next
  page.value = 1
  void load()
}

function parseDetailId(value: unknown): number | null {
  const raw = Array.isArray(value) ? value[0] : value
  if (typeof raw !== 'string') return null
  const trimmed = raw.trim()
  if (!/^[1-9]\d*$/.test(trimmed)) return null
  const id = Number(trimmed)
  return Number.isSafeInteger(id) ? id : null
}

function openDetailFromQuery(value: unknown): void {
  const id = parseDetailId(value)
  if (id !== null) {
    detailExecId.value = id
    detailVisible.value = true
  }
}

function openDetail(row: ExecResult): void {
  detailExecId.value = row.id
  detailVisible.value = true
}

function handleDetailChanged(): void {
  void load()
}

async function handleRetry(row: ExecResult): Promise<void> {
  if (retryingId.value !== null) return
  retryingId.value = row.id
  try {
    await retryExec(row.id)
    ElMessage.success('重跑完成，已生成新的执行记录')
    await load()
  } catch (err) {
    ElMessage.error(errorText(err, '重跑失败'))
  } finally {
    retryingId.value = null
  }
}

async function handleDelete(row: ExecResult): Promise<void> {
  if (deletingRowId.value !== null) return
  try {
    await ElMessageBox.confirm(DELETE_CONFIRM_TEXT, '删除执行记录', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  deletingRowId.value = row.id
  try {
    await deleteExec(row.id)
    ElMessage.success('执行记录已删除')
    if (rows.value.length === 1 && page.value > 1) {
      page.value -= 1
    }
    await load()
  } catch (err) {
    ElMessage.error(errorText(err, '删除执行记录失败'))
  } finally {
    deletingRowId.value = null
  }
}

async function handleBatchDelete(): Promise<void> {
  if (batchDeleting.value || selection.value.length === 0) return
  const targets = selection.value.map((row) => row.id)
  const count = targets.length
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${count} 条执行记录？此操作不可恢复。`,
      '批量删除执行记录',
      {
        type: 'warning',
        confirmButtonText: '删除',
        cancelButtonText: '取消',
      },
    )
  } catch {
    return
  }
  batchDeleting.value = true
  try {
    const results = await Promise.allSettled(targets.map((id) => deleteExec(id)))
    let ok = 0
    let fail = 0
    for (const result of results) {
      if (result.status === 'fulfilled') {
        ok += 1
      } else {
        fail += 1
      }
    }
    clearSelection()
    await load()
    ElMessage.success(`已删除 ${ok} 条执行记录`)
    if (fail > 0) {
      ElMessage.error(`${fail} 条删除失败`)
    }
  } finally {
    batchDeleting.value = false
  }
}

watch(
  () => route.query.detail,
  (value) => {
    openDetailFromQuery(value)
  },
)

onMounted(() => {
  openDetailFromQuery(route.query.detail)
  void load()
  void loadMachines()
})

onUnmounted(() => {
  if (debounceTimer) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  requestSeq += 1
})
</script>

<style scoped>
.execs-view {
  min-width: 0;
}

.filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 12px 16px;
  margin-bottom: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.search-input {
  width: 300px;
  max-width: 100%;
}

.status-filter {
  flex-shrink: 0;
}

.sort-select {
  width: 150px;
}

.machine-select {
  width: 170px;
}

.reset-btn {
  margin-left: auto;
}

.batch-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 16px;
  margin-bottom: 16px;
  background: var(--brand-soft);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.batch-count {
  font-size: 13px;
  font-weight: 500;
  color: var(--ink);
}

.load-error {
  margin-bottom: 16px;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.table-panel {
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.execs-table {
  width: 100%;
}

.execs-table :deep(th.el-table__cell) {
  font-weight: 500;
  color: var(--muted);
  background: var(--bg);
}

.machine-id {
  font-size: 13px;
  color: var(--ink);
}

.cmd-cell {
  font-size: 13px;
}

.time-cell {
  font-size: 13px;
  white-space: nowrap;
}

.row-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.table-footer {
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
}
</style>
