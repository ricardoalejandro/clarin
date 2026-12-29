import { test, expect, type Page } from '@playwright/test'
import { starterProfiles, type Assistant, type Snapshot } from '../frontend/src/components/bots/botStudio'

test.setTimeout(120_000)
const baseURL = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const account = 'bots-qa'
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: typeof name === 'string' })
const nav = (page: Page, name: RegExp) => page.getByRole('navigation', { name: 'Configurar asistente' }).getByRole('button', { name })
const profile: Assistant['profile'] = {
  name: 'Luna · Atención', tone: 'friendly',
  personality: 'Saluda con calidez, responde en frases cortas y pregunta qué necesita la persona antes de sugerir un servicio.',
  topics: 'Horarios de atención, ubicación de las sedes, servicios y requisitos para una primera visita.',
  boundaries: 'Deriva los cambios de cita, reclamos y consultas que requieran revisar una cuenta.',
  knowledge: 'Atendemos de lunes a viernes, de 9 a 18 h, en nuestra sede de Miraflores. Para la primera visita solo hace falta una reserva previa.',
  examples: 'Cliente — ¿Abren los sábados?\nLuna — Los sábados descansamos. ¿Te vendría bien venir entre semana?',
}
const emptyUsage: Assistant['usage'] = { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null }
const missingHours = 'No tengo el horario confirmado. ¿Quieres que te atienda alguien del equipo?'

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
    encryption_ready: true, max_bots: 20, trial_limit: 50, account_limit: 1000,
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

