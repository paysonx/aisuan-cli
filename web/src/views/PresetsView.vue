<template>
  <div class="presets-view">
    <PageHeader title="压测档位" subtitle="定义可复用的压测工具组合与时长；同一档位内的工具按顺序串行执行">
      <template #extra>
        <el-button :icon="Refresh" :loading="loading" @click="load(true)">刷新</el-button>
        <el-button
          v-if="appStore.canManagePresets"
          type="primary"
          :icon="Plus"
          @click="openCreate"
        >
          新建档位
        </el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="!appStore.canManagePresets"
      type="info"
      :closable="false"
      show-icon
      title="当前角色仅可查看压测档位；新增、编辑与删除档位需由管理员或审核员操作。"
      class="role-hint"
    />

    <el-alert
      v-if="error"
      type="error"
      :closable="false"
      show-icon
      :title="`压测档位加载失败：${error}`"
      class="load-error"
    >
      <el-button size="small" type="primary" plain :loading="loading" @click="load(true)">
        重试
      </el-button>
    </el-alert>

    <el-skeleton v-if="loading && !loaded" :rows="6" animated />

    <div v-else-if="!presets.length && !error" class="empty-panel">
      <el-empty description="暂无压测档位" :image-size="88">
        <el-button
          v-if="appStore.canManagePresets"
          type="primary"
          :icon="Plus"
          @click="openCreate"
        >
          新建档位
        </el-button>
      </el-empty>
    </div>

    <div v-else class="preset-grid">
      <article v-for="preset in presets" :key="preset.name" class="preset-card">
        <header class="preset-head">
          <div class="preset-title-row">
            <h3 class="preset-name">{{ preset.name }}</h3>
            <el-tag :type="preset.builtin ? 'warning' : 'info'" size="small" effect="light">
              {{ preset.builtin ? '内置' : '自定义' }}
            </el-tag>
          </div>
          <span class="preset-updated">更新于 {{ formatTime(preset.updated_at) }}</span>
        </header>

        <p class="profile-name">
          <span class="field-label">计划名称：</span>
          <span class="mono">{{ preset.profile.name || preset.name }}</span>
        </p>

        <ol class="tool-list">
          <li v-for="(tool, index) in preset.profile.tools" :key="index" class="tool-item">
            <span class="tool-index">{{ index + 1 }}</span>
            <span class="tool-name mono">{{ tool.name }}</span>
            <span class="tool-duration">{{ formatDurationSeconds(tool.duration) }}</span>
            <code v-if="tool.args && tool.args.length" class="tool-args">
              {{ tool.args.join(' ') }}
            </code>
          </li>
        </ol>

        <footer class="preset-foot">
          <span class="preset-count">{{ preset.profile.tools.length }} 个工具（串行）</span>
          <div v-if="appStore.canManagePresets" class="preset-actions">
            <el-button size="small" :icon="EditPen" @click="openEdit(preset)">编辑</el-button>
            <el-tooltip
              v-if="preset.builtin"
              content="内置档位不可删除"
              placement="top"
            >
              <span>
                <el-button size="small" type="danger" plain :icon="Delete" disabled>
                  删除
                </el-button>
              </span>
            </el-tooltip>
            <el-button
              v-else
              size="small"
              type="danger"
              plain
              :icon="Delete"
              :loading="deletingName === preset.name"
              :disabled="deletingName !== null && deletingName !== preset.name"
              @click="handleDelete(preset)"
            >
              删除
            </el-button>
          </div>
          <span v-else class="preset-readonly">只读查看</span>
        </footer>
      </article>
    </div>

    <el-dialog
      v-model="dialogVisible"
      :title="dialogMode === 'create' ? '新建压测档位' : `编辑档位：${editingName}`"
      width="680px"
      :close-on-click-modal="false"
      :close-on-press-escape="!submitting"
      @closed="handleDialogClosed"
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="formRules"
        label-position="top"
        @submit.prevent
      >
        <el-form-item label="档位名称" prop="name">
          <el-input
            v-model="form.name"
            :disabled="dialogMode === 'edit'"
            maxlength="64"
            show-word-limit
            placeholder="如 gpu-burn-check"
            autocomplete="off"
          />
          <p class="field-help">
            {{
              dialogMode === 'create'
                ? '仅支持字母、数字、点、下划线与连字符（1-64 位）。'
                : '档位名称创建后不可修改。'
            }}
          </p>
        </el-form-item>

        <el-form-item label="计划名称" prop="profileName">
          <el-input
            v-model="form.profileName"
            maxlength="64"
            placeholder="留空则使用档位名称"
            autocomplete="off"
          />
        </el-form-item>

        <div class="tools-head">
          <div>
            <span class="tools-title">工具组合</span>
            <span class="tools-sub">工具按列表顺序串行执行，至少保留一个工具。</span>
          </div>
          <el-button size="small" :icon="Plus" @click="addTool">添加工具</el-button>
        </div>

        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>

        <ul class="tool-editor">
          <li v-for="(tool, index) in form.tools" :key="tool.key" class="tool-row">
            <span class="tool-row-index">{{ index + 1 }}</span>
            <el-select
              v-model="tool.name"
              class="tool-select"
              placeholder="选择工具"
              :aria-label="`第 ${index + 1} 个工具`"
            >
              <el-option
                v-for="option in TOOL_OPTIONS"
                :key="option"
                :label="option"
                :value="option"
              />
            </el-select>
            <div class="tool-duration-field">
              <el-input-number
                v-model="tool.duration"
                :min="0"
                :step="60"
                :precision="0"
                controls-position="right"
                class="duration-input"
                :aria-label="`${tool.name} 时长（秒）`"
              />
              <span class="duration-unit">秒</span>
            </div>
            <el-input
              v-model="tool.argsText"
              class="tool-args-input"
              placeholder="参数（空格分隔，可选）"
              :aria-label="`${tool.name} 参数`"
            />
            <el-button
              type="danger"
              link
              :icon="Delete"
              :disabled="form.tools.length <= 1"
              :aria-label="`移除第 ${index + 1} 个工具`"
              @click="removeTool(index)"
            />
          </li>
        </ul>
        <p class="field-help">
          时长填 0 表示使用该工具的默认时长；参数会原样传入（如 dcgm 填 4）。
        </p>
      </el-form>

      <template #footer>
        <el-button :disabled="submitting" @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitForm">
          {{ dialogMode === 'create' ? '创建档位' : '保存修改' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import { Delete, EditPen, Plus, Refresh } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { createPreset, deletePreset, fetchPresets, updatePreset } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { StressPreset, StressTool } from '@/types/api'
import { formatDurationSeconds } from '@/utils/delivery'
import { formatTime } from '@/utils/format'

const TOOL_OPTIONS = ['gpuburn', 'nvbandwidth', 'dcgm', 'nccl-test', 'fieldiag']
const NAME_PATTERN = /^[A-Za-z0-9._-]{1,64}$/

interface ToolDraft {
  key: number
  name: string
  duration: number
  argsText: string
}

const appStore = useAppStore()

const presets = ref<StressPreset[]>([])
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const deletingName = ref<string | null>(null)

const dialogVisible = ref(false)
const dialogMode = ref<'create' | 'edit'>('create')
const editingName = ref('')
const submitting = ref(false)
const formRef = ref<FormInstance>()
const formError = ref('')

const form = reactive<{
  name: string
  profileName: string
  tools: ToolDraft[]
}>({
  name: '',
  profileName: '',
  tools: [],
})

let nextToolKey = 1
let loadSeq = 0

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function makeTool(name = 'gpuburn', duration = 0, args?: string[]): ToolDraft {
  return {
    key: nextToolKey++,
    name,
    duration,
    argsText: args?.join(' ') ?? '',
  }
}

const formRules: FormRules = {
  name: [
    { required: true, message: '请输入档位名称', trigger: 'blur' },
    {
      pattern: NAME_PATTERN,
      message: '仅支持字母、数字、点、下划线与连字符（1-64 位）',
      trigger: 'blur',
    },
    {
      validator: (_rule, value, callback) => {
        const name = String(value ?? '').trim()
        if (
          dialogMode.value === 'create' &&
          name !== '' &&
          presets.value.some((preset) => preset.name === name)
        ) {
          callback(new Error('档位名称已存在'))
          return
        }
        callback()
      },
      trigger: 'blur',
    },
  ],
}

async function load(showSpinner = false): Promise<void> {
  const seq = ++loadSeq
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    const res = await fetchPresets()
    if (seq !== loadSeq) return
    presets.value = res.presets
    loaded.value = true
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function resetForm(next: { name: string; profileName: string; tools: ToolDraft[] }): void {
  form.name = next.name
  form.profileName = next.profileName
  form.tools = next.tools
  formError.value = ''
}

function openCreate(): void {
  if (!appStore.canManagePresets) return
  dialogMode.value = 'create'
  editingName.value = ''
  resetForm({
    name: '',
    profileName: '',
    tools: [makeTool('gpuburn', 0)],
  })
  dialogVisible.value = true
}

function openEdit(preset: StressPreset): void {
  if (!appStore.canManagePresets) return
  dialogMode.value = 'edit'
  editingName.value = preset.name
  resetForm({
    name: preset.name,
    profileName: preset.profile.name,
    tools: preset.profile.tools.map((tool) =>
      makeTool(tool.name, tool.duration ?? 0, tool.args),
    ),
  })
  dialogVisible.value = true
}

function handleDialogClosed(): void {
  formRef.value?.clearValidate()
  formError.value = ''
}

function addTool(): void {
  form.tools.push(makeTool('gpuburn', 0))
}

function removeTool(index: number): void {
  if (form.tools.length <= 1) return
  form.tools.splice(index, 1)
}

function validateTools(): string {
  if (!form.tools.length) return '至少添加一个压测工具'
  for (const [index, tool] of form.tools.entries()) {
    if (!tool.name) return `请为第 ${index + 1} 个工具选择工具类型`
    if (!TOOL_OPTIONS.includes(tool.name)) return `第 ${index + 1} 个工具不受支持`
    if (!Number.isFinite(tool.duration) || tool.duration < 0 || !Number.isInteger(tool.duration)) {
      return `第 ${index + 1} 个工具的时长必须为非负整数秒`
    }
  }
  return ''
}

function toStressTool(tool: ToolDraft): StressTool {
  const args = tool.argsText.trim().split(/\s+/).filter(Boolean)
  const result: StressTool = {
    name: tool.name,
    duration: tool.duration > 0 ? tool.duration : 0,
  }
  if (args.length) result.args = args
  return result
}

async function submitForm(): Promise<void> {
  if (!appStore.canManagePresets || submitting.value) return
  const instance = formRef.value
  if (!instance) return

  let valid = true
  try {
    valid = await instance.validate()
  } catch {
    valid = false
  }
  if (!valid) return

  const toolsError = validateTools()
  if (toolsError) {
    formError.value = toolsError
    return
  }
  formError.value = ''

  const profileName = form.profileName.trim()
  const profile = {
    name: profileName || (dialogMode.value === 'create' ? form.name.trim() : editingName.value),
    tools: form.tools.map(toStressTool),
  }

  submitting.value = true
  try {
    if (dialogMode.value === 'create') {
      await createPreset({ name: form.name.trim(), profile })
      ElMessage.success('档位已创建')
    } else {
      await updatePreset(editingName.value, { profile })
      ElMessage.success('档位已更新')
    }
    dialogVisible.value = false
    await load(false)
  } catch (err) {
    formError.value = errorText(err, '保存档位失败')
  } finally {
    submitting.value = false
  }
}

async function handleDelete(preset: StressPreset): Promise<void> {
  if (!appStore.canManagePresets || preset.builtin || deletingName.value !== null) return
  try {
    await ElMessageBox.confirm(
      `确定删除压测档位「${preset.name}」吗？删除后不可恢复。`,
      '删除压测档位',
      {
        type: 'warning',
        confirmButtonText: '删除',
        cancelButtonText: '取消',
      },
    )
  } catch {
    return
  }
  deletingName.value = preset.name
  try {
    await deletePreset(preset.name)
    ElMessage.success(`档位「${preset.name}」已删除`)
    await load(false)
  } catch (err) {
    ElMessage.error(errorText(err, '删除档位失败'))
  } finally {
    deletingName.value = null
  }
}

watch(
  () => form.tools,
  () => {
    if (formError.value) formError.value = ''
  },
  { deep: true },
)

watch(dialogVisible, (visible) => {
  if (visible) {
    formError.value = ''
    void formRef.value?.clearValidate()
  }
})

onMounted(() => {
  void load(true)
})
</script>

<style scoped>
.presets-view {
  min-width: 0;
}

.role-hint,
.load-error {
  margin-bottom: 16px;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.empty-panel {
  padding: 24px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.preset-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(340px, 1fr));
  gap: 16px;
}

.preset-card {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  padding: 16px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.preset-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 12px;
}

.preset-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.preset-name {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  color: var(--ink);
  word-break: break-all;
}

.preset-updated {
  font-size: 12px;
  color: var(--muted);
}

.profile-name {
  margin: 0;
  font-size: 13px;
  color: var(--text);
  word-break: break-word;
}

.field-label {
  color: var(--muted);
}

.tool-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0;
  margin: 0;
  list-style: none;
}

.tool-item {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 6px 8px;
  font-size: 12px;
  background: var(--bg);
  border-radius: var(--radius);
}

.tool-index {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  font-size: 11px;
  font-weight: 600;
  color: #fff;
  background: var(--ink);
  border-radius: 50%;
}

.tool-name {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink);
}

.tool-duration {
  color: var(--muted);
}

.tool-args {
  padding: 1px 6px;
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text);
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 4px;
  word-break: break-all;
}

