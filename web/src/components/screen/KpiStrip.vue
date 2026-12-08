<template>
  <div class="kpis">
    <div class="kpi wide">
      <div class="label">实时流量</div>
      <div class="val"><span class="num n">{{ fmtNum(s1?.total_qps ?? 0) }}</span><span class="u">QPS</span></div>
      <svg class="spark" viewBox="0 0 160 36" preserveAspectRatio="none" aria-hidden="true">
        <polyline :points="spark" fill="none" stroke="#3fd0e0" stroke-width="1.6" />
      </svg>
    </div>
    <div class="kpi">
      <div class="label">成功率</div>
      <div :class="['val', successTone]"><span class="num n">{{ success }}</span><span class="u">%</span></div>
      <div class="foot">近 10 秒</div>
    </div>
    <div class="kpi">
      <div class="label">业务 P99</div>
      <div class="val"><span class="num n">{{ fmtNum(s10?.all.p99_ms ?? 0) }}</span><span class="u">ms</span></div>
      <div class="foot">P50 <span class="num">{{ fmtNum(s10?.all.p50_ms ?? 0) }}</span> ms</div>
    </div>
    <div class="kpi vip">
      <div class="label">VIP 号码成功率</div>
      <div class="val"><span class="num n">{{ vipSuccess }}</span><span class="u">%</span></div>
      <div class="foot"><span class="num">{{ fmtNum(s10?.pools?.vip?.qps ?? 0, 1) }}</span> QPS</div>
    </div>
    <div class="kpi">
      <div class="label">被限流</div>
      <div :class="['val', (s10?.ratelimited ?? 0) > 0 ? 'warn' : '']">
        <span class="num n">{{ fmtNum((s10?.ratelimited ?? 0) / 10, 1) }}</span><span class="u">次/秒</span>
      </div>
      <div class="foot">蜜罐 <span class="num">{{ fmtNum(s10?.pools?.honeypot?.qps ?? 0, 1) }}</span> QPS</div>
    </div>
    <div class="kpi">
      <div class="label">熔断摘除</div>
      <div :class="['val', state.ejected > 0 ? 'bad' : '']">
        <span class="num n">{{ state.ejected }}</span><span class="u">/ {{ fmtNum(instances.length) }} 台</span>
      </div>
      <div class="foot">配置版本 <span class="num">v{{ state.configVersion }}</span> · {{ enabledRules }} 条规则</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useLive } from '../../lib/live'
import { fmtNum } from '../../lib/format'

const { state, series, instances } = useLive()
const s1 = computed(() => state.s1)
const s10 = computed(() => state.s10)
const enabledRules = computed(() => state.rules.filter((r) => r.enabled).length)

const success = computed(() => {
  const a = s10.value?.all
  if (!a || !a.count) return '—'
  return ((1 - a.error_rate) * 100).toFixed(2)
})
const successTone = computed(() => {
  const r = s10.value?.all.error_rate ?? 0
  return r > 0.05 ? 'bad' : r > 0.005 ? 'warn' : 'good'
})
const vipSuccess = computed(() => {
  const v = s10.value?.pools?.vip
  if (!v || !v.count) return '—'
  return ((1 - v.error_rate) * 100).toFixed(2)
})
const spark = computed(() => {
  const pts = series.value.slice(-60)
  if (!pts.length) return ''
  const max = Math.max(1, ...pts.map((p) => p.qps))
  return pts.map((p, i) => `${(i / Math.max(1, pts.length - 1)) * 160},${34 - (p.qps / max) * 30}`).join(' ')
})
</script>

<style scoped>
.kpis {
  display: grid;
  grid-template-columns: 1.5fr repeat(5, 1fr);
  height: 100%;
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  background: rgba(16, 36, 56, 0.55);
}
.kpi {
  position: relative;
  padding: 14px 20px;
  border-left: 1px solid var(--line-soft);
  display: flex;
  flex-direction: column;
  justify-content: center;
  min-width: 0;
}
.kpi:first-child {
  border-left: none;
}
.label {
  color: var(--text-2);
  font-size: 13px;
}
.val {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin: 2px 0;
}
.n {
  font-size: clamp(30px, 2.6vw, 48px);
  font-weight: 500;
  line-height: 1.05;
}
.u {
  color: var(--text-3);
  font-size: 13px;
  white-space: nowrap;
}
.foot {
  color: var(--text-3);
  font-size: 12.5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.good .n {
  color: var(--c-ok);
}
.warn .n {
  color: var(--c-vip);
}
.bad .n {
  color: var(--c-error);
}
.vip .n {
  color: var(--c-vip);
}
.spark {
  position: absolute;
  right: 18px;
  bottom: 16px;
  width: 42%;
  height: 40px;
  opacity: 0.9;
}
</style>
