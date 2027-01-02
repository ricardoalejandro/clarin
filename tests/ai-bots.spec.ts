import { test, expect, type Page } from '@playwright/test'
import { starterProfiles, type Assistant, type Snapshot } from '../frontend/src/components/bots/botStudio'

test.setTimeout(120_000)
test.use({ serviceWorkers: 'block' })
const baseURL = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const account = 'bots-qa'
const designResult = ({ operation_id, engine }: { operation_id: string; engine: object }) => ({
  operation_id, engine, success: true, status: 'complete', account_id: account,
})
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: typeof name === 'string' })
const nav = (page: Page, name: RegExp) => page.getByRole('navigation', { name: 'Configurar agente' }).getByRole('button', { name })
const profile: Assistant['profile'] = {
  name: 'Luna · Atención', tone: 'friendly',
  memory_enabled: false, handoff_prompt: '', handoff_notice: '',
  personality: 'Saluda con calidez, responde en frases cortas y pregunta qué necesita la persona antes de sugerir un servicio.',
  topics: 'Horarios de atención, ubicación de las sedes, servicios y requisitos para una primera visita.',
  boundaries: 'Deriva los cambios de cita, reclamos y consultas que requieran revisar una cuenta.',
  knowledge: 'Atendemos de lunes a viernes, de 9 a 18 h, en nuestra sede de Miraflores. Para la primera visita solo hace falta una reserva previa.',
  examples: 'Cliente — ¿Abren los sábados?\nLuna — Los sábados descansamos. ¿Te vendría bien venir entre semana?',
}
const emptyUsage: Assistant['usage'] = { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null }
const defaultPrompt = 'Claro. Podemos pasar tu consulta al equipo. La respuesta puede tardar unos minutos. ¿Quieres que te comuniquemos con una persona?'
const missingHours = 'No tengo el horario confirmado. ' + defaultPrompt
const defaultNotice = 'Tu consulta quedó pendiente para el equipo. Una persona te responderá por aquí. Puede tardar unos minutos.'
const defaultLimits = {
  revision: 7, account_daily: 1000, private_daily: 1000,
  account_minute: 20, private_minute: 5, chat_ten_minutes: 8,
}

function fixture(empty: boolean): Snapshot {
  const line = { name: 'Sede Miraflores', phone: '51900000001', provider: 'whatsapp_cloud_api' as const, ready: true, device_id: 'api' }
  const qr = { name: 'Recepción', phone: '51900000002', provider: 'whatsapp_web' as const, ready: true, device_id: 'qr' }
  const publication = { ...line, active: true, id: 'live', audience: 'pilot' as const, pilot_phones: ['51900000009'], daily_limit: 100, revision: 3, activated_at: '2026-10-17T14:00:00Z' }
  const bot: Assistant = {
    id: 'luna', profile, revision: 3, tested: true, publication,
    usage: { requests: 27, sent: 24, handoffs: 3, incidents: 0, last_state: 'sent', last_at: '2026-10-18T14:00:00Z' },
  }
  return {
    account_id: account, model: 'gpt-6-luna', models: ['gpt-6-luna', 'gpt-6.1-terra', 'gpt-6.2-sol', 'gpt-6.3-astra'],
    encryption_ready: true, max_bots: 20, trial_limit: 1000, account_limit: 1000, limits: { ...defaultLimits },
    state: {
      configured: !empty, key_revision: empty ? 0 : 1, requests: empty ? 0 : 31, trials: empty ? 0 : 4,
      lines: [{ ...line, active_bot_id: empty ? '' : 'luna' }, qr],
      bots: empty ? [] : [
        bot,
        { ...bot, id: 'nora', profile: { ...profile, name: 'Nora · Reservas' }, publication: { ...publication, ...qr, id: 'paused', active: false }, usage: emptyUsage },
        { ...bot, id: 'sol', profile: { ...profile, name: 'Sol · Ventas' }, publication: null, tested: false, usage: emptyUsage },
      ],
    },
  }
}

async function openStudio(page: Page, width: number, mode: 'empty' | 'ready' | 'error' | 'denied' | 'private' | 'legacy' | 'intake' = 'ready') {
  await page.setViewportSize({ width, height: width >= 1024 ? 960 : width === 320 ? 640 : 844 })
  const payload = fixture(mode === 'empty')
  const data = payload.state
  if (mode === 'intake') {
    const id = 'd9012601-05e2-4cac-9423-909d02f92ff7'
    const activity_id = 'c9012601-05e2-4cac-9423-909d02f92ff7'
    data.bots = [{
      ...data.bots[0], publication: null, tested: false, profile: {
        ...profile, voice: 'nueva_acropolis@1.0.0-propuesta.1', tone: 'inherit',
        instructions: [{id, text: 'Recoge los datos cuando la persona quiera participar.'}],
        request_policy: {enabled: true, purpose: 'event_interest', instruction_ids: [id],
          required: ['full_name', 'email', 'participation_date'], optional: ['age','mobile'], allow_companions: true,
          shared_when_explicit: ['email','participation_date']},
        sessions: [
          {id:'f9012601-05e2-4cac-9423-909d02f92ff7',activity_id,title:'Taller de prueba',starts_at:'2099-01-10T18:30:00-05:00'},
          {id:'a9012601-05e2-4cac-9423-909d02f92ff7',activity_id,title:'Taller de prueba',starts_at:'2099-01-12T20:00:00-05:00'},
        ],
      }
    }]
  }
  if (mode === 'legacy') data.bots[0].profile = { ...profile, handoff_mode: 'direct', handoff_notice: 'Te responderemos por aquí en unos minutos.' }
  if (mode === 'private') {
    data.lines = []
    data.bots = [{
      ...data.bots[0], profile: { ...profile, ...starterProfiles[0].profile, knowledge: 'test', examples: '' },
      tested: false, publication: null, usage: emptyUsage,
    }]
  }
  const questions: { question: string; history: { question: string; answer: string }[] }[] = []
  const designs: { profile: Assistant['profile']; question: string; history: { question: string; answer: string }[] }[] = []
  const server = '2026-12-30T16:11:00Z'
  const pause = { changed_at: '2026-12-30T07:12:47Z', pause_until: '2026-12-31T07:12:47Z' }
  const controls = [
    { id: 'ana', name: 'Ana Torres', phone: '51900000009', state: 'automatic', version: 'a'.repeat(64) },
    { ...pause, id: 'leo', name: 'Leonardo Núñez', phone: '51900000010', state: 'handoff', version: 'b'.repeat(64), handoff_reason: 'accepted', handoff_status: 'notified' },
    { ...pause, id: 'carla', name: 'Carla Mendoza', phone: '51900000011', state: 'human', version: 'c'.repeat(64) },
    { id: 'pedro', name: 'Pedro Marín', phone: '51900000012', state: 'protected', version: 'd'.repeat(64) },
    { id: 'eva', name: 'Eva Vidal', phone: '51900000013', state: 'excluded', version: 'f'.repeat(64) },
  ]
  if (data.bots[0]?.publication) data.bots[0].publication.pilot_phones = controls.map(item => item.phone)
  const actions: string[] = []
  const limitWrites: unknown[] = []
  const external: string[] = []
  const errors: string[] = []
  let status = mode === 'denied' ? 403 : mode === 'error' ? 503 : 200
  page.on('pageerror', error => errors.push(error.message))
  await page.routeWebSocket('**/*', socket => socket.onMessage(() => {}))
  await page.route('**/*', async route => {
    const url = new URL(route.request().url())
    if (url.origin !== new URL(baseURL).origin && !url.pathname.startsWith('/api/')) {
      if (/openai|facebook|whatsapp/.test(url.hostname)) external.push(url.hostname)
      return route.abort()
    }
    if (!url.pathname.startsWith('/api/')) return route.continue()
    const path = url.pathname
    let result: unknown = { success: true }
    if (path === '/api/me') result = {
      success: true,
      user: { id: 'bot-qa', account_id: account, account_name: 'Casa Verde', username: 'bot_qa', display_name: 'Andrea Torres', role: 'admin', is_admin: true, is_super_admin: false, subscription_active: true, subscription_status: 'active', permissions: ['chats', 'bots'], kommo_enabled: false },
      accounts: [{ account_id: account, account_name: 'Casa Verde', role: 'admin', is_default: true }],
    }
    else if (path === '/api/settings/lead-policy') result = { success: true, policy: { account_id: account, leads_enabled: true, lead_automation_enabled: false, leads_policy_version: 1 } }
    else if (path === '/api/notifications') result = { success: true, notifications: [], unread_count: 0 }
    else if (path.startsWith('/api/ai-bots')) {
      const req = route.request()
      if (status !== 200) return route.fulfill({ status, headers: { 'X-Clarin-Response': '1' }, json: { success: false, error: 'No se pudo comprobar el acceso.' } })
      expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
      if (req.method() === 'GET') result = payload
      else {
        const body = req.postDataJSON()
        const [, , , id, action] = path.split('/')
        const bot = data.bots.find(b => b.id === id)
        if (path === '/api/ai-bots/limits') {
          expect(req.method()).toBe('PUT')
          expect(body.confirmed).toBe(true)
          expect(body.revision).toBe(payload.limits!.revision)
          limitWrites.push(body)
          actions.push('limits')
          if (body.agent) {
            const published = data.bots.find(item => item.id === body.agent.bot_id)?.publication
            expect(published?.id).toBe(body.agent.publication_id)
            expect(published?.daily_limit).toBe(body.agent.previous_daily_limit)
            published!.daily_limit = body.agent.daily_limit
          }
          payload.limits = {
            revision: body.revision + 1, account_daily: body.account_daily, private_daily: body.private_daily,
            account_minute: body.account_minute, private_minute: body.private_minute, chat_ten_minutes: body.chat_ten_minutes,
          }
          payload.account_limit = body.account_daily
          payload.trial_limit = body.private_daily
          result = { success: true, account_id: account }
        } else if (action === 'exclusions') {
          expect(body).toEqual({ action: 'view' })
          result = { account_id: account, bot_id: id, phones: ['51900000013'], limit: 500, version: 'a'.repeat(64) }
        } else if (action === 'conversations') {
          const chat = path.split('/')[5]
          expect(body.publication_id).toBe('live')
          if (chat) {
            const row = controls.find(item => item.id === chat)!
            expect(body.confirmed).toBe(true)
            expect(row.version).toEqual(body.version)
            actions.push(body.action)
            row.state = body.action === 'takeover' ? 'paused' : 'automatic'
            row.version = 'e'.repeat(64)
          }
          const term = (body.search || '').toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '')
          const number = term.replace(/[^0-9]/g, '')
          const conversations = controls.filter(row => {
            const attention = ['handoff', 'human', 'paused'].includes(row.state) ? 'team' : row.state === 'protected' ? 'review' : row.state
            const matches = row.name.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').includes(term) ||
              (number.length > 0 && row.phone.includes(number))
            return matches && (!body.filter || body.filter === attention) && (!body.phone || row.phone === body.phone)
          }).map(row => ({ ...row, last_at: '2026-12-30T15:45:00Z' }))
          result = { account_id: account, publication_id: 'live', conversations, server_time: server }
        } else if (id === 'openai') {
          actions.push('key')
          data.configured = !!body.key
          data.key_revision++
        } else if (id === 'design') {
          expect(req.method()).toBe('POST')
          expect(Object.keys(body).sort()).toEqual([
            'history', 'key_revision', 'profile', 'question', 'engine', 'operation_id', ...(body.bot_id ? ['bot_id','revision'] : []),
          ].sort())
          expect(body.operation_id).toMatch(/^[a-f0-9-]{36}$/)
          expect(body.engine).toEqual({ model: 'gpt-6.3-astra', effort: 'max' })
          if (body.bot_id) expect(body.revision).toBe(data.bots.find(b => b.id === body.bot_id)?.revision)
          expect(body.key_revision).toBe(data.key_revision)
          designs.push(body)
          actions.push('design')
          data.requests++
          data.trials++
          const next = { ...body.profile, ...profile, examples: body.profile.examples, name: 'Inés', tone: designs.length === 1 ? 'friendly' : 'professional' }
          result = { ...designResult(body), proposal: { message: designs.length === 1 ? '¿Quieres ajustar el tono?' : 'Te propongo un tono profesional.', profile: next } }
        } else if (action === 'test' && bot) {
          actions.push('test')
          questions.push({ question: body.question, history: body.history })
          const request = body.question === 'Quiero hablar con un asesor'
          const pending = body.awaiting_confirmation && body.confirmation_token === 'synthetic-trial-token'
          const ambiguous = !!pending && body.question === 'ok'
          const accepted = !!pending && ['Sí', 'Sí, por favor'].includes(body.question)
          const declined = !!pending && body.question === 'No, gracias'
          const policy = body.question === 'Solicito un reembolso'
          const local = body.question === 'STOP'
          const missing = bot.profile.knowledge === 'test' && body.question === '¿En qué horario atienden?'
          const prompt = request || ambiguous || policy || missing
          const clarify = !pending && body.question === 'Sí'
          const outcome = local ? 'opt_out' : accepted ? 'accepted' : declined ? 'declined' : prompt ? 'offer' : clarify ? 'clarify' : 'answer'
          if (!local) {
            data.requests++
            data.trials++
          }
          if (outcome === 'answer' || outcome === 'clarify') bot.tested = true
          const answer = '¡Hola! Te atendemos de lunes a viernes, de 9 a 18 h, en la sede de Miraflores. ¿Qué día te gustaría venir?'
          const text = local ? '' : missing ? missingHours : prompt ? bot.profile.handoff_prompt || defaultPrompt :
            declined ? 'Entendido, seguimos por aquí. ¿En qué puedo ayudarte?' : accepted ? bot.profile.handoff_notice || defaultNotice :
              clarify ? '¿A qué te refieres?' : answer
          const handoff_reason = local || accepted || declined ? outcome : request || ambiguous ? 'requested' : policy ? 'policy' : undefined
          result = { local, outcome, knowledge_version: local ? undefined : 'f'.repeat(64), confirmation_token: prompt ? 'synthetic-trial-token' : undefined,
            reply: { text, handoff: accepted || local, awaiting_confirmation: prompt || undefined, handoff_reason } }
        } else if (action === 'activate' && bot) {
          actions.push('activate')
          expect(body.limits_revision).toBe(payload.limits?.revision)
          expect(body.settings.confirmed).toBe(true)
          bot.publication = { ...body.settings, model: bot.profile.model || payload.model, id: 'new-live', active: true, ready: true, revision: bot.revision, name: 'Recepción', activated_at: '2026-10-18T14:00:00Z' }
        } else if (action === 'pause' && bot?.publication) {
          actions.push('pause')
          bot.publication.active = false
        } else if (body.profile) {
          actions.push('save')
          const updated = bot || { id: 'nuevo', profile, revision: 0, publication: null, tested: false, usage: emptyUsage }
          Object.assign(updated, { profile: body.profile, revision: updated.revision + 1, tested: false })
          if (!bot) data.bots.push(updated)
          result = { bot_id: updated.id }
        }
      }
    } else if (route.request().method() !== 'GET' && /messages|whatsapp|send/.test(path)) external.push(path)
    return route.fulfill({ json: result })
  })
  await page.context().addCookies([{ name: 'auth-token', value: 'synthetic-bots-session', url: baseURL, httpOnly: true, sameSite: 'Lax' }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'synthetic-bots-session')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:pwa-install-dismissed-until', String(Date.now() + 86400000))
  })
  await page.goto(baseURL + '/dashboard/bots', { waitUntil: 'domcontentloaded', timeout: 90_000 })
  await expect(page.getByRole('heading', { name: 'Clarín Agents' })).toBeVisible({ timeout: 25000 })
  await expect(status !== 200 ? button(page, 'Volver a intentar') : page.getByLabel('Nombre del agente')).toBeVisible({ timeout: 10000 })
  return { actions, data, payload, limitWrites, questions, designs, status: (next: number) => { status = next }, verify: () => { expect(errors).toEqual([]); expect(external).toEqual([]) } }
}

