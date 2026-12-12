'use client'

import { useEffect, useState } from 'react'
import { ChevronLeft, ChevronRight, Loader2, MessagesSquare, RefreshCw } from 'lucide-react'
import { api, subscribeWebSocket } from '@/lib/api'
import type { EventConfigurationRecord } from './eventConfiguration'
import { eventBotStates, eventScheduleText, type EventBotProfile, type EventBotInterest } from './eventBotProfile'

const pageSize = 50
const tones = {
  interested: 'bg-sky-50 text-sky-800',
  evaluating: 'bg-amber-50 text-amber-800',
  registering: 'bg-violet-50 text-violet-800',
  confirmed: 'bg-emerald-50 text-emerald-800',
  declined: 'bg-slate-100 text-slate-600',
}
type InterestPage = { success: boolean; interests: EventBotInterest[]; total: number }

export function selectedDates(row: EventBotInterest, profile: EventBotProfile, event: EventConfigurationRecord) {
  if (profile.schedule_mode === 'legacy') return row.status === 'confirmed' ? eventScheduleText(event.event_date, event.event_end, profile.timezone) : ''
  if (!row.session_ids?.length) return ''
  if (profile.schedule_mode === 'series' && profile.sessions?.length && profile.sessions.every(session => session.id && row.session_ids.includes(session.id))) {
    return 'Todas las sesiones (' + profile.sessions.length + ')'
  }
  return row.session_ids.map(id => {
    const session = profile.sessions?.find(slot => slot.id === id)
    if (!session) return 'Fecha anterior'
    return [session.label, eventScheduleText(session.starts_at, session.ends_at, profile.timezone)].filter(Boolean).join(' · ')
  }).join(' / ')
}

export default function EventBotInterests({ event }: { event: EventConfigurationRecord }) {
  const [offset, setOffset] = useState(0)
  const [revision, setRevision] = useState(0)
  const [result, setResult] = useState<(InterestPage & { profile: EventBotProfile; offset: number }) | null>(null)
  const [pending, setPending] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => subscribeWebSocket(message => {
    const { event: kind, data } = message as { event?: string; data?: { event_id?: string; action?: string } }
    if (kind === 'event_update' && data?.event_id === event.id && (data.action === 'bot_interest' || data.action === 'bot_profile')) {
      setRevision(value => value + 1)
    }
  }), [event.id])
  useEffect(() => {
    const controller = new AbortController(), signal = controller.signal
    const path = '/api/events/' + event.id
    setPending(true)
    setError('')
    void Promise.all([
      api<InterestPage>(path + '/bot-interests?limit=' + pageSize + '&offset=' + offset, { signal }),
      api<{ success: boolean; profile: EventBotProfile }>(path + '/bot-profile', { signal }),
    ]).then(([page, profile]) => {
      if (signal.aborted) return
      const data = page.data
      if (!page.success || !data?.success || !Array.isArray(data.interests) || !Number.isInteger(data.total) || data.total < 0 ||
        !profile.success || !profile.data?.success || !profile.data.profile) {
        throw new Error(page.error || profile.error || 'No se pudieron cargar las consultas de este evento.')
      }
      if (offset > 0 && offset >= data.total) {
        setOffset(Math.max(0, Math.floor((data.total - 1) / pageSize) * pageSize))
        return
      }
      setResult({ ...data, profile: profile.data.profile, offset })
    }).catch(problem => {
      if (!signal.aborted) setError(problem instanceof Error ? problem.message : 'No se pudieron cargar las consultas.')
    }).finally(() => { if (!signal.aborted) setPending(false) })
    return () => controller.abort()
  }, [event.id, offset, revision])

  const visible = result?.offset === offset ? result : null
  const pageButton = 'inline-flex min-h-11 items-center gap-1 rounded-xl px-3 text-sm font-semibold text-slate-600 hover:bg-slate-50 disabled:opacity-40'
  return (
    <section aria-busy={pending}>
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-[1_1_12rem]">
          <h3 className="text-sm font-semibold text-slate-900">Consultas por WhatsApp{visible && ' · ' + visible.total}</h3>
          <p className="mt-1 text-xs leading-5 text-slate-500">Última respuesta de cada contacto sobre este evento. Solo las confirmaciones reservan cupo.</p>
        </div>
        <button type="button" className={pageButton} disabled={pending} onClick={() => setRevision(value => value + 1)}>
          <RefreshCw aria-hidden className={'h-4 w-4 ' + (pending ? 'motion-safe:animate-spin' : '')} />Actualizar
        </button>
      </div>
      {error && <p role="alert" className="mb-3 rounded-xl bg-rose-50 p-3 text-sm text-rose-800">{error} Prueba con Actualizar.</p>}
      {!visible && pending && <p role="status" className="flex items-center justify-center gap-2 py-12 text-sm text-slate-500"><Loader2 className="h-4 w-4 motion-safe:animate-spin" />Cargando consultas…</p>}
      {visible && !visible.total && <div className="flex flex-col items-center gap-2 py-10 text-center">
        <MessagesSquare className="mb-2 h-8 w-8 text-slate-400" />
        <p className="text-sm font-semibold text-slate-800">Aún no hay consultas</p>
        <p className="max-w-xs text-sm text-slate-500">Cuando alguien muestre interés por este evento, aparecerá aquí.</p>
      </div>}
      {visible && visible.total > 0 && <>
        <ul className="divide-y divide-slate-100 border-y border-slate-100">
          {visible.interests.map(row => {
            const dates = selectedDates(row, visible.profile, event)
            return (
              <li key={row.contact_id} className="flex flex-wrap items-center gap-2 py-3.5">
                <div className="min-w-0 flex-[1_1_11rem]">
                  <p className="break-words text-sm font-semibold text-slate-800">{row.name || 'Contacto sin nombre'}</p>
                  {row.needs_review && <p className="text-xs font-semibold text-rose-700">Revisión pendiente</p>}
                  <time className="text-xs text-slate-500" dateTime={row.updated_at}>{new Date(row.updated_at).toLocaleString('es-PE', { dateStyle: 'medium', timeStyle: 'short' })}</time>
                  {dates && <p className="mt-1 break-words text-xs text-slate-600">{dates} · {visible.profile.timezone.replaceAll('_', ' ')}</p>}
                </div>
                <span className={'rounded-full px-2.5 py-1 text-xs font-semibold ' + (tones[row.status] || tones.declined)}>{eventBotStates[row.status] || 'Pendiente'}</span>
              </li>
            )
          })}
        </ul>
        {visible.total > pageSize && <nav aria-label="Páginas de consultas" className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <button type="button" className={pageButton} disabled={pending || !offset} onClick={() => setOffset(offset - pageSize)}><ChevronLeft className="h-4 w-4" />Anterior</button>
          <span className="text-xs tabular-nums text-slate-600">{offset + 1}–{offset + visible.interests.length} de {visible.total}</span>
          <button type="button" className={pageButton} disabled={pending || offset + visible.interests.length >= visible.total} onClick={() => setOffset(offset + pageSize)}>Siguiente<ChevronRight className="h-4 w-4" /></button>
        </nav>}
      </>}
    </section>
  )
}
