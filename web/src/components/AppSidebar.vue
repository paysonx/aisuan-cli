<template>
  <aside class="app-sidebar" :class="{ 'is-collapsed': collapsed }">
    <router-link to="/dashboard" class="sidebar-brand" title="AISUAN 交付服务器验收平台">
      <img src="/logo.svg" alt="AISUAN" class="brand-logo" />
      <div v-if="!collapsed" class="brand-text">
        <span class="brand-name">AISUAN</span>
        <span class="brand-sub">交付服务器验收平台</span>
      </div>
    </router-link>

    <el-menu
      class="sidebar-menu"
      :default-active="activeMenu"
      router
      :collapse="collapsed"
      :collapse-transition="false"
      background-color="#0f1115"
      text-color="#9aa4b2"
      active-text-color="#76b900"
      @select="handleSelect"
    >
      <el-menu-item v-for="item in visibleMenus" :key="item.path" :index="item.path">
        <el-icon><component :is="item.icon" /></el-icon>
        <template #title>{{ item.title }}</template>
      </el-menu-item>
    </el-menu>

    <div v-if="!collapsed" class="sidebar-footer">v0.1.0 · Powered by Go</div>
  </aside>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import {
  Collection,
  Document,
  List,
  Memo,
  Monitor,
  Notebook,
  Odometer,
  Promotion,
  Setting,
  Tickets,
  User,
} from '@element-plus/icons-vue'
import { useAppStore } from '@/stores/app'
import type { Role } from '@/types/api'

defineProps<{ collapsed: boolean }>()

const emit = defineEmits<{ navigate: [path: string] }>()

const route = useRoute()
const appStore = useAppStore()

const ALL_ROLES: Role[] = ['admin', 'operator', 'reviewer', 'viewer']
const ADMIN_ONLY: Role[] = ['admin']

const menus: { path: string; title: string; icon: unknown; roles: Role[] }[] = [
  { path: '/dashboard', title: '首页', icon: Odometer, roles: ALL_ROLES },
  { path: '/nodes', title: '服务器管理', icon: Monitor, roles: ALL_ROLES },
  { path: '/ssh', title: 'SSH 终端', icon: Monitor, roles: ['admin', 'operator'] },
  { path: '/delivery', title: '交付流程', icon: Promotion, roles: ALL_ROLES },
  { path: '/exec', title: '执行记录', icon: List, roles: ADMIN_ONLY },
  { path: '/tasks', title: '任务管理', icon: Tickets, roles: ALL_ROLES },
  { path: '/presets', title: '档位管理', icon: Collection, roles: ALL_ROLES },
  { path: '/reports', title: '报告中心', icon: Document, roles: ALL_ROLES },
  { path: '/logs', title: '采集日志', icon: Memo, roles: ALL_ROLES },
  { path: '/audit', title: '审计日志', icon: Notebook, roles: ADMIN_ONLY },
  { path: '/users', title: '账号管理', icon: User, roles: ADMIN_ONLY },
  { path: '/settings', title: '系统设置', icon: Setting, roles: ADMIN_ONLY },
]

const visibleMenus = computed(() =>
  menus.filter((item) => (appStore.role ? item.roles.includes(appStore.role) : false)),
)

const activeMenu = computed(() => {
  if (route.name === 'node-delivery') return '/delivery'
  return route.path
})

function handleSelect(index: string) {
  emit('navigate', index)
}
</script>
