'use client'

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api, subscribeWebSocket } from '@/lib/api'
import { eventBotStates, type EventBotInterest, type EventBotState } from './eventBotProfile'

export const laneColors = {
  interested: '#0369A1', evaluating: '#B45309', registering: '#6D28D9',
  declined: '#64748B', review: '#BE123C',
}
export type InterestLane = keyof typeof laneColors
export const interestLanes = Object.keys(laneColors) as InterestLane[]
export const laneName = (lane: InterestLane) => lane === 'review' ? 'Revisión' : eventBotStates[lane]
export const virtualLaneId = (lane: InterestLane) => 'interest:' + lane
export const interestCardId = (row: EventBotInterest) => 'contact:' + row.contact_id
export const interestLaneId = (row: EventBotInterest) =>
  row.stage_id || virtualLaneId(row.needs_review ? 'review' : row.status === 'confirmed' ? 'review' : row.status)

export type InterestMutation =
  | { action: 'status'; status: Exclude<EventBotState, 'confirmed'> }
  | { action: 'stage'; stage_id: string | null }
  | { action: 'takeover' | 'review' | 'resume' }
  | { action: 'confirm'; expected_revision: number; explicit_confirmation: true; session_id?: string }

type BoardPage = {
  success: boolean
  interests: EventBotInterest[]
  counts: Partial<Record<InterestLane, number>>
  stage_counts: Record<string, number>
  total: number
}
type BoardSnapshot = {
  key: string
  totals: Record<string, number>
  rows: EventBotInterest[]
}
type Participant = { id: string; contact_id?: string }
type BoardProps = {
  eventId: string
  enabled: boolean
  search: string
  participants: Participant[]
  stageFilter?: Set<string>
  detailContact?: string
  onParticipationChange: () => void
}
const pageSize = 100
const loadError = 'No se pudieron actualizar las consultas de este evento.'

async function getPage(path: string, query: URLSearchParams, signal: AbortSignal) {
  const result = await api<BoardPage>(path + '?' + query, { signal })
  if (!result.success || !result.data?.success || !Array.isArray(result.data.interests)) {
    throw new Error(result.error || loadError)
  }
  return result.data
}

export function buildColumns(snapshot: BoardSnapshot, participants: Participant[]) {
  const enrolled = new Set(participants.map(p => p.contact_id))
  const columns = new Map<string, { total: number; rows: EventBotInterest[] }>()
  for (const [id, total] of Object.entries(snapshot.totals)) {
    if (total > 0) columns.set(id, { total, rows: [] })
  }
  const seen = new Set<string>()
  for (const row of snapshot.rows) {
    if (seen.has(row.contact_id)) continue
    seen.add(row.contact_id)
    const id = interestLaneId(row)
    const lane = columns.get(id)
    if (!lane) continue
    if (enrolled.has(row.contact_id) || row.participant_id) {
      lane.total = Math.max(0, lane.total - 1)
      continue
    }
    lane.rows.push(row)
  }
  return columns
}

