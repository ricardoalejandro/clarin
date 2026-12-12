'use client'

import { useMemo, useState } from 'react'
import { ArrowLeft, CalendarDays, Check, ChevronDown, CircleDot, Clock3, ExternalLink, Eye, Globe2, Image as ImageIcon, Layers3, LockKeyhole, MessageCircle, Plus, TicketCheck, Trash2 } from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import type { useOperationalDateFields } from '@/components/operational-date/useOperationalDateFields'
import { TaskSelectPicker } from '@/components/task-work/TaskSelectPicker'
import EventBotPreview from './EventBotPreview'
import type { EventConfigurationRecord, EventConfigurationStage } from './eventConfiguration'
import {
  botSessionDraft, changeBotSchedule, eventBotStates, eventScheduleText, isPublicImageURL, syncBotDates, visibleSessions,
  type BotSessionDraft, type EventBotDraft, type EventBotState, type EventScheduleMode,
} from './eventBotProfile'

const permissions = [
  { id: 'private', title: 'Solo el equipo', icon: LockKeyhole, help: 'Los bots no podrán leer ni compartir esta ficha.' },
  { id: 'inform', title: 'Informar', icon: MessageCircle, help: 'Los bots vinculados podrán responder preguntas cuando el evento esté activo.' },
  { id: 'register', title: 'Informar e inscribir', icon: TicketCheck, help: 'Al activar el evento, los bots vinculados podrán inscribir a quien confirme. Se aplicarán las reglas de este evento.' },
] as const
const modes = [
  { value: 'legacy', label: 'Usar las fechas de Datos', description: 'Usa el inicio y el fin que ya guardaste.' },
  { value: 'single', label: 'Una fecha', description: 'La actividad comienza y termina el mismo día.' },
  { value: 'range', label: 'Intervalo continuo', description: 'Una inscripción cubre todo el intervalo.' },
  { value: 'choice', label: 'Turnos a elegir', description: 'Cada persona elige un solo turno.' },
  { value: 'series', label: 'Serie de sesiones', description: 'Una inscripción incluye todas las sesiones.' },
] as const
const modeOptions = modes.map(({ value, label }) => ({ value, label, leading: <CalendarDays className="h-4 w-4" /> }))
const wideGrid = 'grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,16rem),1fr))]'
const field = 'w-full min-w-0 min-h-11 rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-sm font-normal text-slate-900 placeholder:text-slate-400 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 disabled:bg-slate-50 disabled:text-slate-500'
const caption = 'mb-1.5 block text-sm font-medium text-slate-700'
const summary = 'flex min-h-12 cursor-pointer list-none items-center gap-2 text-sm font-semibold text-slate-800 [&::-webkit-details-marker]:hidden'
const calendarLabel = (key: string) => key.replaceAll('_', ' ').replaceAll('/', ' / ')

