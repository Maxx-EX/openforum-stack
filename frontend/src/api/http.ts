import axios, { AxiosError, type AxiosInstance, type InternalAxiosRequestConfig } from 'axios'

/** Envelope returned by every API endpoint. */
export interface Envelope<T> {
  code: number
  message: string
  data: T
  request_id?: string
}

export interface PageMeta {
  page: number
  page_size: number
  total: number
  total_pages: number
  has_more: boolean
}

export class ApiError extends Error {
  code: number
  requestId?: string
  status: number
  constructor(message: string, code: number, status: number, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
    this.requestId = requestId
  }
}

const ACCESS_KEY = 'of.access'
const REFRESH_KEY = 'of.refresh'
const DEVICE_KEY = 'of.device'

export const tokenStore = {
  access: () => localStorage.getItem(ACCESS_KEY) || '',
  refresh: () => localStorage.getItem(REFRESH_KEY) || '',
  set(access: string, refresh?: string) {
    localStorage.setItem(ACCESS_KEY, access)
    if (refresh) localStorage.setItem(REFRESH_KEY, refresh)
  },
  clear() {
    localStorage.removeItem(ACCESS_KEY)
    localStorage.removeItem(REFRESH_KEY)
  },
  device(): string {
    let id = localStorage.getItem(DEVICE_KEY)
    if (!id) {
      id = crypto.randomUUID()
      localStorage.setItem(DEVICE_KEY, id)
    }
    return id
  },
}

export const http: AxiosInstance = axios.create({
  baseURL: '/api/v1',
  timeout: 30_000,
  headers: { 'Content-Type': 'application/json' },
})

http.interceptors.request.use((config: InternalAxiosRequestConfig) => {
  const token = tokenStore.access()
  if (token) config.headers.Authorization = `Bearer ${token}`
  config.headers['X-Device-ID'] = tokenStore.device()
  return config
})

let refreshing: Promise<string> | null = null

async function refreshAccessToken(): Promise<string> {
  const refresh = tokenStore.refresh()
  if (!refresh) throw new ApiError('session expired', 40101, 401)
  const { data } = await axios.post<Envelope<{ access_token: string; refresh_token: string }>>(
    '/api/v1/auth/refresh',
    { refresh_token: refresh },
  )
  tokenStore.set(data.data.access_token, data.data.refresh_token)
  return data.data.access_token
}

http.interceptors.response.use(
  (response) => response,
  async (error: AxiosError<Envelope<unknown>>) => {
    const status = error.response?.status ?? 0
    const body = error.response?.data
    const original = error.config as InternalAxiosRequestConfig & { _retried?: boolean }
    // A single transparent refresh on expiry; never loop.
    if (status === 401 && body?.code === 40102 && original && !original._retried) {
      original._retried = true
      try {
        refreshing = refreshing || refreshAccessToken()
        const next = await refreshing
        refreshing = null
        original.headers.Authorization = `Bearer ${next}`
        return http(original)
      } catch (e) {
        refreshing = null
        tokenStore.clear()
        window.dispatchEvent(new CustomEvent('of:logout'))
        return Promise.reject(error)
      }
    }
    if (status === 401) {
      tokenStore.clear()
      window.dispatchEvent(new CustomEvent('of:logout'))
    }
    return Promise.reject(
      new ApiError(
        body?.message || error.message || 'network error',
        body?.code ?? -1,
        status,
        body?.request_id,
      ),
    )
  },
)

/** Unwraps the envelope so callers see payloads, not transport details. */
async function unwrap<T>(promise: Promise<{ data: Envelope<T> }>): Promise<T> {
  const { data } = await promise
  return data.data
}

export const api = {
  get: <T>(url: string, params?: Record<string, unknown>) => unwrap<T>(http.get(url, { params })),
  post: <T>(url: string, body?: unknown) => unwrap<T>(http.post(url, body)),
  put: <T>(url: string, body?: unknown) => unwrap<T>(http.put(url, body)),
  patch: <T>(url: string, body?: unknown) => unwrap<T>(http.patch(url, body)),
  del: <T>(url: string, params?: Record<string, unknown>) => unwrap<T>(http.delete(url, { params })),
  upload: <T>(url: string, form: FormData, onProgress?: (pct: number) => void) =>
    unwrap<T>(
      http.post(url, form, {
        headers: { 'Content-Type': 'multipart/form-data' },
        onUploadProgress: (e) => {
          if (onProgress && e.total) onProgress(Math.round((e.loaded / e.total) * 100))
        },
      }),
    ),
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 42901) return '请求过于频繁，请稍后再试'
    if (err.code === 50302) return '该功能尚未配置'
    return err.message
  }
  if (err instanceof Error) return err.message
  return '未知错误'
}
