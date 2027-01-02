import { followIssue, sameFollow, type FollowPolicy } from './followUp'
import { defaultContext, sameContext, validContext, maxTrialTurns, type ConversationContext } from './conversationContext'
import { instructionError, instructionsDiffer, type Instruction } from './instructions'
import { channelLimitError, dailyMax, validLimits, type AgentLimits } from './agentLimits'

export type AgentArticle = { id: string; title: string; text: string; image_id?: string; send_when?: string; from?: string; until?: string; disabled?: boolean }
export type Dialogue = { id: string; question: string; answer: string; disabled?: boolean }
export type AIKnowledgeEntry = { id: string; title: string; text: string; disabled?: boolean }
export type AIAgentSession = {
  id: string; activity_id: string; title: string; starts_at: string; location?: string; disabled?: boolean
  auto_reserve?: boolean; manual_reminder?: boolean
}
export type AIRequestPolicy = {
  enabled: boolean
  purpose: string
  required: string[]
  optional: string[]
  allow_companions: boolean
  shared_when_explicit: string[]
  instruction_ids: string[]
  optional_instruction_id?: string
  companion_instruction_id?: string
}
export type Profile = {
  voice?: string
  request_policy?: AIRequestPolicy
  knowledge_entries?: AIKnowledgeEntry[]
  sessions?: AIAgentSession[]
  avatar?: import('./AgentIdentity').Character | 'initials'
  dialogues?: Dialogue[]
  memory_enabled?: boolean
  follow_up?: FollowPolicy
  conversation_context?: ConversationContext
  event_ids?: string[]
  articles?: AgentArticle[]
  handoff_mode?: 'confirm' | 'direct'
  handoff_prompt?: string
  handoff_notice?: string
  model?: string
  name: string
  tone: 'friendly' | 'professional' | 'concise' | 'inherit'
  personality: string
  topics: string
  boundaries: string
  knowledge: string
  examples: string
  instructions?: Instruction[]
}
export type Channel = 'whatsapp_web' | 'whatsapp_cloud_api'
export type Line = {
  device_id: string
  provider: Channel
  name: string
  phone: string
  ready: boolean
  reason?: string
  active_bot_id?: string
}
export type Publication = Pick<Line, 'device_id' | 'provider' | 'name' | 'phone' | 'ready'> & {
  model?: string
  id: string
  revision: number
  active: boolean
  audience: 'pilot' | 'all'
  allow_private_ids?: boolean
  pilot_phones: string[]
  daily_limit: number
  activated_at: string
}

export function botConversationLink(line: Pick<Line, 'device_id' | 'provider'>, chatID: string) {
  const params = new URLSearchParams({ open: chatID })
  if (line.provider === 'whatsapp_cloud_api') {
    params.set('device', line.device_id)
    return '/dashboard/chat-api?' + params
  }
  return '/dashboard/chats?' + params
}

export type Assistant = {
  id: string
  profile: Profile
  revision: number
  tested: boolean
  publication: Publication | null
  usage: { requests: number; sent: number; handoffs: number; incidents: number; last_state: string; last_at: string | null }
}
export type Snapshot = {
  account_id: string
  model: string
  models?: string[]
  encryption_ready: boolean
  account_limit: number
  trial_limit: number
  limits?: AgentLimits
  max_bots: number
  state: {
    catalog_enabled?: boolean
    bots: Assistant[]
    lines: Line[]
    key_revision: number
    configured: boolean
    requests: number
    trials: number
  }
}
export type TrialTurn = { exclude_from_history?: boolean; image_id?: string; question: string; answer: string; handoff: boolean; awaiting_confirmation?: boolean; knowledge_version?: string; confirmation_token?: string; handoff_reason?: string }
export type ChannelDraft = { device: string; audience: 'pilot' | 'all'; recipients: string; limit: string; privateIDs?: boolean }
export type BotEditor = { id: string; revision: number; profile: Profile; channel: ChannelDraft; recoveredRevision?: number }
export type Section = 'follow' | 'examples' | 'handoff' | 'memory' | 'agenda' | 'profile' | 'instructions' | 'knowledge' | 'channel' | 'test' | 'design'

