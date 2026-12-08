<template>
  <div class="overlay" @click.self="emit('close')">
    <aside class="drawer" role="dialog" aria-modal="true" :aria-label="isNew ? '新建规则' : '编辑规则'">
      <header class="dh">
        <h3>{{ isNew ? '新建规则' : '编辑规则' }}</h3>
        <div class="seg">
          <button :class="{ on: view === 'form' }" @click="toForm">表单</button>
          <button :class="{ on: view === 'json' }" @click="toJson">JSON</button>
        </div>
        <button class="x" aria-label="关闭" @click="emit('close')">×</button>
      </header>

      <div class="db">
        <template v-if="view === 'form'">
          <section class="sec">
            <div class="grid2">
              <label class="field"><span>名称</span><input v-model="r.name" class="input" placeholder="例如：南京营业厅走新系统" /></label>
              <label class="field"><span>规则 ID</span><input v-model="r.id" class="input code-input" :disabled="!isNew" /></label>
            </div>
            <div class="grid3">
              <div class="field">
                <span>类型</span>
                <div class="seg">
                  <button :class="{ on: r.kind === 'route' }" @click="setKind('route')">路由型</button>
                  <button :class="{ on: r.kind === 'modifier' }" @click="setKind('modifier')">修饰型</button>
                </div>
              </div>
              <label class="field"><span>优先级</span><input v-model.number="r.priority" type="number" class="input num" /></label>
              <label class="field">
                <span>有效期</span>
                <select v-model="ttl" class="select">
                  <option value="">长期有效</option>
                  <option value="30">30 分钟后失效</option>
                  <option value="120">2 小时后失效</option>
                  <option value="1440">24 小时后失效</option>
                </select>
              </label>
            </div>
            <label class="field"><span>说明</span><input v-model="r.description" class="input" placeholder="这条规则解决什么问题" /></label>
          </section>

          <section class="sec">
            <h4>条件</h4>
            <textarea v-model="r.match" class="textarea code-input" rows="3" placeholder="例如：city == '南京' && channel == 'hall'" spellcheck="false"></textarea>
            <div :class="['check', check.ok ? 'ok' : 'bad']" v-if="r.match">
              {{ check.ok ? '条件有效' + (check.refs?.length ? '，引用了 ' + check.refs.join('、') : '') : check.error }}
            </div>
            <div class="hints">
              <button v-for="f in FIELD_HINTS" :key="f.name" class="chip" :title="f.desc" @click="insert(f.name)">
                <code>{{ f.name }}</code><span class="muted">{{ f.desc }}</span>
              </button>
            </div>
          </section>

          <section class="sec">
            <h4>命中后</h4>
            <template v-if="r.kind === 'route'">
              <div class="field">
                <span>去向</span>
                <div class="seg">
                  <button v-for="t in targetTypes" :key="t.id" :class="{ on: ttype === t.id }" @click="setTarget(t.id)">{{ t.label }}</button>
                </div>
              </div>
              <div class="grid2">
                <label v-if="ttype === 'pool'" class="field">
                  <span>目标池</span>
                  <select v-model="r.action.target!.pool" class="select">
                    <option v-for="(p, k) in POOLS" :key="k" :value="k">{{ p.label }}</option>
                  </select>
                </label>
                <label v-if="ttype === 'selector'" class="field">
                  <span>标签表达式</span>
                  <input v-model="r.action.target!.selector" class="input code-input" placeholder="pool == 'default' && zone == 'az2'" />
                  <span class="help">可用标签：pool、zone、version、machine、id</span>
                </label>
                <label v-if="ttype === 'instance'" class="field">
                  <span>实例 ID</span>
                  <input v-model="r.action.target!.instance" class="input code-input" placeholder="default-az1-0001" />
                </label>
                <template v-if="ttype === 'reject'">
                  <label class="field"><span>返回状态码</span><input v-model.number="r.action.reject!.status" type="number" class="input num" /></label>
                  <label class="field"><span>提示语</span><input v-model="r.action.reject!.body" class="input" /></label>
                </template>
                <label v-if="ttype !== 'reject'" class="field">
                  <span>负载均衡</span>
                  <select v-model="r.action.lb" class="select">
                    <option v-for="(l, k) in LB_LABELS" :key="k" :value="k">{{ l }}</option>
                  </select>
                </label>
                <label v-if="ttype !== 'reject' && (r.action.lb === 'maglev' || r.action.lb === 'bounded_hash')" class="field">
                  <span>哈希字段</span>
                  <input v-model="r.action.hash_key" class="input code-input" placeholder="msisdn" />
                </label>
                <label v-if="ttype !== 'reject'" class="field">
                  <span>兜底池（目标不可用时）</span>
                  <select v-model="fallbackPool" class="select">
                    <option value="">不兜底</option>
                    <option v-for="(p, k) in POOLS" :key="k" :value="k">{{ p.label }}</option>
                  </select>
                </label>
              </div>
            </template>

            <div class="field">
              <span>{{ r.kind === 'route' ? '附加动作' : '动作' }}</span>
              <div class="addons">
                <label class="opt"><input v-model="on.ratelimit" type="checkbox" /> 限流</label>
                <label class="opt"><input v-model="on.fault" type="checkbox" /> 故障注入</label>
                <label class="opt"><input v-model="on.mirror" type="checkbox" /> 镜像</label>
                <label class="opt"><input v-model="on.lane" type="checkbox" /> 泳道标签</label>
                <label v-if="r.kind === 'route'" class="opt"><input v-model="on.retry" type="checkbox" /> 失败重试</label>
              </div>
            </div>
            <div class="grid3 addon-fields">
              <label v-if="on.ratelimit" class="field"><span>限流 QPS</span><input v-model.number="rl.qps" type="number" class="input num" /></label>
              <template v-if="on.fault">
                <label class="field"><span>注入延迟（毫秒）</span><input v-model.number="ft.delay_ms" type="number" class="input num" /></label>
                <label class="field"><span>作用比例（%）</span><input v-model.number="ft.percent" type="number" class="input num" /></label>
              </template>
              <template v-if="on.mirror">
                <label class="field">
                  <span>镜像到</span>
                  <select v-model="mr.pool" class="select">
                    <option v-for="(p, k) in POOLS" :key="k" :value="k">{{ p.label }}</option>
                  </select>
                </label>
                <label class="field"><span>镜像比例（%）</span><input v-model.number="mr.percent" type="number" class="input num" /></label>
              </template>
              <label v-if="on.lane" class="field"><span>泳道</span><input v-model="lane" class="input code-input" placeholder="vip" /></label>
              <label v-if="on.retry" class="field"><span>最多重试次数</span><input v-model.number="retryMax" type="number" class="input num" /></label>
            </div>
            <div v-if="r.kind === 'route'" class="field">
              <span>豁免</span>
              <div class="addons">
                <label v-for="(l, k) in SKIP_LABELS" :key="k" class="opt"><input v-model="skip" type="checkbox" :value="k" /> {{ l }}</label>
              </div>
            </div>
          </section>
        </template>

        <section v-else class="sec">
          <textarea v-model="json" class="textarea code-input jsonbox" spellcheck="false"></textarea>
          <div v-if="jsonErr" class="check bad">{{ jsonErr }}</div>
        </section>

        <section class="sec">
          <h4>保存前验证</h4>
          <TryPanel :rule="built" />
          <div class="gap"></div>
          <ReplayPanel :rule="built" />
        </section>
      </div>

      <footer class="df">
        <span v-if="saveErr" class="err">{{ saveErr }}</span>
        <span class="grow"></span>
        <button class="btn" @click="emit('close')">取消</button>
        <button class="btn primary" :disabled="saving" @click="save">{{ saving ? '发布中…' : isNew ? '发布规则' : '保存并发布' }}</button>
      </footer>
    </aside>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { api, type Rule } from '../../lib/api'
