<template>
  <div class="users-view">
    <PageHeader title="账号管理" subtitle="创建与维护登录账号；角色决定可见范围与可执行的操作">
      <template #extra>
        <el-button
          v-if="appStore.isAdmin"
          :icon="Refresh"
          :loading="loading"
          @click="load(true)"
        >
          刷新
        </el-button>
      </template>
    </PageHeader>

    <el-alert
      v-if="!appStore.isAdmin"
      type="warning"
      :closable="false"
      show-icon
      title="账号管理仅管理员可查看与操作。"
    />

    <template v-else>
      <el-alert
        v-if="error"
        type="error"
        :closable="false"
        show-icon
        :title="`账号列表加载失败：${error}`"
        class="load-error"
      >
        <el-button size="small" type="primary" plain :loading="loading" @click="load(true)">
          重试
        </el-button>
      </el-alert>

      <section class="toolbar">
        <div class="toolbar-left">
          <el-input
            v-model="keyword"
            class="search-input"
            placeholder="搜索用户名"
            clearable
            :prefix-icon="Search"
          />
          <span class="summary">
            共 {{ users.length }} 个账号，其中管理员 {{ adminCount }} 个
          </span>
        </div>
        <el-button type="primary" :icon="Plus" @click="openCreate">新建账号</el-button>
      </section>

      <section class="table-panel">
        <el-table
          v-loading="loading && !loaded"
          :data="filteredUsers"
          row-key="id"
          border
          stripe
          class="users-table"
        >
          <template #empty>
            <el-empty
              :description="keyword.trim() ? '没有匹配的账号' : '暂无账号'"
              :image-size="68"
            />
          </template>

          <el-table-column label="ID" width="76">
            <template #default="{ row }">
              <span class="mono id-text">#{{ row.id }}</span>
            </template>
          </el-table-column>

          <el-table-column label="用户名" min-width="200">
            <template #default="{ row }">
              <div class="user-cell">
                <span class="user-avatar">{{ avatarText(row.username) }}</span>
                <span class="username">{{ row.username }}</span>
                <el-tag v-if="isSelf(row)" size="small" type="primary" effect="plain">
                  当前登录
                </el-tag>
              </div>
            </template>
          </el-table-column>

          <el-table-column label="角色" min-width="130">
            <template #default="{ row }">
              <el-tag :type="roleTagType(row.role)" size="small" effect="light">
                {{ roleLabel(row.role) }}
              </el-tag>
            </template>
          </el-table-column>

          <el-table-column label="角色说明" min-width="230">
            <template #default="{ row }">
              <span class="role-desc">{{ roleDescription(row.role) }}</span>
            </template>
          </el-table-column>

          <el-table-column label="创建时间" width="172">
            <template #default="{ row }">
              <span class="time-text">{{ formatTime(row.created_at) }}</span>
            </template>
          </el-table-column>

          <el-table-column label="操作" width="170" fixed="right">
            <template #default="{ row }">
              <el-button link type="primary" :icon="EditPen" @click="openEdit(row)">
                编辑
              </el-button>
              <el-tooltip
                v-if="deleteBlockedReason(row)"
                :content="deleteBlockedReason(row)"
                placement="top"
              >
                <span class="delete-wrap">
                  <el-button link type="danger" :icon="Delete" disabled>删除</el-button>
                </span>
              </el-tooltip>
              <el-button
                v-else
                link
                type="danger"
                :icon="Delete"
                :loading="deletingId === row.id"
                @click="handleDelete(row)"
              >
                删除
              </el-button>
            </template>
          </el-table-column>
        </el-table>

        <footer class="table-foot">
          <span>账号角色变更后，用户下次登录或刷新会话时生效</span>
          <span>当前登录账号不可删除，最后一名管理员不可删除</span>
        </footer>
      </section>

      <el-dialog
        v-model="dialogVisible"
        :title="dialogMode === 'create' ? '新建账号' : '编辑账号'"
        width="520px"
        :close-on-click-modal="false"
        :close-on-press-escape="!submitting"
        :show-close="!submitting"
        destroy-on-close
        class="user-dialog"
        @closed="handleDialogClosed"
      >
        <el-form label-position="top" class="user-form" @submit.prevent="handleSubmit">
          <el-alert
            v-if="formError"
            type="error"
            :closable="false"
            show-icon
            :title="formError"
            class="form-error"
          />

          <el-form-item label="用户名" required>
            <el-input
              v-if="dialogMode === 'create'"
              v-model="form.username"
              placeholder="1-64 位，字母、数字、点、下划线或连字符"
              maxlength="64"
              autocomplete="off"
              autofocus
              @input="formError = ''"
            />
            <el-input
              v-else
              :model-value="editing?.username ?? ''"
              disabled
              class="readonly-input"
            />
          </el-form-item>

          <el-form-item label="角色" required>
            <el-select
              v-model="form.role"
              class="role-select"
              :disabled="dialogMode === 'edit' && isSelf(editing)"
            >
              <el-option
                v-for="option in ROLE_OPTIONS"
                :key="option.value"
                :label="option.label"
                :value="option.value"
              >
                <div class="role-option">
                  <span class="role-option-label">{{ option.label }}</span>
                  <span class="role-option-desc">{{ option.description }}</span>
                </div>
              </el-option>
            </el-select>
            <p v-if="dialogMode === 'edit' && isSelf(editing)" class="field-hint">
              不可修改当前登录管理员自己的角色。
            </p>
            <p v-else class="field-hint">{{ roleDescription(form.role) }}</p>
          </el-form-item>

          <el-form-item :label="dialogMode === 'create' ? '密码' : '重置密码'" :required="dialogMode === 'create'">
            <el-input
              v-model="form.password"
              type="password"
              show-password
              autocomplete="new-password"
              :placeholder="dialogMode === 'create' ? '请输入密码' : '留空表示不修改密码'"
              maxlength="72"
              @input="formError = ''"
            />
            <p class="field-hint">
              {{
                dialogMode === 'create'
                  ? '密码长度不超过 72 字节（UTF-8）。'
                  : '填写后将为该账号设置新密码；留空则保持原密码不变。'
              }}
            </p>
          </el-form-item>
        </el-form>

        <template #footer>
          <div class="dialog-footer">
            <el-button :disabled="submitting" @click="dialogVisible = false">取消</el-button>
            <el-button type="primary" :loading="submitting" @click="handleSubmit">
              {{ dialogMode === 'create' ? '创建账号' : '保存修改' }}
            </el-button>
          </div>
        </template>
      </el-dialog>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, EditPen, Plus, Refresh, Search } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { createUser, deleteUser, fetchUsers, updateUser } from '@/api'
