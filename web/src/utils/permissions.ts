import type { Role } from '@/types/api'

export const ROLE_LABELS: Record<Role, string> = {
  admin: '管理员',
  operator: '操作员',
  reviewer: '审核员',
  viewer: '只读',
}

export const ROLE_OPTIONS: { value: Role; label: string; description: string }[] = [
  { value: 'admin', label: '管理员', description: '全部权限，可管理账号、审计与系统设置' },
  { value: 'operator', label: '操作员', description: '可执行交付流程、取消任务与登记节点凭据' },
  { value: 'reviewer', label: '审核员', description: '可填写复核结论与管理压测档位' },
  { value: 'viewer', label: '只读', description: '仅可查看各页面数据，不能执行任何写操作' },
]

export const ROLE_TAG_TYPES: Record<Role, 'danger' | 'warning' | 'success' | 'info'> = {
  admin: 'danger',
  operator: 'warning',
  reviewer: 'success',
  viewer: 'info',
}

export function roleLabel(role: string): string {
  return ROLE_LABELS[role as Role] ?? role
}

export function isRole(value: unknown): value is Role {
  return value === 'admin' || value === 'operator' || value === 'reviewer' || value === 'viewer'
}
