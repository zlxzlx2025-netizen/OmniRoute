<template>
  <div class="tp">
    <aside class="list">
      <input v-model="q" class="input" placeholder="搜索模板，例如 号段、渠道、限流" aria-label="搜索模板" />
      <div v-for="(items, cat) in grouped" :key="cat" class="cat">
        <div class="cat-l">{{ cat }}</div>
        <button v-for="t in items" :key="t.id" :class="['ti', { on: sel?.id === t.id }]" @click="pick(t)">
          <span class="tn">{{ t.name }}</span>
          <span class="te">{{ t.example }}</span>
        </button>
      </div>
    </aside>

    <section v-if="!sel" class="ws empty">
      <div>
        <h3>客户提出一个路由需求？</h3>
        <p>从左侧挑一个最接近的模板。填写参数后会立即生成规则，先试跑、再用真实流量回放验证，最后一键发布。右上角的计时会记录从出题到生效用了多久。</p>
      </div>
    </section>

    <section v-else class="ws">
      <header class="wh">
        <div>
          <h3>{{ sel.name }}</h3>
          <p class="muted">{{ sel.description }}</p>
        </div>
        <div :class="['watch', { done: doneAt }]" aria-live="polite">
          <span class="wl">{{ doneAt ? '从出题到生效' : '已用时' }}</span>
          <span class="wv num">{{ elapsed }}</span>
        </div>
      </header>

      <ol class="steps">
        <li class="step">
          <div class="sh"><span class="sn num">1</span>填写参数</div>
          <div class="params">
            <label v-for="p in sel.params" :key="p.key" class="field">
              <span>{{ p.label }}</span>
              <select v-if="p.type === 'pool'" v-model="params[p.key]" class="select">
                <option v-for="(pl, k) in POOLS" :key="k" :value="k">{{ pl.label }}</option>
              </select>
              <select v-else-if="p.type === 'city'" v-model="params[p.key]" class="select">
                <option v-for="c in cities" :key="c" :value="c">{{ c }}</option>
              </select>
              <select v-else-if="p.type === 'select'" v-model="params[p.key]" class="select">
                <option v-for="o in p.options" :key="o" :value="o">{{ CHANNELS[o] || o }}</option>
              </select>
              <input v-else v-model="params[p.key]" :type="p.type === 'number' ? 'number' : 'text'" :class="['input', { num: p.type === 'number' }]" />
              <span v-if="p.help" class="help">{{ p.help }}</span>
            </label>
          </div>
        </li>

        <li class="step">
          <div class="sh"><span class="sn num">2</span>生成的规则</div>
          <div v-if="renderErr" class="notice bad">{{ renderErr }}</div>
          <div v-else-if="rule" class="preview">
            <div class="grid2">
              <label class="field"><span>规则名称</span><input v-model="rule.name" class="input" /></label>
              <label class="field"><span>优先级</span><input v-model.number="rule.priority" type="number" class="input num" /></label>
            </div>
            <div class="kv"><span>条件</span><code class="code">{{ rule.match }}</code></div>
            <div class="kv"><span>命中后</span><b>{{ actionText(rule) }}</b></div>
            <div class="kv"><span>类型</span><span :class="['pill', rule.kind]">{{ rule.kind === 'route' ? '路由型' : '修饰型' }}</span></div>
          </div>
        </li>

        <li class="step">
          <div class="sh"><span class="sn num">3</span>验证</div>
          <template v-if="rule">
            <TryPanel :rule="rule" />
            <div class="sep"></div>
            <ReplayPanel :rule="rule" />
          </template>
        </li>

        <li class="step">
          <div class="sh"><span class="sn num">4</span>发布</div>
          <div class="pub">
            <button class="btn primary big" :disabled="!rule || publishing || !!doneAt" @click="publish">
              {{ doneAt ? '已发布' : publishing ? '发布中…' : '发布规则' }}
            </button>
            <span v-if="doneAt" class="ok">规则已推送到网关并生效，用时 {{ elapsed }}。可以到演示主舞台用对应身份办理一笔验证。</span>
            <span v-else class="muted">发布后立即推送到网关，不需要重启任何组件。</span>
          </div>
        </li>
      </ol>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { api, type Rule } from '../../lib/api'
import { useLive } from '../../lib/live'
import { POOLS } from '../../lib/meta'
import { actionText } from '../../lib/rules'
import { toast } from '../../lib/toast'
import TryPanel from './TryPanel.vue'
import ReplayPanel from './ReplayPanel.vue'

interface Param {
  key: string
  label: string
  type: string
  default: string
  options?: string[]
  help?: string
}
interface Template {
  id: string
  name: string
  category: string
  description: string
  example: string
  params: Param[]
}

const CHANNELS: Record<string, string> = { hall: '营业厅', app: 'App', web: '网页', service: '客服', agent: '代理商' }
const { refreshConfig } = useLive()
const templates = ref<Template[]>([])
const cities = ref<string[]>([])
const q = ref('')
const sel = ref<Template | null>(null)
const params = reactive<Record<string, string>>({})
const rule = ref<Rule | null>(null)
const renderErr = ref('')
const publishing = ref(false)
const startAt = ref(0)
const doneAt = ref(0)
const now = ref(Date.now())
let tick: number | undefined

