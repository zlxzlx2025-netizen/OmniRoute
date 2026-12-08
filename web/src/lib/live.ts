// 实时数据：订阅观测组件的事件流，并定期拉取实例热度、拓扑和网关状态。
// 整个前端共用一份，任何页面调用 useLive() 即可。
import { reactive, shallowRef, triggerRef } from 'vue'
import { api, type Instance, type PlatformEvent, type Summary, type Trace, type Rule, type Release } from './api'

export interface SeriesPoint {
  ts: number
  qps: number
  errors: number
  ratelimited: number
  p50_ms: number
  p99_ms: number
  pools: Record<string, [number, number]>
  pool_p99: Record<string, number>
  rules: Record<string, number>
}

export interface EndpointStat {
  id: string
  pool: string
  ejected: boolean
  ewma_ms: number
  inflight: number
}

export interface ScenarioState {
  scenario_id: string
  title: string
  step: number
  total: number
  say: string
  focus: string[]
  updated_at?: number
}

const state = reactive({
  connected: false,
  s1: null as Summary | null,
  s10: null as Summary | null,
  events: [] as PlatformEvent[],
  heroes: [] as Trace[],
  scenario: null as ScenarioState | null,
  topologyVersion: 0,
  configVersion: 0,
  ejected: 0,
  panicPools: [] as string[],
  rules: [] as Rule[],
  releases: [] as Release[],
  loadgen: null as any,
})

const series = shallowRef<SeriesPoint[]>([])
const instances = shallowRef<Instance[]>([])
const heat = shallowRef<Record<string, [number, number, number]>>({})
const endpoints = shallowRef<Record<string, EndpointStat>>({})

const heroListeners = new Set<(t: Trace) => void>()
const eventListeners = new Set<(e: PlatformEvent) => void>()

let started = false

function toPoint(s: Summary): SeriesPoint {
  const pools: Record<string, [number, number]> = {}
  const p99: Record<string, number> = {}
  for (const [k, v] of Object.entries(s.pools || {})) {
    pools[k] = [v.count, v.errors]
    p99[k] = v.p99_ms
  }
  return {
    ts: s.ts - 1,
    qps: Math.round(s.total_qps),
    errors: s.all.errors,
    ratelimited: s.ratelimited,
    p50_ms: s.all.p50_ms,
    p99_ms: s.all.p99_ms,
    pools,
    pool_p99: p99,
    rules: Object.fromEntries(Object.entries(s.rules || {}).map(([k, v]) => [k, Math.round(v)])),
  }
}

function connect() {
  const es = new EventSource('/obs/api/stream')
  es.onopen = () => (state.connected = true)
  es.onerror = () => {
    state.connected = false
  }
  es.addEventListener('tick', (ev) => {
    const d = JSON.parse((ev as MessageEvent).data)
    state.s1 = d.s1
    state.s10 = d.s10
    const arr = series.value
    const p = toPoint(d.s1)
    if (!arr.length || arr[arr.length - 1].ts < p.ts) {
      arr.push(p)
      if (arr.length > 300) arr.splice(0, arr.length - 300)
      triggerRef(series)
    }
  })
  es.addEventListener('event', (ev) => {
    const e: PlatformEvent = JSON.parse((ev as MessageEvent).data)
    state.events.unshift(e)
    if (state.events.length > 120) state.events.length = 120
    if (e.type === 'scenario_step') {
      const d = e.data || {}
      state.scenario = {
        scenario_id: d.scenario_id,
        title: e.title.split('：')[0],
        step: d.step,
        total: d.total,
        say: d.say,
        focus: d.focus || [],
        updated_at: e.ts,
      }
    }
    if (e.type === 'demo_reset') state.scenario = null
    if (['rule_published', 'rollback', 'dataset_updated', 'release_changed', 'auto_rollback', 'demo_reset'].includes(e.type)) {
      refreshConfig()
    }
    if (e.type === 'scaled') refreshTopology()
    eventListeners.forEach((fn) => fn(e))
  })
  es.addEventListener('hero', (ev) => {
    const t: Trace = JSON.parse((ev as MessageEvent).data)
    state.heroes.unshift(t)
    if (state.heroes.length > 30) state.heroes.length = 30
    heroListeners.forEach((fn) => fn(t))
  })
}

async function refreshConfig() {
  try {
    const [rules, releases, cfg] = await Promise.all([
      api.get<Rule[]>('/api/rules'),
      api.get<Release[]>('/api/releases'),
      api.get<any>('/healthz'),
    ])
    state.rules = rules
    state.releases = releases
    state.configVersion = cfg.config_version
  } catch {
    /* 稍后重试 */
  }
}

async function refreshTopology() {
  try {
    const t = await api.get<{ version: number; instances: Instance[] }>('/api/topology')
    instances.value = t.instances || []
    state.topologyVersion = t.version
  } catch {
    /* 稍后重试 */
  }
}

async function pollFast() {
  try {
    heat.value = await api.get('/obs/api/heat?window=5')
  } catch {
    /* ignore */
  }
  try {
    const list = await api.get<EndpointStat[]>('/gwadmin/api/endpoints')
    const m: Record<string, EndpointStat> = {}
    let ej = 0
    for (const e of list) {
      m[e.id] = e
      if (e.ejected) ej++
    }
    endpoints.value = m
    state.ejected = ej
  } catch {
    /* ignore */
  }
}

async function pollSlow() {
  try {
    const st = await api.get<any>('/gwadmin/api/status')
    state.panicPools = Object.entries(st.pools || {})
      .filter(([, v]: any) => v.panic)
      .map(([k]) => k)
    if (st.topology_version && st.topology_version !== state.topologyVersion) refreshTopology()
  } catch {
    /* ignore */
  }
  try {
    state.loadgen = await api.get('/loadgen/api/loadgen')
  } catch {
    /* ignore */
  }
}

export function startLive() {
  if (started) return
  started = true
  connect()
  api
    .get<SeriesPoint[]>('/obs/api/series?seconds=180')
    .then((s) => {
      series.value = s || []
    })
    .catch(() => {})
  api
    .get<PlatformEvent[]>('/obs/api/events?limit=60')
    .then((e) => {
      state.events = e || []
    })
    .catch(() => {})
  api
    .get<ScenarioState>('/api/scenario-state')
    .then((s) => {
      if (s && s.scenario_id) state.scenario = s
    })
    .catch(() => {})
  refreshConfig()
  refreshTopology()
  pollFast()
  pollSlow()
  setInterval(pollFast, 2000)
  setInterval(pollSlow, 3000)
}

export function useLive() {
  startLive()
  return { state, series, instances, heat, endpoints, refreshConfig, refreshTopology }
}

export function onHero(fn: (t: Trace) => void) {
  heroListeners.add(fn)
  return () => heroListeners.delete(fn)
}

export function onEvent(fn: (e: PlatformEvent) => void) {
  eventListeners.add(fn)
  return () => eventListeners.delete(fn)
}

export function ruleName(id: string) {
  if (!id) return '—'
  return state.rules.find((r) => r.id === id)?.name || id
}

export function ruleById(id: string) {
  return state.rules.find((r) => r.id === id)
}
