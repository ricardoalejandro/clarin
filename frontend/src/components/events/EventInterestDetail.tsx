'use client'

import { useEffect, useState } from 'react'
import { CalendarClock, ChevronRight, CircleDot, ExternalLink, Hand, Loader2, Play, ShieldAlert, TicketCheck } from 'lucide-react'
import { api } from '@/lib/api'
import { TaskSelectPicker } from '@/components/task-work/TaskSelectPicker'
import { eventBotStates, eventScheduleText, type EventBotInterest, type EventBotProfile, type EventBotState } from './eventBotProfile'
import { selectedDates } from './EventBotInterests'
import { InterestStatus, interestTime } from './EventInterestCard'
import EventConfigurationConfirm from './EventConfigurationConfirm'
import type { EventConfigurationRecord } from './eventConfiguration'
import type { EventInterestBoard, InterestMutation } from './useEventInterestBoard'

type Props = {
  event: EventConfigurationRecord
  board: EventInterestBoard
  row: EventBotInterest
  stages: { id: string; name: string; color: string }[]
  readOnly: boolean
  onParticipant: (id: string) => void
}
const button = 'inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl px-3 text-xs font-semibold disabled:cursor-not-allowed disabled:opacity-45'
const secondary = button + ' border border-slate-200 bg-white text-slate-700 hover:bg-slate-50'
const primary = button + ' bg-emerald-700 text-white hover:bg-emerald-800'
const stateOptions = Object.entries(eventBotStates).filter(([key]) => key !== 'confirmed').map(([value, label]) => ({ value, label }))
const confirmations = {
  takeover: { title: 'Tomar el control del chat', text: 'La IA quedará en pausa para esta conversación. Podrás responder en el chat.', button: 'Tomar control' },
  resume: { title: 'Reanudar la atención con IA', text: 'El bot podrá responder a los siguientes mensajes si está activo.', button: 'Reanudar IA' },
  review: { title: 'Marcar para revisión', text: 'La IA quedará en pausa y el equipo verá la alerta en la tarjeta. El contacto y su historial se conservarán.', button: 'Marcar para revisión' },
  confirm: { title: 'Confirmar inscripción', text: 'Hazlo solo si la persona confirmó explícitamente su asistencia. Se aplicarán las reglas del evento y se reservará su cupo.', button: 'Confirmar inscripción' },
} as const

