'use client'
import { useRef } from 'react'
import { CalendarDays, CalendarRange, Plus, Trash2 } from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import type { useOperationalDateFields } from '@/components/operational-date/useOperationalDateFields'
import type { EventDataDraft } from './eventConfiguration'
import { firstSession, maxEventSessions, type SessionDraft } from './eventSessions'

type Dates = ReturnType<typeof useOperationalDateFields>
type Props = {
  data: EventDataDraft
  dates: Dates
  update: (patch: Partial<EventDataDraft>) => void
  disabled: boolean
}

export function currentDates(data: EventDataDraft, dates: Dates): EventDataDraft {
  if (data.specific) return {
    ...data,
    slots: data.slots?.map(r => ({ ...r, start:dates.value(r.key + '-start', r.start), end:dates.value(r.key + '-end', r.end) })),
  }
  return { ...data, event_date:dates.value('event_date', data.event_date), event_end:dates.value('event_end', data.event_end) }
}

export function EventScheduleEditor({ data, dates, update, disabled }: Props) {
  const nextKey = useRef(1)
  const root = useRef<HTMLDivElement>(null)
  const slots = data.slots ?? []
  const changeMode = (specific: boolean) => {
    if (!!data.specific === specific) return
    // A just-created empty required row must not trap the user in this mode.
    if (!specific && !dates.dirty && slots.length === 1 && !slots[0].start && !slots[0].end) {
      update({ specific: undefined, slots: undefined })
      return
    }
    if (!dates.validate()) return
    const draft = currentDates(data, dates)
    if (specific && !slots.length) {
      draft.slots = [firstSession(draft.event_date, draft.event_end)]
    }
    update({ ...draft, specific })
  }
  const modify = (row: SessionDraft, patch: Partial<SessionDraft>) =>
    update({slots:slots.map(r => r.key === row.key ? {...r, ...patch} : r)})
  function add() {
    if (slots.length >= maxEventSessions || !dates.validate()) return
    let key = 'new-' + nextKey.current++
    while (slots.some(slot => slot.key === key)) key = 'new-' + nextKey.current++
    update({slots:[...(currentDates(data,dates).slots || []), {key,start:'',end:''}]})
    requestAnimationFrame(() => root.current?.querySelector<HTMLInputElement>('[data-slot="' + key + '"] input')?.focus())
  }
  const label = 'mb-1.5 block text-sm font-medium text-slate-700'
  return <div ref={root} className="min-w-0 space-y-3 [container-type:inline-size]">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="text-sm font-semibold text-slate-900">Programación</h3>
      <div className="inline-flex max-w-full rounded-xl bg-slate-100 p-1" role="group" aria-label="Programación del evento">
        {[false,true].map(specific => {
          const Icon = specific ? CalendarDays : CalendarRange
          return <button key={String(specific)} type="button" disabled={disabled} aria-pressed={specific === !!data.specific}
            onClick={() => changeMode(specific)}
            className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-lg px-2.5 text-xs font-semibold text-slate-600 hover:text-emerald-800 focus-visible:outline-emerald-700 aria-pressed:bg-white aria-pressed:text-emerald-800 aria-pressed:shadow-sm motion-safe:transition-colors">
            <Icon size={15} aria-hidden className="shrink-0" />{specific ? 'Fechas específicas' : 'Intervalo'}
          </button>
        })}
      </div>
    </div>
    {!data.specific ? <div className="grid min-w-0 gap-4 [@container(min-width:500px)]:grid-cols-2">
      <div><span className={label}>Inicio</span><OperationalDatePicker mode="datetime" label="Inicio del evento" onDraftStateChange={dates.track('event_date')} value={data.event_date} onChange={event_date => update({event_date})} disabled={disabled} showQuickValues={false} /></div>
      <div><span className={label}>Fin</span><OperationalDatePicker mode="datetime" label="Fin del evento" onDraftStateChange={dates.track('event_end')} value={data.event_end} onChange={event_end => update({event_end})} disabled={disabled} showQuickValues={false} min={data.event_date.slice(0,10)} /></div>
    </div> : <>
      <p className="text-xs leading-5 text-slate-600">Hora de Lima. Cada fecha es independiente. Si vinculas este evento a un agente, podrá ofrecer las próximas fechas y recoger varias en la misma solicitud.</p>
      {slots.map((row,index) => <div key={row.key} data-slot={row.key} className="rounded-2xl border border-slate-200 px-3 pb-3">
        <div className="flex min-h-11 items-center justify-between">
          <span className="flex items-center gap-2 text-xs font-semibold text-slate-800"><span className="grid h-6 w-6 place-items-center rounded-lg bg-emerald-50 text-emerald-800">{index+1}</span>Fecha {index+1}</span>
          {slots.length>1 && <button type="button" aria-label={'Quitar fecha ' + (index+1)} disabled={disabled}
            className="grid h-11 w-11 place-items-center rounded-xl text-slate-500 hover:bg-rose-50 hover:text-rose-700 focus-visible:outline-emerald-700"
            onClick={() => update({slots:slots.filter(r => r.key!==row.key)})}><Trash2 size={16} aria-hidden /></button>}
        </div>
        <div className="grid min-w-0 gap-3 [@container(min-width:530px)]:grid-cols-2">
          <div><span className={label}>Inicio</span><OperationalDatePicker compact mode="datetime" label={'Inicio de la fecha ' + (index+1)} required showQuickValues={false} value={row.start} disabled={disabled}
            onDraftStateChange={dates.track(row.key+'-start')} onChange={start => modify(row,{start})}/></div>
          <div><span className={label}>Fin <span className="font-normal text-slate-500">opcional</span></span><OperationalDatePicker compact mode="datetime" label={'Fin de la fecha ' + (index+1)} showQuickValues={false} min={row.start.slice(0,10)}
            value={row.end} disabled={disabled} onDraftStateChange={dates.track(row.key+'-end')} onChange={end => modify(row,{end})}/></div>
        </div>
      </div>)}
      <div className="flex items-center justify-between gap-2">
        <button type="button" onClick={add} disabled={disabled || slots.length>=maxEventSessions} className="inline-flex min-h-11 items-center gap-1.5 rounded-xl px-3 text-sm font-semibold text-emerald-800 hover:bg-emerald-50 focus-visible:outline-emerald-700 disabled:opacity-50">
          <Plus size={16} aria-hidden />Añadir fecha
        </button>
        <span className="text-xs tabular-nums text-slate-500">{slots.length} de {maxEventSessions}</span>
      </div>
    </>}
  </div>
}
