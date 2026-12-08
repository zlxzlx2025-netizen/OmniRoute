<template>
  <div ref="wrap" class="hm" @mouseleave="tip = null">
    <canvas ref="cv" @mousemove="onMove"></canvas>
    <div v-if="tip" class="tip" :style="{ left: tip.x + 'px', top: tip.y + 'px' }">
      <div class="tid">{{ tip.id }}</div>
      <div class="trow">
        <span>{{ poolLabel(tip.pool) }} · {{ tip.zone }} · {{ tip.version }}</span>
      </div>
      <div class="trow num">
        <span>{{ tip.q }} 请求/5s</span><span>错误 {{ tip.e }}</span><span>{{ tip.l }} ms</span>
      </div>
      <div v-if="tip.ejected" class="trow bad">已被熔断摘除</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useLive } from '../../lib/live'
import { POOLS, poolColor, poolLabel } from '../../lib/meta'
import type { Instance } from '../../lib/api'

const props = defineProps<{ mode: 'health' | 'latency' | 'version' }>()
const { instances, heat, endpoints } = useLive()

const wrap = ref<HTMLDivElement>()
const cv = ref<HTMLCanvasElement>()
const tip = ref<any>(null)

interface Cell {
  inst: Instance
  x: number
  y: number
  s: number
}
let cells: Cell[] = []
let ro: ResizeObserver | null = null

function hexToRgb(h: string) {
  const n = parseInt(h.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}
function mix(a: number[], b: number[], t: number) {
  return a.map((v, i) => Math.round(v + (b[i] - v) * t))
}
const ERR = hexToRgb('#ff5a5f')
const AMBER = hexToRgb('#f2b33d')
const OK = hexToRgb('#4fd1a0')
const BASE = hexToRgb('#1a3550')
const VERSION_COLORS: Record<string, string> = { v0: '#8a9bb0', v1: '#3fd0e0', v2: '#9b8cff' }

function layout(w: number, h: number) {
  const byPool: Record<string, Instance[]> = {}
  for (const i of instances.value) (byPool[i.pool] ||= []).push(i)
  for (const k of Object.keys(byPool)) {
    byPool[k].sort((a, b) => (a.zone === b.zone ? a.id.localeCompare(b.id) : a.zone.localeCompare(b.zone)))
  }
  const main = byPool['default'] || []
  const others = Object.keys(byPool)
    .filter((k) => k !== 'default')
    .sort((a, b) => (POOLS[a]?.order ?? 99) - (POOLS[b]?.order ?? 99))

  const labelH = 22
  const gutter = 30 // 左侧留给可用区标签
  const leftW = Math.floor(w * 0.72)
  const rightX = leftW + 22
  const rightW = w - rightX
  const zones: Record<string, Instance[]> = {}
  for (const i of main) (zones[i.zone] ||= []).push(i)
  const zoneKeys = Object.keys(zones).sort()
  // 主池：每个可用区从新的一行开始，找到能放下的最大格子
  let s = 4
  for (let size = 22; size >= 4; size--) {
    const cols = Math.floor((leftW - gutter) / size)
    const rows = zoneKeys.reduce((a, z) => a + Math.ceil(zones[z].length / cols), 0)
    if (rows * size + (zoneKeys.length - 1) * 6 + labelH <= h) {
      s = size
      break
    }
  }
  const out: Cell[] = []
  const labels: { text: string; x: number; y: number; color: string }[] = []
  const zoneMarks: { text: string; x: number; y: number }[] = []
  const cols = Math.max(1, Math.floor((leftW - gutter) / s))
  labels.push({ text: `${poolLabel('default')}  ${main.length} 台`, x: 0, y: 15, color: poolColor('default') })
  let rowY = labelH
  for (const z of zoneKeys) {
    zoneMarks.push({ text: z, x: 0, y: rowY + s - 2 })
    zones[z].forEach((inst, i) => {
      out.push({ inst, x: gutter + (i % cols) * s, y: rowY + Math.floor(i / cols) * s, s })
    })
    rowY += Math.ceil(zones[z].length / cols) * s + 6
  }
  // 其他池：右侧纵向排列
  const rcols = Math.max(1, Math.floor(rightW / s))
  let y = 0
  for (const p of others) {
    const list = byPool[p]
    labels.push({ text: `${poolLabel(p)}  ${list.length} 台`, x: rightX, y: y + 15, color: poolColor(p) })
    y += labelH
    list.forEach((inst, i) => {
      out.push({ inst, x: rightX + (i % rcols) * s, y: y + Math.floor(i / rcols) * s, s })
    })
    y += Math.ceil(list.length / rcols) * s + 12
  }
  cells = out
  return { labels, zoneMarks }
}

function draw() {
  const c = cv.value
  const box = wrap.value
  if (!c || !box) return
  const dpr = window.devicePixelRatio || 1
  const w = box.clientWidth
  const h = box.clientHeight
  if (!w || !h) return
  c.width = w * dpr
  c.height = h * dpr
  c.style.width = w + 'px'
  c.style.height = h + 'px'
  const ctx = c.getContext('2d')!
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  ctx.clearRect(0, 0, w, h)
  const { labels, zoneMarks } = layout(w, h)

  let qmax = 1
  for (const v of Object.values(heat.value)) qmax = Math.max(qmax, v[0])
  const now = heat.value
  const eps = endpoints.value

  for (const cell of cells) {
    const id = cell.inst.id
    const hv = now[id]
    const q = hv ? hv[0] : 0
    const e = hv ? hv[1] : 0
    const l = hv ? hv[2] : 0
    const ejected = eps[id]?.ejected
    let rgb: number[]
    if (props.mode === 'version') {
      rgb = mix(BASE, hexToRgb(VERSION_COLORS[cell.inst.version] || '#6d859b'), 0.85)
    } else if (props.mode === 'latency') {
      if (!q) rgb = BASE
      else {
        const t = Math.min(1, l / 120)
        rgb = t < 0.5 ? mix(OK, AMBER, t * 2) : mix(AMBER, ERR, (t - 0.5) * 2)
      }
    } else {
      const base = hexToRgb(poolColor(cell.inst.pool))
      if (ejected) rgb = ERR
      else if (e > 0 && q > 0) rgb = mix(base, ERR, Math.min(1, 0.35 + (e / q) * 0.9))
      else rgb = mix(BASE, base, q ? 0.35 + 0.65 * Math.min(1, q / qmax) : 0.12)
    }
    ctx.fillStyle = `rgb(${rgb[0]},${rgb[1]},${rgb[2]})`
    const gap = cell.s >= 8 ? 2 : 1
    const r = cell.s >= 10 ? 2 : 1
    roundRect(ctx, cell.x, cell.y, cell.s - gap, cell.s - gap, r)
    if (ejected && props.mode === 'health') {
      ctx.strokeStyle = 'rgba(255,255,255,0.65)'
      ctx.lineWidth = 1
      ctx.beginPath()
      ctx.moveTo(cell.x + 2, cell.y + 2)
      ctx.lineTo(cell.x + cell.s - gap - 2, cell.y + cell.s - gap - 2)
      ctx.stroke()
    }
  }
  ctx.font = '600 13px ' + getComputedStyle(document.body).getPropertyValue('--font-ui')
  for (const lb of labels) {
    ctx.fillStyle = lb.color
    ctx.fillText(lb.text, lb.x, lb.y)
  }
  ctx.font = '500 13px "Barlow Condensed", sans-serif'
  ctx.fillStyle = 'rgba(157,180,200,0.85)'
  for (const z of zoneMarks) {
    ctx.fillText(z.text, z.x, z.y)
  }
}

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  ctx.beginPath()
  ctx.moveTo(x + r, y)
  ctx.arcTo(x + w, y, x + w, y + h, r)
  ctx.arcTo(x + w, y + h, x, y + h, r)
  ctx.arcTo(x, y + h, x, y, r)
  ctx.arcTo(x, y, x + w, y, r)
  ctx.fill()
}

