<template>
  <div class="ops">
    <section class="sheet">
      <header class="sheet-h">
        <h3>背景流量</h3>
        <span class="muted">实际 <span class="num">{{ fmtNum(lg?.actual_qps ?? 0) }}</span> QPS，累计 <span class="num">{{ fmtNum(lg?.sent ?? 0) }}</span> 个请求</span>
        <span class="grow"></span>
        <button :class="['switch', { on: lg?.enabled }]" role="switch" :aria-checked="!!lg?.enabled" aria-label="开关背景流量" @click="setLoad({ enabled: !lg?.enabled })"></button>
      </header>
      <div class="sheet-b">
        <div class="qps">
          <label class="field grow">
            <span>目标 QPS：<b class="num">{{ qps }}</b></span>
            <input v-model.number="qps" type="range" min="0" max="3000" step="50" class="range" />
          </label>
          <button class="btn primary" @click="setLoad({ qps })">应用</button>
        </div>
        <div class="mix">
          <label v-for="p in lg?.personas || []" :key="p.name" class="field">
            <span>{{ p.label }}：<b class="num">{{ mix[p.name] ?? p.weight }}</b></span>
            <input v-model.number="mix[p.name]" type="range" min="0" max="100" class="range" @change="setLoad({ mix: { [p.name]: mix[p.name] } })" />
          </label>
        </div>
      </div>
    </section>

    <section class="sheet">
      <header class="sheet-h">
        <h3>故障注入</h3>
        <span class="muted">故障发生在后端实例上，网关只能从真实请求的结果判断谁出了问题。</span>
      </header>
      <div class="sheet-b">
        <div class="quick">
          <button v-for="q in quick" :key="q.label" class="qb" @click="inject(q.body, q.label)">
            <span class="qt">{{ q.label }}</span>
            <span class="qd">{{ q.desc }}</span>
          </button>
        </div>
        <details class="custom">
          <summary>自定义故障</summary>
          <div class="grid3">
            <label class="field">
              <span>对象</span>
              <select v-model="custom.target" class="select">
                <option value="instances">应用实例</option>
                <option value="db">数据库节点</option>
              </select>
            </label>
            <label class="field grow2">
              <span>选择器</span>
              <input v-model="custom.selector" class="input code-input" :placeholder="custom.target === 'db' ? `name == 'replica-1'` : `pool == 'default' && zone == 'az1'`" />
            </label>
            <label class="field"><span>作用比例（%）</span><input v-model.number="custom.percent" type="number" class="input num" /></label>
            <label class="field"><span>错误率（0–1）</span><input v-model.number="custom.error_rate" type="number" step="0.1" class="input num" /></label>
            <label class="field"><span>额外延迟（毫秒）</span><input v-model.number="custom.latency_ms" type="number" class="input num" /></label>
            <label class="field opt"><span>宕机</span><input v-model="custom.down" type="checkbox" /></label>
          </div>
          <button class="btn primary" @click="inject({ ...custom }, '自定义故障')">注入</button>
        </details>
        <div class="row">
          <button class="btn" @click="resetFaults">恢复全部故障</button>
          <span class="muted">当前：{{ faultSummary }}</span>
        </div>
      </div>
    </section>

    <section class="sheet">
      <header class="sheet-h">
        <h3>扩缩容</h3>
        <span class="muted">扩容时实例监听新端口，缩容时优雅下线；网关实例表实时更新。</span>
      </header>
      <div class="sheet-b">
        <table class="table">
          <tbody>
            <tr v-for="p in pools" :key="p.name">
              <td><i class="dot" :style="{ background: poolColor(p.name) }"></i> {{ poolLabel(p.name) }}</td>
              <td class="num cnt">{{ p.count }} 台</td>
              <td class="scale">
                <button v-for="d in deltas(p.name)" :key="d" class="btn small" :disabled="p.count + d < 1" @click="scale(p.name, d)">{{ d > 0 ? '+' + d : d }}</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="sheet danger-zone">
      <div class="sheet-b row">
        <div>
          <b>恢复现场</b>
          <p class="muted">配置恢复为初始配置，故障全部恢复，实例数与背景流量恢复默认。演示前后各执行一次。</p>
        </div>
        <button class="btn danger" @click="resetAll">恢复现场</button>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { api } from '../../lib/api'
import { useLive } from '../../lib/live'
import { poolColor, poolLabel, POOLS } from '../../lib/meta'
import { act } from '../../lib/toast'
import { fmtNum } from '../../lib/format'

const { state, instances, refreshTopology } = useLive()
const lg = computed(() => state.loadgen)
const qps = ref(300)
const mix = reactive<Record<string, number>>({})
const simState = ref<any>(null)
let timer: number | undefined
let qpsTouched = false

watch(
  lg,
  (v) => {
    if (!v) return
    if (!qpsTouched) qps.value = v.qps
    for (const p of v.personas || []) if (mix[p.name] === undefined) mix[p.name] = p.weight
  },
  { immediate: true },
)
watch(qps, () => (qpsTouched = true))