import { ApiError } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { Role, UpdateUserRequest, User } from '@/types/api'
import { formatTime } from '@/utils/format'
import { ROLE_LABELS, ROLE_OPTIONS, ROLE_TAG_TYPES, roleLabel } from '@/utils/permissions'

const USERNAME_RE = /^[A-Za-z0-9._-]{1,64}$/

const appStore = useAppStore()

const users = ref<User[]>([])
const loading = ref(false)
const loaded = ref(false)
const error = ref('')
const keyword = ref('')
const deletingId = ref<number | null>(null)

const dialogVisible = ref(false)
const dialogMode = ref<'create' | 'edit'>('create')
const editing = ref<User | null>(null)
const submitting = ref(false)
const formError = ref('')
const form = reactive<{ username: string; password: string; role: Role }>({
  username: '',
  password: '',
  role: 'viewer',
})

const adminCount = computed(() => users.value.filter((u) => u.role === 'admin').length)

const filteredUsers = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return users.value
  return users.value.filter(
    (u) => u.username.toLowerCase().includes(kw) || roleLabel(u.role).toLowerCase().includes(kw),
  )
})

function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return err.message
  if (err instanceof Error && err.message) return err.message
  return fallback
}

function isSelf(user: Pick<User, 'username'> | null | undefined): boolean {
  return !!user && user.username === appStore.username
}

function isLastAdmin(user: User): boolean {
  return user.role === 'admin' && adminCount.value <= 1
}

function deleteBlockedReason(user: User): string {
  if (isSelf(user)) return '不能删除当前登录的账号'
  if (isLastAdmin(user)) return '不能删除最后一名管理员'
  return ''
}

function roleDescription(role: Role): string {
  return ROLE_OPTIONS.find((option) => option.value === role)?.description ?? ROLE_LABELS[role] ?? role
}

function roleTagType(role: Role): 'success' | 'info' | 'warning' | 'danger' {
  return ROLE_TAG_TYPES[role] ?? 'info'
}

function avatarText(username: string): string {
  const trimmed = (username || '').trim()
  return (trimmed.charAt(0) || '?').toUpperCase()
}

async function load(showSpinner = false): Promise<void> {
  if (!appStore.isAdmin) return
  if (showSpinner) loading.value = true
  error.value = ''
  try {
    const res = await fetchUsers()
    users.value = res.users
    loaded.value = true
  } catch (err) {
    error.value = errorText(err, '加载失败，请稍后重试')
  } finally {
    loading.value = false
  }
}

function resetForm(): void {
  form.username = ''
  form.password = ''
  form.role = 'viewer'
  formError.value = ''
  editing.value = null
}

function openCreate(): void {
  resetForm()
  dialogMode.value = 'create'
  dialogVisible.value = true
}

function openEdit(user: User): void {
  resetForm()
  dialogMode.value = 'edit'
  editing.value = user
  form.role = user.role
  dialogVisible.value = true
}

function handleDialogClosed(): void {
  if (submitting.value) return
  resetForm()
}