async function openStudioFromTemplates(page: Page) {
  const fixture = await openStudio(page, 1440)
  await page.route('**/api/document-templates?*', route => route.fulfill({ json: { success: true, templates: [], total: 0, has_more: false, next_cursor: '' } }))
  await page.getByRole('link', { name: 'Plantillas', exact: true }).click()
  await expect(page).toHaveURL(baseURL + '/dashboard/documents')
  await expect(page.getByRole('heading', { name: 'Plantillas', exact: true })).toBeVisible()
  await page.getByRole('link', { name: 'Agentes IA', exact: true }).click()
  await expect(page.getByLabel('Nombre del agente')).toBeVisible()
  return fixture
}

test('Agentes · protege la edición al usar Atrás y respeta la salida confirmada', async ({ page }) => {
  const fixture = await openStudioFromTemplates(page)
  const name = page.getByLabel('Nombre del agente')
  await name.fill('Atención de prueba')
  await page.goBack()
  const prompt = page.getByRole('dialog', { name: '¿Salir sin guardar?' })
  await expect(prompt).toBeVisible()
  await expect(page).toHaveURL(baseURL + '/dashboard/bots')
  await page.keyboard.press('Escape')
  await expect(prompt).toBeHidden()
  await expect(name).toHaveValue('Atención de prueba')
  await page.goBack()
  await prompt.getByRole('button', { name: 'Salir sin guardar', exact: true }).click()
  await expect(page).toHaveURL(baseURL + '/dashboard/documents')
  expect(fixture.actions).toEqual([])
  fixture.verify()
})

test('Agentes · Atrás protege la fila de instrucciones antes de guardarla en el borrador', async ({ page }) => {
  const fixture = await openStudioFromTemplates(page)
  await nav(page, /Instrucciones/).click()
  await button(page, 'Añadir instrucción').click()
  const row = page.getByRole('textbox', { name: 'Instrucción', exact: true })
  const text = 'Pregunta por el horario antes de reservar.'
  await row.fill(text)
  await page.goBack()
  const prompt = page.getByRole('dialog', { name: '¿Salir sin guardar?' })
  await expect(prompt).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(1)
  await page.keyboard.press('Escape')
  await expect(prompt).toBeHidden()
  await expect(row).toBeFocused()
  await expect(row).toHaveValue(text)
  await expect(page).toHaveURL(baseURL + '/dashboard/bots')
  await page.goBack()
  await prompt.getByRole('button', { name: 'Salir sin guardar', exact: true }).click()
  await expect(page).toHaveURL(baseURL + '/dashboard/documents')
  expect(fixture.actions).toEqual([])
  fixture.verify()
})

async function capture(page: Page, name: string) {
  await page.evaluate(() => document.fonts.ready)
  const overflow = await page.evaluate(() => {
    const root = document.querySelector<HTMLElement>('[data-bot-studio]')!
    return [document.documentElement.scrollWidth - innerWidth, root.scrollWidth - root.clientWidth, root.getBoundingClientRect().bottom - innerHeight]
  })
  for (const value of overflow) expect(value, 'La pantalla debe caber en la ventana').toBeLessThanOrEqual(1)
  const target = process.env.CLARIN_BOTS_CAPTURE_DIR
  if (target) await page.screenshot({ path: target + '/bots-' + name + '.png', animations: 'disabled', style: 'nextjs-portal { display: none !important }' })
}

for (const width of [1900, 1440, 1024, 768, 375, 320]) test('Configurar por chat y elegir modelo sin publicar a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width, 'private')
  await button(page, 'Nuevo agente').click()
  const name = page.getByLabel('Nombre del agente')
  const designer = page.getByRole('region', { name: 'Configuración por chat' })
  const composer = designer.getByLabel('Instrucciones para configurar el asistente')
  const radio = page.getByRole('radio', { name: /Terra/ })
  await radio.locator('..').click()
  await expect(radio).toBeChecked()
  if (!await designer.isVisible()) await button(page, 'Configurar por chat').click()
  await expect(designer).toContainText('GPT-6.1 Terra')
  await capture(page, 'configurar-' + width)
  const first = 'Crea a Inés para atender preguntas en Miraflores de lunes a viernes de 9 a 18 h.'
  await composer.fill(first)
  await composer.press('Enter')
  const apply = button(page, 'Aplicar al borrador')
  await expect(apply).toBeVisible()
  expect(app.designs[0]).toMatchObject({ question: first, profile: { name: '', model: 'gpt-6.1-terra' }, history: [] })
  if (await name.isVisible()) await expect(name).toHaveValue('')
  await composer.fill('Prefiero un tono profesional')
  await composer.press('Enter')
  await expect(designer).toContainText('Te propongo un tono profesional.')
  expect(app.designs[1]).toMatchObject({ profile: { name: 'Inés', model: 'gpt-6.1-terra' }, history: [{ question: first, answer: '¿Quieres ajustar el tono?' }] })
  await expect(apply).toBeInViewport()
  await capture(page, 'propuesta-' + width)
  await designer.locator('summary').click()
  await expect(designer.locator('dd').filter({ hasText: 'Profesional' })).toBeVisible()
  await apply.click()
  await expect(page.getByLabel(/^Información verificada/)).toHaveValue(profile.knowledge)
  await nav(page, /Perfil/).click()
  await expect(name).toHaveValue('Inés')
  await expect(button(page, 'Profesional')).toHaveAttribute('aria-pressed', 'true')
  expect(app.actions).toEqual(['design', 'design'])
  await button(page, /^Guardar/).click()
  const trial = page.getByRole('region', { name: 'Prueba privada' })
  await expect(trial).toBeVisible()
  await expect(trial).toContainText('GPT-6.1 Terra')
  await expect(trial.getByRole('log')).not.toContainText(first)
  const bot = app.data.bots.find(b => b.id === 'nuevo')!
  expect(bot.profile).toMatchObject({ name: 'Inés', model: 'gpt-6.1-terra', tone: 'professional' })
  expect(bot.tested).toBe(false)
  await trial.getByLabel('Pregunta de prueba').fill('¿Cuándo puedo ir?')
  await trial.getByLabel('Pregunta de prueba').press('Enter')
  await expect(trial.getByRole('log')).toContainText('Miraflores')
  expect(app.questions[0].history).toEqual([])
  expect(app.actions).toEqual(['design', 'design', 'save', 'test'])
  expect(bot.tested).toBe(true)
  expect(bot.publication).toBeNull()
  await button(page, 'Cómo vincular WhatsApp por QR').click()
  await expect(page.getByRole('link', { name: 'Abrir Dispositivos' })).toHaveAttribute('href', '/dashboard/settings?tab=devices')
  await expect(page.getByText(/QR WhatsApp Web ya está seleccionado/)).toBeVisible()
  await expect(button(page, 'Activar para pruebas')).toBeDisabled()
  await capture(page, 'sin-linea-' + width)
  await nav(page, /Perfil/).click()
  await page.getByRole('radio', { name: /Sol/ }).locator('..').click()
  await button(page, /^Guardar( borrador)?$/).click()
  await expect(trial).toContainText('GPT-6.2 Sol')
  await expect(trial.getByRole('log')).not.toContainText('Miraflores')
  expect(bot.tested).toBe(false)
  expect(app.data.bots[0].profile.model).toBeUndefined()
  app.verify()
})

for (const width of [1440, 320]) test('Revisión profunda con captura y aprobación de solicitudes a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  const published = structuredClone(app.data.bots[0].publication)
  const review = page.getByRole('region', { name: 'Configuración por chat' })
  const image = 'b2a61c2b-b030-40bd-830f-22c0745527ac'
  const rule = { id: '6f695120-4d05-4257-ac5c-248feaa00616', text: 'Recibe nombre, correo y fecha cuando quieran participar.' }
  const policy = {
    enabled: true, purpose: 'event_interest', instruction_ids: [rule.id], required: ['full_name', 'email', 'participation_date'],
    optional: [], allow_companions: false, shared_when_explicit: [],
  }
  let post = 0
  let status: ReturnType<typeof designResult>
  await page.route('**/api/ai-bots/design/**', async route => {
    const req = route.request()
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
    const path = new URL(req.url()).pathname
    if (path.endsWith('/attachments')) {
      expect(req.method()).toBe('POST')
      expect(req.postDataBuffer()?.includes('privada.png')).toBe(false)
      return route.fulfill({ json: { success: true, account_id: account, id: image, size: 86 } })
    }
    if (req.method() === 'POST') {
      post++
      expect(path).toBe('/api/ai-bots/design/reviews')
      const body = req.postDataJSON()
      expect(body).toMatchObject({
        engine: { model: 'gpt-6.3-astra', effort: 'max' }, attachments: [image], deep_review_confirmed: true,
        bot_id: app.data.bots[0].id, revision: app.data.bots[0].revision,
      })
      status = designResult(body)
      return route.fulfill({ status: 202, json: { ...status, status: 'reviewing', rules: 'running', scenarios: 'running' } })
    }
    expect(req.method()).toBe('GET')
    expect(path).toBe('/api/ai-bots/design/reviews/' + status.operation_id)
    return route.fulfill({ json: { ...status, status: 'partial', missing: 'scenarios', detail: 'Se agotó el tiempo.',
      rules: 'complete', scenarios: 'failed', proposal: { message: 'Revisa los datos necesarios.',
        profile: { ...app.data.bots[0].profile, instructions: [rule], request_policy: policy } },
    } })
  })
  await button(page, 'Configurar con IA').click()
  const input = review.getByLabel('Instrucciones para configurar el asistente')
  await input.fill('Pide el nombre completo, el correo y la fecha para recibir una solicitud de participación.')
  await button(page, 'Ampliar editor').click()
  await expect(input).toBeFocused()
  await button(page, 'Contraer editor').click()
  const png = await page.evaluate(() => document.createElement('canvas').toDataURL('image/png').split(',')[1])
  await review.getByLabel('Seleccionar capturas').setInputFiles({ name: 'privada.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') })
  await expect(review.getByText(/Oculta los datos personales/)).toBeVisible()
  await button(page, 'Ampliar captura 1').click()
  const preview = page.getByRole('dialog', { name: 'Captura 1' })
  await expect(preview).toBeVisible()
  await button(page, 'Ver en tamaño real').click()
  await page.keyboard.press('Escape')
  await expect(preview).toBeHidden()
  expect(post).toBe(0)
  await button(page, 'Revisión profunda').click()
  await expect(review.getByText(/Falta completar/)).toContainText('Conversaciones de prueba')
  await review.getByText('Revisar 2 cambios').click()
  await review.getByLabel('Incluir instrucción 1').uncheck()
  await expect(button(page, 'Aplicar al borrador')).toBeDisabled()
  await review.getByLabel('Incluir instrucción 1').check()
  await button(page, 'Aplicar al borrador').click()
  await expect(button(page, /^Guardar/)).toBeDisabled()
  await page.getByRole('checkbox', { name: 'He revisado los datos y coinciden con mis instrucciones' }).check()
  await button(page, /^Guardar/).click()
  await expect.poll(() => app.actions).toEqual(['save'])
  expect(post).toBe(1)
  expect(app.data.bots[0].profile.request_policy).toEqual(policy)
  expect(app.data.bots[0].publication).toEqual(published)
  expect(app.data.bots[0].tested).toBe(false)
  app.verify()
})

test('La primera clave mantiene las instrucciones sin enviarlas y su reemplazo limpia el contexto', async ({ page }) => {
  const app = await openStudio(page, 1440, 'empty')
  const composer = page.getByLabel('Instrucciones para configurar el asistente')
  const pending = 'Quiero un asistente para una academia de idiomas'
  const dialog = page.getByRole('dialog')
  await composer.fill(pending)
  await expect(button(page, 'Enviar instrucciones a OpenAI')).toBeDisabled()
  await button(page, 'Conectar').click()
  await expect(dialog).toContainText('todos los asistentes de esta cuenta')
  await dialog.getByLabel('Clave de API').fill('sk-' + 'y'.repeat(24))
  await button(page, 'Guardar clave').click()
  await expect(dialog).toHaveCount(0)
  await expect(composer).toHaveValue(pending)
  expect(app.actions).toEqual(['key'])
  await composer.press('Enter')
  await expect(button(page, 'Aplicar al borrador')).toBeEnabled()
  await button(page, 'OpenAI · Clave compartida de la cuenta').click()
  await dialog.getByLabel('Nueva clave de API').fill('sk-' + 'z'.repeat(24))
  await dialog.getByRole('checkbox').check()
  await button(page, 'Reemplazar clave').click()
  await expect(dialog).toHaveCount(0)
  await expect(button(page, 'Aplicar al borrador')).toHaveCount(0)
  await expect(page.getByRole('log')).not.toContainText(pending)
  expect(app.actions).toEqual(['key', 'design', 'key'])
  app.verify()
})

test('Volver de Dispositivos conserva el borrador y exige elegir el número QR', async ({ page }) => {
  const app = await openStudio(page, 1440, 'private')
  const name = page.getByLabel('Nombre del agente')
  await name.fill('Mi borrador local')
  await nav(page, /WhatsApp/).click()
  const link = page.getByRole('link', { name: 'Abrir Dispositivos' })
  await expect(link).toHaveAttribute('target', '_blank')
  await link.evaluate(el => el.addEventListener('click', event => event.preventDefault(), { once: true }))
  await link.click()
  app.data.lines.push(fixture(true).state.lines[1])
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  const line = page.getByRole('radio', { name: /Recepción/ })
  await expect(line).not.toBeChecked()
  await line.locator('..').click()
  await expect(page.getByText(/Una vez activado/)).toContainText('+51900000002')
  await nav(page, /Perfil/).click()
  await expect(name).toHaveValue('Mi borrador local')
  expect(app.actions).toEqual([])
  app.verify()
})

