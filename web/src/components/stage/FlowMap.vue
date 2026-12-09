<template>
  <div ref="wrap" class="flow">
    <canvas ref="cv" aria-label="四层链路实时流量图"></canvas>
    <div class="cols" aria-hidden="true">
      <span v-for="c in columns" :key="c.label" :style="{ left: c.x * 100 + '%' }">{{ c.label }}</span>
    </div>
    <div class="legend">
      <span><i style="background: #3fd0e0"></i>普通</span>
      <span><i style="background: #f2b33d"></i>VIP</span>
      <span><i style="background: #9b8cff"></i>灰度</span>
      <span><i style="background: #5aa9ff"></i>新系统</span>
      <span><i style="background: #c77dba"></i>蜜罐</span>
      <span><i style="background: #ff5a5f"></i>失败</span>
      <span class="sep">每个光点代表约 {{ perDot }} 个请求</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useLive, onHero } from '../../lib/live'
import { hero } from '../../lib/hero'
import { POOLS, DB_NODES, poolColor } from '../../lib/meta'
import type { Trace } from '../../lib/api'

const { state, endpoints, instances } = useLive()
const wrap = ref<HTMLDivElement>()
const cv = ref<HTMLCanvasElement>()

const columns = [
  { label: '用户终端', x: 0.07 },
  { label: '网关 · 决策引擎', x: 0.3 },
  { label: '应用服务器池', x: 0.62 },
  { label: '数据库', x: 0.9 },
]
const POOL_ORDER = ['vip', 'default', 'newsys', 'canary', 'legacy', 'honeypot']
const DB_ORDER = ['primary', 'replica-1', 'replica-2', 'shadow']

interface Node {
  key: string
  x: number
  y: number
  w: number
  h: number
  label: string
  sub: string
  color: string
  pulse: number
  alert?: string
}
interface Particle {
  path: { x: number; y: number }[][] // 若干段三次贝塞尔：[p0,c1,c2,p1]
  seg: number
  t: number
  speed: number[] // 每段的速度（每秒推进的比例）
  color: string
  r: number
  dieAt?: number // 在第几段末尾熄灭
  hero?: boolean
  label?: string
  trail: { x: number; y: number }[]
}

let W = 0
let H = 0
let nodes: Record<string, Node> = {}
let particles: Particle[] = []
let raf = 0
let last = 0
let spawnAcc: Record<string, number> = {}
let ro: ResizeObserver | null = null
const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches

const scale = computed(() => {
  const q = state.s1?.total_qps || 300
  return Math.max(1, Math.round(q / 90)) // 每秒最多约 90 个光点
})
const perDot = computed(() => scale.value)

function poolCount(p: string) {
  return instances.value.filter((i) => i.pool === p).length
}

function layout() {
  const box = wrap.value!
  W = box.clientWidth
  H = box.clientHeight
  const c = cv.value!
  const dpr = window.devicePixelRatio || 1
  c.width = W * dpr
  c.height = H * dpr
  c.style.width = W + 'px'
  c.style.height = H + 'px'
  c.getContext('2d')!.setTransform(dpr, 0, 0, dpr, 0, 0)

  const top = 40
  const bottom = H - 34
  const span = bottom - top
  const n: Record<string, Node> = {}
  const nodeW = Math.min(190, W * 0.16)
  n.client = { key: 'client', x: W * 0.07, y: top + span / 2, w: nodeW * 0.8, h: 58, label: '用户终端', sub: '6 类角色', color: '#e6f1fa', pulse: 0 }
  n.gateway = { key: 'gateway', x: W * 0.3, y: top + span / 2, w: nodeW, h: 76, label: '网关', sub: '', color: '#3fd0e0', pulse: 0 }
  const ph = Math.min(64, (span - 10 * (POOL_ORDER.length - 1)) / POOL_ORDER.length)
  POOL_ORDER.forEach((p, i) => {
    const y = top + ph / 2 + i * ((span - ph) / (POOL_ORDER.length - 1))
    n['pool:' + p] = { key: 'pool:' + p, x: W * 0.62, y, w: nodeW, h: ph, label: POOLS[p].label, sub: '', color: POOLS[p].color, pulse: 0 }
  })
  const dh = Math.min(60, (span - 16 * 3) / 4)
  DB_ORDER.forEach((d, i) => {
    const y = top + span * 0.12 + dh / 2 + i * ((span * 0.76 - dh) / 3)
    n['db:' + d] = { key: 'db:' + d, x: W * 0.9, y, w: nodeW * 0.72, h: dh, label: DB_NODES[d].label, sub: DB_NODES[d].role, color: d === 'shadow' ? '#7bd389' : '#9db4c8', pulse: 0 }
  })
  // 保留脉冲状态
  for (const k of Object.keys(n)) if (nodes[k]) n[k].pulse = nodes[k].pulse
  nodes = n
}

