<template>
  <section class="task-records">
    <header class="records-head">
      <div class="records-head-main">
        <h3 class="section-title">任务记录</h3>
        <span v-if="hasActiveWork" class="records-polling">
          <span class="poll-dot"></span>执行中，自动刷新
        </span>
      </div>
      <el-button size="small" :icon="Refresh" :loading="tasksRefreshing" @click="emit('refresh')">
        刷新
      </el-button>
    </header>

    <div v-if="error" class="records-error">
      <el-alert type="error" :closable="false" show-icon :title="error" />
      <el-button size="small" :loading="loading" @click="emit('retry')">重试</el-button>
    </div>
    <div v-else-if="loading && !tasks.length" class="records-loading">
      <el-skeleton :rows="3" animated />
    </div>
    <div v-else-if="!tasks.length" class="records-empty">
      <el-empty description="暂无任务记录" :image-size="56" />
    </div>
    <ul v-else class="records-list">
      <li v-for="task in tasks" :key="task.id" class="record-item">
        <div class="record-main">
          <span class="record-id mono">#{{ task.id }}</span>
          <span class="record-kind">{{ taskKindLabel(task.kind) }}</span>
          <el-tag :type="taskStatusTagType(task.status)" size="small" effect="light">
            {{ taskStatusLabel(task.status) }}
          </el-tag>
        </div>
        <div class="record-side">
          <span class="record-time">{{ formatTime(task.updated_at) }}</span>
          <el-button link type="primary" size="small" @click="emit('open', task)">
            查看日志
          </el-button>
        </div>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { Refresh } from '@element-plus/icons-vue'
import type { Task } from '@/types/api'
import { taskKindLabel, taskStatusLabel, taskStatusTagType } from '@/utils/delivery'
import { formatTime } from '@/utils/format'

defineProps<{
  tasks: Task[]
  loading: boolean
  error: string
  hasActiveWork: boolean
  tasksRefreshing: boolean
}>()

const emit = defineEmits<{
  open: [task: Task]
  refresh: []
  retry: []
}>()
</script>

<style scoped>
.task-records {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.records-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  border-bottom: 1px solid var(--border);
}

.records-head-main {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.section-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.records-polling {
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

.records-error {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 16px;
}

.records-loading {
  padding: 16px;
}

.records-empty {
  padding: 4px 16px;
}

.records-list {
  max-height: 360px;
  margin: 0;
  padding: 8px;
  overflow-y: auto;
  list-style: none;
}

.record-item {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 12px;
  padding: 8px 10px;
  border-radius: var(--radius);
  transition: background-color 0.15s ease;
}

.record-item:hover {
  background: var(--bg);
}

.record-item + .record-item {
  margin-top: 4px;
}

.record-main {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  min-width: 0;
}

.record-id {
  font-size: 12px;
  color: var(--muted);
}

.record-kind {
  font-size: 13px;
  color: var(--ink);
}

.record-side {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}

.record-time {
  font-size: 12px;
  color: var(--muted);
}

@media (prefers-reduced-motion: reduce) {
  .poll-dot {
    animation: none;
  }

  .record-item {
    transition: none;
  }
}
</style>
