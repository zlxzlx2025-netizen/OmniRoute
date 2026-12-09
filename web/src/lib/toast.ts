import { reactive } from 'vue'

export interface Toast {
  id: number
  kind: 'ok' | 'bad' | 'info'
  text: string
}

export const toasts = reactive<Toast[]>([])
let seq = 0

export function toast(text: string, kind: Toast['kind'] = 'ok', ms = 3200) {
  const t = { id: ++seq, kind, text }
  toasts.push(t)
  setTimeout(() => {
    const i = toasts.findIndex((x) => x.id === t.id)
    if (i >= 0) toasts.splice(i, 1)
  }, ms)
}

/** 执行一个异步操作：成功时提示 ok，失败时提示错误信息。 */
export async function act<T>(fn: () => Promise<T>, ok?: string): Promise<T | undefined> {
  try {
    const r = await fn()
    if (ok) toast(ok, 'ok')
    return r
  } catch (e: any) {
    toast(e?.message || String(e), 'bad', 5000)
    return undefined
  }
}
