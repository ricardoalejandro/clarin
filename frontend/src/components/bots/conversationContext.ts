/** Missing on older drafts and publications. Keep in sync with the server defaults. */
export type ConversationContext = {
  recent: number
  compact: number
  recall: number
  minutes: number
}

export const defaultContext: ConversationContext = { recent: 10, compact: 20, recall: 8, minutes: 1440 }
export const contextBounds = {
  recent: [1, 20],
  compact: [0, 40],
  recall: [0, 8],
  minutes: [30, 10080],
} as const
const fields = Object.keys(contextBounds) as Array<keyof ConversationContext>
export const maxTrialTurns = contextBounds.recent[1] + contextBounds.compact[1]

export function validContext(value?: ConversationContext) {
  if (value === undefined) return true
  return !!value && Object.keys(value).length === fields.length && fields.every(key => {
    const [min, max] = contextBounds[key]
    const n = value[key]
    return Number.isSafeInteger(n) && n >= min && n <= max
  })
}

export function sameContext(a = defaultContext, b = defaultContext) {
  return fields.every(key => a[key] === b[key])
}

export function contextPeriod(minutes: number) {
  if (minutes > 1440 && minutes % 1440 === 0) return minutes / 1440 + ' días'
  if (minutes % 60 !== 0) return minutes + ' minutos'
  return minutes === 60 ? '1 hora' : minutes / 60 + ' horas'
}

export function contextNotice({ recent, compact, recall, minutes } = defaultContext) {
  const direct = recent === 1 ? '1 intercambio reciente' : recent + ' intercambios recientes'
  const summary = compact ? ' y un resumen de hasta ' + (compact === 1 ? '1 anterior' : compact + ' anteriores') : ''
  const search = !recall ? '' : ' También puede incluir hasta ' +
    (recall === 1 ? '1 mensaje relevante' : recall + ' mensajes relevantes') + ' del historial de este chat, incluso fuera de ese periodo.'
  return 'En un periodo de ' + contextPeriod(minutes) + ', puede incluir hasta ' + direct + summary + '.' + search
}
