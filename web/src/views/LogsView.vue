<template>
  <div class="logs-view">
    <PageHeader title="采集日志" />

    <section class="filter-bar" aria-label="日志筛选">
      <el-input
        v-model="searchInput"
        class="search-input"
        placeholder="搜索日志消息或来源"
        clearable
        :prefix-icon="Search"
        aria-label="搜索日志消息或来源"
        @input="handleSearchInput"
      />
      <el-radio-group
        v-model="level"
        class="level-filter"
        aria-label="级别筛选"
        @change="handleFilterChange"
      >
        <el-radio-button value="all">全部</el-radio-button>
        <el-radio-button value="info">info</el-radio-button>
        <el-radio-button value="success">成功</el-radio-button>
        <el-radio-button value="warning">警告</el-radio-button>
        <el-radio-button value="error">错误</el-radio-button>
      </el-radio-group>
      <el-select
        v-model="source"
        class="source-select"
        placeholder="全部来源"
        aria-label="来源筛选"
        @change="handleFilterChange"
      >
        <el-option label="全部来源" value="" />
        <el-option v-for="item in sourceOptions" :key="item" :label="item" :value="item" />
      </el-select>
      <span class="auto-refresh">
        <span class="auto-refresh-label">自动刷新</span>
        <el-switch v-model="autoRefresh" aria-label="自动刷新" />
      </span>
      <span
        v-if="refreshError && !error"
        class="refresh-hint"
        role="status"
        :title="refreshError"
      >
        自动刷新失败，将自动重试
      </span>
      <el-button
        class="refresh-btn"
        type="primary"
        :icon="Refresh"
        :loading="loading"
        @click="handleRefresh"
      >
        刷新
      </el-button>
    </section>

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`日志列表加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="loading" @click="handleRefresh">
        重试
      </el-button>
    </el-alert>

    <section v-else class="table-panel">
      <el-table :data="rows" v-loading="loading" class="logs-table">
        <el-table-column label="时间" min-width="172">
          <template #default="{ row }">
            <span class="time-cell mono">{{ formatTime(row.time) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="级别" width="104">
          <template #default="{ row }">
            <el-tag :type="levelTagType(row.level)" size="small" effect="light">
              {{ row.level }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="来源" min-width="130">
          <template #default="{ row }">
            <el-tag size="small" effect="plain" type="info">{{ row.source }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="消息" min-width="360" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="message-cell">{{ row.message }}</span>
          </template>
        </el-table-column>

        <template #empty>
          <el-empty
            :description="hasActiveFilters ? '没有符合筛选条件的日志' : '暂无日志'"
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
          :page-sizes="[20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          background
          @current-change="handlePageChange"
          @size-change="handleSizeChange"
        />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Refresh, Search } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { fetchLogs } from '@/api'
import { ApiError } from '@/api/request'
import type { LogEntry, LogLevel, LogListParams } from '@/types/api'
import { formatTime } from '@/utils/format'

type LevelFilter = 'all' | LogLevel
type LevelTagType = 'info' | 'success' | 'warning' | 'danger'

const SEARCH_DEBOUNCE_MS = 300
const AUTO_REFRESH_MS = 5000
const DEFAULT_PAGE_SIZE = 50

const rows = ref<LogEntry[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(DEFAULT_PAGE_SIZE)
const loading = ref(false)
const error = ref('')
const refreshError = ref('')

const searchInput = ref('')
const q = ref('')
const level = ref<LevelFilter>('all')
const source = ref('')
const sourceOptions = ref<string[]>([])
const autoRefresh = ref(false)

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let autoTimer: ReturnType<typeof setInterval> | null = null
let autoRefreshing = false
let requestSeq = 0
let sourceSeq = 0

const hasActiveFilters = computed(
  () => q.value !== '' || level.value !== 'all' || source.value !== '',
)

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function levelTagType(value: LogLevel): LevelTagType {
  switch (value) {
    case 'success':
      return 'success'
    case 'warning':
      return 'warning'
    case 'error':
      return 'danger'
    case 'info':
    default:
      return 'info'
  }
}

async function load(options: { silent?: boolean } = {}): Promise<void> {
  const seq = ++requestSeq
  const silent = options.silent === true
  if (!silent) {
    loading.value = true
    error.value = ''
    refreshError.value = ''
  }
  try {
    const params: LogListParams = {
      q: q.value.trim() || undefined,
      level: level.value === 'all' ? undefined : level.value,
      source: source.value || undefined,
      page: page.value,
      page_size: pageSize.value,
    }
    const res = await fetchLogs(params)
    if (seq !== requestSeq) return
    rows.value = res.logs
    total.value = res.total
    error.value = ''
    refreshError.value = ''
    if (res.logs.length === 0 && page.value > 1) {
      const maxPage = Math.max(1, Math.ceil(res.total / pageSize.value))
      if (page.value !== maxPage) {
        page.value = maxPage
        await load({ silent })
      }
    }
  } catch (err) {
    if (seq !== requestSeq) return
    if (silent) {
      // 后台自动刷新失败时保留已展示的列表与分页，仅给出非阻塞提示
      refreshError.value = errorText(err, '加载失败，请稍后重试')
      return
    }
    rows.value = []
    total.value = 0
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (!silent && seq === requestSeq) loading.value = false
  }
}

async function loadSources(): Promise<void> {
  const seq = ++sourceSeq
  try {
    const res = await fetchLogs({ page: 1, page_size: 100 })
    if (seq !== sourceSeq) return
    if (res.logs.length === 0) return
    sourceOptions.value = Array.from(
      new Set(res.logs.map((entry) => entry.source).filter((item) => item !== '')),
    ).sort()
  } catch {
    // 来源选项刷新失败时保留已有选项，不影响当前日志列表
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
  level.value = 'all'
  source.value = ''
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

function handleRefresh(): void {
  if (debounceTimer) {
    commitPendingSearch()
    page.value = 1
  }
  void Promise.all([load(), loadSources()])
}

async function autoTick(): Promise<void> {
  if (loading.value || autoRefreshing) return
  autoRefreshing = true
  try {
    await Promise.all([load({ silent: true }), loadSources()])
  } finally {
    autoRefreshing = false
  }
}

function stopAutoRefresh(): void {
  if (autoTimer) {
    clearInterval(autoTimer)
    autoTimer = null
  }
}

watch(autoRefresh, (enabled) => {
  stopAutoRefresh()
  if (enabled) {
    autoTimer = setInterval(() => {
      void autoTick()
    }, AUTO_REFRESH_MS)
  }
})

onMounted(() => {
  void load()
  void loadSources()
})

onUnmounted(() => {
  if (debounceTimer) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  stopAutoRefresh()
  requestSeq += 1
  sourceSeq += 1
})
</script>

<style scoped>
.logs-view {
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

.level-filter {
  flex-shrink: 0;
}

.source-select {
  width: 150px;
}

.auto-refresh {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text);
  white-space: nowrap;
}

.auto-refresh-label {
  line-height: 1;
}

.refresh-hint {
  font-size: 12px;
  line-height: 1.4;
  color: #b45309;
  white-space: nowrap;
}

.refresh-btn {
  margin-left: auto;
  flex-shrink: 0;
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

.logs-table {
  width: 100%;
}

.logs-table :deep(th.el-table__cell) {
  font-weight: 500;
  color: var(--muted);
  background: var(--bg);
}

.time-cell {
  font-size: 13px;
  white-space: nowrap;
}

.message-cell {
  font-size: 13px;
}

.table-footer {
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
}
</style>
