<template>
  <div class="sm">
    <header class="smh">
      <h2>单请求慢动作</h2>
      <span v-if="trace" class="tid">链路 <span class="num">{{ trace.trace_id.slice(0, 12) }}</span></span>
      <span v-if="gw" class="sum">
        总耗时 <span class="num">{{ fmtMs(gw.duration_ms) }}</span>，其中决策 <span class="num">{{ evalUs }}</span> 微秒
      </span>
      <button v-if="trace" class="replay" @click="replay">重播</button>
    </header>

    <div v-if="!trace" class="empty">
      在左侧选择身份，点击「立即办理」。这一个请求经过的每一层、做出的每一个决定都会在这里逐步展开。
    </div>

    <ol v-else class="stations">
      <li :class="{ show: shown > 0 }">
        <div class="st">用户终端</div>
        <div class="kv"><span>身份</span><b>{{ personaLabel }}</b></div>
        <div class="kv"><span>号码</span><b class="num">{{ fields.msisdn || '—' }}</b></div>
        <div class="kv"><span>请求</span><b>{{ API_LABELS[gw?.attrs?.path || ''] || gw?.attrs?.path }}</b></div>
      </li>

      <li :class="{ show: shown > 1 }">
        <div class="st">网关 · 提取字段</div>
        <div class="kv"><span>归属地</span><b>{{ [fields.province, fields.city].filter(Boolean).join(' ') || '未知' }}</b></div>
        <div class="kv"><span>渠道</span><b>{{ fields.channel || '—' }}</b></div>
        <div class="kv"><span>客户端</span><b class="num">{{ fields.client_version || '—' }}</b></div>
        <div v-if="fields.stress === 'true'" class="kv"><span>压测标记</span><b class="stress">是</b></div>
      </li>

      <li :class="['wide', { show: shown > 2 }]">
        <div class="st">网关 · 规则匹配 <span class="cnt num">{{ evaluated.length }} 条</span></div>
        <ul class="rules">
          <li v-for="s in evaluated" :key="s.rule_id" :class="{ hit: s.matched, skip: !!s.skipped, mod: s.kind === 'modifier' }">
            <span class="mk">{{ s.skipped ? '–' : s.matched ? '✓' : '×' }}</span>
            <span class="rn">{{ s.name || s.rule_id }}</span>
            <span class="rp num">{{ s.priority }}</span>
          </li>
        </ul>
        <div v-if="detail?.release" class="rel">
          灰度「{{ detail.release.name }}」：{{ detail.release.reason }}<b v-if="detail.release.hit">，改投灰度池</b>
        </div>
      </li>

      <li :class="{ show: shown > 3 }">
        <div class="st">网关 · 负载均衡</div>
        <div class="kv"><span>算法</span><b>{{ LB_LABELS[detail?.lb?.algo] || detail?.lb?.algo || '—' }}</b></div>
        <div class="kv"><span>候选集合</span><b class="num">{{ detail?.lb?.pool_size ?? '—' }} 台</b></div>
        <div v-for="c in detail?.lb?.considered || []" :key="c.id" :class="['cand', { picked: c.picked }]">
          <span class="num">{{ c.id }}</span>
          <span class="score num">{{ c.ewma_ms }}ms×{{ c.inflight + 1 }}</span>
        </div>
        <div v-if="detail?.panic" class="warn">池处于恐慌模式，暂时忽略熔断</div>
      </li>

      <li :class="{ show: shown > 4 }">
        <div class="st">应用服务器</div>
        <template v-if="app">
          <div class="kv"><span>实例</span><b class="num" :style="{ color: poolColor(app.pool || '') }">{{ app.instance }}</b></div>
          <div class="kv"><span>可用区 · 版本</span><b class="num">{{ app.attrs?.zone }} · {{ app.attrs?.version }}</b></div>
          <div class="kv"><span>耗时</span><b class="num">{{ fmtMs(app.duration_ms) }}</b></div>
        </template>
        <div v-else class="kv"><span>未到达</span><b class="bad">{{ gw?.status === 'ratelimited' ? '被限流' : gw?.status === 'rejected' ? '被拒绝' : '失败' }}</b></div>
        <div v-for="(a, i) in attempts" :key="i" :class="['att', a.status && a.status < 500 ? 'ok' : 'bad']">
          {{ a.hedge ? '对冲' : a.retry ? '重试' : '首发' }} <span class="num">{{ a.instance }}</span>
          <span class="num">{{ a.status || a.error }}</span>
        </div>
      </li>

      <li :class="{ show: shown > 5 }">
        <div class="st">数据库</div>
        <template v-if="db">
          <div class="kv"><span>节点</span><b>{{ DB_NODES[db.instance || '']?.label || db.instance }}</b></div>
          <div class="kv"><span>操作</span><b>{{ db.attrs?.op === 'write' ? '写入' : '读取' }}</b></div>
          <div class="kv"><span>耗时</span><b class="num">{{ fmtMs(db.duration_ms) }}</b></div>
        </template>
        <div v-else class="kv"><span>未访问</span><b>—</b></div>
      </li>
    </ol>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { api, type Trace } from '../../lib/api'
import { hero } from '../../lib/hero'
import { useLive } from '../../lib/live'
import { API_LABELS, DB_NODES, LB_LABELS, PERSONA_LABELS, poolColor } from '../../lib/meta'
import { fmtMs } from '../../lib/format'

const { state } = useLive()
const trace = ref<Trace | null>(null)
const shown = ref(0)
let timer: number | undefined