import { useLive } from '../../lib/live'
import { POOLS, LB_LABELS } from '../../lib/meta'
import { FIELD_HINTS, SKIP_LABELS } from '../../lib/rules'
import { toast } from '../../lib/toast'
import TryPanel from './TryPanel.vue'
import ReplayPanel from './ReplayPanel.vue'

const props = defineProps<{ rule: Rule; isNew: boolean }>()
const emit = defineEmits<{ close: []; saved: [Rule] }>()
const { refreshConfig } = useLive()

const r = reactive<Rule>(JSON.parse(JSON.stringify(props.rule)))
r.action ||= {}
const view = ref<'form' | 'json'>('form')
const json = ref('')
const jsonErr = ref('')
const saving = ref(false)
const saveErr = ref('')
const ttl = ref('')

const targetTypes = [
  { id: 'pool', label: '按池' },
  { id: 'selector', label: '按标签' },
  { id: 'instance', label: '指定实例' },
  { id: 'reject', label: '直接拒绝' },
] as const
const ttype = ref<string>(r.action.reject ? 'reject' : r.action.target?.instance ? 'instance' : r.action.target?.selector ? 'selector' : 'pool')
const fallbackPool = ref(r.fallback?.pool || '')
const on = reactive({
  ratelimit: !!r.action.ratelimit,
  fault: !!r.action.fault,
  mirror: !!r.action.mirror,
  lane: !!r.action.lane,
  retry: !!r.policy?.retry,
})
const rl = reactive({ qps: r.action.ratelimit?.qps ?? 100, burst: r.action.ratelimit?.burst ?? 20 })
const ft = reactive({ delay_ms: r.action.fault?.delay_ms ?? 300, percent: r.action.fault?.percent ?? 100 })
const mr = reactive({ pool: r.action.mirror?.pool ?? 'newsys', percent: r.action.mirror?.percent ?? 20 })
const lane = ref(r.action.lane || '')
const retryMax = ref(r.policy?.retry?.max ?? 2)
const skip = ref<string[]>(r.action.skip || [])

function setKind(k: 'route' | 'modifier') {
  r.kind = k
}
function setTarget(t: string) {
  ttype.value = t
  if (t === 'reject') r.action.reject ||= { status: 503, body: '系统维护中，请稍后办理' }
  else r.action.target ||= { pool: 'default' }
}

