<template>
  <div :class="['sbar', theme]">
    <label class="pick">
      <span class="sr">选择剧本</span>
      <select :value="runner.current?.id || ''" @change="onPick(($event.target as HTMLSelectElement).value)">
        <option value="" disabled>选择剧本</option>
        <option v-for="s in runner.list" :key="s.id" :value="s.id">{{ s.order }}. {{ s.title }}</option>
      </select>
    </label>

    <div class="say" v-if="runner.current">
      <div class="line">
        <span class="steps" aria-hidden="true">
          <i v-for="(_, i) in runner.current.steps" :key="i" :class="{ done: i < runner.step, cur: i === runner.step }"></i>
        </span>
        <span class="text">{{ current?.say || runner.current.summary }}</span>
      </div>
      <div v-if="current?.detail" class="detail">{{ current.detail }}</div>
      <div v-if="runner.note" :class="['note', runner.noteLevel]">{{ runner.note }}</div>
      <div v-if="runner.error" class="err">{{ runner.error }}</div>
    </div>
    <div class="say idle" v-else>选择一个剧本，按「下一步」或空格键推进。每一步的操作会自动执行，监控大屏同步聚焦。</div>

    <div class="btns">
      <button class="reset" :disabled="runner.running" @click="onReset">恢复现场</button>
      <button class="next" :disabled="!canNext || runner.running" @click="next">
        {{ runner.running ? '执行中…' : runner.step < 0 ? '开始' : hasNext() ? '下一步' : '已结束' }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { runner, loadScenarios, selectScenario, next, hasNext, resetDemo } from '../../lib/scenario'

withDefaults(defineProps<{ theme?: 'dark' | 'light' }>(), { theme: 'dark' })

const current = computed(() => (runner.current && runner.step >= 0 ? runner.current.steps[runner.step] : null))
const canNext = computed(() => !!runner.current && hasNext())

function onPick(id: string) {
  selectScenario(id)
}
async function onReset() {
  if (confirm('恢复现场会把配置、故障、实例数和背景流量全部恢复为默认状态。继续吗？')) {
    await resetDemo()
    if (runner.current) runner.step = -1
  }
}
function onKey(e: KeyboardEvent) {
  const tag = (e.target as HTMLElement)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return
  if ((e.key === ' ' || e.key === 'ArrowRight' || e.key === 'PageDown') && canNext.value && !runner.running) {
    e.preventDefault()
    next()
  }
}
onMounted(() => {
  if (!runner.list.length) loadScenarios().catch(() => {})
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<style scoped>
.sbar {
  display: grid;
  grid-template-columns: 220px 1fr auto;
  align-items: center;
  gap: 18px;
  padding: 10px 16px;
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  background: var(--panel);
}
.sbar.dark {
  background: rgba(16, 36, 56, 0.85);
}
.sr {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
}
select {
  width: 100%;
  height: 36px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--panel-2);
  padding: 0 10px;
}
.say {
  min-width: 0;
}
.line {
  display: flex;
  align-items: center;
  gap: 12px;
}
.steps {
  display: flex;
  gap: 4px;
  flex-shrink: 0;
}
.steps i {
  width: 16px;
  height: 3px;
  border-radius: 2px;
  background: var(--line);
}
.steps i.done {
  background: rgba(242, 179, 61, 0.5);
}
.steps i.cur {
  background: var(--c-vip);
}
.text {
  font-size: 15.5px;
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.detail {
  margin-top: 2px;
  color: var(--text-2);
  font-size: 13px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.note {
  margin-top: 6px;
  padding: 6px 10px;
  border-radius: 6px;
  font-size: 13.5px;
  line-height: 1.6;
  background: rgba(63, 208, 224, 0.12);
  border-left: 3px solid var(--c-flow);
}
.note.warn {
  background: rgba(242, 179, 61, 0.14);
  border-left-color: var(--c-vip);
}
.light .note {
  background: var(--accent-soft);
  border-left-color: var(--accent);
}
.light .note.warn {
  background: #fff6e2;
  border-left-color: #d99a1c;
}
.err {
  color: var(--c-error);
  font-size: 13px;
}
.idle {
  color: var(--text-3);
  font-size: 13.5px;
}
.btns {
  display: flex;
  gap: 8px;
}
.btns button {
  height: 38px;
  border-radius: 8px;
  padding: 0 16px;
  font-weight: 600;
  border: 1px solid var(--line);
  background: transparent;
}
.btns .next {
  min-width: 110px;
  background: var(--c-vip);
  border-color: var(--c-vip);
  color: #1b1405;
}
.light .btns .next {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}
.btns button:disabled {
  opacity: 0.5;
  cursor: default;
}
.reset {
  color: var(--text-2);
}
</style>
