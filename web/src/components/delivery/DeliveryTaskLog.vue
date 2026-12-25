<template>
  <section class="task-log" :class="{ 'is-empty': !task }">
    <header v-if="showTitle || task" class="task-log-head">
      <div class="task-log-heading">
        <span v-if="showTitle" class="task-log-title">{{ title }}</span>
        <el-tag v-if="truncated" type="warning" size="small" effect="light">
          仅显示最近 8KB 日志
        </el-tag>
        <span v-if="loading" class="task-log-loading">日志加载中…</span>
      </div>
      <div v-if="task" class="task-log-actions">
        <el-button size="small" :icon="CopyDocument" @click="handleCopy">复制日志</el-button>
        <el-button size="small" :icon="Download" @click="handleDownload">下载日志</el-button>
        <el-button
          v-if="canRunFlow && isTaskActive(task.status)"
          type="danger"
          size="small"
          plain
          :loading="cancelling"
          @click="emit('cancel')"
        >
          取消任务
        </el-button>
      </div>
    </header>

    <div v-if="error" class="task-log-error">
      <el-alert type="error" :closable="false" show-icon :title="error" />
      <el-button size="small" :loading="loading" @click="emit('retry')">重试</el-button>
    </div>
    <div v-else-if="!task" class="log-block is-placeholder">
      {{ loading ? '日志加载中…' : '该步骤暂无任务记录' }}
    </div>
    <pre v-else-if="loading && !task.log?.trim()" class="log-block">日志加载中…</pre>
    <pre v-else class="log-block">{{ task.log?.trim() || '暂无日志输出' }}</pre>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { ElMessage } from 'element-plus'
import { CopyDocument, Download } from '@element-plus/icons-vue'
import type { Task } from '@/types/api'
import { isTaskActive, isTruncatedLog, taskKindLabel } from '@/utils/delivery'

const props = withDefaults(
  defineProps<{
    task: Task | null
    loading: boolean
    error: string
    canRunFlow: boolean
    cancelling: boolean
    showTitle?: boolean
  }>(),
  { showTitle: true },
)

const emit = defineEmits<{
  retry: []
  cancel: []
}>()

const title = computed(() => {
  if (!props.task) return props.showTitle ? '任务日志' : ''
  return `任务 #${props.task.id} · ${taskKindLabel(props.task.kind)}`
})

const truncated = computed(() => isTruncatedLog(props.task?.log))

async function handleCopy() {
  const text = props.task?.log ?? ''
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('日志已复制')
  } catch {
    ElMessage.error('复制失败，请手动选择日志')
  }
}

function handleDownload() {
  if (!props.task) return
  const blob = new Blob([props.task.log ?? ''], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `task-${props.task.id}.log`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}
</script>

<style scoped>
.task-log {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.task-log-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border);
}

.task-log-heading {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.task-log-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}

.task-log-loading {
  font-size: 12px;
  color: var(--muted);
}

.task-log-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-left: auto;
}

.task-log-actions .el-button + .el-button {
  margin-left: 0;
}

.task-log-error {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
}

.log-block {
  flex: 1;
  min-height: 180px;
  max-height: 360px;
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
}

.log-block.is-placeholder {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--muted);
}
</style>
