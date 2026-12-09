<template>
  <div class="sheet">
    <table class="table">
      <thead>
        <tr>
          <th style="width: 90px">版本</th>
          <th style="width: 170px">时间</th>
          <th>变更</th>
          <th style="width: 90px">规则数</th>
          <th style="width: 140px"></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="v in list" :key="v.version">
          <td class="num ver">v{{ v.version }}</td>
          <td class="num muted">{{ fmt(v.updated_at) }}</td>
          <td>{{ v.comment }}</td>
          <td class="num">{{ v.rules }}</td>
          <td class="r">
            <span v-if="v.current" class="pill ok">当前</span>
            <button v-else class="btn small" @click="rollback(v.version)">回滚到此版本</button>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { api } from '../../lib/api'
import { useLive } from '../../lib/live'
import { act } from '../../lib/toast'

const { state, refreshConfig } = useLive()
const list = ref<any[]>([])

function fmt(s: string) {
  const d = new Date(s)
  return d.toLocaleString('zh-CN', { hour12: false })
}
async function load() {
  list.value = await api.get('/api/versions')
}
async function rollback(v: number) {
  if (!confirm(`回滚到版本 v${v}？会生成一个新版本，内容与 v${v} 相同。`)) return
  await act(() => api.post(`/api/versions/${v}/rollback`), `已回滚到 v${v}`)
  refreshConfig()
  load()
}
watch(() => state.configVersion, load)
onMounted(load)
</script>

<style scoped>
.ver {
  font-size: 17px;
}
.r {
  text-align: right;
}
</style>
