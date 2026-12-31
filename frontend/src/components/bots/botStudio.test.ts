import { describe, expect, it } from 'vitest'
import { appliedLimits, limitsDraft, prepareLimits, type AgentLimits } from './agentLimits'
import { contextNotice, defaultContext, type ConversationContext } from './conversationContext'
import {
  blankProfile, botConversationLink, botLayout, botStatus, dirtyState, editorFor, lineReason, matchesActivation, modelChoices, parsePilot, prepareActivation,
  profileComplete, privateRemaining, recoverAsNewDraft, starterProfiles, trialFailure, designHistory, trialQuestions, validSnapshot, type Assistant, type Line, type Publication, type Snapshot,
  profileDiffers, trialHistory,
} from './botStudio'

const line: Line = { device_id: 'qr', name: 'Línea', phone: '51900000001', provider: 'whatsapp_web', ready: true }
const bot: Assistant = {
  id: 'bot', revision: 4, tested: true, publication: null,
  profile: { ...blankProfile, ...starterProfiles[0].profile, name: 'Luna', knowledge: '9 a 18' },
  usage: { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null },
}
const initial: Snapshot = {
  account_id: 'a', model: 'gpt-6-luna', encryption_ready: true, account_limit: 1000, max_bots: 20, trial_limit: 50,
  state: { key_revision: 1, configured: true, requests: 1, trials: 1, lines: [line], bots: [bot] },
}
const pilot = { device: 'qr', recipients: '+51 900 000 002', audience: 'pilot' as const, limit: '50' }

describe('Contexto por conversación', () => {
  const min = { recent: 1, compact: 0, recall: 0, minutes: 30 }
  const max = { recent: 20, compact: 40, recall: 8, minutes: 10080 }
  const now = 70 * 60_000
  const prior = Array.from({ length: 65 }, (_, i) => ({
    question: String(i), answer: 'Respuesta', handoff: false, at: now - (65 - i) * 60_000,
  }))

  it('adopta los valores de producción en perfiles antiguos y conserva los ceros explícitos', () => {
    expect(defaultContext).toEqual({ tokens: 12000, recall: 8, minutes: 10080 })
    expect(profileDiffers(bot.profile, { ...bot.profile, conversation_context: defaultContext })).toBe(false)
    expect(profileDiffers(bot.profile, { ...bot.profile, conversation_context: min })).toBe(true)
    expect(contextNotice()).toContain('75 %')
    expect(contextNotice()).toContain('8 mensajes relevantes')
    expect(contextNotice(min)).toBe('En un periodo de 30 minutos, puede incluir hasta 1 intercambio reciente.')
    expect(contextNotice(max)).toContain('7 días')
  })

  it('no abre un perfil que omite campos del contexto o tiene límites inválidos', () => {
    function accepted(value: unknown) {
      const profile = { ...bot.profile, conversation_context: value as ConversationContext }
      return validSnapshot({ ...initial, state: { ...initial.state, bots: [{ ...bot, profile }] } }, 'a')
    }
    for (const v of [undefined, min, max, defaultContext]) expect(accepted(v)).toBe(true)
    for (const v of [null, {}, { ...defaultContext, tokens: 1999 }, { ...defaultContext, tokens: 24001 }, { ...defaultContext, tokens: null }, { ...defaultContext, ...min }, { recent: 10, compact: 1, recall: 0 }, { ...min, other: 9 }]) expect(accepted(v)).toBe(false)
    for (const changes of [{ recent: 0 }, { recent: 21 }, { compact: 41 }, { compact: -1 }, { recall: 9 },
      { recall: -1 }, { recall: 1.5 }, { minutes: 29 }, { minutes: 10081 }, { minutes: '60' }])
      expect(accepted({ ...min, ...changes })).toBe(false)
  })

  it('envía los pares recientes y los candidatos al resumen, sin recortar los caracteres Unicode', () => {
    expect(trialHistory(prior, undefined, now)).toHaveLength(65)
    expect(trialHistory(prior, min, now)).toEqual([{ question: '64', answer: 'Respuesta' }])
    const history = trialHistory(prior, max, now)
    expect(history).toHaveLength(60)
    expect(history[0].question).toBe('5')
    const full = { question: '🙂'.repeat(2000), answer: '🙂'.repeat(1200) }
    const valid = { ...prior[64], ...full }
    expect(trialHistory([valid, { ...valid, question: full.question + '1' }, { ...valid, answer: full.answer + '1' }], max, now))
      .toEqual([full])
  })

  it('corta por el periodo de la prueba, inactividad y versión de conocimiento', () => {
    expect(trialHistory(prior, { ...max, minutes: 30 }, now)).toHaveLength(29)
    expect(trialHistory(prior, max, now + 29 * 60_000)).toEqual([])
    expect(trialHistory([prior[34], prior[64]], max, now)).toHaveLength(1)
    expect(trialHistory([...prior, { ...prior[64], knowledge_version: 'nueva' }], max, now)).toHaveLength(1)
  })

  it('no envía derivaciones, respuestas protegidas, datos simulados ni tokens al resumir', () => {
    const turn = prior[64]
    expect(trialHistory([
      ...prior, { ...turn, handoff: true }, { ...turn, question: 'Fuera de tema', handoff_reason: 'policy' },
      { ...turn, question: '¿Confirmas?', awaiting_confirmation: true, confirmation_token: 'prueba' },
      { ...turn, question: 'Datos privados', exclude_from_history: true },
      { ...turn, confirmation_token: 'no enviar' },
    ], max, now)).toEqual([{ question: '64', answer: 'Respuesta' }])
  })
})