function edge(a: Node, b: Node) {
  const p0 = { x: a.x + a.w / 2, y: a.y }
  const p1 = { x: b.x - b.w / 2, y: b.y }
  const dx = (p1.x - p0.x) * 0.5
  return [p0, { x: p0.x + dx, y: p0.y }, { x: p1.x - dx, y: p1.y }, p1]
}

function bez(s: { x: number; y: number }[], t: number) {
  const u = 1 - t
  return {
    x: u * u * u * s[0].x + 3 * u * u * t * s[1].x + 3 * u * t * t * s[2].x + t * t * t * s[3].x,
    y: u * u * u * s[0].y + 3 * u * u * t * s[1].y + 3 * u * t * t * s[2].y + t * t * t * s[3].y,
  }
}

function pickDB(pool: string) {
  const db = state.s1?.db || {}
  const entries = DB_ORDER.map((d) => [d, db[d]?.qps || 0] as const)
  const total = entries.reduce((a, [, v]) => a + v, 0)
  if (!total) return 'replica-1'
  let r = Math.random() * total
  for (const [d, v] of entries) {
    r -= v
    if (r <= 0) return d
  }
  return 'primary'
}

function spawn(pool: string, failed: boolean, limited = false) {
  const c = nodes.client
  const g = nodes.gateway
  const p = nodes['pool:' + pool]
  if (!c || !g || !p) return
  const color = failed || limited ? '#ff5a5f' : poolColor(pool)
  const path = [edge(c, g)]
  const speed = [1.6]
  let dieAt: number | undefined
  if (limited) {
    dieAt = 0
  } else {
    path.push(edge(g, p))
    speed.push(pool === 'honeypot' ? 0.45 : 1.4)
    if (failed) dieAt = 1
    else {
      path.push(edge(p, nodes['db:' + pickDB(pool)]))
      speed.push(1.8)
    }
  }
  particles.push({ path, seg: 0, t: 0, speed, color, r: 2.2, dieAt, trail: [] })
}

function spawnHero(t: { pool: string; db: string; ok: boolean; label: string }) {
  const c = nodes.client
  const g = nodes.gateway
  const p = nodes['pool:' + t.pool]
  if (!c || !g) return
  const path = [edge(c, g)]
  const speed = [0.7]
  let dieAt: number | undefined
  if (p) {
    path.push(edge(g, p))
    speed.push(0.6)
    const d = nodes['db:' + t.db]
    if (d) {
      path.push(edge(p, d))
      speed.push(0.7)
    } else if (!t.ok) dieAt = 1
  } else {
    dieAt = 0
  }
  particles.push({ path, seg: 0, t: 0, speed, color: t.ok ? '#ffd27a' : '#ff5a5f', r: 7, hero: true, label: t.label, dieAt, trail: [] })
}

