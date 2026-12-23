function pad2(n: number): string {
  return n < 10 ? `0${n}` : String(n)
}

/** 本地时间 YYYY-MM-DD HH:mm:ss；空值或非法日期返回 —。 */
export function formatTime(iso: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`
}

/** 相对时间：<60s 刚刚、<60m N 分钟前、<24h N 小时前，否则本地日期时间。 */
export function formatRelativeTime(iso: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  const diff = Date.now() - d.getTime()
  if (diff < 60_000) return '刚刚'
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`
  return formatTime(iso)
}

/** 字节数格式化：B/KB/MB/GB，非 B 单位保留 1 位小数。 */
export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = n
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  if (unit === 0) return `${Math.round(value)} B`
  return `${value.toFixed(1)} ${units[unit]}`
}

/** 耗时格式化：<1000 为 N ms，否则 X.X s。 */
export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '0 ms'
  if (ms < 1000) return `${Math.round(ms)} ms`
  return `${(ms / 1000).toFixed(1)} s`
}

/** 运行时长：D 天 H 小时 M 分 或 H 小时 M 分。 */
export function formatUptime(s: number): string {
  const total = Number.isFinite(s) && s > 0 ? Math.floor(s) : 0
  const days = Math.floor(total / 86_400)
  const hours = Math.floor((total % 86_400) / 3_600)
  const minutes = Math.floor((total % 3_600) / 60)
  return days > 0 ? `${days} 天 ${hours} 小时 ${minutes} 分` : `${hours} 小时 ${minutes} 分`
}

/** 截断文本：超过 n 个字符时保留前 n 个并追加省略号。 */
export function truncate(text: string, n: number): string {
  if (!text || n <= 0) return ''
  if (text.length <= n) return text
  return `${text.slice(0, n)}…`
}