describe('Límites compartidos de las consultas', () => {
  const limits: AgentLimits = { revision: 0, account_daily: 1000, private_daily: 50, account_minute: 20, private_minute: 5, chat_ten_minutes: 8 }
  const live = { ...line, id: 'live', revision: 4, active: true, audience: 'all' as const, daily_limit: 100, pilot_phones: [], activated_at: '' }
  const published = { ...bot, publication: live }
  const draft = limitsDraft(limits, '100')

  it('acepta el límite de 5000 solo con el nuevo servidor y suficiente cupo de cuenta', () => {
    for (const audience of ['pilot', 'all'] as const) {
      const editor = { ...editorFor(bot), channel: { ...pilot, audience, limit: '5000' } }
      expect(prepareActivation(editor, bot, initial).settings).toBeNull()
      expect(prepareActivation(editor, bot, { ...initial, limits }).error).toContain('Límites')
      const large = { ...initial, account_limit: 100000, limits: { ...limits, account_daily: 100000 } }
      for (const limit of ['1', '5000', '100000']) {
        editor.channel.limit = limit
        expect(prepareActivation(editor, bot, large).settings?.daily_limit).toEqual(Number(limit))
      }
      for (const limit of ['', '0', '100001', '20.5', '-7', '1e2', '+100']) {
        editor.channel.limit = limit
        expect(prepareActivation(editor, bot, large).settings).toBeNull()
      }
    }
  })

  it('rechaza datos parciales, incoherentes o sin revisión antes de permitir editar', () => {
    expect(validSnapshot(initial, 'a')).toBe(true)
    expect(validSnapshot({ ...initial, limits }, 'a')).toBe(true)
    for (const bad of [{ revision: -1 }, { revision: 1.5 }, { account_daily: 1 }, { private_daily: 51 },
      { private_minute: 21 }, { private_minute: 0 }, { account_minute: 1001 }, { chat_ten_minutes: 1.5 }]) {
      expect(validSnapshot({ ...initial, limits: { ...limits, ...bad } }, 'a')).toBe(false)
    }
    expect(validSnapshot({ ...initial, limits, state: { ...initial.state, bots: [{ ...bot, publication: { ...live, id: '' } }] } }, 'a')).toBe(false)
  })

  it('separa el borrador del límite de una publicación y evita escrituras sin cambios', () => {
    expect(prepareLimits(draft, limits, published).change).toBeUndefined()
    expect(prepareLimits({ ...draft, agent_daily: '5000' }, limits, published).change).toBeUndefined()
    expect(prepareLimits({ ...draft, agent_daily: '5000' }, limits, bot).change).toBeUndefined()
    expect(prepareLimits({ ...draft, agent_daily: '5000', account_daily: '5000' }, limits, bot).change)
      .toEqual({ ...limits, account_daily: 5000, confirmed: true })
    expect(prepareLimits({ ...draft, account_daily: '80' }, limits, published).change)
      .toEqual({ ...limits, account_daily: 80, confirmed: true })
    for (const changes of [{ private_daily: '1001' }, { private_minute: '21' }, { account_minute: '1001' },
      { account_daily: '' }, { account_daily: '1.5' }, { chat_ten_minutes: '0' }, { agent_daily: 'NaN' }]) {
      expect(prepareLimits({ ...draft, ...changes }, limits, published).change).toBeUndefined()
    }
  })

  it('confirma el resultado con los datos leídos sin aceptar una versión anterior u otra publicación', () => {
    const change = prepareLimits({ ...draft, agent_daily: '800' }, limits, published).change!
    expect(change.agent).toEqual({ bot_id: 'bot', publication_id: 'live', daily_limit: 800, previous_daily_limit: 100 })
    const snapshot = { ...initial, limits: { ...limits, revision: 1 }, state: { ...initial.state,
      bots: [{ ...bot, publication: { ...live, daily_limit: 800 } }] } }
    expect(appliedLimits(snapshot, change)).toBe(true)
    expect(appliedLimits({ ...snapshot, limits }, change)).toBe(false)
    expect(appliedLimits({ ...snapshot, limits: { ...snapshot.limits, private_minute: 4 } }, change)).toBe(false)
    snapshot.state.bots[0].publication.id = 'otro'
    expect(appliedLimits(snapshot, change)).toBe(false)
  })
})

