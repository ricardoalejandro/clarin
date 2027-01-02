'use client'

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api, subscribeWebSocket } from '@/lib/api'
import { matchesInboxEvent } from './chatInboxSession'
import { sendActorIsCurrent, type ChatSendActor } from './useChatSendActor'

export type RequestProvider = 'whatsapp_web' | 'whatsapp_cloud_api'
export type ChatRequest = {
  id: string
  chat_id: string
  chat_name: string
  device_id: string
  device_name: string
  provider: RequestProvider
  bot_id: string
  agent_name: string
  group_id: string
  activity_name: string
  session_label: string
  participation_dates?: string[]
  channel_consent?: boolean
  reserved?: boolean
  manual_reminder?: boolean
  role: 'primary' | 'companion'
  fields: Partial<Record<'full_name' | 'email' | 'participation_date' | 'age' | 'mobile' | 'city' | 'service' | 'quantity', string>>
  state: 'draft' | 'pending' | 'reviewed'
  kind: 'registration' | 'change' | 'cancellation'
  revision: number
  updated_at: string
  reviewed_at?: string
  reviewer?: string
  notice: 'none' | 'sending' | 'sent' | 'delivered' | 'read' | 'failed' | 'uncertain'
}
export type RequestChoice = { kind: 'activity' | 'device' | 'agent'; value: string; label: string }
type RequestPage = {
  rows: ChatRequest[]
  total: number
  chats: number
  pending: number
  next?: string
}
type RequestMarkers = { counts: Record<string, number>; chats: number; people: number }
type Review = { row: ChatRequest; pending: number; replayed: boolean }
type Envelope<T> = { account_id: string; user_id: string; success: boolean; data: T }
type RequestTarget = 'inbox' | { id: string; name: string }
export type RequestWorkspace = ReturnType<typeof useChatRequests>
type RequestResponse<T> = { data: T; error?: never; status?: never } | { data?: never; error: string; status?: number }

async function request<T>(actor: ChatSendActor, path: string, signal: AbortSignal, change?: object): Promise<RequestResponse<T>> {
  const denied = { error: 'Cambió la sesión. Actualiza la bandeja.', status: 403 }
  if (!actor.sessionScope || !sendActorIsCurrent(actor)) return denied
  const response = await api<Envelope<T>>('/api/chats/' + path, {
    signal, cache: 'no-store', redirect: 'manual', verifyAccess: true,
    authMode: change ? 'active' : 'background',
    method: change ? 'POST' : 'GET',
    body: change ? JSON.stringify(change) : undefined,
    headers: { 'X-Chat-Account-ID': actor.accountId, 'X-Chat-User-ID': actor.userId, 'X-Chat-Session-Scope': actor.sessionScope },
  })
  if (signal.aborted || !sendActorIsCurrent(actor)) return denied
  if (!response.success || !response.data?.success) {
    if (response.accessInterrupted || response.status === 401 || response.status === 403) return denied
    if (response.status === 409 || response.status === 404) {
      return { error: 'La solicitud cambió. Revisa los datos actualizados.', status: response.status }
    }
    return { error: 'No pudimos actualizar las solicitudes. Vuelve a intentarlo.', status: response.status }
  }
  if (response.data.account_id !== actor.accountId || response.data.user_id !== actor.userId) return denied
  return { data: response.data.data }
}

const empty: RequestMarkers = { counts: {}, chats: 0, people: 0 }

