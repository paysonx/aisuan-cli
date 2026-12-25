<template>
  <div class="collect-report-view">
    <PageHeader title="采集结果" :subtitle="machineId ? `机器：${machineId}` : '未指定机器'">
      <template #extra>
        <el-button :icon="Refresh" :loading="loading" @click="load(true)">刷新</el-button>
        <el-button :icon="Download" :disabled="!report" @click="handleDownload">
          下载 JSON
        </el-button>
        <el-button :icon="ArrowLeft" @click="goBack">返回交付流程</el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`采集结果加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="loading" @click="load(true)">
        重试
      </el-button>
    </el-alert>

    <el-skeleton v-if="loading && !report" :rows="8" animated />

    <el-empty
      v-else-if="notFound"
      description="该节点尚无采集报告，请先执行采集步骤"
    >
      <el-button type="primary" @click="goBack">返回交付流程</el-button>
    </el-empty>

    <el-empty v-else-if="forbidden" description="无权限查看采集结果">
      <el-button type="primary" @click="goBack">返回交付流程</el-button>
    </el-empty>

    <template v-else-if="report">
      <el-card shadow="never" class="overview-card">
        <template #header>
          <div class="card-head">
            <div class="card-head-main">
              <span class="card-title">总览</span>
              <el-tag :type="overallTag.type" size="small" effect="light">
                {{ overallTag.label }}
              </el-tag>
            </div>
            <span class="muted">schema {{ report.schema_version || '—' }}</span>
          </div>
        </template>
        <el-descriptions :column="3" border size="small" class="overview-desc">
          <el-descriptions-item label="来源主机">
            {{ device.hostname || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="操作系统">
            {{ device.os || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="主机标识">
            {{ device.identity || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="状态">
            <el-tag :type="overallTag.type" size="small" effect="light">
              {{ overallTag.label }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item label="模块数">
            {{ moduleCount }}
          </el-descriptions-item>
          <el-descriptions-item label="采集时间">
            {{ formatTime(device.collected_at || '') }}
          </el-descriptions-item>
          <el-descriptions-item label="运行目录" :span="2">
            {{ report.run_dir || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="采集模式">
            {{ report.mode || '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="异常清单" :span="3">
            <div v-if="errorModules.length" class="error-module-list">
              <el-tag
                v-for="name in errorModules"
                :key="name"
                type="danger"
                size="small"
                effect="light"
              >
                {{ name }}
              </el-tag>
            </div>
            <span v-else class="muted">无</span>
          </el-descriptions-item>
        </el-descriptions>
      </el-card>

      <p v-if="tables.length === 0" class="modules-empty">该报告不包含模块数据</p>

      <section v-for="table in tables" :key="table.name" class="module-section">
        <el-card shadow="never">
          <template #header>
            <div class="card-head">
              <div class="card-head-main">
                <span class="card-title">{{ table.name }}</span>
                <el-tag :type="statusMeta(table.status).type" size="small" effect="light">
                  {{ statusMeta(table.status).label }}
                </el-tag>
              </div>
              <span class="muted">共 {{ table.rowCount }} 行</span>
            </div>
          </template>

          <ul v-if="table.warnings.length" class="module-warnings">
            <li v-for="(warning, index) in table.warnings" :key="index">{{ warning }}</li>
          </ul>

          <template v-if="table.groups.length">
            <div v-for="group in table.groups" :key="group.key" class="module-group">
              <div class="group-head">
                <span class="group-title">{{ group.title }}</span>
                <span class="muted">{{ group.rows.length }} 行</span>
              </div>
              <el-table
                :data="group.rows"
                border
                size="small"
                class="module-table"
                :empty-text="`${group.title} 暂无数据`"
              >
                <el-table-column type="expand">
                  <template #default="{ row }">
                    <pre class="raw-json">{{ rowJson(row) }}</pre>
                  </template>
                </el-table-column>
                <el-table-column
                  v-for="field in group.fields"
                  :key="field.key"
                  :label="field.label || field.key"
                  min-width="140"
                  show-overflow-tooltip
                >
                  <template #default="{ row }">{{ cellOf(row, field.key) }}</template>
                </el-table-column>
              </el-table>
            </div>
          </template>
          <p v-else class="module-empty">该模块暂无数据</p>
        </el-card>
      </section>

      <el-collapse class="raw-collapse">
        <el-collapse-item name="raw" title="原始报告 JSON">
          <pre class="raw-json">{{ rawReportJson }}</pre>
        </el-collapse-item>
      </el-collapse>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Download, Refresh } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { fetchReport } from '@/api'
import { ApiError } from '@/api/request'
import type {
  CollectMeasurement,
  CollectModule,
  CollectReport,
  ModuleField,
} from '@/types/api'
import { formatTime } from '@/utils/format'

type TagType = 'success' | 'danger' | 'warning' | 'info'

interface ModuleRow {
  __raw: Record<string, unknown>
  [key: string]: unknown
}

interface ModuleGroup {
  key: string
  title: string
  fields: ModuleField[]
  rows: ModuleRow[]
}

interface ModuleTable {
  name: string
  status: string
  warnings: string[]
  groups: ModuleGroup[]
  rowCount: number
}

interface StatusMeta {
  label: string
  type: TagType
}

const EMPTY = '—'
const SCALAR_GROUP = '__scalar__'
const SCALAR_GROUP_TITLE = '汇总字段'

const STATUS_META: Record<string, StatusMeta> = {
  ok: { label: '正常', type: 'success' },
  partial: { label: '部分', type: 'warning' },
  error: { label: '异常', type: 'danger' },
  missing: { label: '缺失', type: 'warning' },
  limited: { label: '检测受限', type: 'warning' },
  unsupported: { label: '不支持', type: 'info' },
}

const STATUS_RANK: Record<string, number> = {
  error: 0,
  missing: 1,
  unsupported: 1,
  partial: 2,
  limited: 2,
  ok: 3,
}

const route = useRoute()
const router = useRouter()

const machineId = computed(() => {
  const raw = route.params.id
  return typeof raw === 'string' ? raw : ''
})

const report = ref<CollectReport | null>(null)
const schemaData = ref<Record<string, ModuleField[]>>({})
const loading = ref(false)
const error = ref('')
const notFound = ref(false)
const forbidden = ref(false)

let loadSeq = 0

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function statusMeta(status: string): StatusMeta {
  return STATUS_META[status] ?? { label: status || '未知', type: 'info' }
}

function statusRank(status: string): number {
  return STATUS_RANK[status] ?? 2
}

function isRecordObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isMeasurement(value: unknown): value is CollectMeasurement {
  return isRecordObject(value) && 'status' in value && 'value' in value
}

function formatScalar(value: unknown): string {
  if (value === null || value === undefined) return EMPTY
  if (typeof value === 'string') {
    const text = value.replace(/\s+$/, '')
    return text.trim() === '' ? EMPTY : text
  }
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  if (Array.isArray(value)) return value.length > 0 ? JSON.stringify(value) : EMPTY
  if (isRecordObject(value)) {
    return Object.keys(value).length > 0 ? JSON.stringify(value) : EMPTY
  }
  return String(value)
}

/** 与 CLI humanBytes 一致的字节格式化：B/K/M/G/T/P/E，非 B 保留 1 位小数。 */
function humanBytes(value: unknown): string {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return EMPTY
  const units = ['B', 'K', 'M', 'G', 'T', 'P', 'E']
  let n = value
  let i = 0
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i += 1
  }
  return i === 0 ? `${Math.round(n)}${units[i]}` : `${n.toFixed(1)}${units[i]}`
}

function formatMeasurement(value: unknown, format?: string): string {
  if (!isMeasurement(value)) return formatScalar(value)
  if (value.status !== undefined && value.status !== 'ok') return EMPTY
  if (value.value === null || value.value === undefined) return EMPTY
  if (format === 'human_bytes') return humanBytes(value.value)
  const text = formatScalar(value.value)
  if (text === EMPTY) return EMPTY
  const unit = typeof value.unit === 'string' ? value.unit.trim() : ''
  return unit ? `${text} ${unit}` : text
}

/**
 * 解析 schema key 的单个片段：
 * - `key`：data 顶层 Measurement；
 * - `array.field`：data[array][rowIndex][field]；
 * - `array.count`：契约仅约定 `dimms.count` 为合成键（internal/contract/module_schema.go），
 *   记录无 count 字段时用行序（从 1 开始）；其它 `array.count` 缺失时按未解析显示 —。
 */
function lookupPart(
  data: Record<string, unknown>,
  part: string,
  rowIndex: number,
  format?: string,
): string {
  const dot = part.indexOf('.')
  if (dot === -1) return formatMeasurement(data[part], format)
  const arrayName = part.slice(0, dot)
  const field = part.slice(dot + 1)
  const list = data[arrayName]
  if (!Array.isArray(list)) return EMPTY
  const record = list[rowIndex]
  if (!isRecordObject(record)) return EMPTY
  if (arrayName === 'dimms' && field === 'count' && !(field in record)) {
    return String(rowIndex + 1)
  }
  if (!(field in record)) return EMPTY
  return formatMeasurement(record[field], format)
}

/**
 * schema key 可能是 `a.x+b.y` 组合键：每个片段都保留位置并以 / 连接，
 * 缺失片段用 — 占位（与 CLI 的 `cap / -` 对齐）；全部缺失时合并为单个 —。
 */
function resolveCell(
  data: Record<string, unknown>,
  key: string,
  rowIndex: number,
  format?: string,
): string {
  const values = key.split('+').map((part) => lookupPart(data, part, rowIndex, format))
  if (values.length > 1 && values.every((value) => value === EMPTY)) return EMPTY
  return values.join(' / ')
}

/** schema 未覆盖的模块：按 data 结构推导字段（顶层标量 + 数组元素字段并集）。 */
function deriveFields(data: Record<string, unknown>): ModuleField[] {
  const fields: ModuleField[] = []
  const seen = new Set<string>()
  const add = (key: string): void => {
    if (seen.has(key)) return
    seen.add(key)
    fields.push({ key, label: key })
  }
  for (const [key, value] of Object.entries(data)) {
    if (!Array.isArray(value)) {
      add(key)
      continue
    }
    const itemKeys = new Set<string>()
    for (const item of value) {
      if (!isRecordObject(item)) continue
      for (const itemKey of Object.keys(item)) itemKeys.add(itemKey)
    }
    if (itemKeys.size === 0) {
      add(key)
    } else {
      for (const itemKey of itemKeys) add(`${key}.${itemKey}`)
    }
  }
  return fields
}

/** 字段所属分组：`array.field` 归到各自数组根，顶层标量字段归到汇总组。 */
function fieldGroupKey(field: ModuleField): string {
  // schema 组合键的片段来自同一数组根（或都为顶层标量），取首个带根的片段即可。
  for (const part of field.key.split('+')) {
    const dot = part.indexOf('.')
    if (dot > 0) return part.slice(0, dot)
  }
  return SCALAR_GROUP
}

function buildScalarGroup(
  fields: ModuleField[],
  data: Record<string, unknown>,
): ModuleGroup {
  const raw: Record<string, unknown> = {}
  const row: ModuleRow = { __raw: raw }
  for (const field of fields) {
    row[field.key] = resolveCell(data, field.key, 0, field.format)
    for (const part of field.key.split('+')) {
      if (!part.includes('.') && part in data) raw[part] = data[part]
    }
  }
  return { key: SCALAR_GROUP, title: SCALAR_GROUP_TITLE, fields, rows: [row] }
}

function buildArrayGroup(
  root: string,
  fields: ModuleField[],
  data: Record<string, unknown>,
): ModuleGroup {
  const list = Array.isArray(data[root]) ? data[root] : []
  const rows: ModuleRow[] = list.map((item, index) => {
    // 展开行只展示该数组在当前索引的记录，不混入其它数组。
    const row: ModuleRow = { __raw: isRecordObject(item) ? item : {} }
    for (const field of fields) row[field.key] = resolveCell(data, field.key, index, field.format)
    return row
  })
  return { key: root, title: root, fields, rows }
}

/**
 * 按数组根分组渲染：每个数组是一张独立子表格，行只与该数组的记录按索引配对；
 * 顶层标量字段单独汇总为一行。禁止按跨数组 max-length 索引拼行。
 */
function buildGroups(
  fields: ModuleField[],
  data: Record<string, unknown>,
): ModuleGroup[] {
  const grouped = new Map<string, ModuleField[]>()
  for (const field of fields) {
    const key = fieldGroupKey(field)
    const existing = grouped.get(key)
    if (existing) existing.push(field)
    else grouped.set(key, [field])
  }
  const groups: ModuleGroup[] = []
  for (const [key, groupFields] of grouped) {
    groups.push(
      key === SCALAR_GROUP
        ? buildScalarGroup(groupFields, data)
        : buildArrayGroup(key, groupFields, data),
    )
  }
  return groups
}

function buildTable(
  name: string,
  mod: CollectModule | undefined,
  schema: Record<string, ModuleField[]>,
): ModuleTable {
  const data: Record<string, unknown> = mod && isRecordObject(mod.data) ? mod.data : {}
  // 已知模块严格按后端返回的 schema 渲染（即使为空数组也不再从 data 推导）；
  // 仅当后端未返回该模块的 schema（未知/新增模块，键不存在）时才回退到 data 推导列。
  const schemaFields = schema[name]
  const fields = Array.isArray(schemaFields) ? schemaFields : deriveFields(data)
  const groups = buildGroups(fields, data)
  return {
    name,
    status: mod?.status ?? 'missing',
    warnings: Array.isArray(mod?.warnings) ? mod.warnings : [],
    groups,
    rowCount: groups.reduce((sum, group) => sum + group.rows.length, 0),
  }
}

function cellOf(row: ModuleRow, key: string): string {
  const value = row[key]
  return typeof value === 'string' ? value : EMPTY
}

function rowJson(row: ModuleRow): string {
  const raw = row.__raw
  try {
    return JSON.stringify(raw, null, 2)
  } catch {
    return String(raw)
  }
}

const device = computed<NonNullable<CollectReport['device']>>(
  () => report.value?.device ?? {},
)

const moduleCount = computed(() => Object.keys(report.value?.modules ?? {}).length)

const errorModules = computed<string[]>(() =>
  Object.entries(report.value?.modules ?? {})
    .filter(([, mod]) => mod?.status === 'error')
    .map(([name]) => name)
    .sort((a, b) => a.localeCompare(b)),
)

const overallTag = computed<StatusMeta>(() => {
  const mods = Object.values(report.value?.modules ?? {})
  if (mods.length === 0) return { label: '无模块数据', type: 'info' }
  if (errorModules.value.length > 0) {
    return { label: `存在 ${errorModules.value.length} 个异常模块`, type: 'danger' }
  }
  if (mods.every((mod) => mod?.status === 'ok')) {
    return { label: '全部模块正常', type: 'success' }
  }
  return { label: '部分模块未正常采集', type: 'warning' }
})

const tables = computed<ModuleTable[]>(() =>
  Object.entries(report.value?.modules ?? {})
    .map(([name, mod]) => buildTable(name, mod, schemaData.value))
    .sort(
      (a, b) => statusRank(a.status) - statusRank(b.status) || a.name.localeCompare(b.name),
    ),
)

const rawReportJson = computed(() =>
  report.value ? JSON.stringify(report.value, null, 2) : '',
)

async function load(showSpinner: boolean): Promise<void> {
  const id = machineId.value
  if (!id) {
    report.value = null
    schemaData.value = {}
    notFound.value = false
    forbidden.value = false
    error.value = '缺少机器 ID'
    return
  }
  const seq = ++loadSeq
  if (showSpinner) loading.value = true
  error.value = ''
  notFound.value = false
  forbidden.value = false
  try {
    const res = await fetchReport(id, 'collect')
    if (seq !== loadSeq) return
    if (!res || !res.report) throw new Error('采集报告为空')
    report.value = res.report
    schemaData.value = res.schema ?? {}
  } catch (err) {
    if (seq !== loadSeq) return
    if (err instanceof ApiError && (err.status === 404 || err.status === 403)) {
      report.value = null
      schemaData.value = {}
      if (err.status === 404) notFound.value = true
      else forbidden.value = true
      return
    }
    error.value = errorText(err, '采集结果加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function handleDownload(): void {
  const current = report.value
  if (!current) return
  try {
    const blob = new Blob([JSON.stringify(current, null, 2)], {
      type: 'application/json;charset=utf-8',
    })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `collect-report-${machineId.value || 'node'}.json`
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
    ElMessage.success('采集结果 JSON 已开始下载')
  } catch (err) {
    ElMessage.error(errorText(err, '下载采集结果失败'))
  }
}

function goBack(): void {
  if (machineId.value) {
    void router.push({ name: 'node-delivery', params: { id: machineId.value } })
  } else {
    void router.push({ path: '/delivery' })
  }
}

watch(machineId, (id, prev) => {
  if (!id || id === prev) return
  report.value = null
  schemaData.value = {}
  void load(true)
})

onMounted(() => {
  void load(true)
})

onUnmounted(() => {
  loadSeq += 1
})
</script>

<style scoped>
.collect-report-view {
  min-width: 0;
}

.load-error {
  margin-bottom: 16px;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.overview-card {
  margin-bottom: 16px;
}

.card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
}

.card-head-main {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.card-title {
  font-size: 15px;
  font-weight: 600;
  color: var(--ink);
}

.muted {
  font-size: 12px;
  color: var(--muted);
}

.overview-desc :deep(.el-descriptions__label) {
  white-space: nowrap;
}

.error-module-list {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.modules-empty {
  margin: 0 0 16px;
  padding: 16px;
  font-size: 13px;
  color: var(--muted);
  text-align: center;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}

.module-section {
  margin-bottom: 16px;
}

.module-warnings {
  margin: 0 0 12px;
  padding: 8px 12px 8px 28px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--warning);
  background: var(--warning-soft, var(--bg));
  border-radius: var(--radius);
}

.module-empty {
  margin: 0;
  padding: 12px 0;
  font-size: 13px;
  color: var(--muted);
  text-align: center;
}

.module-group + .module-group {
  margin-top: 14px;
}

.group-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
}

.group-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}

.module-table {
  width: 100%;
}

.raw-collapse {
  margin-bottom: 16px;
}

.raw-json {
  max-height: 360px;
  margin: 0;
  padding: 12px;
  overflow: auto;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text);
  word-break: break-word;
  white-space: pre-wrap;
  background: var(--bg);
  border-radius: var(--radius);
}
</style>
