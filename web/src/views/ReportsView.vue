<template>
  <div class="reports-view">
    <PageHeader title="报告中心" />

    <section class="filter-bar" aria-label="报告筛选">
      <el-input
        v-model="searchInput"
        class="search-input"
        placeholder="搜索文件名或机器"
        clearable
        :prefix-icon="Search"
        aria-label="搜索文件名或机器"
        @input="handleSearchInput"
      />
      <el-button class="reset-btn" :icon="RefreshLeft" @click="resetFilters">重置</el-button>
    </section>

    <div v-if="appStore.canRunFlow && selection.length > 0" class="batch-bar" aria-live="polite">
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
      :title="`报告列表加载失败：${error}`"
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
        class="reports-table"
        row-key="id"
        @selection-change="handleSelectionChange"
      >
        <el-table-column v-if="appStore.canRunFlow" type="selection" width="48" />
        <el-table-column label="机器" min-width="150">
          <template #default="{ row }">
            <span class="mono machine-id">{{ row.machine_id }}</span>
          </template>
        </el-table-column>
        <el-table-column label="文件名" min-width="260" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono filename-cell">{{ row.filename }}</span>
          </template>
        </el-table-column>
        <el-table-column label="大小" width="100">
          <template #default="{ row }">
            <span class="size-cell">{{ formatBytes(row.size) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="上传时间" min-width="168">
          <template #default="{ row }">
            <span class="time-cell">{{ formatTime(row.uploaded_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button link type="primary" size="small" @click="openDetail(row)">详情</el-button>
              <el-button
                link
                type="primary"
                size="small"
                :loading="downloadingId === row.id"
                :disabled="downloadingId !== null && downloadingId !== row.id"
                @click="handleDownload(row)"
              >
                下载
              </el-button>
              <el-button
                v-if="appStore.canRunFlow"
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
            :description="hasActiveFilters ? '没有符合筛选条件的报告' : '暂无报告'"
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

    <ReportDetailDrawer
      v-model="detailVisible"
      :report-id="detailReportId"
      @changed="handleDetailChanged"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { RefreshLeft, Search } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import ReportDetailDrawer from '@/components/ReportDetailDrawer.vue'
import { deleteReport, downloadReport, fetchReports } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { Report, ReportListParams } from '@/types/api'
import { formatBytes, formatTime } from '@/utils/format'

const SEARCH_DEBOUNCE_MS = 300
const DELETE_CONFIRM_TEXT = '确认删除该报告及其归档文件？此操作不可恢复。'

const appStore = useAppStore()

const rows = ref<Report[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const loading = ref(false)
const error = ref('')

const searchInput = ref('')
const q = ref('')

const tableRef = ref<{ clearSelection: () => void } | null>(null)
const selection = ref<Report[]>([])
const deletingRowId = ref<number | null>(null)
const batchDeleting = ref(false)
const downloadingId = ref<number | null>(null)

const detailVisible = ref(false)
const detailReportId = ref<number | null>(null)

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let requestSeq = 0

const hasActiveFilters = computed(() => q.value !== '')

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function clearSelection(): void {
  tableRef.value?.clearSelection()
  selection.value = []
}

function handleSelectionChange(value: Report[]): void {
  selection.value = value
}

async function load(): Promise<void> {
  const seq = ++requestSeq
  clearSelection()
  loading.value = true
  error.value = ''
  try {
    const params: ReportListParams = {
      q: q.value.trim() || undefined,
      page: page.value,
      page_size: pageSize.value,
    }
    const res = await fetchReports(params)
    if (seq !== requestSeq) return
    rows.value = res.reports
    total.value = res.total
    if (res.reports.length === 0 && page.value > 1) {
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

function resetFilters(): void {
  if (debounceTimer) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  searchInput.value = ''
  q.value = ''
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

function openDetail(row: Report): void {
  detailReportId.value = row.id
  detailVisible.value = true
}

async function handleDownload(row: Report): Promise<void> {
  if (downloadingId.value !== null) return
  downloadingId.value = row.id
  try {
    await downloadReport(row.id, row.filename)
    ElMessage.success('报告下载已开始')
  } catch (err) {
    ElMessage.error(errorText(err, '报告下载失败'))
  } finally {
    downloadingId.value = null
  }
}

function handleDetailChanged(): void {
  void load()
}

async function handleDelete(row: Report): Promise<void> {
  if (!appStore.canRunFlow) return
  if (deletingRowId.value !== null) return
  try {
    await ElMessageBox.confirm(DELETE_CONFIRM_TEXT, '删除报告', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  deletingRowId.value = row.id
  try {
    await deleteReport(row.id)
    ElMessage.success('报告已删除')
    if (rows.value.length === 1 && page.value > 1) {
      page.value -= 1
    }
    await load()
  } catch (err) {
    ElMessage.error(errorText(err, '删除报告失败'))
  } finally {
    deletingRowId.value = null
  }
}

async function handleBatchDelete(): Promise<void> {
  if (!appStore.canRunFlow) return
  if (batchDeleting.value || selection.value.length === 0) return
  const targets = selection.value.map((row) => row.id)
  const count = targets.length
  try {
    await ElMessageBox.confirm(
      `确认删除选中的 ${count} 条报告？此操作不可恢复。`,
      '批量删除报告',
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
    let ok = 0
    let fail = 0
    for (const id of targets) {
      try {
        await deleteReport(id)
        ok += 1
      } catch {
        fail += 1
      }
    }
    clearSelection()
    await load()
    if (ok > 0) {
      ElMessage.success(`已删除 ${ok} 条报告`)
    }
    if (fail > 0) {
      ElMessage.error(`${fail} 条删除失败`)
    }
  } finally {
    batchDeleting.value = false
  }
}

onMounted(() => {
  void load()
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
.reports-view {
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

.reports-table {
  width: 100%;
}

.reports-table :deep(th.el-table__cell) {
  font-weight: 500;
  color: var(--muted);
  background: var(--bg);
}

.machine-id {
  font-size: 13px;
  color: var(--ink);
}

.filename-cell {
  font-size: 13px;
}

.size-cell {
  font-size: 13px;
  white-space: nowrap;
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
