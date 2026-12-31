'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { runDesign, type DesignAttempt, type DesignResponse } from './designRun'
import type { Outcome } from './trialQuality'
import { trialFailure, validSnapshot, type Snapshot, type Profile } from './botStudio'

export type BotRequest = 'save' | 'key' | 'activate' | 'pause' | 'delete' | 'test' | 'design' | 'limits'
export type AccessInterruption = { action: BotRequest | 'load' | 'conversations' | 'cases'; savedId?: string }
type Mutation = {
  action: BotRequest
  path: string
  method: 'POST' | 'PUT' | 'DELETE'
  data: unknown
  design?: DesignAttempt
}
export type Proposal = { message: string; profile: Profile; clarification_scope?: string; resolved_scope?: string }
export type BotResult = DesignResponse & { exclude_from_history?: boolean; conversation_token?: string; simulated_requests?: import('./TrialParticipants').TrialParticipant[]; success?: boolean; account_id?: string; outcome?: Outcome; bot_id?: string; knowledge_version?: string; confirmation_token?: string; reply?: { image_id?: string; text: string; handoff: boolean; awaiting_confirmation?: boolean; handoff_reason?: string }; local?: boolean; proposal?: Proposal }
export type Result = { snapshot?: Snapshot; result: BotResult; trialError?: string }

// No profile, conversation or key is persisted in browser storage. A mounted
// workspace belongs to one account/user and owns its requests and timers.
export function botOptions(account: string, user: string) {
  return {
    cache: 'no-store', verifyAccess: true, redirect: 'manual',
    headers: { 'X-Requested-With': 'Clarin-Bots-' + account + '-' + user },
  } as const
}

export function useBotWorkspace(account: string, user: string) {
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const [busy, setBusy] = useState<BotRequest | 'load' | null>('load')
  const [error, setError] = useState('')
  const [denied, setDenied] = useState(false)
  const [interrupted, setInterrupted] = useState<AccessInterruption>()
  const [stale, setStale] = useState(false)
  const current = useRef<AbortController | null>(null)
  const mounted = useRef(false)
  const begin = useCallback((action: BotRequest | 'load') => {
    if (current.current) return
    const task = new AbortController()
    current.current = task
    setError('')
    setBusy(action)
    // Deep review runs two checks together, followed by the synthesis. The
    // editor can still cancel immediately while we poll the existing job.
    const timeout = window.setTimeout(() => task.abort(), action === 'design' ? 660000 : action === 'test' ? 28000 : 16000)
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
  const accessFailure = useCallback((response: { status?: number; accessInterrupted?: boolean; error?: string }, attempt: AccessInterruption) => {
    if (response.accessInterrupted) {
      // Keep only the action, never the mutation payload, key or recipients.
      // A failed GET during recovery must not replace an uncertain activation.
      setInterrupted(previous => previous ?? attempt)
      setStale(true)
      return true
    }
    if (response.status !== 403 && response.status !== 401) return false
    setInterrupted(undefined)
    setDenied(true)
    setSnapshot(undefined)
    setStale(true)
    setError(response.error || 'Actualiza la sesión para comprobar el acceso a Bots.')
    return true
  }, [])
  const read = useCallback(async (signal: AbortSignal, afterWrite?: AccessInterruption) => {
    const response = await api<Snapshot>('/api/ai-bots', { signal, ...botOptions(account, user) })
    if (signal.aborted || !mounted.current) return
    if (accessFailure(response, afterWrite ?? { action: 'load' })) return
    if (!response.success || !validSnapshot(response.data, account)) {
      setStale(true)
      setError(afterWrite ? 'La operación terminó, pero no se pudo actualizar la vista. Vuelve a cargar los datos.' :
        response.error || 'No se recibieron los datos de esta cuenta. Vuelve a intentarlo.')
      return
    }
    setInterrupted(undefined)
    setDenied(false)
    setStale(false)
    setSnapshot(response.data)
    return response.data
  }, [account, user, accessFailure])
  const load = useCallback(async () => {
    const task = begin('load')
    if (!task) return
    try { return await read(task.signal) }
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

  const mutate = useCallback(async ({ action, path, method, data, design }: Mutation): Promise<Result | undefined> => {
    if (denied || interrupted || stale) return
    const task = begin(action)
    if (!task) return
    try {
      const response = action === 'design' && design ? await runDesign(account, botOptions(account, user), data, design, task.signal) : await api<BotResult>('/api/ai-bots' + path, {
        method, signal: task.signal, body: JSON.stringify(data), ...botOptions(account, user),
      })
      if (!task.live()) return
      if (accessFailure(response, { action })) return
      if (action === 'limits' && (response.success
        ? response.data?.account_id !== account || response.data?.success !== true
        : !response.status || response.status >= 500)) {
        setStale(true)
        setError('No se pudo confirmar el cambio. Actualiza los límites antes de volver a intentarlo.')
        return
      }
      if (!response.success || !response.data) {
        if (response.status === 409 || !response.status) setStale(true)
        if ((action === 'test' || action === 'design') && response.status && ![401, 403, 409].includes(response.status)) {
          // The attempt may count against today's budget. Refresh counters
          // without resending the question or hiding a session/refresh error.
          if (response.status >= 500 || response.status === 424 || response.status === 429 || response.success) {
            const next = await read(task.signal, { action })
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
      const next = await read(task.signal, { action, savedId: action === 'save' ? response.data.bot_id : undefined })
      if (action === 'design' && (!next || response.data.status === 'stale')) {
        if (response.data.status === 'stale') {
          setStale(true)
          setError('Cambió el borrador o la clave de OpenAI. Actualiza los datos para continuar.')
        }
        return
      }
      if (task.live()) return { result: response.data, snapshot: next }
    } finally { task.end() }
  }, [account, user, begin, read, accessFailure, denied, interrupted, stale])
  return { snapshot, load, mutate, busy, error, setError, denied, stale, interrupted, accessFailure }
}
