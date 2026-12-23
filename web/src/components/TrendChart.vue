<template>
  <div ref="wrapRef" class="trend-chart">
    <el-empty v-if="isEmpty" description="近 7 天暂无执行数据" :image-size="96" />
    <div v-else ref="chartRef" class="trend-chart-canvas"></div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { echarts } from '@/utils/echarts'
import type { EChartsCoreOption } from '@/utils/echarts'
import type { TrendPoint } from '@/types/api'

const props = defineProps<{
  trend: TrendPoint[]
}>()

type ChartInstance = ReturnType<typeof echarts.init>

const wrapRef = ref<HTMLElement | null>(null)
const chartRef = ref<HTMLElement | null>(null)
const isEmpty = computed(() => props.trend.every((p) => p.execs === 0))

let chart: ChartInstance | null = null
let resizeObserver: ResizeObserver | null = null

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function buildOption(): EChartsCoreOption {
  const points = props.trend
  return {
    color: ['#76b900', '#ff6b2c'],
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'shadow' },
      formatter: (params: unknown) => {
        const list = Array.isArray(params) ? params : [params]
        const first = list[0] as { dataIndex?: number } | undefined
        const point = first?.dataIndex !== undefined ? points[first.dataIndex] : undefined
        if (!point) return ''
        return [
          `<div style="font-weight:600;margin-bottom:4px">${escapeHtml(point.date)}</div>`,
          `<div>执行次数：${point.execs}</div>`,
          `<div>成功：${point.success}</div>`,
          `<div>失败：${point.failed}</div>`,
          `<div>成功率：${point.success_rate}%</div>`,
        ].join('')
      },
    },
    legend: {
      top: 0,
      data: ['执行次数', '成功率'],
      itemWidth: 14,
      itemHeight: 8,
      textStyle: { color: '#6b7280', fontSize: 12 },
    },
    grid: {
      left: 8,
      right: 8,
      top: 36,
      bottom: 4,
      containLabel: true,
    },
    xAxis: {
      type: 'category',
      data: points.map((p) => p.date.slice(5)),
      axisTick: { alignWithLabel: true },
      axisLine: { lineStyle: { color: '#e1e5df' } },
      axisLabel: { color: '#6b7280', fontSize: 11 },
    },
    yAxis: [
      {
        type: 'value',
        name: '执行次数',
        minInterval: 1,
        nameTextStyle: { color: '#6b7280', fontSize: 11, padding: [0, 0, 0, 8] },
        axisLabel: { color: '#6b7280', fontSize: 11 },
        splitLine: { lineStyle: { color: '#eef1ec' } },
        axisLine: { show: false },
        axisTick: { show: false },
      },
      {
        type: 'value',
        name: '成功率',
        min: 0,
        max: 100,
        nameTextStyle: { color: '#6b7280', fontSize: 11, padding: [0, 8, 0, 0] },
        axisLabel: { formatter: '{value}%', color: '#6b7280', fontSize: 11 },
        splitLine: { show: false },
        axisLine: { show: false },
        axisTick: { show: false },
      },
    ],
    series: [
      {
        name: '执行次数',
        type: 'bar',
        data: points.map((p) => p.execs),
        barWidth: 22,
        itemStyle: {
          color: {
            type: 'linear',
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: '#8ecf1f' },
              { offset: 1, color: '#76b900' },
            ],
          },
          borderRadius: [3, 3, 0, 0],
        },
      },
      {
        name: '成功率',
        type: 'line',
        yAxisIndex: 1,
        data: points.map((p) => p.success_rate),
        smooth: true,
        symbol: 'circle',
        symbolSize: 7,
        itemStyle: { color: '#ff6b2c' },
        lineStyle: { color: '#ff6b2c', width: 2 },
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
  () => props.trend,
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
.trend-chart {
  position: relative;
  width: 100%;
  height: 300px;
}

.trend-chart-canvas {
  width: 100%;
  height: 100%;
}
</style>