const grouped = computed(() => {
  const out: Record<string, Template[]> = {}
  const s = q.value.trim()
  for (const t of templates.value) {
    if (s && !(t.name + t.description + t.example + t.category).includes(s)) continue
    ;(out[t.category] ||= []).push(t)
  }
  return out
})

const elapsed = computed(() => {
  if (!startAt.value) return '00:00'
  const ms = (doneAt.value || now.value) - startAt.value
  const s = Math.floor(ms / 1000)
  return `${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`
})

function pick(t: Template) {
  sel.value = t
  for (const k of Object.keys(params)) delete params[k]
  for (const p of t.params) params[p.key] = p.default
  rule.value = null
  doneAt.value = 0
  startAt.value = Date.now()
}

let rt: number | undefined
watch(
  params,
  () => {
    if (!sel.value) return
    clearTimeout(rt)
    rt = window.setTimeout(render, 200)
  },
  { deep: true },
)

async function render() {
  if (!sel.value) return
  try {
    const keepName = rule.value?.name
    const r = await api.post<Rule>(`/api/templates/${sel.value.id}/render`, { params })
    r.name = friendlyName(r.name)
    rule.value = r
    if (keepName && doneAt.value) rule.value.name = keepName
    renderErr.value = ''
  } catch (e: any) {
    renderErr.value = e.message
    rule.value = null
  }
}

// 把规则名称里的池代码、渠道代码换成中文
function friendlyName(name: string) {
  let out = name
  for (const [k, v] of Object.entries(POOLS)) out = out.replace(new RegExp(`(^|[\\s→])${k}(?=$|[\\s])`, 'g'), `$1${v.label}`)
  for (const [k, v] of Object.entries(CHANNELS)) out = out.replace(new RegExp(`(^|\\s)${k}(?=\\s|$)`, 'g'), `$1${v}`)
  return out
}

async function publish() {
  if (!rule.value) return
  publishing.value = true
  try {
    await api.post('/api/rules', rule.value)
    doneAt.value = Date.now()
    toast(`已发布：${rule.value.name}（用时 ${elapsed.value}）`)
    refreshConfig()
  } catch (e: any) {
    toast(e.message, 'bad', 5000)
  } finally {
    publishing.value = false
  }
}

onMounted(async () => {
  tick = window.setInterval(() => (now.value = Date.now()), 500)
  templates.value = await api.get('/api/templates')
  try {
    const seg = await api.get<any>('/api/datasets/msisdn_segments')
    cities.value = [...new Set(Object.values(seg.entries || {}).map((e: any) => e.city as string))]
  } catch {
    cities.value = ['南京', '苏州', '杭州']
  }
})
onBeforeUnmount(() => clearInterval(tick))
</script>

<style scoped>
.tp {
  display: grid;
  grid-template-columns: 300px 1fr;
  gap: 20px;
  align-items: start;
}
.list {
  position: sticky;
  top: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: calc(100vh - 160px);
  overflow: auto;
  padding-right: 4px;
}
.cat {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.cat-l {
  font-size: 12px;
  color: var(--text-3);
  padding: 12px 4px 4px;
}
.ti {
  display: flex;
  flex-direction: column;
  gap: 1px;
  text-align: left;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 8px;
  padding: 8px 10px;
}
.ti:hover {
  background: #fff;
  border-color: var(--line);
}
.ti.on {
  background: #fff;
  border-color: var(--accent);
  box-shadow: 0 0 0 1px var(--accent);
}
.tn {
  font-weight: 600;
  font-size: 14px;
}
.te {
  font-size: 12px;
  color: var(--text-3);
  line-height: 1.5;
}
.ws {
  min-width: 0;
}
.ws.empty {
  display: grid;
  place-items: center;
  min-height: 420px;
  border: 1px dashed #cfd8e4;
  border-radius: var(--r-l);
  text-align: center;
}
.ws.empty > div {
  max-width: 34em;
}
.ws.empty h3 {
  margin: 0 0 8px;
  font-size: 18px;
}
.ws.empty p {
  margin: 0;
  color: var(--text-2);
  line-height: 1.8;
}
.wh {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 20px;
  margin-bottom: 14px;
}
.wh h3 {
  margin: 0;
  font-size: 20px;
}
.wh p {
  margin: 4px 0 0;
}
.watch {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  padding: 8px 16px;
  border-radius: 12px;
  background: #0b1a2b;
  color: #e6f1fa;
  min-width: 150px;
}
.watch.done {
  background: #0f7a55;
}
.wl {
  font-size: 12px;
  opacity: 0.75;
}
.wv {
  font-size: 34px;
  line-height: 1.1;
}
.steps {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.step {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  padding: 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sh {
  display: flex;
  align-items: center;
  gap: 10px;
  font-weight: 600;
}
.sn {
  display: inline-grid;
  place-items: center;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: 15px;
}
.params {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: 12px;
}
.preview {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.kv {
  display: grid;
  grid-template-columns: 70px 1fr;
  align-items: baseline;
  gap: 10px;
  font-size: 13.5px;
}
.kv > .pill {
  justify-self: start;
}
.kv > span:first-child {
  color: var(--text-3);
  font-size: 12.5px;
}
.sep {
  border-top: 1px dashed var(--line);
}
.pub {
  display: flex;
  align-items: center;
  gap: 16px;
}
.btn.big {
  height: 42px;
  padding: 0 28px;
  font-size: 15px;
}
.ok {
  color: #0d6b4b;
  font-size: 13.5px;
}
</style>