async function openStudio(page: Page, width: number, mode: 'empty' | 'ready' | 'error' | 'denied' | 'private' = 'ready') {
  await page.setViewportSize({ width, height: width >= 1024 ? 960 : width === 320 ? 640 : 844 })
  const payload = fixture(mode === 'empty')
  const data = payload.state
  if (mode === 'private') {
    data.lines = []
    data.bots = [{
      ...data.bots[0], profile: { ...profile, ...starterProfiles[0].profile, knowledge: 'test', examples: '' },
      tested: false, publication: null, usage: emptyUsage,
    }]
  }
  const questions: { question: string; history: { question: string; answer: string }[] }[] = []
  const designs: { profile: Assistant['profile']; question: string; history: { question: string; answer: string }[] }[] = []
  const controls = [
    { id: 'ana', name: 'Ana Torres', phone: '51900000009', state: 'automatic', version: 'a'.repeat(64) },
    { id: 'leo', name: 'Leonardo Núñez', phone: '51900000010', state: 'handoff', version: 'b'.repeat(64) },
    { id: 'carla', name: 'Carla Mendoza', phone: '51900000011', state: 'human', version: 'c'.repeat(64) },
    { id: 'pedro', name: 'Pedro Marín', phone: '51900000012', state: 'protected', version: 'd'.repeat(64) },
  ]
  if (data.bots[0]?.publication) data.bots[0].publication.pilot_phones = controls.map(item => item.phone)
  const actions: string[] = []
  const external: string[] = []
  const errors: string[] = []
  let status = mode === 'denied' ? 403 : mode === 'error' ? 503 : 200
  page.on('pageerror', error => errors.push(error.message))
  await page.routeWebSocket('**/ws**', socket => socket.onMessage(() => {}))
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
      if (status !== 200) return route.fulfill({ status, json: { success: false, error: 'No se pudo comprobar el acceso.' } })
      expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-bot-qa')
      if (req.method() === 'GET') result = payload
      else {
        const body = req.postDataJSON()
        const [, , , id, action] = path.split('/')
        const bot = data.bots.find(b => b.id === id)
        if (action === 'conversations') {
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
          result = { account_id: account, publication_id: 'live', conversations: controls.filter(row => !body.phone || row.phone === body.phone) }
        } else if (id === 'openai') {
          actions.push('key')
          data.configured = !!body.key
          data.key_revision++
        } else if (id === 'design') {
          expect(req.method()).toBe('POST')
          expect(Object.keys(body).sort()).toEqual(['history', 'key_revision', 'profile', 'question'])
          expect(body.key_revision).toBe(data.key_revision)
          designs.push(body)
          actions.push('design')
          data.requests++
          data.trials++
          const next = { ...body.profile, ...profile, name: 'Inés', tone: designs.length === 1 ? 'friendly' : 'professional' }
          result = { proposal: { message: designs.length === 1 ? '¿Quieres ajustar el tono?' : 'Te propongo un tono profesional.', profile: next } }
        } else if (action === 'test' && bot) {
          actions.push('test')
          questions.push({ question: body.question, history: body.history })
          const local = body.question === 'Quiero hablar con un asesor'
          const handoff = local || body.question === 'Sí' || body.question === 'Solicito un reembolso'
          if (!local) {
            data.requests++
            data.trials++
          }
          if (!handoff) bot.tested = true
          const answer = bot.profile.knowledge === 'test' ? missingHours : '¡Hola! Te atendemos de lunes a viernes, de 9 a 18 h, en la sede de Miraflores. ¿Qué día te gustaría venir?'
          result = { local, reply: { text: handoff ? '' : answer, handoff } }
        } else if (action === 'activate' && bot) {
          actions.push('activate')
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
  await expect(page.getByRole('heading', { name: 'Bots con IA' })).toBeVisible({ timeout: 25000 })
  await expect(status !== 200 ? button(page, 'Volver a intentar') : page.getByLabel('Nombre del asistente')).toBeVisible({ timeout: 10000 })
  return { actions, data, questions, designs, status: (next: number) => { status = next }, verify: () => { expect(errors).toEqual([]); expect(external).toEqual([]) } }
}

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
  await button(page, 'Nuevo asistente').click()
  const name = page.getByLabel('Nombre del asistente')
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
  await expect(button(page, 'Activar para pruebas')).toBeDisabled()
  await capture(page, 'sin-linea-' + width)
  await nav(page, /Perfil/).click()
  await page.getByRole('radio', { name: /Sol/ }).locator('..').click()
  await button(page, /^Guardar/).click()
  await expect(trial).toContainText('GPT-6.2 Sol')
  await expect(trial.getByRole('log')).not.toContainText('Miraflores')
  expect(bot.tested).toBe(false)
  expect(app.data.bots[0].profile.model).toBeUndefined()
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
  await button(page, 'Gestionar clave de OpenAI').click()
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
  const name = page.getByLabel('Nombre del asistente')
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
  const name = page.getByLabel('Nombre del asistente')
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
  await button(page, 'Nuevo asistente').click()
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
  await button(page, 'Conversaciones del asistente').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Ana Torres')
  await expect(dialog).toContainText('Pausa de seguridad')
  const person = (name: string) => dialog.getByRole('listitem').filter({ hasText: name })
  await expect(person('Pedro').getByRole('button')).toHaveCount(0)
  await expect(person('Pedro').getByRole('link')).toHaveAttribute('href', '/dashboard/chat-api?open=pedro&device=api')
  await expect(person('Carla').getByRole('button', { name: 'Mantener pausa' })).toBeVisible()
  expect(await dialog.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1)
  await capture(page, 'control-' + width)
  await person('Ana').getByRole('button', { name: 'Tomar control' }).click()
  await expect(dialog.getByRole('link', { name: 'Abrir en Chat API' })).toHaveAttribute('href', '/dashboard/chat-api?open=ana&device=api')
  await expect(dialog).toContainText('hasta que un administrador')
  await capture(page, 'control-confirmar-' + width)
  expect(app.actions).toEqual([])
  await dialog.getByRole('button', { name: 'Tomar control' }).click()
  await expect(person('Ana')).toContainText('Pausa manual')
  await person('Ana').getByRole('button', { name: 'Reanudar' }).click()
  await expect(dialog).toContainText('solo responderá a mensajes nuevos')
  await button(page, 'Reanudar asistente').click()
  await expect(person('Ana')).toContainText('Asistente')
  await dialog.getByLabel('Número de WhatsApp').fill('+51 900 000 010')
  await button(page, 'Buscar número').click()
  await expect(dialog.getByRole('listitem')).toHaveCount(1)
  await expect(dialog).toContainText('Leonardo')
  await dialog.getByLabel('Número de WhatsApp').fill('51911111111')
  await button(page, 'Buscar número').click()
  await expect(dialog).toContainText('No hay coincidencias')
  await button(page, 'Limpiar búsqueda').click()
  await expect(person('Carla')).toBeVisible()
  app.status(403)
  await button(page, 'Actualizar lista').click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByLabel('Nombre del asistente')).toHaveCount(0)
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
  await capture(page, 'prueba-' + width)
  await nav(page, /WhatsApp|Canal/).click()
  await expect(button(page, /^Solo pruebas/)).toHaveAttribute('aria-pressed', 'true')
  await capture(page, 'canal-' + width)
  await button(page, /^Todos/).click()
  await button(page, 'Actualizar').click()
  const confirm = page.getByRole('dialog')
  await expect(confirm).toContainText('OpenAI cobra')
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
  await expect(button(page, 'Gestionar clave de OpenAI')).toBeVisible()
  expect(await page.evaluate(() => JSON.stringify([sessionStorage, localStorage]))).not.toContain(fake)
  await button(page, 'Atención').click()
  await page.getByLabel('Nombre del asistente').fill('Luna')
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
  await expect(handoff).toBeVisible()
  await expect(log).not.toContainText('Sin consumo de OpenAI')
  await expect(log).not.toContainText('24 h')
  await expect(button(page, /Elegir línea/)).toHaveCount(0)
  expect(app.data.bots[0].tested).toBe(false)
  await button(page, 'Reiniciar prueba').click()
  await button(page, hours).click()
  await expect(input).toHaveValue(hours)
  await input.press('Enter')
  await expect(log).toContainText(missingHours)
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
  expect(app.questions.at(-1)).toEqual({ question: 'Sí', history: [{ question: hours, answer: missingHours }] })
  expect(app.data.trials).toBe(7)
  await input.fill('Quiero hablar con un asesor')
  await input.press('Enter')
  await expect(log).toContainText('Sin consumo de OpenAI')
  await expect(handoff).toHaveCount(2)
  expect(app.questions.at(-1)?.history).toEqual([])
  expect(app.data.trials).toBe(7)
  await expect(button(page, hours)).toBeInViewport()
  await capture(page, 'derivacion-privada-' + width)
  await button(page, hours).click()
  await expect(input).toHaveValue(hours)
  await expect(input).toBeFocused()
  expect(app.actions).toEqual(['test', 'test', 'test', 'test'])
  app.verify()
})

test('Control de acceso, reintento y conflicto sin sobrescribir', async ({ page }) => {
  const app = await openStudio(page, 1280, 'error')
  await capture(page, 'error')
  app.status(403)
  await button(page, 'Volver a intentar').click()
  await expect(page.getByRole('heading', { name: 'Acceso restringido' })).toBeVisible()
  await expect(button(page, 'Gestionar clave de OpenAI')).toHaveCount(0)
  await expect(button(page, 'Conectar OpenAI')).toHaveCount(0)
  app.status(200)
  await button(page, 'Volver a intentar').click()
  const name = page.getByLabel('Nombre del asistente')
  await name.fill('Versión local')
  await button(page, 'Nuevo asistente').click()
  await button(page, 'Cancelar').click()
  await expect(name).toHaveValue('Versión local')
  app.status(409)
  await button(page, 'Guardar borrador').click()
  await expect(button(page, 'Guardar borrador')).toBeDisabled()
  await expect(name).toHaveValue('Versión local')
  app.status(200)
  await button(page, 'Actualizar asistentes').click()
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
    await expect(page.getByText('Privadas 5/50')).toBeVisible()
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
