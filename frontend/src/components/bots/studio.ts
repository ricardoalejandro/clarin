export type Tone = 'cercano' | 'formal' | 'directo'
export type EventGrant = { event_id: string; can_register: boolean }
export type BotPersonality = {
  avatar: string
  length: string
  emoji: string
  topics: string
  history: boolean
}
export type BotConfig = {
  id?: string
  account_id: string
  device_id: string
  device_ids: string[]
  knowledge_ids: string[]
  personality: BotPersonality
  enabled: boolean
  name: string
  instructions: string
  tone: Tone
  followup_minutes: number
  followup_start: number
  followup_end: number
  timezone: string
  followup_message: string
  events: EventGrant[]
  updated_at?: string
}
export type BotLine = { id: string; name: string; phone: string; provider: string; ready: boolean; bot_id?: string }
export type StudioData = { bots: BotConfig[]; lines: BotLine[]; account_id: string }
export type EventChoice = {
  id: string; name: string; status: string; enabled: boolean; registration_open: boolean
  schedule_mode: 'legacy' | 'single' | 'choice' | 'series' | 'range'; timezone: string; date?: string
  session_count: number
}
export const noLine = '00000000-0000-0000-0000-000000000000'
export const base = '/api/bots/ai'
export const field = 'block w-full min-w-0 min-h-11 rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-sm font-normal text-slate-900 shadow-sm transition placeholder:text-slate-400 focus:border-emerald-600 focus:outline-none focus:ring-4 focus:ring-emerald-500/10 disabled:bg-slate-50'
export const button = 'inline-flex min-h-11 items-center justify-center gap-2 rounded-xl px-3 text-sm font-semibold transition-colors focus-visible:outline-offset-2 focus-visible:outline-emerald-700 disabled:cursor-not-allowed disabled:opacity-50'
export const primary = button + ' bg-emerald-700 text-white shadow-sm hover:bg-emerald-800'
export const secondary = button + ' border border-slate-200 bg-white text-slate-700 shadow-sm hover:bg-slate-50'
export const ghost = button + ' text-slate-600 hover:bg-slate-100'
export const label = 'block min-w-0 space-y-2 text-sm font-semibold text-slate-800'
export const subtitle = 'text-[13px] font-normal leading-5 text-slate-500'

export function newBot(account_id: string): BotConfig {
  return {
    account_id, name: 'Atención de eventos', tone: 'cercano', enabled: false, device_id: noLine, device_ids: [], knowledge_ids: [],
    personality: { avatar: 'bot', length: 'balanced', emoji: 'few', topics: '', history: false },
    instructions: 'Ayuda a las personas a elegir un evento según sus intereses. Explica los horarios y el costo. Si falta información, ofrece atención del equipo.',
    followup_minutes: 0, followup_start: 9, followup_end: 19, timezone: 'America/Lima',
    followup_message: '¡Hola! ¿Te quedó alguna duda sobre el evento? Puedo ayudarte a elegir una fecha.', events: [],
  }
}

export function lineName(line: BotLine) {
  return [line.name, line.phone].filter(Boolean).join(' · ') || 'Línea sin nombre'
}
export function formError(b: BotConfig) {
  if (!b.name.trim()) return 'Escribe un nombre para el bot.'
  if (b.followup_minutes && !b.followup_message.trim()) return 'Escribe el mensaje de seguimiento.'
  if (b.followup_start >= b.followup_end) return 'El horario de seguimiento debe terminar después de la hora de inicio.'
  return ''
}
export function grantChange(grants: EventGrant[], id: string, value: boolean | null) {
  const result = grants.filter(item => item.event_id !== id)
  if (value !== null) result.push({ event_id: id, can_register: value })
  return result.sort((a, b) => a.event_id.localeCompare(b.event_id))
}
export function eventWhen(event: EventChoice) {
  if (event.schedule_mode === 'choice') return event.session_count + ' turnos para elegir'
  if (event.schedule_mode === 'series') return event.session_count + ' sesiones incluidas'
  if (!event.date) return 'Sin fecha'
  const date = new Date(event.date)
  if (!Number.isFinite(date.getTime())) return 'Fecha por revisar'
  const options: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric', timeZone: event.timezone }
  return (event.schedule_mode === 'range' ? 'Desde el ' : '') + date.toLocaleDateString('es-PE', options)
}
export function canOffer(event: EventChoice) {
  return event.status === 'active' && event.enabled
}
export function getBotState(b: BotConfig, ready: boolean) {
  if (!b.id) return 'Borrador'
  if (!b.enabled) return 'En pausa'
  return ready ? 'Activo' : 'Revisar conexión'
}
export function changed(b: BotConfig, saved: BotConfig) {
  return JSON.stringify(b) !== JSON.stringify(saved)
}
export function stageOptions(e: EventChoice) {
  if (e.status === 'draft') return 'Borrador'
  if (e.status !== 'active') return 'Cerrado'
  if (!e.enabled) return 'Privado'
  return e.registration_open ? 'Inscripción abierta' : 'Solo consultas'
}

export function cloneBot(source: BotConfig) {
  return {
    ...newBot(source.account_id), name: (source.name.slice(0, 70) + ' · Copia'),
    instructions: source.instructions, tone: source.tone, personality: { ...source.personality },
    knowledge_ids: [...source.knowledge_ids], events: source.events.map(e => ({ ...e })),
    followup_message: source.followup_message, followup_start: source.followup_start,
    followup_end: source.followup_end, timezone: source.timezone,
  }
}

export function botLines(bot: BotConfig, lines: BotLine[]) {
  return lines.filter(l => bot.device_ids.includes(l.id))
}

export function linesReady(bot: BotConfig, lines: BotLine[]) {
  const chosen = botLines(bot, lines)
  return chosen.length > 0 && chosen.length === bot.device_ids.length && chosen.every(l => l.ready && l.provider === 'whatsapp_web' && (!l.bot_id || l.bot_id === bot.id))
}
