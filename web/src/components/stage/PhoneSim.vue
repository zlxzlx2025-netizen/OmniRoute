<template>
  <div class="phone">
    <div class="bar">
      <span class="num">{{ clock }}</span>
      <span class="sig" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
    </div>
    <div class="app">
      <header class="ah">
        <div class="t">掌上营业厅</div>
        <div class="who">
          <span class="num">{{ masked }}</span>
          <span class="tag" :class="persona.id">{{ persona.label }}</span>
        </div>
      </header>

      <section class="block">
        <div class="bt">切换身份</div>
        <div class="personas" role="radiogroup" aria-label="切换演示身份">
          <button
            v-for="p in PERSONAS"
            :key="p.id"
            role="radio"
            :aria-checked="hero.persona === p.id"
            :class="['pc', p.id, { on: hero.persona === p.id }]"
            @click="hero.persona = p.id"
          >
            <span class="pl">{{ p.label }}</span>
            <span class="pn">{{ p.note }}</span>
          </button>
        </div>
      </section>

      <section class="block">
        <div class="bt">推荐套餐</div>
        <label v-for="pk in packages" :key="pk.id" :class="['pkg', { on: pkgId === pk.id }]">
          <input v-model="pkgId" type="radio" name="pkg" :value="pk.id" />
          <span class="pk-name">{{ pk.name }}</span>
          <span class="pk-desc">{{ pk.desc }}</span>
          <span class="pk-price"><span class="num">{{ pk.price }}</span> 元/月</span>
        </label>
      </section>

      <div class="actions">
        <button class="primary" :disabled="hero.busy" @click="submit('order')">{{ hero.busy && pending === 'order' ? '办理中…' : '立即办理' }}</button>
        <button class="ghost" :disabled="hero.busy" @click="submit('bill')">查询账单</button>
      </div>

      <section v-if="r" :class="['result', r.ok ? 'ok' : 'fail']" aria-live="polite">
        <div class="rh">
          <span class="badge">{{ r.ok ? (r.api.includes('order') ? '办理成功' : '查询成功') : failText }}</span>
          <span class="ms num">{{ r.ms }} ms</span>
        </div>
        <p v-if="!r.ok && r.body?.error" class="msg">{{ r.body.error }}</p>
        <dl class="trace">
          <div>
            <dt>命中规则</dt>
            <dd>{{ ruleName(r.rule) }}</dd>
          </div>
          <div v-if="r.instance">
            <dt>处理实例</dt>
            <dd class="num" :style="{ color: poolColor(r.pool) }">{{ r.instance }}</dd>
          </div>
          <div v-if="r.db">
            <dt>数据来自</dt>
            <dd>{{ DB_NODES[r.db]?.label || r.db }}</dd>
          </div>
        </dl>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { PERSONAS, hero, personaById, submitHero } from '../../lib/hero'
import { ruleName } from '../../lib/live'
import { DB_NODES, poolColor } from '../../lib/meta'

const packages = [
  { id: 'P5G129', name: '5G 畅享套餐', desc: '40GB 流量 · 500 分钟通话', price: 129 },
  { id: 'PFAM239', name: '家庭融合套餐', desc: '100GB · 千兆宽带 · 2 张副卡', price: 239 },
]
const pkgId = ref('P5G129')
const pending = ref('')
const persona = computed(() => personaById(hero.persona))
const masked = computed(() => persona.value.msisdn.replace(/^(\d{3})\d{4}(\d{4})$/, '$1****$2'))
const r = computed(() => hero.last)
const failText = computed(() => {
  const s = r.value?.status
  if (s === 429) return '已被限流'
  if (s === 503) return '暂不可用'
  if (s === 504) return '请求超时'
  return '办理失败'
})

async function submit(kind: 'order' | 'bill') {
  pending.value = kind
  try {
    await submitHero(hero.persona, kind)
  } finally {
    pending.value = ''
  }
}

const clock = ref('')
let t: number | undefined
onMounted(() => {
  const tick = () => {
    const d = new Date()
    clock.value = `${d.getHours()}:${String(d.getMinutes()).padStart(2, '0')}`
  }
  tick()
  t = window.setInterval(tick, 10000)
})
onBeforeUnmount(() => clearInterval(t))
</script>

