<template>
  <section class="chart-card">
    <header class="chart-card-header">
      <h3 class="chart-card-title">{{ title }}</h3>
      <div v-if="$slots.extra" class="chart-card-extra">
        <slot name="extra" />
      </div>
    </header>
    <div class="chart-card-body">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
defineProps<{
  title: string
}>()
</script>

<style scoped>
.chart-card {
  display: flex;
  flex-direction: column;
  height: 100%;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.chart-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px 8px;
}

.chart-card-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--ink);
}

.chart-card-extra {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.chart-card-body {
  flex: 1;
  min-height: 0;
  padding: 4px 16px 16px;
}
</style>
