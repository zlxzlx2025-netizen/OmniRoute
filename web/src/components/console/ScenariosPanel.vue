<template>
  <div class="sc">
    <ScenarioBar theme="light" />
    <div class="cols">
      <aside class="sheet list">
        <button v-for="s in runner.list" :key="s.id" :class="['si', { on: runner.current?.id === s.id }]" @click="selectScenario(s.id)">
          <span class="sn num">{{ s.order }}</span>
          <span>
            <span class="st">{{ s.title }}</span>
            <span class="ss">{{ s.summary }}</span>
          </span>
        </button>
      </aside>
      <section v-if="runner.current" class="sheet">
        <header class="sheet-h">
          <h3>{{ runner.current.title }}</h3>
          <span class="muted">{{ runner.current.steps.length }} 步</span>
        </header>
        <ol class="steps">
          <li v-for="(st, i) in runner.current.steps" :key="i" :class="{ done: i < runner.step, cur: i === runner.step }">
            <span class="idx num">{{ i + 1 }}</span>
            <div>
              <div class="say">{{ st.say }}</div>
              <div v-if="st.detail" class="detail">{{ st.detail }}</div>
              <div v-if="st.actions?.length" class="acts">
                <span v-for="(a, k) in st.actions" :key="k" class="chip">{{ describe(a) }}</span>
              </div>
            </div>
            <button class="btn small" :disabled="runner.running" @click="goTo(i)">执行此步</button>
          </li>
        </ol>
      </section>
      <section v-else class="sheet sheet-b muted">选择左侧的剧本查看步骤。建议同时打开演示主舞台和监控大屏。</section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { runner, loadScenarios, selectScenario, goTo } from '../../lib/scenario'
import { ruleName } from '../../lib/live'
import { poolLabel } from '../../lib/meta'
import ScenarioBar from '../shared/ScenarioBar.vue'

function describe(a: any) {
  const [k] = Object.keys(a)
  const v = a[k]
  switch (k) {
    case 'fault':
      return '注入故障：' + (v.reason || v.selector || (v.ids || []).join('、'))
    case 'fault_reset':
      return '恢复全部故障'
    case 'rule_enable':
      return '启用规则：' + ruleName(v)
    case 'rule_disable':
      return '停用规则：' + ruleName(v)
    case 'rule_upsert':
      return '发布规则：' + v.name
    case 'rule_delete':
      return '删除规则：' + ruleName(v)
    case 'dataset_add':
      return `数据集 ${v.name} 加入 ${v.items.join('、')}`
    case 'dataset_remove':
      return `数据集 ${v.name} 移出 ${v.items.join('、')}`
    case 'release_weight':
      return `灰度比例调整为 ${v.weight}%`
    case 'release_action':
      return '灰度操作：' + v.action
    case 'scale':
      return `${poolLabel(v.pool)} ${v.delta > 0 ? '扩容' : '缩容'} ${Math.abs(v.delta)} 台`
    case 'loadgen':
      return '调整背景流量' + (v.qps ? ` ${v.qps} QPS` : '')
    case 'submit':
      return `以「${v.persona}」身份发起请求`
    case 'wait':
      return `等待 ${v / 1000} 秒`
    case 'reset':
      return '恢复现场'
    case 'replay_check':
      return `回放验证：${v.rules?.[0]?.name || ''}（优先级 ${v.rules?.[0]?.priority ?? ''}）`
  }
  return k
}
onMounted(() => {
  if (!runner.list.length) loadScenarios()
})
</script>

<style scoped>
.sc {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.cols {
  display: grid;
  grid-template-columns: 340px 1fr;
  gap: 16px;
  align-items: start;
}
.list {
  padding: 6px;
  display: flex;
  flex-direction: column;
}
.si {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  text-align: left;
  border: none;
  background: transparent;
  padding: 10px;
  border-radius: 8px;
}
.si:hover {
  background: var(--panel-2);
}
.si.on {
  background: var(--accent-soft);
}
.sn {
  font-size: 22px;
  line-height: 1;
  color: var(--text-3);
  width: 20px;
}
.si.on .sn {
  color: var(--accent);
}
.st {
  display: block;
  font-weight: 600;
}
.ss {
  display: block;
  font-size: 12.5px;
  color: var(--text-3);
  line-height: 1.55;
  margin-top: 2px;
}
.steps {
  list-style: none;
  margin: 0;
  padding: 8px 18px 16px;
}
.steps li {
  display: grid;
  grid-template-columns: 30px 1fr auto;
  gap: 12px;
  align-items: start;
  padding: 12px 0;
  border-bottom: 1px solid var(--line-soft);
}
.steps li:last-child {
  border-bottom: none;
}
.idx {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  border-radius: 50%;
  background: var(--panel-2);
  border: 1px solid var(--line);
  font-size: 15px;
  color: var(--text-2);
}
li.done .idx {
  background: #e7f8f1;
  border-color: #b5e8d2;
  color: #11895f;
}
li.cur .idx {
  background: var(--accent);
  border-color: var(--accent);
  color: #fff;
}
.say {
  font-weight: 600;
}
.detail {
  color: var(--text-2);
  font-size: 13px;
  margin-top: 2px;
  line-height: 1.7;
}
.acts {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}
</style>