function updateLabels() {
  const s = state.s1
  const ej: Record<string, number> = {}
  for (const e of Object.values(endpoints.value)) if (e.ejected) ej[e.pool] = (ej[e.pool] || 0) + 1
  nodes.gateway && (nodes.gateway.sub = `配置 v${state.configVersion} · ${Math.round(state.s1?.total_qps || 0)} QPS`)
  for (const p of POOL_ORDER) {
    const n = nodes['pool:' + p]
    if (!n) continue
    const q = s?.pools?.[p]?.qps || 0
    n.sub = `${poolCount(p)} 台 · ${Math.round(q)} QPS`
    n.alert = state.panicPools.includes(p) ? '恐慌模式' : ej[p] ? `熔断 ${ej[p]} 台` : undefined
  }
  for (const d of DB_ORDER) {
    const n = nodes['db:' + d]
    if (!n) continue
    const q = s?.db?.[d]?.qps || 0
    n.sub = `${DB_NODES[d].role} · ${Math.round(q)} QPS`
    const er = s?.db?.[d]?.error_rate || 0
    n.alert = er > 0.2 ? '不可用' : undefined
  }
}

function frame(ts: number) {
  const dt = Math.min(0.05, (ts - last) / 1000 || 0)
  last = ts
  const ctx = cv.value?.getContext('2d')
  if (!ctx || !W) {
    raf = requestAnimationFrame(frame)
    return
  }
  // 生成背景流量光点
  const s = state.s1
  if (s && !reduced) {
    const k = scale.value
    const rl = (s.ratelimited || 0) / k
    spawnAcc.__rl = (spawnAcc.__rl || 0) + rl * dt
    while (spawnAcc.__rl >= 1) {
      spawnAcc.__rl -= 1
      spawn('default', false, true)
    }
    for (const p of POOL_ORDER) {
      const st = s.pools?.[p]
      if (!st) continue
      spawnAcc[p] = (spawnAcc[p] || 0) + (st.qps / k) * dt
      while (spawnAcc[p] >= 1) {
        spawnAcc[p] -= 1
        spawn(p, Math.random() < st.error_rate)
      }
    }
  }

  ctx.clearRect(0, 0, W, H)
  // 连线
  const g = nodes.gateway
  const c = nodes.client
  ctx.lineWidth = 1
  if (c && g) strokeEdge(ctx, edge(c, g), 'rgba(157,180,200,0.28)')
  for (const p of POOL_ORDER) {
    const pn = nodes['pool:' + p]
    if (!g || !pn) continue
    const q = s?.pools?.[p]?.qps || 0
    strokeEdge(ctx, edge(g, pn), q ? hexA(POOLS[p].color, 0.32) : 'rgba(31,59,87,0.7)')
    for (const d of DB_ORDER) {
      const dn = nodes['db:' + d]
      if (dn && q) strokeEdge(ctx, edge(pn, dn), 'rgba(31,59,87,0.55)')
    }
  }
  // 光点
  const alive: Particle[] = []
  for (const pt of particles) {
    pt.t += pt.speed[pt.seg] * dt
    let done = false
    while (pt.t >= 1) {
      if (pt.dieAt === pt.seg || pt.seg === pt.path.length - 1) {
        done = true
        break
      }
      pt.t -= 1
      pt.seg++
      if (pt.hero) {
        const n = findNodeAt(pt.path[pt.seg][0])
        if (n) n.pulse = 1
      }
    }
    const pos = bez(pt.path[pt.seg], Math.min(1, pt.t))
    if (pt.hero) {
      pt.trail.push(pos)
      if (pt.trail.length > 26) pt.trail.shift()
    }
    if (done) {
      if (pt.hero) {
        const n = findNodeAt(pt.path[pt.seg][3])
        if (n) n.pulse = 1
      }
      if (pt.dieAt !== undefined) burst(ctx, pos, pt.hero ? 16 : 6)
      continue
    }
    drawParticle(ctx, pt, pos)
    alive.push(pt)
  }
  particles = alive.length > 1500 ? alive.slice(-1500) : alive
  // 节点
  for (const n of Object.values(nodes)) drawNode(ctx, n, dt)
  raf = requestAnimationFrame(frame)
}

