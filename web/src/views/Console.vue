<template>
  <div class="console theme-light">
    <aside class="nav">
      <router-link to="/" class="brand">
        <svg class="mark" viewBox="0 0 32 32" aria-hidden="true">
          <rect width="32" height="32" rx="7" fill="#0B1A2B" />
          <path d="M6 16h7M19 16h7M16 6v7M16 19v7" stroke="#3FD0E0" stroke-width="2.4" stroke-linecap="round" />
          <circle cx="16" cy="16" r="3.6" fill="#F2B33D" />
        </svg>
        <span>
          <span class="name">OmniRoute</span>
          <span class="sub">控制台</span>
        </span>
      </router-link>
      <nav>
        <template v-for="g in groups" :key="g.label">
          <div class="glabel">{{ g.label }}</div>
          <router-link v-for="t in g.tabs" :key="t.id" :to="'/console/' + t.id" :class="['item', { on: tab === t.id }]">
            <span>{{ t.label }}</span>
            <span v-if="t.badge" class="badge num">{{ t.badge() }}</span>
          </router-link>
        </template>
      </nav>
      <div class="navfoot">
        <a href="/stage" target="_blank" rel="noopener">演示主舞台</a>
        <a href="/screen" target="_blank" rel="noopener">监控大屏</a>
      </div>
    </aside>

    <main class="main">
      <header class="bar">
        <div>
          <h1>{{ current.label }}</h1>
          <p class="desc">{{ current.desc }}</p>
        </div>
        <dl class="mini">
          <div><dt>流量</dt><dd class="num">{{ fmtNum(state.s1?.total_qps ?? 0) }} <small>QPS</small></dd></div>
          <div><dt>成功率</dt><dd :class="['num', okTone]">{{ okRate }}</dd></div>
          <div><dt>配置版本</dt><dd class="num">v{{ state.configVersion }}</dd></div>
          <div><dt>熔断</dt><dd :class="['num', state.ejected ? 'bad' : '']">{{ state.ejected }} <small>台</small></dd></div>
        </dl>
      </header>
      <div class="content">
        <component :is="current.comp" />
      </div>
    </main>

    <Toasts />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent } from 'vue'
import { useRoute } from 'vue-router'
import { useLive } from '../lib/live'
import { fmtNum } from '../lib/format'
import Toasts from '../components/console/Toasts.vue'
import '../styles/console.css'

const { state } = useLive()
const route = useRoute()

const tabs = {
  rules: { id: 'rules', label: '路由规则', desc: '按优先级从高到低求值：修饰型规则叠加生效，路由型规则命中第一条即停止。改动保存后立即推送到网关。', comp: defineAsyncComponent(() => import('../components/console/RulesPanel.vue')), badge: () => state.rules.filter((r) => r.enabled).length },
  templates: { id: 'templates', label: '现场出题', desc: '选一个模板，填几个参数，先试跑和回放验证，再一键发布。计时从选中模板开始。', comp: defineAsyncComponent(() => import('../components/console/TemplatesPanel.vue')) },
  releases: { id: 'releases', label: '灰度发布', desc: '按号码确定性分桶，把基线池的一部分流量切到灰度池；指标越过阈值时自动回滚。', comp: defineAsyncComponent(() => import('../components/console/ReleasesPanel.vue')) },
  datasets: { id: 'datasets', label: '数据集', desc: '规则引用的名单、号段表和映射表。与规则分开管理，修改后单独热更新。', comp: defineAsyncComponent(() => import('../components/console/DatasetsPanel.vue')) },
  ops: { id: 'ops', label: '故障与流量', desc: '调整背景流量、注入故障、扩缩容。所有操作都会出现在监控大屏的事件时间线上。', comp: defineAsyncComponent(() => import('../components/console/OpsPanel.vue')) },
  versions: { id: 'versions', label: '配置版本', desc: '每次修改生成一个版本，可以回滚到任意历史版本。回滚本身也会生成新版本，历史可追溯。', comp: defineAsyncComponent(() => import('../components/console/VersionsPanel.vue')) },
  scenarios: { id: 'scenarios', label: '演示剧本', desc: '9 个剧本，按步骤推进。每一步的操作自动执行，监控大屏同步聚焦相关面板。', comp: defineAsyncComponent(() => import('../components/console/ScenariosPanel.vue')) },
} as const

const groups = [
  { label: '配置', tabs: [tabs.rules, tabs.templates, tabs.releases, tabs.datasets] },
  { label: '运维', tabs: [tabs.ops, tabs.versions] },
  { label: '演示', tabs: [tabs.scenarios] },
]

const tab = computed(() => (route.params.tab as string) || 'rules')
const current = computed(() => (tabs as any)[tab.value] || tabs.rules)
const okRate = computed(() => {
  const a = state.s10?.all
  return a && a.count ? ((1 - a.error_rate) * 100).toFixed(2) + '%' : '—'
})
const okTone = computed(() => ((state.s10?.all.error_rate ?? 0) > 0.01 ? 'bad' : 'good'))
</script>

<style scoped>
.console {
  display: grid;
  grid-template-columns: 220px 1fr;
  height: 100vh;
}
.nav {
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--line);
  background: #fbfcfe;
  padding: 18px 12px;
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 8px 20px;
  color: var(--text);
  text-decoration: none;
}
.mark {
  width: 30px;
  height: 30px;
}
.name {
  display: block;
  font-family: var(--font-latin);
  font-weight: 500;
  font-size: 16px;
  line-height: 1.1;
}
.sub {
  font-size: 12px;
  color: var(--text-3);
}
nav {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.glabel {
  font-size: 12px;
  color: var(--text-3);
  padding: 14px 10px 6px;
}
.item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-radius: 8px;
  color: var(--text-2);
  text-decoration: none;
  font-size: 14px;
}
.item:hover {
  background: #f0f3f8;
  color: var(--text);
}
.item.on {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: 600;
}
.badge {
  font-size: 13px;
  color: var(--text-3);
}
.item.on .badge {
  color: var(--accent);
}
.navfoot {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 12px 10px 0;
  border-top: 1px solid var(--line-soft);
}
.navfoot a {
  color: var(--text-2);
  font-size: 13px;
  text-decoration: none;
}
.navfoot a:hover {
  color: var(--accent);
}
.main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.bar {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 24px;
  padding: 22px 28px 16px;
  border-bottom: 1px solid var(--line);
  background: #fff;
}
h1 {
  margin: 0;
  font-size: 22px;
  font-weight: 700;
}
.desc {
  margin: 4px 0 0;
  color: var(--text-2);
  font-size: 13.5px;
  max-width: 60em;
}
.mini {
  display: flex;
  gap: 28px;
  margin: 0;
}
.mini dt {
  font-size: 12px;
  color: var(--text-3);
}
.mini dd {
  margin: 0;
  font-size: 22px;
  line-height: 1.2;
  white-space: nowrap;
}
.mini small {
  font-size: 12px;
  color: var(--text-3);
}
.mini .good {
  color: #11895f;
}
.mini .bad {
  color: #c62f35;
}
.content {
  flex: 1;
  overflow: auto;
  padding: 22px 28px 40px;
}
</style>
