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
      :default-active="route.path"
      router
      :collapse="collapsed"
      :collapse-transition="false"
      background-color="#0f1115"
      text-color="#9aa4b2"
      active-text-color="#76b900"
      @select="handleSelect"
    >
      <el-menu-item v-for="item in menus" :key="item.path" :index="item.path">
        <el-icon><component :is="item.icon" /></el-icon>
        <template #title>{{ item.title }}</template>
      </el-menu-item>
    </el-menu>

    <div v-if="!collapsed" class="sidebar-footer">v0.1.0 · Powered by Go</div>
  </aside>
</template>

<script setup lang="ts">
import { useRoute } from 'vue-router'
import { Document, List, Memo, Monitor, Odometer, Setting } from '@element-plus/icons-vue'

defineProps<{ collapsed: boolean }>()

const emit = defineEmits<{ navigate: [path: string] }>()

const route = useRoute()

const menus = [
  { path: '/dashboard', title: '首页', icon: Odometer },
  { path: '/nodes', title: '服务器管理', icon: Monitor },
  { path: '/exec', title: '任务管理', icon: List },
  { path: '/reports', title: '报告中心', icon: Document },
  { path: '/logs', title: '采集日志', icon: Memo },
  { path: '/settings', title: '系统设置', icon: Setting },
]

function handleSelect(index: string) {
  emit('navigate', index)
}
</script>
