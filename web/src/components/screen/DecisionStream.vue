<template>
  <div class="ds">
    <table>
      <thead>
        <tr>
          <th>时间</th>
          <th>身份</th>
          <th>号码</th>
          <th>命中规则</th>
          <th>目标实例</th>
          <th>数据库</th>
          <th class="r">耗时</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="t in rows" :key="t.trace_id" :class="{ hero: t.hero, err: t.status !== 'ok' }">
          <td class="num">{{ fmtTime(t.start_ms) }}</td>
          <td>{{ PERSONA_LABELS[t.persona] || t.persona }}</td>
          <td class="num">{{ t.msisdn || '—' }}</td>
          <td class="rule">{{ ruleName(t.rule) }}</td>
          <td>
            <i class="chip" :style="{ background: poolColor(t.pool) }"></i>
            <span class="num">{{ t.instance || statusText(t) }}</span>
          </td>
          <td>{{ DB_NODES[t.db]?.label || '—' }}</td>
          <td class="r num">{{ fmtMs(t.duration_ms) }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { api, type TraceSummary } from '../../lib/api'
import { ruleName } from '../../lib/live'
import { DB_NODES, PERSONA_LABELS, poolColor } from '../../lib/meta'
import { fmtMs, fmtTime } from '../../lib/format'

const rows = ref<TraceSummary[]>([])
let timer: number | undefined

function statusText(t: TraceSummary) {
  return ({ ratelimited: '已限流', rejected: '已拒绝', error: '失败', timeout: '超时' } as any)[t.status] || t.status
}

async function load() {
  try {
    rows.value = (await api.get<TraceSummary[]>('/obs/api/traces?limit=12')) || []
  } catch {
    /* ignore */
  }
}
onMounted(() => {
  load()
  timer = window.setInterval(load, 1500)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<style scoped>
.ds {
  position: absolute;
  inset: 0 12px 8px;
  overflow: hidden;
}
table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  table-layout: fixed;
}
th {
  text-align: left;
  font-weight: 500;
  color: var(--text-3);
  font-size: 12px;
  padding: 2px 6px 6px;
  border-bottom: 1px solid var(--line);
}
th:nth-child(1) {
  width: 64px;
}
th:nth-child(2) {
  width: 66px;
}
th:nth-child(3) {
  width: 96px;
}
th:nth-child(6) {
  width: 58px;
}
th:nth-child(7) {
  width: 64px;
}
td {
  padding: 5px 6px;
  border-bottom: 1px solid var(--line-soft);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--text-2);
}
td.rule {
  color: var(--text);
}
.r {
  text-align: right;
}
.chip {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 2px;
  margin-right: 6px;
}
tr.hero td {
  background: rgba(242, 179, 61, 0.1);
  color: var(--text);
}
tr.hero td:first-child {
  box-shadow: inset 2px 0 0 var(--c-vip);
}
tr.err td.rule,
tr.err td:nth-child(5) {
  color: var(--c-error);
}
</style>
