'use client'

import { useRef, useState } from 'react'
import { CalendarCheck2, CalendarDays, ChevronDown, Clock3, ListChecks, MessageCircle, Plus } from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { RowActions, type ProfilePanel } from './AgentTraining'
import { input, Note, quiet, secondary } from './BotFields'
import { newInstructionId } from './instructions'
import { allowsAutoReservation, effectiveRequestPolicy, reservationIssue, type AIAgentSession } from './botStudio'

const lima = new Intl.DateTimeFormat('sv-SE', { timeZone: 'America/Lima', year: 'numeric', month: '2-digit', day: '2-digit', hour:'2-digit', minute:'2-digit', hourCycle:'h23' })
const day = new Intl.DateTimeFormat('es-PE', { timeZone:'America/Lima', weekday:'short', day:'numeric', month:'short', hour:'2-digit', minute:'2-digit', hourCycle:'h23' })
export type ConfigureClosing = (target: 'instructions' | 'examples') => void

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
  return reservationIssue(rows)
}

export function ReservationNotice({ profile }: Pick<ProfilePanel, 'profile'>) {
  const now = Date.now()
  const sessions = profile.sessions?.filter(row => row.auto_reserve && !row.disabled && Date.parse(row.starts_at) > now)
  if (!sessions?.length) return null
  if (!allowsAutoReservation(effectiveRequestPolicy(profile))) return <Note icon={CalendarCheck2} warn>
    Las reservas automáticas están en pausa. Revisa las instrucciones de solicitud y la fecha obligatoria.
  </Note>
  const activities = [...new Map(sessions.map(row => [row.activity_id, row])).values()]
  return <Note icon={CalendarCheck2}>
    <strong>Reserva automática al completar los datos</strong>
    <ul className="my-1 list-inside list-disc">
      {activities.map(row => <li key={row.activity_id}>{row.title}{row.manual_reminder && <b> · Recordatorio manual</b>}</li>)}
    </ul>
    La IA redacta la confirmación según tus instrucciones y ejemplos. Clarín guarda la reserva en Chats sin controlar el aforo ni inscribir en Eventos.
    {activities.some(row => row.manual_reminder) && ' Tu equipo se compromete a enviar los recordatorios indicados.'}
  </Note>
}

function ReservationSettings({ row, upcoming, eligible, change, onConfigure }: {
  row: AIAgentSession
  upcoming: boolean
  eligible: boolean
  onConfigure?: ConfigureClosing
  change: (fields: Pick<AIAgentSession, 'auto_reserve' | 'manual_reminder'>) => void
}) {
  const enabled = !!row.auto_reserve
  const hint = 'booking-' + row.activity_id
  const instructions = onConfigure && <button type="button" className={quiet + ' !gap-1.5 !px-1.5 !text-xs !text-emerald-800'}
    onClick={() => onConfigure('instructions')}>
    <ListChecks size={15} aria-hidden />Ir a Instrucciones
  </button>
  return <div className="mt-3 rounded-xl border border-slate-200 text-xs leading-5 text-slate-600">
    <button type="button" role="switch" aria-checked={enabled}
      aria-describedby={hint} disabled={!eligible && !enabled}
      onClick={() => change({ auto_reserve: !enabled, manual_reminder: false })}
      className="flex min-h-11 w-full items-center gap-2 rounded-xl px-3 py-2 text-left text-[13px] font-semibold text-slate-900 hover:bg-slate-50 focus-visible:outline-emerald-700 disabled:cursor-not-allowed disabled:text-slate-500">
      <CalendarCheck2 aria-hidden size={16} className="shrink-0" />
      <span className="min-w-0 flex-1">Confirmar reservas automáticamente</span>
      <span aria-hidden className={'flex h-6 w-11 shrink-0 items-center rounded-full p-1 ' + (enabled ? 'bg-emerald-700' : 'bg-slate-300')}>
        <span className={'size-4 rounded-full bg-white shadow-sm motion-safe:transition-transform ' + (enabled ? 'translate-x-5' : '')} />
      </span>
    </button>
    <p id={hint} className={'px-3 pb-2.5 ' + (enabled && !eligible ? 'text-amber-900' : '')}>
      {!eligible ? <>
        {enabled && <strong>Confirmación en pausa. </strong>}
        En Instrucciones → Solicitudes, activa la recogida para actividades o reservas y exige la fecha de participación.
      </> : enabled
        ? 'Clarín confirma la reserva al guardar los datos completos en Chats. La revisión es interna. No controla el aforo ni inscribe en Eventos.'
        : 'El equipo revisa cada solicitud. Activa esta opción solo para actividades sin límite de plazas. Se aplica a todas las fechas.'}
    </p>
    {!eligible && instructions && <div className="px-1.5">{instructions}</div>}
    {enabled && eligible && <div className="space-y-2 border-t border-slate-100 px-3 pb-3 pt-1">
      <label className="flex min-h-11 cursor-pointer items-start gap-2 py-1.5">
        <input type="checkbox" checked={!!row.manual_reminder}
          onChange={event => change({ manual_reminder: event.target.checked })}
          className="mt-0.5 size-4 shrink-0 accent-emerald-700" />
        <span>
          <strong className="block font-semibold text-slate-800">El equipo enviará un recordatorio</strong>
          {row.manual_reminder
            ? 'La IA puede mencionar este compromiso. El envío queda a cargo de tu equipo.'
            : 'Actívalo solo si tu equipo se encargará del envío manual.'}
        </span>
      </label>
      <div className="rounded-xl bg-emerald-50 px-3 pt-2.5 text-slate-700">
        <strong className="block font-semibold text-emerald-900">Cómo responder al confirmar</strong>
        <p>La IA redacta el mensaje según tus instrucciones y ejemplos. Indica el tono y qué incluir al cerrar.
          Evita pedir una revisión previa para estas reservas.</p>
        {onConfigure && <div className="flex flex-wrap gap-x-2">
          {instructions}
          <button type="button" className={quiet + ' !gap-1.5 !px-1.5 !text-xs !text-emerald-800'}
            onClick={() => onConfigure('examples')}>
            <MessageCircle size={15} aria-hidden />Ir a Ejemplos
          </button>
        </div>}
      </div>
      {!upcoming && <p role="status" className="text-amber-900">Añade o activa una fecha futura para aceptar reservas.</p>}
    </div>}
  </div>
}

