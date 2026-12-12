'use client'

import { useState } from 'react'
import { CalendarDays, Image as ImageIcon, LockKeyhole, MapPin, TicketCheck } from 'lucide-react'
import type { EventConfigurationRecord } from './eventConfiguration'
import { eventScheduleText, isPublicImageURL, visibleSessions, type EventBotDraft } from './eventBotProfile'

function Poster({ url }: { url: string }) {
  const [state, setState] = useState<'idle' | 'loading' | 'shown' | 'error'>('idle')
  if (!url.trim()) return null
  if (!isPublicImageURL(url)) return <p className="text-xs text-amber-800">Revisa el enlace de la imagen.</p>
  return (
    <div className="space-y-1.5">
      {state === 'error' && <p role="alert" className="text-sm text-rose-700">No se pudo mostrar la imagen. Revisa que sea pública.</p>}
      {state === 'idle' || state === 'error' ? (
        <button type="button" className="flex min-h-11 w-full items-center justify-center gap-2 rounded-xl bg-slate-100 px-3 text-sm font-semibold text-slate-700 hover:bg-emerald-50 hover:text-emerald-800" onClick={() => setState('loading')}>
          <ImageIcon aria-hidden className="h-4 w-4" />{state === 'error' ? 'Reintentar' : 'Mostrar imagen externa'}
        </button>
      ) : (
        <>
          {state === 'loading' && <p role="status" className="text-xs text-slate-500">Cargando imagen…</p>}
          <img src={url.trim()} referrerPolicy="no-referrer" className="max-h-64 w-full rounded-xl object-contain" alt="Afiche del evento" onLoad={() => setState('shown')} onError={() => setState('error')} />
        </>
      )}
      <p className="break-all text-xs text-slate-500">{url.trim()}</p>
    </div>
  )
}

// This preview deliberately takes only the public name and agenda as metadata.
// CRM notes, internal description and private location must stay out of it.
export default function EventBotPreview({ value, event }: {
  value: EventBotDraft
  event: Pick<EventConfigurationRecord, 'name' | 'event_date' | 'event_end' | 'status'>
}) {
  const sessions = value.schedule_mode === 'legacy'
    ? [{ key: 'default', start: event.event_date, end: event.event_end, label: '' }]
    : visibleSessions(value)
  return (
    <section aria-label="Vista previa de la ficha" className="mx-auto max-w-xl space-y-4">
      <p className="flex items-start gap-2 rounded-xl bg-slate-50 p-3 text-xs leading-5 text-slate-600">
        <LockKeyhole aria-hidden className="mt-0.5 h-4 w-4 shrink-0" />
        {!value.enabled ? 'La ficha es privada.' : event.status !== 'active' ? 'El evento no está activo.' : 'Solo podrán usarla los bots vinculados.'} Esta vista previa no envía mensajes.
      </p>
      <div className="space-y-4 break-words rounded-2xl border border-slate-200 p-4 text-sm leading-6 text-slate-700">
        <Poster key={value.image_url} url={value.image_url} />
        <h3 className="text-lg font-semibold text-slate-900">{event.name}</h3>
        <p className="whitespace-pre-wrap">{value.description || 'La descripción pública está pendiente.'}</p>
        <div className="space-y-2 rounded-xl bg-slate-50 p-3">
          <p className="flex items-center gap-2 text-xs font-semibold text-slate-600"><CalendarDays aria-hidden className="h-4 w-4" />{value.timezone.replaceAll('_', ' ')}</p>
          {value.schedule_mode === 'choice' && <p>Se elige un turno.</p>}
          {value.schedule_mode === 'series' && <p>La inscripción incluye todas las sesiones.</p>}
          <ul className="divide-y divide-slate-200">
            {sessions.map(row => <li key={row.key} className="py-1">{row.label && <span className="font-semibold">{row.label} · </span>}{eventScheduleText(row.start, row.end, value.timezone)}</li>)}
          </ul>
        </div>
        {value.location && <p className="flex items-start gap-2"><MapPin aria-hidden className="mt-1 h-4 w-4 shrink-0 text-emerald-700" />{value.location}</p>}
        {value.price && <p className="flex items-start gap-2"><TicketCheck aria-hidden className="mt-1 h-4 w-4 shrink-0 text-emerald-700" />{value.price}</p>}
        {value.requirements && <div><h4 className="font-semibold">Requisitos</h4><p className="whitespace-pre-wrap">{value.requirements}</p></div>}
        {value.faq && <div><h4 className="font-semibold">Preguntas frecuentes</h4><p className="whitespace-pre-wrap">{value.faq}</p></div>}
      </div>
    </section>
  )
}