export const defaultBotModel = 'gpt-6-luna'
const modelInfo: Record<string, { name: string; detail: string }> = {
  'gpt-6-luna': { name: 'GPT-6 Luna', detail: 'Consultas rápidas' },
  'gpt-6.1-terra': { name: 'GPT-6.1 Terra', detail: 'Redacción natural' },
  'gpt-6.2-sol': { name: 'GPT-6.2 Sol', detail: 'Análisis y detalle' },
  'gpt-6.3-astra': { name: 'GPT-6.3 Astra', detail: 'Casos complejos' },
}

export function botModelName(id: string) {
  return Object.hasOwn(modelInfo, id) ? modelInfo[id].name : id
}

export function modelChoices(snapshot: Snapshot) {
  return (snapshot.models || [snapshot.model]).map(id => ({
    id, name: botModelName(id), detail: Object.hasOwn(modelInfo, id) ? modelInfo[id].detail : 'OpenAI',
  }))
}

export const blankProfile: Profile = { name: '', tone: 'friendly', personality: '', topics: '', boundaries: '', knowledge: '', examples: '' }
export const starterProfiles: Array<{ title: string; questions: string[]; profile: Partial<Profile> }> = [
  { title: 'Atención', questions: ['¿En qué horario atienden?', '¿Qué servicios ofrecen?'], profile: {
    tone: 'friendly',
    personality: 'Recibe a cada persona con calidez. Usa frases cortas, escucha su consulta y ofrece un siguiente paso concreto.',
    topics: 'Horarios, canales de atención, ubicación y preguntas frecuentes de los servicios disponibles.',
    boundaries: 'Deriva al equipo las quejas, los reembolsos y los casos que requieran consultar una cuenta.',
  } },
  { title: 'Ventas', questions: ['¿Qué formas de pago aceptan?', '¿Cómo hacen las entregas?'], profile: {
    tone: 'professional',
    personality: 'Orienta la compra con preguntas breves y sin presionar. Recomienda solo opciones que respondan a la necesidad del cliente.',
    topics: 'Características, precios publicados, formas de pago y condiciones de entrega confirmadas.',
    boundaries: 'No prometas descuentos, stock ni plazos especiales. Deriva las negociaciones y el cierre de pedidos.',
  } },
  { title: 'Reservas', questions: ['¿Cómo solicito una cita?', '¿Qué debo llevar a mi cita?'], profile: {
    tone: 'concise',
    personality: 'Explica los requisitos de una visita con claridad. Pregunta por el día de preferencia si hace falta.',
    topics: 'Horarios de atención, tipos de cita, preparación y cómo solicitar una reserva.',
    boundaries: 'No confirmes horarios disponibles ni cambies reservas. Deriva la coordinación final a una persona.',
  } },
]

export function trialQuestions(topics: string) {
  const starter = starterProfiles.find(item => item.profile.topics === topics.trim())
  return [...(starter?.questions ?? ['Hola, ¿en qué puedes ayudarme?']), 'Quiero hablar con un asesor']
}

const newAgent: Profile = { ...blankProfile, handoff_mode: 'confirm' }

export function editorFor(bot?: Assistant): BotEditor {
  const live = bot?.publication
  return {
    id: bot?.id || '', revision: bot?.revision || 0, profile: bot?.profile || newAgent,
    channel: {
      device: live?.device_id || '', audience: live?.audience || 'pilot',
      ...(live?.allow_private_ids ? { privateIDs: true } : {}),
      recipients: live?.pilot_phones.join(', ') || '', limit: String(live?.daily_limit || 50),
    },
  }
}

export function hasKnowledge(p: Profile) {
  return !!p.knowledge.trim() || !!p.knowledge_entries?.some(row => !row.disabled && row.text.trim())
}

export function effectiveRequestPolicy(p: Profile): AIRequestPolicy | undefined {
  const rules = p.request_policy
  if (!rules?.enabled || !rules.instruction_ids.length || !rules.required.length) return
  const active = new Set(p.instructions?.filter(row => !row.disabled).map(row => row.id))
  if (rules.instruction_ids.some(id => !active.has(id))) return
  const optional = rules.optional_instruction_id && !active.has(rules.optional_instruction_id) ? [] : rules.optional
  const companions = rules.allow_companions && (!rules.companion_instruction_id || active.has(rules.companion_instruction_id))
  return { ...rules, optional, allow_companions: companions,
    shared_when_explicit: companions ? rules.shared_when_explicit.filter(k => optional.includes(k) || rules.required.includes(k)) : [] }
}

