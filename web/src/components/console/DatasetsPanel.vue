<template>
  <div class="dp">
    <aside class="sheet list">
      <button v-for="d in list" :key="d.name" :class="['di', { on: sel?.name === d.name }]" @click="open(d.name)">
        <span class="dn">{{ d.name }}</span>
        <span class="dd">{{ TYPE[d.type] }} · <span class="num">{{ d.size }}</span> 条</span>
      </button>
    </aside>

    <section v-if="sel" class="sheet">
      <header class="sheet-h">
        <h3>{{ sel.name }}</h3>
        <span class="pill">{{ TYPE[sel.type] }}</span>
        <span class="muted">{{ sel.description }}</span>
      </header>
      <div class="sheet-b body">
        <p class="muted ref">在规则中引用：<code class="code">x in ds.{{ sel.name }}</code></p>

        <template v-if="sel.type === 'hashed_set'">
          <div class="notice info">
            名单以加盐哈希存储，明文不落盘，也不会出现在日志和链路中。当前共 <b class="num">{{ sel.items?.length || 0 }}</b> 个号码。
          </div>
          <div class="edit">
            <textarea v-model="addText" class="textarea num" rows="3" placeholder="输入明文号码，每行一个或用逗号分隔"></textarea>
            <div class="eb">
              <button class="btn primary" :disabled="!addText.trim()" @click="edit('add')">加入名单</button>
              <button class="btn danger" :disabled="!addText.trim()" @click="edit('remove')">移出名单</button>
            </div>
          </div>
        </template>

        <template v-else-if="sel.type === 'set'">
          <div class="chips">
            <span v-for="it in sel.items" :key="it" class="chip">{{ it }}<button :aria-label="'移除 ' + it" @click="removeOne(it)">×</button></span>
            <span v-if="!sel.items?.length" class="muted">名单为空</span>
          </div>
          <div class="addrow">
            <input v-model="addText" class="input" placeholder="新增条目，多个用逗号分隔" @keyup.enter="edit('add')" />
            <button class="btn primary" :disabled="!addText.trim()" @click="edit('add')">添加</button>
          </div>
        </template>

        <table v-else class="table">
          <thead>
            <tr>
              <th>{{ sel.type === 'prefix' ? '号段前缀' : '键' }}</th>
              <th v-for="c in columns" :key="c">{{ COL[c] || c }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(v, k) in sel.entries" :key="k">
              <td class="num">{{ k }}</td>
              <td v-for="c in columns" :key="c">{{ v[c] }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api } from '../../lib/api'
import { act } from '../../lib/toast'

const TYPE: Record<string, string> = { set: '名单', hashed_set: '加盐哈希名单', map: '映射表', prefix: '号段表' }
const COL: Record<string, string> = { province: '省份', city: '地市', instance: '实例' }
const list = ref<any[]>([])
const sel = ref<any>(null)
const addText = ref('')

const columns = computed(() => {
  const set = new Set<string>()
  for (const v of Object.values(sel.value?.entries || {})) Object.keys(v as any).forEach((k) => set.add(k))
  return [...set]
})

async function load() {
  list.value = await api.get('/api/datasets')
}
async function open(name: string) {
  sel.value = await api.get('/api/datasets/' + name)
  addText.value = ''
}
function parseItems() {
  return addText.value
    .split(/[\s,，、]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}
async function edit(kind: 'add' | 'remove') {
  const items = parseItems()
  if (!items.length || !sel.value) return
  await act(() => api.post(`/api/datasets/${sel.value.name}/items`, { [kind]: items }), kind === 'add' ? `已加入 ${items.length} 条` : `已移出 ${items.length} 条`)
  await open(sel.value.name)
  load()
}
async function removeOne(it: string) {
  await act(() => api.post(`/api/datasets/${sel.value.name}/items`, { remove: [it] }), `已移除：${it}`)
  await open(sel.value.name)
  load()
}
onMounted(async () => {
  await load()
  if (list.value.length) open(list.value.find((d) => d.name === 'cutover_cities')?.name || list.value[0].name)
})
</script>

<style scoped>
.dp {
  display: grid;
  grid-template-columns: 260px 1fr;
  gap: 16px;
  align-items: start;
}
.list {
  display: flex;
  flex-direction: column;
  padding: 6px;
}
.di {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 10px 12px;
  border: none;
  background: transparent;
  border-radius: 8px;
  text-align: left;
}
.di:hover {
  background: var(--panel-2);
}
.di.on {
  background: var(--accent-soft);
}
.dn {
  font-family: var(--font-code);
  font-size: 13px;
  font-weight: 600;
}
.dd {
  font-size: 12px;
  color: var(--text-3);
}
.body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.ref {
  margin: 0;
  font-size: 13px;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.chips .chip {
  font-size: 14px;
  padding: 5px 10px;
}
.addrow {
  display: flex;
  gap: 8px;
  max-width: 520px;
}
.edit {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 560px;
}
.eb {
  display: flex;
  gap: 8px;
}
</style>
