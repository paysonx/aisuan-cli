<template>
  <div ref="wrapRef" class="os-donut">
    <el-empty v-if="isEmpty" description="暂无操作系统分布数据" :image-size="96" />
    <div v-else class="donut-body">
      <div ref="chartRef" class="donut-chart"></div>
      <ul class="donut-legend">
        <li v-for="(item, index) in items" :key="`${item.name}-${index}`" class="donut-legend-item">
          <span class="legend-dot" :style="{ background: colorAt(index) }"></span>
          <span class="legend-name" :title="item.name">{{ item.name }}</span>
          <span class="legend-count">{{ item.count }} 台</span>
          <span class="legend-percent">{{ percentOf(item.count) }}</span>
        </li>
      </ul>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { echarts } from '@/utils/echarts'
import type { EChartsCoreOption } from '@/utils/echarts'
import type { OsDistItem } from '@/types/api'

const props = defineProps<{
  items: OsDistItem[]
  total: number
}>()

type ChartInstance = ReturnType<typeof echarts.init>

const PALETTE = ['#76b900', '#ff6b2c', '#2f6feb', '#ffb020', '#8b5cf6', '#14b8a6', '#f56c6c', '#64748b']

const wrapRef = ref<HTMLElement | null>(null)
const chartRef = ref<HTMLElement | null>(null)
const isEmpty = computed(() => props.items.length === 0)

let chart: ChartInstance | null = null
let resizeObserver: ResizeObserver | null = null

function colorAt(index: number): string {
  return PALETTE[index % PALETTE.length]
}

function percentOf(count: number): string {
  if (!Number.isFinite(props.total) || props.total <= 0) return '0%'
  return `${((count / props.total) * 100).toFixed(1)}%`
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function buildOption(): EChartsCoreOption {
  return {
    color: PALETTE,
    tooltip: {
      trigger: 'item',
      formatter: (params: unknown) => {
        const p = params as { name?: string; value?: number; percent?: number }
        return `${escapeHtml(String(p.name ?? ''))}：${p.value ?? 0} 台（${p.percent ?? 0}%）`
      },
    },
    title: {
      text: String(props.total),
      subtext: '节点总数',
      left: 'center',
      top: 'center',
      itemGap: 4,
      textStyle: {
        color: '#111b2e',
        fontSize: 24,
        fontWeight: 700,
        lineHeight: 28,
      },
      subtextStyle: {
        color: '#6b7280',
        fontSize: 12,
        lineHeight: 18,
      },
    },
    series: [
      {
        name: '操作系统分布',
        type: 'pie',
        radius: ['58%', '80%'],
        center: ['50%', '50%'],
        avoidLabelOverlap: false,
        label: { show: false },
        labelLine: { show: false },
        itemStyle: {
          borderColor: '#ffffff',
          borderWidth: 2,
        },
        data: props.items.map((item) => ({ name: item.name, value: item.count })),
      },
    ],
  }
}

function disposeChart(): void {
  if (chart) {
    chart.dispose()
    chart = null
  }
}

function renderChart(): void {
  if (isEmpty.value || !chartRef.value) {
    disposeChart()
    return
  }
  if (!chart) {
    chart = echarts.init(chartRef.value)
  }
  chart.setOption(buildOption(), true)
}

watch(
  [() => props.items, () => props.total],
  () => renderChart(),
  { deep: true, flush: 'post' },
)

onMounted(() => {
  renderChart()
  if (typeof ResizeObserver !== 'undefined' && wrapRef.value) {
    resizeObserver = new ResizeObserver(() => {
      chart?.resize()
    })
    resizeObserver.observe(wrapRef.value)
  }
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  resizeObserver = null
  disposeChart()
})
</script>

<style scoped>
.os-donut {
  width: 100%;
  min-height: 240px;
}

.donut-body {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.donut-chart {
  width: 100%;
  height: 188px;
}

.donut-legend {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 0;
  padding: 0 4px;
  list-style: none;
}

.donut-legend-item {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  line-height: 1.45;
  color: var(--text);
}

.legend-dot {
  flex: 0 0 8px;
  width: 8px;
  height: 8px;
  border-radius: 2px;
}

.legend-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.legend-count {
  flex-shrink: 0;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
}

.legend-percent {
  flex-shrink: 0;
  width: 46px;
  text-align: right;
  color: var(--ink);
  font-variant-numeric: tabular-nums;
}
</style>