// Prospects share the board, never the registration, campaign or attendance collections.
export function useEventInterestBoard({ eventId, enabled, search, participants, stageFilter, detailContact, onParticipationChange }: BoardProps) {
  const path = '/api/events/' + encodeURIComponent(eventId) + '/bot-interests'
  const key = JSON.stringify([path, search])
  const [snapshot, setSnapshot] = useState<BoardSnapshot>()
  const [revision, setRevision] = useState(0)
  const reload = useCallback(() => setRevision(value => value + 1), [])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [more, setMore] = useState('')
  const [changing, setChanging] = useState('')
  const [actionError, setActionError] = useState('')
  const [details, setDetails] = useState<{ path: string; contacts: Map<string, EventBotInterest> }>()
  const [detailError, setDetailError] = useState('')
  const [latest, setLatest] = useState<{ path: string; row: EventBotInterest }>()
  const loadController = useRef<AbortController | null>(null)
  const patchController = useRef<AbortController | null>(null)
  const notify = useRef(onParticipationChange)
  notify.current = onParticipationChange

  useEffect(() => subscribeWebSocket(message => {
    const { event, data } = message as { event?: string; data?: { event_id?: string; action?: string } }
    if (data?.event_id !== eventId) return
    if (event === 'event_participant_update' || (event === 'event_update' && ['bot_interest', 'bot_profile'].includes(data.action || ''))) reload()
  }), [eventId, reload])

  useEffect(() => {
    setChanging('')
    setActionError('')
    return () => { patchController.current?.abort(); patchController.current = null }
  }, [path])

  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    const { signal } = controller
    loadController.current = controller
    setMore('')
    setLoading(true)
    setError('')
    const query = new URLSearchParams({ board: 'true', limit: String(pageSize) })
    if (search) query.set('search', search)
    void getPage(path, query, signal).then(page => {
      if (signal.aborted) return
      const totals = { ...page.stage_counts }
      for (const lane of interestLanes) totals[virtualLaneId(lane)] = page.counts?.[lane] || 0
      setSnapshot({ key, totals, rows: page.interests })
    }).catch(reason => {
      if (!signal.aborted) setError(reason instanceof Error ? reason.message : loadError)
    }).finally(() => { if (!signal.aborted) setLoading(false) })
    return () => { controller.abort(); loadController.current = null }
  }, [enabled, revision, path, key, search])

  // Look up only loaded participant contacts, in bounded batches. No per-card requests.
  const contacts = useMemo(() => Array.from(new Set([detailContact, ...participants.map(p => p.contact_id)].filter(Boolean))).sort().join(','), [detailContact, participants])
  useEffect(() => {
    setDetailError('')
    if (!contacts) { setDetails(undefined); return }
    const controller = new AbortController()
    const { signal } = controller
    void (async () => {
      const ids = contacts.split(',')
      const map = new Map<string, EventBotInterest>()
      for (let i = 0; i < ids.length; i += pageSize) {
        const query = new URLSearchParams({ contact_ids: ids.slice(i, i + pageSize).join(','), limit: String(pageSize) })
        const page = await getPage(path, query, signal)
        if (signal.aborted) return
        for (const row of page.interests) map.set(row.contact_id, row)
      }
      setDetails({ path, contacts: map })
      setLatest(undefined)
    })().catch(reason => {
      if (!signal.aborted) setDetailError(reason instanceof Error ? reason.message : loadError)
    })
    return () => controller.abort()
  }, [contacts, revision, path])

  const columns = useMemo(() => {
    if (!enabled || snapshot?.key !== key) return new Map<string, { total: number; rows: EventBotInterest[] }>()
    const groups = buildColumns(snapshot, participants)
    if (stageFilter?.size) for (const id of groups.keys()) if (!stageFilter.has(id)) groups.delete(id)
    return groups
  }, [enabled, key, snapshot, participants, stageFilter])
  const loadMore = async (id: string) => {
    const signal = loadController.current?.signal
    const column = columns.get(id)
    if (!signal || signal.aborted || loading || more || !column || column.total <= column.rows.length) return
    setMore(id)
    setError('')
    const query = new URLSearchParams({ board: 'true', limit: String(pageSize), offset: String(column.rows.length) })
    if (search) query.set('search', search)
    if (id.startsWith('interest:')) {
      query.set('stage_id', 'none')
      query.set('status', id.slice('interest:'.length))
    } else query.set('stage_id', id)
    try {
      const page = await getPage(path, query, signal)
      if (signal.aborted) return
      setSnapshot(current => current?.key === key ? {
        ...current,
        totals: { ...current.totals, [id]: page.total },
        rows: [...current.rows, ...page.interests],
      } : current)
    } catch (reason) {
      if (!signal.aborted) setError(reason instanceof Error ? reason.message : loadError)
    } finally { if (!signal.aborted) setMore('') }
  }

  const change = async (row: EventBotInterest, mutation: InterestMutation) => {
    if (patchController.current) return
    const controller = new AbortController()
    patchController.current = controller
    setChanging(row.contact_id)
    setActionError('')
    try {
      const result = await api<{ success: boolean; interest: EventBotInterest }>(path + '/' + encodeURIComponent(row.contact_id), {
        method: 'PATCH', signal: controller.signal,
        body: JSON.stringify({ ...mutation, expected_updated_at: row.updated_at }),
      })
      if (controller.signal.aborted) return
      if (!result.success || !result.data?.success || result.data.interest?.contact_id !== row.contact_id) {
        throw new Error(result.status === 409 ? 'La conversación o el evento cambió. Revisa los datos actualizados antes de volver a intentarlo.' : result.error || 'No se pudo guardar el cambio.')
      }
      setLatest({ path, row: result.data.interest })
      if (mutation.action === 'confirm') notify.current()
    } catch (reason) {
      if (!controller.signal.aborted) setActionError(reason instanceof Error ? reason.message : 'No se pudo guardar el cambio.')
    } finally {
      if (!controller.signal.aborted) {
        patchController.current = null
        setChanging('')
        reload()
      }
    }
  }
  const forContact = (id?: string) => {
    if (!id) return
    if (latest?.path === path && latest.row.contact_id === id) return latest.row
    return details?.path === path ? details.contacts.get(id) : undefined
  }
  const forParticipant = (participant: Participant) => {
    const row = forContact(participant.contact_id)
    return row?.participant_id === participant.id ? row : undefined
  }
  return {
    columns, loadMore, more, loading, reload, forContact, forParticipant,
    error: (enabled && error) || detailError, actionError, clearActionError: () => setActionError(''),
    changing, change, revision,
  }
}

export type EventInterestBoard = ReturnType<typeof useEventInterestBoard>