test('Un error del configurador permite reintentar y una propuesta antigua nunca pisa una edición manual', async ({ page }) => {
  const app = await openStudio(page, 1440)
  await button(page, 'Configurar con IA').click()
  const composer = page.getByLabel('Instrucciones para configurar el asistente')
  const name = page.getByLabel('Nombre del agente')
  const text = 'Quiero cambiar el tono'
  await page.route('**/api/ai-bots/design', route => route.fulfill({ status: 502, contentType: 'text/html', body: '<html>Bad gateway</html>' }), { times: 1 })
  await composer.fill(text)
  await composer.press('Enter')
  await expect(page.getByRole('region', { name: 'Configuración por chat' }).getByRole('alert')).toContainText('No se pudo confirmar')
  await expect(composer).toHaveValue(text)
  await composer.press('Enter')
  const apply = button(page, 'Aplicar al borrador')
  await expect(apply).toBeEnabled()
  await name.fill('Cambio local')
  await expect(apply).toBeDisabled()
  await expect(page.getByText(/El borrador cambió/)).toBeVisible()
  await button(page, 'Nuevo agente').click()
  await button(page, 'Cancelar').click()
  await composer.fill('Mantén mi nombre')
  await composer.press('Enter')
  await expect(apply).toBeEnabled()
  expect(app.designs[1]).toMatchObject({ profile: { name: 'Cambio local' }, history: [] })
  await button(page, 'Descartar').click()
  await expect(name).toHaveValue('Cambio local')
  expect(app.actions).toEqual(['design', 'design'])
  app.verify()
})

for (const width of [1440, 375, 320]) test('Control humano por conversación a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  await button(page, 'Conversaciones del agente').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Ana Torres')
  await expect(dialog).toContainText('Pausa de seguridad')
  const person = (name: string) => dialog.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Abrir chat de ' + name }) })
  await expect(person('Pedro').getByRole('button', { name: /Reanudar|Tomar control|Mantener pausa/ })).toHaveCount(0)
  await expect(person('Pedro').getByRole('button', { name: 'Memoria' })).toBeVisible()
  await expect(person('Leonardo')).toContainText('El cliente aceptó el pase al equipo')
  await expect(person('Leonardo')).toContainText('Aviso enviado')
  await expect(person('Leonardo')).toContainText('Hasta mañana, 02:12')
  await expect(person('Leonardo')).toContainText('Último mensaje hoy, 10:45')
  await expect(person('Pedro').getByRole('link')).toHaveAttribute('href', '/dashboard/chat-api?open=pedro&device=api')
  await expect(person('Carla').getByRole('button', { name: 'Mantener pausa' })).toHaveCount(0)
  const filters = dialog.getByRole('group', { name: 'Filtrar conversaciones' })
  await filters.getByRole('button', { name: 'Excluidas' }).click()
  await expect(dialog.getByRole('listitem')).toHaveCount(1)
  await expect(person('Eva').getByRole('button', { name: 'Ver excepción' })).toBeVisible()
  await expect(person('Eva').getByRole('button', { name: /Reanudar|Tomar control|Mantener pausa/ })).toHaveCount(0)
  await person('Eva').getByRole('button', { name: 'Ver excepción' }).click()
  await expect(dialog).toContainText('¿Quitar +51900000013 de las excepciones?')
  await dialog.getByRole('button', { name: 'Cancelar' }).click()
  await page.keyboard.press('Escape')
  await expect(person('Eva')).toBeVisible()
  await filters.getByRole('button', { name: 'Equipo' }).click()
  await expect(dialog.getByRole('listitem')).toHaveCount(2)
  await person('Carla').getByRole('button', { name: 'Opciones de Carla Mendoza' }).click()
  await expect(person('Carla')).toContainText('Desde hoy, 02:12')
  await person('Carla').getByRole('button', { name: 'Mantener pausa' }).click()
  await expect(dialog).toContainText('hasta que un administrador')
  await page.keyboard.press('Escape')
  await filters.getByRole('button', { name: 'Todas' }).click()
  await expect(dialog.getByRole('listitem')).toHaveCount(5)
  expect(await dialog.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1)
  await capture(page, 'control-' + width)
  await person('Ana').getByRole('button', { name: 'Tomar control' }).click()
  await expect(dialog.getByRole('link', { name: /Abrir chat de Ana/ })).toHaveAttribute('href', '/dashboard/chat-api?open=ana&device=api')
  await expect(dialog).toContainText('hasta que un administrador')
  await capture(page, 'control-confirmar-' + width)
  expect(app.actions).toEqual([])
  await dialog.getByRole('button', { name: 'Tomar control' }).click()
  await expect(person('Ana')).toContainText('Pausa manual')
  await person('Ana').getByRole('button', { name: 'Reanudar' }).click()
  await expect(dialog).toContainText('solo responderá a mensajes nuevos')
  await button(page, 'Reanudar agente').click()
  await expect(person('Ana')).toContainText('Atención automática activa')
  const search = dialog.getByLabel('Buscar por nombre o teléfono')
  await search.fill('nunez')
  await expect(dialog.getByRole('listitem')).toHaveCount(1)
  await expect(person('Leonardo')).toBeVisible()
  await search.fill('+51 900 000 012')
  await expect(person('Pedro')).toBeVisible()
  await search.fill('+51 900 000 010')
  await expect(dialog.getByRole('listitem')).toHaveCount(1)
  await expect(dialog).toContainText('Leonardo')
  await search.fill('51911111111')
  await expect(dialog).toContainText('No hay coincidencias')
  await button(page, 'Limpiar búsqueda').click()
  await expect(person('Carla')).toBeVisible()
  app.status(403)
  await button(page, 'Actualizar lista').click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByLabel('Nombre del agente')).toHaveCount(0)
  expect(app.actions).toEqual(['takeover', 'resume'])
  app.verify()
})

for (const width of [1440, 1280, 1024, 768, 375, 320]) test('Perfil y canal seguro a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  await capture(page, 'perfil-' + width)
  const testTab = nav(page, /Prueba/)
  if (await testTab.isVisible()) await testTab.click()
  await page.getByLabel('Pregunta de prueba').fill('Hola, ¿cuál es su horario de atención?')
  await button(page, 'Enviar prueba a OpenAI').click()
  await expect(page.getByRole('log')).toContainText('Miraflores')
  await expect(page.getByRole('log', { name: 'Mensajes de prueba' })).toHaveAttribute('tabindex', '0')
  await capture(page, 'prueba-' + width)
  await nav(page, /WhatsApp|Canal/).click()
  await expect(button(page, /^Solo pruebas/)).toHaveAttribute('aria-pressed', 'true')
  await capture(page, 'canal-' + width)
  await button(page, /^Todos/).click()
  await button(page, 'Actualizar').click()
  const confirm = page.getByRole('dialog')
  await expect(confirm).toContainText('OpenAI cobra')
  await expect(confirm).toContainText('12,000 tokens')
  await expect(confirm).toContainText('75 %')
  await expect(confirm).toContainText('8 mensajes relevantes')
  await capture(page, 'confirmacion-' + width)
  expect(app.actions).toEqual(['test'])
  await page.keyboard.press('Escape')
  await expect(confirm).toHaveCount(0)
  await button(page, 'Actualizar').click()
  await button(page, 'Activar en todos los chats privados').click()
  await expect(confirm).toHaveCount(0)
  expect(app.data.bots[0].publication?.pilot_phones).toEqual([])
  await button(page, 'Pausar').click()
  await confirm.getByRole('button', { name: 'Pausar', exact: true }).click()
  await expect(confirm).toHaveCount(0)
  expect(app.actions).toEqual(['test', 'activate', 'pause'])
  app.verify()
})
for (const width of [1440, 375]) test('Crear, probar y activar solo números piloto por QR a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width, 'empty')
  await capture(page, 'inicio-' + width)
  await button(page, 'Conectar OpenAI').click()
  const dialog = page.getByRole('dialog')
  const input = dialog.getByLabel('Clave de API')
  await expect(input).toHaveAttribute('type', 'password')
  await expect(input).toBeFocused()
  await capture(page, 'openai-' + width)
  const fake = 'sk-' + 'x'.repeat(24)
  await input.fill(fake)
  await button(page, 'Guardar clave').click()
  await expect(dialog).toHaveCount(0)
  await expect(button(page, 'OpenAI · Clave compartida de la cuenta')).toBeVisible()
  expect(await page.evaluate(() => JSON.stringify([sessionStorage, localStorage]))).not.toContain(fake)
  await button(page, 'Atención').click()
  await page.getByLabel('Nombre del agente').fill('Luna')
  await button(page, /^Guardar/).click()
  await page.getByLabel(/^Información verificada/).fill(profile.knowledge)
  await button(page, /^Guardar/).click()
  await nav(page, /WhatsApp|Canal/).click()
  await expect(button(page, 'Activar para pruebas')).toBeDisabled()
  const trial = nav(page, /Prueba/)
  if (await trial.isVisible()) await trial.click()
  await page.getByLabel('Pregunta de prueba').fill('¿Cuándo puedo visitarlos?')
  await button(page, 'Enviar prueba a OpenAI').click()
  await expect(page.getByRole('log')).toContainText('Miraflores')
  if (await trial.isVisible()) await button(page, /Elegir línea/).click()
  await expect(button(page, /Elegir línea/)).toHaveCount(0)
  await page.getByText('Recepción', { exact: true }).click()
  const contacts = page.getByLabel(/^Números de prueba/)
  await contacts.fill('+51 900 000 002')
  await expect(button(page, 'Activar para pruebas')).toBeDisabled()
  await contacts.fill('+51 900 000 004')
  await capture(page, 'solo-pruebas-' + width)
  await button(page, 'Activar para pruebas').click()
  await expect(dialog).toContainText('WhatsApp QR')
  await expect(dialog).toContainText('Solo responderá a +51900000004')
  await dialog.getByRole('button', { name: 'Activar para pruebas' }).click()
  await expect(dialog).toHaveCount(0)
  expect(app.actions).toEqual(['key', 'save', 'save', 'test', 'activate'])
  expect(app.data.bots[0].profile.handoff_mode).toBe('confirm')
  expect(app.data.bots[0].publication).toMatchObject({ provider: 'whatsapp_web', audience: 'pilot', pilot_phones: ['51900000004'] })
  app.verify()
})

for (const width of [1900, 375]) test('Prueba sin datos de horarios ni líneas a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width, 'private')
  const trial = nav(page, /Prueba/)
  const input = page.getByLabel('Pregunta de prueba')
  const log = page.getByRole('log', { name: 'Mensajes de prueba' })
  const handoff = log.getByText('Derivación simulada al equipo')
  const hours = '¿En qué horario atienden?'
  if (await trial.isVisible()) await trial.click()
  else await nav(page, /WhatsApp/).click()
  await input.fill('Solicito un reembolso')
  await input.press('Enter')
  await expect(log).toContainText(defaultPrompt)
  await expect(handoff).toHaveCount(0)
  await expect(button(page, 'Sí, por favor')).toBeVisible()
  await expect(log).not.toContainText('24 h')
  await expect(button(page, /Elegir línea/)).toHaveCount(0)
  expect(app.data.bots[0].tested).toBe(false)
  await button(page, 'Reiniciar prueba').click()
  await button(page, hours).click()
  await expect(input).toHaveValue(hours)
  await input.press('Enter')
  await expect(log).toContainText(missingHours)
  await expect(log).toContainText('Ofrece atención humana')
  expect(app.data.bots[0].tested).toBe(false)
  await expect(handoff).toHaveCount(0)
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('')
  await expect(button(page, /Elegir línea/)).toHaveCount(0)
  if (width === 1900) {
    await expect(page.getByText('Sin líneas disponibles para activar.')).toBeVisible()
    await expect(button(page, 'Activar para pruebas')).toBeDisabled()
  }
  await capture(page, 'sin-horario-' + width)
  await input.fill('Sí')
  await input.press('Enter')
  await expect(handoff).toBeVisible()
  await expect(log).not.toContainText('Sin consumo de OpenAI')
  await expect(log).toContainText('Acepta el pase')
  await expect(log).toContainText(defaultNotice)
  expect(app.questions.at(-1)).toEqual({ question: 'Sí', history: [] })
  expect(app.data).toMatchObject({ trials: 7, requests: 34 })
  await input.fill('Quiero hablar con un asesor')
  await input.press('Enter')
  await expect(button(page, 'Sí, por favor')).toBeVisible()
  await expect(handoff).toHaveCount(1)
  await button(page, 'Sí, por favor').click()
  await input.press('Enter')
  await expect(handoff).toHaveCount(2)
  expect(app.questions.at(-1)?.history).toEqual([])
  expect(app.data).toMatchObject({ trials: 9, requests: 36 })
  expect(app.data.bots[0].tested).toBe(false)
  await expect(button(page, hours)).toBeInViewport()
  await capture(page, 'derivacion-privada-' + width)
  await button(page, hours).click()
  await expect(input).toHaveValue(hours)
  await expect(input).toBeFocused()
  expect(app.actions).toEqual(['test', 'test', 'test', 'test', 'test'])
  app.verify()
})

