import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { botOptions, type AccessInterruption } from './useBotWorkspace'
import type { TransferResult } from './agentTransfer'

export type TransferAccess = (response: { status?: number; accessInterrupted?: boolean; error?: string }, attempt: AccessInterruption) => boolean

// File and token data stay in this mounted account's dialog. Reject late
// responses and double clicks before React's disabled state has painted.
export function useAgentTransfer(account: string, user: string, onAccessFailure: TransferAccess) {
  const active = useRef<AbortController | null>(null)
  const mounted = useRef(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      active.current?.abort()
      active.current = null
    }
  }, [account, user])

  const send = useCallback(async (path: string, payload?: unknown, write = false) => {
    if (active.current || !mounted.current) return
    const task = new AbortController()
    active.current = task
    setBusy(true)
    setError('')
    const timeout = window.setTimeout(() => task.abort(), path === '/templates' ? 12000 : 75000)
    try {
      const result = await api<TransferResult>('/api/ai-bots' + path, {
        ...botOptions(account, user), signal: task.signal,
        ...(payload ? { method: 'POST', body: JSON.stringify(payload) } : {}),
      })
      if (active.current !== task || !mounted.current) return
      if (onAccessFailure(result, { action: write ? 'save' : 'load' })) return
      // A rejected signature is never a successful inspection. Keep only the
      // invitation to start a separate, explicitly reviewed new draft.
      if (!task.signal.aborted && !write && path === '/transfer/preview' && result.status === 422 &&
          result.data?.account_id === account && result.data.external_available === true) {
        return { external_available: true } as TransferResult
      }
      if (task.signal.aborted || !result.success || result.data?.success !== true || result.data.account_id !== account) {
        const uncertain = write && (task.signal.aborted || !result.status || result.status >= 500 && result.status !== 507)
        setError(uncertain ? 'No se pudo confirmar el guardado. Vuelve a intentar sin cambiar la selección o actualiza la lista de agentes.'
          : result.error || 'No se pudo completar la operación. Revisa el archivo y vuelve a intentarlo.')
        return
      }
      return result.data
    } catch {
      if (active.current === task && mounted.current) setError('No se pudo completar la operación. Inténtalo de nuevo.')
    } finally {
      window.clearTimeout(timeout)
      if (active.current === task && mounted.current) {
        active.current = null
        setBusy(false)
      }
    }
  }, [account, user, onAccessFailure])
  return { send, busy, error, setError, mounted }
}
