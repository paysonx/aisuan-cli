<template>
  <section v-if="result" class="task-result">
    <header class="result-head">
      <h3 class="result-title">执行结果</h3>
      <el-tag :type="taskStatusTagType(result.status)" size="small" effect="light">
        {{ taskStatusLabel(result.status) }}
      </el-tag>
    </header>

    <p v-if="result.summary" class="result-summary">{{ result.summary }}</p>
    <p v-if="result.error" class="result-error">失败原因：{{ result.error }}</p>

    <div v-if="result.kind === 'precheck'" class="result-section">
      <div v-if="result.tools?.length" class="tool-list">
        <span
          v-for="tool in result.tools"
          :key="tool.name"
          class="tool-chip"
          :class="{ 'is-missing': !tool.present }"
        >
          <span class="tool-name">{{ tool.name }}</span>
          <span class="tool-state">{{ tool.present ? (tool.version || '可用') : '缺失' }}</span>
        </span>
      </div>
      <p v-else class="result-empty">未解析到工具检查明细</p>
      <p v-if="result.missing?.length" class="result-note result-note-warn">
        缺失工具：{{ result.missing.join('、') }}
      </p>
    </div>

    <div v-else-if="result.kind === 'collect'" class="result-section">
      <div v-if="result.modules?.length" class="module-grid">
        <div
          v-for="mod in result.modules"
          :key="mod.name"
          class="module-item"
          :class="`is-${mod.status}`"
        >
          <div class="module-head">
            <span class="module-name">{{ mod.name }}</span>
            <el-tag :type="moduleTagType(mod.status)" size="small" effect="plain">
              {{ moduleStatusLabel(mod.status) }}
            </el-tag>
          </div>
          <p v-if="mod.warnings?.length" class="module-warning">{{ mod.warnings.join('；') }}</p>
        </div>
      </div>
      <p v-else class="result-empty">未解析到模块明细</p>
    </div>

    <div v-else-if="result.kind === 'second-collect'" class="result-section">
      <el-table
        v-if="result.rows?.length"
        :data="result.rows"
        size="small"
        border
        max-height="260"
        class="result-table"
      >
        <el-table-column prop="field" label="对比项" min-width="120" />
        <el-table-column prop="first" label="首次采集" min-width="140" show-overflow-tooltip />
        <el-table-column prop="second" label="二次采集" min-width="140" show-overflow-tooltip />
        <el-table-column label="差异" width="84" align="center">
          <template #default="{ row }">
            <el-tag v-if="row.diff" type="warning" size="small" effect="light">有差异</el-tag>
            <span v-else class="same-text">一致</span>
          </template>
        </el-table-column>
      </el-table>
      <p v-else class="result-empty">未解析到对比明细</p>
      <p v-if="result.gpu_status" class="result-note">
        GPU 状态：{{ moduleStatusLabel(result.gpu_status) }}
      </p>
    </div>

    <div v-else-if="result.kind === 'report'" class="result-section">
      <dl class="metric-grid">
        <div class="metric-item">
          <dt>异常项</dt>
          <dd>{{ result.anomaly_count ?? '—' }}</dd>
        </div>
        <div class="metric-item">
          <dt>未实机验证</dt>
          <dd>{{ result.unverified_count ?? '—' }}</dd>
        </div>
        <div class="metric-item">
          <dt>配置表项</dt>
          <dd>{{ result.config_sheet_items ?? '—' }}</dd>
        </div>
      </dl>
      <p v-if="result.run_dir" class="result-note mono">运行目录：{{ result.run_dir }}</p>
      <p class="result-note">验收报告可在页面“验收报告”卡片查看与下载。</p>
    </div>

    <p v-else-if="result.kind === 'stress'" class="result-note">
      压测输出已完整记录在下方任务日志中，可展开查看或下载。
    </p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { Task } from '@/types/api'
import { taskStatusLabel, taskStatusTagType } from '@/utils/delivery'

const props = defineProps<{ task: Task }>()

const result = computed(() => props.task.result ?? null)

const MODULE_STATUS_LABELS: Record<string, string> = {
  ok: '正常',
  partial: '部分完成',
  missing: '缺失',
  unsupported: '不支持',
  error: '异常',
}

function moduleStatusLabel(status: string): string {
  return MODULE_STATUS_LABELS[status] ?? status ?? '未知'
}

function moduleTagType(status: string): 'success' | 'warning' | 'danger' | 'info' {
  switch (status) {
    case 'ok':
      return 'success'
    case 'error':
      return 'danger'
    case 'partial':
    case 'missing':
      return 'warning'
    default:
      return 'info'
  }
}
</script>

<style scoped>
.task-result {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--card);
}

.result-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.result-title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}

.result-summary {
  margin: 0;
  font-size: 13px;
  line-height: 1.6;
  color: var(--text);
}

.result-error {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--danger);
  word-break: break-word;
}

.result-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.tool-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.tool-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 8px;
  font-size: 12px;
  line-height: 1.8;
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 999px;
  background: var(--bg);
}

.tool-chip.is-missing {
  color: var(--danger);
  border-color: var(--danger);
}

.tool-state {
  color: var(--muted);
}

.tool-chip.is-missing .tool-state {
  color: var(--danger);
}

.module-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 8px;
}

.module-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  padding: 8px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--bg);
}

.module-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.module-name {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink);
}

.module-warning {
  margin: 0;
  font-size: 11px;
  line-height: 1.5;
  color: var(--muted);
  word-break: break-word;
}

.result-table {
  width: 100%;
}

.same-text {
  font-size: 12px;
  color: var(--muted);
}

.metric-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  margin: 0;
}

.metric-item {
  min-width: 0;
  padding: 8px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--bg);
}

.metric-item dt {
  margin: 0;
  font-size: 11px;
  color: var(--muted);
}

.metric-item dd {
  margin: 4px 0 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--ink);
}

.result-note {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
  word-break: break-word;
}

.result-note-warn {
  color: var(--warning);
}

.result-empty {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

.mono {
  font-family: var(--font-mono);
}

@media (max-width: 767.98px) {
  .metric-grid {
    grid-template-columns: 1fr;
  }
}
</style>