test.describe('Recuperación', () => {
  const portal = { status: 401, contentType: 'text/html', body: '<html>Portal de acceso privado</html>' }
  const recipients = '+51 900 000 004, +51 900 000 005'
  const recovery = (page: Page) => page.getByRole('region', { name: 'Recupera el acceso a Clarín' })
  const restricted = (page: Page) => page.getByRole('heading', { name: 'Acceso restringido' })

  async function expectPrivate(page: Page, ...values: string[]) {
    const persisted = await page.evaluate(items => {
      const storage = JSON.stringify([sessionStorage, localStorage])
      return items.some(item => storage.includes(item))
    }, values)
    expect(persisted).toBe(false)
  }

  async function interruptActivation(page: Page, stage: 'activate' | 'reload') {
    const app = await openStudio(page, 1440)
    const dialog = page.getByRole('dialog')
    await button(page, 'Pausar').click()
    await dialog.getByRole('button', { name: 'Pausar', exact: true }).click()
    await expect(dialog).toHaveCount(0)
    await nav(page, /WhatsApp/).click()
    const line = page.getByRole('radio', { name: /Recepción/ })
    const contacts = page.getByLabel(/^Números de prueba/)
    const limit = page.getByRole('spinbutton', { name: /Consultas diarias/ })
    await line.locator('..').click()
    await contacts.fill(recipients)
    await limit.fill('65')
    await button(page, 'Activar para pruebas').click()
    await expect(dialog).toContainText('WhatsApp QR')
    await expect(dialog).toContainText('Solo responderá a +51900000004, +51900000005')

    const calls: string[] = []
    page.on('request', request => {
      const path = new URL(request.url()).pathname
      // Al volver a WhatsApp se consulta la lista de exclusiones. Es una lectura
      // autenticada por POST y el mock exige exactamente { action: 'view' }.
      if (path === '/api/ai-bots/luna/exclusions' && request.method() === 'POST' && request.postDataJSON().action === 'view') return
      if (path.startsWith('/api/ai-bots')) calls.push(request.method())
    })
    const path = stage === 'activate' ? '/luna/activate' : ''
    await page.route('**/api/ai-bots' + path, route => route.fulfill(portal), { times: 1 })
    await dialog.getByRole('button', { name: 'Activar para pruebas' }).click()
    await expect(recovery(page)).toContainText('La operación no se repetirá')
    await expect(restricted(page)).toHaveCount(0)
    await expect(dialog).toHaveCount(0)
    await expect(contacts).toBeHidden()
    return { app, calls, line, contacts, limit }
  }

  test('un 401 del portal al releer los límites nunca repite el cambio de presupuesto', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const daily = page.getByRole('spinbutton', { name: 'Cuenta por día', exact: true })
    await button(page, 'Límites').click()
    await daily.fill('5000')
    await page.route('**/api/ai-bots', route => route.fulfill(portal), { times: 1 })
    await button(page, 'Guardar límites').click()
    await expect(recovery(page)).toBeVisible()
    await expect(restricted(page)).toHaveCount(0)
    await expect(daily).toBeHidden()
    expect(app.actions).toEqual(['limits'])
    await button(page, 'Comprobar acceso').click()
    await expect(recovery(page)).toHaveCount(0)
    await expect(page.getByRole('progressbar', { name: 'Cupo diario de la cuenta' })).toHaveAttribute('max', '5000')
    await button(page, 'Límites').click()
    await expect(daily).toHaveValue('5000')
    await expect(button(page, 'Guardar límites')).toBeDisabled()
    expect(app.actions).toEqual(['limits'])
    app.verify()
  })

  test('volver del portal conserva la línea QR y los destinatarios hasta una nueva confirmación', async ({ page }) => {
    const { app, calls, line, contacts, limit } = await interruptActivation(page, 'activate')
    const link = recovery(page).getByRole('link', { name: 'Abrir Clarín' })
    await expect(link).toHaveAttribute('href', '/dashboard/bots')
    await expect(link).toHaveAttribute('target', '_blank')
    await expect(link).toHaveAttribute('rel', /noopener/)
    await expect(link).toBeFocused()
    await expectPrivate(page, recipients, '51900000004', '51900000005')
    await capture(page, 'recuperacion-qr')
    expect(calls).toEqual(['POST'])
    // Simula el regreso de la otra pestaña sin cargar el portal real.
    await link.evaluate(el => el.addEventListener('click', event => event.preventDefault(), { once: true }))
    await link.click()
    await page.evaluate(() => {
      window.dispatchEvent(new Event('focus'))
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await expect(recovery(page)).toHaveCount(0)
    await expect(line).toBeChecked()
    await expect(contacts).toHaveValue(recipients)
    await expect(limit).toHaveValue('65')
    await expect(button(page, 'Activar para pruebas')).toBeEnabled()
    expect(calls).toEqual(['POST', 'GET'])
    expect(app.actions).toEqual(['pause'])

    await button(page, 'Activar para pruebas').click()
    await page.getByRole('dialog').getByRole('button', { name: 'Activar para pruebas' }).click()
    await expect(page.getByText('Publicación al día')).toBeVisible()
    expect(app.actions).toEqual(['pause', 'activate'])
    expect(app.data.bots[0].publication).toMatchObject({
      provider: 'whatsapp_web', audience: 'pilot', pilot_phones: ['51900000004', '51900000005'], daily_limit: 65,
    })
    app.verify()
  })

  test('si la publicación se completó y falló la recarga, comprueba el estado sin duplicarla', async ({ page }) => {
    const { app, calls, line, contacts } = await interruptActivation(page, 'reload')
    expect(app.actions).toEqual(['pause', 'activate'])
    await button(page, 'Comprobar acceso').click()
    await expect(page.getByText('Publicación al día')).toBeVisible()
    await expect(button(page, 'Pausar')).toBeEnabled()
    await expect(button(page, 'Actualizar')).toBeDisabled()
    await expect(line).toBeChecked()
    await expect(contacts).toHaveValue('51900000004, 51900000005')
    expect(calls).toEqual(['POST', 'GET', 'GET'])
    expect(app.actions).toEqual(['pause', 'activate'])
    app.verify()
  })

  test('una publicación distinta durante la activación no sustituye el canal ni los destinatarios locales', async ({ page }) => {
    const { app, calls, line, contacts, limit } = await interruptActivation(page, 'activate')
    const bot = app.data.bots[0]
    bot.publication = { ...bot.publication!, id: 'concurrente', active: true, audience: 'all', pilot_phones: [], daily_limit: 95 }
    await button(page, 'Comprobar acceso').click()
    await expect(page.getByRole('alert').filter({ hasText: 'otra configuración' })).toContainText('otra configuración en +51900000001 (todos los chats privados)')
    await expect(line).toBeChecked()
    await expect(contacts).toHaveValue(recipients)
    await expect(limit).toHaveValue('65')
    await expect(button(page, 'Pausar')).toBeEnabled()
    await button(page, 'Actualizar').click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('Solo responderá a +51900000004, +51900000005')
    await expect(dialog).toContainText('Los cambios se aplicarán en WhatsApp al +51900000001')
    await expect(dialog).toContainText('siempre pedirá confirmación')
    await dialog.getByRole('button', { name: 'Cancelar' }).click()
    expect(calls).toEqual(['POST', 'GET'])
    expect(app.actions).toEqual(['pause'])
    app.verify()
  })

  test('mantiene el trabajo del asistente eliminado en un borrador separado hasta que se confirma la creación', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const composer = page.getByLabel('Instrucciones para configurar el asistente')
    const dialog = page.getByRole('dialog')
    const rows = page.getByRole('list', { name: 'Instrucciones del borrador' })
    const rule = 'Pregunta por la sede que prefiere.'
    const followUp = '¿Puedes proponer otra opción?'
    await nav(page, /Instrucciones/).click()
    await button(page, 'Añadir instrucción').click()
    await dialog.getByRole('textbox', { name: 'Instrucción', exact: true }).fill(rule)
    await dialog.getByRole('button', { name: 'Guardar', exact: true }).click()
    await button(page, 'Configurar por chat').click()
    await composer.fill('Sugiere un nombre nuevo')
    await composer.press('Enter')
    await expect(button(page, 'Aplicar al borrador')).toBeEnabled()
    await page.route('**/api/ai-bots/design', route => route.fulfill(portal), { times: 1 })
    await composer.fill(followUp)
    await composer.press('Enter')
    await expect(recovery(page)).toBeVisible()
    app.data.bots.shift()
    const others = structuredClone(app.data.bots)
    const writes: string[] = []
    page.on('request', request => {
      const path = new URL(request.url()).pathname
      if (request.method() !== 'GET' && path.startsWith('/api/ai-bots')) writes.push(request.method() + ' ' + path)
    })
    await button(page, 'Comprobar acceso').click()
    await expect(page.getByText(/Conservamos tus cambios en un borrador nuevo/)).toBeVisible()
    await expect(rows).toContainText(rule)
    await expect(composer).toHaveValue(followUp)
    await expect(button(page, 'Pausar')).toHaveCount(0)
    await button(page, /Nora · Reservas/).click()
    await dialog.getByRole('button', { name: 'Cancelar' }).click()
    await button(page, 'Aplicar al borrador').click()
    await expect(page.getByLabel('Nombre del agente')).toHaveValue('Inés')
    await expectPrivate(page, rule, followUp)
    expect(writes).toEqual([])
    const creation = page.waitForRequest(request => request.method() === 'POST' && new URL(request.url()).pathname === '/api/ai-bots')
    await button(page, 'Guardar como nuevo').click()
    expect((await creation).postDataJSON()).toMatchObject({ revision: 0, profile: { name: 'Inés', instructions: [{ text: rule }] } })
    await expect(page.getByText('Borrador guardado.')).toBeVisible()
    expect(writes).toEqual(['POST /api/ai-bots'])
    expect(app.actions).toEqual(['design', 'save'])
    expect(app.data.bots.slice(0, -1)).toEqual(others)
    expect(app.data.bots.at(-1)).toMatchObject({ id: 'nuevo', publication: null, tested: false })
    app.verify()
  })

  test('el borrador y las instrucciones solo reaparecen al confirmar la cuenta original', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const name = page.getByLabel('Nombre del agente')
    const composer = page.getByLabel('Instrucciones para configurar el asistente')
    const draft = 'Borrador local de recepción'
    const text = 'Conserva mi nombre y responde con frases breves'
    await name.fill(draft)
    await button(page, 'Configurar con IA').click()
    await composer.fill(text)
    await page.route('**/api/ai-bots/design', route => route.fulfill(portal), { times: 1 })
    await composer.press('Enter')
    await expect(recovery(page)).toBeVisible()
    const other = fixture(false)
    other.account_id = 'otra-cuenta'
    other.state.bots[0].profile = { ...profile, name: 'Perfil de otra cuenta' }
    await page.route('**/api/ai-bots', route => route.fulfill({ json: other }), { times: 1 })
    await button(page, 'Comprobar acceso').click()
    await expect(recovery(page)).toContainText('Aún no se pudo verificar el acceso')
    await expect(page.getByText('Perfil de otra cuenta')).toHaveCount(0)
    await expect(name).toBeHidden()
    await expect(composer).toBeHidden()
    await expectPrivate(page, draft, text)
    await button(page, 'Comprobar acceso').click()
    await expect(name).toBeVisible()
    await expect(name).toHaveValue(draft)
    await expect(composer).toHaveValue(text)
    await expect(button(page, 'Enviar instrucciones a OpenAI')).toBeEnabled()
    expect(app.actions).toEqual([])
    app.verify()
  })

  test('un guardado confirmado por lectura adopta la nueva revisión sin repetir el PUT', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const bot = app.data.bots[0]
    const name = 'Luna renovada'
    await page.getByLabel('Nombre del agente').fill(name)
    let writes = 0
    await page.route('**/api/ai-bots/luna', async route => {
      writes++
      expect(route.request().method()).toBe('PUT')
      const { profile, revision } = route.request().postDataJSON()
      Object.assign(bot, { profile, revision: revision + 1, tested: false })
      await route.fulfill(portal)
    })
    await button(page, 'Guardar borrador').click()
    await expect(recovery(page)).toBeVisible()
    await button(page, 'Comprobar acceso').click()
    await expect(page.getByLabel('Nombre del agente')).toHaveValue(name)
    await expect(page.getByText('Borrador guardado', { exact: true })).toBeVisible()
    await expect(button(page, 'Revisar publicación')).toBeVisible()
    expect(bot.revision).toBe(4)
    // Old profiles request confirmation even without an explicit saved mode.
    await nav(page, /Atención humana/).click()
    await expect(page.getByRole('heading', { name: 'Siempre pide confirmación' })).toBeVisible()
    await expect(button(page, /Avisar y derivar|Preparar aviso/)).toHaveCount(0)
    await page.getByLabel('Pregunta de prueba').fill('Hola')
    await expect(button(page, 'Enviar prueba a OpenAI')).toBeEnabled()
    expect(writes).toBe(1)
    expect(app.actions).toEqual([])
    app.verify()
  })

  test('una pausa interrumpida conserva el canal editado aunque haya otra publicación', async ({ page }) => {
    const app = await openStudio(page, 1440)
    await nav(page, /WhatsApp/).click()
    const qr = page.getByRole('radio', { name: /Recepción/ })
    const contacts = page.getByLabel(/^Números de prueba/)
    await qr.locator('..').click()
    await contacts.fill(recipients)
    await page.route('**/api/ai-bots/luna/pause', route => route.fulfill(portal), { times: 1 })
    await button(page, 'Pausar').click()
    await page.getByRole('dialog').getByRole('button', { name: 'Pausar', exact: true }).click()
    await expect(recovery(page)).toBeVisible()
    const bot = app.data.bots[0]
    bot.publication = { ...bot.publication!, id: 'nueva-publicacion', daily_limit: 75 }
    await button(page, 'Comprobar acceso').click()
    await expect(qr).toBeChecked()
    await expect(contacts).toHaveValue(recipients)
    await expect(button(page, 'Pausar')).toBeEnabled()
    expect(app.actions).toEqual([])
    app.verify()
  })

  test('un canal sin cambios locales refleja la audiencia actual al recuperar el acceso', async ({ page }) => {
    const app = await openStudio(page, 1440)
    await page.route('**/api/ai-bots', route => route.fulfill(portal), { times: 1 })
    await button(page, 'Actualizar agentes').click()
    await expect(recovery(page)).toBeVisible()
    const bot = app.data.bots[0]
    bot.publication = { ...bot.publication!, id: 'nueva-publicacion', pilot_phones: ['51900000003'], daily_limit: 70 }
    await button(page, 'Comprobar acceso').click()
    await nav(page, /WhatsApp/).click()
    await expect(page.getByLabel(/^Números de prueba/)).toHaveValue('51900000003')
    await expect(page.getByRole('spinbutton', { name: /Consultas diarias/ })).toHaveValue('70')
    await expect(page.getByText('Publicación al día')).toBeVisible()
    expect(app.actions).toEqual([])
    app.verify()
  })

  test('un 403 confirmado por Clarín después del portal retira la prueba privada', async ({ page }) => {
    const app = await openStudio(page, 375)
    await nav(page, /Prueba/).click()
    const question = page.getByLabel('Pregunta de prueba')
    await question.fill('¿Dónde queda la sede?')
    await page.route('**/api/ai-bots/luna/test', route => route.fulfill(portal), { times: 1 })
    await question.press('Enter')
    await expect(recovery(page)).toBeVisible()
    await expect(restricted(page)).toHaveCount(0)
    await capture(page, 'recuperacion-movil')
    app.status(403)
    await button(page, 'Comprobar acceso').click()
    await expect(restricted(page)).toBeVisible()
    await expect(recovery(page)).toHaveCount(0)
    await expect(question).toHaveCount(0)
    await expect(button(page, 'OpenAI · Clave compartida de la cuenta')).toHaveCount(0)
    app.status(200)
    await button(page, 'Volver a intentar').click()
    await nav(page, /Prueba/).click()
    await expect(question).toHaveValue('')
    expect(app.actions).toEqual([])
    app.verify()
  })
})

test('Control de acceso, reintento y conflicto sin sobrescribir', async ({ page }) => {
  const app = await openStudio(page, 1280, 'error')
  await capture(page, 'error')
  app.status(403)
  await button(page, 'Volver a intentar').click()
  await expect(page.getByRole('heading', { name: 'Acceso restringido' })).toBeVisible()
  await expect(button(page, 'OpenAI · Clave compartida de la cuenta')).toHaveCount(0)
  await expect(button(page, 'Conectar OpenAI')).toHaveCount(0)
  app.status(200)
  await button(page, 'Volver a intentar').click()
  const name = page.getByLabel('Nombre del agente')
  await name.fill('Versión local')
  await button(page, 'Nuevo agente').click()
  await button(page, 'Cancelar').click()
  await expect(name).toHaveValue('Versión local')
  app.status(409)
  await button(page, 'Guardar borrador').click()
  await expect(button(page, 'Guardar borrador')).toBeDisabled()
  await expect(name).toHaveValue('Versión local')
  app.status(200)
  await button(page, 'Actualizar agentes').click()
  await button(page, 'Descartar').click()
  await expect(name).toHaveValue(profile.name)
  app.verify()
})

