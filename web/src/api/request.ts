const API_BASE = '/api/v1'

export class ApiError extends Error {
  status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    Object.setPrototypeOf(this, ApiError.prototype)
  }
}

/**
 * 统一请求封装：base /api/v1，JSON 响应；非 2xx 时读取 JSON 的 error 字段作为 message。
 * 有 body 时自动设置 Content-Type 并 JSON.stringify；无 body 的 POST/PUT/DELETE 不设置 Content-Type。
 */
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  let body = init?.body
  const hasBody = body !== undefined && body !== null

  if (hasBody) {
    const isRawBody =
      typeof body === 'string' ||
      (typeof FormData !== 'undefined' && body instanceof FormData) ||
      (typeof URLSearchParams !== 'undefined' && body instanceof URLSearchParams) ||
      (typeof Blob !== 'undefined' && body instanceof Blob) ||
      (typeof ArrayBuffer !== 'undefined' && body instanceof ArrayBuffer) ||
      ArrayBuffer.isView(body)
    if (!isRawBody) {
      body = JSON.stringify(body)
    }
    if (!headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json')
    }
  }

  let res: Response
  try {
    res = await fetch(`${API_BASE}${path}`, {
      ...init,
      headers,
      body: body as BodyInit | undefined,
    })
  } catch (err) {
    throw new ApiError(err instanceof Error ? err.message : '网络请求失败', 0)
  }

  if (!res.ok) {
    let message = `请求失败（HTTP ${res.status}）`
    try {
      const data = (await res.json()) as { error?: unknown }
      if (data && typeof data.error === 'string' && data.error.trim() !== '') {
        message = data.error
      }
    } catch {
      // 错误体不是 JSON 时使用兜底文案
    }
    throw new ApiError(message, res.status)
  }

  if (res.status === 204) {
    return undefined as T
  }
  const text = await res.text()
  if (!text) {
    return undefined as T
  }
  return JSON.parse(text) as T
}

function buildQuery(params?: Record<string, string | number | undefined>): string {
  if (!params) return ''
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === '') continue
    search.append(key, String(value))
  }
  return search.toString()
}

/** GET 请求：跳过 undefined 与空字符串参数。 */
export async function getJSON<T>(
  path: string,
  params?: Record<string, string | number | undefined>,
): Promise<T> {
  const qs = buildQuery(params)
  return request<T>(qs ? `${path}?${qs}` : path)
}