export default function EventInterestDetail({ row, event, board, stages, readOnly, onParticipant }: Props) {
  const [profile, setProfile] = useState<EventBotProfile>()
  const [profileError, setProfileError] = useState(false)
  const [session, setSession] = useState('')
  const [decision, setDecision] = useState<keyof typeof confirmations>()
  const [registering, setRegistering] = useState(false)
  const { revision, changing, change, reload, actionError } = board
  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    setProfileError(false)
    void api<{ success: boolean; profile: EventBotProfile }>('/api/events/' + encodeURIComponent(event.id) + '/bot-profile', { signal }).then(result => {
      if (signal.aborted) return
      if (!result.success || !result.data?.success || !result.data.profile) throw new Error()
      setProfile(result.data.profile)
    }).catch(() => { if (!signal.aborted) { setProfileError(true); setProfile(undefined) } })
    return () => controller.abort()
  }, [event.id, revision])
  useEffect(() => {
    setSession('')
    setDecision(undefined)
    setRegistering(false)
  }, [row.contact_id, row.updated_at, profile?.revision])

  const pending = Boolean(changing)
  const active = !readOnly && !pending
  const selected = profile && selectedDates(row, profile, event)
  const choice = profile?.schedule_mode === 'choice'
  const sessions = (profile?.sessions || []).map(s => ({
    value: s.id || '', label: [s.label, eventScheduleText(s.starts_at, s.ends_at, profile!.timezone)].filter(Boolean).join(' · '),
  }))
  const reservation = profile?.schedule_mode === 'legacy'
    ? [eventScheduleText(event.event_date, event.event_end, profile.timezone)]
    : sessions.filter(s => !choice || s.value === session).map(s => s.label)
  const canConfirm = row.can_confirm && row.status !== 'confirmed' && event.status === 'active'
  const mutation = (action: InterestMutation) => { if (active) void change(row, action) }
  const submit = () => {
    if (!decision || !active) return
    if (decision === 'confirm') {
      if (!canConfirm || !profile || !reservation.length) return
      mutation({ action: 'confirm', explicit_confirmation: true, expected_revision: profile.revision, ...(choice ? { session_id: session } : {}) })
    } else mutation({ action: decision })
    setDecision(undefined)
  }

  return <section aria-label="Atención por WhatsApp" className="space-y-3 border-b border-slate-200 bg-white p-3 text-sm text-slate-700 sm:p-4">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <InterestStatus row={row} />
      <time className="text-xs text-slate-500" dateTime={row.updated_at}>Actualizado el {interestTime(row.updated_at)}</time>
    </div>
    <div className="space-y-2 rounded-2xl bg-slate-50 p-3">
      {row.summary && <div>
        <h3 className="mb-1 text-xs font-semibold text-slate-600">Resumen de la conversación</h3>
        <p className="whitespace-pre-wrap break-words leading-6 text-slate-900">{row.summary}</p>
      </div>}
      {row.next_action && <p className="flex items-start gap-1 text-sm font-semibold text-slate-800"><ChevronRight className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" /><span className="break-words">{row.next_action}</span></p>}
      {row.followup_at && !row.paused && <p className="flex items-center gap-1.5 text-xs text-emerald-800"><CalendarClock className="h-4 w-4" />Seguimiento programado · {interestTime(row.followup_at)}</p>}
      {selected && <p className="break-words text-xs font-semibold">{selected} · {profile.timezone}</p>}
      {!row.participant_id && <p className="text-xs leading-5 text-slate-600">Esta consulta no ocupa cupo. Cambiar de columna o de estado conserva la consulta sin inscribir a la persona.</p>}
      {row.participant_id && <button type="button" className={secondary} onClick={() => onParticipant(row.participant_id!)}>Ver participación<ChevronRight className="h-4 w-4" /></button>}
    </div>
    <div className="flex flex-wrap gap-2">
      {row.chat_id && <a className={primary} href={'/dashboard/chats?open=' + encodeURIComponent(row.chat_id)} target="_blank" rel="noopener noreferrer">Abrir chat<ExternalLink className="h-3.5 w-3.5" /></a>}
      {!readOnly && row.can_manage && (!row.paused || row.needs_review) && <button type="button" disabled={pending} className={secondary} onClick={() => setDecision('takeover')}><Hand className="h-4 w-4" />Tomar control</button>}
      {!readOnly && row.can_resume && row.paused && <button type="button" disabled={pending} className={secondary} onClick={() => setDecision('resume')}><Play className="h-4 w-4" />Reanudar IA</button>}
      {!readOnly && row.can_manage && !row.needs_review && <button type="button" disabled={pending} className={button + ' text-rose-700 hover:bg-rose-50'} onClick={() => setDecision('review')}><ShieldAlert className="h-4 w-4" />Marcar para revisión</button>}
    </div>
    {!readOnly && !row.participant_id && row.status !== 'confirmed' && <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,13rem),1fr))]">
      <div>
        <span className="mb-1 block text-xs font-semibold">Estado de la consulta</span>
        <TaskSelectPicker disabled={pending} label="Estado de la consulta" options={stateOptions} value={row.status} onChange={status => {
          if (status !== row.status) mutation({ action: 'status', status: status as Exclude<EventBotState, 'confirmed'> })
        }} />
      </div>
      <div>
        <span className="mb-1 block text-xs font-semibold">Columna del tablero</span>
        <TaskSelectPicker disabled={pending} label="Columna del tablero" searchable={stages.length > 6} value={row.stage_id || ''} options={[
          { value: '', label: 'Agrupar por estado' },
          ...stages.map(stage => ({ value: stage.id, label: stage.name, leading: <CircleDot className="h-4 w-4" style={{ color: stage.color }} /> })),
        ]} onChange={stage => {
          if (stage !== (row.stage_id || '')) mutation({ action: 'stage', stage_id: stage || null })
        }} />
      </div>
    </div>}
    {profileError && <p role="alert" className="text-xs text-amber-800">No se pudo leer la agenda. <button type="button" onClick={reload} className="font-semibold underline">Reintentar</button></p>}
    {active && canConfirm && profile && <div className="space-y-2 border-t border-slate-100 pt-3">
      {!registering ? <button type="button" className={secondary} onClick={() => setRegistering(true)}><TicketCheck className="h-4 w-4 text-emerald-700" />Inscribir con su autorización</button> : <>
        <p className="text-xs font-semibold text-slate-700">{choice ? 'Elige el turno que confirmó' : 'Horario de la inscripción'} · {profile.timezone}</p>
        {choice ? <TaskSelectPicker label="Turno confirmado" searchable={sessions.length > 6} value={session} options={sessions} onChange={setSession} placeholder="Selecciona un turno" />
          : reservation.map((text, i) => <p key={i} className="break-words text-xs">{text}</p>)}
        <div className="flex flex-wrap gap-2">
          <button type="button" className={primary} disabled={!reservation.length} onClick={() => setDecision('confirm')}>Revisar inscripción</button>
          <button type="button" className={secondary} onClick={() => setRegistering(false)}>Cancelar</button>
        </div>
      </>}
    </div>}
    {pending && <p role="status" className="flex items-center gap-2 text-xs text-slate-600"><Loader2 className="h-4 w-4 motion-safe:animate-spin" />Actualizando la atención…</p>}
    {actionError && <p role="alert" className="rounded-xl bg-rose-50 p-3 text-sm text-rose-800">{actionError}</p>}
    {decision && active && <EventConfigurationConfirm title={confirmations[decision].title} confirmLabel={confirmations[decision].button} onCancel={() => setDecision(undefined)} onConfirm={submit}>
      <p className="mb-2 break-words font-semibold text-slate-900">{row.name} · {event.name}</p>
      <p>{confirmations[decision].text}</p>
      {decision === 'confirm' && <div className="mt-2 rounded-xl bg-slate-50 p-3">
        <p className="font-semibold">{profile?.timezone}</p>
        {reservation.map((text, index) => <p className="break-words" key={index}>{text}</p>)}
      </div>}
    </EventConfigurationConfirm>}
  </section>
}