function validate(): string {
  if (dialogMode.value === 'create') {
    const username = form.username.trim()
    if (!username) return '请输入用户名'
    if (!USERNAME_RE.test(username)) {
      return '用户名仅支持字母、数字、点、下划线与连字符（1-64 位）'
    }
    if (!form.password) return '请输入密码'
    if (new TextEncoder().encode(form.password).length > 72) {
      return '密码长度不能超过 72 字节（UTF-8）'
    }
    if (users.value.some((u) => u.username === username)) {
      return `用户名已存在：${username}`
    }
    if (!form.role) return '请选择角色'
    return ''
  }

  const target = editing.value
  if (!target) return '未找到要编辑的账号'
  if (isSelf(target) && form.role !== target.role) {
    return '不可修改当前登录管理员自己的角色'
  }
  if (form.password && new TextEncoder().encode(form.password).length > 72) {
    return '密码长度不能超过 72 字节（UTF-8）'
  }
  if (form.role === target.role && !form.password) {
    return '未做任何修改'
  }
  if (isLastAdmin(target) && form.role !== 'admin') {
    return '不能移除最后一名管理员的管理员角色'
  }
  return ''
}

async function handleSubmit(): Promise<void> {
  if (submitting.value) return
  const message = validate()
  if (message) {
    formError.value = message
    return
  }
  formError.value = ''
  submitting.value = true
  try {
    if (dialogMode.value === 'create') {
      const res = await createUser({
        username: form.username.trim(),
        password: form.password,
        role: form.role,
      })
      users.value = [...users.value, res.user]
      ElMessage.success(`账号「${res.user.username}」已创建`)
    } else {
      const target = editing.value
      if (!target) return
      const body: UpdateUserRequest = {}
      if (form.role !== target.role) body.role = form.role
      if (form.password) body.password = form.password
      const res = await updateUser(target.id, body)
      users.value = users.value.map((u) => (u.id === target.id ? res.user : u))
      ElMessage.success(`账号「${res.user.username}」已更新`)
    }
    dialogVisible.value = false
    resetForm()
  } catch (err) {
    formError.value = errorText(err, '保存失败，请稍后重试')
  } finally {
    submitting.value = false
  }
}

async function handleDelete(user: User): Promise<void> {
  if (deletingId.value !== null) return
  const blocked = deleteBlockedReason(user)
  if (blocked) {
    ElMessage.warning(blocked)
    return
  }
  try {
    await ElMessageBox.confirm(
      `删除账号「${user.username}」后该账号将无法登录，且不可恢复。确定删除吗？`,
      '删除账号',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消',
        confirmButtonClass: 'el-button--danger',
      },
    )
  } catch {
    return
  }
  deletingId.value = user.id
  try {
    await deleteUser(user.id)
    users.value = users.value.filter((u) => u.id !== user.id)
    ElMessage.success(`账号「${user.username}」已删除`)
  } catch (err) {
    ElMessage.error(errorText(err, '删除账号失败'))
  } finally {
    deletingId.value = null
  }
}

onMounted(() => {
  void load(true)
})
</script>

<style scoped>
.users-view {
  min-width: 0;
}

.load-error {
  margin-bottom: 16px;
}

.load-error :deep(.el-alert__description) {
  margin-top: 8px;
}

.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 16px;
}

.toolbar-left {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.search-input {
  width: 220px;
  max-width: 100%;
}

.summary {
  font-size: 12px;
  color: var(--muted);
}

.table-panel {
  overflow: hidden;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
}

.users-table {
  width: 100%;
}

.id-text {
  font-size: 12px;
  color: var(--muted);
}

.user-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.user-avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  width: 28px;
  height: 28px;
  font-size: 12px;
  font-weight: 600;
  color: var(--primary);
  background: var(--primary-soft);
  border-radius: 50%;
}

.username {
  overflow: hidden;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.role-desc {
  font-size: 12px;
  color: var(--muted);
}

.time-text {
  font-size: 12px;
  color: var(--muted);
}

.delete-wrap {
  display: inline-flex;
  margin-left: 12px;
}

.delete-wrap .el-button {
  margin-left: 0;
}

.table-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 12px;
  padding: 10px 16px;
  font-size: 12px;
  color: var(--muted);
  border-top: 1px solid var(--border);
}

.user-form :deep(.el-form-item) {
  margin-bottom: 18px;
}

.form-error {
  margin-bottom: 14px;
}

.field-hint {
  width: 100%;
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--muted);
}

.role-select {
  width: 100%;
}

.role-option {
  display: flex;
  flex-direction: column;
  gap: 1px;
  line-height: 1.35;
}

.role-option-label {
  font-size: 13px;
  color: var(--ink);
}

.role-option-desc {
  font-size: 11px;
  color: var(--muted);
}

.readonly-input :deep(.el-input__wrapper) {
  background: var(--bg);
}

.dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

@media (max-width: 640px) {
  .search-input {
    width: 100%;
  }

  .toolbar-left {
    width: 100%;
  }
}
</style>
