<template>
  <ol class="rules">
    <li v-for="r in rows" :key="r.id">
      <div class="top">
        <span class="name">{{ r.name }}</span>
        <span class="to" :style="{ color: r.color }">{{ r.target }}</span>
        <span class="q num">{{ fmtNum(r.qps, r.qps < 10 ? 1 : 0) }}</span>
      </div>
      <div class="bar"><span :style="{ width: r.pct + '%', background: r.color }"></span></div>
    </li>
    <li v-if="!rows.length" class="empty">等待流量…</li>
  </ol>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useLive, ruleById } from '../../lib/live'
import { poolColor, poolLabel } from '../../lib/meta'
import { fmtNum } from '../../lib/format'

const { state } = useLive()

const rows = computed(() => {
  const m = state.s10?.rules || {}
  const total = Object.values(m).reduce((a, b) => a + b, 0) || 1
  return Object.entries(m)
    .map(([id, qps]) => {
      const rule = ruleById(id)
      const t = rule?.action?.target
      const pool = t?.pool || (t?.selector ? 'default' : '')
      let target = t?.pool ? poolLabel(t.pool) : t?.selector ? '标签子集' : t?.instance ? '指定实例' : rule?.action?.reject ? '直接拒绝' : ''
      return {
        id,
        name: rule?.name || id,
        qps,
        pct: Math.max(1.5, (qps / total) * 100),
        target: target ? '→ ' + target : '',
        color: rule?.action?.reject ? '#ff5a5f' : poolColor(pool),
      }
    })
    .sort((a, b) => b.qps - a.qps)
    .slice(0, 7)
})
</script>

<style scoped>
.rules {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.top {
  display: flex;
  align-items: baseline;
  gap: 8px;
  font-size: 13.5px;
}
.name {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.to {
  font-size: 12px;
  white-space: nowrap;
}
.q {
  margin-left: auto;
  font-size: 16px;
  color: var(--text);
}
.bar {
  height: 4px;
  margin-top: 4px;
  background: rgba(31, 59, 87, 0.6);
  border-radius: 2px;
  overflow: hidden;
}
.bar span {
  display: block;
  height: 100%;
  border-radius: 2px;
  transition: width 0.8s ease;
}
.empty {
  color: var(--text-3);
}
</style>