for (const [width, kind] of [
  [320, 'html'], [375, 'json'], [768, 'empty'], [1024, 'json'], [1280, 'empty'], [1440, 'html'],
] as const) test('Prueba privada recuperable a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  const testTab = nav(page, /Prueba/)
  if (await testTab.isVisible()) await testTab.click()
  const input = page.getByLabel('Pregunta de prueba')
  const submit = button(page, 'Enviar prueba a OpenAI')
  const question = '¿En qué horario atienden?'
  const reason = 'No se pudo conectar con OpenAI. Revisa la conexión del servidor e inténtalo de nuevo.'
  await page.route('**/api/ai-bots/luna/test', route => {
    expect(route.request().method()).toBe('POST')
    expect(route.request().postDataJSON()).toMatchObject({ question, history: [] })
    app.actions.push('failed-test')
    app.data.requests++
    app.data.trials++
    if (kind === 'json') return route.fulfill({ status: 424, json: { success: false, error: reason } })
    return route.fulfill({ status: 502, contentType: 'text/html', body: kind === 'empty' ? '' : '<html>Bad Gateway</html>' })
  }, { times: 1 })
  await input.fill(question)
  await input.press('Enter')
  // Next.js mounts its own offscreen route announcer outside the studio.
  const alert = page.locator('[data-bot-studio]').getByRole('alert')
  await expect(alert).toHaveCount(1)
  await expect(alert).toContainText(kind === 'json' ? reason : 'No se pudo confirmar la respuesta de OpenAI')
  await expect(page.getByRole('region', { name: 'Prueba privada' })).toContainText(await alert.innerText())
  await expect(input).toHaveValue(question)
  for (const control of [alert, input, submit]) await expect(control).toBeInViewport({ ratio: 0.99 })
  if (width === 1440 || await page.getByRole('progressbar', { name: 'Cupo diario de la cuenta' }).isVisible()) {
    await expect(page.getByText('Privadas 5/1000')).toBeVisible()
  }
  await capture(page, 'prueba-fallida-' + width)
  expect(app.actions).toEqual(['failed-test'])
  await submit.click()
  await expect(page.getByRole('log')).toContainText('Miraflores')
  await expect(alert).toHaveCount(0)
  await expect(input).toHaveValue('')
  expect(app.actions).toEqual(['failed-test', 'test'])
  app.verify()
})

test.describe('Agentes · Límites de consultas', () => {
  function limitsPanel(page: Page) {
    const dialog = page.getByRole('dialog', { name: 'Límites de consultas' })
    const field = (name: string) => dialog.getByRole('spinbutton', { name, exact: true })
    return {
      dialog, field,
      agent: field('Agente por día'),
      daily: field('Cuenta por día'),
      trials: field('Privadas por día'),
      frequency: dialog.getByRole('button', { name: /Frecuencia de consultas/ }),
      save: dialog.getByRole('button', { name: 'Guardar límites', exact: true }),
    }
  }

  for (const width of [320, 1440]) test('sube a 5000 desde WhatsApp sin republicar a ' + width + ' px', async ({ page }) => {
    const app = await openStudio(page, width)
    const before = structuredClone(app.data)
    const { dialog, field, agent, daily, trials, frequency, save } = limitsPanel(page)
    await nav(page, /WhatsApp|Canal/).click()
    const channel = page.getByRole('spinbutton', { name: /Consultas diarias/ })
    await channel.fill('5000')
    await button(page, width === 320 ? 'Configurar límites' : 'Revisar límites').click()
    await expect(agent).toHaveValue('5000')
    await expect(daily).toHaveValue('1000')
    await expect(save).toBeDisabled()
    await dialog.getByRole('button', { name: 'Igualar al agente' }).click()
    await expect(daily).toHaveValue('5000')
    await expect(trials).toHaveValue('1000')
    await trials.fill('2000')
    await frequency.click()
    await expect(field('Por chat en 10 minutos')).toBeInViewport({ ratio: 0.99 })
    await field('Cuenta por minuto').fill('90')
    await field('Privadas por minuto').fill('30')
    await field('Por chat en 10 minutos').fill('60')
    await expect(save).toBeEnabled()
    await expect(save).toBeInViewport({ ratio: 1 })
    await expect(dialog).toContainText('OpenAI')
    expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
    expect(await save.evaluate(el => {
      const rect = el.getBoundingClientRect()
      return el.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2))
    })).toBe(true)
    await capture(page, 'limites-' + width)
    expect(app.actions).toEqual([])
    await save.click()
    await expect(dialog).toHaveCount(0)
    await expect(channel).toHaveValue('5000')
    await expect(page.getByText('Publicación al día')).toBeVisible()
    expect(app.limitWrites).toEqual([{
      revision: 7, confirmed: true, account_daily: 5000, private_daily: 2000,
      account_minute: 90, private_minute: 30, chat_ten_minutes: 60,
      agent: { bot_id: 'luna', publication_id: 'live', daily_limit: 5000, previous_daily_limit: 100 },
    }])
    before.bots[0].publication!.daily_limit = 5000
    expect(app.data).toEqual(before)
    if (width === 1440) {
      const usage = page.getByRole('progressbar', { name: 'Cupo diario de la cuenta' })
      await expect(usage).toHaveAttribute('max', '5000')
      await expect(usage).toHaveAttribute('value', '31')
      await expect(page.getByText('Privadas 4/2000')).toBeVisible()
    }
    const tab = nav(page, /Prueba/)
    if (await tab.isVisible()) await tab.click()
    await expect(page.getByRole('region', { name: 'Prueba privada' })).toContainText(/Quedan 1[.,\s]?996 consultas privadas hoy/)
    await button(page, 'Límites').click()
    await expect(save).toBeDisabled()
    await expect(agent).toHaveValue('5000')
    await frequency.click()
    await expect(field('Privadas por minuto')).toHaveValue('30')
    await expect(field('Por chat en 10 minutos')).toHaveValue('60')
    expect(app.actions).toEqual(['limits'])
    app.verify()
  })

  test('valida los dos cupos y permite descartar solo la edición de límites en móvil', async ({ page }) => {
    const app = await openStudio(page, 375)
    const { dialog, field, agent, daily, trials, frequency, save } = limitsPanel(page)
    const name = page.getByLabel('Nombre del agente')
    await name.fill('Cambios pendientes del perfil')
    const open = button(page, 'Límites')
    await open.click()
    await expect(save).toBeDisabled()
    await daily.fill('100001')
    await expect(save).toBeDisabled()
    await daily.fill('5000')
    await expect(save).toBeEnabled()
    await agent.fill('0')
    await expect(save).toBeDisabled()
    await agent.fill('750')
    await trials.fill('5001')
    await expect(save).toBeDisabled()
    await trials.fill('5000')
    await frequency.click()
    await field('Privadas por minuto').fill('21')
    await expect(save).toBeDisabled()
    await field('Cuenta por minuto').fill('21')
    await expect(save).toBeEnabled()
    await field('Por chat en 10 minutos').fill('1001')
    await expect(save).toBeDisabled()
    await field('Por chat en 10 minutos').fill('15')
    await page.keyboard.press('Escape')
    await button(page, 'Seguir editando').click()
    await expect(agent).toHaveValue('750')
    await dialog.getByRole('button', { name: 'Cancelar' }).click()
    await button(page, 'Descartar cambios').click()
    await expect(dialog).toHaveCount(0)
    await expect(open).toBeFocused()
    await expect(name).toHaveValue('Cambios pendientes del perfil')
    await open.click()
    await expect(daily).toHaveValue('1000')
    await expect(agent).toHaveValue('100')
    expect(app.actions).toEqual([])
    app.verify()
  })

  test('guarda solo la cuenta y usa su revisión al confirmar 5000 para todos', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const before = structuredClone(app.data.bots[0].publication)
    const { dialog, daily, save } = limitsPanel(page)
    await button(page, 'Límites').click()
    await daily.fill('5000')
    await save.click()
    await expect(dialog).toHaveCount(0)
    expect(app.limitWrites).toEqual([{ ...defaultLimits, confirmed: true, account_daily: 5000 }])
    expect(app.data.bots[0].publication).toEqual(before)
    await nav(page, /WhatsApp/).click()
    await button(page, /^Todos/).click()
    await page.getByRole('spinbutton', { name: /Consultas diarias/ }).fill('5000')
    await button(page, 'Actualizar').click()
    await expect(page.getByRole('dialog')).toContainText(/5[.,\s]?000 consultas diarias/)
    expect(app.actions).toEqual(['limits'])
    await button(page, 'Activar en todos los chats privados').click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(app.data.bots[0].publication).toMatchObject({ active: true, audience: 'all', pilot_phones: [], daily_limit: 5000 })
    expect(app.actions).toEqual(['limits', 'activate'])
    app.verify()
  })

  test('cambia el tope de un agente pausado sin reanudarlo ni modificar el activo', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const before = structuredClone(app.data)
    const { dialog, agent, save } = limitsPanel(page)
    await button(page, /Nora · Reservas/).click()
    await button(page, 'Límites').click()
    await agent.fill('850')
    await save.click()
    await expect(dialog).toHaveCount(0)
    expect(app.limitWrites).toEqual([{
      ...defaultLimits, confirmed: true,
      agent: { bot_id: 'nora', publication_id: 'paused', previous_daily_limit: 100, daily_limit: 850 },
    }])
    before.bots[1].publication!.daily_limit = 850
    expect(app.data).toEqual(before)
    await nav(page, /WhatsApp/).click()
    await expect(page.getByRole('spinbutton', { name: /Consultas diarias/ })).toHaveValue('850')
    expect(app.actions).toEqual(['limits'])
    app.verify()
  })

  test('retira el formulario si se pierde el permiso al guardar', async ({ page }) => {
    const app = await openStudio(page, 375)
    const { dialog, daily, save } = limitsPanel(page)
    await button(page, 'Límites').click()
    await daily.fill('5000')
    app.status(403)
    await save.click()
    await expect(page.getByRole('heading', { name: 'Acceso restringido' })).toBeVisible()
    await expect(dialog).toHaveCount(0)
    await expect(button(page, 'Límites')).toHaveCount(0)
    app.status(200)
    await button(page, 'Volver a intentar').click()
    await button(page, 'Límites').click()
    await expect(daily).toHaveValue('1000')
    expect(app.actions).toEqual([])
    app.verify()
  })

  test('ante un 409 relee la cuenta sin repetir la escritura ni perder borradores', async ({ page }) => {
    const app = await openStudio(page, 1440)
    const { dialog, agent, daily, save } = limitsPanel(page)
    const name = page.getByLabel('Nombre del agente')
    const draft = 'Propuesta de atención de la nueva sede'
    await name.fill(draft)
    await nav(page, /WhatsApp/).click()
    const contacts = page.getByLabel(/^Números de prueba/)
    await contacts.fill('+51 900 000 044')
    let attempts = 0
    await page.route('**/api/ai-bots/limits', route => {
      attempts++
      expect(route.request().method()).toBe('PUT')
      expect(route.request().postDataJSON()).toEqual({ ...defaultLimits, confirmed: true, account_daily: 5000 })
      app.payload.account_limit = 3000
      app.payload.limits = { ...defaultLimits, revision: 8, account_daily: 3000 }
      app.data.bots[0].publication!.daily_limit = 350
      return route.fulfill({ status: 409, json: { success: false, error: 'Otra persona modificó los límites de la cuenta.' } })
    }, { times: 1 })
    await button(page, 'Límites').click()
    await daily.fill('5000')
    await save.click()
    await dialog.getByRole('button', { name: 'Actualizar límites' }).click()
    await expect(daily).toHaveValue('3000')
    await expect(agent).toHaveValue('350')
    await expect(save).toBeDisabled()
    expect(attempts).toBe(1)
    expect(app.actions).toEqual([])
    await daily.fill('5000')
    await save.click()
    await expect(dialog).toHaveCount(0)
    expect(app.limitWrites).toEqual([{ ...defaultLimits, revision: 8, confirmed: true, account_daily: 5000 }])
    await expect(contacts).toHaveValue('+51 900 000 044')
    await nav(page, /Perfil/).click()
    await expect(name).toHaveValue(draft)
    expect(app.actions).toEqual(['limits'])
    app.verify()
  })
})

test('Agentes · el uso de la cuenta también limita las consultas privadas', async ({ page }) => {
  const app = await openStudio(page, 1440)
  const trial = page.getByRole('region', { name: 'Prueba privada' })
  const input = trial.getByRole('textbox', { name: 'Pregunta de prueba' })
  app.data.requests = 999
  await button(page, 'Actualizar agentes').click()
  await expect(trial).toContainText('Queda 1 consulta privada hoy')
  await input.fill('Quiero hablar con un asesor')
  await input.press('Enter')
  await expect(trial).toContainText(defaultPrompt)
  await expect(page.getByText('Privadas 5/1000')).toBeVisible()
  await expect(trial.getByText('Se agotó el cupo diario de pruebas.')).toBeVisible()
  await input.fill('Sí')
  await expect(button(page, 'Enviar prueba a OpenAI')).toBeDisabled()
  await input.press('Enter')
  await expect(input).toHaveValue('Sí')
  await expect(trial.getByText('Derivación simulada al equipo')).toHaveCount(0)
  expect(app.data).toMatchObject({ trials: 5, requests: 1000 })
  expect(app.actions).toEqual(['test'])
  app.verify()
})

test('Agentes · mantiene el error de clave al consumir la última prueba privada', async ({ page }) => {
  const app = await openStudio(page, 1440, 'private')
  app.data.trials = 999
  app.data.requests = 999
  await button(page, 'Actualizar agentes').click()
  await expect(page.getByText('Privadas 999/1000')).toBeVisible()
  const reason = 'OpenAI rechazó la clave. Revisa sus permisos para usar el modelo.'
  await page.route('**/api/ai-bots/luna/test', route => {
    app.actions.push('failed-test')
    app.data.trials++
    app.data.requests++
    return route.fulfill({ status: 424, json: { success: false, error: reason } })
  }, { times: 1 })
  const trial = page.getByRole('region', { name: 'Prueba privada' })
  const input = trial.getByRole('textbox', { name: 'Pregunta de prueba' })
  const question = '¿En qué horario atienden?'
  await input.fill(question)
  await input.press('Enter')
  await expect(page.getByText('Privadas 1000/1000')).toBeVisible()
  await expect(trial.getByRole('alert')).toHaveText(reason)
  await expect(trial.getByText('Se agotó el cupo diario de pruebas.')).toBeVisible()
  await expect(trial.getByText(/Derivación simulada/)).toHaveCount(0)
  await expect(input).toHaveValue(question)
  await expect(button(page, 'Enviar prueba a OpenAI')).toBeDisabled()
  expect(app.actions).toEqual(['failed-test'])
  app.verify()
})

