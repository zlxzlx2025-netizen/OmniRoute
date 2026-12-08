<template>
  <div class="rp">
    <div class="toolbar">
      <input v-model="q" class="input search" placeholder="搜索规则名称、条件或目标" aria-label="搜索规则" />
      <div class="seg" role="tablist" aria-label="规则类型">
        <button v-for="k in kinds" :key="k.id" :class="{ on: kind === k.id }" @click="kind = k.id">{{ k.label }}</button>
      </div>
      <span class="grow"></span>
      <router-link to="/console/templates" class="btn">从模板出题</router-link>
      <button class="btn primary" @click="openNew">新建规则</button>
    </div>

    <div class="sheet">
      <table class="table">
        <thead>
          <tr>
            <th style="width: 70px">优先级</th>
            <th>规则</th>
            <th style="width: 70px">类型</th>
            <th>条件</th>
            <th>命中后</th>
            <th style="width: 90px; text-align: right">命中/秒</th>
            <th style="width: 60px">启用</th>
            <th style="width: 110px"></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows" :key="r.id" :class="{ off: !r.enabled }">
            <td class="num pr">{{ r.priority }}</td>
            <td>
              <div class="rname">{{ r.name || r.id }}</div>
              <div class="rdesc">{{ r.description }}</div>
            </td>
            <td><span :class="['pill', r.kind]">{{ r.kind === 'route' ? '路由' : '修饰' }}</span></td>
            <td><code class="code">{{ r.match }}</code></td>
            <td class="act">{{ actionText(r) }}</td>
            <td class="num hits">{{ hits(r.id) }}</td>
            <td>
              <button :class="['switch', { on: r.enabled }]" role="switch" :aria-checked="r.enabled" :aria-label="(r.enabled ? '停用' : '启用') + r.name" @click="toggle(r)"></button>
            </td>
            <td class="ops">
              <button class="btn small" @click="openEdit(r)">编辑</button>
              <button class="btn small danger" @click="remove(r)">删除</button>
            </td>
          </tr>
          <tr v-if="!rows.length">
            <td colspan="8" class="empty">没有符合条件的规则。</td>
          </tr>
        </tbody>
      </table>
    </div>

    <RuleEditor v-if="editing" :rule="editing" :is-new="isNew" @close="editing = null" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { api, type Rule } from '../../lib/api'
import { useLive } from '../../lib/live'
import { actionText, blankRule } from '../../lib/rules'
import { act } from '../../lib/toast'
import { fmtNum } from '../../lib/format'
import RuleEditor from './RuleEditor.vue'

const { state, refreshConfig } = useLive()
const q = ref('')
const kind = ref<'all' | 'route' | 'modifier'>('all')
const kinds = [
  { id: 'all' as const, label: '全部' },
  { id: 'route' as const, label: '路由型' },
  { id: 'modifier' as const, label: '修饰型' },
]
const editing = ref<Rule | null>(null)
const isNew = ref(false)

const rows = computed(() =>
  state.rules.filter((r) => {
    if (kind.value !== 'all' && r.kind !== kind.value) return false
    const s = q.value.trim()
    if (!s) return true
    return [r.name, r.id, r.match, actionText(r), r.description].join(' ').includes(s)
  }),
)

function hits(id: string) {
  const v = state.s10?.rules?.[id]
  return v ? fmtNum(v, v < 10 ? 1 : 0) : '—'
}

async function toggle(r: Rule) {
  await act(() => api.post(`/api/rules/${r.id}/${r.enabled ? 'disable' : 'enable'}`), r.enabled ? `已停用：${r.name}` : `已启用：${r.name}`)
  refreshConfig()
}
async function remove(r: Rule) {
  if (!confirm(`删除规则「${r.name}」？删除后可以在配置版本里回滚。`)) return
  await act(() => api.del(`/api/rules/${r.id}`), `已删除：${r.name}`)
  refreshConfig()
}
function openNew() {
  isNew.value = true
  editing.value = blankRule()
}
function openEdit(r: Rule) {
  isNew.value = false
  editing.value = JSON.parse(JSON.stringify(r))
}
</script>

<style scoped>
.toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
}
.search {
  max-width: 320px;
}
.grow {
  flex: 1;
}
.toolbar a.btn {
  text-decoration: none;
}
.pr {
  font-size: 16px;
  color: var(--text-2);
}
.rname {
  font-weight: 600;
}
.rdesc {
  color: var(--text-3);
  font-size: 12.5px;
  max-width: 34em;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.act {
  color: var(--text-2);
  font-size: 13px;
  max-width: 280px;
}
.hits {
  text-align: right;
  font-size: 16px;
}
.ops {
  white-space: nowrap;
  text-align: right;
}
.ops .btn + .btn {
  margin-left: 6px;
}
tr.off td {
  color: var(--text-3);
}
tr.off .code {
  opacity: 0.6;
}
.empty {
  text-align: center;
  color: var(--text-3);
  padding: 30px;
}
</style>