// 找到以该点为左边缘或右边缘中点的节点
function findNodeAt(p: { x: number; y: number }) {
  return Object.values(nodes).find(
    (n) => Math.abs(n.y - p.y) < 2 && (Math.abs(n.x - n.w / 2 - p.x) < 2 || Math.abs(n.x + n.w / 2 - p.x) < 2),
  )
}

function strokeEdge(ctx: CanvasRenderingContext2D, s: { x: number; y: number }[], color: string) {
  ctx.strokeStyle = color
  ctx.beginPath()
  ctx.moveTo(s[0].x, s[0].y)
  ctx.bezierCurveTo(s[1].x, s[1].y, s[2].x, s[2].y, s[3].x, s[3].y)
  ctx.stroke()
}

function drawParticle(ctx: CanvasRenderingContext2D, pt: Particle, pos: { x: number; y: number }) {
  if (pt.hero) {
    for (let i = 0; i < pt.trail.length; i++) {
      const a = (i / pt.trail.length) * 0.5
      ctx.fillStyle = hexA(pt.color, a)
      ctx.beginPath()
      ctx.arc(pt.trail[i].x, pt.trail[i].y, pt.r * (0.3 + (i / pt.trail.length) * 0.6), 0, Math.PI * 2)
      ctx.fill()
    }
    const grd = ctx.createRadialGradient(pos.x, pos.y, 0, pos.x, pos.y, pt.r * 3.2)
    grd.addColorStop(0, hexA(pt.color, 0.9))
    grd.addColorStop(1, hexA(pt.color, 0))
    ctx.fillStyle = grd
    ctx.beginPath()
    ctx.arc(pos.x, pos.y, pt.r * 3.2, 0, Math.PI * 2)
    ctx.fill()
    ctx.fillStyle = '#fff6df'
    ctx.beginPath()
    ctx.arc(pos.x, pos.y, pt.r * 0.65, 0, Math.PI * 2)
    ctx.fill()
    if (pt.label) {
      ctx.font = '600 13px ' + getComputedStyle(document.body).getPropertyValue('--font-ui')
      ctx.fillStyle = pt.color
      ctx.fillText(pt.label, pos.x + 12, pos.y - 12)
    }
    return
  }
  ctx.fillStyle = pt.color
  ctx.globalAlpha = 0.9
  ctx.beginPath()
  ctx.arc(pos.x, pos.y, pt.r, 0, Math.PI * 2)
  ctx.fill()
  ctx.globalAlpha = 1
}

function burst(ctx: CanvasRenderingContext2D, pos: { x: number; y: number }, r: number) {
  ctx.strokeStyle = 'rgba(255,90,95,0.8)'
  ctx.lineWidth = 1.2
  ctx.beginPath()
  ctx.arc(pos.x, pos.y, r, 0, Math.PI * 2)
  ctx.stroke()
}

