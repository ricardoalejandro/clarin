import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'

/** One operation per mounted panel. A stale result may never change the next account or bot. */
export function useBotPanelRequest(scope: string) {
  const active = useRef<AbortController | null>(null)
  const [busy, setBusy] = useState('')
  useEffect(() => () => {
    active.current?.abort()
    active.current = null
  }, [])

  const request = useCallback(async <T,>(action: string, url: string, options: {
    method?: 'GET' | 'PUT' | 'POST' | 'DELETE'
    body?: unknown
    background?: boolean
  } = {}): Promise<Awaited<ReturnType<typeof api<T>>> | null> => {
    if (active.current || scope !== getAuthScope() || isAuthIdentityChanging(scope)) return null

    const controller = new AbortController()
    active.current = controller
    setBusy(action)
    const timer = window.setTimeout(() => controller.abort(), 30_000)
    try {
      const response = await api<T>(url, {
        method: options.method ?? 'GET',
        authMode: options.background ? 'background' : 'active',
        cache: 'no-store',
        signal: controller.signal,
        body: options.body === undefined ? undefined : JSON.stringify(options.body),
      })
      if (controller !== active.current || scope !== getAuthScope()) return null
      if (!controller.signal.aborted) return response
      return { success: false, status: 408, error: 'La respuesta tardó demasiado. Vuelve a intentarlo.' }
    } catch {
      if (controller !== active.current || scope !== getAuthScope()) return null
      return { success: false, status: 0, error: 'No se pudo conectar con Clarín. Revisa tu conexión.' }
    } finally {
      window.clearTimeout(timer)
      if (controller === active.current) {
        active.current = null
        setBusy('')
      }
    }
  }, [scope])

  return { busy, request }
}
