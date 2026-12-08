<template>
  <ol class="ev">
    <li v-for="(e, i) in list" :key="e.ts + '-' + i" :class="e.level">
      <i class="dot" :style="{ background: LEVEL_COLORS[e.level || 'info'] }"></i>
      <span class="t num">{{ fmtTime(e.ts) }}</span>
      <span class="title">{{ e.title }}</span>
    </li>
    <li v-if="!list.length" class="empty">暂时没有事件。规则变更、故障注入、熔断、回滚都会出现在这里。</li>
  </ol>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useLive } from '../../lib/live'
import { LEVEL_COLORS } from '../../lib/meta'
import { fmtTime } from '../../lib/format'

const props = defineProps<{ limit?: number }>()
const { state } = useLive()
const list = computed(() => state.events.slice(0, props.limit ?? 14))
</script>

<style scoped>
.ev {
  list-style: none;
  margin: 0;
  padding: 0 0 0 4px;
  position: absolute;
  inset: 0 14px 8px 16px;
  overflow: hidden;
}
li {
  position: relative;
  display: grid;
  grid-template-columns: 12px 64px 1fr;
  align-items: baseline;
  gap: 6px;
  padding: 4px 0;
  font-size: 13px;
}
li::before {
  content: '';
  position: absolute;
  left: 3px;
  top: 16px;
  bottom: -8px;
  width: 1px;
  background: var(--line);
}
li:last-child::before {
  display: none;
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  position: relative;
  top: -1px;
}
.t {
  color: var(--text-3);
}
.title {
  color: var(--text);
  line-height: 1.45;
}
li.warn .title {
  color: #f5c76a;
}
li.error .title {
  color: #ff8a8d;
}
.empty {
  display: block;
  color: var(--text-3);
}
</style>
