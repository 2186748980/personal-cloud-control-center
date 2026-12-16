export type Json = any

const API_BASE = '/api/v1'

export class ApiError extends Error {
  status: number
  code: string

  constructor(message: string, status = 0, code = 'UNKNOWN_ERROR') {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

function getCookie(name: string): string | null {
  if (typeof document === 'undefined') return null

  const prefix = `${encodeURIComponent(name)}=`
  const parts = document.cookie.split(';')

  for (const part of parts) {
    const value = part.trim()
    if (value.startsWith(prefix)) {
      try {
        return decodeURIComponent(value.slice(prefix.length))
      } catch {
        return value.slice(prefix.length)
      }
    }
  }

  return null
}

function buildUrl(path: string): string {
  if (!path) return API_BASE
  if (path.startsWith(`${API_BASE}/`) || path === API_BASE) return path
  return `${API_BASE}${path.startsWith('/') ? path : `/${path}`}`
}

function getErrorInfo(payload: any, fallback: string): { code: string; message: string } {
  const source =
    payload && typeof payload === 'object' && payload.error && typeof payload.error === 'object'
      ? payload.error
      : payload

  const code = String(source?.code ?? payload?.code ?? 'HTTP_ERROR')
  const message = String(
    source?.message ??
      payload?.message ??
      source?.detail ??
      payload?.detail ??
      fallback,
  )

  return { code, message }
}

async function parseResponse(response: Response): Promise<any> {
  if (response.status === 204) return null

  const contentType = response.headers.get('content-type') || ''
  const text = await response.text()

  if (!text) return null

  if (contentType.includes('application/json')) {
    try {
      return JSON.parse(text)
    } catch {
      return text
    }
  }

  try {
    return JSON.parse(text)
  } catch {
    return text
  }
}

async function request(method: string, path: string, body?: any): Promise<any> {
  const upperMethod = method.toUpperCase()
  const headers: Record<string, string> = {
    Accept: 'application/json',
  }

  const isWrite = !['GET', 'HEAD'].includes(upperMethod)

  if (isWrite) {
    headers['X-Requested-With'] = 'fetch'

    const csrf = getCookie('csrf_token')
    if (csrf) {
      headers['X-CSRF-Token'] = csrf
    }

    if (body !== undefined) {
      headers['Content-Type'] = 'application/json'
    }
  }

  let response: Response

  try {
    response = await fetch(buildUrl(path), {
      method: upperMethod,
      credentials: 'same-origin',
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch (error) {
    const message = error instanceof Error ? error.message : '网络请求失败'
    throw new ApiError(message || '网络请求失败', 0, 'NETWORK_ERROR')
  }

  const payload = await parseResponse(response)

  if (!response.ok) {
    if (response.status === 401) {
      const info = getErrorInfo(payload, '登录状态已失效')
      throw new ApiError(info.message, 401, 'AUTH_REQUIRED')
    }

    const info = getErrorInfo(payload, `请求失败（HTTP ${response.status}）`)
    throw new ApiError(info.message, response.status, info.code)
  }

  return payload
}

export async function apiGet(path: string): Promise<any> {
  return request('GET', path)
}

export async function apiSend(method: string, path: string, body?: any): Promise<any> {
  return request(method, path, body)
}

export function unwrap(v: any): any {
  if (v && typeof v === 'object' && !Array.isArray(v) && 'data' in v) {
    return v.data
  }
  return v
}

export function asList(v: any, ...keys: string[]): any[] {
  if (Array.isArray(v)) return v

  if (!v || typeof v !== 'object') return []

  const candidates = [
    ...keys.map((key) => v[key]),
    v.items,
    v.data,
    v.results,
  ]

  for (const candidate of candidates) {
    if (Array.isArray(candidate)) return candidate

    if (candidate && typeof candidate === 'object') {
      for (const key of keys) {
        if (Array.isArray(candidate[key])) return candidate[key]
      }

      if (Array.isArray(candidate.items)) return candidate.items
      if (Array.isArray(candidate.results)) return candidate.results
    }
  }

  return []
}

export function pick(obj: any, ...keys: string[]): any {
  if (!obj || typeof obj !== 'object') return undefined

  for (const key of keys) {
    const value = obj[key]
    if (value !== undefined && value !== null && value !== '') {
      return value
    }
  }

  return undefined
}

function toDate(v: any): Date | null {
  if (v === undefined || v === null || v === '') return null

  let value = v

  if (typeof value === 'string') {
    const trimmed = value.trim()
    if (!trimmed) return null

    if (/^-?\d+(\.\d+)?$/.test(trimmed)) {
      value = Number(trimmed)
    }
  }

  if (typeof value === 'number' && Number.isFinite(value)) {
    const abs = Math.abs(value)

    if (abs > 0 && abs < 100_000_000_000) {
      value *= 1000
    }

    const date = new Date(value)
    return Number.isNaN(date.getTime()) ? null : date
  }

  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}

function pad2(v: number): string {
  return String(v).padStart(2, '0')
}

export function fmtTime(v: any): string {
  const date = toDate(v)
  if (!date) return '未知'

  return [
    date.getFullYear(),
    '-',
    pad2(date.getMonth() + 1),
    '-',
    pad2(date.getDate()),
    ' ',
    pad2(date.getHours()),
    ':',
    pad2(date.getMinutes()),
  ].join('')
}

export function fmtAgo(v: any): string {
  const date = toDate(v)
  if (!date) return '未知'

  const diffMs = Date.now() - date.getTime()
  const future = diffMs < 0
  const diff = Math.abs(diffMs)

  const minute = 60_000
  const hour = 60 * minute
  const day = 24 * hour

  if (diff < minute) return future ? '即将' : '刚刚'

  if (diff < hour) {
    const n = Math.floor(diff / minute)
    return future ? `${n}分钟后` : `${n}分钟前`
  }

  if (diff < day) {
    const n = Math.floor(diff / hour)
    return future ? `${n}小时后` : `${n}小时前`
  }

  const n = Math.floor(diff / day)
  return future ? `${n}天后` : `${n}天前`
}

export function fmtBytes(v: any): string {
  if (v === undefined || v === null || v === '') return '无数据'

  const n = Number(v)
  if (!Number.isFinite(n)) return '无数据'

  const sign = n < 0 ? '-' : ''
  let value = Math.abs(n)

  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let unitIndex = 0

  while (value >= 1024 && unitIndex < units.length - 1) {
    value /= 1024
    unitIndex += 1
  }

  const digits = unitIndex === 0 ? 0 : value >= 100 ? 0 : value >= 10 ? 1 : 2
  return `${sign}${value.toFixed(digits)} ${units[unitIndex]}`
}

export function fmtPct(v: any): string {
  if (v === undefined || v === null || v === '') return '无数据'

  const n = Number(v)
  if (!Number.isFinite(n)) return '无数据'

  const rounded = Math.abs(n - Math.round(n)) < 0.01 ? Math.round(n).toString() : n.toFixed(1)
  return `${rounded}%`
}

export function statusLabel(s: any): string {
  if (s === undefined || s === null || s === '') return '未知'

  const raw = String(s)
  const key = raw.trim().toLowerCase()

  const labels: Record<string, string> = {
    running: '运行',
    started: '运行',
    active: '运行',
    up: '运行',
    stopped: '已停止',
    exited: '已停止',
    inactive: '已停止',
    down: '已停止',
    failed: '失败',
    failure: '失败',
    error: '失败',
    healthy: '健康检查通过',
    unhealthy: '健康检查未通过',
    unknown: '未知',
    delayed: '数据延迟',
    stale: '数据已过期',
    fresh: '数据新鲜',
    succeeded: '成功',
    success: '成功',
    completed: '成功',
    skipped_locked: '已有任务执行，本次未启动',
    queued: '排队中',
    pending: '排队中',
    not_configured: '未配置',
    configured: '已配置',
    enabled: '已启用',
    disabled: '已禁用',
    readonly: '只读',
    read_only: '只读',
    frozen: '已冻结',
    ok: '正常',
    warning: '警告',
    warn: '警告',
    degraded: '状态降级',
  }

  return labels[key] ?? raw
}

export function statusTone(s: any): 'ok' | 'warn' | 'bad' | 'info' | 'muted' {
  if (s === undefined || s === null || s === '') return 'muted'

  const key = String(s).trim().toLowerCase()

  const ok = new Set([
    'running',
    'started',
    'active',
    'up',
    'healthy',
    'fresh',
    'succeeded',
    'success',
    'completed',
    'configured',
    'enabled',
    'ok',
  ])

  const warn = new Set([
    'delayed',
    'stale',
    'warning',
    'warn',
    'degraded',
    'queued',
    'pending',
    'skipped_locked',
    'frozen',
  ])

  const bad = new Set([
    'failed',
    'failure',
    'error',
    'unhealthy',
    'down',
  ])

  const info = new Set([
    'running',
    'queued',
    'pending',
    'readonly',
    'read_only',
  ])

  const muted = new Set([
    'unknown',
    'stopped',
    'exited',
    'inactive',
    'not_configured',
    'disabled',
  ])

  if (bad.has(key)) return 'bad'
  if (warn.has(key)) return 'warn'
  if (ok.has(key)) return 'ok'
  if (info.has(key)) return 'info'
  if (muted.has(key)) return 'muted'

  return 'muted'
}
