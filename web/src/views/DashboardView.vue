<template>
  <div class="dashboard-view">
    <PageHeader title="首页">
      <template #extra>
        <el-button type="primary" :icon="Refresh" :loading="loading" @click="load">刷新</el-button>
      </template>
    </PageHeader>

    <el-skeleton v-if="loading" :rows="6" animated />

    <el-result v-else-if="error" icon="error" title="首页数据加载失败" :sub-title="error">
      <template #extra>
        <el-button type="primary" @click="load">重试</el-button>
      </template>
    </el-result>

    <el-row v-else-if="data" :gutter="16" class="dashboard-row">
      <el-col :xs="24" :lg="16">
        <ChartCard :title="`机器清单（${deliveries.length} 台）`">
          <el-empty v-if="!sortedDeliveries.length" description="暂无被测机器" :image-size="72" />
          <el-table v-else :data="sortedDeliveries">
            <el-table-column label="机器名" min-width="150">
              <template #default="{ row }">
                <span class="machine-name" :title="row.hostname || row.machine_id">
                  {{ row.hostname || row.machine_id }}
                </span>
              </template>
            </el-table-column>
            <el-table-column label="局域网 IP" min-width="130">
              <template #default="{ row }">
                <span class="mono">{{ row.ips?.length ? row.ips.join('、') : '—' }}</span>
              </template>
            </el-table-column>
            <el-table-column label="在线" width="82">
              <template #default="{ row }">
                <el-tag :type="row.online ? 'success' : 'info'" effect="light" size="small">
                  {{ row.online ? '在线' : '离线' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="当前状态" min-width="170">
              <template #default="{ row }">
                <span class="status-cell">
                  <el-tag :type="stageTagType(row.stage)" effect="light" size="small">
                    {{ row.stage }}
                  </el-tag>
                  <el-tag
                    v-if="row.needs_attention"
                    :type="row.stage === '失败待重跑' ? 'danger' : 'warning'"
                    effect="dark"
                    size="small"
                  >
                    该我处理
                  </el-tag>
                </span>
              </template>
            </el-table-column>
            <el-table-column label="操作" width="72" fixed="right">
              <template #default="{ row }">
                <el-button link type="primary" @click="openDelivery(row)">详情</el-button>
              </template>
            </el-table-column>
          </el-table>
        </ChartCard>
      </el-col>

      <el-col :xs="24" :lg="8">
        <div class="side-cards">
          <ChartCard title="系统状态">
            <dl class="kv-list">
              <div class="kv-row">
                <dt>健康状态</dt>
                <dd class="health-state" :class="`is-${healthStatus}`">
                  <span class="health-state-dot"></span>{{ healthText }}
                </dd>
              </div>
              <div class="kv-row">
                <dt>服务版本</dt>
                <dd class="mono">{{ config?.version || '—' }}</dd>
              </div>
              <div class="kv-row">
                <dt>运行时长</dt>
                <dd>{{ config ? formatUptime(config.uptime_s) : '—' }}</dd>
              </div>
            </dl>
          </ChartCard>

          <ChartCard title="最近报告">
            <template #extra>
              <button type="button" class="text-link" @click="router.push('/reports')">
                查看全部
              </button>
            </template>
            <ul v-if="recentReports.length" class="report-list">
              <li v-for="report in recentReports" :key="report.id" class="report-item">
                <div class="report-main">
                  <span class="report-name" :title="report.filename">{{ report.filename }}</span>
                  <span class="report-meta">
                    <span class="mono">{{ report.machine_id }}</span>
                    <span>{{ formatTime(report.uploaded_at) }}</span>
                  </span>
                </div>
                <button
                  type="button"
                  class="text-link report-download"
                  :disabled="downloadingReportId === report.id"
                  @click="handleReportDownload(report)"
                >
                  {{ downloadingReportId === report.id ? '下载中…' : '下载' }}
                </button>
              </li>
            </ul>
            <el-empty v-else description="暂无报告" :image-size="64" />
          </ChartCard>
        </div>
      </el-col>
    </el-row>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import ChartCard from '@/components/ChartCard.vue'
import { fetchDashboard, downloadReport } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { DashboardData, DashboardDelivery, Report } from '@/types/api'
import { formatTime, formatUptime } from '@/utils/format'

const router = useRouter()
const appStore = useAppStore()

const data = ref<DashboardData | null>(null)
const loading = ref(false)
const error = ref('')
const downloadingReportId = ref<number | null>(null)

const config = computed(() => appStore.config)
const healthStatus = computed(() => appStore.healthStatus)
const healthText = computed(() => {
  if (healthStatus.value === 'ok') return '服务运行正常'
  if (healthStatus.value === 'down') return '服务不可用'
  return '检测中'
})
const deliveries = computed(() => data.value?.deliveries ?? [])
const sortedDeliveries = computed(() => {
  return [...deliveries.value].sort((a, b) => {
    const nameA = (a.hostname || a.machine_id).toLowerCase()
    const nameB = (b.hostname || b.machine_id).toLowerCase()
    if (nameA !== nameB) return nameA < nameB ? -1 : 1
    const ipA = a.ips?.[0] ?? ''
    const ipB = b.ips?.[0] ?? ''
    if (ipA !== ipB) return ipA < ipB ? -1 : 1
    return a.machine_id < b.machine_id ? -1 : a.machine_id > b.machine_id ? 1 : 0
  })
})
const recentReports = computed(() => (data.value ? data.value.recent_reports.slice(0, 5) : []))

function stageTagType(stage: string): 'success' | 'danger' | 'warning' | 'info' | 'primary' {
  switch (stage) {
    case '已完成':
      return 'success'
    case '失败待重跑':
      return 'danger'
    case '待复核':
      return 'warning'
    case '未开始':
      return 'info'
    default:
      return 'primary'
  }
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [dashboard] = await Promise.all([
      fetchDashboard(),
      appStore.loadConfig(),
      appStore.checkHealth(),
    ])
    data.value = dashboard
  } catch (err) {
    error.value =
      err instanceof ApiError
        ? err.message
        : err instanceof Error && err.message
          ? err.message
          : '加载失败，请稍后重试'
  } finally {
    loading.value = false
  }
}

function openDelivery(delivery: DashboardDelivery): void {
  void router.push({ name: 'node-delivery', params: { id: delivery.machine_id } })
}

async function handleReportDownload(report: Report): Promise<void> {
  if (downloadingReportId.value !== null) return
  downloadingReportId.value = report.id
  try {
    await downloadReport(report.id, report.filename)
    ElMessage.success('报告下载已开始')
  } catch (err) {
    ElMessage.error(err instanceof ApiError ? err.message : '报告下载失败')
  } finally {
    downloadingReportId.value = null
  }
}

onMounted(() => {
  void load()
})
</script>

<style scoped>
.dashboard-view {
  min-width: 0;
}

.dashboard-row {
  margin-bottom: 16px;
}

.side-cards {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.side-cards :deep(.chart-card) {
  height: auto;
}

.machine-name {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  font-weight: 500;
  color: var(--text);
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: bottom;
}

.status-cell {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.text-link {
  padding: 0;
  font-size: 12px;
  color: var(--brand-dark);
  cursor: pointer;
  background: transparent;
  border: none;
  text-decoration: none;
}

.text-link:hover {
  color: var(--brand);
  text-decoration: underline;
}

.kv-list {
  display: flex;
  flex-direction: column;
  margin: 0;
}

.kv-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 0;
  font-size: 13px;
  border-bottom: 1px dashed var(--border);
}

.kv-row:first-child {
  padding-top: 2px;
}

.kv-row:last-child {
  border-bottom: none;
}

.kv-row dt {
  flex-shrink: 0;
  color: var(--muted);
}

.kv-row dd {
  min-width: 0;
  margin: 0;
  overflow: hidden;
  color: var(--ink);
  text-align: right;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.health-state {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 500;
}

.health-state-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--muted);
}

.health-state.is-ok {
  color: var(--brand-dark);
}

.health-state.is-ok .health-state-dot {
  background: var(--ok);
}

.health-state.is-down {
  color: var(--danger);
}

.health-state.is-down .health-state-dot {
  background: var(--danger);
}

.health-state.is-unknown {
  color: var(--muted);
}

.report-list {
  display: flex;
  flex-direction: column;
}

.report-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 0;
  border-bottom: 1px dashed var(--border);
}

.report-item:last-child {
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
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  font-size: 12px;
  color: var(--muted);
}

.report-download {
  flex-shrink: 0;
}

.report-download:disabled {
  cursor: default;
  opacity: 0.6;
}
</style>
