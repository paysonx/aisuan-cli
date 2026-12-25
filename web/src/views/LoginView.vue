<template>
  <div class="login-page">
    <div class="login-card">
      <section class="login-brand">
        <img src="/logo.svg" alt="AISUAN" class="brand-logo" />
        <h1 class="brand-title">AISUAN</h1>
        <p class="brand-sub">交付服务器验收平台</p>
        <ul class="brand-points">
          <li><el-icon><CircleCheck /></el-icon>节点接入与 SSH 凭据托管</li>
          <li><el-icon><CircleCheck /></el-icon>预检查 → 压测 → 二次采集 → 人工复核</li>
          <li><el-icon><CircleCheck /></el-icon>任务追踪、报告归档与审计留痕</li>
        </ul>
        <p class="brand-foot">v0.1.0 · Powered by Go</p>
      </section>

      <section class="login-form-panel">
        <header class="form-head">
          <h2 class="form-title">登录控制台</h2>
          <p class="form-sub">请使用平台账号登录，不同角色拥有不同操作权限</p>
        </header>

        <el-alert
          v-if="error"
          type="error"
          :closable="false"
          show-icon
          :title="error"
          class="login-alert"
        />

        <el-form
          ref="formRef"
          :model="form"
          :rules="rules"
          label-position="top"
          class="login-form"
          @submit.prevent="handleSubmit"
        >
          <el-form-item label="用户名" prop="username">
            <el-input
              v-model="form.username"
              size="large"
              placeholder="请输入用户名"
              clearable
              autocomplete="username"
              :prefix-icon="User"
              aria-label="用户名"
            />
          </el-form-item>

          <el-form-item label="密码" prop="password">
            <el-input
              v-model="form.password"
              size="large"
              type="password"
              show-password
              placeholder="请输入密码"
              autocomplete="current-password"
              :prefix-icon="Lock"
              aria-label="密码"
              @keyup.enter="handleSubmit"
            />
          </el-form-item>

          <el-button
            type="primary"
            size="large"
            native-type="submit"
            class="submit-btn"
            :loading="submitting"
          >
            {{ submitting ? '登录中…' : '登录' }}
          </el-button>
        </el-form>

        <el-alert
          type="info"
          :closable="false"
          show-icon
          title="首次使用默认管理员账号：admin / admin123，登录后请前往「账号管理」修改密码或创建业务账号。"
          class="demo-hint"
        />
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import { CircleCheck, Lock, User } from '@element-plus/icons-vue'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'

const router = useRouter()
const route = useRoute()
const appStore = useAppStore()

const formRef = ref<FormInstance>()
const submitting = ref(false)
const error = ref('')

const form = reactive({
  username: '',
  password: '',
})

const rules: FormRules = {
  username: [
    {
      validator: (_rule, value: string, callback) => {
        if (typeof value !== 'string' || value.trim() === '') {
          callback(new Error('请输入用户名'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
  password: [
    {
      validator: (_rule, value: string, callback) => {
        if (typeof value !== 'string' || value === '') {
          callback(new Error('请输入密码'))
        } else {
          callback()
        }
      },
      trigger: 'blur',
    },
  ],
}

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function resolveRedirect(): string {
  const raw = route.query.redirect
  const redirect = typeof raw === 'string' ? raw : ''
  if (redirect.startsWith('/') && !redirect.startsWith('//') && redirect !== '/login') {
    return redirect
  }
  return '/dashboard'
}

async function handleSubmit(): Promise<void> {
  if (submitting.value) return
  const formEl = formRef.value
  if (!formEl) return
  try {
    await formEl.validate()
  } catch {
    return
  }
  error.value = ''
  submitting.value = true
  try {
    const res = await appStore.login(form.username.trim(), form.password)
    ElMessage.success(`欢迎回来，${res.username}`)
    await router.replace(resolveRedirect())
  } catch (err) {
    error.value = errorText(err, '登录失败，请检查用户名或密码')
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.login-page {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 24px;
  background:
    radial-gradient(circle at 15% 20%, rgba(118, 185, 0, 0.18), transparent 42%),
    radial-gradient(circle at 85% 80%, rgba(255, 107, 44, 0.1), transparent 40%),
    var(--bg);
}

.login-card {
  display: flex;
  width: 920px;
  max-width: 100%;
  min-height: 520px;
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 8px;
  box-shadow: 0 18px 50px rgba(17, 27, 46, 0.12);
}

.login-brand {
  display: flex;
  flex: 0 0 42%;
  flex-direction: column;
  padding: 40px 36px;
  color: #cbd5e1;
  background:
    linear-gradient(160deg, rgba(118, 185, 0, 0.2), transparent 55%),
    var(--sidebar);
}

.brand-logo {
  width: 44px;
  height: 44px;
}

.brand-title {
  margin-top: 18px;
  font-size: 28px;
  font-weight: 700;
  letter-spacing: 0.08em;
  color: #fff;
}

.brand-sub {
  margin-top: 4px;
  font-size: 14px;
  color: #9aa4b2;
}

.brand-points {
  display: flex;
  flex-direction: column;
  gap: 14px;
  margin-top: 40px;
  font-size: 13px;
  color: #cbd5e1;
}

.brand-points li {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  line-height: 1.5;
}

.brand-points .el-icon {
  flex-shrink: 0;
  margin-top: 2px;
  color: var(--brand);
}

.brand-foot {
  margin-top: auto;
  padding-top: 24px;
  font-size: 11px;
  color: #6b7280;
}

.login-form-panel {
  display: flex;
  flex: 1;
  flex-direction: column;
  justify-content: center;
  padding: 40px 44px;
}

.form-title {
  margin: 0;
  font-size: 22px;
  font-weight: 600;
  color: var(--ink);
}

.form-sub {
  margin: 8px 0 0;
  font-size: 13px;
  color: var(--muted);
}

.login-alert {
  margin-top: 16px;
  margin-bottom: 4px;
}

.login-form {
  margin-top: 20px;
}

.login-form :deep(.el-form-item) {
  margin-bottom: 18px;
}

.login-form :deep(.el-form-item__label) {
  padding-bottom: 4px;
  font-weight: 500;
  color: var(--text);
}

.submit-btn {
  width: 100%;
  margin-top: 4px;
  letter-spacing: 0.1em;
}

.demo-hint {
  margin-top: 20px;
}

.demo-hint :deep(.el-alert__title) {
  font-size: 12px;
  line-height: 1.6;
  white-space: normal;
  word-break: break-word;
}

@media (max-width: 760px) {
  .login-card {
    flex-direction: column;
    min-height: 0;
  }

  .login-brand {
    flex: none;
    padding: 24px 28px;
  }

  .brand-points,
  .brand-foot {
    display: none;
  }

  .brand-title {
    margin-top: 8px;
    font-size: 22px;
  }

  .login-form-panel {
    padding: 28px 24px;
  }
}
</style>
