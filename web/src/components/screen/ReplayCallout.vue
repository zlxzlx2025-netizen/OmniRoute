<template>
  <transition name="co">
    <div v-if="ev" :class="['callout', ev.level]" role="status">
      <div class="h">
        <span class="t">发布前回放验证</span>
        <span class="tm num">{{ fmtTime(ev.ts) }}</span>
      </div>
      <p class="msg">{{ headline }}</p>
      <p v-if="shadow" class="shadow">{{ shadow }}</p>
      <div v-if="affected.length" class="al">这些请求原本由以下规则处理：</div>
      <ul v-if="affected.length" class="aff">
        <li v-for="a in affected" :key="a.rule_id" :class="{ vip: a.rule_id === 'vip-guarantee' }">
          <span>{{ a.name }}</span><span class="num">{{ a.count }}</span>
        </li>
      </ul>
    </div>
  </transition>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useLive } from '../../lib/live'
import { fmtTime } from '../../lib/format'

const { state } = useLive()
const now = ref(Date.now())
let t: number | undefined
onMounted(() => (t = window.setInterval(() => (now.value = Date.now()), 1000)))
onBeforeUnmount(() => clearInterval(t))

// 最近一次回放验证结论，展示 30 秒；剧本切到下一步后自动收起
const ev = computed(() => {
  const e = state.events.find((x) => x.type === 'replay_check')
  if (!e || now.value - e.ts > 30000) return null
  const sc = state.scenario
  if (sc?.updated_at && sc.updated_at > e.ts + 1500) return null
  return e
})
const affected = computed(() => ((ev.value?.data?.affected as any[]) || []).slice(0, 6))
const text = computed(() => (ev.value?.title || '').replace(/^回放验证：/, ''))
const headline = computed(() => text.value.split('，原本由')[0].split('；')[0])
const shadow = computed(() => text.value.split('；')[1] || '')
</script>

<style scoped>
.callout {
  position: fixed;
  top: 150px;
  left: 50%;
  transform: translateX(-50%);
  width: min(920px, 62vw);
  z-index: 20;
  padding: 18px 24px 16px;
  border-radius: var(--r-l);
  background: rgba(7, 19, 31, 0.96);
  border: 1px solid var(--c-flow);
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.5), 0 0 40px rgba(63, 208, 224, 0.15);
}
.callout.warn {
  border-color: var(--c-vip);
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.5), 0 0 40px rgba(242, 179, 61, 0.2);
}
.h {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
}
.t {
  font-weight: 600;
  color: var(--c-flow);
}
.warn .t {
  color: var(--c-vip);
}
.tm {
  color: var(--text-3);
}
.msg {
  margin: 8px 0 12px;
  font-size: 26px;
  line-height: 1.55;
}
.shadow {
  margin: -4px 0 12px;
  color: #ff8a8d;
  font-size: 15px;
}
.al {
  color: var(--text-3);
  font-size: 13px;
  margin-bottom: 8px;
}
.aff {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.aff li {
  display: flex;
  gap: 10px;
  padding: 4px 12px;
  border-radius: 999px;
  border: 1px solid var(--line);
  color: var(--text-2);
  font-size: 13.5px;
}
.aff li.vip {
  border-color: var(--c-vip);
  color: #ffd27a;
}
.aff .num {
  font-size: 16px;
  color: var(--text);
}
.co-enter-active,
.co-leave-active {
  transition: opacity 0.3s, transform 0.3s;
}
.co-enter-from,
.co-leave-to {
  opacity: 0;
  transform: translate(-50%, -8px);
}
</style>
