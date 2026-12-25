<template>
  <section class="summary-card" :class="`status-${overall.status}`">
    <div class="summary-top">
      <div class="summary-identity">
        <h2 class="summary-title">交付总览</h2>
        <div v-if="detail" class="summary-node">
          <span class="node-host">{{ detail.hostname }}</span>
          <span class="node-id mono">{{ detail.machine_id }}</span>
          <span v-if="detail.ips?.length" class="node-ips">{{ detail.ips.join('、') }}</span>
          <span class="node-flag" :class="detail.online ? 'is-online' : 'is-offline'">
            {{ detail.online ? '在线' : '离线' }}
          </span>
          <span class="node-flag" :class="hasCredentials ? 'is-ok' : 'is-missing'">
            {{ hasCredentials ? '凭据已登记' : '凭据未登记' }}
          </span>
        </div>
      </div>

      <div class="summary-status">
        <el-tag :type="overall.tagType" size="small" effect="light">{{ overall.label }}</el-tag>
        <span class="summary-desc">{{ overall.description }}</span>
      </div>
    </div>

    <div class="summary-bottom">
      <div class="metrics">
        <div class="metric">
          <span class="metric-label">进度</span>
          <div class="metric-progress-row">
            <span class="metric-value">{{ progress.done }}/{{ progress.total }}</span>
            <el-progress
              class="metric-progress"
              :percentage="progress.percent"
              :show-text="false"
              :stroke-width="6"
            />
          </div>
        </div>
        <div class="metric">
          <span class="metric-label">步骤累计耗时</span>
          <el-tooltip
            content="按各步骤开始/更新时间累计，不含人工复核等待；仅统计已知耗时的步骤"
            placement="top"
          >
            <span class="metric-value">
              {{ totalDuration > 0 ? formatElapsedSeconds(totalDuration) : '—' }}
            </span>
          </el-tooltip>
        </div>
        <div class="metric">
          <span class="metric-label">异常模块</span>
          <span class="metric-value">{{ errorModules }}</span>
        </div>
      </div>

      <div class="primary-action">
        <span v-if="action.kind === 'none'" class="summary-hint">
          {{ action.hint || '暂无可执行的下一步' }}
        </span>
        <template v-else>
          <el-button
            type="primary"
            :disabled="(busy && action.kind !== 'view-log') || action.disabled"
            :title="action.disabledReason || undefined"
            @click="emit('action')"
          >
            {{ action.label }}
          </el-button>
          <span v-if="action.disabled && action.disabledReason" class="action-reason">
            {{ action.disabledReason }}
          </span>
          <span v-else-if="action.hint" class="action-hint">{{ action.hint }}</span>
        </template>
      </div>
    </div>

    <div v-if="detail && !hasCredentials" class="credential-warning">
      <span>该节点尚未登记 SSH 凭据，执行交付步骤前请先登记。</span>
      <el-button v-if="canRunFlow" size="small" type="warning" plain @click="emit('register')">
        去登记凭据
      </el-button>
      <span v-else class="credential-note">凭据登记需由管理员或操作员完成。</span>
    </div>

    <p v-if="roleHint" class="role-hint">{{ roleHint }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { CollectReport, DeliveryStepState, NodeDetail } from '@/types/api'
import {
  deliveryProgress,
  deriveOverallState,
  errorModuleCount,
  formatElapsedSeconds,
  totalDurationSeconds,
  type DeliveryAction,
} from '@/utils/delivery'

const props = defineProps<{
  detail: NodeDetail | null
  steps: DeliveryStepState[]
  collectReport: CollectReport | null
  action: DeliveryAction
  roleHint: string
  canRunFlow: boolean
  hasCredentials: boolean
  busy: boolean
  nowMs: number
}>()

const emit = defineEmits<{
  action: []
  register: []
}>()

const overall = computed(() => deriveOverallState(props.steps, props.collectReport))
const progress = computed(() => deliveryProgress(props.steps))
const totalDuration = computed(() => totalDurationSeconds(props.steps, props.nowMs))
const errorModules = computed(() => errorModuleCount(props.steps, props.collectReport))
</script>

<style scoped>
.summary-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-left: 4px solid var(--muted);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.summary-card.status-running,
.summary-card.status-in_progress {
  border-left-color: var(--brand);
}

.summary-card.status-failed {
  border-left-color: var(--danger);
}

.summary-card.status-awaiting_review,
.summary-card.status-partial {
  border-left-color: var(--warning);
}

.summary-card.status-done {
  border-left-color: var(--ok);
}

.summary-card.status-idle {
  border-left-color: var(--muted);
}

.summary-top {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
}

.summary-identity {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.summary-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.summary-node {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  font-size: 13px;
  color: var(--text);
}

.node-host {
  font-weight: 500;
  color: var(--ink);
}

.node-id,
.node-ips {
  color: var(--muted);
}

.node-flag {
  display: inline-flex;
  align-items: center;
  font-size: 12px;
}

.node-flag::before {
  width: 6px;
  height: 6px;
  margin-right: 4px;
  content: '';
  background: currentColor;
  border-radius: 50%;
}

.node-flag.is-online,
.node-flag.is-ok {
  color: var(--brand-dark);
}

.node-flag.is-offline,
.node-flag.is-missing {
  color: var(--danger);
}

.summary-status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 6px 8px;
  margin-left: auto;
  text-align: right;
}

.summary-desc {
  font-size: 12px;
  color: var(--muted);
  word-break: break-word;
}

.summary-bottom {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px 16px;
}

.metrics {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 10px 24px;
}

.metric {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 72px;
}

.metric-label {
  font-size: 12px;
  color: var(--muted);
}

.metric-value {
  font-size: 18px;
  font-weight: 600;
  line-height: 1.3;
  color: var(--ink);
  font-variant-numeric: tabular-nums;
}

.metric-progress-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.metric-progress {
  width: 120px;
  min-width: 0;
}

.primary-action {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 6px 10px;
  margin-left: auto;
}

.summary-hint,
.action-hint {
  font-size: 12px;
  color: var(--muted);
}

.action-reason {
  font-size: 12px;
  color: var(--danger);
}

.credential-warning {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  padding: 8px 12px;
  font-size: 12px;
  color: var(--ink);
  background: rgba(255, 176, 32, 0.1);
  border: 1px solid rgba(255, 176, 32, 0.45);
  border-radius: var(--radius);
}

.credential-note {
  color: var(--muted);
}

.role-hint {
  margin: 0;
  font-size: 12px;
  color: var(--muted);
}

@media (max-width: 1023.98px) {
  .summary-status {
    justify-content: flex-start;
    margin-left: 0;
    text-align: left;
  }
}

@media (max-width: 767.98px) {
  .summary-bottom {
    flex-direction: column;
    align-items: stretch;
  }

  .metrics {
    gap: 10px 16px;
  }

  .metric-progress {
    width: 96px;
  }

  .primary-action {
    justify-content: flex-start;
    margin-left: 0;
  }

  .primary-action .el-button {
    width: 100%;
  }
}
</style>
