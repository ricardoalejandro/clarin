import { eventDateTimePayload, eventLocalDateTime } from '@/app/dashboard/events/eventForm'
import type { EventConfigurationRecord, EventConfigurationStage } from './eventConfiguration'

export const eventBotStates = {
  interested: 'Interesado',
  evaluating: 'Evaluando',
  registering: 'Inscripción en curso',
  confirmed: 'Confirmado',
  declined: 'No interesado',
}
export type EventBotState = keyof typeof eventBotStates
export type EventScheduleMode = 'legacy' | 'single' | 'range' | 'choice' | 'series'
export type EventBotSession = {
  id?: string
  label: string
  starts_at: string
  ends_at?: string | null
  capacity: number
}
export type EventBotProfile = {
  revision: number
  enabled: boolean
  registration_open: boolean
  description: string
  location: string
  price: string
  requirements: string
  faq: string
  image_url: string
  timezone: string
  schedule_mode: EventScheduleMode
  sessions: EventBotSession[]
  stage_map: Partial<Record<EventBotState, string>>
}
export type EventBotInterest = {
  contact_id: string
  name: string
  status: EventBotState
  participant_id?: string
  phone?: string
  stage_id?: string | null
  needs_review?: boolean
  paused?: boolean
  summary?: string
  next_action?: string
  followup_at?: string
  chat_id?: string
  can_manage?: boolean
  can_resume?: boolean
  can_confirm?: boolean
  session_ids: string[]
  updated_at: string
}
export type BotSessionDraft = {
  key: string
  id?: string
  label: string
  start: string
  end: string
  capacity: string
}
export type EventBotDraft = Omit<EventBotProfile, 'sessions'> & { sessions: BotSessionDraft[] }

export function botSessionDraft(session?: EventBotSession): BotSessionDraft {
  return {
    key: session?.id || crypto.randomUUID(),
    id: session?.id,
    start: eventLocalDateTime(session?.starts_at),
    end: eventLocalDateTime(session?.ends_at),
    label: session?.label || '',
    capacity: session?.capacity ? String(session.capacity) : '',
  }
}

export function botProfileDraft(profile: EventBotProfile): EventBotDraft {
  if (!profile || !Number.isInteger(profile.revision) || !['legacy', 'single', 'range', 'choice', 'series'].includes(profile.schedule_mode)) {
    throw new Error('No se pudo leer la ficha. Vuelve a cargarla.')
  }
  return {
    revision: profile.revision,
    enabled: Boolean(profile.enabled),
    registration_open: Boolean(profile.registration_open),
    description: profile.description || '',
    location: profile.location || '',
    price: profile.price || '',
    requirements: profile.requirements || '',
    faq: profile.faq || '',
    image_url: profile.image_url || '',
    timezone: profile.timezone || 'America/Lima',
    schedule_mode: profile.schedule_mode,
    stage_map: { ...profile.stage_map },
    sessions: (profile.sessions || []).map(botSessionDraft),
  }
}

export function visibleSessions(draft: EventBotDraft) {
  if (draft.schedule_mode === 'legacy') return []
  if (draft.schedule_mode === 'single' || draft.schedule_mode === 'range') return draft.sessions.slice(0, 1)
  return draft.sessions
}

// Temporarily hidden dates survive mode changes up to the next explicit save.
export function changeBotSchedule(draft: EventBotDraft, mode: EventScheduleMode, event: EventConfigurationRecord): EventBotDraft {
  const sessions = [...draft.sessions]
  if (!sessions.length && mode !== 'legacy') {
    sessions.push(botSessionDraft({ starts_at: event.event_date || '', ends_at: event.event_end, label: '', capacity: 0 }))
  }
  if ((mode === 'choice' || mode === 'series') && sessions.length === 1) sessions.push(botSessionDraft())
  return { ...draft, schedule_mode: mode, sessions }
}

export function syncBotDates(draft: EventBotDraft, value: (key: string, original: string) => string): EventBotDraft {
  return {
    ...draft,
    sessions: draft.sessions.map(session => ({
      ...session,
      start: value(session.key + '-start', session.start),
      end: value(session.key + '-end', session.end),
    })),
  }
}

