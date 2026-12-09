<template>
  <div class="home theme-dark">
    <header class="brand">
      <svg class="mark" viewBox="0 0 32 32" aria-hidden="true">
        <path d="M6 16h7M19 16h7M16 6v7M16 19v7" stroke="#3FD0E0" stroke-width="2.4" stroke-linecap="round" />
        <circle cx="16" cy="16" r="3.6" fill="#F2B33D" />
      </svg>
      <span class="name">OmniRoute</span>
      <span class="sub">智能流量调度平台</span>
    </header>

    <main class="hero">
      <h1>
        <span class="line">任何一条路由规则，</span>
        <span class="line">配置即生效。</span>
      </h1>
      <p class="lede">
        几十种奇葩路由需求，由六种基本单元组合而成：提取器、数据集、条件、动作、目标选择器、弹性策略。
        新需求只改配置，不写代码。
      </p>

      <dl class="live">
        <div>
          <dt>当前流量</dt>
          <dd><span class="num big">{{ fmtNum(state.s1?.total_qps ?? 0) }}</span><span class="unit">QPS</span></dd>
        </div>
        <div>
          <dt>后端实例</dt>
          <dd><span class="num big">{{ fmtNum(instances.length) }}</span><span class="unit">台</span></dd>
        </div>
        <div>
          <dt>生效规则</dt>
          <dd><span class="num big">{{ enabledRules }}</span><span class="unit">条</span></dd>
        </div>
        <div>
          <dt>业务 P99</dt>
          <dd><span class="num big">{{ fmtNum(state.s10?.all.p99_ms ?? 0) }}</span><span class="unit">ms</span></dd>
        </div>
      </dl>
    </main>

    <nav class="entries" aria-label="进入">
      <router-link to="/stage" class="entry primary">
        <span class="t">演示主舞台</span>
        <span class="d">左边办理业务，右边看这一个请求穿过网关、应用服务器和数据库。讲解从这里开始。</span>
      </router-link>
      <router-link to="/screen" class="entry">
        <span class="t">监控大屏</span>
        <span class="d">2000 个实例的实时热力图、规则命中分布、灰度对比和事件时间线。适合投到会议室大屏。</span>
      </router-link>
      <router-link to="/console" class="entry">
        <span class="t">控制台</span>
        <span class="d">管理规则、灰度、数据集和版本，注入故障，现场出题。</span>
      </router-link>
    </nav>

    <footer class="foot">
      <span :class="['dot', state.connected ? 'on' : 'off']"></span>
      {{ state.connected ? '已连接到平台' : '正在连接平台…' }}
      <span class="sep"></span>
      配置版本 <span class="num">v{{ state.configVersion }}</span>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useLive } from '../lib/live'
import { fmtNum } from '../lib/format'

const { state, instances } = useLive()
const enabledRules = computed(() => state.rules.filter((r) => r.enabled).length)
</script>

<style scoped>
.home {
  min-height: 100%;
  display: grid;
  grid-template-rows: auto 1fr auto auto;
  padding: 36px clamp(24px, 6vw, 96px) 28px;
  background:
    radial-gradient(1200px 600px at 85% -10%, rgba(63, 208, 224, 0.1), transparent 60%),
    var(--bg);
}
.brand {
  display: flex;
  align-items: center;
  gap: 12px;
}
.mark {
  width: 30px;
  height: 30px;
}
.name {
  font-family: var(--font-latin);
  font-weight: 500;
  font-size: 20px;
  letter-spacing: 0.02em;
}
.sub {
  color: var(--text-2);
  font-size: 14px;
}
.hero {
  align-self: center;
  max-width: 980px;
  padding: 56px 0 40px;
}
h1 {
  margin: 0 0 24px;
  font-weight: 600;
  font-size: clamp(36px, 5.4vw, 68px);
  line-height: 1.18;
  letter-spacing: 0.01em;
}
h1 .line {
  display: block;
}
h1 .line:last-child {
  color: var(--c-flow);
}
.lede {
  max-width: 40em;
  color: var(--text-2);
  font-size: 17px;
  line-height: 1.8;
  margin: 0 0 44px;
}
.live {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 56px;
  margin: 0;
}
.live dt {
  color: var(--text-3);
  font-size: 13px;
  margin-bottom: 2px;
}
.live dd {
  margin: 0;
  display: flex;
  align-items: baseline;
  gap: 6px;
}
.big {
  font-size: 40px;
  font-weight: 500;
  line-height: 1;
}
.unit {
  color: var(--text-3);
  font-size: 13px;
}
.entries {
  display: grid;
  grid-template-columns: 1.4fr 1fr 1fr;
  gap: 16px;
  margin-bottom: 28px;
}
.entry {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 22px 24px;
  border: 1px solid var(--line);
  border-radius: var(--r-m);
  color: var(--text);
  text-decoration: none;
  background: rgba(16, 36, 56, 0.6);
  transition: border-color 0.2s, background 0.2s;
}
.entry:hover {
  border-color: var(--c-flow);
  background: rgba(20, 48, 74, 0.8);
}
.entry.primary {
  border-color: rgba(242, 179, 61, 0.55);
}
.entry.primary:hover {
  border-color: var(--c-vip);
}
.entry .t {
  font-size: 18px;
  font-weight: 600;
}
.entry .d {
  color: var(--text-2);
  font-size: 13.5px;
  line-height: 1.7;
}
.foot {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-3);
  font-size: 13px;
}
.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.dot.on {
  background: var(--c-ok);
  box-shadow: 0 0 8px var(--c-ok);
}
.dot.off {
  background: var(--c-error);
}
.sep {
  width: 1px;
  height: 12px;
  background: var(--line);
  margin: 0 8px;
}
@media (max-width: 860px) {
  .entries {
    grid-template-columns: 1fr;
  }
}
</style>
