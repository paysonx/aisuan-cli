const API_BASE = '/api/v1'
const TOKEN_STORAGE_KEY = 'aisuan.token'

export class ApiError extends Error {
  status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    Object.setPrototypeOf(this, ApiError.prototype)
  }
}

let memoryToken = ''
let unauthorizedHandler: (() => void) | null = null

/** 读取当前登录 token：优先 localStorage，失败时回退到内存缓存。 */
export function getAuthToken(): string {
  try {
    const stored = window.localStorage.getItem(TOKEN_STORAGE_KEY)
    if (stored) return stored
  } catch {
    // localStorage 不可用时使用内存 token
  }
  return memoryToken
}

/** 写入登录 token（Pinia app store 与 localStorage 双写）。 */
export function setAuthToken(token: string): void {
  memoryToken = token
  try {
    window.localStorage.setItem(TOKEN_STORAGE_KEY, token)
  } catch {
    // localStorage 不可用时仅保留内存 token
  }
}

export function clearAuthToken(): void {
  memoryToken = ''
  try {
    window.localStorage.removeItem(TOKEN_STORAGE_KEY)
  } catch {
    // 忽略
  }
}

/** 注册 401 统一处理（由 router 注册：清理会话并跳转 /login）。 */
export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler
}

async function send(path: string, init?: RequestInit): Promise<Response> {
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

  const token = getAuthToken()
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`)
  }

  return fetch(`${API_BASE}${path}`, {
    ...init,
    headers,
    body: body as BodyInit | undefined,
  })
}

async function parseApiError(res: Response): Promise<ApiError> {
  let message = `请求失败（HTTP ${res.status}）`
  try {
    const data = (await res.json()) as { error?: unknown }
    if (data && typeof data.error === 'string' && data.error.trim() !== '') {
      message = data.error
    }
  } catch {
    // 错误体不是 JSON 时使用兜底文案
  }
  return new ApiError(message, res.status)
}

function handleUnauthorized(path: string): void {
  if (path.startsWith('/auth/login')) return
  clearAuthToken()
  unauthorizedHandler?.()
}

/**
 * 统一请求封装：base /api/v1，JSON 响应；自动附带 Authorization: Bearer <token>；
 * 非 2xx 时读取 JSON 的 error 字段作为 message；401 统一清理会话并跳转登录页。
 */
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await send(path, init)
  } catch (err) {
    throw new ApiError(err instanceof Error ? err.message : '网络请求失败', 0)
  }

  if (!res.ok) {
    const error = await parseApiError(res)
    if (res.status === 401) {
      handleUnauthorized(path)
    }
    throw error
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

/** 二进制下载请求（如报告下载）：使用同样的鉴权头与错误处理。 */
export async function requestBlob(path: string, init?: RequestInit): Promise<Blob> {
  let res: Response
  try {
    res = await send(path, init)
  } catch (err) {
    throw new ApiError(err instanceof Error ? err.message : '网络请求失败', 0)
  }

  if (!res.ok) {
    const error = await parseApiError(res)
    if (res.status === 401) {
      handleUnauthorized(path)
    }
    throw error
  }
  return res.blob()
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
