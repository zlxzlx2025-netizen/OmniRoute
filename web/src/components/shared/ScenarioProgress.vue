<template>
  <div class="sp" v-if="sc">
    <div class="meta">
      <span class="title">{{ sc.title }}</span>
      <span class="steps" aria-hidden="true">
        <i v-for="n in sc.total" :key="n" :class="{ done: n < sc.step, cur: n === sc.step }"></i>
      </span>
      <span class="count num">{{ sc.step }} / {{ sc.total }}</span>
    </div>
    <div class="say">{{ sc.say }}</div>
  </div>
  <div class="sp idle" v-else>
    <span class="say">未在讲解剧本 · 实时运行中</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useLive } from '../../lib/live'

const { state } = useLive()
const sc = computed(() => state.scenario)
</script>

<style scoped>
.sp {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  min-width: 0;
}
.meta {
  display: flex;
  align-items: center;
  gap: 12px;
}
.title {
  font-weight: 600;
  font-size: 15px;
  color: var(--c-vip);
}
.steps {
  display: flex;
  gap: 4px;
}
.steps i {
  width: 18px;
  height: 3px;
  border-radius: 2px;
  background: var(--line);
}
.steps i.done {
  background: rgba(242, 179, 61, 0.55);
}
.steps i.cur {
  background: var(--c-vip);
  box-shadow: 0 0 8px rgba(242, 179, 61, 0.7);
}
.count {
  color: var(--text-3);
  font-size: 14px;
}
.say {
  color: var(--text);
  font-size: 15px;
  max-width: 62vw;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.idle .say {
  color: var(--text-3);
  font-size: 13.5px;
}
</style>
