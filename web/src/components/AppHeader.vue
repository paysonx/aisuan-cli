<template>
  <header class="app-header">
    <div class="header-left">
      <button
        type="button"
        class="header-icon-btn"
        :title="appStore.sidebarCollapsed ? '展开侧栏' : '折叠侧栏'"
        @click="emit('toggle-sidebar')"
      >
        <el-icon :size="18">
          <Expand v-if="appStore.sidebarCollapsed" />
          <Fold v-else />
        </el-icon>
      </button>

      <el-breadcrumb separator="/" class="header-breadcrumb">
        <el-breadcrumb-item v-if="currentTitle && currentTitle !== '首页'" :to="{ path: '/dashboard' }">
          首页
        </el-breadcrumb-item>
        <el-breadcrumb-item v-if="currentTitle">{{ currentTitle }}</el-breadcrumb-item>
      </el-breadcrumb>
    </div>

    <div class="header-right">
      <div
        class="health-pill"
        :class="appStore.healthStatus === 'ok' ? 'is-ok' : 'is-down'"
        :title="healthTitle"
      >
        <span class="health-dot"></span>
        <span class="health-text">{{ appStore.healthStatus === 'ok' ? '服务运行正常' : '服务不可用' }}</span>
      </div>

      <el-dropdown trigger="click" @command="handleCommand">
        <button type="button" class="user-trigger">
          <span class="user-avatar">
            <el-icon :size="16"><UserFilled /></el-icon>
          </span>
          <span class="user-name">{{ appStore.username || '未登录' }}</span>
          <span v-if="roleLabelText" class="user-role">{{ roleLabelText }}</span>
          <el-icon class="user-caret"><ArrowDown /></el-icon>
        </button>
        <template #dropdown>
          <el-dropdown-menu>
            <el-dropdown-item disabled>版本 v0.1.0</el-dropdown-item>
            <el-dropdown-item disabled>当前角色：{{ roleLabelText }}</el-dropdown-item>
            <el-dropdown-item divided command="refresh">刷新数据</el-dropdown-item>
            <el-dropdown-item command="logout" :icon="SwitchButton">退出登录</el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowDown, Expand, Fold, SwitchButton, UserFilled } from '@element-plus/icons-vue'
import { useAppStore } from '@/stores/app'
import { formatTime } from '@/utils/format'
import { roleLabel } from '@/utils/permissions'

const emit = defineEmits<{ 'toggle-sidebar': [] }>()

const appStore = useAppStore()
const route = useRoute()
const router = useRouter()

const loggingOut = ref(false)

const currentTitle = computed(() => route.meta.title)
const roleLabelText = computed(() => (appStore.role ? roleLabel(appStore.role) : ''))

const healthTitle = computed(() => {
  const t = appStore.lastHealth?.server_time
  return t ? `最近健康检查：${formatTime(t)}` : '健康检查状态'
})

async function handleCommand(command: string | number | object) {
  if (command === 'refresh') {
    window.location.reload()
    return
  }
  if (command === 'logout') {
    if (loggingOut.value) return
    loggingOut.value = true
    try {
      await appStore.logout()
      ElMessage.success('已退出登录')
      await router.replace('/login')
    } finally {
      loggingOut.value = false
    }
  }
}
</script>

<style scoped>
.user-role {
  padding: 1px 6px;
  font-size: 11px;
  color: var(--muted);
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 999px;
}

@media (max-width: 640px) {
  .user-role {
    display: none;
  }
}
</style>