export function allowsAutoReservation(policy?: AIRequestPolicy) {
  return !!policy?.enabled && (policy.purpose === 'event_interest' || policy.purpose === 'reservation') &&
    policy.required.includes('participation_date')
}

export function reservationIssue(rows: AIAgentSession[]) {
  const modes = new Map<string, number>()
  for (const row of rows) {
    if ((row.auto_reserve !== undefined && typeof row.auto_reserve !== 'boolean') ||
        (row.manual_reminder !== undefined && typeof row.manual_reminder !== 'boolean') ||
        (row.manual_reminder && !row.auto_reserve)) return 'Revisa la confirmación y el recordatorio de cada actividad.'
    const mode = row.manual_reminder ? 2 : row.auto_reserve ? 1 : 0
    if (modes.has(row.activity_id) && modes.get(row.activity_id) !== mode)
      return 'Todas las fechas de una actividad deben usar la misma confirmación y el mismo recordatorio.'
    modes.set(row.activity_id, mode)
  }
  return ''
}

export function profileComplete(p: Profile) {
  return [p.name, p.topics, p.boundaries].every(value => value.trim().length > 0) &&
    (!!p.voice || !!p.personality.trim()) && hasKnowledge(p)
}

function policyKey(p?: AIRequestPolicy) {
  return p?.enabled ? JSON.stringify([p.purpose, p.required, p.optional, p.allow_companions, p.shared_when_explicit,
    p.instruction_ids, p.optional_instruction_id || '', p.companion_instruction_id || '']) : ''
}

function extraProfileValid(p: Profile) {
  const policy = p.request_policy
  return !followIssue(p.follow_up) && validContext(p.conversation_context) && (p.voice === undefined || typeof p.voice === 'string') &&
    (policy === undefined || (!!policy && typeof policy.enabled === 'boolean' && typeof policy.purpose === 'string' &&
      typeof policy.allow_companions === 'boolean' &&
      [policy.required, policy.optional, policy.instruction_ids, policy.shared_when_explicit].every(
        values => Array.isArray(values) && values.every(value => typeof value === 'string')))) &&
    (p.knowledge_entries === undefined || (Array.isArray(p.knowledge_entries) && p.knowledge_entries.every(row =>
      !!row && typeof row.id === 'string' && typeof row.title === 'string' && typeof row.text === 'string'))) &&
    (p.sessions === undefined || (Array.isArray(p.sessions) && p.sessions.every(row => !!row &&
      typeof row.id === 'string' && typeof row.activity_id === 'string' && typeof row.title === 'string' &&
      typeof row.starts_at === 'string' && Number.isFinite(Date.parse(row.starts_at))) && !reservationIssue(p.sessions)))
}

// Go omits empty optional values and serializes fields in declaration order.
export function sameAgenda(a: Profile, b: Profile) {
  const from = a.articles ?? []
  const to = b.articles ?? []
  const ids = a.event_ids ?? []
  const nextIds = b.event_ids ?? []
  return (a.sessions?.length ?? 0) === (b.sessions?.length ?? 0) && (a.sessions ?? []).every((row, i) => {
    const next = b.sessions?.[i]
    return !!next && row.id === next.id && row.activity_id === next.activity_id && row.title === next.title &&
      row.starts_at === next.starts_at && (row.location || '') === (next.location || '') && !!row.disabled === !!next.disabled &&
      !!row.auto_reserve === !!next.auto_reserve && !!row.manual_reminder === !!next.manual_reminder
  }) && ids.length === nextIds.length && ids.every((id, i) => id === nextIds[i]) &&
    from.length === to.length && from.every((article, i) => {
      const next = to[i]
      return article.id === next.id && article.title === next.title && article.text === next.text &&
        (article.image_id||'')===(next.image_id||'')&&(article.send_when||'')===(next.send_when||'')&&
        (article.from || '') === (next.from || '') && (article.until || '') === (next.until || '') &&
        !!article.disabled === !!next.disabled
    })
}