// Reservation policy belongs to the local activity. It never modifies a linked CRM event.
export function SessionAgenda({profile, onChange, onConfigure}: ProfilePanel & { onConfigure?: ConfigureClosing }) {
  const sessions = profile.sessions ?? []
  const eligible = allowsAutoReservation(effectiveRequestPolicy(profile))
  const groups = [...new Set(sessions.map(s => s.activity_id))]
  const [open, setOpen] = useState('')
  const root = useRef<HTMLDivElement>(null)
  const update = (id: string, change: Partial<AIAgentSession>) =>
    onChange({ sessions: sessions.map(row => row.id === id ? { ...row, ...change } : row) })
  const updateActivity = (id: string, change: Pick<AIAgentSession, 'auto_reserve' | 'manual_reminder'> & { title?: string }) =>
    onChange({ sessions: sessions.map(row => row.activity_id === id ? { ...row, ...change } : row) })
  const problem = sessionIssue(sessions)
  function add(previous?: AIAgentSession) {
    if (sessions.length >= 48) return
    const row = { id: newInstructionId(), activity_id: previous?.activity_id ?? newInstructionId(), title: previous?.title ?? '',
      location: previous?.location ?? '', starts_at: '',
      ...(previous?.auto_reserve && { auto_reserve: true, manual_reminder: !!previous.manual_reminder }) }
    setOpen(row.activity_id)
    onChange({ sessions:[...sessions,row] })
    requestAnimationFrame(() => root.current?.querySelector<HTMLInputElement>(previous ? '[data-session="' + row.id + '"] input' : '[data-activity="' + row.activity_id + '"]')?.focus())
  }
  return <section ref={root} data-agent-activities tabIndex={-1} aria-label="Actividades del agente" className="min-w-0 space-y-2.5 focus-visible:outline-emerald-700">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="font-semibold text-slate-900">Actividades del agente</h3>
      <button type="button" className={secondary} onClick={() => add()} disabled={sessions.length >= 48}>
        <Plus size={15} aria-hidden />Añadir actividad
      </button>
    </div>
    <p className="text-xs leading-5 text-slate-600">
      Agrupa las fechas de cada actividad y elige cómo confirmar las reservas. Solo se ofrecen las próximas fechas, en hora de Lima.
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
            <span className="block text-xs leading-5 text-slate-500">
              {enabled.length > 0 ? 'Próxima · ' + day.format(new Date(enabled[0].starts_at)) : 'Sin sesiones próximas'}
              {enabled.length > 1 && ' · ' + enabled.length + ' fechas'}
            </span>
            {(current.auto_reserve || eligible) && <span className={'block text-xs leading-5 ' + (current.auto_reserve ? eligible ? 'text-emerald-800' : 'text-amber-800' : 'text-slate-600')}>
              {!current.auto_reserve ? 'Revisión manual' : !eligible ? 'Reservas en pausa'
                : current.manual_reminder ? 'Reserva automática · Recordatorio manual' : 'Reserva automática'}
            </span>}
          </span>
          <ChevronDown size={16} aria-hidden className={'text-slate-500 motion-safe:transition-transform '+(expanded ? 'rotate-180' : '')}/>
        </button>
        <div hidden={!expanded} id={'slot-'+activity} className="border-t border-slate-100 p-3">
          <label className="block space-y-1.5 text-xs font-medium text-slate-700">
            Nombre de la actividad
            <input data-activity={activity}
              placeholder="Nombre de la charla, curso o taller" className={input+' mt-1'} value={current.title}
              onChange={e => updateActivity(activity, { title: e.target.value })} maxLength={100} />
          </label>
          <ReservationSettings row={current} upcoming={enabled.length > 0} eligible={eligible} onConfigure={onConfigure}
            change={patch => updateActivity(activity, patch)} />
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