test('al empezar por una regla se puede completar el nombre sin perderla', async ({ page }) => {
  const app = await openStudio(page, 375, 'empty')
  await nav(page, /Instrucciones/).click()
  await page.getByRole('button', { name: /^Usa como máximo un emoji/ }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar', exact: true }).click()
  await expect(button(page, 'Guardar')).toBeDisabled()
  await button(page, 'Añade un nombre en Perfil para guardar').click()
  await page.getByLabel('Nombre del agente').fill('Recepción')
  await button(page, 'Guardar').click()
  await expect(page.getByText('Borrador guardado.')).toBeVisible()
  expect(app.data.bots[0].profile.instructions).toEqual([expect.objectContaining({ text: 'Usa como máximo un emoji por respuesta.' })])
  expect(app.actions).toEqual(['save'])
  app.verify()
})

test('deshacer la primera instrucción guardada de un perfil antiguo la elimina expresamente', async ({ page }) => {
  const app = await openStudio(page, 1440)
  const bot = app.data.bots[0]
  expect(bot.profile.instructions).toBeUndefined()
  await button(page, 'Configurar con IA').click()
  await page.route('**/api/ai-bots/design', async route => {
    const { profile } = route.request().postDataJSON()
    const next = { ...profile, instructions: [{ id: 'a01ee9fc-0bc2-4b24-9dcb-ade5a2134637', text: 'Saluda solo al inicio.' }] }
    await route.fulfill({ json: { ...designResult(route.request().postDataJSON()), proposal: { message: 'Propongo una regla para el saludo.', profile: next } } })
  })
  const composer = page.getByLabel('Instrucciones para configurar el asistente')
  await composer.fill('Saluda solo al inicio')
  await composer.press('Enter')
  await button(page, 'Aplicar al borrador').click()
  await button(page, /^Guardar/).click()
  await expect(button(page, /^Probar (?:bot|agente)$/)).toHaveAttribute('aria-pressed', 'true')
  expect(bot.profile.instructions).toHaveLength(1)
  await button(page, 'Configurar con IA').click()
  await button(page, 'Deshacer').click()
  await expect(page.getByText('Empieza con un ejemplo')).toBeVisible()
  await button(page, /^Guardar/).click()
  await expect(button(page, /^Probar (?:bot|agente)$/)).toHaveAttribute('aria-pressed', 'true')
  expect(bot.profile.instructions).toEqual([])
  expect(app.actions).toEqual(['save', 'save'])
  app.verify()
})

for (const width of [1440, 1024, 768, 375, 320]) test('Instrucciones por filas y revisión de IA a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  const dialog = page.getByRole('dialog')
  const rows = page.getByRole('list', { name: 'Instrucciones del borrador' })
  const instructions = nav(page, /Instrucciones/)
  const composer = page.getByLabel('Instrucciones para configurar el asistente')
  const rules = ['Saluda con un emoji.', 'Pregunta qué sede prefiere.', 'Envía solo información verificada.']
  const corrected = 'Saluda sin emojis y usa el nombre si lo conoces.'
  const added = 'Termina con una sola pregunta breve.'
  await instructions.click()
  await expect(button(page, 'Añadir instrucción')).toBeVisible()
  await capture(page, 'reglas-inicio-' + width)
  const input = dialog.getByRole('textbox', { name: 'Instrucción', exact: true })
  const save = dialog.getByRole('button', { name: 'Guardar', exact: true })
  for (const [index, text] of rules.entries()) {
    await button(page, 'Añadir instrucción').click()
    await expect(input).toBeFocused()
    if (!index) {
      await dialog.getByRole('button', { name: 'Emojis', exact: true }).click()
      await expect(input).not.toHaveValue('')
      await capture(page, 'reglas-editor-' + width)
    } else {
      await input.fill(rules[0].toUpperCase())
      await expect(save).toBeDisabled()
    }
    await input.fill(text)
    await save.click()
    await expect(rows.getByRole('listitem')).toHaveCount(index + 1)
  }
  await button(page, 'Editar instrucción Pregunta qué sede prefiere. Regla 2 Activa').click()
  await input.fill('Pregunta qué sede de atención le queda más cerca.')
  await save.click()
  await button(page, 'Pausar instrucción 2').click()
  await expect(button(page, 'Reanudar instrucción 2')).toBeEnabled()
  await button(page, 'Eliminar instrucción 3').click()
  await dialog.getByRole('button', { name: 'Cancelar' }).click()
  await expect(rows.getByRole('listitem')).toHaveCount(3)
  await capture(page, 'reglas-lista-' + width)
  const oldPublication = app.data.bots[0].publication
  await button(page, /^Guardar/).click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  const current = app.data.bots[0].profile
  expect(current.instructions?.map(row => row.text)).toEqual([rules[0], 'Pregunta qué sede de atención le queda más cerca.', rules[2]])
  expect(current.instructions?.[1].disabled).toBe(true)
  expect(app.data.bots[0].tested).toBe(false)
  await instructions.click()
  await button(page, 'Configurar por chat').click()
  await expect(button(page, 'Organizar mis instrucciones')).toBeVisible()
  await button(page, 'Organizar mis instrucciones').click()
  await expect(composer).toHaveValue(/Revisa todas las instrucciones/)
  expect(app.actions).toEqual(['save'])
  const received: Assistant['profile'][] = []
  await page.route('**/api/ai-bots/design', async route => {
    const { profile: draft } = route.request().postDataJSON()
    received.push(draft)
    const next = { ...draft, instructions: [
      { ...draft.instructions[0], text: corrected }, ...draft.instructions.slice(1),
      { id: 'a01ee9fc-0bc2-4b24-9dcb-ade5a2134637', text: added },
    ] }
    return route.fulfill({ json: { ...designResult(route.request().postDataJSON()), proposal: { message: 'Ajusté el saludo y propongo una regla para cerrar la conversación.', profile: next } } })
  })
  await composer.fill('Ya no uses emojis al saludar y cierra cada mensaje con una pregunta breve.')
  await composer.press('Enter')
  const chat = page.getByRole('region', { name: 'Configuración por chat' })
  await chat.getByText('Revisar 2 cambios').click()
  expect(received).toEqual([current])
  await expect(chat.getByText('Editada', { exact: true })).toBeVisible()
  await expect(chat.getByText('Nueva', { exact: true })).toBeVisible()
  await expect(chat.locator('dd').first()).toContainText(rules[0])
  await expect(chat.locator('dd').first()).toContainText(corrected)
  await capture(page, 'reglas-propuesta-' + width)
  await chat.getByLabel('Incluir instrucción 4').uncheck()
  await button(page, 'Aplicar al borrador').click()
  await expect(rows).toContainText(corrected)
  await expect(rows).not.toContainText(added)
  await expect(rows.getByRole('listitem')).toHaveCount(3)
  expect(app.data.bots[0].profile).toEqual(current)
  await button(page, /^Guardar/).click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  expect(app.data.bots[0].profile.instructions).toEqual([{ ...current.instructions![0], text: corrected }, ...current.instructions!.slice(1)])
  expect(app.data.bots[0].publication).toEqual(oldPublication)
  await instructions.click()
  await button(page, 'Eliminar instrucción 3').click()
  await dialog.getByRole('button', { name: 'Eliminar', exact: true }).click()
  await expect(rows.getByRole('listitem')).toHaveCount(2)
  expect(app.actions).toEqual(['save', 'save'])
  app.verify()
})

test('Agentes · el modo antiguo directo pide consentimiento y conserva el aviso configurado', async ({ page }) => {
  const app = await openStudio(page, 1440, 'legacy')
  const original = structuredClone(app.data.bots[0])
  const input = page.getByLabel('Pregunta de prueba')
  const log = page.getByRole('log', { name: 'Mensajes de prueba' })
  await nav(page, /Atención humana/).click()
  await expect(page.getByRole('heading', { name: 'Siempre pide confirmación' })).toBeVisible()
  await expect(button(page, /Avisar y derivar|Preparar aviso/)).toHaveCount(0)
  await expect(page.getByLabel(/^Cuando acepta/)).toHaveValue(original.profile.handoff_notice!)
  await input.fill('Quiero hablar con un asesor')
  await input.press('Enter')
  await expect(log).toContainText(defaultPrompt)
  await expect(log).not.toContainText(original.profile.handoff_notice!)
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
  await button(page, 'Sí, por favor').click()
  await input.press('Enter')
  await expect(log).toContainText(original.profile.handoff_notice!)
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(1)
  await expect(log).not.toContainText('Sin consumo de OpenAI')
  expect(app.data).toMatchObject({ trials: 6, requests: 33 })
  expect(app.data.bots[0]).toEqual(original)
  expect(app.actions).toEqual(['test', 'test'])
  app.verify()
})

test('Agentes · un «ok» vuelve a preguntar y un cambio de tema deja sin efecto la oferta', async ({ page }) => {
  const app = await openStudio(page, 1440)
  const log = page.getByRole('log', { name: 'Mensajes de prueba' })
  const input = page.getByLabel('Pregunta de prueba')
  const ask = async (text: string, pending: boolean) => {
    const posted = page.waitForRequest(req => req.url().endsWith('/api/ai-bots/luna/test'))
    await input.fill(text)
    await input.press('Enter')
    const body = (await posted).postDataJSON()
    expect(!!body.awaiting_confirmation).toBe(pending)
    expect(body.confirmation_token).toBe(pending ? 'synthetic-trial-token' : undefined)
    await expect(input).toHaveValue('')
  }
  await ask('Quiero hablar con un asesor', false)
  await ask('ok', true)
  await expect(log.getByText(defaultPrompt, { exact: true })).toHaveCount(2)
  await expect(button(page, 'Sí, por favor')).toBeVisible()
  await ask('¿En qué horario atienden?', true)
  await expect(log).toContainText('Miraflores')
  await expect(button(page, 'Sí, por favor')).toHaveCount(0)
  await ask('Sí', false)
  await expect(log).toContainText('Pide una aclaración')
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
  await expect(log).not.toContainText(defaultNotice)
  expect(app.questions.at(-1)?.history).toEqual([{ question: '¿En qué horario atienden?', answer: expect.stringContaining('Miraflores') }])
  expect(app.data).toMatchObject({ trials: 8, requests: 35 })
  expect(app.actions).toEqual(['test', 'test', 'test', 'test'])
  app.verify()
})

test('Agentes · STOP y la validación local de credenciales no consumen consultas ni certifican el borrador', async ({ page }) => {
  const app = await openStudio(page, 1440, 'private')
  const trial = page.getByRole('region', { name: 'Prueba privada' })
  const log = trial.getByRole('log')
  const input = trial.getByLabel('Pregunta de prueba')
  await input.fill('STOP')
  await input.press('Enter')
  await expect(log).toContainText('Solicita la baja')
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
  const reason = 'Indica una pregunta de hasta 2000 caracteres sin incluir claves.'
  await page.route('**/api/ai-bots/luna/test', route => {
    expect(route.request().postDataJSON().history).toEqual([])
    return route.fulfill({ status: 400, json: { success: false, error: reason } })
  }, { times: 1 })
  const fake = 'sk-' + 'x'.repeat(24)
  await input.fill(fake)
  await input.press('Enter')
  await expect(trial.getByRole('alert')).toHaveText(reason)
  await expect(log).not.toContainText(fake)
  expect(app.data).toMatchObject({ trials: 4, requests: 31 })
  expect(app.data.bots[0].tested).toBe(false)
  app.verify()
})

test('Agentes · prepara la confirmación, espera una respuesta y muestra el aviso antes de derivar', async ({ page }) => {
  const app = await openStudio(page, 1440)
  const bot = app.data.bots[0]
  const publication = structuredClone(bot.publication)
  const initialTrials = app.data.trials
  const initialRequests = app.data.requests
  const prompt = 'Una persona puede tardar unos minutos. ¿Quieres continuar?'
  const notice = 'Avisamos al equipo. Te responderán por aquí en unos minutos.'
  const request = 'Quiero hablar con un asesor'
  const log = page.getByRole('log', { name: 'Mensajes de prueba' })
  const input = page.getByLabel('Pregunta de prueba')
  // Hold the first reply locally to inspect the pending state. Falling back
  // uses openStudio's mock, never the server.
  let finish!: () => void
  const hold = new Promise<void>(resolve => { finish = resolve })
  await page.route('**/api/ai-bots/luna/test', async route => {
    await hold
    await route.fallback()
  }, { times: 1 })
  const ask = async (text: string, pending: boolean) => {
    if (pending) await button(page, text).click()
    else await input.fill(text)
    await expect(input).toHaveValue(text)
    const posted = page.waitForRequest(req => req.url().endsWith('/api/ai-bots/luna/test'))
    await input.press('Enter')
    const body = (await posted).postDataJSON()
    expect(!!body.awaiting_confirmation).toBe(pending)
    expect(body.confirmation_token).toBe(pending ? 'synthetic-trial-token' : undefined)
    expect(body.history).toEqual([])
    await expect(input).toHaveValue('')
  }
  await nav(page, /Atención humana/).click()
  await expect(page.getByRole('heading', { name: 'Siempre pide confirmación' })).toBeVisible()
  await expect(button(page, /Avisar y derivar/)).toHaveCount(0)
  await page.getByLabel(/^Antes de derivar/).fill(prompt)
  await page.getByLabel(/^Cuando acepta/).fill(notice)
  await button(page, 'Guardar borrador').click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  expect(bot.profile).toMatchObject({ handoff_mode: 'confirm', handoff_prompt: prompt, handoff_notice: notice })
  const first = ask(request, false)
  const typing = log.getByRole('status', { name: 'Escribiendo' })
  try {
    await expect(typing).toBeVisible()
    await expect(typing.locator('span[aria-hidden]')).toHaveCount(3)
    await expect(input).toBeDisabled()
  } finally {
    finish()
    await first
  }
  await expect(typing).toHaveCount(0)
  await expect(log.getByText(prompt)).toBeVisible()
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
  await ask('No, gracias', true)
  await expect(log.getByText('Entendido, seguimos por aquí. ¿En qué puedo ayudarte?')).toBeVisible()
  await expect(log.getByText('Rechaza el pase')).toBeVisible()
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
  await ask(request, false)
  await ask('Sí, por favor', true)
  await expect(log.getByText(notice)).toBeVisible()
  await expect(log).toContainText('El cliente aceptó el pase.')
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(1)
  await nav(page, /Atención humana/).click()
  await expect(page.getByLabel(/^Cuando acepta/)).toHaveValue(notice)
  const nextPrompt = '¿Quieres que te pase con el equipo? Puede tardar unos minutos.'
  await page.getByLabel(/^Antes de derivar/).fill(nextPrompt)
  await button(page, 'Guardar borrador').click()
  await expect(log.getByText(notice)).toHaveCount(0)
  await ask(request, false)
  await expect(log.getByText(nextPrompt)).toBeVisible()
  await expect(log.getByText(prompt)).toHaveCount(0)
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
  await ask('Sí, por favor', true)
  await expect(log.getByText(notice)).toBeVisible()
  await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(1)
  expect(bot.tested).toBe(false)
  expect(bot.publication).toEqual(publication)
  expect(app.data).toMatchObject({ trials: initialTrials + 6, requests: initialRequests + 6 })
  expect(app.actions).toEqual(['save', 'test', 'test', 'test', 'test', 'save', 'test', 'test'])
  app.verify()
})

