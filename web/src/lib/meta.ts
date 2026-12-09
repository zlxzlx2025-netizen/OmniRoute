// 池、角色、事件等的展示信息。颜色与 base.css 的语义色保持一致。

export const POOLS: Record<string, { label: string; color: string; order: number }> = {
  default: { label: '默认池', color: '#3fd0e0', order: 1 },
  newsys: { label: '割接新系统', color: '#5aa9ff', order: 2 },
  vip: { label: 'VIP 保障池', color: '#f2b33d', order: 3 },
  canary: { label: '灰度版本', color: '#9b8cff', order: 4 },
  legacy: { label: '老客户端兼容池', color: '#8a9bb0', order: 5 },
  honeypot: { label: '蜜罐', color: '#c77dba', order: 6 },
}

export function poolLabel(p: string) {
  return POOLS[p]?.label ?? p
}

export function poolColor(p: string) {
  return POOLS[p]?.color ?? '#6d859b'
}

export const DB_NODES: Record<string, { label: string; role: string }> = {
  primary: { label: '主库', role: '写' },
  'replica-1': { label: '从库 1', role: '读' },
  'replica-2': { label: '从库 2', role: '读' },
  shadow: { label: '影子库', role: '压测' },
}

export const PERSONA_LABELS: Record<string, string> = {
  normal: '普通用户',
  vip: 'VIP 号码',
  legacy: '老客户端',
  crawler: '爬虫',
  enterprise: '集团客户',
  stress: '压测流量',
  unknown: '未标记',
}

export const LB_LABELS: Record<string, string> = {
  p2c_ewma: 'P2C + EWMA',
  maglev: 'Maglev 一致性哈希',
  bounded_hash: '带负载上限的一致性哈希',
  round_robin: '轮询',
  random: '随机',
}

export const API_LABELS: Record<string, string> = {
  '/api/package/list': '查询套餐',
  '/api/order/submit': '办理套餐',
  '/api/bill/query': '查询账单',
  '/api/user/profile': '用户信息',
}

export const LEVEL_COLORS: Record<string, string> = {
  info: '#3fd0e0',
  success: '#4fd1a0',
  warn: '#f2b33d',
  error: '#ff5a5f',
}