function handoffDiffers(a: Profile, b: Profile) {
  return (a.handoff_mode || '') !== (b.handoff_mode || '') || (a.handoff_prompt || '') !== (b.handoff_prompt || '') ||
    (a.handoff_notice || '') !== (b.handoff_notice || '')
}

function dialoguesDiffer(a: Profile, b: Profile) {
  return (a.dialogues?.length ?? 0) !== (b.dialogues?.length ?? 0) ||
    !!a.dialogues?.some((row, i) => {
      const next = b.dialogues?.[i]
      return !next || row.id !== next.id || row.question !== next.question || row.answer !== next.answer || !!row.disabled !== !!next.disabled
    })
}

function entriesDiffer(a: Profile, b: Profile) {
  return (a.knowledge_entries?.length ?? 0) !== (b.knowledge_entries?.length ?? 0) ||
    !!a.knowledge_entries?.some((row, i) => {
      const next = b.knowledge_entries?.[i]
      return !next || row.id !== next.id || row.title !== next.title || row.text !== next.text || !!row.disabled !== !!next.disabled
    })
}

export function proposalSection(a: Profile, b: Profile): Section {
  if (instructionsDiffer(a.instructions, b.instructions) || policyKey(a.request_policy) !== policyKey(b.request_policy)) return 'instructions'
  if (dialoguesDiffer(a, b)) return 'examples'
  if (handoffDiffers(a, b)) return 'handoff'
  return a.knowledge !== b.knowledge || entriesDiffer(a, b) ? 'knowledge' : 'profile'
}

export function profileDiffers(a: Profile, b: Profile) {
  return (a.model || defaultBotModel) !== (b.model || defaultBotModel) ||
    a.voice !== b.voice || policyKey(a.request_policy) !== policyKey(b.request_policy) ||
    entriesDiffer(a, b) ||
    instructionsDiffer(a.instructions, b.instructions) ||
    (a.avatar || 'initials') !== (b.avatar || 'initials') || !!a.memory_enabled !== !!b.memory_enabled ||
    !sameFollow(a.follow_up,b.follow_up) || !sameContext(a.conversation_context, b.conversation_context) ||
    handoffDiffers(a, b) || !sameAgenda(a, b) || dialoguesDiffer(a, b) ||
    (Object.keys(blankProfile) as (keyof Profile)[]).some(key => a[key] !== b[key])
}

export function dirtyState(editor: BotEditor, bot?: Assistant) {
  const previous = editorFor(bot)
  const profile = profileDiffers(editor.profile, previous.profile)
  const channel = (Object.keys(previous.channel) as (keyof ChannelDraft)[]).some(key => previous.channel[key] !== editor.channel[key])
  return { profile, channel, any: profile || channel }
}

// A removed assistant cannot be the target of another write. Keep the local
// work independent of the rest of the library, with no inherited publication.
export function recoverAsNewDraft(editor: BotEditor, previous?: Assistant): BotEditor {
  const fresh = editorFor()
  const profile = { ...editor.profile }
  // A deleted draft is no longer proof of access to a catalogue voice.
  delete profile.voice
  return { ...fresh, profile, recoveredRevision: editor.revision,
    channel: dirtyState(editor, previous).channel ? editor.channel : fresh.channel }
}

export function botLayout(width: number) {
  return { library: width >= 1050, chat: width >= 786, compact: width < 580 }
}

export function providerName(provider: Channel) {
  return provider === 'whatsapp_web' ? 'WhatsApp QR' : 'Chat API'
}

export function botStatus(bot?: Assistant) {
  const live = bot?.publication
  if (!live) return { label: 'Borrador', style: 'bg-slate-100 text-slate-600' }
  if (!live.active) return { label: 'En pausa', style: 'bg-amber-50 text-amber-800' }
  if (!live.ready) return { label: 'Revisar', style: 'bg-rose-50 text-rose-700' }
  return live.audience === 'pilot' ? { label: 'En pruebas', style: 'bg-sky-50 text-sky-700' } : { label: 'Activo', style: 'bg-emerald-50 text-emerald-700' }
}

