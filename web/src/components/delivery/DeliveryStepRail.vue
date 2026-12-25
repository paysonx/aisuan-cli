<template>
  <nav class="step-rail" aria-label="交付步骤">
    <button
      v-for="item in items"
      :key="item.state.step"
      type="button"
      class="rail-item"
      :class="`status-${item.state.status}`"
      :aria-current="item.state.step === activeStep ? 'step' : undefined"
      @click="emit('select', item.state.step)"
    >
      <span class="rail-marker" aria-hidden="true">{{ statusIcon(item.state.status) }}</span>
      <span class="rail-content">
        <span class="rail-title-row">
          <span class="rail-name">{{ STEP_LABELS[item.state.step] }}</span>
          <span class="rail-status">{{ STEP_STATUS_LABELS[item.state.status] }}</span>
        </span>
        <span class="rail-what">{{ item.what }}</span>
      </span>
      <span v-if="item.timing" class="rail-time">{{ item.timing.durationText }}</span>
    </button>
  </nav>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type {
  CollectReport,
  DeliveryStep,
  DeliveryStepState,
  StepStatus,
} from '@/types/api'
import {
  STEP_LABELS,
  STEP_STATUS_LABELS,
  deriveStepExplanation,
  stepTiming,
} from '@/utils/delivery'

const props = defineProps<{
  steps: DeliveryStepState[]
  activeStep: DeliveryStep
  collectReport: CollectReport | null
  canRunFlow: boolean
  canReview: boolean
  nowMs: number
}>()

const emit = defineEmits<{
  select: [step: DeliveryStep]
}>()

const STATUS_ICON: Record<StepStatus, string> = {
  pending: '○',
  running: '●',
  success: '✓',
  failed: '✕',
  partial_success: '!',
  review: '◷',
}

const items = computed(() =>
  props.steps.map((state) => ({
    state,
    what: deriveStepExplanation(state, {
      canRunFlow: props.canRunFlow,
      canReview: props.canReview,
      collectReport: props.collectReport,
    }).what,
    timing: stepTiming(state, props.nowMs),
  })),
)

function statusIcon(status: StepStatus): string {
  return STATUS_ICON[status]
}
</script>

<style scoped>
.step-rail {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.rail-item {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 10px;
  width: 100%;
  padding: 10px 12px;
  font: inherit;
  color: var(--text);
  text-align: left;
  cursor: pointer;
  background: var(--card);
  border: 1px solid var(--border);
  border-left: 3px solid transparent;
  border-radius: var(--radius);
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.rail-item:hover {
  background: var(--bg);
}

.rail-item:focus-visible {
  outline: 2px solid var(--brand);
  outline-offset: 2px;
}

.rail-item:not(:last-child)::after {
  position: absolute;
  top: 36px;
  bottom: -10px;
  left: 22px;
  z-index: 0;
  width: 2px;
  content: '';
  background: var(--border);
}

.rail-item.status-failed {
  border-color: rgba(245, 108, 108, 0.45);
  border-left-color: var(--danger);
}

.rail-item.status-partial_success,
.rail-item.status-review {
  border-color: rgba(255, 176, 32, 0.55);
  border-left-color: var(--warning);
}

.rail-item[aria-current='step'] {
  background: var(--brand-soft);
  border-left-color: var(--brand);
}

.rail-marker {
  position: relative;
  z-index: 1;
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  margin-top: 1px;
  font-size: 12px;
  font-weight: 700;
  line-height: 1;
  color: var(--muted);
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 50%;
}

.rail-item[aria-current='step'] .rail-marker {
  background: var(--brand-soft);
}

.rail-item.status-success .rail-marker {
  color: var(--ok);
  border-color: var(--ok);
}

.rail-item.status-failed .rail-marker {
  color: var(--danger);
  border-color: var(--danger);
}

.rail-item.status-partial_success .rail-marker,
.rail-item.status-review .rail-marker {
  color: var(--ink);
  background: rgba(255, 176, 32, 0.18);
  border-color: var(--warning);
}

.rail-item.status-running .rail-marker {
  color: var(--brand-dark);
  background: var(--brand-soft);
  border-color: var(--brand);
  animation: rail-pulse 1.2s ease-in-out infinite;
}

@keyframes rail-pulse {
  0%,
  100% {
    opacity: 0.45;
  }
  50% {
    opacity: 1;
  }
}

.rail-content {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.rail-title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.rail-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}

.rail-status {
  font-size: 12px;
  color: var(--muted);
}

.rail-item.status-success .rail-status {
  color: var(--brand-dark);
}

.rail-item.status-failed .rail-status {
  color: var(--danger);
}

.rail-item.status-partial_success .rail-status,
.rail-item.status-review .rail-status {
  color: var(--ink);
}

.rail-what {
  overflow: hidden;
  font-size: 12px;
  color: var(--muted);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.rail-time {
  flex: 0 0 auto;
  margin-top: 2px;
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

@media (max-width: 1023.98px) {
  .step-rail {
    flex-direction: row;
    gap: 8px;
    padding-bottom: 4px;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
  }

  .rail-item {
    flex: 0 0 auto;
    width: auto;
    min-width: 156px;
    max-width: 240px;
    border-left-width: 1px;
    border-bottom: 3px solid transparent;
  }

  .rail-item:not(:last-child)::after {
    display: none;
  }

  .rail-item[aria-current='step'],
  .rail-item.status-failed,
  .rail-item.status-partial_success,
  .rail-item.status-review {
    border-left-color: var(--border);
  }

  .rail-item.status-failed {
    border-bottom-color: var(--danger);
  }

  .rail-item.status-partial_success,
  .rail-item.status-review {
    border-bottom-color: var(--warning);
  }

  .rail-item[aria-current='step'] {
    border-bottom-color: var(--brand);
  }

  .rail-what {
    max-width: 180px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .rail-item {
    transition: none;
  }

  .rail-item.status-running .rail-marker {
    animation: none;
  }
}
</style>
