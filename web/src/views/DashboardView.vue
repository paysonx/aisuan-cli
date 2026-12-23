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

    <template v-else-if="data">
      <el-row :gutter="16" class="dashboard-row">
        <el-col :xs="24" :sm="12" :lg="6">
          <StatCard
            title="被测机器总数"
            :value="data.nodes.total"
            suffix="台"
            :sub="`在线 ${data.nodes.online} / 离线 ${data.nodes.offline}`"
            tone="brand"
          />
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <StatCard
            title="在线节点率"
            :value="`${data.nodes.online_rate}%`"
            :sub="`在线 ${data.nodes.online} 台`"
            tone="ok"
          />
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <StatCard
            title="执行任务总数"
            :value="data.execs.total"
            suffix="条"
            :sub="`成功率 ${data.execs.success_rate}%`"
            tone="warning"
          />
        </el-col>
        <el-col :xs="24" :sm="12" :lg="6">
          <StatCard
            title="报告归档"
            :value="data.reports.total"
            suffix="份"
            :sub="`合计 ${formatBytes(data.reports.total_size)}`"
            tone="brand"
          />
        </el-col>
      </el-row>

      <el-row :gutter="16" class="dashboard-row">
        <el-col :xs="24" :lg="16">
          <ChartCard title="交付任务趋势">
            <TrendChart :trend="data.trend" />
          </ChartCard>
        </el-col>
        <el-col :xs="24" :lg="8">
          <ChartCard title="操作系统分布">
            <OsDonut :items="data.os_distribution" :total="data.nodes.total" />
          </ChartCard>
        </el-col>
      </el-row>

      <el-row :gutter="16" class="dashboard-row">
        <el-col :xs="24" :lg="16">
          <ChartCard title="最新任务动态">
            <template #extra>
              <button type="button" class="text-link" @click="router.push('/exec')">查看全部</button>
            </template>
            <ul v-if="recentExecs.length" class="recent-exec-list">
              <li v-for="exec in recentExecs" :key="exec.id">
                <button
                  type="button"
                  class="recent-exec-item"
                  :title="exec.cmd"
                  @click="openExec(exec.id)"
                >
                  <span
                    class="exec-status-dot"
                    :class="exec.exit_code === 0 ? 'is-ok' : 'is-fail'"
                    :aria-label="exec.exit_code === 0 ? '成功' : '失败'"
                  ></span>
                  <span class="exec-cmd mono">{{ truncate(exec.cmd, 48) }}</span>
                  <span class="exec-machine mono">{{ exec.machine_id }}</span>
                  <span class="exec-time">{{ formatRelativeTime(exec.created_at) }}</span>
                </button>
              </li>
            </ul>
            <el-empty v-else description="暂无任务动态" :image-size="72" />
          </ChartCard>
        </el-col>
        <el-col :xs="24" :lg="8">
          <ChartCard title="系统状态">
            <dl class="kv-list">
              <div class="kv-row">
                <dt>健康状态</dt>
                <dd class="health-state" :class="`is-${healthStatus}`">
                  <span class="health-state-dot"></span>{{ healthText }}
                </dd>
              </div>
              <div class="kv-row">
                <dt>在线判定窗口</dt>
                <dd>{{ config ? `${config.online_window_s} 秒` : '—' }}</dd>
              </div>
              <div class="kv-row">
                <dt>执行超时</dt>
                <dd>{{ config ? `${config.exec_timeout_s} 秒` : '—' }}</dd>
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

            <div class="recent-reports">
              <div class="recent-reports-title">最近报告</div>
              <ul v-if="recentReports.length" class="report-list">
                <li v-for="report in recentReports" :key="report.id" class="report-item">
                  <div class="report-main">
                    <span class="report-name" :title="report.filename">{{ report.filename }}</span>
                    <span class="report-time">{{ formatTime(report.uploaded_at) }}</span>
                  </div>
                  <a
                    class="text-link report-download"
                    :href="`/api/v1/reports/${report.id}/download`"
                    target="_blank"
                    rel="noopener"
                  >下载</a>
                </li>
              </ul>
              <el-empty v-else description="暂无报告" :image-size="64" />
            </div>
          </ChartCard>
        </el-col>
      </el-row>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Refresh } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import StatCard from '@/components/StatCard.vue'
import ChartCard from '@/components/ChartCard.vue'
import TrendChart from '@/components/TrendChart.vue'
import OsDonut from '@/components/OsDonut.vue'
import { fetchDashboard } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { DashboardData } from '@/types/api'
import {
  formatBytes,
  formatRelativeTime,
  formatTime,
  formatUptime,
  truncate,
} from '@/utils/format'

const router = useRouter()
const appStore = useAppStore()

const data = ref<DashboardData | null>(null)
const loading = ref(false)
const error = ref('')

const config = computed(() => appStore.config)
const healthStatus = computed(() => appStore.healthStatus)
const healthText = computed(() => {
  if (healthStatus.value === 'ok') return '服务运行正常'
  if (healthStatus.value === 'down') return '服务不可用'
  return '检测中'
})
const recentExecs = computed(() => (data.value ? data.value.recent_execs.slice(0, 5) : []))
const recentReports = computed(() => (data.value ? data.value.recent_reports.slice(0, 5) : []))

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

function openExec(id: number): void {
  void router.push({ path: '/exec', query: { detail: String(id) } })
}

onMounted(() => {
  void load()
})
</script>

<style scoped>
.dashboard-view {
  min-width: 0;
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

.recent-exec-list {
  display: flex;
  flex-direction: column;
}

.recent-exec-item {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  padding: 10px 8px;
  font: inherit;
  color: var(--text);
  text-align: left;
  cursor: pointer;
  background: transparent;
  border: none;
  border-bottom: 1px solid var(--border);
  border-radius: var(--radius);
  transition: background-color 0.15s ease;
}

.recent-exec-list li:last-child .recent-exec-item {
  border-bottom: none;
}

.recent-exec-item:hover {
  background: var(--bg);
}

.recent-exec-item:focus-visible {
  outline: 2px solid var(--brand);
  outline-offset: -2px;
}

.exec-status-dot {
  flex: 0 0 8px;
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.exec-status-dot.is-ok {
  background: var(--ok);
  box-shadow: 0 0 0 3px rgba(103, 194, 58, 0.15);
}

.exec-status-dot.is-fail {
  background: var(--danger);
  box-shadow: 0 0 0 3px rgba(245, 108, 108, 0.15);
}

.exec-cmd {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-size: 13px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.exec-machine {
  flex-shrink: 0;
  max-width: 140px;
  overflow: hidden;
  font-size: 12px;
  color: var(--muted);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.exec-time {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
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

.recent-reports {
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px solid var(--border);
}

.recent-reports-title {
  margin-bottom: 4px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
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
  border-bottom: none;
  padding-bottom: 0;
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

.report-time {
  font-size: 12px;
  color: var(--muted);
}

.report-download {
  flex-shrink: 0;
}

@media (max-width: 560px) {
  .exec-machine {
    display: none;
  }
}
</style>