export function isPublicImageURL(url: string) {
  try {
    const parsed = new URL(url.trim())
    const hostname = parsed.hostname.replace(/\.$/, '')
    return parsed.protocol === 'https:' && !parsed.port && !parsed.username && !parsed.password &&
      !/[?#\\\s]/.test(url.trim()) && hostname.includes('.') && !/\.(?:\d+|internal|localhost|local|lan|home|invalid|onion)$/.test(hostname)
  } catch { return false }
}

export function eventScheduleText(start: string | undefined | null, end: string | undefined | null, timezone: string) {
  if (!start || !Number.isFinite(Date.parse(start))) return 'Fecha por definir'
  const from = new Date(start)
  const to = end ? new Date(end) : null
  const format = new Intl.DateTimeFormat('es-PE', { timeZone: timezone, day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
  if (!to || !Number.isFinite(to.valueOf())) return format.format(from)
  return to > from && format.formatRange ? format.formatRange(from, to) : format.format(from) + ' – ' + format.format(to)
}

export function botProfilePayload(draft: EventBotDraft, original: EventBotProfile, event: EventConfigurationRecord, stages: EventConfigurationStage[]): EventBotProfile {
  if (draft.enabled && !draft.description.trim()) throw new Error('Incluye una descripción pública para que el bot pueda responder.')
  if (draft.image_url.trim() && !isPublicImageURL(draft.image_url)) throw new Error('Usa un enlace HTTPS público para la imagen, sin credenciales, parámetros ni fragmentos.')
  if (draft.enabled && draft.registration_open && draft.schedule_mode === 'legacy' && !event.event_date) {
    throw new Error('Para abrir inscripciones, guarda el inicio en Datos o agrega fechas aquí.')
  }
  if (draft.enabled && Object.values(draft.stage_map).some(id => !stages.some(stage => stage.id === id))) {
    throw new Error('Una etapa ya no existe. Revisa la asignación de etapas del tablero.')
  }
  const day = new Intl.DateTimeFormat('es-PE', { timeZone: draft.timezone, year: 'numeric', month: 'numeric', day: 'numeric' })
  const sessions = visibleSessions(draft).map((row, index) => {
    const saved = original.sessions?.find(session => session.id && session.id === row.id)
    const starts_at = eventDateTimePayload(row.start, saved?.starts_at)
    const ends_at = eventDateTimePayload(row.end, saved?.ends_at)
    const label = 'Fecha ' + (index + 1)
    if (!starts_at) throw new Error(label + ' · Completa el inicio y la hora.')
    if (draft.schedule_mode === 'range' && !ends_at) throw new Error('El intervalo necesita una fecha y hora de fin.')
    if (ends_at && Date.parse(ends_at) <= Date.parse(starts_at)) throw new Error(label + ' · El fin debe ser posterior al inicio.')
    if (ends_at && draft.schedule_mode === 'single' && day.format(new Date(starts_at)) !== day.format(new Date(ends_at))) {
      throw new Error('Si el evento termina otro día, elige «Intervalo continuo».')
    }
    if (!/^\d*$/.test(row.capacity) || Number(row.capacity) > 1_000_000) throw new Error(label + ' · Usa un número entero de 0 a 1 000 000 para los cupos.')
    return { ...(row.id ? { id: row.id } : {}), label: row.label.trim(), starts_at, ends_at, capacity: Number(row.capacity) }
  })
  const ordered = [...sessions].sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at))
  for (let i = 1; i < ordered.length; i++) {
    const previous = ordered[i - 1], current = ordered[i]
    if (Date.parse(current.starts_at) === Date.parse(previous.starts_at)) throw new Error('Dos fechas tienen el mismo inicio. Revisa los horarios.')
    if (draft.schedule_mode === 'series' && previous.ends_at && Date.parse(previous.ends_at) > Date.parse(current.starts_at)) throw new Error('Las sesiones de una serie no pueden superponerse.')
  }
  return {
    ...draft, sessions,
    description: draft.description.trim(), location: draft.location.trim(), price: draft.price.trim(),
    requirements: draft.requirements.trim(), faq: draft.faq.trim(), image_url: draft.image_url.trim(),
  }
}
