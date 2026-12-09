<template>
  <div class="screen theme-dark">
    <header class="top">
      <router-link to="/" class="brand" title="返回首页">
        <svg class="mark" viewBox="0 0 32 32" aria-hidden="true">
          <path d="M6 16h7M19 16h7M16 6v7M16 19v7" stroke="#3FD0E0" stroke-width="2.4" stroke-linecap="round" />
          <circle cx="16" cy="16" r="3.6" fill="#F2B33D" />
        </svg>
        <span class="name">OmniRoute</span>
        <span class="sub">智能流量调度 · 监控大屏</span>
      </router-link>
      <ScenarioProgress class="center" />
      <div class="right">
        <span :class="['conn', state.connected ? 'on' : 'off']"></span>
        <span class="clock num">{{ clock }}</span>
      </div>
    </header>

    <div :class="['kpi-row', { focused: is('kpi'), dimmed: dim('kpi') }]">
      <KpiStrip />
    </div>

    <ScreenPanel class="heat" title="2000 个实例实时状态" :hint="heatHint" :focused="is('heatmap')" :dimmed="dim('heatmap')">
      <template #tools>
        <div class="seg" role="tablist" aria-label="着色方式">
          <button v-for="m in modes" :key="m.id" :class="{ on: mode === m.id }" role="tab" :aria-selected="mode === m.id" @click="mode = m.id">
            {{ m.label }}
          </button>
        </div>
      </template>
      <Heatmap :mode="mode" />
    </ScreenPanel>

    <div class="side">
      <ScreenPanel class="rules" title="规则命中" hint="每秒请求数，近 10 秒" :focused="is('rules')" :dimmed="dim('rules')">
        <RuleShare />
      </ScreenPanel>
      <ScreenPanel class="canary" title="灰度对比" hint="灰度池与基线池同一时刻对比" :focused="is('canary')" :dimmed="dim('canary')">
        <CanaryCompare />
      </ScreenPanel>
    </div>

    <ReplayCallout />

    <div class="bottom">
      <ScreenPanel title="流量构成与延迟" hint="虚线竖线标记关键事件" :focused="is('traffic')" :dimmed="dim('traffic')">
        <TrafficChart />
      </ScreenPanel>
      <ScreenPanel title="实时决策链" hint="抽样展示，金色为讲解者发起的请求" :focused="is('stream')" :dimmed="dim('stream')">
        <DecisionStream />
      </ScreenPanel>
      <ScreenPanel title="事件时间线" :focused="is('events')" :dimmed="dim('events')">
        <EventTimeline />
      </ScreenPanel>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useLive } from '../lib/live'
import ScreenPanel from '../components/screen/ScreenPanel.vue'
import KpiStrip from '../components/screen/KpiStrip.vue'
import Heatmap from '../components/screen/Heatmap.vue'
import RuleShare from '../components/screen/RuleShare.vue'
import CanaryCompare from '../components/screen/CanaryCompare.vue'
import TrafficChart from '../components/screen/TrafficChart.vue'
import DecisionStream from '../components/screen/DecisionStream.vue'
import EventTimeline from '../components/screen/EventTimeline.vue'
import ScenarioProgress from '../components/shared/ScenarioProgress.vue'
import ReplayCallout from '../components/screen/ReplayCallout.vue'

const { state } = useLive()
const mode = ref<'health' | 'latency' | 'version'>('health')
const modes = [
  { id: 'health' as const, label: '健康与负载' },
  { id: 'latency' as const, label: '延迟' },
  { id: 'version' as const, label: '版本' },
]
const heatHint = computed(
  () => ({ health: '颜色越亮流量越大，红色为出错，带斜线为已熔断', latency: '绿色快、琥珀色慢、红色很慢', version: '青色 v1 · 紫色 v2 · 灰色 v0' })[mode.value],
)

const focus = computed(() => {
  const sc = state.scenario
  if (!sc || !sc.focus?.length) return [] as string[]
  return sc.focus
})
const is = (k: string) => focus.value.includes(k)
const dim = (k: string) => focus.value.length > 0 && !focus.value.includes(k)

const clock = ref('')
let t: number | undefined
function tick() {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  clock.value = `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
onMounted(() => {
  tick()
  t = window.setInterval(tick, 1000)
})
onBeforeUnmount(() => clearInterval(t))
</script>

<style scoped>
.screen {
  height: 100vh;
  min-height: 720px;
  display: grid;
  grid-template-columns: 1.75fr 1fr;
  grid-template-rows: 60px clamp(96px, 11vh, 120px) minmax(0, 1fr) minmax(0, 0.72fr);
  grid-template-areas:
    'top top'
    'kpi kpi'
    'heat side'
    'bottom bottom';
  gap: 12px;
  padding: 10px 14px 14px;
  background:
    radial-gradient(1400px 700px at 70% -20%, rgba(63, 208, 224, 0.08), transparent 60%),
    var(--bg);
  overflow: hidden;
}
.top {
  grid-area: top;
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--text);
  text-decoration: none;
}
.mark {
  width: 26px;
  height: 26px;
}
.name {
  font-family: var(--font-latin);
  font-weight: 500;
  font-size: 18px;
}
.sub {
  color: var(--text-3);
  font-size: 13px;
}
.right {
  justify-self: end;
  display: flex;
  align-items: center;
  gap: 10px;
}
.clock {
  font-size: 24px;
  color: var(--text-2);
}
.conn {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.conn.on {
  background: var(--c-ok);
  box-shadow: 0 0 8px var(--c-ok);
}
.conn.off {
  background: var(--c-error);
}
.kpi-row {
  grid-area: kpi;
  border-radius: var(--r-m);
  transition: opacity 0.5s, box-shadow 0.5s;
}
.kpi-row.focused {
  box-shadow: 0 0 0 1px rgba(63, 208, 224, 0.75), 0 0 32px rgba(63, 208, 224, 0.18);
}
.kpi-row.dimmed {
  opacity: 0.5;
}
.heat {
  grid-area: heat;
}
.side {
  grid-area: side;
  display: grid;
  grid-template-rows: 1.15fr 1fr;
  gap: 12px;
  min-height: 0;
}
.bottom {
  grid-area: bottom;
  display: grid;
  grid-template-columns: 1fr 1.15fr 0.85fr;
  gap: 12px;
  min-height: 0;
}
.seg {
  display: inline-flex;
  border: 1px solid var(--line);
  border-radius: 999px;
  padding: 2px;
}
.seg button {
  border: none;
  background: transparent;
  color: var(--text-2);
  font-size: 12.5px;
  padding: 3px 12px;
  border-radius: 999px;
}
.seg button.on {
  background: var(--panel-2);
  color: var(--text);
}
</style>