for (const width of [375, 1440]) test('Agentes · avatar, ejemplos, agenda y memoria en el borrador a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  const original = structuredClone(app.data.bots[0].publication)
  const event = { id: '12000000-1234-4123-8111-111111111111', name: 'Visita al campus', event_date: '2035-06-10T20:00:00Z', location: 'Lima' }
  const question = '¿Se puede llevar acompañante?'
  await page.route('**/api/ai-bots/events', async route => {
    const req = route.request()
    expect(req.method()).toBe('POST')
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
    const body = req.postDataJSON()
    if (body.ids) expect(body.ids).toEqual([event.id])
    return route.fulfill({ json: { account_id: account, events: [event] } })
  })
  await button(page, 'Panda').click()
  await expect(button(page, 'Panda')).toHaveAttribute('aria-pressed', 'true')
  await nav(page, /Ejemplos/).click()
  await expect(page.getByLabel(/^Ejemplos anteriores/)).toHaveValue(profile.examples)
  for (const [i, q] of [question, '¿Dónde es?'].entries()) {
    await button(page, 'Añadir ejemplo').click()
    const client = page.getByRole('textbox', { name: 'Cliente', exact: true }).nth(i)
    await expect(client).toBeFocused()
    await client.fill(q)
    await page.getByRole('textbox', { name: 'Agente', exact: true }).nth(i).fill(i ? 'En la sede central.' : 'Sí, con registro previo.')
  }
  await button(page, 'Pausar ejemplo 2').click()
  await expect(button(page, 'Activar ejemplo 2')).toBeEnabled()
  await capture(page, 'ejemplos-' + width)
  await nav(page, /Agenda/).click()
  await button(page, 'Elegir eventos').click()
  await button(page, /Visita al campus/).click()
  await button(page, 'Elegir eventos').click()
  await expect(button(page, 'Desvincular ' + event.name)).toBeVisible()
  await button(page, 'Añadir ficha').click()
  await page.getByLabel('Título de la ficha').fill('Acceso')
  await page.getByLabel(/^Contenido/).fill('La entrada es gratuita.')
  await capture(page, 'agenda-' + width)
  await nav(page, /Memoria/).click()
  const toggle = page.getByRole('switch', { name: 'Recordar preferencias' })
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect(toggle).toBeChecked()
  await button(page, /^Guardar/).click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  const saved = app.data.bots[0]
  expect(saved.profile).toMatchObject({
    avatar: 'panda', memory_enabled: true, event_ids: [event.id], examples: profile.examples,
    articles: [{ title: 'Acceso', text: 'La entrada es gratuita.' }],
    dialogues: [{ question, answer: 'Sí, con registro previo.' }, { question: '¿Dónde es?', disabled: true }],
  })
  expect(saved.publication).toEqual(original)
  await nav(page, /Ejemplos/).click()
  const items = page.getByRole('listitem').filter({ has: page.getByRole('textbox', { name: 'Cliente', exact: true }) })
  await expect(items.nth(1).getByRole('button', { name: 'Probar' })).toBeDisabled()
  await items.first().getByRole('button', { name: 'Probar' }).click()
  await expect(page.getByLabel('Pregunta de prueba')).toHaveValue(question)
  expect(app.actions).toEqual(['save'])
  app.verify()
})

test('Agentes · contexto configurable, resumen en la prueba y divulgación al publicar', async ({ page }) => {
  const app = await openStudio(page, 1440)
  const original = structuredClone(app.data.bots[0].publication)
  const volume = page.getByRole('combobox', { name: 'Volumen de conversación' })
  const recall = page.getByRole('slider', { name: 'Buscar en el historial' })
  const period = page.getByRole('combobox', { name: 'Periodo de conversación' })
  const reset = button(page, 'Restablecer contexto predeterminado')
  await nav(page, /Memoria/).click()
  for (const width of [1440, 1280, 1024, 768, 375, 320]) {
    await page.setViewportSize({ width, height: width >= 1024 ? 960 : width === 320 ? 640 : 844 })
    await expect(volume).toHaveValue('12000')
    await expect(page.getByText('Desde 9,000 tokens · 75 %')).toBeVisible()
    await expect(recall).toHaveValue('8')
    await expect(period).toHaveValue('10080')
    await expect(reset).toBeDisabled()
    await capture(page, 'memoria-' + width)
    for (const control of [volume, period, recall, reset]) {
      await control.scrollIntoViewIfNeeded()
      await expect(control).toBeInViewport({ ratio: 0.95 })
    }
    await volume.selectOption('8000')
    await expect(page.getByText('Desde 6,000 tokens · 75 %')).toBeVisible()
    await reset.click()
  }
  await page.setViewportSize({ width: 1440, height: 960 })
  await volume.selectOption('16000')
  await recall.press('Home')
  await expect(recall).toHaveAttribute('aria-valuetext', 'Desactivado')
  await period.selectOption('60')
  await button(page, /^Guardar/).click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  expect(app.data.bots[0].profile.conversation_context).toEqual({ tokens: 16000, recall: 0, minutes: 60 })
  expect(app.data.bots[0].publication).toEqual(original)
  expect(app.data.bots[1].profile.conversation_context).toBeUndefined()
  const field = page.getByLabel('Pregunta de prueba')
  for (let i = 1; i <= 14; i++) {
    await field.fill('Consulta ' + i)
    await button(page, 'Enviar prueba a OpenAI').click()
    await expect(field).toHaveValue('')
  }
  expect(app.questions.at(-1)?.history.map(t => t.question)).toEqual(Array.from({ length: 13 }, (_, i) => 'Consulta ' + (i + 1)))
  await nav(page, /WhatsApp|Canal/).click()
  await button(page, 'Actualizar').click()
  const confirm = page.getByRole('dialog')
  await expect(confirm).toContainText('1 hora')
  await expect(confirm).toContainText('16,000 tokens')
  await expect(confirm).not.toContainText('mensajes relevantes')
  await page.keyboard.press('Escape')
  expect(app.actions).toEqual(['save', ...Array(14).fill('test')])
  app.verify()
})

test('Agentes · editar y olvidar recuerdos solo en el chat confirmado', async ({ page }) => {
  const app = await openStudio(page, 375)
  const dialog = page.getByRole('dialog')
  const actions: string[] = []
  const memory = {
    version: 'a'.repeat(64), enabled: true, preferences: { language: 'es' } as Record<string, string>,
    events: [], turns: [{ question: '¿El taller es presencial?', answer: 'Sí, en Lima.' }],
    summary: [{ question: '¿Cuánto cuesta?', answer: 'Es gratuito.' }],
  }
  await page.route('**/api/ai-bots/luna/conversations/ana/memory', async route => {
    const req = route.request()
    expect(req.method()).toBe('POST')
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
    const body = req.postDataJSON()
    expect(body.publication_id).toBe('live')
    if (body.action !== 'view') {
      expect(body.confirmed).toBe(true)
      expect(body.version).toBe(memory.version)
      if (body.action === 'save') memory.preferences = body.preferences
      else {
        memory.turns = []
        memory.summary = []
        if (body.action === 'forget') memory.preferences = {}
      }
      memory.version = String(actions.length).repeat(64)
    }
    actions.push(body.action)
    return route.fulfill({ json: { account_id: account, publication_id: 'live', chat_id: 'ana', memory } })
  })
  await nav(page, /Memoria/).click()
  await button(page, 'Ver memoria por conversación').click()
  await dialog.getByRole('listitem').filter({ hasText: 'Ana Torres' }).getByRole('button', { name: 'Memoria' }).click()
  const language = dialog.getByRole('combobox', { name: /^Idioma/ })
  await expect(language).toHaveValue('es')
  await expect(dialog).toContainText('¿El taller es presencial?')
  const summary = dialog.getByText('Resumen anterior · 1')
  await summary.click()
  await expect(dialog.getByText(/Selección de citas de la conversación/)).toBeVisible()
  await expect(dialog.getByText(/Es gratuito/)).toBeVisible()
  await language.selectOption('en')
  await expect(button(page, 'Vaciar contexto')).toBeDisabled()
  await button(page, 'Guardar preferencias').click()
  await button(page, 'Cancelar').click()
  expect(actions).toEqual(['view'])
  await button(page, 'Guardar preferencias').click()
  await button(page, 'Confirmar').click()
  await expect(dialog).toContainText('Preferencias guardadas.')
  expect(memory.preferences).toEqual({ language: 'en' })
  await button(page, 'Vaciar contexto').click()
  await button(page, 'Confirmar').click()
  await expect(dialog).toContainText('Sin intercambios recientes disponibles.')
  await expect(summary).toHaveCount(0)
  await expect(dialog.getByText(/Es gratuito/)).toHaveCount(0)
  await expect(language).toHaveValue('en')
  await button(page, 'Olvidar todo').click()
  await button(page, 'Confirmar').click()
  await expect(language).toHaveValue('')
  await expect(dialog).toContainText('Preferencias y contexto eliminados.')
  // Even with an empty recent sample there may be older exchanges to exclude.
  await expect(button(page, 'Olvidar todo')).toBeEnabled()
  await expect(button(page, 'Vaciar contexto')).toBeEnabled()
  await button(page, 'Volver a conversaciones').click()
  await expect(dialog).toContainText('Ana Torres')
  expect(actions).toEqual(['view', 'save', 'clear_context', 'forget'])
  expect(app.actions).toEqual([])
  app.verify()
})

// All endpoints, including the optional model call, stay inside this browser fixture.
for (const width of [375, 1440]) test('Agentes · revisa una imagen y responde con el original sin publicarlo a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width, 'private')
  const [png, thumbnail] = await page.evaluate(() => [640, 128].map(size => {
    const canvas = document.createElement('canvas')
    canvas.width = size
    canvas.height = size * 9 / 16
    const pen = canvas.getContext('2d')!
    pen.fillStyle = '#065f46'
    pen.fillRect(0, 0, canvas.width, canvas.height)
    pen.fillStyle = '#fff'
    pen.font = 'bold ' + size / 15 + 'px sans-serif'
    pen.fillText('Taller Faro · 18 h', size / 10, size / 4)
    return canvas.toDataURL(size === 640 ? 'image/png' : 'image/jpeg').split(',')[1]
  }))
  const buffer = Buffer.from(png, 'base64')
  const image = { id: '10000000-1234-4123-8111-111111111112', name: 'Taller_Faro.png', size: buffer.length, thumbnail }
  const description = 'El taller Faro se inicia a las 18 h.'
  const rule = 'Cuando pidan el afiche de Faro.'
  let uploaded = false, originals = 0, reads = 0
  await page.route(/\/api\/ai-bots\/images(?:\/[^?]*)?$/, async route => {
    const req = route.request()
    const suffix = new URL(req.url()).pathname.slice('/api/ai-bots/images'.length)
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
    if (suffix === '/' + image.id + '/describe') {
      expect(req.method()).toBe('POST')
      expect(req.postDataJSON()).toMatchObject({ confirmed: true, key_revision: app.data.key_revision })
      reads++
      app.data.requests++
      app.data.trials++
      return route.fulfill({ json: { account_id: account, id: image.id, text: description } })
    }
    if (suffix === '/' + image.id) {
      expect(req.method()).toBe('GET')
      originals++
      return route.fulfill({ contentType: 'image/png', body: buffer })
    }
    expect(suffix).toBe('')
    if (req.method() === 'GET') return route.fulfill({ json: { account_id: account, images: uploaded ? [image] : [] } })
    expect(req.method()).toBe('POST')
    expect(req.headers()['content-type']).toContain('multipart/form-data')
    expect(req.postDataBuffer()?.includes(buffer)).toBe(true)
    uploaded = true
    return route.fulfill({ json: { account_id: account, image } })
  })
  await page.route('**/api/ai-bots/luna/test', route => {
    expect(route.request().postDataJSON().question).toBe('¿Me envías el afiche de Faro?')
    app.data.requests++
    app.data.trials++
    app.data.bots[0].tested = true
    return route.fulfill({ json: { local: false, outcome: 'image', knowledge_version: 'f'.repeat(64),
      reply: { text: description, handoff: false, image_id: image.id } } })
  })
  await button(page, 'Ajolote').click()
  await nav(page, /Conocimiento/).click()
  await button(page, 'Añadir imagen').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Aquí podrás reutilizar')
  await page.getByLabel('Archivo de imagen').setInputFiles({ name: image.name, mimeType: 'image/png', buffer })
  await button(page, 'Usar imagen').click()
  await expect(page.getByLabel('Título de la ficha')).toHaveValue('Taller Faro')
  await expect(page.getByRole('textbox', { name: 'Contenido', exact: true })).toHaveValue('')
  await button(page, 'Leer con IA').click()
  await expect(dialog).toContainText('Se enviará esta imagen a OpenAI')
  await expect.poll(() => originals).toBe(1)
  expect(reads).toBe(0)
  await button(page, 'Enviar a OpenAI').click()
  await expect(page.getByLabel('Texto sugerido')).toHaveValue(description)
  expect(app.data).toMatchObject({ trials: 5, requests: 32 })
  expect(app.data.bots[0].tested).toBe(false)
  await button(page, 'Aplicar a la ficha').click()
  await page.getByLabel(/^Cuándo enviar la imagen/).fill(rule)
  await button(page, /^Guardar/).click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  expect(app.data.bots[0].profile).toMatchObject({
    avatar: 'axolotl', articles: [{ image_id: image.id, send_when: rule, text: description }],
  })
  const trialTab = nav(page, /Prueba/)
  if (await trialTab.isVisible()) await trialTab.click()
  await page.getByLabel('Pregunta de prueba').fill('¿Me envías el afiche de Faro?')
  await button(page, 'Enviar prueba a OpenAI').click()
  const log = page.getByRole('log', { name: 'Mensajes de prueba' })
  await expect(log).toContainText(description)
  await expect(log).toContainText('Adjunta una imagen')
  expect(app.data).toMatchObject({ trials: 6, requests: 33 })
  const preview = log.getByRole('button', { name: 'Ampliar ' + image.name })
  await expect(preview.locator('img')).toHaveJSProperty('naturalWidth', 640)
  await preview.click()
  await expect(dialog.getByRole('img')).toHaveJSProperty('naturalWidth', 640)
  expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  await page.keyboard.press('Escape')
  await button(page, 'Reiniciar prueba').click()
  await expect(preview).toHaveCount(0)
  expect(originals).toBe(2)
  expect(reads).toBe(1)
  expect(app.data.bots[0].publication).toBeNull()
  expect(app.actions).toEqual(['save'])
  app.verify()
})

