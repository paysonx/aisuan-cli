import { defineStore } from 'pinia'
import {
  fetchConfig,
  fetchHealth,
  fetchMe,
  login as apiLogin,
  logout as apiLogout,
} from '@/api'
import { clearAuthToken, getAuthToken, setAuthToken } from '@/api/request'
import type { ConfigView, Health, LoginResponse, Role } from '@/types/api'
import { isRole } from '@/utils/permissions'

export interface TabItem {
  path: string
  title: string
}

export type HealthStatus = 'unknown' | 'ok' | 'down'

const SIDEBAR_STORAGE_KEY = 'aisuan.sidebar'
const AUTH_USER_STORAGE_KEY = 'aisuan.auth'
const HEALTH_POLL_INTERVAL_MS = 15_000

let healthTimer: ReturnType<typeof setInterval> | null = null

function readSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

interface StoredAuth {
  username: string
  role: Role
}

function readStoredAuth(): StoredAuth | null {
  try {
    const raw = window.localStorage.getItem(AUTH_USER_STORAGE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as { username?: unknown; role?: unknown }
    if (typeof parsed.username === 'string' && isRole(parsed.role)) {
      return { username: parsed.username, role: parsed.role }
    }
  } catch {
    // 本地存储损坏时视为未登录
  }
  return null
}

function writeStoredAuth(username: string, role: Role): void {
  try {
    window.localStorage.setItem(AUTH_USER_STORAGE_KEY, JSON.stringify({ username, role }))
  } catch {
    // localStorage 不可用时仅保留内存状态
  }
}

function clearStoredAuth(): void {
  try {
    window.localStorage.removeItem(AUTH_USER_STORAGE_KEY)
  } catch {
    // 忽略
  }
}

const initialAuth = readStoredAuth()
const initialToken = getAuthToken()

export const useAppStore = defineStore('app', {
  state: () => ({
    config: null as ConfigView | null,
    healthStatus: 'unknown' as HealthStatus,
    lastHealth: null as Health | null,
    sidebarCollapsed: readSidebarCollapsed(),
    tabs: [{ path: '/dashboard', title: '首页' }] as TabItem[],
    token: initialToken,
    username: initialToken ? (initialAuth?.username ?? '') : '',
    role: (initialToken ? (initialAuth?.role ?? null) : null) as Role | null,
  }),
  getters: {
    isAuthenticated: (state) => state.token !== '',
    isAdmin: (state) => state.role === 'admin',
    /** 可执行交付流程（跑步骤、取消任务、登记节点凭据、删除节点/报告） */
    canRunFlow: (state) => state.role === 'admin' || state.role === 'operator',
    /** 可填写复核结论 */
    canReview: (state) => state.role === 'admin' || state.role === 'reviewer',
    /** 可管理压测档位 */
    canManagePresets: (state) => state.role === 'admin' || state.role === 'reviewer',
    /** 可管理账号 / 查看审计 / 修改系统设置 */
    canManageUsers: (state) => state.role === 'admin',
    canViewAudit: (state) => state.role === 'admin',
    canEditConfig: (state) => state.role === 'admin',
  },
  actions: {
    setSession(res: LoginResponse) {
      this.token = res.token
      this.username = res.username
      this.role = res.role
      setAuthToken(res.token)
      writeStoredAuth(res.username, res.role)
      this.resetTabs()
    },
    clearSession() {
      this.token = ''
      this.username = ''
      this.role = null
      clearAuthToken()
      clearStoredAuth()
      this.resetTabs()
    },
    async login(username: string, password: string): Promise<LoginResponse> {
      const res = await apiLogin(username, password)
      this.setSession(res)
      return res
    },
    async logout(): Promise<void> {
      try {
        await apiLogout()
      } catch {
        // 登出接口失败（如会话已过期）时仍然清理本地会话
      }
      this.clearSession()
    },
    async loadMe(): Promise<void> {
      const me = await fetchMe()
      this.username = me.username
      this.role = me.role
      writeStoredAuth(me.username, me.role)
    },
    resetTabs() {
      this.tabs = [{ path: '/dashboard', title: '首页' }]
    },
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
