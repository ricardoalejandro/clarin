import type { Assistant, Snapshot } from './botStudio'

export type AgentLimits = {
  revision: number
  account_daily: number
  private_daily: number
  account_minute: number
  private_minute: number
  chat_ten_minutes: number
}
export type LimitsChange = AgentLimits & {
  confirmed: true
  agent?: {
    bot_id: string
    publication_id: string
    previous_daily_limit: number
    daily_limit: number
  }
}

const keys = ['account_daily', 'private_daily', 'account_minute', 'private_minute', 'chat_ten_minutes'] as const
export type LimitField = (typeof keys)[number] | 'agent_daily'
export type LimitsDraft = Record<LimitField, string>
export const dailyMax = 100_000
export const rateMax = 1_000
export const legacyAgentMax = 500

const valid = (n: number, max: number) => Number.isSafeInteger(n) && n >= 1 && n <= max
export const readLimit = (text: string) => /^\d{1,6}$/.test(text) ? Number(text) : NaN

export function validLimits(data: Snapshot) {
  const l = data.limits
  // An old server still supports the existing publication form.
  return l === undefined || (!!l && Number.isSafeInteger(l.revision) && l.revision >= 0 &&
    valid(l.account_daily, dailyMax) && valid(l.private_daily, l.account_daily) &&
    valid(l.account_minute, rateMax) && valid(l.private_minute, l.account_minute) &&
    valid(l.chat_ten_minutes, rateMax) &&
    l.account_daily === data.account_limit && l.private_daily === data.trial_limit)
}

export function channelLimitError(limit: string, snapshot: Snapshot) {
  const agent = readLimit(limit)
  const max = snapshot.limits ? dailyMax : legacyAgentMax
  if (!valid(agent, max)) return 'Usa un límite diario entre 1 y ' + max + '.'
  if (snapshot.limits && agent > snapshot.account_limit) return 'Aumenta el cupo de la cuenta en Límites.'
  return ''
}

export function limitsDraft(limits: AgentLimits, agentLimit: string): LimitsDraft {
  return {
    agent_daily: agentLimit,
    account_daily: String(limits.account_daily), private_daily: String(limits.private_daily),
    account_minute: String(limits.account_minute), private_minute: String(limits.private_minute),
    chat_ten_minutes: String(limits.chat_ten_minutes),
  }
}

export function prepareLimits(draft: LimitsDraft, limits: AgentLimits, bot?: Assistant) {
  const errors: Partial<Record<LimitField, string>> = {}
  function parse(field: LimitField, max: number) {
    const value = readLimit(draft[field])
    if (!valid(value, max)) errors[field] = 'Escribe un número entero entre 1 y ' + max + '.'
    return value
  }
  const next = {
    revision: limits.revision,
    account_daily: parse('account_daily', dailyMax),
    private_daily: parse('private_daily', dailyMax),
    account_minute: parse('account_minute', rateMax),
    private_minute: parse('private_minute', rateMax),
    chat_ten_minutes: parse('chat_ten_minutes', rateMax),
  }
  if (!errors.private_daily && next.private_daily > next.account_daily) {
    errors.private_daily = 'El cupo privado está incluido en el total diario de la cuenta.'
  }
  if (!errors.private_minute && next.private_minute > next.account_minute) {
    errors.private_minute = 'Las privadas por minuto no pueden superar el total por minuto.'
  }
  const live = bot?.publication
  // A draft's channel is saved only during activation. An existing publication
  // can change its allowance independently of the channel and profile drafts.
  const daily = live ? parse('agent_daily', dailyMax) : readLimit(draft.agent_daily)
  const agentChanged = !!live && daily !== live.daily_limit
  const exceeds = valid(daily, dailyMax) && daily > next.account_daily
  if (agentChanged && exceeds) errors.agent_daily = 'El límite del agente supera el cupo diario de la cuenta.'
  const changed = agentChanged || keys.some(key => next[key] !== limits[key])
  let change: LimitsChange | undefined
  if (changed && !Object.keys(errors).length) {
    change = { ...next, confirmed: true }
    if (bot && live && agentChanged) {
      change.agent = {
        bot_id: bot.id, publication_id: live.id,
        daily_limit: daily, previous_daily_limit: live.daily_limit,
      }
    }
  }
  return { errors, next, change, changed, exceeds, daily }
}

// A PUT acknowledgement alone cannot prove the effective limits.
export function appliedLimits(snapshot: Snapshot, requested: LimitsChange) {
  const current = snapshot.limits
  if (!current || current.revision <= requested.revision || keys.some(key => current[key] !== requested[key])) return false
  const { agent } = requested
  if (!agent) return true
  const live = snapshot.state.bots.find(bot => bot.id === agent.bot_id)?.publication
  return live?.id === agent.publication_id && live.daily_limit === agent.daily_limit
}
