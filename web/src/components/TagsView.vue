<template>
  <div class="tags-view">
    <div class="tags-scroll">
      <div
        v-for="tab in appStore.tabs"
        :key="tab.path"
        class="tag-chip"
        :class="{ 'is-active': route.path === tab.path }"
        role="link"
        tabindex="0"
        @click="go(tab.path)"
        @keydown.enter.self="go(tab.path)"
      >
        <span class="tag-title">{{ tab.title }}</span>
        <button
          v-if="tab.path !== '/dashboard'"
          type="button"
          class="tag-close"
          title="关闭标签"
          aria-label="关闭标签"
          @keydown.enter.stop
          @click.stop="close(tab.path)"
        >
          <el-icon :size="12"><Close /></el-icon>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router'
import { Close } from '@element-plus/icons-vue'
import { useAppStore } from '@/stores/app'

const appStore = useAppStore()
const route = useRoute()
const router = useRouter()

function go(path: string) {
  void router.push(path)
}

function close(path: string) {
  if (path === '/dashboard') return
  const isCurrent = route.path === path
  const next = appStore.closeTab(path)
  if (isCurrent) {
    void router.push(next)
  }
}
</script>