.preset-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 10px;
  margin-top: auto;
  border-top: 1px solid var(--border);
}

.preset-count,
.preset-readonly {
  font-size: 12px;
  color: var(--muted);
}

.preset-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.field-help {
  width: 100%;
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted);
}

.tools-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}

.tools-title {
  display: block;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
}

.tools-sub {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: var(--muted);
}

.form-error {
  margin: 0 0 10px;
  padding: 8px 10px;
  font-size: 13px;
  line-height: 1.5;
  color: var(--danger);
  background: var(--danger-soft, #fef2f2);
  border: 1px solid var(--danger);
  border-radius: var(--radius);
}

.tool-editor {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 0;
  margin: 0;
  list-style: none;
}

.tool-row {
  display: grid;
  grid-template-columns: 22px minmax(110px, 1fr) 150px minmax(120px, 1.2fr) 28px;
  align-items: center;
  gap: 8px;
}

.tool-row-index {
  font-size: 12px;
  font-weight: 600;
  color: var(--muted);
  text-align: center;
}

.tool-select {
  width: 100%;
}

.tool-duration-field {
  display: flex;
  align-items: center;
  gap: 4px;
}

.duration-input {
  width: 110px;
}

.duration-unit {
  font-size: 12px;
  color: var(--muted);
}

.tool-args-input {
  width: 100%;
}

@media (max-width: 720px) {
  .tool-row {
    grid-template-columns: 22px minmax(0, 1fr) 28px;
  }

  .tool-duration-field,
  .tool-args-input {
    grid-column: 2 / 3;
  }
}
</style>
