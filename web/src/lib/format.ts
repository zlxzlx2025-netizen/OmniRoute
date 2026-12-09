export function fmtTime(ms: number, withSeconds = true) {
  const d = new Date(ms)
  const p = (n: number) => String(n).padStart(2, '0')
  return withSeconds ? `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}` : `${p(d.getHours())}:${p(d.getMinutes())}`
}

export function fmtNum(n: number, digits = 0) {
  if (n === undefined || n === null || Number.isNaN(n)) return '—'
  return n.toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: digits })
}

export function fmtPct(r: number, digits = 1) {
  if (r === undefined || r === null || Number.isNaN(r)) return '—'
  return (r * 100).toFixed(digits) + '%'
}

export function fmtMs(ms: number) {
  if (ms === undefined || ms === null) return '—'
  if (ms >= 1000) return (ms / 1000).toFixed(2) + ' s'
  if (ms >= 100) return Math.round(ms) + ' ms'
  return ms.toFixed(1) + ' ms'
}

export function relTime(ms: number) {
  const s = Math.max(0, Math.round((Date.now() - ms) / 1000))
  if (s < 5) return '刚刚'
  if (s < 60) return `${s} 秒前`
  if (s < 3600) return `${Math.floor(s / 60)} 分钟前`
  return fmtTime(ms, false)
}