export function lineReason(line: Line, id: string) {
  if (!line.ready) return line.reason || 'Sin conexión'
  if (line.active_bot_id && line.active_bot_id !== id) return 'Otro asistente activo'
  if (!/^[1-9]\d{6,14}$/.test(line.phone)) return 'Número de línea no disponible'
  return ''
}

export function hasAvailableLine(lines: Line[], id: string) {
  return lines.some(line => !lineReason(line, id))
}

export function parsePilot(value: string, ownPhone: string) {
  const phones = value.split(/[,;\n]/).map(item => item.trim().replace(/^\+/, '').replace(/[ ()-]/g, '')).filter(Boolean)
  let error = ''
  if (!phones.length || phones.length > 10) error = 'Indica de 1 a 10 números de prueba.'
  else if (phones.some(number => !/^[1-9]\d{6,14}$/.test(number))) error = 'Incluye el código de país. Separa los números con comas.'
  else if (new Set(phones).size !== phones.length) error = 'Quita los números repetidos.'
  else if (phones.includes(ownPhone)) error = 'Usa un número de prueba distinto a la línea del asistente.'
  return { phones, error }
}

export function prepareActivation(editor: BotEditor, bot: Assistant | undefined, snapshot: Snapshot) {
  const { device, limit, recipients, audience } = editor.channel
  const line = snapshot.state.lines.find(item => item.device_id === device)
  const pilot = parsePilot(recipients, line?.phone || '')
  let error = ''
  if (!snapshot.encryption_ready || !snapshot.state.configured) error = 'Configura OpenAI para continuar.'
  else if (!bot || bot.id !== editor.id || bot.revision !== editor.revision || dirtyState(editor, bot).profile) error = 'Guarda el borrador antes de activar.'
  else if (!profileComplete(editor.profile)) error = 'Completa el perfil y los conocimientos.'
  else if (!hasAvailableLine(snapshot.state.lines, bot.id)) error = 'Sin líneas disponibles para activar.'
  else if (!bot.tested) error = 'Prueba una pregunta que el asistente pueda responder.'
  else if (!line || lineReason(line, bot.id)) error = 'Elige una línea disponible.'
  else if (audience !== 'all' && audience !== 'pilot') error = 'Elige los destinatarios.'
  else if (audience === 'pilot' && pilot.error) error = pilot.error
  else error = channelLimitError(limit, snapshot)
  return { error, line, settings: !error && line ? {
    device_id: line.device_id, provider: line.provider, phone: line.phone,
    ...(audience === 'all' && line.provider === 'whatsapp_web' && editor.channel.privateIDs ? { allow_private_ids: true } : {}),
    audience, pilot_phones: audience === 'pilot' ? pilot.phones : [], daily_limit: Number(limit),
  } : null }
}

// Another administrator can publish while access is interrupted. Compare the
// actual target and normalized settings, including every pilot recipient.
export function matchesActivation(live: Publication, revision: number, settings?: ReturnType<typeof prepareActivation>['settings']) {
  return !!settings && live.active && live.revision === revision &&
    live.device_id === settings.device_id && live.provider === settings.provider && live.phone === settings.phone &&
    live.audience === settings.audience && live.daily_limit === settings.daily_limit &&
    !!live.allow_private_ids === !!settings.allow_private_ids &&
    live.pilot_phones.length === settings.pilot_phones.length && settings.pilot_phones.every(phone => live.pilot_phones.includes(phone))
}

// A gateway can replace an API failure with HTML, an empty response or a
// technical error. Only surface messages from Clarín's explicit error envelope.
export function trialFailure(data?: unknown, status?: number) {
  if (data && typeof data === 'object' && 'success' in data && data.success === false && 'error' in data && typeof data.error === 'string') {
    const detail = data.error.trim()
    if (detail && detail.length <= 300 && !/^(?:error\s+)?\d{3}\b|[<>\r\n]|https?:|bearer\s|sk-/i.test(detail)) return detail
  }
  if (status === 429) return 'Se alcanzó el límite de consultas. Vuelve a probar más tarde.'
  return 'No se pudo confirmar la respuesta de OpenAI. Puedes reenviar la pregunta en unos instantes.'
}

// Private requests are part of the account total. Never imply a second
// independent allowance or show more trials than the server can reserve.
export function privateRemaining({ state, trial_limit, account_limit }: Snapshot) {
  return Math.max(0, Math.min(trial_limit - state.trials, account_limit - state.requests))
}

