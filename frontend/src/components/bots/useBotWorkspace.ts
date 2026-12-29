'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { trialFailure, validSnapshot, type Snapshot, type Profile } from './botStudio'

export type BotRequest = 'save' | 'key' | 'activate' | 'pause' | 'delete' | 'test' | 'design'
type Mutation = {
  action: BotRequest
  path: string
  method: 'POST' | 'PUT' | 'DELETE'
  data: unknown
}
export type Proposal = { message: string; profile: Profile }
export type BotResult = { bot_id?: string; reply?: { text: string; handoff: boolean }; local?: boolean; proposal?: Proposal }
export type Result = { snapshot?: Snapshot; result: BotResult; trialError?: string }

// No profile, conversation or key is persisted in browser storage. A mounted
// workspace belongs to one account/user and owns its requests and timers.
export function botHeaders(account: string, user: string) {
  return { 'X-Requested-With': 'Clarin-Bots-' + account + '-' + user }
}

export function useBotWorkspace(account: string, user: string) {
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const [busy, setBusy] = useState<BotRequest | 'load' | null>('load')
  const [error, setError] = useState('')
  const [denied, setDenied] = useState(false)
  const [stale, setStale] = useState(false)
  const current = useRef<AbortController | null>(null)
  const mounted = useRef(false)
  const begin = useCallback((action: BotRequest | 'load') => {
    if (current.current) return
    const task = new AbortController()
    current.current = task
    setError('')
    setBusy(action)
    const timeout = window.setTimeout(() => task.abort(), action === 'design' ? 39000 : action === 'test' ? 28000 : 16000)
    return {
      signal: task.signal, live: () => mounted.current && current.current === task && !task.signal.aborted,
      end() {
        window.clearTimeout(timeout)
        if (!mounted.current || current.current !== task) return
        if (task.signal.aborted) {
          setError('Se agotó el tiempo de espera. Actualiza los datos antes de volver a intentarlo.')
          setStale(true)
        }
        current.current = null
        setBusy(null)
      },
    }
  }, [])
  const read = useCallback(async (signal: AbortSignal, afterWrite: boolean) => {
    const response = await api<Snapshot>('/api/ai-bots', { signal, cache: 'no-store', headers: botHeaders(account, user) })
    if (signal.aborted || !mounted.current) return
    if (!response.success || !validSnapshot(response.data, account)) {
      if (response.status === 403 || response.status === 401) {
        setDenied(true)
        setSnapshot(undefined)
      }
      setStale(true)
      setError(afterWrite ? 'La operación terminó, pero no se pudo actualizar la vista. Vuelve a cargar los datos.' :
        response.error || 'No se recibieron los datos de esta cuenta. Vuelve a intentarlo.')
      return
    }
    setDenied(false)
    setStale(false)
    setSnapshot(response.data)
    return response.data
  }, [account, user])
  const load = useCallback(async () => {
    const task = begin('load')
    if (!task) return
    try { return await read(task.signal, false) }
    finally { task.end() }
  }, [begin, read])
  useEffect(() => {
    mounted.current = true
    void load()
    return () => {
      mounted.current = false
      current.current?.abort()
      current.current = null
    }
  }, [load])

  const mutate = useCallback(async ({ action, path, method, data }: Mutation): Promise<Result | undefined> => {
    const task = begin(action)
    if (!task) return
    try {
      const response = await api<BotResult>('/api/ai-bots' + path, {
        method, cache: 'no-store', signal: task.signal, body: JSON.stringify(data),
        headers: botHeaders(account, user),
      })
      if (!task.live()) return
      if (!response.success || !response.data) {
        if (response.status === 403 || response.status === 401) {
          setDenied(true)
          setSnapshot(undefined)
        }
        if (response.status === 409 || !response.status) setStale(true)
        if ((action === 'test' || action === 'design') && response.status && ![401, 403, 409].includes(response.status)) {
          // The attempt may count against today's budget. Refresh counters
          // without resending the question or hiding a session/refresh error.
          if (response.status >= 500 || response.status === 424 || response.status === 429 || response.success) {
            const next = await read(task.signal, false)
            if (!task.live()) return
            if (!next) {
              setError('No se pudo comprobar el resultado de la prueba. Actualiza los datos antes de volver a intentarlo.')
              return
            }
          }
          return { result: {}, trialError: trialFailure(response.data, response.status) }
        }
        setError(response.error || 'No se pudo confirmar la operación. Actualiza los datos.')
        return
      }
      const next = await read(task.signal, true)
      if (task.live()) return { result: response.data, snapshot: next }
    } finally { task.end() }
  }, [account, user, begin, read])

  const deny = useCallback(() => {
    setDenied(true)
    setSnapshot(undefined)
    setStale(true)
    setError('Actualiza la sesión para comprobar el acceso a Bots.')
  }, [])
  return { snapshot, load, mutate, busy, error, setError, denied, stale, deny }
}
