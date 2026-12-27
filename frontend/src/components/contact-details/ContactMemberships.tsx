'use client'

import { CalendarDays, ChevronDown, Loader2 } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { api, subscribeWebSocket } from '@/lib/api'

export interface ContactMembership {
  participant_id: string
  event_id: string
  name: string
  status: string
  stage_id: string | null
  stages: { id: string; name: string; color: string }[]
}

export function membershipCanMove(row: ContactMembership, stage: string) {
  return (row.status === 'active' || row.status === 'draft') && row.stage_id !== stage && row.stages.some(item => item.id === stage)
}

type Props = { contactId: string; tagKey: string; readOnly?: boolean; omitParticipant?: string }
type ListResponse = { success: boolean; memberships: ContactMembership[]; has_more: boolean }

// The parent keys this surface by authenticated contact session. The event list
// stays mounted while a tag is assigned, including during server reconciliation.
export default function ContactMemberships({contactId, tagKey, readOnly, omitParticipant}: Props) {
  const [rows, setRows] = useState<ContactMembership[]>([])
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState('')
  const [expanded, setExpanded] = useState(false)
  const request = useRef<AbortController | null>(null)
  const mutation = useRef<AbortController | null>(null)
  const queued = useRef(false)
  const depth = useRef(1)
  const load = useCallback(async (pages = depth.current) => {
    if (mutation.current) { queued.current = true; return }
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    setBusy(true)
    const found = new Map<string,ContactMembership>()
    for (let index = 0; index < pages; index++) {
      const result = await api<ListResponse>('/api/events/contact/' + encodeURIComponent(contactId) + '/memberships?offset=' + (index * 25), {signal: controller.signal})
      if (controller.signal.aborted) return
      if (result.status === 403 || result.status === 404) {
        setBusy(false); setRows([]); setMore(false); setError(''); return
      }
      if (!result.success || !result.data?.success || !Array.isArray(result.data.memberships)) {
        setBusy(false); setError('No se pudieron consultar los eventos.'); return
      }
      const { memberships, has_more } = result.data
      memberships.forEach(row => found.set(row.participant_id, row))
      if (!has_more || index + 1 === pages) {
        depth.current = index + 1
        setRows(Array.from(found.values())); setMore(has_more); setBusy(false); break
      }
    }
  }, [contactId])
  useEffect(() => {
    void load()
    let timer: number | undefined
    const unsubscribe = subscribeWebSocket(message => {
      const {event, data} = message as {event?:string;data?:{contact_id?:string}}
      if (data?.contact_id && data.contact_id !== contactId) return
      if (!['event_update','event_membership_update','event_participant_update'].includes(event || '')) return
      window.clearTimeout(timer)
      timer = window.setTimeout(() => void load(), 120)
    })
    return () => { request.current?.abort(); window.clearTimeout(timer); unsubscribe() }
  }, [load, contactId, tagKey])
  useEffect(() => () => mutation.current?.abort(), [])
  async function change(row: ContactMembership, id: string) {
    if (readOnly || mutation.current || !membershipCanMove(row, id)) return
    request.current?.abort()
    const controller = new AbortController()
    mutation.current = controller
    setBusy(false); setSaving(row.participant_id); setError('')
    const patch = (stage_id: string | null) => setRows(items => items.map(item => item.participant_id === row.participant_id ? {...item,stage_id} : item))
    patch(id)
    const response = await api<{success:boolean;participant: {id:string;stage_id:string|null}}>('/api/events/' + row.event_id + '/participants/' + row.participant_id + '/stage', {
      method:'PATCH', signal:controller.signal, body: JSON.stringify({stage_id:id})
    })
    if (controller.signal.aborted) return
    mutation.current=null; setSaving('')
    if (response.success && response.data?.success && response.data.participant?.id === row.participant_id) {
      patch(response.data.participant.stage_id)
    } else {
      patch(row.stage_id)
      setError(response.error || 'No se pudo confirmar la etapa. Comprueba el estado del evento.')
      queued.current = true
    }
    if (queued.current) { queued.current = false; void load() }
  }
  const visible = rows.filter(row => row.participant_id !== omitParticipant)
  if (!visible.length && !error && !more) return null
  return <section className="py-3" aria-label="Eventos del contacto">
    <h4 className="mb-1 flex items-center gap-2 text-sm font-semibold text-slate-800"><CalendarDays className="h-4 w-4 text-slate-500" />Eventos{busy && <Loader2 className="h-3 w-3 animate-spin"/>}</h4>
    {(expanded ? visible : visible.slice(0,3)).map(row => {
      const stage = row.stages.find(item => item.id === row.stage_id)
      const closed = !['active','draft'].includes(row.status)
      return <div key={row.participant_id} className="flex min-h-12 items-center justify-between gap-2 text-sm">
        <div className="min-w-0 break-words text-slate-800">{row.name}
          {row.status !== 'active' && <p className="text-xs text-slate-500">{row.status === 'completed' ? 'Finalizado' : row.status === 'cancelled' ? 'Cancelado' : 'Borrador'}</p>}
        </div>
        {closed || readOnly || !row.stages.length ? <span className="max-w-[48%] break-words text-xs text-slate-500">{stage?.name || 'Sin etapa'}</span> :
        <div className="relative max-w-[52%] shrink-0">
          <select aria-label={'Etapa de ' + row.name} disabled={!!saving} value={row.stage_id || ''} onChange={event => void change(row,event.target.value)}
            className="min-h-11 w-full max-w-full appearance-none truncate rounded-lg bg-slate-50 pl-3 pr-7 text-[13px] font-medium text-slate-700 hover:bg-slate-100 focus-visible:outline-emerald-600">
            {!stage && <option value={row.stage_id || ''} disabled>Sin etapa</option>}
            {row.stages.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select>
          {saving === row.participant_id ? <Loader2 className="pointer-events-none absolute right-2 top-3.5 h-4 w-4 animate-spin"/> : <ChevronDown className="pointer-events-none absolute right-2 top-3.5 h-4 w-4 text-slate-500"/>}
        </div>}
      </div>
    })}
    {error && <p role="alert" className="text-xs text-rose-700">{error} <button type="button" className="min-h-10 underline" onClick={() => {setError(''); void load()}}>Actualizar</button></p>}
    {(more || visible.length > 3) && <button type="button" disabled={busy} className="min-h-10 text-sm font-medium text-emerald-700" onClick={() => {
      if (!expanded) { setExpanded(true); if (visible.length <= 3 && more) void load(depth.current+1) }
      else if (more) void load(depth.current+1)
      else setExpanded(false)
    }}>{expanded && !more ? 'Ver menos' : 'Ver más eventos'}</button>}
  </section>
}
