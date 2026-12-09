<template>
  <div class="stage theme-dark">
    <header class="top">
      <router-link to="/" class="brand" title="返回首页">
        <svg class="mark" viewBox="0 0 32 32" aria-hidden="true">
          <path d="M6 16h7M19 16h7M16 6v7M16 19v7" stroke="#3FD0E0" stroke-width="2.4" stroke-linecap="round" />
          <circle cx="16" cy="16" r="3.6" fill="#F2B33D" />
        </svg>
        <span class="name">OmniRoute</span>
        <span class="sub">演示主舞台</span>
      </router-link>
      <nav class="links">
        <a href="/screen" target="_blank" rel="noopener">打开监控大屏</a>
        <a href="/console" target="_blank" rel="noopener">打开控制台</a>
      </nav>
    </header>

    <aside class="left">
      <PhoneSim />
    </aside>

    <section class="flow panel">
      <FlowMap />
    </section>

    <section class="slow panel">
      <SlowMotion />
    </section>

    <footer class="foot">
      <ScenarioBar theme="dark" />
    </footer>
  </div>
</template>

<script setup lang="ts">
import PhoneSim from '../components/stage/PhoneSim.vue'
import FlowMap from '../components/stage/FlowMap.vue'
import SlowMotion from '../components/stage/SlowMotion.vue'
import ScenarioBar from '../components/shared/ScenarioBar.vue'
import { useLive } from '../lib/live'

useLive()
</script>

<style scoped>
.stage {
  height: 100vh;
  min-height: 720px;
  display: grid;
  grid-template-columns: clamp(320px, 22vw, 380px) 1fr;
  grid-template-rows: 48px minmax(0, 1.35fr) minmax(0, 1fr) auto;
  grid-template-areas:
    'top top'
    'left flow'
    'left slow'
    'foot foot';
  gap: 12px;
  padding: 10px 14px 14px;
  background:
    radial-gradient(1200px 700px at 60% -10%, rgba(63, 208, 224, 0.07), transparent 60%),
    var(--bg);
  overflow: hidden;
}
.top {
  grid-area: top;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--text);
  text-decoration: none;
}
.mark {
  width: 26px;
  height: 26px;
}
.name {
  font-family: var(--font-latin);
  font-weight: 500;
  font-size: 18px;
}
.sub {
  color: var(--text-3);
  font-size: 13px;
}
.links {
  display: flex;
  gap: 18px;
}
.links a {
  color: var(--text-2);
  font-size: 13px;
  text-decoration: none;
}
.links a:hover {
  color: var(--c-flow);
}
.left {
  grid-area: left;
  min-height: 0;
}
.panel {
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  background: linear-gradient(180deg, rgba(20, 48, 74, 0.45), rgba(16, 36, 56, 0.45));
  min-height: 0;
  padding: 12px 14px;
}
.flow {
  grid-area: flow;
  padding: 8px 10px 6px;
}
.slow {
  grid-area: slow;
}
.foot {
  grid-area: foot;
}
</style>
