export type FollowPolicy = {
  enabled: boolean
  first: number
  second: number
  third: number
  start: number
  end: number
  days: number
  instructions: string
}

export const initialFollow: FollowPolicy = {
  enabled: false,
  first: 3,
  second: 20,
  third: 0,
  start: 9,
  end: 20,
  days: 127,
  instructions: '',
}

export function followIssue(p?: FollowPolicy) {
  if (p === undefined) return ''
  if (
    !p ||
    typeof p.enabled !== 'boolean' ||
    typeof p.instructions !== 'string' ||
    Array.from(p.instructions).length > 600
  )
    return 'Revisa las indicaciones del seguimiento.'
  if (![p.start, p.end, p.days, p.first, p.second, p.third].every(Number.isInteger))
    return 'Usa horas enteras.'
  if (p.days < 1 || p.days > 127) return 'Elige al menos un día de atención.'
  if (p.start < 0 || p.end > 24 || p.start >= p.end) return 'El cierre debe ser posterior al inicio.'
  if (
    p.first < 1 ||
    p.first > 167 ||
    p.second < 0 ||
    p.second > 167 ||
    p.third < 0 ||
    p.third > 167 ||
    (p.second && p.second <= p.first) ||
    (p.third && (!p.second || p.third <= p.second))
  )
    return 'Elige horas crecientes desde el último mensaje, entre 1 y 167.'
  return ''
}

export function sameFollow(a?: FollowPolicy, b?: FollowPolicy) {
  if (!a || !b) return a === b
  return (Object.keys(initialFollow) as (keyof FollowPolicy)[]).every((key) => a[key] === b[key])
}

export const followLabels = {
  waiting: 'Por decidir',
  incomplete: 'Faltan datos',
  accepted: 'Interés confirmado',
  declined: 'Sin interés',
  other: 'Otra actividad',
  closed: 'Cerrado',
  unanswered: 'Sin respuesta',
} as const

export const followReason: Record<string, string> = {
  resolved: 'Sin envíos pendientes',
  changed: 'Se detuvo por un cambio en el chat',
  checking: 'El agente está revisando el chat',
  cancel: 'Cancelado por el equipo',
  requested: 'Recordatorio solicitado',
  permission: 'Falta autorización',
  window: 'Fuera del horario o plazo disponible',
  sent: 'Mensaje enviado',
  uncertain: 'Envío sin confirmar',
  authorize: 'Autorizado por el equipo',
  closed: 'El agente decidió no insistir',
  reschedule: 'Reprogramado',
  limit: 'Límite de consultas alcanzado',
  interrupted: 'Interrumpido, revisa el chat',
  error: 'No se pudo generar el seguimiento',
  provider_error: 'WhatsApp rechazó el mensaje',
}
export type Follow = {
  id: string
  version: string
  status: keyof typeof followLabels
  reason: string
  title: string
  attempts: number
  expires_at: string
  due_at: string | null
  timeline: { event: string; at: string }[]
}