function onMove(ev: MouseEvent) {
  const rect = cv.value!.getBoundingClientRect()
  const x = ev.clientX - rect.left
  const y = ev.clientY - rect.top
  const cell = cells.find((c) => x >= c.x && x < c.x + c.s && y >= c.y && y < c.y + c.s)
  if (!cell) {
    tip.value = null
    return
  }
  const hv = heat.value[cell.inst.id] || [0, 0, 0]
  tip.value = {
    ...cell.inst,
    q: hv[0],
    e: hv[1],
    l: hv[2],
    ejected: endpoints.value[cell.inst.id]?.ejected,
    x: Math.min(x + 14, rect.width - 220),
    y: Math.min(y + 14, rect.height - 90),
  }
}

watch([instances, heat, endpoints, () => props.mode], draw)
onMounted(() => {
  ro = new ResizeObserver(draw)
  ro.observe(wrap.value!)
  draw()
})
onBeforeUnmount(() => ro?.disconnect())
</script>

<style scoped>
.hm {
  position: absolute;
  inset: 4px 16px 14px;
}
canvas {
  display: block;
}
.tip {
  position: absolute;
  pointer-events: none;
  min-width: 200px;
  padding: 8px 10px;
  background: rgba(7, 19, 31, 0.95);
  border: 1px solid var(--line);
  border-radius: var(--r-s);
  font-size: 12.5px;
  z-index: 5;
}
.tid {
  font-weight: 600;
  margin-bottom: 2px;
}
.trow {
  display: flex;
  gap: 10px;
  color: var(--text-2);
}
.bad {
  color: var(--c-error);
}
</style>
