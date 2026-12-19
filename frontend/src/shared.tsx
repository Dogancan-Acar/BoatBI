import { useEffect, useState } from 'react'
export type Boat = {
  id: string
  name: string
  slug: string
  capacity: number
  is_active: boolean
  booking_path: string
  booking_url?: string
  created_at: string
}
type Meta = { total: number; offset: number; limit: number }
type Envelope<T> = { data: T; meta?: Meta }
export class ApiError extends Error {
  constructor(
    message: string,
    public code: string,
    public details: {
      current_unit_price_kurus?: number
      remaining?: number
      fields?: Record<string, string>
    } = {},
  ) {
    super(message)
  }
}
async function request<T>(
  path: string,
  body?: unknown,
  method = body === undefined ? 'GET' : 'POST',
  signal?: AbortSignal,
): Promise<Envelope<T>> {
  const response = await fetch('/api/v1' + path, {
    method,
    credentials: 'same-origin',
    cache: 'no-store',
    signal,
    ...(body === undefined
      ? {}
      : body instanceof FormData
        ? { body } // multipart: Content-Type sınırıyla birlikte tarayıcı belirler
        : { body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } }),
  }).catch(() => {
    throw new Error('Bağlantı kurulamadı. İnternet bağlantınızı kontrol edin.')
  })
  if (
    response.status === 401 &&
    path.startsWith('/admin/') &&
    !['/admin/login', '/admin/logout'].includes(path)
  ) {
    window.dispatchEvent(new Event('session-expired'))
  }
  const result = await response.json().catch(() => null)
  if (!response.ok || !result || !('data' in result)) {
    const err = result?.error
    if (!err || typeof err !== 'object' || typeof err.code !== 'string') {
      throw new Error('Sunucuya ulaşılamadı. Lütfen tekrar deneyin.')
    }
    const fields = Object.values(err.details?.fields ?? {}).join(' ')
    throw new ApiError(
      fields || err.message || 'Sunucuya ulaşılamadı. Lütfen tekrar deneyin.',
      err.code,
      err.details ?? {},
    )
  }
  return result
}
export async function api<T>(path: string, body?: unknown, method?: string) {
  return (await request<T>(path, body, method)).data
}
export function useData<T>(path: string | null, refreshMs = 0) {
  const [version, setVersion] = useState(0)
  const [state, setState] = useState<{ key: string; value?: Envelope<T>; error: string }>()
  const key = version + ' ' + path
  useEffect(() => {
    if (!path) return
    const controller = new AbortController()
    let pending = false
    async function update() {
      if (pending) return
      pending = true
      try {
        const value = await request<T>(path!, undefined, 'GET', controller.signal)
        if (!controller.signal.aborted) setState({ key, value, error: '' })
      } catch (err) {
        if (!controller.signal.aborted) setState({ key, error: (err as Error).message })
      } finally {
        pending = false
      }
    }
    void update()
    const refresh = () => {
      if (!document.hidden) void update()
    }
    if (refreshMs) {
      const timer = window.setInterval(refresh, refreshMs)
      document.addEventListener('visibilitychange', refresh)
      return () => {
        controller.abort()
        window.clearInterval(timer)
        document.removeEventListener('visibilitychange', refresh)
      }
    }
    return () => controller.abort()
  }, [path, key, refreshMs])
  const found = state?.key === key ? state : undefined
  return {
    data: found?.value?.data,
    meta: found?.value?.meta,
    error: found?.error ?? '',
    loading: !!path && !found,
    reload: () => setVersion((v) => v + 1),
  }
}
export const query = (fields: Record<string, string>) => {
  const s = new URLSearchParams(Object.entries(fields).filter(([, v]) => v)).toString()
  return s ? '?' + s : ''
}
const tl = new Intl.NumberFormat('tr-TR', {
  style: 'currency',
  currency: 'TRY',
  minimumFractionDigits: 0,
  maximumFractionDigits: 2,
})
export const money = (n: number | null) => (n == null ? 'Bilinmiyor' : tl.format(n / 100))
export const today = () =>
  new Intl.DateTimeFormat('sv-SE', { timeZone: 'Europe/Istanbul' }).format(new Date())
export const dateLabel = (iso: string) =>
  new Date(iso.slice(0, 10) + 'T12:00:00Z').toLocaleDateString('tr-TR', {
    timeZone: 'Europe/Istanbul',
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  })
// İşletme paneli B amblemli logoyu, müşteriye açık sayfalar (QR rezervasyon, QR afişi) güneşli logoyu kullanır.
export function Brand({ variant = 'admin' }: { variant?: 'admin' | 'guest' }) {
  return (
    <span className="brand">
      {variant === 'guest' ? (
        <img src="/logo-guest.png" alt="Boat BI" width={626} height={360} />
      ) : (
        <img src="/logo.png" alt="Boat BI" width={792} height={240} />
      )}
    </span>
  )
}