function drawNode(ctx: CanvasRenderingContext2D, n: Node, dt: number) {
  const x = n.x - n.w / 2
  const y = n.y - n.h / 2
  const font = getComputedStyle(document.body).getPropertyValue('--font-ui')
  if (n.pulse > 0) {
    ctx.strokeStyle = hexA('#ffd27a', n.pulse * 0.9)
    ctx.lineWidth = 2
    rr(ctx, x - 4 - (1 - n.pulse) * 8, y - 4 - (1 - n.pulse) * 8, n.w + 8 + (1 - n.pulse) * 16, n.h + 8 + (1 - n.pulse) * 16, 12)
    ctx.stroke()
    n.pulse = Math.max(0, n.pulse - dt * 0.55)
  }
  ctx.fillStyle = 'rgba(16,36,56,0.96)'
  rr(ctx, x, y, n.w, n.h, 9)
  ctx.fill()
  ctx.strokeStyle = n.alert ? '#ff5a5f' : hexA(n.color, 0.55)
  ctx.lineWidth = n.alert ? 1.6 : 1
  ctx.stroke()
  ctx.fillStyle = n.color
  ctx.fillRect(x, y + 10, 3, n.h - 20)
  const big = n.h >= 56
  ctx.font = `600 ${big ? 15 : 13.5}px ${font}`
  ctx.fillStyle = '#e6f1fa'
  ctx.fillText(n.label, x + 14, n.y - (big ? 4 : 2))
  ctx.font = `500 ${big ? 14 : 13}px "Barlow Condensed", ${font}`
  ctx.fillStyle = '#9db4c8'
  ctx.fillText(n.sub, x + 14, n.y + (big ? 16 : 14))
  if (n.alert) {
    ctx.font = `600 12px ${font}`
    const tw = ctx.measureText(n.alert).width + 12
    ctx.fillStyle = '#ff5a5f'
    rr(ctx, x + n.w - tw - 6, y - 9, tw, 18, 9)
    ctx.fill()
    ctx.fillStyle = '#fff'
    ctx.fillText(n.alert, x + n.w - tw, y + 4)
  }
}

function rr(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  ctx.beginPath()
  ctx.moveTo(x + r, y)
  ctx.arcTo(x + w, y, x + w, y + h, r)
  ctx.arcTo(x + w, y + h, x, y + h, r)
  ctx.arcTo(x, y + h, x, y, r)
  ctx.arcTo(x, y, x + w, y, r)
  ctx.closePath()
}

function hexA(hex: string, a: number) {
  const n = parseInt(hex.slice(1), 16)
  return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`
}

// 讲解者的请求：仿真页返回时先按响应头画出路径，链路数据到达后无需再画。
watch(
  () => hero.last,
  (r) => {
    if (!r) return
    const label = { normal: '普通用户', vip: 'VIP 号码', suzhou: '苏州用户', nanjing: '南京用户', legacy: '老客户端', stress: '压测流量' }[r.persona] || r.persona
    spawnHero({ pool: r.pool, db: r.db, ok: r.ok, label })
  },
)
// 由其他页面（如控制台的剧本）发起的主角请求
const off = onHero((t: Trace) => {
  if (hero.last && hero.last.traceId === t.trace_id) return
  const gw = t.spans.find((s) => s.layer === 'gateway')
  const db = t.spans.find((s) => s.layer === 'db')
  if (!gw) return
  spawnHero({ pool: gw.pool || '', db: db?.instance || '', ok: gw.status === 'ok', label: '主角请求' })
})

watch(
  () => [state.s1, endpoints.value, state.configVersion, instances.value.length],
  () => updateLabels(),
)

onMounted(() => {
  layout()
  updateLabels()
  ro = new ResizeObserver(() => {
    layout()
    updateLabels()
  })
  ro.observe(wrap.value!)
  raf = requestAnimationFrame(frame)
})
onBeforeUnmount(() => {
  cancelAnimationFrame(raf)
  ro?.disconnect()
  off()
})
</script>

<style scoped>
.flow {
  position: relative;
  width: 100%;
  height: 100%;
}
canvas {
  position: absolute;
  inset: 0;
}
.cols span {
  position: absolute;
  top: 6px;
  transform: translateX(-50%);
  color: var(--text-3);
  font-size: 12.5px;
  white-space: nowrap;
}
.legend {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 4px;
  display: flex;
  justify-content: center;
  flex-wrap: wrap;
  gap: 14px;
  color: var(--text-3);
  font-size: 12px;
}
.legend i {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  margin-right: 5px;
  vertical-align: 1px;
}
.legend .sep {
  padding-left: 10px;
  border-left: 1px solid var(--line);
}
</style>