function eligibleTurns(turns: TrialTurn[]) {
  return turns.slice(turns.map(turn => turn.handoff).lastIndexOf(true) + 1)
    .filter(turn => !turn.awaiting_confirmation && !turn.handoff_reason && !turn.exclude_from_history)
}

// The configuration assistant has a separate, short transcript contract.
export function designHistory(turns: TrialTurn[]) {
  const trim = (value: string) => Array.from(value).slice(0, 600).join('')
  return eligibleTurns(turns).slice(-3).map(turn => ({ question: trim(turn.question), answer: trim(turn.answer) }))
}

// The server selects and compacts the older pairs, just as in WhatsApp. Never
// send simulation tokens, previous assistant revisions or an expired session.
export function trialHistory(turns: (TrialTurn & { at: number })[], context: ConversationContext = defaultContext, now = Date.now()) {
  const end = turns.at(-1)
  if (!end) return []
  let start = turns.length
  let next = now
  while (start > 0) {
    const turn = turns[start - 1]
    if ((turn.knowledge_version || '') !== (end.knowledge_version || '') ||
        next - turn.at >= 30 * 60_000 || now - turn.at >= context.minutes * 60_000) break
    next = turn.at
    start--
  }
  return eligibleTurns(turns.slice(start))
    .filter(({ question, answer }) => Array.from(question).length <= 2000 && Array.from(answer).length <= 1200)
    .slice(-('tokens' in context ? maxTrialTurns : context.recent + context.compact))
    .map(({ question, answer }) => ({ question, answer }))
}

export function validSnapshot(data: Snapshot | undefined, account: string): data is Snapshot {
  const count = (value: number) => Number.isSafeInteger(value) && value >= 0
  const model = (id: unknown) => typeof id === 'string' && /^gpt-[a-z0-9.-]{1,48}$/.test(id)
  const lineShape = (line: Line) => !!line && typeof line.device_id === 'string' && !!line.device_id &&
    ['whatsapp_web', 'whatsapp_cloud_api'].includes(line.provider) &&
    typeof line.ready === 'boolean' && typeof line.name === 'string' && typeof line.phone === 'string' &&
    (line.reason === undefined || typeof line.reason === 'string')
  return !!data && !!account && data.account_id === account && model(data.model) &&
    (data.models === undefined || (Array.isArray(data.models) && data.models.includes(data.model) && data.models.every(model) && new Set(data.models).size === data.models.length)) &&
    typeof data.encryption_ready === 'boolean' && count(data.max_bots) && count(data.account_limit) && count(data.trial_limit) && validLimits(data) &&
    count(data.state?.key_revision) && typeof data.state?.configured === 'boolean' && count(data.state.requests) && count(data.state.trials) &&
    Array.isArray(data.state?.bots) && Array.isArray(data.state?.lines) &&
    data.state.bots.every(bot => bot && typeof bot.id === 'string' && !!bot.id && count(bot.revision) && typeof bot.tested === 'boolean' &&
      !!bot.usage && [bot.usage.requests, bot.usage.sent, bot.usage.handoffs, bot.usage.incidents].every(count) &&
      Object.keys(blankProfile).every(field => typeof bot.profile?.[field as keyof Profile] === 'string') &&
      extraProfileValid(bot.profile) && (bot.profile.instructions === undefined || !instructionError(bot.profile.instructions)) &&
      (bot.profile.model === undefined || model(bot.profile.model)) &&
      (bot.publication === null || (lineShape(bot.publication) && count(bot.publication.revision) &&
        (!data.limits || (typeof bot.publication.id === 'string' && !!bot.publication.id &&
          count(bot.publication.daily_limit) && bot.publication.daily_limit > 0 && bot.publication.daily_limit <= dailyMax)) &&
        (bot.publication.model === undefined || model(bot.publication.model)) && typeof bot.publication.active === 'boolean' && ['all', 'pilot'].includes(bot.publication.audience) &&
        Array.isArray(bot.publication.pilot_phones) && bot.publication.pilot_phones.every(phone => typeof phone === 'string')))) &&
    data.state.lines.every(lineShape)
}
