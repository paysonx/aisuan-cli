<template>
  <div class="delivery-nodes-view">
    <PageHeader title="交付流程" subtitle="选择一台已接入的服务器，进入六步标准化交付流程" />

    <section class="filter-bar" aria-label="交付节点筛选">
      <el-input
        v-model="searchInput"
        class="search-input"
        placeholder="搜索机器 ID / 主机名 / IP / 系统"
        clearable
        :prefix-icon="Search"
        aria-label="搜索机器 ID / 主机名 / IP / 系统"
        @input="handleSearchInput"
      />
      <el-radio-group
        v-model="status"
        class="status-filter"
        aria-label="在线状态筛选"
        @change="handleFilterChange"
      >
        <el-radio-button value="all">全部</el-radio-button>
        <el-radio-button value="online">在线</el-radio-button>
        <el-radio-button value="offline">离线</el-radio-button>
      </el-radio-group>
      <el-button class="reset-btn" :icon="RefreshLeft" @click="resetFilters">重置</el-button>
    </section>

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`节点列表加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="loading" @click="load">
        重试
      </el-button>
    </el-alert>

    <section v-else class="table-panel">
      <el-table :data="rows" v-loading="loading" class="nodes-table" row-key="machine_id">
        <el-table-column label="机器 ID" min-width="160">
          <template #default="{ row }">
            <span class="mono machine-id">{{ row.machine_id }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="hostname" label="主机名" min-width="140" show-overflow-tooltip />
        <el-table-column label="IP" min-width="150">
          <template #default="{ row }">
            <span v-if="row.ips.length" class="mono">{{ row.ips[0] }}</span>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column prop="os" label="操作系统" min-width="130" show-overflow-tooltip />
        <el-table-column label="在线状态" width="96">
          <template #default="{ row }">
            <el-tag :type="row.online ? 'success' : 'info'" size="small" effect="light">
              {{ row.online ? '在线' : '离线' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="SSH 凭据" width="96">
          <template #default="{ row }">
            <el-tag :type="row.has_credentials ? 'success' : 'warning'" size="small" effect="light">
              {{ row.has_credentials ? '已登记' : '未登记' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="130" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" size="small" @click="openDelivery(row.machine_id)">
              进入交付流程
            </el-button>
          </template>
        </el-table-column>

        <template #empty>
          <el-empty
            :description="hasActiveFilters ? '没有符合筛选条件的节点' : '暂无已接入节点'"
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
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { RefreshLeft, Search } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { fetchNodes } from '@/api'
import { ApiError } from '@/api/request'
import type { NodeListParams, NodeView } from '@/types/api'

const SEARCH_DEBOUNCE_MS = 300
const DEFAULT_SORT = 'last_seen_desc'

const router = useRouter()

const rows = ref<NodeView[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(10)
const loading = ref(false)
const error = ref('')

const searchInput = ref('')
const q = ref('')
const status = ref<'all' | 'online' | 'offline'>('all')

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let requestSeq = 0

const hasActiveFilters = computed(() => q.value !== '' || status.value !== 'all')

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

async function load(): Promise<void> {
  const seq = ++requestSeq
  loading.value = true
  error.value = ''
  try {
    const params: NodeListParams = {
      q: q.value.trim() || undefined,
      status: status.value === 'all' ? undefined : status.value,
      sort: DEFAULT_SORT,
      page: page.value,
      page_size: pageSize.value,
    }
    const res = await fetchNodes(params)
    if (seq !== requestSeq) return
    rows.value = res.nodes
    total.value = res.total
    if (res.nodes.length === 0 && page.value > 1 && res.total > 0) {
      const maxPage = Math.max(1, Math.ceil(res.total / pageSize.value))
      page.value = maxPage
      void load()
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

function openDelivery(machineId: string): void {
  void router.push({ name: 'node-delivery', params: { id: machineId } })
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
.delivery-nodes-view {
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

.reset-btn {
  margin-left: auto;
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

.nodes-table {
  width: 100%;
}

.nodes-table :deep(th.el-table__cell) {
  font-weight: 500;
  color: var(--muted);
  background: var(--bg);
}

.machine-id {
  font-size: 13px;
  color: var(--ink);
}

.table-footer {
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--border);
}
</style>