// Markers are a separate, memory-only projection. Typing or scrolling in a
// normal inbox does not fetch any participant fields or delay the chat list.
export function useChatRequests(
  identity: ChatSendActor | null,
  provider: RequestProvider,
  devices: string[],
  visible: string[],
  reconcileFilteredList: () => void,
  markerEnabled = true,
) {
  const actor = useMemo(() => identity?.sessionScope ? identity : null,
    [identity?.scope, identity?.accountId, identity?.userId, identity?.sessionScope])
  const [opened, setOpened] = useState<{ actor: ChatSendActor | null; target: RequestTarget } | null>(null)
  const target = opened?.actor === actor ? opened.target : null
  const [version, setVersion] = useState(0)
  const [snapshot, setSnapshot] = useState<{ key: string; markers: RequestMarkers }>()
  const [summaryFailed, setSummaryFailed] = useState(false)
  const onInvalidate = useRef(reconcileFilteredList)
  onInvalidate.current = reconcileFilteredList
  const timer = useRef<number | undefined>(undefined)
  const invalidate = useCallback((delay: number) => {
    if (!actor || !sendActorIsCurrent(actor)) return
    // Coalesce bursts of socket notifications. A committed review or an
    // explicit refresh takes priority over a pending background update.
    if (timer.current !== undefined) {
      if (delay) return
      window.clearTimeout(timer.current)
    }
    timer.current = window.setTimeout(() => {
      timer.current = undefined
      if (!sendActorIsCurrent(actor)) return
      setVersion(value => value + 1)
      onInvalidate.current()
    }, delay)
  }, [actor])
  const refresh = useCallback(() => invalidate(100), [invalidate])
  const refreshNow = useCallback(() => invalidate(0), [invalidate])

  useEffect(() => {
    if (!actor) return
    let disconnected = false
    const unsubscribe = subscribeWebSocket(event => {
      if (!matchesInboxEvent(actor.accountId, event)) return
      const data = event as { event?: string; type?: string; data?: { action?: string; cloud_address_retired?: boolean } }
      const name = data?.event || data?.type
      if (name === 'chat_requests_changed' || name === 'device_deletion' || name === 'chat_deleted' ||
        name === 'chat_identity_reconciled' || name === 'chat_continuity_reconciled' || name === 'device_status' ||
        (name === 'chat_update' && data.data?.cloud_address_retired) || (name === 'contact_update' && data.data?.action === 'merged')) refresh()
    }, () => {
      if (!disconnected) return
      disconnected = false
      refresh()
    }, () => { disconnected = true; refresh() })
    const resume = () => { if (document.visibilityState === 'visible') refresh() }
    window.addEventListener('online', refresh)
    document.addEventListener('visibilitychange', resume)
    return () => {
      unsubscribe()
      window.removeEventListener('online', refresh)
      document.removeEventListener('visibilitychange', resume)
      window.clearTimeout(timer.current)
      timer.current = undefined
    }
  }, [actor, refresh])

  const lines = [...devices].sort().join(',')
  const key = JSON.stringify([actor, provider, lines, markerEnabled])
  const markers = snapshot?.key === key ? snapshot.markers : empty
  const overflow = markers.chats > 200
  const range = overflow ? visible.join(',') : ''
  useEffect(() => {
    if (!actor || !markerEnabled) return
    const controller = new AbortController()
    const params = new URLSearchParams({ provider })
    if (lines) params.set('device_ids', lines)
    const load = async () => {
      const ids = range ? range.split(',') : []
      const collected: Record<string, number> = {}
      // QR lists pass the virtual viewport. Cloud lists can contain multiple
      // pages. Keep each request within header limits and cancel on navigation.
      do {
        if (ids.length) params.set('chat_ids', ids.splice(0, 64).join(','))
        const result = await request<RequestMarkers>(actor, 'requests/summary?' + params, controller.signal)
        if (controller.signal.aborted) return
        if (!result.data) {
          setSnapshot(undefined)
          setSummaryFailed(true)
          return
        }
        setSummaryFailed(false)
        Object.assign(collected, result.data.counts)
        setSnapshot({ key, markers: { ...result.data, counts: { ...collected } } })
      } while (ids.length && !controller.signal.aborted)
    }
    const delay = window.setTimeout(() => void load(), range ? 100 : 0)
    return () => { window.clearTimeout(delay); controller.abort() }
  }, [actor, markerEnabled, provider, lines, key, version, range])

  return {
    actor, provider, markers, version, refresh: refreshNow, target, summaryFailed: markerEnabled && summaryFailed,
    open: () => setOpened({ actor, target: 'inbox' }),
    openChat: (id: string, name: string) => setOpened({ actor, target: { id, name } }),
    close: () => setOpened(null),
  }
}

// The activity catalog is independent of paging. It is never needed to
// display an inbox or review a row, so only fetch it while filters are open.
export function useChatRequestChoices({ actor, version }: RequestWorkspace) {
  const [result, setResult] = useState<{ actor: ChatSendActor; choices: RequestChoice[]; error?: string }>()
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    if (!actor) return
    const controller = new AbortController()
    void request<RequestChoice[]>(actor, 'requests/filters', controller.signal).then(response => {
      if (!controller.signal.aborted) setResult({ actor, choices: response.data || [], error: response.error })
    })
    return () => controller.abort()
  }, [actor, version, retry])
  const active = result?.actor === actor ? result : undefined
  return {
    choices: active?.choices || [], error: active?.error, loading: !active,
    retry: () => { setResult(undefined); setRetry(value => value + 1) },
  }
}

