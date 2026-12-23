<template>
  <div class="settings-view">
    <PageHeader title="系统设置" />

    <div class="settings-grid">
      <section class="settings-card" aria-labelledby="editable-config-title">
        <header class="card-header">
          <h3 id="editable-config-title" class="card-title">可编辑配置</h3>
          <p class="card-subtitle">保存后立即生效并持久化。</p>
        </header>

        <el-form
          ref="formRef"
          :model="form"
          :rules="rules"
          label-position="top"
          class="settings-form"
          @submit.prevent="handleSave"
        >
          <el-form-item label="在线判定窗口（秒）" prop="online_window_s">
            <el-input
              v-model="form.online_window_s"
              placeholder="90"
              inputmode="numeric"
              aria-label="在线判定窗口（秒）"
              :disabled="loading || saving"
            />
            <p class="field-hint">在线判定窗口（秒），范围 10–604800（最长 7 天）。心跳距今不超过该值视为在线；默认 90 秒。演示时可调大以冻结种子节点在线状态。</p>
          </el-form-item>

          <el-form-item label="执行超时（秒）" prop="exec_timeout_s">
            <el-input
              v-model="form.exec_timeout_s"
              placeholder="60"
              inputmode="numeric"
              aria-label="执行超时（秒）"
              :disabled="loading || saving"
            />
            <p class="field-hint">单次 SSH 重跑命令的超时（秒），范围 5–3600。</p>
          </el-form-item>

          <div class="form-actions">
            <el-button
              type="primary"
              native-type="submit"
              :loading="saving"
              :disabled="saving || loading"
            >
              保存
            </el-button>
            <el-button :disabled="saving || loading || !appStore.config" @click="handleReset">
              重置
            </el-button>
          </div>
        </el-form>
      </section>

      <section class="settings-card" aria-labelledby="runtime-info-title">
        <header class="card-header">
          <h3 id="runtime-info-title" class="card-title">运行信息</h3>
          <p class="card-subtitle">只读，来自当前服务运行状态。</p>
        </header>

        <el-alert
          v-if="error"
          type="error"
          :closable="false"
          show-icon
          :title="`配置加载失败：${error}`"
          class="load-error"
        >
          <el-button
            size="small"
            type="primary"
            plain
            :loading="loading"
            :disabled="loading || saving"
            @click="load"
          >
            重试
          </el-button>
        </el-alert>

        <el-descriptions v-else :column="1" border class="runtime-desc" v-loading="loading">
          <el-descriptions-item label="监听地址">
            <span class="mono">{{ config?.listen || '—' }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="数据目录">
            <span class="mono data-dir">{{ config?.data_dir || '—' }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="服务版本">
            <span class="mono">{{ config?.version || '—' }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="运行时长">
            {{ uidata ? formatUptime(uidata.uptime_s) : '—' }}
          </el-descriptions-item>
          <el-descriptions-item label="服务器时间">
            {{ config ? formatTime(config.server_time) : '—' }}
          </el-descriptions-item>
        </el-descriptions>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import PageHeader from '@/components/PageHeader.vue'
import { fetchConfig, updateConfig } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { ConfigView } from '@/types/api'
import { formatTime, formatUptime } from '@/utils/format'

const ONLINE_WINDOW_MIN = 10
const ONLINE_WINDOW_MAX = 604800
const EXEC_TIMEOUT_MIN = 5
const EXEC_TIMEOUT_MAX = 3600

const appStore = useAppStore()
const config = computed(() => appStore.config)

const uidata = ref<ConfigView | null>(null)
const loading = ref(false)
const error = ref('')

const formRef = ref<FormInstance>()
const form = reactive({
  online_window_s: '',
  exec_timeout_s: '',
})
const saving = ref(false)

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

/** 严格解析十进制整数（拒绝小数、科学计数法、尾随字符与空串）。 */
function parseInteger(value: unknown): number | null {
  if (typeof value !== 'string') return null
  const trimmed = value.trim()
  if (!/^-?\d+$/.test(trimmed)) return null
  const n = Number(trimmed)
  return Number.isSafeInteger(n) ? n : null
}

const rules: FormRules = {
  online_window_s: [
    {
      validator: (_rule, value: unknown, callback) => {
        const n = parseInteger(value)
        if (n === null || n < ONLINE_WINDOW_MIN || n > ONLINE_WINDOW_MAX) {
          callback(new Error('在线判定窗口必须是 10–604800 之间的整数（秒）'))
        } else {
          callback()
        }
      },
      trigger: ['blur', 'change'],
    },
  ],
  exec_timeout_s: [
    {
      validator: (_rule, value: unknown, callback) => {
        const n = parseInteger(value)
        if (n === null || n < EXEC_TIMEOUT_MIN || n > EXEC_TIMEOUT_MAX) {
          callback(new Error('执行超时必须是 5–3600 之间的整数（秒）'))
        } else {
          callback()
        }
      },
      trigger: ['blur', 'change'],
    },
  ],
}

function fillForm(cfg: ConfigView): void {
  form.online_window_s = String(cfg.online_window_s)
  form.exec_timeout_s = String(cfg.exec_timeout_s)
}

let loadSeq = 0

async function load(): Promise<void> {
  if (saving.value) return
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  try {
    const cfg = await fetchConfig()
    if (seq !== loadSeq || saving.value) return
    uidata.value = cfg
    appStore.config = cfg
    fillForm(cfg)
    formRef.value?.clearValidate()
  } catch (err) {
    if (seq !== loadSeq || saving.value) return
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function handleSave(): Promise<void> {
  if (!formRef.value || saving.value || loading.value) return
  try {
    await formRef.value.validate()
  } catch {
    return
  }
  if (saving.value || loading.value) return

  saving.value = true
  // 使仍在途的加载失效，避免旧配置在保存期间或保存后回填覆盖表单。
  loadSeq += 1
  loading.value = false
  try {
    const saved = await updateConfig({
      online_window_s: Number(form.online_window_s),
      exec_timeout_s: Number(form.exec_timeout_s),
    })
    error.value = ''
    uidata.value = saved
    appStore.config = saved
    fillForm(saved)
    formRef.value?.clearValidate()
    ElMessage.success('设置已保存并生效')
    try {
      await appStore.loadConfig()
      if (appStore.config) {
        error.value = ''
        uidata.value = appStore.config
      }
    } catch {
      // 保存已成功；重新拉取配置失败时保留返回值展示
    }
  } catch (err) {
    ElMessage.error(errorText(err, '保存失败，请稍后重试'))
  } finally {
    saving.value = false
  }
}

function handleReset(): void {
  if (appStore.config) {
    fillForm(appStore.config)
  }
  formRef.value?.clearValidate()
}

onMounted(() => {
  void load()
})

onUnmounted(() => {
  loadSeq += 1
})
</script>

<style scoped>
.settings-view {
  min-width: 0;
}

.settings-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

@media (max-width: 1000px) {
  .settings-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

.settings-card {
  min-width: 0;
  padding: 16px 20px 20px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.card-header {
  margin-bottom: 16px;
}

.card-title {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--ink);
}

.card-subtitle {
  margin-top: 4px;
  font-size: 12px;
  color: var(--muted);
}

.settings-form :deep(.el-form-item) {
  margin-bottom: 18px;
}

.settings-form :deep(.el-form-item__label) {
  font-weight: 500;
  color: var(--text);
}

.field-hint {
  width: 100%;
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--muted);
}

.form-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-top: 4px;
}

.load-error {
  margin-bottom: 0;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.runtime-desc {
  width: 100%;
}

.runtime-desc :deep(.el-descriptions__label) {
  width: 112px;
  color: var(--muted);
}

.runtime-desc :deep(.el-descriptions__content) {
  color: var(--text);
  word-break: break-all;
}

.data-dir {
  word-break: break-all;
}
</style>
