<template>
  <el-drawer
    :model-value="modelValue"
    :title="drawerTitle"
    size="640px"
    class="delivery-task-drawer"
    @update:model-value="handleModelUpdate"
  >
    <div class="drawer-body">
      <template v-if="task">
        <div class="drawer-meta">
          <el-tag :type="taskStatusTagType(task.status)" size="small" effect="light">
            {{ taskStatusLabel(task.status) }}
          </el-tag>
          <span>创建 {{ formatTime(task.created_at) }}</span>
          <span>更新 {{ formatTime(task.updated_at) }}</span>
        </div>
        <DeliveryTaskResult v-if="task.result" :task="task" />
        <DeliveryTaskLog
          :task="task"
          :loading="loading"
          :error="error"
          :can-run-flow="canRunFlow"
          :cancelling="cancelling"
          :show-title="false"
          @retry="emit('retry')"
          @cancel="emit('cancel')"
        />
      </template>

      <DeliveryTaskLog
        v-else-if="error || loading"
        :task="task"
        :loading="loading"
        :error="error"
        :can-run-flow="canRunFlow"
        :cancelling="cancelling"
        :show-title="false"
        @retry="emit('retry')"
        @cancel="emit('cancel')"
      />

      <el-empty v-else description="任务不存在或已被清理" :image-size="72" />
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import DeliveryTaskLog from '@/components/delivery/DeliveryTaskLog.vue'
import DeliveryTaskResult from '@/components/delivery/DeliveryTaskResult.vue'
import type { Task } from '@/types/api'
import { taskKindLabel, taskStatusLabel, taskStatusTagType } from '@/utils/delivery'
import { formatTime } from '@/utils/format'

const props = defineProps<{
  modelValue: boolean
  task: Task | null
  loading: boolean
  error: string
  canRunFlow: boolean
  cancelling: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  retry: []
  cancel: []
}>()

const drawerTitle = computed(() =>
  props.task ? `任务 #${props.task.id} · ${taskKindLabel(props.task.kind)}` : '任务日志',
)

function handleModelUpdate(value: boolean) {
  emit('update:modelValue', value)
}
</script>

<style scoped>
.drawer-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-height: 100%;
}

.drawer-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  font-size: 12px;
  color: var(--muted);
}
</style>

<style>
@media (max-width: 767.98px) {
  .delivery-task-drawer.el-drawer {
    width: 92% !important;
  }
}
</style>