export function useChatRequestPage(workspace: RequestWorkspace, path: string) {
  const { actor, version, refresh } = workspace
  const source = JSON.stringify([actor, path])
  const [record, setRecord] = useState<{ source: string; page: RequestPage }>()
  const loaded = useRef({ source, count: 0 })
  const [loading, setLoading] = useState(true)
  const [loadingMore, setLoadingMore] = useState(false)
  const [error, setError] = useState('')
  const [failedReview, setFailedReview] = useState('')
  const [feedback, setFeedback] = useState('')
  const [busy, setBusy] = useState<Set<string>>(new Set())
  const pending = useRef(new Map<string, AbortController>())
  const operations = useRef(new Map<string, string>())
  const fetchRef = useRef<AbortController | null>(null)
  const page = record?.source === source ? record.page : undefined
  const read = useCallback(async (cursor?: string) => {
    if (!actor) return
    fetchRef.current?.abort()
    const controller = new AbortController()
    fetchRef.current = controller
    setLoading(!cursor)
    setLoadingMore(!!cursor)
    setError('')
    // Preserve the operator’s position after a socket refresh or review.
    // Fetch only the range already opened, in bounded cursor pages. Rebuild
    // from current data rather than retaining older, potentially revoked rows.
    const retained = loaded.current.source === source ? loaded.current.count : 0
    const size = cursor ? 0 : Math.min(80, retained)
    const base = size ? path.replace(/limit=(\d+)/, (_, limit) => 'limit=' + Math.max(Number(limit), size)) : path
    const records = new Map<string, ChatRequest>()
    let nextCursor = cursor
    let latest: RequestPage
    do {
      const response = await request<RequestPage>(actor, base + (nextCursor ? '&cursor=' + encodeURIComponent(nextCursor) : ''), controller.signal)
      if (controller.signal.aborted) return
      if (!response.data) {
        setError(response.error)
        setLoading(false)
        setLoadingMore(false)
        // Never leave a previous account or revoked row visible after denial.
        if (!cursor || response.status === 403) setRecord(undefined)
        return
      }
      latest = response.data
      const before = records.size
      for (const item of latest.rows) records.set(item.id, item)
      if (records.size === before || nextCursor === latest.next) break
      nextCursor = latest.next
    } while (!cursor && nextCursor && records.size < retained)
    setLoading(false)
    setLoadingMore(false)
    setBusy(current => current.size ? new Set([...current].filter(id => pending.current.has(id))) : current)
    setRecord(previous => {
      if (!cursor || previous?.source !== source) return { source, page: { ...latest, rows: [...records.values()] } }
      const merged = new Map(previous.page.rows.map(item => [item.id, item]))
      for (const [id, item] of records) merged.set(id, item)
      return { source, page: { ...latest, rows: [...merged.values()] } }
    })
  }, [actor, path, source])

  useEffect(() => { loaded.current = { source, count: page?.rows.length || 0 } }, [source, page])

  useEffect(() => {
    void read()
    return () => fetchRef.current?.abort()
  }, [read, version])
  useEffect(() => {
    setFeedback('')
    setFailedReview('')
    setBusy(new Set())
    const requests = pending.current
    return () => {
      for (const controller of requests.values()) controller.abort()
      requests.clear()
    }
  }, [actor, path])

  const review = async (row: ChatRequest) => {
    if (!actor || pending.current.has(row.id) || busy.has(row.id) || row.state !== 'pending') return
    const key = actor.sessionScope + ':' + row.id + ':' + row.revision
    const operation = operations.current.get(key) || crypto.randomUUID()
    operations.current.set(key, operation)
    const controller = new AbortController()
    pending.current.set(row.id, controller)
    setBusy(current => new Set(current).add(row.id))
    setFeedback('')
    setFailedReview('')
    const result = await request<Review>(actor, row.chat_id + '/requests/' + row.id + '/review', controller.signal, {
      expected_revision: row.revision, operation_id: operation,
    })
    if (controller.signal.aborted) return
    pending.current.delete(row.id)
    if (!result.data) {
      setBusy(current => { const next = new Set(current); next.delete(row.id); return next })
      if (result.status === 403) setRecord(undefined)
      if (result.status === 409 || result.status === 404 || result.status === 403) {
        operations.current.delete(key)
        refresh()
      }
      setFailedReview(result.error)
      return
    }
    // Keep the row disabled until the post-commit snapshot arrives. A
    // pre-commit read must not re-enable an already accepted operation.
    fetchRef.current?.abort()
    operations.current.delete(key)
    const updated = result.data.row
    if (updated.id !== row.id || updated.chat_id !== row.chat_id || updated.state !== 'reviewed') {
      setFailedReview('La solicitud cambió. Revisa los datos actualizados.')
    } else {
      setFeedback('Solicitud revisada.')
    }
    refresh()
  }

  return { page, loading, loadingMore, busy, review, error, feedback, failedReview,
    more: () => { if (!loadingMore && page?.next) void read(page.next) },
    retry: () => void read(page?.next) }
}
