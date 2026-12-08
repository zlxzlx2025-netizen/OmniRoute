<template>
  <div class="cc">
    <div class="head">
      <template v-if="rel">
        <span class="nm">{{ rel.name }}</span>
        <span :class="['st', rel.status]">{{ statusText }}</span>
        <span class="w num">{{ rel.strategy.weight }}%</span>
      </template>
      <span v-else class="nm dim">暂无灰度发布</span>
    </div>
    <p v-if="rel?.status_reason" class="reason">{{ rel.status_reason }}</p>
    <div class="legend">
      <span><i class="sw canary"></i>灰度 {{ rel?.canary_version || '' }}</span>
      <span><i class="sw base"></i>基线</span>
    </div>
    <div class="charts">
      <div class="c">
        <div class="ct">错误率</div>
        <div ref="e1" class="cv"></div>
      </div>
      <div class="c">
        <div class="ct">P99 延迟</div>
        <div ref="e2" class="cv"></div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useChart, darkAxis } from '../../lib/chart'
import { useLive } from '../../lib/live'

const { state, series } = useLive()
const e1 = ref<HTMLElement>()
const e2 = ref<HTMLElement>()

const rel = computed(() => state.releases[0])
const statusText = computed(
  () => ({ running: '进行中', paused: '已暂停', rolled_back: '已回滚', promoted: '已全量' })[rel.value?.status || 'running'],
)

function rolling(points: { c: number; e: number }[], win = 5) {
  return points.map((_, i) => {
    let c = 0
    let e = 0
    for (let k = Math.max(0, i - win + 1); k <= i; k++) {
      c += points[k].c
      e += points[k].e
    }
    return c ? +((e / c) * 100).toFixed(2) : null
  })
}

function opts(kind: 'err' | 'p99') {
  const pts = series.value.slice(-90)
  const cp = rel.value?.canary_pool || 'canary'
  const bp = rel.value?.baseline_pool || 'default'
  const canary = kind === 'err'
    ? rolling(pts.map((p) => ({ c: p.pools[cp]?.[0] ?? 0, e: p.pools[cp]?.[1] ?? 0 })))
    : pts.map((p) => (p.pools[cp]?.[0] ? p.pool_p99[cp] : null))
  const base = kind === 'err'
    ? rolling(pts.map((p) => ({ c: p.pools[bp]?.[0] ?? 0, e: p.pools[bp]?.[1] ?? 0 })))
    : pts.map((p) => (p.pools[bp]?.[0] ? p.pool_p99[bp] : null))
  return {
    animation: false,
    grid: { left: 40, right: 6, top: 6, bottom: 4 },
    xAxis: { type: 'category', show: false, data: pts.map((p) => p.ts), boundaryGap: false },
    yAxis: { type: 'value', ...darkAxis, min: 0, axisLabel: { ...darkAxis.axisLabel, formatter: kind === 'err' ? '{value}%' : '{value}' } },
    series: [
      { type: 'line', symbol: 'none', smooth: 0.3, connectNulls: true, data: base, lineStyle: { color: '#3fd0e0', width: 1.4 } },
      { type: 'line', symbol: 'none', smooth: 0.3, connectNulls: false, data: canary, lineStyle: { color: '#9b8cff', width: 2 } },
    ],
  }
}

const c1 = useChart(e1, (c) => c.setOption(opts('err')))
const c2 = useChart(e2, (c) => c.setOption(opts('p99')))
watch([series, rel], () => {
  c1.update()
  c2.update()
})
</script>

<style scoped>
.cc {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.head {
  display: flex;
  align-items: baseline;
  gap: 10px;
}
.nm {
  font-size: 14px;
  font-weight: 600;
}
.dim {
  color: var(--text-3);
  font-weight: 400;
}
.st {
  font-size: 12px;
  padding: 1px 8px;
  border-radius: 999px;
  border: 1px solid currentColor;
}
.st.running {
  color: var(--c-canary);
}
.st.paused {
  color: var(--text-2);
}
.st.rolled_back {
  color: var(--c-error);
}
.st.promoted {
  color: var(--c-ok);
}
.w {
  margin-left: auto;
  font-size: 26px;
  color: var(--c-canary);
}
.reason {
  margin: 4px 0 0;
  color: var(--c-error);
  font-size: 12.5px;
}
.legend {
  display: flex;
  gap: 14px;
  color: var(--text-2);
  font-size: 12px;
  margin: 6px 0 2px;
}
.sw {
  display: inline-block;
  width: 14px;
  height: 2px;
  vertical-align: middle;
  margin-right: 5px;
}
.sw.canary {
  background: var(--c-canary);
  height: 3px;
}
.sw.base {
  background: var(--c-flow);
}
.charts {
  flex: 1;
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
  min-height: 0;
}
.c {
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.ct {
  color: var(--text-3);
  font-size: 12px;
}
.cv {
  flex: 1;
  min-height: 0;
}
</style>
