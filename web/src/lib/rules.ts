import type { Rule, Target } from './api'
import { poolLabel, LB_LABELS } from './meta'

export function targetText(t?: Target) {
  if (!t) return ''
  if (t.pool) return poolLabel(t.pool)
  if (t.selector) return '标签子集：' + t.selector
  if (t.instance) return '指定实例：' + t.instance
  if (t.dynamic) return `动态映射：${t.dynamic.dataset}`
  return ''
}

/** 用一句话描述规则命中后做什么。 */
export function actionText(r: Rule) {
  const a = r.action || {}
  const parts: string[] = []
  if (a.reject) parts.push(`直接返回 ${a.reject.status}`)
  if (a.target) parts.push('→ ' + targetText(a.target))
  if (a.lb && a.lb !== 'p2c_ewma') parts.push(LB_LABELS[a.lb] || a.lb)
  if (a.ratelimit) parts.push(`限流 ${a.ratelimit.qps} QPS`)
  if (a.fault) parts.push(a.fault.abort_status ? `注入错误 ${a.fault.abort_status}` : `注入延迟 ${a.fault.delay_ms}ms`)
  if (a.mirror) parts.push(`镜像到${poolLabel(a.mirror.pool)}`)
  if (a.lane) parts.push(`泳道 ${a.lane}`)
  if (a.skip?.length) parts.push('豁免 ' + a.skip.map((s) => SKIP_LABELS[s] || s).join('、'))
  return parts.join('，') || '—'
}

export const SKIP_LABELS: Record<string, string> = {
  ratelimit: '限流',
  fault: '故障注入',
  canary: '灰度',
  mirror: '镜像',
}

export function blankRule(): Rule {
  return {
    id: 'rule-' + Date.now().toString(36).slice(-5),
    name: '',
    description: '',
    kind: 'route',
    priority: 500,
    enabled: true,
    match: '',
    action: { target: { pool: 'default' }, lb: 'p2c_ewma' },
    fallback: { pool: 'default' },
  }
}

/** 规则里可以引用的字段，用于编辑器里的提示。 */
export const FIELD_HINTS = [
  { name: 'msisdn', desc: '号码（已归一化）' },
  { name: 'city', desc: '归属地市' },
  { name: 'province', desc: '归属省份' },
  { name: 'channel', desc: '渠道' },
  { name: 'client_version', desc: '客户端版本' },
  { name: 'tenant', desc: '集团客户编码' },
  { name: 'stress', desc: '压测标记' },
  { name: 'ua', desc: 'User-Agent' },
  { name: 'req.path', desc: '请求路径' },
  { name: 'req.method', desc: '请求方法' },
  { name: "req.header['x-..']", desc: '任意请求头' },
  { name: 'body.order.amount', desc: '请求体字段' },
  { name: 'now.hour', desc: '当前小时' },
  { name: 'ds.名称', desc: '数据集' },
]
