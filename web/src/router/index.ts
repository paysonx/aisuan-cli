import { createRouter, createWebHashHistory } from 'vue-router'
import type { RouteRecordRaw } from 'vue-router'
import { ElMessage } from 'element-plus'
import AdminLayout from '@/layouts/AdminLayout.vue'
import { setUnauthorizedHandler } from '@/api/request'
import { useAppStore } from '@/stores/app'
import type { Role } from '@/types/api'

declare module 'vue-router' {
  interface RouteMeta {
    title?: string
    /** 无需登录即可访问（如登录页） */
    public?: boolean
    /** 允许访问的角色；未设置表示任意已登录角色均可访问 */
    roles?: Role[]
  }
}

const ALL_ROLES: Role[] = ['admin', 'operator', 'reviewer', 'viewer']
const ADMIN_ROLES: Role[] = ['admin']

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { title: '登录', public: true },
  },
  {
    path: '/',
    component: AdminLayout,
    redirect: '/dashboard',
    children: [
      {
        path: 'dashboard',
        name: 'dashboard',
        component: () => import('@/views/DashboardView.vue'),
        meta: { title: '首页', roles: ALL_ROLES },
      },
      {
        path: 'nodes',
        name: 'nodes',
        component: () => import('@/views/NodesView.vue'),
        meta: { title: '服务器管理', roles: ALL_ROLES },
      },
      {
        path: 'nodes/:id/delivery',
        name: 'node-delivery',
        component: () => import('@/views/NodeDeliveryView.vue'),
        meta: { title: '交付流程', roles: ALL_ROLES },
      },
      {
        path: 'nodes/:id/report',
        name: 'node-collect-report',
        component: () => import('@/views/CollectReportView.vue'),
        meta: { title: '采集结果', roles: ALL_ROLES },
      },
      {
        path: 'ssh',
        name: 'ssh',
        component: () => import('@/views/TerminalView.vue'),
        meta: { title: 'SSH 终端', roles: ['admin', 'operator'] },
      },
      {
        path: 'delivery',
        name: 'delivery',
        component: () => import('@/views/DeliveryNodesView.vue'),
        meta: { title: '交付流程', roles: ALL_ROLES },
      },
      {
        path: 'exec',
        name: 'exec',
        component: () => import('@/views/ExecsView.vue'),
        meta: { title: '执行记录', roles: ADMIN_ROLES },
      },
      {
        path: 'tasks',
        name: 'tasks',
        component: () => import('@/views/TasksView.vue'),
        meta: { title: '任务管理', roles: ALL_ROLES },
      },
      {
        path: 'presets',
        name: 'presets',
        component: () => import('@/views/PresetsView.vue'),
        meta: { title: '档位管理', roles: ALL_ROLES },
      },
      {
        path: 'reports',
        name: 'reports',
        component: () => import('@/views/ReportsView.vue'),
        meta: { title: '报告中心', roles: ALL_ROLES },
      },
      {
        path: 'logs',
        name: 'logs',
        component: () => import('@/views/LogsView.vue'),
        meta: { title: '采集日志', roles: ALL_ROLES },
      },
      {
        path: 'audit',
        name: 'audit',
        component: () => import('@/views/AuditView.vue'),
        meta: { title: '审计日志', roles: ADMIN_ROLES },
      },
      {
        path: 'users',
        name: 'users',
        component: () => import('@/views/UsersView.vue'),
        meta: { title: '账号管理', roles: ADMIN_ROLES },
      },
      {
        path: 'settings',
        name: 'settings',
        component: () => import('@/views/SettingsView.vue'),
        meta: { title: '系统设置', roles: ADMIN_ROLES },
      },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/dashboard' },
]

const router = createRouter({
  history: createWebHashHistory(),
  routes,
})

router.beforeEach(async (to) => {
  const appStore = useAppStore()

  if (to.meta.public === true) {
    if (to.path === '/login' && appStore.isAuthenticated) {
      const redirect = typeof to.query.redirect === 'string' ? to.query.redirect : ''
      return redirect && redirect.startsWith('/') && !redirect.startsWith('//') ? redirect : '/dashboard'
    }
    return true
  }

  if (!appStore.isAuthenticated) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }

  if (!appStore.role) {
    try {
      await appStore.loadMe()
    } catch {
      appStore.clearSession()
      return { path: '/login', query: { redirect: to.fullPath } }
    }
  }

  const roles = to.meta.roles
  if (roles && roles.length > 0 && (!appStore.role || !roles.includes(appStore.role))) {
    ElMessage.warning('当前账号无权访问该页面')
    return { path: '/dashboard' }
  }

  return true
})

setUnauthorizedHandler(() => {
  const appStore = useAppStore()
  appStore.clearSession()
  const current = router.currentRoute.value
  if (current.path !== '/login') {
    void router.replace({ path: '/login', query: { redirect: current.fullPath } })
  }
})

router.afterEach((to) => {
  const title = to.meta.title
  if (title) {
    document.title = `${title} · AISUAN 交付服务器验收平台`
  }
})

export default router
