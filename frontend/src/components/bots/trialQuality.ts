import type { BotResult } from './useBotWorkspace'

export const expectations = ['answer', 'clarify', 'offer', 'off_topic', 'privacy', 'image'] as const
export type Expectation = typeof expectations[number]
export type Outcome = Expectation | 'accepted' | 'declined' | 'opt_out'
export const outcomeLabel: Record<Outcome, string> = {
  answer: 'Responde la consulta',
  clarify: 'Pide una aclaración',
  offer: 'Ofrece atención humana',
  off_topic: 'Redirige al tema',
  privacy: 'Protege la privacidad',
  image: 'Adjunta una imagen',
  accepted: 'Acepta el pase',
  declined: 'Rechaza el pase',
  opt_out: 'Solicita la baja',
}

export type CaseInput = { question: string; expected: Expectation }
export type QualityCase = CaseInput & { id: string }
export type CaseList = { success: boolean; account_id: string; bot_id: string; cases: QualityCase[]; limit: number }
export type CaseSeed = { question: string; observed: Expectation }
export type CaseResult = { kind: Outcome; text: string; matches: boolean }

export function isOutcome(value: unknown): value is Outcome {
  return typeof value === 'string' && Object.hasOwn(outcomeLabel, value)
}

export function isExpectation(value: unknown): value is Expectation {
  return expectations.some(kind => kind === value)
}

export function caseListValid(list: CaseList | undefined, account: string, bot: string): list is CaseList {
  return !!list && list.success === true && !!account && !!bot && list.account_id === account && list.bot_id === bot &&
    Number.isSafeInteger(list.limit) && list.limit > 0 && list.limit <= 30 &&
    Array.isArray(list.cases) && list.cases.length <= list.limit && list.cases.every(row =>
      row && typeof row.id === 'string' && /^[a-zA-Z0-9_-]{1,64}$/.test(row.id) &&
      typeof row.question === 'string' && !!row.question.trim() && Array.from(row.question).length <= 600 &&
      isExpectation(row.expected)) &&
    new Set(list.cases.map(row => row.id)).size === list.cases.length
}

function sameWords(value: string) {
  return value.trim().normalize('NFC').replace(/\s+/g, ' ').toLowerCase()
}

export function invalidCase(question: string, list?: CaseList) {
  if (!list) return ''
  if (list.cases.length >= list.limit) return 'Alcanzaste el límite de casos. Elimina uno para guardar otro.'
  if (Array.from(question).length > 600) return 'Acorta la pregunta a 600 caracteres.'
  if (list.cases.some(row => sameWords(row.question) === sameWords(question))) return 'Ya guardaste esta pregunta.'
  return ''
}

// This is a check of the reported behaviour, not a grade for the wording, facts or image.
export function compareCase(expected: Expectation, { outcome, reply }: BotResult): CaseResult | undefined {
  if (!isOutcome(outcome) || !reply || typeof reply.handoff !== 'boolean' || typeof reply.text !== 'string') return
  if (!reply.text.trim() && outcome !== 'opt_out') return
  if (outcome === 'image' && !reply.image_id) return
  return { kind: outcome, text: reply.text, matches: expected === outcome }
}