const gw = computed(() => trace.value?.spans.find((s) => s.layer === 'gateway'))
const app = computed(() => trace.value?.spans.find((s) => s.layer === 'app'))
const db = computed(() => trace.value?.spans.find((s) => s.layer === 'db'))
const detail = computed(() => gw.value?.detail)
const fields = computed<Record<string, string>>(() => detail.value?.fields || {})
const evalUs = computed(() => (detail.value?.eval_us ?? 0).toFixed(1))
const attempts = computed(() => (detail.value?.attempts?.length > 1 ? detail.value.attempts : []))
const personaLabel = computed(() => {
  const p = hero.last?.traceId === trace.value?.trace_id ? hero.last?.persona : fields.value.persona
  return ({ suzhou: '苏州用户', nanjing: '南京用户' } as any)[p || ''] || PERSONA_LABELS[p || ''] || p || '—'
})
// 只展示到命中路由规则为止
const evaluated = computed(() => {
  const steps = detail.value?.steps || []
  const out = []
  for (const s of steps) {
    out.push(s)
    if (s.matched && s.kind === 'route') break
  }
  return out.slice(-9)
})

function play() {
  clearInterval(timer)
  shown.value = 0
  timer = window.setInterval(() => {
    shown.value++
    if (shown.value >= 6) clearInterval(timer)
  }, 520)
}
function replay() {
  play()
}

async function load(id: string) {
  for (let i = 0; i < 8; i++) {
    const fromLive = state.heroes.find((t) => t.trace_id === id)
    if (fromLive && fromLive.spans.some((s) => s.layer === 'gateway')) {
      trace.value = fromLive
      play()
      return
    }
    try {
      const t = await api.get<Trace>('/obs/api/traces/' + id)
      if (t.spans.some((s) => s.layer === 'gateway')) {
        trace.value = t
        play()
        return
      }
    } catch {
      /* 链路还没到，稍后再试 */
    }
    await new Promise((r) => setTimeout(r, 250))
  }
}

watch(
  () => hero.last?.traceId,
  (id) => id && load(id),
)
// 其他页面发起的主角请求
watch(
  () => state.heroes[0]?.trace_id,
  (id) => {
    if (id && id !== hero.last?.traceId && !hero.busy) load(id)
  },
)
onBeforeUnmount(() => clearInterval(timer))
</script>

<style scoped>
.sm {
  height: 100%;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.smh {
  display: flex;
  align-items: baseline;
  gap: 14px;
  padding: 0 4px 10px;
}
h2 {
  margin: 0;
  font-size: 15px;
}
.tid,
.sum {
  color: var(--text-3);
  font-size: 13px;
}
.sum .num {
  color: var(--text);
  font-size: 15px;
}
.replay {
  margin-left: auto;
  border: 1px solid var(--line);
  background: transparent;
  color: var(--text-2);
  border-radius: 999px;
  padding: 2px 12px;
  font-size: 12.5px;
}
.empty {
  flex: 1;
  display: grid;
  place-items: center;
  text-align: center;
  color: var(--text-3);
  padding: 0 20%;
  line-height: 1.8;
}
.stations {
  list-style: none;
  margin: 0;
  padding: 0;
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 0.9fr 0.95fr 1.35fr 1.1fr 1.15fr 0.85fr;
  gap: 10px;
}
.stations > li {
  position: relative;
  padding: 12px 12px 10px;
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  background: rgba(16, 36, 56, 0.7);
  opacity: 0.12;
  transform: translateY(6px);
  transition: opacity 0.35s ease, transform 0.35s ease, border-color 0.35s;
  overflow: hidden;
  font-size: 13px;
}
.stations > li.show {
  opacity: 1;
  transform: none;
}
.stations > li:not(:last-child)::after {
  content: '';
  position: absolute;
  right: -11px;
  top: 22px;
  width: 10px;
  height: 1px;
  background: var(--c-flow);
}
.st {
  font-weight: 600;
  margin-bottom: 8px;
  color: var(--c-flow);
  font-size: 13.5px;
}
.cnt {
  color: var(--text-3);
  font-weight: 400;
}
.kv {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  padding: 2px 0;
  color: var(--text-3);
}
.kv b {
  color: var(--text);
  font-weight: 500;
  text-align: right;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.kv b.num {
  font-size: 14.5px;
}
.rules {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.rules li {
  display: grid;
  grid-template-columns: 16px 1fr auto;
  gap: 6px;
  color: var(--text-3);
  padding: 1px 4px;
  border-radius: 4px;
}
.rules li.mod .rn::after {
  content: ' 修饰';
  font-size: 11px;
  color: var(--text-3);
}
.rules li.hit {
  color: var(--text);
}
.rules li.hit:last-child {
  background: rgba(242, 179, 61, 0.14);
  color: #ffd27a;
}
.rules li.skip {
  opacity: 0.55;
}
.mk {
  text-align: center;
}
.rn {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rp {
  color: var(--text-3);
}
.rel {
  margin-top: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--line-soft);
  color: var(--c-canary);
  font-size: 12.5px;
}
.cand {
  display: flex;
  justify-content: space-between;
  margin-top: 4px;
  padding: 3px 6px;
  border-radius: 4px;
  color: var(--text-3);
  border: 1px solid var(--line-soft);
}
.cand.picked {
  color: var(--text);
  border-color: rgba(63, 208, 224, 0.6);
}
.score {
  color: var(--text-3);
}
.att {
  margin-top: 4px;
  font-size: 12.5px;
  display: flex;
  gap: 6px;
}
.att.ok {
  color: var(--c-ok);
}
.att.bad,
.bad {
  color: var(--c-error);
}
.warn {
  margin-top: 6px;
  color: var(--c-vip);
  font-size: 12.5px;
}
.stress {
  color: var(--c-stress);
}
</style>