<style scoped>
.phone {
  height: 100%;
  display: flex;
  flex-direction: column;
  border-radius: 34px;
  padding: 10px;
  background: #050d16;
  border: 1px solid #23415f;
  box-shadow: 0 30px 60px rgba(0, 0, 0, 0.45), inset 0 0 0 1px rgba(255, 255, 255, 0.03);
}
.bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 4px 18px 6px;
  color: #c8d6e3;
  font-size: 13px;
}
.sig {
  display: flex;
  gap: 2px;
  align-items: flex-end;
}
.sig i {
  width: 3px;
  background: #c8d6e3;
  border-radius: 1px;
}
.sig i:nth-child(1) {
  height: 4px;
}
.sig i:nth-child(2) {
  height: 6px;
}
.sig i:nth-child(3) {
  height: 8px;
}
.sig i:nth-child(4) {
  height: 10px;
}
.app {
  flex: 1;
  overflow-y: auto;
  border-radius: 26px;
  background: #f4f7fb;
  color: #14213d;
  padding: 16px 16px 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.ah .t {
  font-size: 19px;
  font-weight: 700;
}
.who {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 2px;
  color: #4e5d78;
}
.who .num {
  font-size: 18px;
}
.tag {
  font-size: 12px;
  padding: 1px 8px;
  border-radius: 999px;
  background: #e5ebf3;
  color: #4e5d78;
}
.tag.vip {
  background: #fff1d6;
  color: #9a6400;
}
.block {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.bt {
  font-size: 13px;
  color: #8592a8;
}
.personas {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px;
}
.pc {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 1px;
  padding: 7px 10px;
  border-radius: 10px;
  border: 1px solid #dde4ee;
  background: #fff;
  text-align: left;
}
.pc .pl {
  font-size: 13.5px;
  font-weight: 600;
}
.pc .pn {
  font-size: 11.5px;
  color: #8592a8;
}
.pc.on {
  border-color: #1f4fd8;
  box-shadow: 0 0 0 1px #1f4fd8;
}
.pc.vip.on {
  border-color: #d99a1c;
  box-shadow: 0 0 0 1px #d99a1c;
  background: #fffaf0;
}
.pkg {
  display: grid;
  grid-template-columns: 1fr auto;
  grid-template-areas: 'n p' 'd p';
  gap: 0 10px;
  padding: 11px 12px;
  border-radius: 12px;
  background: #fff;
  border: 1px solid #dde4ee;
  cursor: pointer;
}
.pkg input {
  position: absolute;
  opacity: 0;
  pointer-events: none;
}
.pkg.on {
  border-color: #1f4fd8;
  box-shadow: 0 0 0 1px #1f4fd8;
}
.pk-name {
  grid-area: n;
  font-weight: 600;
  font-size: 14.5px;
}
.pk-desc {
  grid-area: d;
  font-size: 12px;
  color: #8592a8;
}
.pk-price {
  grid-area: p;
  align-self: center;
  font-size: 12px;
  color: #4e5d78;
}
.pk-price .num {
  font-size: 24px;
  color: #14213d;
}
.actions {
  display: grid;
  grid-template-columns: 1.5fr 1fr;
  gap: 8px;
}
.actions button {
  height: 44px;
  border-radius: 12px;
  font-size: 15px;
  font-weight: 600;
  border: none;
}
.primary {
  background: #1f4fd8;
  color: #fff;
}
.primary:disabled,
.ghost:disabled {
  opacity: 0.6;
}
.ghost {
  background: #e8eefc;
  color: #1f4fd8;
}
.result {
  border-radius: 14px;
  padding: 12px 14px;
  background: #fff;
  border: 1px solid #dde4ee;
}
.result.ok {
  border-color: #9fe0c6;
}
.result.fail {
  border-color: #ffb3b5;
  background: #fff7f7;
}
.rh {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.badge {
  font-weight: 700;
  font-size: 15px;
}
.ok .badge {
  color: #11895f;
}
.fail .badge {
  color: #d43136;
}
.ms {
  color: #8592a8;
  font-size: 16px;
}
.msg {
  margin: 4px 0 0;
  font-size: 13px;
  color: #b4282d;
}
.trace {
  margin: 8px 0 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.trace div {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  font-size: 13px;
}
.trace dt {
  color: #8592a8;
}
.trace dd {
  margin: 0;
  font-weight: 600;
  text-align: right;
}
.trace dd.num {
  font-size: 15px;
  filter: saturate(1.4) brightness(0.75);
}
</style>
