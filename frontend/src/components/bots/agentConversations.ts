import { followLabels, type Follow } from './followUp'
import type { AccessInterruption } from './useBotWorkspace'

export const attentionFilters = [
  ['', 'Todas'],
  ['automatic', 'Agente'],
  ['suggestion', 'Sugerencia'],
  ['team', 'Equipo'],
  ['review', 'Revisión'],
  ['excluded', 'Excluidas'],
] as const
export const followFilters = [
  ['follow', 'Todos los seguimientos'],
  ['scheduled', 'Programados'],
  ['interested', 'Pendientes'],
  ['silent', 'Sin respuesta'],
] as const
export type AttentionFilter = (typeof attentionFilters)[number][0] | (typeof followFilters)[number][0]
export type Cursor = { id: string; last_at: string | null }
export type AccessFailure = (
  response: { status?: number; accessInterrupted?: boolean; error?: string },
  attempt: AccessInterruption
) => boolean

export const attentionLabels = {
  automatic: 'Agente',
  paused: 'Equipo',
  human: 'Equipo',
  handoff: 'Equipo',
  pending: 'En revisión',
  protected: 'Protegida',
  excluded: 'Excluida',
} as const
export type Conversation = {
  id: string
  name: string
  phone: string
  private_jid?: string
  state: keyof typeof attentionLabels
  version: string
  last_at?: string | null
  reply_fallback?: 'model' | 'image' | 'limit'
  handoff_reason?: string
  handoff_status?: string
  confirmation_expires_at?: string
  changed_at?: string
  pause_until?: string
  processing?: boolean
  suggestions?: boolean
  follows?: Follow[]
}
export type ConversationPage = {
  account_id: string
  publication_id: string
  conversations: Conversation[]
  next_cursor?: Cursor | null
  server_time?: string
}

export function validConversationPage(
  data: ConversationPage | undefined,
  account: string,
  publication: string
): data is ConversationPage {
  const stamp = (date?: string | null) =>
    date == null || (typeof date === 'string' && Number.isFinite(Date.parse(date)))
  const id = (value: string) => typeof value === 'string' && /^[a-z0-9-]{1,64}$/i.test(value)
  return (
    data?.account_id === account &&
    data.publication_id === publication &&
    Array.isArray(data.conversations) &&
    data.conversations.length <= 25 &&
    stamp(data.server_time) &&
    (!data.next_cursor || (id(data.next_cursor.id) && stamp(data.next_cursor.last_at))) &&
    data.conversations.every(
      (row) =>
        row &&
        typeof row.name === 'string' &&
        id(row.id) &&
        typeof row.phone === 'string' &&
        (row.phone === ''
          ? typeof row.private_jid === 'string' && /^[1-9]\d{0,31}@lid$/.test(row.private_jid)
          : !row.private_jid && /^[1-9]\d{6,14}$/.test(row.phone)) &&
        typeof row.version === 'string' &&
        /^[a-f0-9]{64}$/.test(row.version) &&
        Object.hasOwn(attentionLabels, row.state) &&
        stamp(row.last_at) &&
        stamp(row.pause_until) &&
        stamp(row.changed_at) &&
        stamp(row.confirmation_expires_at) &&
        (row.suggestions === undefined || typeof row.suggestions === 'boolean') &&
        (!row.follows ||
          (Array.isArray(row.follows) &&
            row.follows.every(
              (f) =>
                f &&
                id(f.id) &&
                id(f.version) &&
                typeof f.title === 'string' &&
                typeof f.reason === 'string' &&
                Object.hasOwn(followLabels, f.status) &&
                stamp(f.due_at) &&
                stamp(f.expires_at) &&
                Number.isInteger(f.attempts) &&
                Array.isArray(f.timeline) &&
                f.timeline.every((e) => e && typeof e.event === 'string' && stamp(e.at))
            )))
    )
  )
}

export function canResumeConversation(state: Conversation['state']) {
  return state === 'human' || state === 'handoff' || state === 'paused'
}

export function conversationReason(row: Conversation) {
  if (row.suggestions && row.state === 'automatic') return 'El equipo revisa cada respuesta antes de enviar.'
  switch (row.state) {
    case 'paused':
      return 'Pausa manual hasta que reanudes'
    case 'human':
      return 'Respondió una persona del equipo'
    case 'excluded':
      return 'El agente no atiende este número'
    case 'pending':
      return 'Envío pendiente de confirmación'
    case 'protected':
      return row.handoff_reason === 'opt_out'
        ? 'El cliente pidió la baja'
        : row.handoff_status === 'uncertain'
          ? 'Envío sin confirmar. Revisa el chat.'
          : 'Pausa de seguridad. Revisa el chat.'
    case 'automatic':
      if (row.handoff_status === 'confirming') return 'Espera que el cliente confirme el pase'
      if (row.handoff_status === 'declined') return 'El cliente prefirió seguir con el agente'
      if (row.handoff_status === 'expired') return 'Venció la solicitud de atención humana'
      if (row.handoff_status === 'failed') return 'No se pudo enviar la solicitud de confirmación'
      return row.processing ? 'Preparando una respuesta' : 'Atención automática activa'
    case 'handoff':
      switch (row.handoff_reason) {
        case 'requested':
          return 'El cliente pidió hablar con una persona'
        case 'accepted':
          return 'El cliente aceptó el pase al equipo'
        case 'loop':
          return 'El agente detectó respuestas repetidas'
        case 'policy':
          return 'La consulta superó los límites del agente'
        case 'unsafe':
          return 'El agente detectó un riesgo de seguridad'
        default:
          return 'Conversación derivada al equipo'
      }
  }
}

export function noticeText(row: Conversation) {
  if (row.state !== 'handoff') return ''
  switch (row.handoff_status) {
    case 'notified':
      return 'Aviso enviado'
    case 'failed':
      return 'Falló el aviso al cliente'
    case 'silent':
      return 'Sin aviso al cliente'
    case 'uncertain':
      return 'Aviso sin confirmar'
    default:
      return ''
  }
}

const zone = 'America/Lima'
const day = new Intl.DateTimeFormat('sv-SE', { timeZone: zone })
const date = new Intl.DateTimeFormat('es-PE', { timeZone: zone, day: 'numeric', month: 'short' })
const clock = new Intl.DateTimeFormat('es-PE', {
  timeZone: zone,
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
})
const dayMs = 86400000

export function conversationTime(value: string, now: number) {
  const stamp = Date.parse(value)
  const calendar = day.format(stamp)
  const when =
    calendar === day.format(now)
      ? 'hoy'
      : calendar === day.format(now - dayMs)
        ? 'ayer'
        : calendar === day.format(now + dayMs)
          ? 'mañana'
          : date.format(stamp)
  return when + ', ' + clock.format(stamp)
}

export function deadline(row: Conversation) {
  return row.pause_until || (row.handoff_status === 'confirming' ? row.confirmation_expires_at : undefined)
}
