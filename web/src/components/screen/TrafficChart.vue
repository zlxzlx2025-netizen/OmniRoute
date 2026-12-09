<template>
  <div ref="el" class="chart"></div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useChart, darkAxis } from '../../lib/chart'
import { useLive } from '../../lib/live'
import { POOLS, LEVEL_COLORS } from '../../lib/meta'
import { fmtTime } from '../../lib/format'

const { series, state } = useLive()
const el = ref<HTMLElement>()
const POOL_ORDER = ['default', 'newsys', 'vip', 'canary', 'legacy', 'honeypot']
const MARK_TYPES = ['fault_injected', 'fault_reset', 'auto_rollback', 'scaled', 'rule_published', 'release_changed', 'panic_mode', 'demo_reset']

const { update } = useChart(el, (c) => {
  const pts = series.value.slice(-120)
  const xs = pts.map((p) => fmtTime(p.ts * 1000))
  const first = pts.length ? pts[0].ts * 1000 : 0
  const marks: any[] = []
  const seen = new Set<string>()
  for (const e of state.events) {
    if (!MARK_TYPES.includes(e.type) || e.ts < first) continue
    const x = fmtTime(Math.floor(e.ts / 1000) * 1000)
    if (seen.has(x) || !xs.includes(x)) continue
    seen.add(x)
    marks.push({ xAxis: x, lineStyle: { color: LEVEL_COLORS[e.level || 'info'], type: 'dashed', width: 1 }, label: { show: false } })
  }
  const poolSeries = POOL_ORDER.map((p, i) => ({
    name: POOLS[p].label,
    type: 'line',
    stack: 'qps',
    smooth: 0.3,
    symbol: 'none',
    lineStyle: { width: 1, color: POOLS[p].color },
    areaStyle: { color: POOLS[p].color, opacity: 0.28 },
    data: pts.map((pt) => pt.pools[p]?.[0] ?? 0),
    markLine: i === 0 ? { symbol: 'none', silent: true, data: marks, animation: false } : undefined,
  }))
  c.setOption(
    {
      animation: false,
      grid: { left: 44, right: 46, top: 12, bottom: 22 },
      tooltip: {
        trigger: 'axis',
        backgroundColor: 'rgba(7,19,31,0.95)',
        borderColor: '#1f3b57',
        textStyle: { color: '#e6f1fa', fontSize: 12 },
      },
      xAxis: { type: 'category', data: xs, boundaryGap: false, ...darkAxis, splitLine: { show: false }, axisLabel: { ...darkAxis.axisLabel, interval: 29 } },
      yAxis: [
        { type: 'value', name: '', ...darkAxis, minInterval: 1 },
        { type: 'value', ...darkAxis, splitLine: { show: false }, axisLabel: { ...darkAxis.axisLabel, formatter: '{value}ms' } },
      ],
      series: [
        ...poolSeries,
        {
          name: '业务 P99',
          type: 'line',
          yAxisIndex: 1,
          smooth: 0.3,
          symbol: 'none',
          lineStyle: { width: 1.5, color: '#e6f1fa', type: 'dashed' },
          data: pts.map((pt) => pt.p99_ms),
        },
      ],
    },
    { notMerge: false },
  )
})

watch(series, update)
</script>

<style scoped>
.chart {
  position: absolute;
  inset: 0 8px 6px;
}
</style>
