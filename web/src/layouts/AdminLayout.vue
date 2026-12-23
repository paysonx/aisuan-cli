<template>
  <el-container class="app-shell">
    <el-aside
      v-if="!isMobile"
      :width="appStore.sidebarCollapsed ? '64px' : '220px'"
      class="app-aside"
    >
      <AppSidebar :collapsed="appStore.sidebarCollapsed" />
    </el-aside>

    <el-container class="app-body" direction="vertical">
      <AppHeader @toggle-sidebar="handleToggleSidebar" />
      <TagsView />
      <el-main class="app-main">
        <router-view />
      </el-main>
    </el-container>

    <el-drawer
      v-if="isMobile"
      v-model="mobileOpen"
      direction="ltr"
      size="220px"
      :with-header="false"
      class="sidebar-drawer"
      body-class="sidebar-drawer-body"
    >
      <AppSidebar :collapsed="false" @navigate="handleNavigate" />
    </el-drawer>
  </el-container>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import AppSidebar from '@/components/AppSidebar.vue'
import AppHeader from '@/components/AppHeader.vue'
import TagsView from '@/components/TagsView.vue'
import { useAppStore } from '@/stores/app'

const appStore = useAppStore()
const route = useRoute()

const mediaQuery = window.matchMedia('(max-width: 900px)')
const isMobile = ref(mediaQuery.matches)
const mobileOpen = ref(false)

function handleMediaChange(event: MediaQueryListEvent) {
  isMobile.value = event.matches
  if (!event.matches) {
    mobileOpen.value = false
  }
}

function handleToggleSidebar() {
  if (isMobile.value) {
    mobileOpen.value = true
  } else {
    appStore.toggleSidebar()
  }
}

function handleNavigate() {
  mobileOpen.value = false
}

watch(
  () => route.path,
  (p) => {
    mobileOpen.value = false
    const title = route.meta.title as string | undefined
    if (title) appStore.addTab(p, title)
  },
  { immediate: true },
)

onMounted(() => {
  mediaQuery.addEventListener('change', handleMediaChange)
  appStore.startHealthPolling()
})

onUnmounted(() => {
  mediaQuery.removeEventListener('change', handleMediaChange)
  appStore.stopHealthPolling()
})
</script>