for (const width of [375, 1440]) test('Agentes · exclusiones por número sin cambiar la línea publicada a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  const original = structuredClone(app.data.bots[0].publication)
  const pilot = original!.pilot_phones[0]
  const other = '12025550127'
  let phones: string[] = []
  let version = 'a'.repeat(64)
  const changes: string[] = []
  await page.route('**/api/ai-bots/luna/exclusions', route => {
    const req = route.request()
    const body = req.postDataJSON()
    expect(req.method()).toBe('POST')
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
    if (body.action === 'view') expect(body).toEqual({ action: 'view' })
    else {
      changes.push(body.action)
      if (body.action === 'add') {
        expect(body).toEqual({ action: 'add', confirmed: true, version, phones: [pilot, other] })
        phones = [other, pilot]
        version = 'b'.repeat(64)
      } else {
        expect(body).toEqual({ action: 'remove', confirmed: true, version, phones: [pilot] })
        phones = [other]
        version = 'c'.repeat(64)
      }
    }
    return route.fulfill({ json: { account_id: account, bot_id: 'luna', limit: 500, phones, version } })
  })
  await nav(page, /WhatsApp/).click()
  await button(page, 'Gestionar excepciones').click()
  const dialog = page.getByRole('dialog')
  const field = dialog.getByLabel('Números con código de país')
  await field.fill('+' + pilot + ', ' + pilot)
  await expect(dialog.getByRole('alert')).toContainText('repetido')
  await expect(button(page, 'Excluir número')).toBeDisabled()
  await field.fill('+' + pilot + '\n+1 (202) 555-0127')
  await button(page, 'Excluir 2 números').click()
  await expect(dialog.getByRole('button', { name: 'Quitar +' + pilot })).toBeVisible()
  expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  await page.keyboard.press('Escape')
  await expect(page.getByText(/número de prueba está excluido/)).toBeVisible()
  await button(page, 'Gestionar excepciones').click()
  await button(page, 'Quitar +' + pilot).click()
  await expect(dialog).toContainText('Las pausas actuales se mantendrán')
  await button(page, 'Cancelar').click()
  expect(changes).toEqual(['add'])
  await button(page, 'Quitar +' + pilot).click()
  await button(page, 'Quitar excepción').click()
  await expect(dialog).toContainText('Se mantienen las pausas')
  await expect(button(page, 'Quitar +' + pilot)).toHaveCount(0)
  await expect(button(page, 'Quitar +' + other)).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByText(/número de prueba está excluido/)).toHaveCount(0)
  expect(changes).toEqual(['add', 'remove'])
  expect(app.data.bots[0].publication).toEqual(original)
  expect(app.actions).toEqual([])
  app.verify()
})

test('Agentes · copiar solo la voz en móvil no cambia el horario, la publicación ni los permisos', async ({ page }) => {
  const app = await openStudio(page, 375)
  const source = app.data.bots[0]
  const live = structuredClone(source.publication)
  const voice = 'nueva_acropolis@1.0.0-propuesta.1'
  const sections = { voice: { version: voice }, knowledge: { text: 'Horario de otra filial' } }
  const file = { format: 'clarin-agent', schema_version: 1, sections, signature: 'synthetic-package' }
  const draft = { ...source.profile, voice }
  const calls: string[] = []
  await page.route('**/api/ai-bots/transfer/**', route => {
    const req = route.request()
    expect(req.method()).toBe('POST')
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
    const body = req.postDataJSON()
    expect(body.target).toEqual({ bot_id: source.id, revision: 3, key_revision: 1 })
    expect(body.file).toEqual(file)
    const ok = { success: true, account_id: account }
    if (!body.selection.sections.length) {
      calls.push('inspect')
      return route.fulfill({ json: { ...ok, sections, available: ['voice', 'knowledge'] } })
    }
    expect(body.selection).toMatchObject({ sections: ['voice'], replace: [], accept_policy: false })
    if (req.url().endsWith('/preview')) {
      calls.push('compare')
      return route.fulfill({ json: { ...ok, draft, token: 'qa-comparison' } })
    }
    expect(body.token).toBe('qa-comparison')
    calls.push('confirm')
    Object.assign(source, { profile: draft, revision: 4, tested: false })
    return route.fulfill({ json: { ...ok, bot_id: source.id } })
  })
  await button(page, 'Importar o exportar agente').click()
  await button(page, 'Importar archivo').click()
  await page.getByLabel('Elegir archivo de agente').setInputFiles({
    name: 'voz.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)),
  })
  await page.getByRole('checkbox', { name: 'Base de voz' }).check()
  await button(page, 'Comparar').click()
  const review = page.getByRole('dialog', { name: 'Revisar cambios' })
  await expect(review).toBeVisible()
  await expect(review).not.toContainText('Horario de otra filial')
  expect(await review.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  expect(calls).toEqual(['inspect', 'compare'])
  await button(page, 'Guardar cambios').click()
  await expect(review).toBeHidden()
  await button(page, 'Importar o exportar agente').click()
  await expect(page.getByRole('checkbox', { name: 'Base de voz' })).toBeVisible()
  await expect(button(page, 'Comparar con la plantilla')).toHaveCount(0)
  expect(calls).toEqual(['inspect', 'compare', 'confirm'])
  expect(source.profile.knowledge).toBe(profile.knowledge)
  expect(source.publication).toEqual(live)
  expect(app.actions).toEqual([])
  app.verify()
})

for (const width of [375, 1440]) test('Agentes · revisar copia externa sin tocar el agente publicado a ' + width + ' px', async ({ page }) => {
  const app = await openStudio(page, width)
  const source = app.data.bots[0]
  const before = structuredClone(source)
  const sections = { knowledge: { text: 'Los talleres locales se atienden los sábados.' } }
  const file = { format: 'clarin-agent', schema_version: 1, sections, signature: 'external-fixture' }
  const draft = { ...profile, name: 'Mi copia', knowledge: sections.knowledge.text }
  const calls: string[] = []
  await page.route('**/api/ai-bots/transfer/**', route => {
    const req = route.request()
    const body = req.postDataJSON()
    expect(body.file).toEqual(file)
    if (!body.external_copy) {
      expect(body.target.bot_id).toBe(source.id)
      calls.push('reject')
      return route.fulfill({ status: 422, json: { success: false, account_id: account, external_available: true } })
    }
    expect(body.target).toEqual({ revision: 0, key_revision: 1 })
    const ok = { success: true, account_id: account, external_copy: true }
    if (!body.selection.sections.length) {
      calls.push('inspect')
      return route.fulfill({ json: { ...ok, sections, available: ['knowledge'] } })
    }
    expect(body.selection).toMatchObject({ sections: ['knowledge'], replace: [] })
    expect(body.name).toBe(draft.name)
    if (req.url().endsWith('/preview')) {
      calls.push('compare')
      return route.fulfill({ json: { ...ok, draft, token: 'review-fixture' } })
    }
    expect(body).toMatchObject({ reviewed_external: true, token: 'review-fixture' })
    calls.push('confirm')
    if (width === 375) app.payload.encryption_ready = false
    app.data.bots.push({ ...source, profile: draft, id: 'copy', publication: null, revision: 1, tested: false })
    return route.fulfill({ json: { ...ok, bot_id: 'copy' } })
  })
  await button(page, 'Importar o exportar agente').click()
  await button(page, 'Importar archivo').click()
  await page.getByLabel('Elegir archivo de agente').setInputFiles({
    name: 'agente.clarin-agent (1).json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(file)),
  })
  await button(page, 'Revisar como copia externa').click()
  await page.getByLabel('Nombre del nuevo agente').fill(draft.name)
  await expect(page.getByLabel('Destino del archivo')).toHaveCount(0)
  await button(page, 'Seleccionar todo').click()
  await button(page, 'Comparar').click()
  const review = page.getByRole('dialog', { name: 'Revisar cambios' })
  await expect(review).toBeVisible()
  await review.getByText('Información verificada', { exact: true }).click()
  await expect(review.getByText(draft.knowledge)).toBeVisible()
  expect(await review.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  await expect(button(page, 'Crear borrador')).toBeDisabled()
  expect(calls).toEqual(['reject', 'inspect', 'compare'])
  await review.getByRole('checkbox', { name: /He revisado el contenido/ }).check()
  await button(page, 'Crear borrador').click()
  await expect(review).toBeHidden()
  await expect(page.getByText(/Borrador guardado\. Revisa/)).toBeVisible()
  if (width === 375) {
    await button(page, 'Cerrar aviso').click()
    await expect(page.getByText(/El servidor debe habilitar el cifrado para usar OpenAI/)).toBeVisible()
  }
  expect(calls).toEqual(['reject', 'inspect', 'compare', 'confirm'])
  expect(source).toEqual(before)
  expect(app.actions).toEqual([])
  app.verify()
})

for (const width of [320, 375, 1024, 1440]) test('Solicitud privada guiada con acompañante y agenda a ' + width + ' px', async ({ page }) => {
  const studio = await openStudio(page, width, 'intake')
  const trial = nav(page, /Prueba/)
  if (await trial.isVisible()) await trial.click()
  const input = page.getByLabel('Pregunta de prueba')
  const attempts: string[] = []
  await page.route('**/api/ai-bots/luna/test', async route => {
    const body = route.request().postDataJSON()
    expect(body.phone_state).toBe('absent')
    expect(body.history).toEqual([])
    if (attempts.length) expect(body.conversation_token).toBe('step-' + attempts.length)
    attempts.push(body.question)
    const count = attempts.length
    const done = count > 1
    const common = {activity:'Taller de prueba',kind:'registration',state:done?'pending':'draft',session:done?'10 ene. · 18:30':'',sample_slot:'2099-01-10T18:30:00-05:00'}
    const shared = {email:'elena@example.invalid',participation_date:'2099-01-10'}
    const text = done ? 'Tu solicitud está pendiente de revisión.' : '¿Me compartes nombre completo, correo y fecha? El celular es opcional.'
    await route.fulfill({json:{success:true,reply:{text,handoff:false},outcome:'answer',knowledge_version:'current',
      conversation_token:'step-'+count,exclude_from_history:true,simulated_requests:[
        {...common,role:'primary',fields:done?{...shared,full_name:'Elena Prado'}:{}},
        ...(count>2?[{...common,role:'companion',fields:{...shared,full_name:'Diego Prado'}}]:[]),
      ]}})
  })
  await page.getByText('Solo usuario', { exact: true }).click()
  await expect(page.getByRole('radio', { name: 'Solo usuario' })).toBeChecked()
  await capture(page, 'solicitud-inicio-'+width)
  await button(page, 'Quiero registrarme').click()
  expect(attempts).toEqual([])
  await input.press('Enter')
  await button(page, 'Completar con datos ficticios').click()
  await expect(input).toHaveValue(/Elena Prado.*10\/01\/2099 a las 18:30/)
  expect(attempts).toEqual(['Quiero registrarme'])
  await input.press('Enter')
  await button(page, 'Probar con acompañante').click()
  await expect(input).toHaveValue(/Diego Prado.*mismo correo y la misma fecha/)
  expect(attempts).toHaveLength(2)
  await input.press('Enter')
  await page.getByText('2 de 2 para revisión').click()
  await expect(page.getByText('Diego Prado',{exact:true})).toBeVisible()
  await page.getByText('Diego Prado',{exact:true}).scrollIntoViewIfNeeded()
  await capture(page, 'solicitud-grupo-'+width)
  await button(page,'Reiniciar prueba').click()
  await expect(page.getByText('Solicitudes simuladas')).toHaveCount(0)
  await nav(page, /Agenda/).click()
  await button(page,/Taller de prueba/).click()
  await expect(page.getByLabel('Nombre de la actividad')).toHaveValue('Taller de prueba')
  await button(page,'Pausar sesión 2 de Taller de prueba').click()
  await expect(button(page,'Activar sesión 2 de Taller de prueba')).toBeVisible()
  await capture(page, 'solicitud-agenda-'+width)
  expect(studio.actions).toEqual([])
  studio.verify()
})

for (const width of [320, 768, 1440]) test('Seguimiento · agenda, permisos y ventana ampliada a ' + width + ' px', async ({page}) => {
  const app = await openStudio(page,width)
  await nav(page,/Seguimiento/).click()
  const toggle = page.getByRole('switch',{name:'Seguimiento automático'})
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect(page.getByLabel('Primera',{exact:false}).first()).toHaveValue('3')
  await page.getByRole('button',{name:'Domingo'}).click()
  await capture(page,'seguimiento-'+width)
  await button(page,/^Guardar/).click()
  await expect(page.getByText(/^Borrador guardado\./)).toBeVisible()
  expect(app.data.bots[0].profile.follow_up).toMatchObject({ enabled:true,first:3,second:20,third:0,days:126 })
  let authorized=false
  await page.route('**/api/ai-bots/luna/conversations',route=>route.fulfill({json:{
    success:true,account_id:account,publication_id:'live',server_time:'2026-12-30T16:11:00Z',
    conversations:[{id:'ana',name:'Ana Torres',phone:'51900000009',state:'automatic',suggestions:true,version:'a'.repeat(64),
      follows:[{id:'abc',version:'def',title:'Taller de filosofía',status:'waiting',reason:authorized?'authorize':'permission',
        attempts:0,due_at:authorized?'2026-12-30T19:00:00Z':null,expires_at:'2027-01-02T16:11:00Z',timeline:[{event:'permission',at:'2026-12-30T16:11:00Z'}]}]}]
  }}))
  await page.route('**/api/ai-bots/luna/followup',route=>{
    expect(route.request().postDataJSON()).toEqual({publication_id:'live',id:'abc',version:'def',chat_id:'ana',confirmed:true,action:'authorize'})
    authorized=true
    return route.fulfill({json:{success:true,account_id:account,publication_id:'live'}})
  })
  // Narrow screens switch to the trial after saving. Return to the editor.
  await nav(page, /Perfil/).click()
  await button(page,'Conversaciones del agente').click()
  const dialog=page.getByRole('dialog')
  await dialog.getByRole('button',{name:'Maximizar conversaciones'}).click()
  await dialog.getByLabel('Filtrar por seguimiento').selectOption('interested')
  await dialog.getByRole('button',{name:/Taller de filosofía/}).click()
  await capture(page,'pendientes-'+width)
  await button(page,'Confirmar autorización').click()
  expect(authorized).toBe(false)
  await button(page,'Confirmar permiso').click()
  await expect(dialog).toContainText('Próxima revisión')
  expect(authorized).toBe(true)
  await button(page,'Restaurar tamaño').click()
  expect(await dialog.evaluate(el=>el.scrollWidth-el.clientWidth)).toBeLessThanOrEqual(1)
  app.verify()
})
