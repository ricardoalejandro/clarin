'use client'

import { createContext, useCallback, useContext, useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { Merge, X } from 'lucide-react'
import { api, subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { reviewChanged } from './contactReview'

const ReviewCount = createContext({ count: 0, dismissed: false, dismiss() {}, refresh() {} })
export const useReviewCount = () => useContext(ReviewCount)

export function ReviewCountProvider({ enabled, children }: { enabled: boolean; children: ReactNode }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const [snapshot, setSnapshot] = useState({ scope: '', count: 0 })
  const [hidden, setHidden] = useState<typeof snapshot>()
  const request = useRef<AbortController | null>(null)
  const count = enabled && snapshot.scope === scope ? snapshot.count : 0

  const refresh = useCallback(() => {
    if (!enabled || scope !== getAuthScope() || isAuthIdentityChanging(scope)) return
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    void api<{ count: number }>('/api/contacts/duplicates?count=1', {
      signal: controller.signal, cache: 'no-store', authMode: 'background',
    }).then(result => {
      if (controller.signal.aborted || scope !== getAuthScope()) return
      if (result.success && result.data && Number.isSafeInteger(result.data.count)) {
        setSnapshot({ scope, count: result.data.count })
      } else if (result.status === 403) setSnapshot({ scope, count: 0 })
    })
  }, [enabled, scope])

  useEffect(() => {
    if (!enabled || isAuthIdentityChanging(scope)) return
    refresh()
    const timer = setInterval(() => { if (!document.hidden) refresh() }, 90_000)
    const unsubscribe = subscribeWebSocket(message => { if (reviewChanged(message)) refresh() })
    return () => {
      clearInterval(timer)
      unsubscribe()
      request.current?.abort()
    }
  }, [enabled, scope, refresh])

  return <ReviewCount.Provider value={{ count, dismissed: hidden?.scope === scope && hidden.count === count, dismiss: () => setHidden(snapshot), refresh }}>
    {children}
  </ReviewCount.Provider>
}

export function ReviewBadge() {
  const { count } = useReviewCount()
  if (!count) return null
  const label = count === 1 ? '1 revisión de contactos pendiente' : count + ' revisiones de contactos pendientes'
  return <span title={label} aria-label={label} className="ml-auto rounded-full bg-slate-600/70 px-1.5 text-[11px] font-semibold leading-5 tabular-nums text-slate-100">{count > 99 ? '99+' : count}</span>
}

export function ReviewNotice({ onReview }: { onReview: () => void }) {
  const { count, dismissed, dismiss } = useReviewCount()
  if (!count || dismissed) return null
  return <div className="mb-2 flex shrink-0 items-center gap-2 rounded-xl border border-emerald-100 bg-emerald-50/60 pl-3 text-sm text-slate-700">
    <Merge aria-hidden className="hidden h-4 w-4 shrink-0 text-emerald-700 sm:block" />
    <p className="min-w-0 flex-1 py-1 text-xs sm:text-sm"><strong>Revisión de contactos</strong><span className="block sm:ml-2 sm:inline">{count} {count === 1 ? 'sugerencia pendiente' : 'sugerencias pendientes'}</span></p>
    <button type="button" onClick={onReview} className="min-h-11 shrink-0 rounded-lg px-1 text-xs font-semibold text-emerald-800 hover:underline sm:text-sm">Revisar ahora</button>
    <button type="button" onClick={dismiss} aria-label="Ocultar aviso de revisión" className="grid h-11 w-11 shrink-0 place-items-center rounded-xl text-slate-500 hover:bg-emerald-100"><X className="h-4 w-4" /></button>
  </div>
}