const quick = [
  { label: 'az1 可用区故障', desc: '默认池 az1 的 600 台实例全部返回错误', body: { selector: "pool == 'default' && zone == 'az1'", error_rate: 1, reason: 'az1 可用区故障' } },
  { label: '灰故障', desc: '默认池随机 5% 实例变慢 400ms，但不报错', body: { selector: "pool == 'default'", percent: 5, latency_ms: 400, reason: '灰故障' } },
  { label: '灰度版本缺陷', desc: '灰度池 20 台实例 40% 请求出错', body: { selector: "pool == 'canary'", error_rate: 0.4, reason: '灰度版本缺陷' } },
  { label: '从库 1 宕机', desc: '读请求自动转到从库 2', body: { target: 'db', ids: ['replica-1'], down: true, reason: '从库 1 宕机' } },
  { label: 'VIP 池半数宕机', desc: 'VIP 池随机一半实例宕机', body: { selector: "pool == 'vip'", percent: 50, down: true, reason: 'VIP 池半数宕机' } },
  { label: '默认池整体变慢', desc: '默认池全部实例延迟 +150ms', body: { selector: "pool == 'default'", latency_ms: 150, reason: '默认池整体变慢' } },
]
const custom = reactive({ target: 'instances', selector: '', percent: 100, error_rate: 0.5, latency_ms: 0, down: false })

const pools = computed(() => {
  const m: Record<string, number> = {}
  for (const i of instances.value) m[i.pool] = (m[i.pool] || 0) + 1
  return Object.keys(POOLS)
    .filter((k) => m[k])
    .map((name) => ({ name, count: m[name] }))
})
const deltas = (p: string) => (p === 'default' ? [-500, -100, 100, 500] : [-10, 10, 50])

const faultSummary = computed(() => {
  const s = simState.value
  if (!s) return '—'
  const insts = s.instances || []
  const down = insts.filter((i: any) => !i.up).length
  const err = insts.filter((i: any) => i.fault_error_rate > 0).length
  const slow = insts.filter((i: any) => i.fault_latency_ms > 0).length
  const dbs = (s.db || []).filter((d: any) => !d.up || d.fault_error_rate > 0 || d.fault_latency_ms > 0).map((d: any) => d.name)
  const parts = []
  if (down) parts.push(`${down} 台宕机`)
  if (err) parts.push(`${err} 台出错`)
  if (slow) parts.push(`${slow} 台变慢`)
  if (dbs.length) parts.push(`数据库 ${dbs.join('、')} 异常`)
  return parts.join('，') || '没有注入的故障'
})

async function loadSim() {
  try {
    simState.value = await api.get('/sim/api/state')
  } catch {
    /* ignore */
  }
}
async function setLoad(body: any) {
  await act(() => api.put('/loadgen/api/loadgen', body), '背景流量已调整')
  qpsTouched = false
  state.loadgen = await api.get('/loadgen/api/loadgen')
}
async function inject(body: any, label: string) {
  const r: any = await act(() => api.post('/sim/api/faults', body))
  if (r) {
    const { toast } = await import('../../lib/toast')
    toast(`${label}：已作用于 ${r.affected} 个对象`, 'info')
  }
  loadSim()
}
async function resetFaults() {
  await act(() => api.post('/sim/api/faults/reset'), '故障已全部恢复')
  loadSim()
}
async function scale(pool: string, delta: number) {
  await act(() => api.post('/sim/api/scale', { pool, delta }), `${poolLabel(pool)} ${delta > 0 ? '扩容' : '缩容'} ${Math.abs(delta)} 台`)
  setTimeout(refreshTopology, 1200)
}
async function resetAll() {
  if (!confirm('恢复现场会把配置、故障、实例数和背景流量全部恢复为默认状态。继续吗？')) return
  await act(() => api.post('/api/demo/reset'), '现场已恢复')
  setTimeout(() => {
    refreshTopology()
    loadSim()
  }, 1500)
}
onMounted(() => {
  loadSim()
  timer = window.setInterval(loadSim, 3000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<style scoped>
.ops {
  display: flex;
  flex-direction: column;
  gap: 16px;
  max-width: 1200px;
}
.grow {
  flex: 1;
}
.qps {
  display: flex;
  align-items: flex-end;
  gap: 14px;
  margin-bottom: 16px;
}
.mix {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px 24px;
}
.quick {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
}
.qb {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 12px 14px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: #fff;
  text-align: left;
}
.qb:hover {
  border-color: #f2a3a6;
  background: #fffafa;
}
.qt {
  font-weight: 600;
}
.qd {
  font-size: 12.5px;
  color: var(--text-3);
}
.custom {
  margin: 14px 0;
}
.custom summary {
  cursor: pointer;
  color: var(--text-2);
  font-size: 13.5px;
  margin-bottom: 10px;
}
.custom .grid3 {
  margin-bottom: 10px;
}
.opt {
  justify-content: flex-start;
}
.opt input {
  width: 18px;
  height: 18px;
}
.row {
  display: flex;
  align-items: center;
  gap: 14px;
}
.row p {
  margin: 2px 0 0;
  font-size: 13px;
}
.cnt {
  font-size: 16px;
  width: 120px;
}
.scale {
  text-align: right;
}
.scale .btn + .btn {
  margin-left: 6px;
}
.danger-zone .row {
  justify-content: space-between;
}
</style>
