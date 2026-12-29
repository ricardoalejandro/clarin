'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import {
  expired, incorporate, processing, safeOAuthUrl, scheduleDelay, type CatalogResult, type Connection, type Operation,
  type OpList, type Overview, type Owner, type Provider,
} from './model'

type Catalogs = Partial<Record<Provider, CatalogResult>>
export type Notice = { type: 'ok' | 'error'; text: string }
export const messageFor = (e: unknown) => e instanceof Error ? e.message : 'No se pudo completar la acción.'
export const studioHeaders = ({ account, user }: Owner) => ({ 'X-Requested-With': 'Clarin-Meta-' + account + '-' + user })
const receipt = /^[a-zA-Z0-9_-]{43}$/

export function lostAccess(status?: number, body?: unknown) {
  const code = (body as { code?: string } | null)?.code
  return status === 401 || (status === 403 && code !== 'meta_provider_denied' && code !== 'meta_publish_required')
}

export function useStudio({ account, user }: Owner) {
  const [overview, setOverview] = useState<Overview>()
  const [catalogs, setCatalogs] = useState<Catalogs>({})
  const [notice, setNotice] = useState<Notice>()
  const [busy, setBusy] = useState<Set<string>>(new Set())
  const [blocked, setBlocked] = useState(false)
  const [loadError, setLoadError] = useState('')
  const requests = useRef(new Map<string, AbortController>())
  const live = useRef(false)
  const sequence = useRef(0)
  const [more, setMore] = useState(false)

  const blockedRef = useRef(false)
  const checkAccess = useCallback((response: { status?: number; data?: unknown }) => {
    if (!live.current || blockedRef.current) return false
    if (!lostAccess(response.status, response.data)) {
      if ((response.data as {code?: string})?.code === 'meta_publish_required') {
        setOverview(previous => previous && { ...previous, can_publish: false })
      }
      return true
    }
    blockedRef.current = true
    sequence.current++
    requests.current.forEach(request => request.abort())
    requests.current.clear()
    setBusy(new Set())
    setBlocked(true)
    setOverview(undefined)
    setCatalogs({})
    return false
  }, [])

  const request = useCallback(async <T,>(key: string, path: string, body?: unknown, passive = false): Promise<T> => {
    if (blockedRef.current) throw new Error('Actualiza la página para continuar.')
    const pending = requests.current
    if (pending.has(key)) throw new Error('Hay una solicitud en curso.')
    const ctl = new AbortController()
    const timeout = window.setTimeout(() => ctl.abort(), key === 'upload' || key === 'authorization' ? 120000 : 60000)
    pending.set(key, ctl)
    if (!passive) setBusy(prev => new Set([...prev, key]))
    try {
      const result = await api<T>('/api/meta' + path, {
        headers: studioHeaders({ account, user }), signal: ctl.signal, cache: 'no-store',
        authMode: passive ? 'passive' : 'active', method: body === undefined ? 'GET' : 'POST',
        body: body instanceof FormData ? body : JSON.stringify(body),
      })
      if (!live.current || pending.get(key) !== ctl) throw new Error('La vista cambió.')
      if (!checkAccess(result)) throw new Error('Tu acceso al estudio ha cambiado.')
      if (!result.success || !result.data || ctl.signal.aborted) {
        throw new Error(!result.status || ctl.signal.aborted ?
          body === undefined ? 'No recibimos una respuesta. Comprueba tu conexión.' : 'No se confirmó la solicitud. Revisa el estado antes de repetirla.' :
          result.error || 'No se pudo realizar la solicitud.')
      }
      return result.data
    } finally {
      window.clearTimeout(timeout)
      if (pending.get(key) === ctl) {
        pending.delete(key)
        if (live.current && !passive) setBusy(prev => { const next = new Set(prev); next.delete(key); return next })
      }
    }
  }, [account, user, checkAccess])

  const apply = useCallback((data: Overview) => {
    if (blockedRef.current || data?.account_id !== account || data.user_id !== user || !Array.isArray(data.connections) || !Array.isArray(data.operations) || !data.oauth) {
      throw new Error('La cuenta ha cambiado. Actualiza la página.')
    }
    sequence.current++
    setBlocked(false)
    setLoadError('')
    setOverview(data)
    setMore(data.has_more)
    setCatalogs(prev => {
      const next: Catalogs = {}
      for (const conn of data.connections) {
        const existing = prev[conn.provider]
        if (existing && existing.connection.generation === conn.generation && existing.connection.updated_at === conn.updated_at && !expired(conn)) {
          next[conn.provider] = existing
        }
      }
      return next
    })
  }, [account, user])

  const load = useCallback(async () => {
    const n = ++sequence.current
    setLoadError('')
    try {
      const data = await request<Overview>('overview', '')
      if (n === sequence.current) apply(data)
    } catch (e) {
      if (n === sequence.current) setLoadError(messageFor(e))
    }
  }, [apply, request])

  useEffect(() => {
    live.current = true
    // Deferring to a microtask prevents React's development setup/cleanup
    // cycle from consuming the same single-use receipt twice.
    let run = true
    void Promise.resolve().then(async () => {
      if (!run) return
      const params = new URLSearchParams(window.location.hash.slice(1))
      const code = params.get('autorizacion')
      if (code !== null) {
        window.history.replaceState(window.history.state, '', window.location.pathname)
        if (receipt.test(code)) {
          try {
            apply(await request<Overview>('authorization', '/oauth/finish', { receipt: code }))
            setNotice({ type: 'ok', text: 'Se verificó la conexión con Meta.' })
            return
          } catch (e) {
            if (run) setNotice({ type: 'error', text: messageFor(e) })
          }
        } else setNotice({ type: 'error', text: 'La autorización se canceló o venció. Vuelve a conectar la cuenta.' })
      }
      if (run) await load()
    })
    const pending = requests.current
    return () => {
      run = false
      live.current = false
      sequence.current++
      pending.forEach(r => r.abort())
      pending.clear()
    }
  }, [apply, load, request])

  const catalog = useCallback(async (conn: Connection, refresh = false) => {
    const { provider, generation } = conn
    const n = sequence.current
    const data = await request<CatalogResult>('catalog:' + provider, refresh ? '/refresh' :
      '/catalog?' + new URLSearchParams({ provider, generation }), refresh ? { provider, generation } : undefined)
    if (n !== sequence.current || data.connection?.generation !== generation || data.connection.provider !== provider || !data.catalog) return
    setCatalogs(prev => ({ ...prev, [provider]: data }))
    setOverview(prev => !prev ? prev : ({ ...prev, connections: prev.connections.map(row => row.provider === provider ? data.connection : row) }))
  }, [request])

  const ensureCatalog = useCallback((conn: Connection | undefined) => {
    if (!conn || expired(conn) || catalogs[conn.provider] || requests.current.has('catalog:' + conn.provider)) return
    void catalog(conn).catch(e => { if (live.current) setNotice({ type: 'error', text: messageFor(e) }) })
  }, [catalogs, catalog])

  const update = useCallback((row: Operation) => {
    setOverview(prev => !prev ? prev : ({ ...prev, operations: incorporate(prev.operations, [row], prev.operations.length + 1) }))
  }, [])
  const activity = useCallback(async (older?: Operation, passive = false) => {
    const n = sequence.current
    const path = older ? '/operations?' + new URLSearchParams({ before: older.updated_at, id: older.id }) : '/operations'
    const key = older ? 'older' : 'activity'
    if (requests.current.has(key)) return
    const data = await request<OpList>(key, path, undefined, passive)
    if (n !== sequence.current || !Array.isArray(data.operations)) return
    setOverview(prev => !prev ? prev : ({ ...prev, operations: incorporate(prev.operations, data.operations, prev.operations.length + data.operations.length) }))
    if (older) setMore(data.has_more)
    else if (data.has_more) setMore(true)
  }, [request])

  const busyOperations = !!overview?.operations.some(processing)
  const nearest = overview?.operations.reduce((min, op) => op.state === 'scheduled' && op.scheduled_at ? Math.min(min, Date.parse(op.scheduled_at)) : min, Infinity)
  useEffect(() => {
    if (!busyOperations && !Number.isFinite(nearest)) return
    let id: number
    let alive = true
    const refresh = async () => {
      if (document.visibilityState === 'visible') {
        try { await activity(undefined, true) } catch { /* keep the last confirmed state */ }
      }
      if (alive) id = window.setTimeout(refresh, busyOperations ? 4000 : scheduleDelay(nearest || 0, 6000))
    }
    id = window.setTimeout(refresh, busyOperations ? 1600 : scheduleDelay(nearest || 0, 1200))
    return () => { alive = false; window.clearTimeout(id) }
  }, [busyOperations, nearest, activity])

  useEffect(() => {
    if (notice?.type !== 'ok') return
    const id = window.setTimeout(() => setNotice(undefined), 4600)
    return () => window.clearTimeout(id)
  }, [notice])

  const authorize = useCallback(async (path: '/oauth' | '/connect' | '/disconnect', data: object) => {
    if (path === '/oauth') {
      const result = await request<{url: string}>('authorization', path, data)
      if (!safeOAuthUrl(result.url)) throw new Error('No se pudo verificar la dirección de Meta.')
      window.location.assign(result.url)
      return
    }
    apply(await request<Overview>('authorization', path, data))
    setNotice({ type: 'ok', text: path === '/connect' ? 'Conexión verificada.' : 'Se desconectó tu autorización de Clarín.' })
  }, [apply, request])

  return { overview, apply, blocked, checkAccess, notice, setNotice, loadError, load, busy, request, ensureCatalog, catalog, catalogs, authorize, activity, more, update }
}

export type Studio = ReturnType<typeof useStudio>
