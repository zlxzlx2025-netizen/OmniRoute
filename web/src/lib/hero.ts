// 讲解者在仿真页发起的"主角请求"：带上 X-OmniRoute-Hero，网关会完整记录并推送这条链路。
import { reactive } from 'vue'

export interface Persona {
  id: string
  label: string
  note: string
  msisdn: string
  headers: Record<string, string>
}

export const PERSONAS: Persona[] = [
  {
    id: 'normal',
    label: '普通用户',
    note: '杭州 · App 6.1',
    msisdn: '13810010001',
    headers: { 'X-Channel': 'app', 'X-Client-Version': '6.1.0' },
  },
  {
    id: 'vip',
    label: 'VIP 号码',
    note: '在 VIP 名单中',
    msisdn: '13900000003',
    headers: { 'X-Channel': 'hall', 'X-Client-Version': '6.1.0' },
  },
  {
    id: 'suzhou',
    label: '苏州用户',
    note: '所在地市已割接',
    msisdn: '13910020007',
    headers: { 'X-Channel': 'app', 'X-Client-Version': '6.1.0' },
  },
  {
    id: 'nanjing',
    label: '南京用户',
    note: '所在地市未割接',
    msisdn: '13910010008',
    headers: { 'X-Channel': 'hall', 'X-Client-Version': '6.1.0' },
  },
  {
    id: 'legacy',
    label: '老客户端',
    note: 'App 4.8',
    msisdn: '13810010002',
    headers: { 'X-Channel': 'app', 'X-Client-Version': '4.8.3' },
  },
  {
    id: 'stress',
    label: '压测流量',
    note: '带压测标记',
    msisdn: '19900001234',
    headers: { 'X-Channel': 'app', 'X-Client-Version': '6.1.0', 'X-Stress': 'true' },
  },
]

export interface HeroResult {
  persona: string
  api: string
  status: number
  ok: boolean
  traceId: string
  rule: string
  pool: string
  instance: string
  db: string
  ms: number
  body: any
  at: number
}

export const hero = reactive({
  persona: 'normal',
  busy: false,
  last: null as HeroResult | null,
  history: [] as HeroResult[],
})

export function personaById(id: string) {
  return PERSONAS.find((p) => p.id === id) || PERSONAS[0]
}

export async function submitHero(personaId?: string, apiName: 'order' | 'bill' | 'package' = 'order'): Promise<HeroResult> {
  const p = personaById(personaId || hero.persona)
  hero.persona = p.id
  const paths = {
    order: { method: 'POST', path: '/api/order/submit' },
    bill: { method: 'GET', path: '/api/bill/query' },
    package: { method: 'GET', path: '/api/package/list' },
  }
  const { method, path } = paths[apiName]
  const headers: Record<string, string> = {
    'X-MSISDN': p.msisdn,
    'X-Persona': p.id === 'suzhou' || p.id === 'nanjing' ? 'normal' : p.id,
    'X-OmniRoute-Hero': '1',
    ...p.headers,
  }
  if (method === 'POST') headers['Content-Type'] = 'application/json'
  hero.busy = true
  const t0 = performance.now()
  try {
    const res = await fetch('/gw' + path, {
      method,
      headers,
      body: method === 'POST' ? JSON.stringify({ order: { msisdn: p.msisdn, package_id: 'P5G129' } }) : undefined,
    })
    let body: any = null
    try {
      body = await res.json()
    } catch {
      /* ignore */
    }
    const h = (k: string) => res.headers.get(k) || ''
    const r: HeroResult = {
      persona: p.id,
      api: path,
      status: res.status,
      ok: res.ok,
      traceId: h('X-OmniRoute-Trace'),
      rule: h('X-OmniRoute-Rule'),
      pool: h('X-OmniRoute-Pool'),
      instance: h('X-OmniRoute-Instance'),
      db: h('X-OmniRoute-DB'),
      ms: Math.round(performance.now() - t0),
      body,
      at: Date.now(),
    }
    hero.last = r
    hero.history.unshift(r)
    if (hero.history.length > 8) hero.history.length = 8
    return r
  } finally {
    hero.busy = false
  }
}