export default function EventBotEditor({ value, event, stages, disabled, dates, onChange }: {
  value: EventBotDraft
  event: EventConfigurationRecord
  stages: EventConfigurationStage[]
  disabled: boolean
  dates: ReturnType<typeof useOperationalDateFields>
  onChange: (value: EventBotDraft) => void
}) {
  const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const zoneOptions = useMemo(() => {
    const zones = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : []
    return Array.from(new Set([value.timezone, browserZone, 'America/Lima', 'UTC', ...zones])).map(zone => ({
      value: zone, label: calendarLabel(zone), leading: <Globe2 className="h-4 w-4" />,
    }))
  }, [browserZone, value.timezone])
  const stageOptions = useMemo(() => [
    { value: '', label: 'Automática', leading: <Layers3 className="h-4 w-4" /> },
    ...stages.map(stage => ({ value: stage.id, label: stage.name, leading: <CircleDot className="h-4 w-4" style={{ color: stage.color }} /> })),
  ], [stages])
  const [preview, setPreview] = useState(false)
  const [expandedStages, setExpandedStages] = useState(false)
  const invalidStage = Object.values(value.stage_map).some(id => !stages.some(stage => stage.id === id))
  const selected = value.enabled ? (value.registration_open ? 'register' : 'inform') : 'private'
  const sessions = visibleSessions(value)
  const multiple = value.schedule_mode === 'choice' || value.schedule_mode === 'series'
  const patch = (change: Partial<EventBotDraft>) => onChange({ ...value, ...change })
  const changeDate = (key: string, change: Partial<BotSessionDraft>) => patch({
    sessions: value.sessions.map(row => row.key === key ? { ...row, ...change } : row),
  })
  const removeDate = (key: string) => patch({ sessions: value.sessions.filter(row => row.key !== key) })
  const updateMode = (mode: string) => {
    if (dates.validate()) onChange(changeBotSchedule(syncBotDates(value, dates.value), mode as EventScheduleMode, event))
  }
  const changeStage = (status: EventBotState, stageId: string) => {
    const stage_map = { ...value.stage_map }
    if (stageId) stage_map[status] = stageId
    else delete stage_map[status]
    patch({ stage_map })
  }
  return (
    <div>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-x-2">
        <h3 id="event-bot-permissions" className="text-sm font-semibold text-slate-900">{preview ? 'Información que podrá usar el bot' : '¿Qué pueden hacer los bots con este evento?'}</h3>
        <button type="button" aria-expanded={preview} className="inline-flex min-h-11 items-center gap-1.5 rounded-xl px-2 text-sm font-semibold text-emerald-700 hover:bg-emerald-50" onClick={() => {
          if (!preview && !dates.validate()) return
          setPreview(!preview)
        }}>
          {preview ? <ArrowLeft className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
          {preview ? 'Volver a la ficha' : 'Vista previa'}
        </button>
      </div>
      {preview && <EventBotPreview event={event} value={syncBotDates(value, dates.value)} />}
      <div className="space-y-5" hidden={preview}>
      <fieldset disabled={disabled} aria-labelledby="event-bot-permissions">
        <div className="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,10.75rem),1fr))]">
          {permissions.map(item => (
            <label key={item.id} className={'relative flex min-h-12 cursor-pointer items-center gap-2 rounded-xl border px-3 py-2 text-sm font-semibold transition-colors focus-within:ring-2 focus-within:ring-emerald-500 motion-reduce:transition-none ' + (item.id === selected ? 'border-emerald-500 bg-emerald-50 text-emerald-800' : 'border-slate-200 text-slate-600 hover:bg-slate-50')}>
              <input className="sr-only" type="radio" name="event-bot-permission" value={item.id} checked={selected === item.id} onChange={() => patch({ enabled: item.id !== 'private', registration_open: item.id === 'register' })} />
              <item.icon aria-hidden className="h-4 w-4 shrink-0" />
              {item.title}
              {item.id === selected && <Check aria-hidden className="ml-auto h-4 w-4 shrink-0" />}
            </label>
          ))}
        </div>
        <p aria-live="polite" className="mt-2 text-xs leading-5 text-slate-600">
          {permissions.find(option => option.id === selected)?.help}
          {value.enabled && ' Elige qué bots pueden usarlo en Bots → Eventos.'}
        </p>
      </fieldset>

      <section className="space-y-3 border-t border-slate-100 pt-4" aria-label="Fechas y cupos">
        <div>
          <h3 className="text-sm font-semibold text-slate-900">Fechas y cupos</h3>
          <p className="mt-1 text-xs leading-5 text-slate-500">Estos horarios aparecen en las respuestas del bot. Las fechas internas se conservan en Datos.</p>
        </div>
        <div className={wideGrid}>
          <div>
            <span className={caption}>Modalidad de inscripción</span>
            <TaskSelectPicker label="Modalidad de inscripción" value={value.schedule_mode} disabled={disabled} onChange={updateMode} options={modeOptions} />
          </div>
          <div>
            <span className={caption}>Zona horaria que usará el bot</span>
            <TaskSelectPicker label="Zona horaria del bot" value={value.timezone} disabled={disabled} onChange={timezone => patch({ timezone })} options={zoneOptions} searchable />
          </div>
        </div>
        {value.schedule_mode === 'legacy' ? (
          <div className="flex items-start gap-2 rounded-xl bg-slate-50 px-3 py-3 text-sm text-slate-700">
            <Clock3 aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-slate-400" />
            <div>
              {eventScheduleText(event.event_date, event.event_end, value.timezone)}
              {!event.event_date && selected === 'register' && <p className="mt-1 text-xs text-amber-800">Guarda el inicio en Datos o elige otra modalidad para inscribir.</p>}
            </div>
          </div>
        ) : (
          <p className="text-xs leading-5 text-slate-600">
            {modes.find(option => option.value === value.schedule_mode)?.description} Escribe las horas en tu zona local ({calendarLabel(browserZone)}). Deja los cupos en blanco si no hay límite.
          </p>
        )}
        {sessions.map((row, index) => (
          <fieldset key={row.key} className="min-w-0 space-y-3 rounded-2xl border border-slate-200 p-3.5" disabled={disabled}>
            <legend className="sr-only">Fecha {index + 1}</legend>
            <div className="flex flex-wrap items-end gap-2">
              <label className="min-w-0 flex-[2_1_10rem]">
                <span className={caption}>{value.schedule_mode === 'choice' ? 'Turno' : 'Fecha'} {index + 1} · Nombre opcional</span>
                <input className={field} maxLength={100} value={row.label} placeholder="Ej. Grupo de la mañana" onChange={e => changeDate(row.key, { label: e.target.value })} />
              </label>
              <label className="min-w-0 flex-[1_1_6rem]">
                <span className={caption}>Cupos</span>
                <input className={field} aria-label={'Cupos de fecha ' + (index + 1)} value={row.capacity} inputMode="numeric" maxLength={7} placeholder="Sin límite" onChange={e => changeDate(row.key, { capacity: e.target.value })} />
              </label>
              {multiple && sessions.length > 2 && <button type="button" aria-label={'Quitar fecha ' + (index + 1)} className="flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 hover:bg-rose-50 hover:text-rose-700" onClick={() => removeDate(row.key)}><Trash2 className="h-4 w-4" /></button>}
            </div>
            <div className={wideGrid}>
              <div>
                <span className={caption}>Inicio</span>
                <OperationalDatePicker mode="datetime" label={'Inicio de fecha ' + (index + 1)} showQuickValues={false} value={row.start} onChange={start => changeDate(row.key, { start })} onDraftStateChange={dates.track(row.key + '-start')} disabled={disabled} />
              </div>
              <div>
                <span className={caption}>Fin{value.schedule_mode !== 'range' && ' opcional'}</span>
                <OperationalDatePicker mode="datetime" label={'Fin de fecha ' + (index + 1)} showQuickValues={false} value={row.end} min={row.start.slice(0, 10)} onChange={end => changeDate(row.key, { end })} onDraftStateChange={dates.track(row.key + '-end')} disabled={disabled} />
              </div>
            </div>
            {browserZone !== value.timezone && row.start && <p className="break-words text-xs text-emerald-800">El bot mostrará {eventScheduleText(row.start, row.end, value.timezone)} ({calendarLabel(value.timezone)}).</p>}
          </fieldset>
        ))}
        {multiple && sessions.length < 100 && <button type="button" disabled={disabled} className="flex min-h-11 items-center gap-2 rounded-xl px-3 text-sm font-semibold text-emerald-700 hover:bg-emerald-50 disabled:opacity-40" onClick={() => patch({ sessions: [...value.sessions, botSessionDraft()] })}><Plus className="h-4 w-4" />Añadir {value.schedule_mode === 'choice' ? 'turno' : 'sesión'}</button>}
        {sessions.length < value.sessions.length && <p className="text-xs leading-5 text-amber-800">Al guardar, se conservarán solo las fechas de la modalidad elegida. Puedes volver a la anterior antes de guardar.</p>}
      </section>

      <section className="space-y-3 border-t border-slate-100 pt-4" aria-label="Información para compartir">
        <div>
          <h3 className="text-sm font-semibold text-slate-900">Información para compartir</h3>
          <p className="mt-1 text-xs leading-5 text-slate-500">El bot podrá compartir el nombre del evento, la agenda y lo que escribas aquí. Evita datos privados.</p>
        </div>
        <label className="block">
          <span className={caption}>Descripción pública</span>
          <textarea className={field + ' block resize-y'} disabled={disabled} value={value.description} rows={4} maxLength={8000} placeholder="De qué trata, para quién es y qué incluye la inscripción" onChange={e => patch({ description: e.target.value })} />
        </label>
        <div className={wideGrid}>
          <label>
            <span className={caption}>Lugar o enlace público</span>
            <input className={field} disabled={disabled} value={value.location} maxLength={500} placeholder="Dirección o enlace de acceso" onChange={e => patch({ location: e.target.value })} />
          </label>
          <label>
            <span className={caption}>Precio</span>
            <input className={field} disabled={disabled} value={value.price} maxLength={250} placeholder="Ej. Gratis o S/ 40 por persona" onChange={e => patch({ price: e.target.value })} />
          </label>
        </div>
        <div>
          <label className={caption} htmlFor="event-bot-cover">Enlace público de la imagen</label>
          <div className="flex items-center gap-2">
            <ImageIcon aria-hidden className="h-5 w-5 shrink-0 text-slate-400" />
            <input id="event-bot-cover" className={field} type="url" disabled={disabled} value={value.image_url} maxLength={2000} placeholder="https://ejemplo.com/afiche.jpg" onChange={e => patch({ image_url: e.target.value })} />
            {isPublicImageURL(value.image_url) && <a href={value.image_url.trim()} className="inline-flex min-h-11 shrink-0 items-center gap-1 rounded-xl px-2 text-xs font-semibold text-emerald-700 hover:bg-emerald-50" rel="noopener noreferrer" target="_blank" aria-label="Ver imagen en otra pestaña">Ver<ExternalLink className="h-4 w-4" /></a>}
          </div>
          <p className="mt-1 text-xs leading-5 text-slate-500">Usa un enlace HTTPS sin parámetros ni claves de acceso.</p>
        </div>
        <label className="block">
          <span className={caption}>Requisitos</span>
          <textarea className={field + ' block resize-y'} disabled={disabled} value={value.requirements} maxLength={2000} rows={2} placeholder="Qué llevar o preparar" onChange={e => patch({ requirements: e.target.value })} />
        </label>
        <label className="block">
          <span className={caption}>Preguntas frecuentes y respuestas</span>
          <textarea className={field + ' block resize-y'} disabled={disabled} value={value.faq} maxLength={4000} rows={3} placeholder="¿Incluye materiales? Sí, entregamos un kit al llegar." onChange={e => patch({ faq: e.target.value })} />
        </label>
      </section>

      <details className="group border-t border-slate-100" open={expandedStages || invalidStage} onToggle={e => setExpandedStages(e.currentTarget.open)}>
        <summary className={summary}><Layers3 className="h-4 w-4 text-slate-500" />Etapas del tablero<ChevronDown className="ml-auto h-4 w-4 text-slate-400 group-open:rotate-180" /></summary>
        <p className="mb-3 text-xs leading-5 text-slate-600">Elige en qué columna aparece cada respuesta. En modo automático, las consultas se agrupan por estado y los inscritos conservan su etapa. Solo la confirmación reserva un cupo.</p>
        {invalidStage && <p className="mb-3 text-xs text-amber-800">Ha cambiado el tablero. Revisa las etapas eliminadas.</p>}
        <div className={wideGrid}>
          {Object.entries(eventBotStates).map(([key, label]) => (
            <div key={key}>
              <span className={caption}>{label}</span>
              <TaskSelectPicker label={'Etapa para ' + label} value={value.stage_map[key as EventBotState] || ''} options={stageOptions} disabled={disabled} placeholder="Etapa eliminada" searchable={stages.length > 6} onChange={next => changeStage(key as EventBotState, next)} />
            </div>
          ))}
        </div>
      </details>
      </div>
    </div>
  )
}
