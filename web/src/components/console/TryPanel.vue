<template>
  <div class="try">
    <div class="row">
      <label class="field">
        <span>模拟身份</span>
        <select v-model="personaId" class="select">
          <option v-for="p in PERSONAS" :key="p.id" :value="p.id">{{ p.label }}（{{ p.msisdn }}）</option>
          <option value="custom">自定义号码</option>
        </select>
      </label>
      <label v-if="personaId === 'custom'" class="field">
        <span>号码</span>
        <input v-model="msisdn" class="input num" placeholder="13910010008" />
      </label>
      <label class="field">
        <span>请求</span>
        <select v-model="path" class="select">
          <option v-for="(label, p) in API_LABELS" :key="p" :value="p">{{ label }}</option>
        </select>
      </label>
      <label class="field">
        <span>渠道</span>
        <select v-model="channel" class="select">
          <option value="">按身份默认</option>
          <option v-for="c in ['app', 'web', 'hall', 'service', 'agent']" :key="c" :value="c">{{ c }}</option>
        </select>
      </label>
      <button class="btn" :disabled="busy" @click="run">{{ busy ? '试跑中…' : '试跑' }}</button>
    </div>

    <div v-if="err" class="notice bad">{{ err }}</div>
    <div v-else-if="res" :class="['notice', hitDraft ? 'ok' : 'info']">
      <template v-if="hitDraft">命中这条规则</template>
      <template v-else>命中的是「{{ ruleName(res.decision.route_rule) }}」，不是这条规则</template>
      → {{ targetLine }}
      <span class="sub">
        号码 {{ res.decision.fields.msisdn || '—' }}，{{ res.decision.fields.city || '归属地未知' }}，渠道 {{ res.decision.fields.channel }}，决策耗时 {{ res.decision.eval_us.toFixed(1) }} 微秒
      </span>
      <span v-if="res.decision.release?.hit" class="sub">灰度：{{ res.decision.release.reason }}，改投灰度池</span>
      <span v-if="res.decision.modifiers?.length" class="sub">叠加修饰规则：{{ res.decision.modifiers.map(ruleName).join('、') }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Rule } from '../../lib/api'
import { PERSONAS, personaById } from '../../lib/hero'
import { ruleName } from '../../lib/live'
import { API_LABELS, poolLabel } from '../../lib/meta'

const props = defineProps<{ rule: Rule }>()
const personaId = ref('nanjing')
const msisdn = ref('')
const path = ref('/api/order/submit')
const channel = ref('')
const busy = ref(false)
const res = ref<any>(null)
const err = ref('')

const hitDraft = computed(() => {
  const d = res.value?.decision
  return d && (d.route_rule === props.rule.id || d.modifiers?.includes(props.rule.id))
})
const targetLine = computed(() => {
  const d = res.value?.decision
  if (!d) return ''
  if (d.reject) return `直接返回 ${d.reject.status}`
  const t = res.value.target
  if (!t) return '无目标'
  const name = t.pool ? poolLabel(t.pool) : t.selector ? '标签子集' : t.instance
  return `${name}（${t.candidates} 台候选实例）`
})

async function run() {
  busy.value = true
  err.value = ''
  try {
    const p = personaId.value === 'custom' ? null : personaById(personaId.value)
    const headers: Record<string, string> = { 'User-Agent': 'Mozilla/5.0 OmniApp/6.1', ...(p?.headers || {}) }
    headers['X-MSISDN'] = p ? p.msisdn : msisdn.value
    if (channel.value) headers['X-Channel'] = channel.value
    const method = path.value.includes('order') ? 'POST' : 'GET'
    const r = await api.post('/api/dry-run', {
      method,
      path: path.value,
      headers,
      body: method === 'POST' ? { order: { msisdn: headers['X-MSISDN'], amount: 199 } } : null,
      rules: [props.rule],
    })
    if (!r.ok) {
      err.value = (r.errors || []).map((e: any) => e.error).join('；')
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
.row {
  display: grid;
  grid-template-columns: 1.4fr 1fr 1fr auto;
  gap: 10px;
  align-items: end;
}
.row:has(.field:nth-child(4)) {
  grid-template-columns: 1.4fr 1fr 1fr 1fr auto;
}
.notice {
  margin-top: 12px;
}
.sub {
  display: block;
  font-size: 12.5px;
  opacity: 0.85;
  margin-top: 2px;
}
</style>
