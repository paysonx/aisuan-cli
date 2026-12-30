<template>
  <div class="audit-view">
    <PageHeader title="审计记录" subtitle="关键操作留痕：谁在何时对哪台机器做了什么、结果如何；记录只追加、不可修改与删除">
      <template #extra>
        <el-button
          v-if="appStore.isAdmin"
          :icon="Refresh"
          :loading="loading"
          @click="load(true)"
        >
          刷新
        </el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="!appStore.isAdmin"
      type="warning"
      :closable="false"
      show-icon
      title="审计记录仅管理员可查看。"
    />

    <template v-else>
      <el-alert
        v-if="error"
        type="error"
        :closable="false"
        show-icon
        :title="`审计记录加载失败：${error}`"
        class="load-error"
      >
        <el-button size="small" type="primary" plain :loading="loading" @click="load(true)">
          重试
        </el-button>
      </el-alert>

      <section class="filter-panel">
        <el-input
          v-model="actor"
          class="filter-item filter-actor"
          placeholder="按操作者筛选"
          clearable
          :prefix-icon="Search"
          @keyup.enter="applyFilter"
        />
        <el-select
          v-model="action"
          class="filter-item filter-action"
          placeholder="全部动作"
          clearable
          filterable
          allow-create
          default-first-option
        >
          <el-option
            v-for="option in ACTION_OPTIONS"
            :key="option.value"
            :label="`${option.label}（${option.value}）`"
            :value="option.value"
          />
        </el-select>
        <el-select v-model="limit" class="filter-item filter-limit" placeholder="显示条数">
          <el-option
            v-for="option in LIMIT_OPTIONS"
            :key="option"
            :label="`最近 ${option} 条`"
            :value="option"
          />
        </el-select>
        <el-button type="primary" :icon="Search" :loading="loading" @click="applyFilter">
          查询
        </el-button>
        <el-button :icon="RefreshLeft" :disabled="loading" @click="resetFilter">重置</el-button>
        <span v-if="appliedHint" class="filter-hint">{{ appliedHint }}</span>
      </section>

      <section class="table-panel">
        <el-table
          v-loading="loading && !loaded"
          :data="entries"
          row-key="id"
          border
          stripe
          class="audit-table"
        >
          <template #empty>
            <el-empty
              :description="hasFilter ? '没有符合筛选条件的审计记录' : '暂无审计记录'"
              :image-size="68"
            />
          </template>

          <el-table-column label="时间" width="172">
            <template #default="{ row }">
              <span class="time-text">{{ formatTime(row.created_at) }}</span>
            </template>
          </el-table-column>

          <el-table-column label="操作者" min-width="120">
            <template #default="{ row }">
              <span class="actor-text">{{ row.actor || '—' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="动作" min-width="190">
            <template #default="{ row }">
              <div class="action-cell">
                <span class="action-label">{{ auditActionLabel(row.action) }}</span>
                <span class="action-code mono">{{ row.action }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="目标" min-width="150" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="mono">{{ row.target || '—' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="机器" min-width="150" show-overflow-tooltip>
            <template #default="{ row }">
              <el-button
                v-if="row.machine_id"
                link
                type="primary"
                class="machine-link mono"
                @click="goDelivery(row.machine_id)"
              >
                {{ row.machine_id }}
              </el-button>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>

          <el-table-column label="详情" min-width="220" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="detail-text">{{ row.detail || '—' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="结果" width="90">
            <template #default="{ row }">
              <el-tag
                v-if="row.result"
                :type="auditResultTagType(row.result)"
                size="small"
                effect="light"
              >
                {{ auditResultLabel(row.result) }}
              </el-tag>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>

        <footer class="table-foot">
          <span>
            共 {{ entries.length }} 条记录
            <template v-if="hasFilter">（已应用筛选，最多返回 {{ limit }} 条）</template>
            <template v-else>（最近 {{ limit }} 条）</template>
          </span>
          <span>审计记录只追加、不可删除</span>
        </footer>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Refresh, RefreshLeft, Search } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { fetchAudit } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { AuditEntry } from '@/types/api'
import { formatTime } from '@/utils/format'

const LIMIT_OPTIONS = [50, 100, 200]
const ACTION_LABELS: Record<string, string> = {
  login: '登录',
  logout: '退出登录',
  'user.create': '创建账号',
  'user.update': '修改账号',
  'user.delete': '删除账号',
  'preset.create': '创建档位',
  'preset.update': '修改档位',
  'preset.delete': '删除档位',
  'credentials.save': '登记 SSH 凭据',
  'ssh.terminal': 'SSH 终端',
  'node.delete': '删除节点',
  'report.delete': '删除报告',
  'config.update': '修改系统设置',
  'step.run': '执行流程步骤',
  'task.cancel': '取消任务',
  'review.submit': '提交复核结论',
}
const ACTION_OPTIONS = Object.entries(ACTION_LABELS).map(([value, label]) => ({
  value,
  label,
}))

const router = useRouter()
const appStore = useAppStore()

const entries = ref<AuditEntry[]>([])
const loading = ref(false)
const loaded = ref(false)
const error = ref('')

const actor = ref('')
const action = ref('')
const limit = ref(100)
const appliedActor = ref('')
const appliedAction = ref('')

let loadSeq = 0

const hasFilter = computed(
  () => appliedActor.value.trim() !== '' || appliedAction.value.trim() !== '',
)

const appliedHint = computed(() => {
  if (!hasFilter.value) return ''
  const parts: string[] = []
  if (appliedActor.value) parts.push(`操作者包含“${appliedActor.value}”`)
  if (appliedAction.value) parts.push(`动作“${appliedAction.value}”`)
  return `当前筛选：${parts.join('，')}`
})

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function auditActionLabel(raw: string): string {
  return ACTION_LABELS[raw] ?? raw
}

function auditResultLabel(raw: string): string {
  if (raw === 'success') return '成功'
  if (raw === 'failed') return '失败'
  if (raw === 'ok') return '成功'
  return raw
}

function auditResultTagType(raw: string): 'success' | 'danger' | 'info' {
  if (raw === 'success' || raw === 'ok') return 'success'
  if (raw === 'failed' || raw === 'error') return 'danger'
  return 'info'
}

async function load(showSpinner = false): Promise<void> {
  if (!appStore.isAdmin) return
  const seq = ++loadSeq
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    const res = await fetchAudit({
      limit: limit.value,
      actor: appliedActor.value || undefined,
      action: appliedAction.value || undefined,
    })
    if (seq !== loadSeq) return
    entries.value = res.entries
    loaded.value = true
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function applyFilter(): void {
  appliedActor.value = actor.value.trim()
  appliedAction.value = action.value.trim()
  void load(true)
}

function resetFilter(): void {
  actor.value = ''
  action.value = ''
  appliedActor.value = ''
  appliedAction.value = ''
  void load(true)
}

function goDelivery(machineId: string): void {
  if (!machineId) return
  void router.push({ name: 'node-delivery', params: { id: machineId } })
}

onMounted(() => {
  void load(true)
})
</script>

<style scoped>
.audit-view {
  min-width: 0;
}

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

.filter-actor {
  width: 200px;
  max-width: 100%;
}

.filter-action {
  width: 240px;
  max-width: 100%;
}

.filter-limit {
  width: 140px;
  max-width: 100%;
}

.filter-hint {
  font-size: 12px;
  color: var(--muted);
}

.table-panel {
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.audit-table {
  width: 100%;
}

.time-text {
  font-size: 12px;
  color: var(--muted);
}

.actor-text {
  font-size: 13px;
  font-weight: 500;
  color: var(--ink);
}

.action-cell {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.action-label {
  font-size: 13px;
  color: var(--text);
}

.action-code {
  font-size: 11px;
  color: var(--muted);
}

.machine-link {
  max-width: 100%;
  font-size: 12px;
  text-align: left;
}

.detail-text {
  font-size: 12px;
  color: var(--text);
}

.muted {
  color: var(--muted);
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
</style>
