// 所有请求都发往控制面同源地址；控制面再转发给观测、网关、模拟集群和流量发生器。

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const res = await fetch(url, {
    method,
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  let data: any = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = text
  }
  if (!res.ok) {
    const msg = (data && data.error) || `请求失败（${res.status}）`
    throw new ApiError(res.status, msg)
  }
  return data as T
}

export const api = {
  get: <T = any>(url: string) => request<T>('GET', url),
  post: <T = any>(url: string, body: unknown = {}) => request<T>('POST', url, body),
  put: <T = any>(url: string, body: unknown = {}) => request<T>('PUT', url, body),
  del: <T = any>(url: string) => request<T>('DELETE', url),
}

// ---------- 类型 ----------

export interface Target {
  pool?: string
  selector?: string
  instance?: string
  dynamic?: { dataset: string; key: string; attr: string }
}

export interface Rule {
  id: string
  name: string
  description?: string
  kind: 'route' | 'modifier'
  priority: number
  enabled: boolean
  match: string
  action: {
    target?: Target
    lb?: string
    hash_key?: string
    lane?: string
    tags?: string[]
    skip?: string[]
    reject?: { status: number; body?: string }
    fault?: { delay_ms?: number; abort_status?: number; percent?: number }
    mirror?: { pool: string; percent?: number }
    ratelimit?: { qps: number; burst?: number }
  }
  policy?: {
    timeout_ms?: number
    retry?: { max: number; budget?: number; on_5xx?: boolean }
    hedge?: { after_ms: number }
  }
  fallback?: Target
  owner?: string
  tags?: string[]
  expires_at?: string | null
  updated_at?: string
}

export interface Release {
  id: string
  name: string
  description?: string
  baseline_pool: string
  canary_pool: string
  canary_version?: string
  strategy: { type: string; weight: number; bucket_key?: string; salt?: string; match?: string; exclude?: string }
  auto_rollback?: {
    enabled: boolean
    error_rate_ratio?: number
    min_error_rate?: number
    p99_ratio?: number
    min_samples?: number
    window_s?: number
  }
  status: 'running' | 'paused' | 'rolled_back' | 'promoted'
  status_reason?: string
  updated_at?: string
}

export interface Instance {
  id: string
  addr: string
  pool: string
  zone: string
  version: string
  machine: string
}

export interface Span {
  trace_id: string
  span_id: string
  parent_id?: string
  hero?: boolean
  layer: 'gateway' | 'app' | 'db' | 'client'
  instance?: string
  pool?: string
  start_ms: number
  duration_ms: number
  status: string
  code?: number
  attrs?: Record<string, string>
  detail?: any
}

export interface Trace {
  trace_id: string
  hero: boolean
  start_ms: number
  spans: Span[]
}

export interface TraceSummary {
  trace_id: string
  hero: boolean
  start_ms: number
  duration_ms: number
  status: string
  code: number
  rule: string
  pool: string
  instance: string
  db: string
  persona: string
  msisdn: string
  path: string
  lane?: string
}

export interface PlatformEvent {
  ts: number
  type: string
  level?: 'info' | 'warn' | 'error' | 'success'
  title: string
  source?: string
  data?: Record<string, any>
}

export interface Stat {
  qps: number
  count: number
  errors: number
  error_rate: number
  avg_ms: number
  p50_ms: number
  p99_ms: number
}

export interface Summary {
  ts: number
  window_s: number
  all: Stat
  total_qps: number
  ratelimited: number
  rejected: number
  pools: Record<string, Stat>
  rules: Record<string, number>
  personas: Record<string, number>
  lanes: Record<string, number>
  db: Record<string, Stat>
}
