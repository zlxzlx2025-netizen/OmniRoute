// 剧本编排：剧本由控制面提供，步骤里的动作在浏览器里依次执行，
// 进度同步回控制面，监控大屏据此显示剧本进度并聚焦相关面板。
import { reactive } from 'vue'
import { api } from './api'
import { submitHero } from './hero'

export interface ScenarioStep {
  say: string
  detail?: string
  focus?: string[]
  actions?: any[]
}

export interface Scenario {
  id: string
  order: number
  title: string
  summary: string
  steps: ScenarioStep[]
}

export const runner = reactive({
  list: [] as Scenario[],
  current: null as Scenario | null,
  step: -1, // -1 表示尚未开始
  running: false,
  error: '',
  note: '', // 当前步骤动作产生的结论（如回放验证结果）
  noteLevel: 'info' as 'info' | 'warn',
  log: [] as string[],
})

export async function loadScenarios() {
  runner.list = await api.get<Scenario[]>('/api/scenarios')
  return runner.list
}

export function selectScenario(id: string) {
  runner.current = runner.list.find((s) => s.id === id) || null
  runner.step = -1
  runner.error = ''
  runner.note = ''
  runner.log = []
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

async function runAction(a: any) {
  const [kind] = Object.keys(a)
  const v = a[kind]
  switch (kind) {
    case 'fault':
      return api.post('/sim/api/faults', v)
    case 'fault_reset':
      return api.post('/sim/api/faults/reset', {})
    case 'rule_enable':
      return api.post(`/api/rules/${v}/enable`)
    case 'rule_disable':
      return api.post(`/api/rules/${v}/disable`)
    case 'rule_upsert': {
      try {
        return await api.put(`/api/rules/${v.id}`, v)
      } catch {
        return api.post('/api/rules', v)
      }
    }
    case 'rule_delete':
      return api.del(`/api/rules/${v}`).catch(() => {})
    case 'dataset_add':
      return api.post(`/api/datasets/${v.name}/items`, { add: v.items })
    case 'dataset_remove':
      return api.post(`/api/datasets/${v.name}/items`, { remove: v.items })
    case 'release_weight':
      return api.post(`/api/releases/${v.id}/weight`, { weight: v.weight })
    case 'release_action':
      return api.post(`/api/releases/${v.id}/${v.action}`)
    case 'scale':
      return api.post('/sim/api/scale', v)
    case 'loadgen':
      return api.put('/loadgen/api/loadgen', v)
    case 'submit':
      return submitHero(v.persona, v.api || 'order')
    case 'wait':
      return sleep(Number(v) || 0)
    case 'reset':
      return api.post('/api/demo/reset')
    case 'replay_check': {
      const r = await api.post('/api/replay-check', { rules: v.rules, delete: v.delete, announce: true })
      if (r.errors?.length) throw new Error(r.errors.map((e: any) => e.error).join('；'))
      runner.note = r.summary
      const vipHit = (r.affected || []).some((a: any) => a.rule_id === 'vip-guarantee')
      runner.noteLevel = vipHit || r.shadowed?.length ? 'warn' : 'info'
      return r
    }
  }
  throw new Error('未知动作：' + kind)
}

async function syncState() {
  const sc = runner.current
  if (!sc) return
  const st = sc.steps[runner.step]
  await api
    .post('/api/scenario-state', {
      scenario_id: sc.id,
      title: sc.title,
      step: runner.step + 1,
      total: sc.steps.length,
      say: st?.say || '',
      focus: st?.focus || [],
    })
    .catch(() => {})
}

export async function goTo(index: number) {
  const sc = runner.current
  if (!sc || runner.running || index < 0 || index >= sc.steps.length) return
  runner.running = true
  runner.error = ''
  runner.step = index
  runner.note = ''
  await syncState()
  try {
    for (const a of sc.steps[index].actions || []) {
      await runAction(a)
    }
  } catch (e: any) {
    runner.error = e?.message || String(e)
  } finally {
    runner.running = false
  }
}

export function next() {
  return goTo(runner.step + 1)
}

export function hasNext() {
  return !!runner.current && runner.step < runner.current.steps.length - 1
}

export async function resetDemo() {
  runner.running = true
  try {
    await api.post('/api/demo/reset')
    runner.step = -1
  } finally {
    runner.running = false
  }
}
