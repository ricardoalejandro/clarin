/** Older explicit settings remain readable until the operator changes them. */
type CommonLimits = { recall: number; minutes: number }
export type ConversationContext = CommonLimits & ({ tokens: number } | { recent: number; compact: number })
export const defaultContext = { tokens: 12000, recall: 8, minutes: 10080 }
export const contextBounds = {
  recent: [1, 20], compact: [0, 40], recall: [0, 8], minutes: [30, 10080], tokens: [2000, 24000],
} as const
// A transport guard, independent of when the agent decides to compact.
export const maxTrialTurns = 256

export function validContext(value?: ConversationContext) {
  if (value === undefined) return true
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false
  const within = (key: keyof typeof contextBounds, n: number) => {
    const [min, max] = contextBounds[key]
    return Number.isSafeInteger(n) && n >= min && n <= max
  }
  return within('minutes', value.minutes) && within('recall', value.recall) && ('tokens' in value
    ? Object.keys(value).length === 3 && within('tokens', value.tokens)
    : Object.keys(value).length === 4 && within('recent', value.recent) && within('compact', value.compact))
}

export function sameContext(a: ConversationContext = defaultContext, b: ConversationContext = defaultContext) {
  return a.recall === b.recall && a.minutes === b.minutes && ('tokens' in a
    ? 'tokens' in b && a.tokens === b.tokens
    : 'recent' in b && a.recent === b.recent && a.compact === b.compact)
}

export function contextPeriod(minutes: number) {
  if (minutes > 1440 && minutes % 1440 === 0) return minutes / 1440 + ' días'
  if (minutes % 60 !== 0) return minutes + ' minutos'
  return minutes === 60 ? '1 hora' : minutes / 60 + ' horas'
}

export const formatTokens = (n: number) => n.toLocaleString('es-PE') + ' tokens'

export function contextNotice(context: ConversationContext = defaultContext) {
  const { recall, minutes } = context
  const search = !recall ? '' : ' También puede recuperar hasta ' +
    (recall === 1 ? '1 mensaje relevante' : recall + ' mensajes relevantes') + ' del mismo chat de los últimos 7 días.'
  if ('tokens' in context) {
    return 'Usará hasta ' + contextPeriod(minutes) + ' de conversación con un presupuesto aproximado de ' +
      formatTokens(context.tokens) + '. Al alcanzar el 75 %, la IA puede resumir las partes anteriores.' + search
  }
  const { recent, compact } = context
  const direct = recent === 1 ? '1 intercambio reciente' : recent + ' intercambios recientes'
  const summary = compact ? ' y un resumen de hasta ' + (compact === 1 ? '1 anterior' : compact + ' anteriores') : ''
  return 'En un periodo de ' + contextPeriod(minutes) + ', puede incluir hasta ' + direct + summary + '.' + search
}