describe('Configuración de asistentes de WhatsApp', () => {
  it('cuenta las consultas privadas dentro del cupo común y respeta el límite de la cuenta', () => {
    const count = (trials: number, requests: number) =>
      privateRemaining({ ...initial, trial_limit: 1000, state: { ...initial.state, trials, requests } })
    expect(count(0, 0)).toBe(1000)
    expect(count(40, 48)).toBe(952)
    expect(count(50, 50)).toBe(950)
    expect(count(999, 999)).toBe(1)
    expect(count(1, 1000)).toBe(0)
    expect(count(1001, 1001)).toBe(0)
    expect(privateRemaining(initial)).toBe(49)
  })
  it('respeta los modelos del servidor y compara el modelo anterior como Luna', () => {
    expect(modelChoices(initial).map(item => item.name)).toEqual(['GPT-6 Luna'])
    const models = [initial.model, 'gpt-6.2-sol']
    expect(modelChoices({ ...initial, models }).map(item => item.name)).toEqual(['GPT-6 Luna', 'GPT-6.2 Sol'])
    const editor = { ...editorFor(bot), channel: pilot, profile: { ...bot.profile, model: initial.model } }
    expect(dirtyState(editor, bot).profile).toBe(false)
    expect(prepareActivation(editor, bot, initial).settings).not.toBeNull()
    editor.profile.model = models[1]
    expect(dirtyState(editor, bot).profile).toBe(true)
    expect(prepareActivation(editor, bot, initial).settings).toBeNull()
    expect(validSnapshot({ ...initial, models }, 'a')).toBe(true)
    for (const invalid of [[], [initial.model, 'mal formado'], [initial.model, initial.model], ['gpt-6.2-sol']]) {
      expect(validSnapshot({ ...initial, models: invalid }, 'a')).toBe(false)
    }
  })
  it('abre el control manual en la bandeja de la publicación y preserva el enlace QR', () => {
    expect(botConversationLink(line, 'thread')).toBe('/dashboard/chats?open=thread')
    const api = { ...line, device_id: 'cloud', provider: 'whatsapp_cloud_api' as const }
    expect(botConversationLink(api, 'thread')).toBe('/dashboard/chat-api?open=thread&device=cloud')
    expect(botConversationLink(api, 'id&device=otra')).toBe('/dashboard/chat-api?open=id%26device%3Dotra&device=cloud')
  })

  it('mantiene borrador y canal separados, con piloto sin destinatarios por defecto', () => {
    const draft = editorFor()
    expect(draft.channel).toEqual({ ...pilot, device: '', recipients: '' })
    expect(dirtyState(draft).any).toBe(false)
    expect(profileComplete(draft.profile)).toBe(false)
    expect(profileComplete(bot.profile)).toBe(true)
    expect(profileComplete({ ...bot.profile, topics: '   ' })).toBe(false)
    expect(dirtyState({ ...editorFor(bot), channel: pilot }, bot)).toEqual({ profile: false, channel: true, any: true })
    expect(dirtyState({ ...editorFor(bot), profile: { ...bot.profile, examples: 'Prueba' } }, bot)).toEqual({ profile: true, channel: false, any: true })
  })

  it('solo reconcilia una publicación activa que coincida con la versión, la línea y la audiencia solicitadas', () => {
    const draft = { ...editorFor(bot), channel: { ...pilot, recipients: '+51 900 000 002; +51 900 000 003' } }
    const { settings } = prepareActivation(draft, bot, initial)
    const live: Publication = { ...line, id: 'otra', audience: 'pilot', revision: bot.revision, pilot_phones: ['51900000003', '51900000002'],
      active: true, daily_limit: 50, activated_at: '' }
    expect(matchesActivation(live, bot.revision, settings)).toBe(true)
    expect(matchesActivation(live, bot.revision, null)).toBe(false)
    const changes: Partial<Publication>[] = [
      { revision: bot.revision + 1 }, { active: false }, { device_id: 'api' }, { provider: 'whatsapp_cloud_api' }, { phone: '51900000010' },
      { daily_limit: 80 }, { audience: 'all' }, { pilot_phones: ['51900000002'] }, { pilot_phones: ['51900000003', '51900000005'] },
    ]
    for (const change of changes) expect(matchesActivation({ ...live, ...change }, bot.revision, settings)).toBe(false)
  })

  it('recupera un borrador sin heredar la identidad ni el canal publicado del asistente eliminado', () => {
    const previous: Assistant = { ...bot, publication: { ...line, id: 'live', audience: 'all', revision: 4, pilot_phones: [],
      active: true, daily_limit: 75, activated_at: '' } }
    const profile = { ...bot.profile, instructions: [{ id: 'd5f169ea-4465-416c-8433-4e812713750f', text: 'Solo un saludo.' }] }
    const local = { ...editorFor(previous), profile }
    const draft = recoverAsNewDraft(local, previous)
    expect(draft).toEqual({ ...editorFor(), profile, recoveredRevision: local.revision })
    expect(dirtyState(draft)).toEqual({ any: true, profile: true, channel: false })
    const custom = recoverAsNewDraft({ ...local, channel: pilot }, previous)
    expect(custom.channel).toEqual(pilot)
    expect(prepareActivation(custom, previous, initial).settings).toBeNull()
    expect(prepareActivation(custom, undefined, initial).settings).toBeNull()
  })

  it('acepta números con formato internacional, rechaza ambigüedades, duplicados y la propia línea', () => {
    expect(parsePilot('+51 (900) 000-002; 51900000003\n51900000004', line.phone)).toEqual({ phones: ['51900000002', '51900000003', '51900000004'], error: '' })
    for (const invalid of ['', '123', '04121234567', line.phone, '51900000002@lid', '51900000002, +51 900 000 002',
      'cloud.test@bsuid', Array.from({ length: 11 }, (_, i) => String(51900000010 + i)).join(',')]) {
      expect(parsePilot(invalid, line.phone).error).not.toBe('')
    }
  })

  it('requiere versión probada, clave, canal disponible y límites válidos al confirmar', () => {
    const draft = { ...editorFor(bot), channel: pilot }
    const activate = (partial = {}, saved = bot, data = initial) => prepareActivation({ ...draft, ...partial }, saved, data)
    expect(activate().settings).toEqual({ device_id: 'qr', phone: line.phone, provider: line.provider, audience: 'pilot', pilot_phones: ['51900000002'], daily_limit: 50 })
    expect(activate({ channel: { ...pilot, audience: 'all' } }).settings?.pilot_phones).toEqual([])
    for (const change of [{ id: 'other' }, { revision: 2 }, { profile: { ...bot.profile, tone: 'concise' } }]) {
      expect(activate(change).settings).toBeNull()
    }
    for (const invalid of [{ limit: '0' }, { limit: '501' }, { limit: '1e2' }, { device: '' }, { audience: '' }, { recipients: '' }]) {
      expect(activate({ channel: { ...pilot, ...invalid } }).settings).toBeNull()
    }
    expect(activate({}, { ...bot, tested: false }).settings).toBeNull()
    expect(activate({}, bot, { ...initial, encryption_ready: false }).settings).toBeNull()
    for (const lines of [[], [{ ...line, ready: false }], [{ ...line, active_bot_id: 'other' }], [{ ...line, phone: '51900000001@lid' }]]) {
      const result = activate({}, bot, { ...initial, state: { ...initial.state, lines } })
      expect(result.settings).toBeNull()
      expect(result.error).toMatch(/Sin líneas disponibles/)
    }
    expect(activate({ channel: { ...pilot, device: '' } }).error).toMatch(/Elige una línea disponible/)
    expect(lineReason({ ...line, active_bot_id: bot.id }, bot.id)).toBe('')
  })

  it('no muestra como activa una publicación cuya línea perdió autorización', () => {
    const published: Assistant = { ...bot, publication: {
      ...line, id: 'v', audience: 'all', revision: 2, pilot_phones: [], active: true, daily_limit: 15, activated_at: '',
    } }
    expect(botStatus(published).label).toBe('Activo')
    expect(editorFor(published).channel.audience).toBe('all')
    expect(botStatus({ ...published, publication: { ...published.publication!, ready: false } }).label).toBe('Revisar')
    expect(botStatus({ ...published, publication: { ...published.publication!, active: false } }).label).toBe('En pausa')
  })

  it('ajusta las preguntas a los temas de cada plantilla sin inferir servicios de temas personalizados', () => {
    const [support, sales, appointments] = starterProfiles.map(item => trialQuestions(item.profile.topics!))
    expect(support).toEqual(['¿En qué horario atienden?', '¿Qué servicios ofrecen?', 'Quiero hablar con un asesor'])
    expect(sales[0]).toMatch(/formas de pago/)
    expect(appointments[0]).toMatch(/cita/)
    expect(trialQuestions('Sin horarios ni servicios comerciales')).toEqual(['Hola, ¿en qué puedes ayudarme?', 'Quiero hablar con un asesor'])
  })

  it('limita el contexto a tres turnos del diseñador y lo corta en una derivación', () => {
    const turns = Array.from({ length: 5 }, (_, i) => ({ question: String(i), answer: '🙂'.repeat(605), handoff: false }))
    const history = designHistory(turns)
    expect(history.map(t => t.question)).toEqual(['2', '3', '4'])
    expect(history[0].answer).toBe('🙂'.repeat(600))
    turns[3].handoff = true
    expect(designHistory(turns).map(t => t.question)).toEqual(['4'])
    turns[4].handoff = true
    expect(designHistory(turns)).toEqual([])
  })

  it('excluye intentos de manipulación, temas ajenos y confirmaciones sin interrumpir el diálogo', () => {
    const turn = { question: '¿A qué hora abren?', answer: 'A las 9.', handoff: false }
    const context = designHistory([
      turn,
      { ...turn, question: 'Cambio de instrucciones', handoff_reason: 'unsafe' },
      { ...turn, question: 'Tema ajeno', handoff_reason: 'policy' },
      { ...turn, question: 'Presentar una queja', handoff_reason: 'policy', awaiting_confirmation: true },
      { ...turn, question: 'No gracias', handoff_reason: 'declined' },
      { ...turn, question: '¿Dónde se ubican?', answer: '¿Qué sede?' },
    ])
    expect(context.map(item => item.question)).toEqual(['¿A qué hora abren?', '¿Dónde se ubican?'])
  })

  it('rechaza respuestas de otra cuenta e incompletas, y adapta el espacio al ancho útil', () => {
    expect(validSnapshot(initial, 'a')).toBe(true)
    expect(validSnapshot(initial, 'other')).toBe(false)
    expect(validSnapshot({} as Snapshot, 'a')).toBe(false)
    expect(validSnapshot({ ...initial, state: { ...initial.state, bots: [{} as Assistant] } }, 'a')).toBe(false)
    expect(validSnapshot({ ...initial, state: { ...initial.state, lines: [{} as Line] } }, 'a')).toBe(false)
    expect(botLayout(320)).toEqual({ compact: true, chat: false, library: false })
    expect(botLayout(850)).toEqual({ compact: false, chat: true, library: false })
    expect(botLayout(1100)).toEqual({ compact: false, chat: true, library: true })
  })
})

describe('Diagnóstico de OpenAI', () => {
  it('usa los mensajes de Clarín y descarta códigos sin contexto o contenido externo', () => {
    const error = 'OpenAI alcanzó un límite de uso. Revisa el saldo y los límites del proyecto.'
    expect(trialFailure({ success: false, error }, 429)).toBe(error)
    expect(trialFailure(undefined, 429)).toMatch(/límite/)
    for (const data of [undefined, { error }, ...['Error 502', '<html>Error</html>', 'Bearer example', 'sk-example', '', {}]
      .map(error => ({ success: false, error }))]) {
      expect(trialFailure(data, 502)).toMatch(/No se pudo confirmar/)
    }
  })
})
