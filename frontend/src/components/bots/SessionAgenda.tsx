'use client'

import { useRef, useState } from 'react'
import { CalendarDays, ChevronDown, Clock3, Plus } from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { RowActions, type ProfilePanel } from './AgentTraining'
import { input, quiet, secondary } from './BotFields'
import { newInstructionId } from './instructions'
import type { AIAgentSession } from './botStudio'

const lima = new Intl.DateTimeFormat('sv-SE', { timeZone: 'America/Lima', year: 'numeric', month: '2-digit', day: '2-digit', hour:'2-digit', minute:'2-digit', hourCycle:'h23' })
const day = new Intl.DateTimeFormat('es-PE', { timeZone:'America/Lima', weekday:'short', day:'numeric', month:'short', hour:'2-digit', minute:'2-digit' })

export function toLimaInput(value: string) {
  return value && Number.isFinite(Date.parse(value)) ? lima.format(new Date(value)).replace(' ', 'T') : ''
}

export function sessionIssue(rows: AIAgentSession[] = []) {
  const seen = new Set<string>()
  for (const row of rows) {
    if (!row.title.trim()) return 'Añade un nombre a cada actividad.'
    if (!toLimaInput(row.starts_at)) return 'Completa la fecha y hora de cada sesión.'
    const id = row.activity_id + '/' + toLimaInput(row.starts_at)
    if (seen.has(id)) return 'Hay dos sesiones a la misma hora en esta actividad.'
    seen.add(id)
  }
  return ''
}

// A local schedule is an information source. These controls never create
// CRM events, register attendees or change a linked event's dates.
export function SessionAgenda({profile, onChange}: ProfilePanel) {
  const sessions = profile.sessions ?? []
  const groups = [...new Set(sessions.map(s => s.activity_id))]
  const [open, setOpen] = useState('')
  const root = useRef<HTMLDivElement>(null)
  const update = (id: string, change: Partial<AIAgentSession>) =>
    onChange({ sessions: sessions.map(row => row.id === id ? { ...row, ...change } : row) })
  const problem = sessionIssue(sessions)
  function add(previous?: AIAgentSession) {
    if (sessions.length >= 48) return
    const row = { id: newInstructionId(), activity_id: previous?.activity_id ?? newInstructionId(), title: previous?.title ?? '',
      location: previous?.location ?? '', starts_at: '' }
    setOpen(row.activity_id)
    onChange({ sessions:[...sessions,row] })
    requestAnimationFrame(() => root.current?.querySelector<HTMLInputElement>(previous ? '[data-session="' + row.id + '"] input' : '[data-activity="' + row.activity_id + '"]')?.focus())
  }
  return <section ref={root} aria-label="Actividades del agente" className="min-w-0 space-y-2.5">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="font-semibold text-slate-900">Actividades del agente</h3>
      <button type="button" className={secondary} onClick={() => add()} disabled={sessions.length >= 48}>
        <Plus size={15} aria-hidden />Añadir actividad
      </button>
    </div>
    <p className="text-xs leading-5 text-slate-600">{!groups.length && !profile.event_ids?.length && 'Añade los eventos de tu filial. '}
      Para ofrecer varias fechas de una misma actividad, agrupa sus sesiones aquí. Solo se ofrecerán las próximas. Hora de Lima.
    </p>
    {groups.map((activity, i) => {
      const slots = sessions.filter(row => row.activity_id === activity)
      const current = slots[0]
      const enabled = slots.filter(row => !row.disabled && Date.parse(row.starts_at) > Date.now()).sort((a,b) => Date.parse(a.starts_at)-Date.parse(b.starts_at))
      const expanded = activity === open || slots.some(row => !row.title || !row.starts_at)
      return <div key={activity} className="overflow-hidden rounded-2xl border border-slate-200 bg-white">
        <button type="button" aria-expanded={expanded} aria-controls={'slot-'+activity} onClick={() => setOpen(expanded ? '' : activity)}
          className="flex min-h-14 w-full items-center gap-3 px-3 py-2.5 text-left hover:bg-slate-50 focus-visible:outline-emerald-600 focus-visible:-outline-offset-2">
          <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-emerald-50 text-emerald-700"><CalendarDays size={18} aria-hidden /></span>
          <span className="min-w-0 flex-1">
            <span className="block truncate font-semibold text-slate-900">{current.title.trim() || 'Nueva actividad'}</span>
            <span className="block truncate text-xs leading-5 text-slate-500">
              {enabled.length > 0 ? 'Próxima · ' + day.format(new Date(enabled[0].starts_at)) : 'Sin sesiones próximas'}
              {enabled.length > 1 && ' · ' + enabled.length + ' fechas'}
            </span>
          </span>
          <ChevronDown size={16} aria-hidden className={'text-slate-500 motion-safe:transition-transform '+(expanded ? 'rotate-180' : '')}/>
        </button>
        <div hidden={!expanded} id={'slot-'+activity} className="border-t border-slate-100 p-3">
          <label className="block space-y-1.5 text-xs font-medium text-slate-700">
            Nombre de la actividad
            <input data-activity={activity}
              placeholder="Nombre de la charla, curso o taller" className={input+' mt-1'} value={current.title}
              onChange={e => onChange({sessions:sessions.map(s => s.activity_id === activity ? {...s,title:e.target.value} : s)})} maxLength={100} />
          </label>
          {slots.map((row,index) => <div key={row.id} data-session={row.id} className="mt-3 rounded-xl bg-slate-50 p-3">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-1">
              <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-slate-700">
                <Clock3 size={14} aria-hidden/>Sesión {index+1}
                {!!row.starts_at && Date.parse(row.starts_at) <= Date.now() && <span className="font-normal text-slate-500">· Pasada</span>}
              </span>
              <RowActions label={'sesión '+(index+1)+' de '+(current.title || 'actividad '+(i+1))} disabled={row.disabled}
                toggle={() => update(row.id,{disabled:!row.disabled})}
                remove={() => onChange({sessions:sessions.filter(s => s.id !== row.id)})}/>
            </div>
            <div className="grid min-w-0 gap-2 [@container(min-width:550px)]:grid-cols-2">
              <OperationalDatePicker mode="datetime" label="Fecha y hora" value={toLimaInput(row.starts_at)} compact required
                showQuickValues={false} onChange={v => update(row.id,{starts_at:v ? v.slice(0,16)+':00-05:00' : ''})} />
              <label className="block min-w-0 text-xs font-medium text-slate-700">Lugar o modalidad
                <input maxLength={200} className={input+' mt-1'} placeholder="Opcional" value={row.location || ''}
                  onChange={e => update(row.id,{location:e.target.value})}/>
              </label>
            </div>
          </div>)}
          <button type="button" onClick={() => add(slots[slots.length-1])} disabled={sessions.length >= 48}
            className={quiet+' mt-1 !text-emerald-800'}><Plus size={15} aria-hidden/>Añadir otra fecha</button>
        </div>
      </div>
    })}
    {sessions.length >= 48 && <p role="status" className="text-xs text-slate-600">La agenda admite hasta 48 sesiones.</p>}
    {problem && <p role="status" className="text-xs font-medium text-amber-800">{problem}</p>}
  </section>
}
