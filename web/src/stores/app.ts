import { defineStore } from 'pinia'
import { fetchConfig, fetchHealth } from '@/api'
import type { ConfigView, Health } from '@/types/api'

export interface TabItem {
  path: string
  title: string
}

export type HealthStatus = 'unknown' | 'ok' | 'down'

const SIDEBAR_STORAGE_KEY = 'aisuan.sidebar'
const HEALTH_POLL_INTERVAL_MS = 15_000

let healthTimer: ReturnType<typeof setInterval> | null = null

function readSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

export const useAppStore = defineStore('app', {
  state: () => ({
    config: null as ConfigView | null,
    healthStatus: 'unknown' as HealthStatus,
    lastHealth: null as Health | null,
    sidebarCollapsed: readSidebarCollapsed(),
    tabs: [{ path: '/dashboard', title: '首页' }] as TabItem[],
  }),
  actions: {
    async loadConfig() {
      const cfg = await fetchConfig()
      this.config = cfg
      return cfg
    },
    async checkHealth() {
      try {
        const health = await fetchHealth()
        this.lastHealth = health
        this.healthStatus = 'ok'
      } catch {
        this.healthStatus = 'down'
      }
    },
    startHealthPolling() {
      if (healthTimer !== null) {
        clearInterval(healthTimer)
        healthTimer = null
      }
      void this.checkHealth()
      healthTimer = setInterval(() => {
        void this.checkHealth()
      }, HEALTH_POLL_INTERVAL_MS)
    },
    stopHealthPolling() {
      if (healthTimer !== null) {
        clearInterval(healthTimer)
        healthTimer = null
      }
    },
    toggleSidebar() {
      this.sidebarCollapsed = !this.sidebarCollapsed
      try {
        window.localStorage.setItem(SIDEBAR_STORAGE_KEY, this.sidebarCollapsed ? '1' : '0')
      } catch {
        // localStorage 不可用时仅保留内存状态
      }
    },
    addTab(path: string, title: string) {
      const existing = this.tabs.find((tab) => tab.path === path)
      if (existing) {
        existing.title = title
        return
      }
      this.tabs.push({ path, title })
    },
    closeTab(path: string): string {
      if (path === '/dashboard') return '/dashboard'
      const index = this.tabs.findIndex((tab) => tab.path === path)
      if (index === -1) return '/dashboard'
      this.tabs.splice(index, 1)
      const right = this.tabs[index]
      if (right) return right.path
      const left = this.tabs[index - 1]
      if (left) return left.path
      return '/dashboard'
    },
  },
})
