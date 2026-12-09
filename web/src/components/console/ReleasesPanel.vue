<template>
  <div class="rel">
    <div v-if="!state.releases.length" class="sheet sheet-b muted">暂无灰度发布。</div>
    <article v-for="r in state.releases" :key="r.id" class="sheet card">
      <header class="sheet-h">
        <h3>{{ r.name }}</h3>
        <span :class="['pill', toneOf(r.status)]">{{ STATUS[r.status] }}</span>
        <span class="muted">{{ poolLabel(r.baseline_pool) }} → {{ poolLabel(r.canary_pool) }} {{ r.canary_version }}</span>
      </header>
      <div class="sheet-b body">
        <div class="weight">
          <div class="wv"><span class="num">{{ draft[r.id] ?? r.strategy.weight }}</span><small>%</small></div>
          <div class="wl">灰度比例</div>
          <input
            :value="draft[r.id] ?? r.strategy.weight"
            type="range"
            min="0"
            max="100"
            step="1"
            class="range"
            :aria-label="r.name + '灰度比例'"
            @input="draft[r.id] = Number(($event.target as HTMLInputElement).value)"
          />
          <div class="presets">
            <button v-for="p in [0, 1, 5, 10, 20, 50, 100]" :key="p" class="btn small" @click="draft[r.id] = p">{{ p }}%</button>
          </div>
          <div class="apply">
            <button class="btn primary" :disabled="(draft[r.id] ?? r.strategy.weight) === r.strategy.weight && r.status === 'running'" @click="applyWeight(r)">应用比例</button>
            <button v-if="r.status === 'running'" class="btn" @click="action(r, 'pause', '已暂停')">暂停</button>
            <button v-if="r.status === 'paused' || r.status === 'rolled_back'" class="btn" @click="action(r, 'resume', '已恢复')">恢复</button>
            <button class="btn danger" :disabled="r.status === 'rolled_back'" @click="action(r, 'rollback', '已回滚')">回滚</button>
            <button class="btn" :disabled="r.status === 'promoted'" @click="action(r, 'promote', '已全量')">全量发布</button>
          </div>
          <div v-if="r.status_reason" class="notice bad">{{ r.status_reason }}</div>
        </div>

        <div class="live">
          <div class="lt">实时对比（近 10 秒）</div>
          <table class="table cmp">
            <thead>
              <tr><th></th><th>QPS</th><th>错误率</th><th>P99</th></tr>
            </thead>
            <tbody>
              <tr>
                <td><i class="dot" style="background: #9b8cff"></i> 灰度</td>
                <td class="num">{{ fmtNum(stat(r.canary_pool)?.qps ?? 0, 1) }}</td>
                <td class="num">{{ fmtPct(stat(r.canary_pool)?.error_rate ?? 0, 2) }}</td>
                <td class="num">{{ fmtNum(stat(r.canary_pool)?.p99_ms ?? 0) }} ms</td>
              </tr>
              <tr>
                <td><i class="dot" style="background: #3fd0e0"></i> 基线</td>
                <td class="num">{{ fmtNum(stat(r.baseline_pool)?.qps ?? 0, 1) }}</td>
                <td class="num">{{ fmtPct(stat(r.baseline_pool)?.error_rate ?? 0, 2) }}</td>
                <td class="num">{{ fmtNum(stat(r.baseline_pool)?.p99_ms ?? 0) }} ms</td>
              </tr>
            </tbody>
          </table>
          <dl class="conf">
            <div><dt>分桶</dt><dd>按 <code class="code">{{ r.strategy.bucket_key || 'msisdn' }}</code>，盐值 <code class="code">{{ r.strategy.salt }}</code></dd></div>
            <div v-if="r.strategy.exclude"><dt>排除</dt><dd><code class="code">{{ r.strategy.exclude }}</code></dd></div>
            <div v-if="r.auto_rollback?.enabled">
              <dt>自动回滚</dt>
              <dd>
                错误率超过基线 {{ r.auto_rollback.error_rate_ratio }} 倍（且不低于 {{ fmtPct(r.auto_rollback.min_error_rate || 0.02, 0) }}），或 P99 超过基线
                {{ r.auto_rollback.p99_ratio }} 倍；至少 {{ r.auto_rollback.min_samples }} 个样本
              </dd>
            </div>
          </dl>
        </div>
      </div>
    </article>
  </div>
</template>

<script setup lang="ts">
import { reactive } from 'vue'
import { api, type Release } from '../../lib/api'
import { useLive } from '../../lib/live'
import { poolLabel } from '../../lib/meta'
import { act } from '../../lib/toast'
import { fmtNum, fmtPct } from '../../lib/format'

const { state, refreshConfig } = useLive()
const draft = reactive<Record<string, number>>({})
const STATUS: Record<string, string> = { running: '进行中', paused: '已暂停', rolled_back: '已回滚', promoted: '已全量' }
const toneOf = (s: string) => ({ running: 'modifier', paused: '', rolled_back: 'bad', promoted: 'ok' })[s] || ''
const stat = (p: string) => state.s10?.pools?.[p]

async function applyWeight(r: Release) {
  const w = draft[r.id] ?? r.strategy.weight
  await act(() => api.post(`/api/releases/${r.id}/weight`, { weight: w }), `灰度比例已调整为 ${w}%`)
  delete draft[r.id]
  refreshConfig()
}
async function action(r: Release, a: string, ok: string) {
  await act(() => api.post(`/api/releases/${r.id}/${a}`), ok)
  delete draft[r.id]
  refreshConfig()
}
</script>

<style scoped>
.rel {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.body {
  display: grid;
  grid-template-columns: 1fr 1.2fr;
  gap: 32px;
}
.weight {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.wv {
  display: flex;
  align-items: baseline;
  gap: 4px;
  color: #5b4bc4;
}
.wv .num {
  font-size: 64px;
  line-height: 1;
}
.wv small {
  font-size: 18px;
}
.wl {
  color: var(--text-3);
  font-size: 12.5px;
  margin-top: -6px;
}
.presets,
.apply {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.lt {
  font-size: 12.5px;
  color: var(--text-3);
  margin-bottom: 6px;
}
.cmp td {
  padding: 8px 12px;
}
.cmp .num {
  font-size: 16px;
}
.conf {
  margin: 14px 0 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 13px;
}
.conf div {
  display: grid;
  grid-template-columns: 70px 1fr;
  gap: 8px;
}
.conf dt {
  color: var(--text-3);
}
.conf dd {
  margin: 0;
  color: var(--text-2);
  line-height: 1.7;
}
</style>