// 由表单状态构建出最终规则
const built = computed<Rule>(() => {
  if (view.value === 'json') {
    try {
      return JSON.parse(json.value)
    } catch {
      return r
    }
  }
  const out: Rule = JSON.parse(JSON.stringify(r))
  const a: any = {}
  if (out.kind === 'route') {
    if (ttype.value === 'reject') a.reject = { ...(r.action.reject || { status: 503 }) }
    else {
      const t = r.action.target || {}
      a.target = ttype.value === 'pool' ? { pool: t.pool || 'default' } : ttype.value === 'selector' ? { selector: t.selector || '' } : { instance: t.instance || '' }
      a.lb = r.action.lb || 'p2c_ewma'
      if ((a.lb === 'maglev' || a.lb === 'bounded_hash') && r.action.hash_key) a.hash_key = r.action.hash_key
    }
    if (skip.value.length) a.skip = [...skip.value]
    out.fallback = fallbackPool.value && ttype.value !== 'reject' ? { pool: fallbackPool.value } : undefined
    out.policy = on.retry ? { retry: { max: retryMax.value, on_5xx: true } } : undefined
  } else {
    out.fallback = undefined
    out.policy = undefined
  }
  if (on.ratelimit) a.ratelimit = { qps: rl.qps, burst: rl.burst }
  if (on.fault) a.fault = { delay_ms: ft.delay_ms, percent: ft.percent }
  if (on.mirror) a.mirror = { pool: mr.pool, percent: mr.percent }
  if (on.lane && lane.value) a.lane = lane.value
  out.action = a
  if (ttl.value) out.expires_at = new Date(Date.now() + Number(ttl.value) * 60000).toISOString()
  return out
})

// 条件实时校验
const check = ref<{ ok: boolean; error?: string; refs?: string[] }>({ ok: true })
let vt: number | undefined
watch(
  () => r.match,
  (m) => {
    clearTimeout(vt)
    if (!m) return
    vt = window.setTimeout(async () => {
      try {
        check.value = await api.post('/api/validate', { match: m })
      } catch {
        /* ignore */
      }
    }, 250)
  },
  { immediate: true },
)

function insert(name: string) {
  const s = name.includes('..') || name.includes('名称') ? name.replace("'x-..'", "'x-'").replace('名称', '') : name
  r.match = (r.match ? r.match.trimEnd() + ' && ' : '') + s + (name.startsWith('ds.') ? '' : " == ''")
}

function toJson() {
  json.value = JSON.stringify(built.value, null, 2)
  view.value = 'json'
}
function toForm() {
  try {
    const parsed = JSON.parse(json.value)
    Object.assign(r, parsed)
    ttype.value = r.action?.reject ? 'reject' : r.action?.target?.instance ? 'instance' : r.action?.target?.selector ? 'selector' : 'pool'
    jsonErr.value = ''
    view.value = 'form'
  } catch (e: any) {
    jsonErr.value = 'JSON 格式有误：' + e.message
  }
}

async function save() {
  saving.value = true
  saveErr.value = ''
  const rule = built.value
  try {
    if (props.isNew) await api.post('/api/rules', rule)
    else await api.put(`/api/rules/${rule.id}`, rule)
    toast(`已发布：${rule.name || rule.id}`)
    await refreshConfig()
    emit('saved', rule)
    emit('close')
  } catch (e: any) {
    saveErr.value = e.message
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.overlay {
  position: fixed;
  inset: 0;
  background: rgba(20, 33, 61, 0.28);
  z-index: 50;
  display: flex;
  justify-content: flex-end;
}
.drawer {
  width: min(780px, 92vw);
  height: 100%;
  background: var(--bg);
  display: flex;
  flex-direction: column;
  box-shadow: -12px 0 40px rgba(20, 33, 61, 0.18);
  animation: slide 0.22s ease-out;
}
@keyframes slide {
  from {
    transform: translateX(24px);
    opacity: 0.6;
  }
}
.dh {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px 22px;
  background: #fff;
  border-bottom: 1px solid var(--line);
}
.dh h3 {
  margin: 0;
  font-size: 17px;
}
.x {
  margin-left: auto;
  border: none;
  background: none;
  font-size: 24px;
  color: var(--text-3);
  line-height: 1;
}
.db {
  flex: 1;
  overflow: auto;
  padding: 16px 22px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.sec {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sec h4 {
  margin: 0;
  font-size: 14px;
}
.check {
  font-size: 12.5px;
}
.check.ok {
  color: #11895f;
}
.check.bad {
  color: #c62f35;
}
.hints {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.hints .chip {
  cursor: pointer;
}
.hints .chip code {
  font-family: var(--font-code);
  font-size: 12px;
}
.hints .muted {
  font-size: 11.5px;
}
.addons {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
}
.opt {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13.5px;
}
.addon-fields:empty {
  display: none;
}
.jsonbox {
  min-height: 420px;
}
.gap {
  height: 6px;
  border-top: 1px dashed var(--line);
}
.df {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px 22px;
  background: #fff;
  border-top: 1px solid var(--line);
}
.grow {
  flex: 1;
}
.err {
  color: #c62f35;
  font-size: 13px;
}
</style>
