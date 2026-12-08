<template>
  <div class="rpl">
    <div class="head">
      <button class="btn" :disabled="busy" @click="run">{{ busy ? '回放中…' : '回放验证' }}</button>
      <span class="muted">用网关最近收到的真实请求重放一遍，看新规则会让多少流量改变去向。</span>
    </div>
    <div v-if="err" class="notice bad">{{ err }}</div>
    <div v-else-if="res" class="result">
      <div class="nums">
        <div>
          <span class="n num">{{ res.samples }}</span>
          <span class="l">条真实请求</span>
        </div>
        <div>
          <span :class="['n', 'num', res.changed ? 'chg' : 'zero']">{{ res.changed }}</span>
          <span class="l">条去向改变（{{ pct }}）</span>
        </div>
        <div>
          <span class="n num">{{ res.elapsed_ms }}</span>
          <span class="l">毫秒</span>
        </div>
      </div>
      <ul v-if="res.transitions?.length" class="trans">
        <li v-for="t in res.transitions.slice(0, 4)" :key="t.from + t.to">
          <span class="from">{{ label(t.from) }}</span>
          <span class="arrow">⇒</span>
          <span class="to">{{ label(t.to) }}</span>
          <span class="c num">{{ t.count }}</span>
        </li>
      </ul>
      <div v-if="res.shadowed?.length" class="notice bad">
        发布后，以下规则将一次都不会再命中（被新规则完全遮蔽），请确认是否符合预期：{{ res.shadowed.map(ruleName).join('、') }}
      </div>
      <div v-else-if="res.changed === 0" class="notice info">最近的真实流量里没有请求会受影响。规则仍会对之后符合条件的请求生效。</div>
      <div v-if="res.examples?.length" class="ex">
        示例：
        <span v-for="(e, i) in res.examples.slice(0, 3)" :key="i" class="chip num">{{ e.msisdn || '无号码' }} {{ e.city }} {{ API_LABELS[e.path] || e.path }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Rule } from '../../lib/api'
import { ruleName } from '../../lib/live'
import { API_LABELS, poolLabel } from '../../lib/meta'

const props = defineProps<{ rule: Rule }>()
const busy = ref(false)
const res = ref<any>(null)
const err = ref('')

const pct = computed(() => (res.value?.samples ? ((res.value.changed / res.value.samples) * 100).toFixed(1) + '%' : '0%'))

function label(o: string) {
  const i = o.lastIndexOf(' → ')
  const rule = i >= 0 ? o.slice(0, i) : o
  const target = i >= 0 ? o.slice(i + 3) : ''
  const name = rule === props.rule.id ? props.rule.name || '这条新规则' : ruleName(rule)
  return `${name} → ${poolLabel(target)}`
}

async function run() {
  busy.value = true
  err.value = ''
  try {
    const r = await api.post('/api/replay-check', { rules: [props.rule] })
    if (r.errors?.length) {
      err.value = r.errors.map((e: any) => e.error).join('；')
      res.value = null
    } else res.value = r
  } catch (e: any) {
    err.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
.head {
  display: flex;
  align-items: center;
  gap: 12px;
}
.head .muted {
  font-size: 12.5px;
}
.result {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.nums {
  display: flex;
  gap: 36px;
}
.nums > div {
  display: flex;
  align-items: baseline;
  gap: 6px;
}
.n {
  font-size: 28px;
  line-height: 1;
}
.n.chg {
  color: #b45309;
}
.n.zero {
  color: #11895f;
}
.l {
  color: var(--text-2);
  font-size: 13px;
}
.trans {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 13px;
}
.trans li {
  display: grid;
  grid-template-columns: 1fr 24px 1fr 60px;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  background: var(--panel-2);
  border-radius: 6px;
}
.from {
  color: var(--text-2);
}
.to {
  font-weight: 600;
}
.arrow {
  color: var(--text-3);
  text-align: center;
}
.c {
  text-align: right;
  font-size: 16px;
}
.ex {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  color: var(--text-3);
  font-size: 12.5px;
}
</style>
