<template>
  <div class="stat-card" :class="`tone-${tone}`">
    <span class="stat-accent" aria-hidden="true"></span>
    <div class="stat-main">
      <div class="stat-title">{{ title }}</div>
      <div class="stat-value-row">
        <span class="stat-value">{{ value }}</span>
        <span v-if="suffix" class="stat-suffix">{{ suffix }}</span>
      </div>
      <div v-if="sub" class="stat-sub">{{ sub }}</div>
    </div>
    <span class="stat-decoration" aria-hidden="true"></span>
  </div>
</template>

<script setup lang="ts">
withDefaults(
  defineProps<{
    title: string
    value: string | number
    suffix?: string
    sub?: string
    tone?: 'brand' | 'ok' | 'warning' | 'danger'
  }>(),
  { tone: 'brand' },
)
</script>

<style scoped>
.stat-card {
  --stat-tone: var(--brand);
  position: relative;
  display: flex;
  align-items: stretch;
  min-height: 112px;
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.stat-card.tone-brand {
  --stat-tone: var(--brand);
}

.stat-card.tone-ok {
  --stat-tone: var(--ok);
}

.stat-card.tone-warning {
  --stat-tone: var(--warning);
}

.stat-card.tone-danger {
  --stat-tone: var(--danger);
}

.stat-accent {
  flex: 0 0 4px;
  background: var(--stat-tone);
}

.stat-main {
  position: relative;
  z-index: 1;
  flex: 1;
  min-width: 0;
  padding: 14px 16px;
}

.stat-title {
  font-size: 13px;
  color: var(--muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.stat-value-row {
  display: flex;
  align-items: baseline;
  gap: 4px;
  margin-top: 6px;
  line-height: 1.2;
}

.stat-value {
  font-size: 28px;
  font-weight: 700;
  color: var(--ink);
  font-variant-numeric: tabular-nums;
}

.stat-suffix {
  font-size: 13px;
  color: var(--muted);
}

.stat-sub {
  margin-top: 8px;
  font-size: 12px;
  color: var(--muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.stat-decoration {
  position: absolute;
  top: -22px;
  right: -22px;
  width: 92px;
  height: 92px;
  pointer-events: none;
  background: var(--stat-tone);
  border-radius: 50%;
  opacity: 0.08;
}

.stat-decoration::after {
  position: absolute;
  bottom: 16px;
  left: 16px;
  width: 44px;
  height: 44px;
  content: '';
  background: var(--stat-tone);
  border-radius: 50%;
  opacity: 0.25;
}
</style>
