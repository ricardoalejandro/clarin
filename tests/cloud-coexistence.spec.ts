import { test, expect, type Page } from '@playwright/test'
import { officialWhatsApp, cloudTestAccount, cloudTestUser, studioSession } from './helpers/officialMetaFixture'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const settings = base + '/dashboard/settings?tab=whatsapp-api'
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
test.setTimeout(150_000)
test.use({ actionTimeout: 20_000 })

async function capture(page: Page, name: string) {
  if (process.env.CLARIN_QA_ARTIFACTS) {
    await page.addStyleTag({ content: 'nextjs-portal{display:none!important}' })
    await page.screenshot({ path: process.env.CLARIN_QA_ARTIFACTS + '/cloud-' + name + '.png', animations: 'disabled' })
  }
}

test('Coexistencia · consentimiento explícito, cancelación y reintentos', async ({ page }) => {
  const fixture = await officialWhatsApp(page, base)
  await page.addInitScript(() => {
    window.FB = {
      init: () => {},
      login(callback: (response: object) => void) {
        const event = new MessageEvent('message', { origin: 'https://www.facebook.com', data: { type: 'WA_EMBEDDED_SIGNUP', event: 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING', data: { waba_id: '1000010', phone_number_id: '1000011' } } })
        callback({ authResponse: { code: 'simulated' } })
        window.dispatchEvent(event)
        window.dispatchEvent(event)
      },
    }
  })
  await page.goto(settings)
  await expect(button(page, 'Conectar número')).toBeEnabled({ timeout: 45000 })
  await capture(page, 'settings')
  await button(page, 'Conectar número').click()
  await expect(page.getByLabel('Historial de conversaciones')).not.toBeChecked()
  await page.getByLabel('Contactos de WhatsApp').check()
  await button(page, 'Continuar con Meta').click()
  await expect(page.getByText('WhatsApp Business y Clarín ya comparten este número.')).toBeVisible()
  expect(fixture.mutations).toHaveLength(1)
  expect(fixture.mutations[0].data).toMatchObject({ sync_contacts: true, sync_history: false, account_id: cloudTestAccount })
  await button(page, 'Importar historial').click()
  await page.keyboard.press('Escape')
  expect(fixture.mutations).toHaveLength(1)
  await button(page, 'Importar historial').click()
  await button(page, 'Solicitar a Meta').click()
  await expect(page.getByText('Esperando a Meta', { exact: true })).toBeVisible()
  await button(page, 'Desconectar').click()
  await button(page, 'Cancelar').click()
  expect(fixture.mutations).toHaveLength(2)
})

test('Coexistencia · una solicitud antigua sin lotes permite consultar novedades sin volver a pedir el historial', async ({ page }) => {
  const fixture = await officialWhatsApp(page, base)
  const history = {
    device_id: 'line-1', kind: 'history', lifecycle: 'connected', state: 'accepted',
    deadline: new Date(Date.now() - 900_000).toISOString(), received: 0, skipped: 0, errors: 0, pending: 0, progress: 0,
  }
  await page.route('**/api/whatsapp-api/coexistence', route => route.fulfill({ json: { success: true, sync: [history] } }))
  await page.goto(settings)
  await expect(page.getByText('Sin novedades', { exact: true })).toBeVisible({ timeout: 45000 })
  await expect(button(page, 'Importar historial')).toHaveCount(0)
  Object.assign(history, { state: 'receiving', received: 42, progress: 25 })
  await button(page, 'Actualizar').click()
  await expect(page.getByText('Recibiendo', { exact: true })).toBeVisible()
  await expect(page.getByLabel('Importando historial')).toHaveAttribute('value', '25')
  Object.assign(history, { state: 'complete', progress: 100 })
  await button(page, 'Actualizar').click()
  await expect(page.getByText('Sincronizado', { exact: true })).toBeVisible()
  expect(fixture.mutations).toHaveLength(0)
})

test('Plantillas · vista previa, ejemplos, revisión y envío único', async ({ page }) => {
  const fixture = await officialWhatsApp(page, base)
  await page.goto(settings)
  await button(page, 'Conectar número').waitFor({ timeout: 45000 })
  await button(page, 'Plantillas').click()
  await button(page, 'Nueva plantilla').click()
  await page.getByLabel('Nombre de la plantilla').fill('confirmacion_taller')
  await page.getByLabel('Encabezado').fill('Inscripción confirmada')
  await page.getByLabel('Mensaje', { exact: true }).fill('Hola {{1}}, te esperamos el {{2}} en el taller de fotografía.')
  await page.getByLabel('Ejemplo para {{1}}').fill('Clara')
  await page.getByLabel('Ejemplo para {{2}}').fill('jueves a las 10')
  await expect(page.getByText('Hola Clara, te esperamos el jueves a las 10 en el taller de fotografía.')).toBeVisible()
  for (const width of [1440, 1280, 1024, 768, 375, 320]) {
    await page.setViewportSize({ width, height: width < 400 ? 700 : 900 })
    await expect(button(page, 'Revisar')).toBeInViewport()
    expect(await page.locator('dialog').evaluate(dialog => dialog.scrollWidth - dialog.clientWidth)).toBeLessThan(2)
    if (width === 1440 || width === 320) await capture(page, 'template-' + width)
  }
  await button(page, 'Revisar').click()
  expect(fixture.mutations).toHaveLength(0)
  await button(page, 'Enviar a Meta').click()
  await expect(page.getByText('En revisión')).toBeVisible()
  expect(fixture.mutations).toHaveLength(1)
  expect(fixture.mutations[0].data.examples).toEqual(['Clara', 'jueves a las 10'])
})

test('Chat API · historial largo, borradores, respuestas tardías y dirección privada', async ({ page }) => {
  const fixture = await officialWhatsApp(page, base, true)
  await page.goto(base + '/dashboard/chat-api', { waitUntil: 'domcontentloaded', timeout: 90_000 })
  const clara = page.getByRole('button', { name: /Clara Soto/ })
  const manuel = page.getByRole('button', { name: /Manuel Prieto/ })
  const composer = page.getByPlaceholder('Escribe un mensaje')
  await clara.click({ timeout: 45000 })
  await button(page, 'Ver mensajes anteriores').click()
  await expect(page.getByText('Mensaje anterior 0', { exact: true })).toHaveCount(1)
  const history = page.locator('[data-chat-messages-viewport]')
  await history.evaluate(el => { el.scrollTop = 560 })
  await expect(button(page, 'Ir al último mensaje')).toBeVisible()
  await composer.fill('Borrador de prueba')
  await manuel.click()
  await expect(page.getByText(/Número privado/)).toBeVisible()
  await expect(composer).toHaveValue('')
  await clara.click()
  await expect(composer).toHaveValue('Borrador de prueba')
  await expect(page.getByText('Mensaje anterior 0', { exact: true })).toHaveCount(1)
  await expect.poll(() => history.evaluate(el => el.scrollTop)).toBe(560)
  const release = fixture.pauseReply()
  await button(page, 'Enviar mensaje').click()
  await expect.poll(() => fixture.mutations.length).toBe(1)
  await manuel.click()
  await composer.fill('Otro texto')
  release()
  await expect(button(page, 'Enviar mensaje')).toBeEnabled()
  await expect(composer).toHaveValue('Otro texto')
  // The preview belongs in Clara's row, never in Manuel's open thread.
  await expect(clara).toContainText('Borrador de prueba')
  await expect(page.getByText('Borrador de prueba', { exact: true })).toHaveCount(1)
  await capture(page, 'chat')
  await page.setViewportSize({ width: 320, height: 700 })
  await expect(button(page, 'Enviar mensaje')).toBeInViewport()
  await capture(page, 'chat-mobile')

  // A delayed receipt must not clear a newer draft, even if the same
  // conversation unmounted and reopened while the request was in flight.
  await page.setViewportSize({ width: 1280, height: 800 })
  const finish = fixture.pauseReply()
  await button(page, 'Enviar mensaje').click()
  await expect.poll(() => fixture.mutations.length).toBe(2)
  await composer.fill('Texto siguiente')
  await clara.click()
  await manuel.click()
  await expect(composer).toHaveValue('Texto siguiente')
  finish()
  await expect(button(page, 'Enviar mensaje')).toBeEnabled()
  await expect(composer).toHaveValue('Texto siguiente')
})

// Both the API and WebSocket are intercepted. This fixture never connects to Meta.
async function cloudDesk(page: Page) {
  await studioSession(page, base)
  const now = Date.now()
  const minutes = (n: number) => new Date(now + n * 60_000).toISOString()
  const lines = ['Estudio Nube', 'Comunidad', 'Archivo'].map((name, i) => ({
    id: 'line-' + i, name, status: i === 2 ? 'disconnected' : 'connected',
    api_sending_enabled: true, api_templates_enabled: true, api_display_phone: '+1 650 555 010' + i,
  }))
  const templates = [
    { id: 'welcome', name: 'confirmacion_taller', language: 'es', device_id: 'line-0', status: 'approved', category: 'UTILITY',
      components: [{ type: 'HEADER', format: 'TEXT', text: 'Taller de fotografía' }, { type: 'BODY', text: 'Hola {{1}}, reservamos tu lugar para el {{2}}.' }, { type: 'FOOTER', text: 'Estudio Nube' }] },
    { id: 'offer', name: 'promocion_fotografia', language: 'es', device_id: 'line-0', status: 'approved', category: 'MARKETING', components: [{ type: 'BODY', text: 'Iniciamos talleres este verano.' }] },
    { id: 'other-line', name: 'invitacion_comunidad', language: 'es', device_id: 'line-1', status: 'approved', components: [{ type: 'BODY', text: 'Te esperamos mañana.' }] },
    { id: 'draft', name: 'sin_aprobar', language: 'es', device_id: 'line-0', status: 'pending' },
    { id: 'video', name: 'con_video', language: 'es', device_id: 'line-0', status: 'approved', components: [{ type: 'HEADER', format: 'VIDEO' }] },
  ]
  const details = [
    ['Clara Soto', 'Perfecto, ¿también puedo llevar mi trípode?', 0],
    ['Mateo Arias', 'Te envié la inscripción de mi hermana.', 1],
    ['Mía Torres', 'Gracias por toda la información.', 0],
    ['Daniel Ortiz', '¿Tienen fechas para enero?', 0],
    ['Lucía Flores', 'Nos vemos el jueves.', 1],
    ['Hugo Duarte', 'Me gustaría participar.', 2],
    ['Sofía Campos', '¿Me guardan dos plazas?', 0],
    ['Tomás Ríos', 'Recibido, muchas gracias.', 1],
    ['Julia Pérez', 'Quisiera ver el programa.', 0],
    ['Adriana Montes', '¿Puedo cambiar el horario?', 1],
    ['Javier Ruiz', 'Todo listo. Hasta pronto.', 0],
  ] as const
  const chats = details.map(([name, last_message, line], index) => ({
    id: 'thread-' + index, account_id: cloudTestAccount, device_id: lines[line].id, device_name: lines[line].name, name: String(name),
    jid: index === 3 ? 'cloud.hidden@bsuid' : '165055501' + (index + 20) + '@s.whatsapp.net',
    last_message, last_message_at: minutes(-index * 23 - 1), customer_service_window_expires_at: minutes(index === 2 || index === 3 ? -10 : 145 - index * 4),
    needs_reply: [0, 1, 6, 8].includes(index), unread_count: index === 1 ? 3 : index === 6 ? 1 : 0,
  }))
  const messages = chats.map((chat, index) => (index ? [chat.last_message] : [
    '¡Hola! ¿Quedan lugares para el taller de fotografía?',
    'Hola, Clara. Sí, tenemos un grupo el jueves a las 10.',
    '¿Hay que llevar cámara profesional?',
    'Puedes traer tu cámara o el móvil. Vamos a trabajar con luz natural.',
    'Buenísimo. Quiero reservar una plaza.',
    'Ya está, te anoté para el jueves. ¿Te paso la dirección?',
    'Sí, por favor.',
    'Nos encontramos en el patio del centro cultural, junto a la biblioteca.',
    chat.last_message,
  ]).map((body, i, all) => {
    const outgoing = index === 0 && i % 2 === 1
    return {
      id: chat.id + '-' + i, chat_id: chat.id, account_id: cloudTestAccount, device_id: chat.device_id,
      message_id: 'wamid.qa-' + index + '-' + i, provider: 'whatsapp_cloud_api',
      body, message_type: 'text', timestamp: minutes(i < all.length - 3 ? -1520 + i * 7 : -1 - (all.length - i - 1) * 5),
      is_read: outgoing || chat.unread_count === 0, is_from_me: outgoing, status: outgoing ? 'read' : 'received',
    }
  }))
  const actions: Record<string, unknown>[] = []
  const wire: string[] = []
  const headers: Record<string, string>[] = []
  const state = {
    failList: false, failMessages: false, uncertain: false, warning: false, empty: false, noLine: false,
    delivery: 'normal' as 'normal' | 'lost' | 'pending' | 'failed' | 'rejected' | 'foreign' | 'expired' | 'unverified' | 'changed-session' | 'changed-line' | 'utility' | 'marketing' | 'marketing-stopped' | 'revoked',
  }
  await page.route('**/api/chat-api/**', async route => {
    const req = route.request()
    const url = new URL(req.url())
    const edge = url.pathname.split('/').at(-1)
    const reply = (json: object, status = 200) => route.fulfill({ status, json: { success: status < 400, ...json } })
    if (req.method() !== 'GET') {
      const payload = req.postDataJSON()
      headers.push(req.headers())
      if (edge === 'read') return reply({ unread_count: 0 })
      actions.push(payload)
      wire.push(req.postData() || '')
      if (edge === 'reaction') return reply({ operation_id: payload.operation_id, state: state.uncertain ? 'provider_outcome_unknown' : 'applied' }, state.uncertain ? 202 : 200)
      if (state.delivery === 'utility') return reply({ code: 'whatsapp_utility_opt_in_required' }, 422)
      if (state.delivery === 'marketing') return reply({ code: 'whatsapp_marketing_opt_in_required' }, 422)
      if (state.delivery === 'marketing-stopped') return reply({ code: 'whatsapp_marketing_stopped' }, 422)
      if (state.delivery === 'revoked') return reply({ code: 'whatsapp_opt_in_required' }, 422)
      if (state.delivery === 'expired') return reply({ code: 'outside_customer_service_window' }, 422)
      if (state.delivery === 'changed-line') return reply({ code: 'chat_binding_changed' }, 409)
      if (state.delivery === 'changed-session') return reply({ code: 'session_scope_changed' }, 409)
      if (state.delivery === 'unverified') return reply({ code: 'cloud_recipient_unverified' }, 409)
      if (state.delivery === 'lost') return route.abort('failed')
      if (state.delivery === 'pending') return reply({ code: 'send_outcome_pending' }, 409)
      if (state.delivery === 'failed') return reply({ code: 'meta_send_failed' }, 502)
      if (state.delivery === 'rejected') return reply({ code: 'meta_send_rejected' }, 422)
      if (state.uncertain) return reply({ code: 'meta_send_state_unknown' }, 502)
      if (state.warning) return reply({ provider_message_id: 'wamid.pending', warning: 'Meta recibió el mensaje. Falta guardarlo en Clarín.' }, 202)
      const chat = chats.find(c => c.id === payload.chat_id) || chats[0]
      const id = 'sent-' + actions.length
      return reply({ operation_id: payload.client_operation_id, chat, message: { ...messages[0][0], id, chat_id: chat.id, device_id: state.delivery === 'foreign' ? 'other-line' : chat.device_id, message_id: 'wamid.' + id, is_from_me: true,
        status: 'sent', body: payload.body || 'Plantilla enviada', timestamp: minutes(0) } })
    }
    if (edge === 'channels') return reply({ channels: state.noLine ? [] : lines })
    if (edge === 'templates') return reply({ templates })
    if (edge === 'messages') {
      if (state.failMessages) return reply({}, 503)
      const history = messages[chats.findIndex(chat => chat.id === url.pathname.split('/').at(-2))] || []
      const end = Math.max(0, history.length - Number(url.searchParams.get('offset')))
      return reply({ messages: history.slice(Math.max(0, end - Number(url.searchParams.get('limit'))), end) })
    }
    if (edge?.startsWith('thread-')) {
      const chat = chats.find(item => item.id === edge)
      return chat ? reply({ chat, device: { id: chat.device_id, account_id: chat.account_id, provider: 'whatsapp_cloud_api' } }) : reply({}, 404)
    }
    if (edge === 'chats') {
      if (state.failList) return reply({}, 503)
      const params = url.searchParams
      const result = state.empty || state.noLine ? [] : chats.filter(chat =>
        (!params.get('device_ids') || chat.device_id === params.get('device_ids'))
        && (!params.get('unread_only') || chat.unread_count)
        && (!params.get('pending_only') || chat.needs_reply)
        && chat.name.toLowerCase().includes((params.get('search') || '').toLowerCase()))
      const offset = Number(params.get('offset'))
      const limit = Number(params.get('limit')) || 100
      return reply({ chats: result.slice(offset, offset + limit), total: result.length })
    }
    return reply({})
  })
  return { actions, wire, headers, state, chats, messages, lines }
}

const actorHeaders = {
  'x-chat-user-id': cloudTestUser,
  'x-chat-account-id': cloudTestAccount,
  'x-chat-session-scope': 'studio',
}
const operationID = /^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/
const chatURL = base + '/dashboard/chat-api'
const cloudRow = (page: Page, name: string) => page.locator('[data-cloud-row]').filter({ hasText: name })
const messageBox = (page: Page) => page.getByPlaceholder('Escribe un mensaje')
async function openCloudDesk(page: Page, query = '') {
  await page.goto(chatURL + query, { waitUntil: 'domcontentloaded', timeout: 90_000 })
  await expect(page.locator('[data-cloud-inbox]')).toBeVisible({ timeout: 45_000 })
  await page.addStyleTag({ content: 'nextjs-portal{display:none!important}' })
}

test.describe('Chat API · modo de atención', () => {
  test.use({ serviceWorkers: 'block', hasTouch: true, viewport: { width: 1440, height: 900 } })
  test.skip(!['localhost', '127.0.0.1', '[::1]'].includes(new URL(base).hostname), 'Solo con frontend local')

  test('alterna en una ventana abierta con número público sin perder ni enviar el borrador', async ({ page }) => {
    const { chats, messages, actions } = await cloudDesk(page)
    const chat = chats[0]
    chat.id = '20000000-0000-4000-8000-000000000021'
    for (const message of messages[0]) message.chat_id = chat.id
    const agent = {
      id: chat.id, bot_id: '20000000-0000-4000-8000-000000000022', publication_id: '20000000-0000-4000-8000-000000000023',
      phone: chat.jid.split('@')[0], agent_name: 'Asistente de estudio', version: 'a'.repeat(64), state: 'automatic', processing: false,
    }
    const switches: string[] = []
    const reads: string[] = []
    await page.route('**/api/ai-bots/**', route => {
      const req = route.request()
      const url = new URL(req.url())
      expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + cloudTestAccount + '-' + cloudTestUser)
      const ok = (data: object) => route.fulfill({ json: { success: true, account_id: cloudTestAccount, ...data } })
      if (req.method() === 'GET') {
        expect(url.pathname).toBe('/api/ai-bots/conversation')
        expect(url.searchParams.get('chat_id')).toBe(chat.id)
        reads.push(agent.state)
        return ok({ conversation: agent })
      }
      expect(req.method()).toBe('POST')
      expect(url.pathname).toBe('/api/ai-bots/' + agent.bot_id + '/conversations/' + chat.id)
      const payload = req.postDataJSON()
      expect(payload).toEqual({
        publication_id: agent.publication_id, version: agent.version, confirmed: true,
        action: agent.state === 'automatic' ? 'takeover' : 'resume',
      })
      switches.push(payload.action)
      agent.state = payload.action === 'takeover' ? 'paused' : 'automatic'
      agent.version = (switches.length === 1 ? 'b' : 'c').repeat(64)
      return ok({ publication_id: agent.publication_id })
    })
    await page.route(url => url.origin !== new URL(base).origin, route => route.abort())
    await openCloudDesk(page)
    await cloudRow(page, chat.name).click()
    const draft = 'Te guardamos un lugar en el taller.'
    const composer = messageBox(page)
    await composer.fill(draft)
    const automatic = button(page, 'Modo de respuesta: Agente IA')
    const manual = button(page, 'Modo de respuesta: Mi respuesta')
    const menu = page.getByRole('menu', { name: 'Modo de respuesta' })
    const choice = (name: string) => menu.getByRole('menuitemradio', { name, exact: true })
    await automatic.click()
    await expect(choice('Agente IA')).toHaveAttribute('aria-checked', 'true')
    await choice('Mi respuesta').click()
    await expect(manual).toBeInViewport()
    await expect.poll(() => reads.at(-1)).toBe('paused')
    await expect(composer).toHaveValue(draft)
    expect(actions).toEqual([])

    await page.setViewportSize({ width: 375, height: 812 })
    await expect(button(page, 'Volver a conversaciones')).toBeVisible()
    await expect(manual).toBeInViewport({ ratio: 0.99 })
    await manual.tap()
    await expect(choice('Mi respuesta')).toHaveAttribute('aria-checked', 'true')
    await expect(choice('Agente IA')).toBeInViewport({ ratio: 0.99 })
    await choice('Agente IA').tap()
    await expect(menu).toBeHidden()
    await expect.poll(() => reads.at(-1)).toBe('automatic')
    await expect(automatic).toBeInViewport()
    await expect(composer).toHaveValue(draft)
    await expect(button(page, 'Enviar mensaje')).toBeInViewport()
    expect(switches).toEqual(['takeover', 'resume'])
    expect(actions).toEqual([])
  })
})

test('Chat API · el enlace de Bots llega al chat 101 y solo marca ese historial como leído', async ({ page }) => {
  const { chats, messages, actions } = await cloudDesk(page)
  for (let i = chats.length; i <= 100; i++) {
    chats.push({ ...chats[1], id: 'thread-' + i, name: 'Estudiante ' + i })
    messages.push([{ ...messages[1][0], id: 'row-' + i, message_id: 'wamid.' + i, chat_id: 'thread-' + i }])
  }
  const requests: string[] = []
  const reads: unknown[] = []
  const actor: Record<string, string>[] = []
  page.on('request', req => {
    if (req.url().includes('/api/chat-api/chats/')) {
      requests.push(new URL(req.url()).pathname.split('/chats/')[1])
      if (req.url().endsWith('/read')) reads.push(req.postDataJSON())
      actor.push(req.headers())
    }
  })
  await openCloudDesk(page, '?open=thread-100&device=line-1')
  await expect(page.getByRole('heading', { name: 'Estudiante 100' })).toBeVisible()
  await expect(page.locator('[data-chat-message-id="row-100"]')).toBeVisible()
  await expect(cloudRow(page, 'Estudiante 100')).toHaveCount(0)
  await expect.poll(() => requests).toEqual(['thread-100', 'thread-100/messages', 'thread-100/read'])
  expect(reads).toEqual([{ through_message_id: 'row-100' }])
  for (const headers of actor) expect(headers).toMatchObject(actorHeaders)
  expect(new URL(page.url()).searchParams.has('open')).toBe(false)
  await messageBox(page).fill('Solo para el chat elegido')
  await button(page, 'Enviar mensaje').click()
  await expect.poll(() => actions[0]).toMatchObject({ chat_id: 'thread-100', device_id: 'line-1' })
})

test('Chat API · confirma solo lo visible con foco y espera los nuevos mensajes por WebSocket', async ({ page }) => {
  const { messages } = await cloudDesk(page)
  await page.addInitScript(() => Object.defineProperty(document, 'hasFocus', {
    configurable: true, value: () => document.documentElement.dataset.readFocus === 'yes',
  }))
  let emit!: (event: object) => void
  await page.routeWebSocket(/\/ws(?:\?|$)/, socket => {
    emit = event => socket.send(JSON.stringify(event))
    socket.onMessage(() => {})
  })
  const reads: string[] = []
  let release!: () => void
  const first = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/chat-api/chats/thread-0/read', async route => {
    const id = route.request().postDataJSON().through_message_id
    reads.push(id)
    if (reads.length === 1) await first
    await route.fulfill({ json: { success: true, unread_count: 0, read_through: 'wamid.' + id } })
  })
  const previous = messages[0][0]
  messages[0] = Array.from({ length: 92 }, (_, i) => ({
    ...previous, id: 'line-' + i, message_id: 'wamid.line-' + i, is_read: i !== 91,
    timestamp: new Date(Date.now() - (100 - i) * 60_000).toISOString(),
  }))
  const frames = () => page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
  await page.setViewportSize({ width: 1280, height: 560 })
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  await expect(page.locator('[data-chat-message-id="line-91"]')).toBeInViewport()
  await frames()
  expect(reads).toEqual([])
  await page.evaluate(() => {
    document.documentElement.dataset.readFocus = 'yes'
    window.dispatchEvent(new Event('focus'))
  })
  await expect.poll(() => reads).toEqual(['line-91'])
  await expect.poll(() => Boolean(emit)).toBe(true)
  const push = (id: string, seconds: number, changes = {}) => {
    const message = { ...previous, id, message_id: 'wamid.' + id, is_read: false, timestamp: new Date(Date.now() + seconds * 1000).toISOString(), ...changes }
    emit({ event: 'new_message', data: { chat_id: message.chat_id, message } })
  }
  push('ws-a', 1)
  await expect(page.locator('[data-chat-message-id="ws-a"]')).toBeInViewport()
  await frames()
  expect(reads).toEqual(['line-91'])
  release()
  await expect.poll(() => reads).toEqual(['line-91', 'ws-a'])
  await button(page, 'Ver mensajes anteriores').click()
  const viewport = page.locator('[data-chat-messages-viewport]')
  await expect(page.locator('[data-chat-message-id="line-0"]')).toBeVisible()
  await viewport.evaluate(el => { el.scrollTop = 5 })
  await expect(button(page, 'Ir al último mensaje')).toBeVisible()
  push('ws-b', 2)
  await expect(page.locator('[data-chat-message-id="ws-b"]')).not.toBeInViewport()
  await frames()
  expect(reads).toEqual(['line-91', 'ws-a'])
  await button(page, 'Ir al último mensaje').click()
  await expect.poll(() => reads).toEqual(['line-91', 'ws-a', 'ws-b'])
  push('ws-b', 2)
  push('ws-historial', 3, { sender: { origin: 'history' } })
  push('ws-revocado', 4, { is_revoked: true })
  await expect(page.locator('[data-chat-message-id="ws-revocado"]')).toBeInViewport()
  await frames()
  expect(reads).toEqual(['line-91', 'ws-a', 'ws-b'])
})

test('Chat API · rechaza una línea distinta y descarta el enlace tardío tras elegir otro chat', async ({ page }) => {
  const { actions } = await cloudDesk(page)
  const reads: string[] = []
  page.on('request', req => {
    if (req.url().endsWith('/read')) reads.push(new URL(req.url()).pathname)
  })
  await openCloudDesk(page, '?open=thread-1&device=line-0')
  await expect(page.getByRole('alert').filter({ hasText: 'Comprueba la cuenta y la línea' })).toBeVisible()
  await expect(messageBox(page)).toHaveCount(0)
  let release!: () => void
  const gate = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/chat-api/chats/thread-1', async route => {
    await gate
    await route.fallback().catch(() => {})
  })
  const pending = page.waitForRequest('**/api/chat-api/chats/thread-1')
  await openCloudDesk(page, '?open=thread-1&device=line-1')
  await pending
  await cloudRow(page, 'Clara Soto').click()
  await messageBox(page).fill('Queda aquí')
  release()
  await expect(page.getByText('Abriendo conversación…')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: 'Clara Soto' })).toBeVisible()
  await expect(messageBox(page)).toHaveValue('Queda aquí')
  await button(page, 'Enviar mensaje').click()
  await expect.poll(() => actions[0]).toMatchObject({ chat_id: 'thread-0', device_id: 'line-0', body: 'Queda aquí' })
  expect(reads).toEqual([])
})

test('Chat API · actualiza adjuntos tardíos de la línea importada sin perder la lectura ni recargar otras líneas', async ({ page }) => {
  const { messages, actions } = await cloudDesk(page)
  const first = messages[0][0]
  messages[0] = Array.from({ length: 96 }, (_, i) => ({
    ...first, id: 'media-' + i, message_id: 'wamid.media-' + i, body: i < 2 ? 'Adjunto pendiente' : 'Historial ' + i,
    message_type: i < 2 ? 'media_placeholder' : 'text', sender: { origin: 'history' },
    timestamp: new Date(Date.now() - (100 - i) * 60_000).toISOString(),
  }))
  const calls: string[] = []
  page.on('request', req => {
    const url = new URL(req.url())
    if (url.pathname.endsWith('/messages') && url.pathname.includes('/api/chat-api/')) calls.push(url.pathname.split('/').at(-2)!)
  })
  let emit!: (event: object) => void
  await page.routeWebSocket(/\/ws(?:\?|$)/, socket => {
    emit = event => socket.send(JSON.stringify(event))
    socket.onMessage(() => {})
  })
  const batch = { event: 'chat_update', account_id: cloudTestAccount, data: { device_id: 'line-0', provider: 'whatsapp_cloud_api', cloud_sync: true } }
  const attach = (index: number) => Object.assign(messages[0][index], {
    message_type: 'document', body: 'Guía disponible', media_url: '/api/media/cloud/thread-0/media-' + index,
    media_mimetype: 'application/pdf', media_filename: 'Taller-' + index + '.pdf',
  })
  await page.setViewportSize({ width: 1280, height: 560 })
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  await button(page, 'Ver mensajes anteriores').click()
  const viewport = page.locator('[data-chat-messages-viewport]')
  const row = page.locator('[data-chat-message-id="media-0"]')
  await expect(row).toContainText('Adjunto pendiente')
  await messageBox(page).fill('Borrador local')
  await viewport.evaluate(el => { el.scrollTop = 5 })
  await expect(button(page, 'Ir al último mensaje')).toBeVisible()
  await expect.poll(() => Boolean(emit)).toBe(true)
  attach(0)
  for (let i = 0; i < 4; i++) emit(batch)
  await expect(row).toContainText('Taller-0.pdf')
  await expect.poll(() => viewport.evaluate(el => el.scrollTop)).toBe(5)
  await expect(messageBox(page)).toHaveValue('Borrador local')
  expect(calls).toEqual(['thread-0', 'thread-0', 'thread-0'])
  await cloudRow(page, 'Mateo Arias').click()
  await expect(page.locator('[data-chat-message-id="thread-1-0"]')).toBeVisible()
  attach(1)
  const list = page.waitForResponse(response => response.url().includes('/api/chat-api/chats?'))
  emit(batch)
  await list
  await cloudRow(page, 'Clara Soto').click()
  await expect(page.locator('[data-chat-message-id="media-1"]')).toContainText('Taller-1.pdf')
  await expect.poll(() => viewport.evaluate(el => el.scrollTop)).toBe(5)
  expect(calls).toEqual(['thread-0', 'thread-0', 'thread-0', 'thread-1', 'thread-0'])
  expect(actions).toHaveLength(0)
})

test('Chat API · corrige páginas antiguas y conserva una revocación al volver a la lectura', async ({ page }) => {
  const { messages, actions } = await cloudDesk(page)
  const first = messages[0][0]
  messages[0] = Array.from({ length: 95 }, (_, i) => ({
    ...first, id: 'old-' + i, message_id: 'wamid.old-' + i, body: 'Historial ' + i,
    timestamp: new Date(Date.now() - (100 - i) * 60_000).toISOString(),
  }))
  let emit!: (event: object) => void
  let disconnect!: () => Promise<void>
  await page.routeWebSocket(/\/ws(?:\?|$)/, socket => {
    emit = event => socket.send(JSON.stringify(event))
    disconnect = () => socket.close()
    socket.onMessage(() => {})
  })
  await page.setViewportSize({ width: 1280, height: 560 })
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  await button(page, 'Ver mensajes anteriores').click()
  const viewport = page.locator('[data-chat-messages-viewport]')
  const row = page.locator('[data-chat-message-id="old-0"]')
  await expect(row).toContainText('Historial 0')
  await viewport.evaluate(el => { el.scrollTop = 5 })
  await expect(button(page, 'Ir al último mensaje')).toBeVisible()
  await expect.poll(() => !!emit).toBe(true)
  const update = {
    account_id: cloudTestAccount, provider: 'whatsapp_cloud_api', device_id: 'line-0', chat_id: 'thread-0',
    message_id: 'wamid.old-0', is_from_me: false, cloud_mutation_at: '2027-01-01T12:10:42Z',
  }
  emit({ event: 'message_edited', data: { ...update, new_body: 'Horario corregido' } })
  emit({ event: 'message_edited', data: { ...update, cloud_mutation_at: '2027-01-01T12:10:41Z', new_body: 'Anterior' } })
  emit({ event: 'message_revoked', data: { ...update, device_id: 'line-1' } })
  await expect(row).toContainText('Horario corregido')
  await cloudRow(page, 'Mateo Arias').click()
  await expect(page.getByRole('heading', { name: 'Mateo Arias' })).toBeVisible()
  emit({ event: 'message_revoked', data: update })
  await cloudRow(page, 'Clara Soto').click()
  await expect(viewport).toContainText('Se eliminó este mensaje')
  await expect(viewport).not.toContainText('Horario corregido')
  await expect(page.locator('[data-chat-message-id="old-1"]')).toContainText('Historial 1')
  await messageBox(page).fill('Borrador de reconexión')
  await viewport.evaluate(el => { el.scrollTop = 5 })
  await disconnect()
  Object.assign(messages[0][0], { is_revoked: true, body: undefined })
  Object.assign(messages[0][1], { is_edited: true, body: 'Ajuste durante la desconexión' })
  await expect(page.locator('[data-chat-message-id="old-1"]')).toContainText('Ajuste durante la desconexión', { timeout: 15_000 })
  await expect(messageBox(page)).toHaveValue('Borrador de reconexión')
  await expect.poll(() => viewport.evaluate(el => el.scrollTop)).toBe(5)
  expect(actions).toHaveLength(0)
})

test('Chat API · un perfil retirado conserva el historial fuera del filtro y la desconexión conserva el borrador', async ({ page }) => {
  const { chats, lines, actions } = await cloudDesk(page)
  let emit!: (event: object) => void
  await page.routeWebSocket(/\/ws(?:\?|$)/, socket => {
    emit = event => socket.send(JSON.stringify(event))
    socket.onMessage(() => {})
  })
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  await messageBox(page).fill('Sin enviar')
  await expect.poll(() => !!emit).toBe(true)
  const scope = { account_id: cloudTestAccount, provider: 'whatsapp_cloud_api', device_id: 'line-0' }
  lines[0].status = 'disconnected'
  emit({ event: 'device_status', data: { ...scope, status: lines[0].status } })
  await expect(page.getByText('Envío no disponible', { exact: true })).toBeVisible()
  lines[0].status = 'connected'
  emit({ event: 'device_status', data: { ...scope, status: lines[0].status } })
  await expect(messageBox(page)).toHaveValue('Sin enviar')
  await button(page, 'No leídos').click()
  await expect(cloudRow(page, 'Clara Soto')).toHaveCount(0)
  Object.assign(chats[0], { cloud_address_retired_at: new Date().toISOString(), customer_service_window_expires_at: undefined })
  emit({ event: 'chat_update', data: { ...scope, cloud_address_retired: true } })
  await expect(page.getByText('Esta dirección de WhatsApp cambió')).toBeVisible()
  await expect(messageBox(page)).toHaveCount(0)
  await expect(page.locator('[data-chat-message-id="thread-0-8"]')).toBeVisible()
  await expect(button(page, 'Usar plantilla')).toHaveCount(0)
  expect(actions).toHaveLength(0)
})

test('Chat API · filtros del servidor, teclado y conversación en seis anchos', async ({ page }) => {
  const { actions } = await cloudDesk(page)
  await openCloudDesk(page)
  const search = page.getByLabel('Buscar conversación', { exact: true })
  await expect(cloudRow(page, 'Clara Soto')).toBeVisible()
  await capture(page, 'bandeja')
  await button(page, 'Pendientes').click()
  await expect(page.locator('[data-cloud-row]')).toHaveCount(4)
  await button(page, 'No leídos').click()
  await expect(page.locator('[data-cloud-row]')).toHaveCount(2)
  await page.getByLabel('Filtrar por línea').selectOption('line-1')
  await expect(page.locator('[data-cloud-row]')).toHaveCount(1)
  await search.fill('Clara')
  await search.press('Enter')
  await expect(page.getByText('Sin coincidencias')).toBeVisible()
  await button(page, 'Ver todas').click()
  await expect(page.locator('[data-cloud-row]')).toHaveCount(11)
  await search.press('ArrowDown')
  await expect(cloudRow(page, 'Clara Soto')).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(cloudRow(page, 'Mateo Arias')).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await page.keyboard.press('Enter')
  await expect(messageBox(page)).toBeFocused()
  await expect(page.getByText('Perfecto, ¿también puedo llevar mi trípode?', { exact: true }).last()).toBeVisible()
  await messageBox(page).fill('Claro, tendremos espacio para montarlo.')
  await expect(page.locator('[data-chat-day]').last()).toHaveText('Hoy')
  for (const width of [1440, 1280, 1024, 768, 375, 320]) {
    await page.setViewportSize({ width, height: width < 400 ? 700 : 900 })
    await expect(button(page, 'Enviar mensaje')).toBeInViewport()
    await expect(messageBox(page)).toHaveValue('Claro, tendremos espacio para montarlo.')
    await expect.poll(() => page.locator('[data-cloud-thread]').evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThan(2)
    await expect.poll(() => messageBox(page).evaluate(el => el.scrollHeight - el.clientHeight)).toBeLessThan(2)
    if (width < 768) await expect(button(page, 'Volver a conversaciones')).toBeVisible()
    await capture(page, 'conversacion-' + width)
  }
  const emojiTrigger = button(page, 'Abrir selector de emojis')
  await emojiTrigger.click()
  const picker = page.getByRole('dialog', { name: 'Selector de emojis' })
  await expect(picker).toBeInViewport({ ratio: 1 })
  await page.keyboard.press('Escape')
  await expect(picker).toHaveCount(0)
  await expect(emojiTrigger).toBeFocused()
  await button(page, 'Volver a conversaciones').click()
  await expect(cloudRow(page, 'Clara Soto')).toContainText('Borrador')
  await capture(page, 'bandeja-mobile')
  await cloudRow(page, 'Clara Soto').click()
  await expect(messageBox(page)).toHaveValue('Claro, tendremos espacio para montarlo.')
  await messageBox(page).press('Shift+Enter')
  await messageBox(page).pressSequentially('Nos vemos el jueves.')
  expect(actions).toHaveLength(0)
  await messageBox(page).press('Enter')
  await expect(messageBox(page)).toHaveValue('')
  expect(actions).toHaveLength(1)
  expect(actions[0]).toMatchObject({ type: 'text', chat_id: 'thread-0', device_id: 'line-0', body: 'Claro, tendremos espacio para montarlo.\nNos vemos el jueves.' })
})

test('Chat API · la plantilla corresponde a la línea y el permiso al número', async ({ page }) => {
  const { actions } = await cloudDesk(page)
  await openCloudDesk(page)
  const trigger = button(page, 'Nueva conversación con plantilla')
  await trigger.click()
  const modal = page.getByRole('dialog', { name: 'Nueva conversación' })
  await expect(modal).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
  await trigger.click()
  const phone = modal.getByLabel('Número con código de país')
  const line = modal.getByLabel('Línea de WhatsApp')
  const template = modal.getByRole('combobox', { name: 'Plantilla aprobada', exact: true })
  const allow = modal.getByRole('checkbox')
  const submit = button(page, 'Enviar plantilla')
  await expect(template.locator('option[value="draft"]')).toHaveCount(0)
  await expect(template.locator('option[value="other-line"]')).toHaveCount(0)
  await expect(template.locator('option[value="video"]')).toHaveJSProperty('disabled', true)
  await phone.fill('123')
  await expect(modal.getByText('Usa entre 7 y 15 dígitos.')).toBeVisible()
  await phone.fill('0016505550120')
  await expect(modal.getByText('Empieza por el código de país, sin ceros iniciales.')).toBeVisible()
  await phone.fill('999 000 000')
  await expect(modal.getByText('Perú · +51999000000')).toBeVisible()
  await expect(allow).toHaveAccessibleName(/\+51999000000/)
  await phone.fill('+1 650 555 0121')
  await modal.getByLabel('Origen del consentimiento').selectOption('website_form')
  await allow.check()
  await line.selectOption('line-1')
  await expect(allow).not.toBeChecked()
  await expect(template.locator('option[value="other-line"]')).toHaveCount(1)
  await line.selectOption('line-0')
  await template.selectOption('welcome')
  await modal.getByLabel('Mensaje · variable 1').fill('Clara')
  await modal.getByLabel('Mensaje · variable 2').fill('jueves a las 10')
  await expect(modal.getByText('Hola Clara, reservamos tu lugar para el jueves a las 10.')).toBeVisible()
  await modal.getByLabel('Origen del consentimiento').selectOption('contract')
  await allow.check()
  await expect(submit).toBeEnabled()
  await phone.fill('+1 650 555 0120')
  await expect(allow).not.toBeChecked()
  await expect(submit).toBeDisabled()
  await modal.getByLabel('Origen del consentimiento').selectOption('website_form')
  const note = modal.getByLabel('Referencia opcional')
  await allow.check()
  await note.fill('📷'.repeat(501))
  await expect(submit).toBeDisabled()
  await expect(modal.getByText('Acorta la referencia a 500 caracteres.')).toBeVisible()
  await note.fill('📷'.repeat(500))
  await expect(submit).toBeEnabled()
  await note.fill('Inscripción del taller')
  await capture(page, 'nueva-conversacion')
  await page.setViewportSize({ width: 320, height: 620 })
  await expect(submit).toBeInViewport()
  expect(await modal.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThan(2)
  await modal.locator('[data-template-fields]').evaluate(el => { el.scrollTop = el.scrollHeight })
  await expect(allow).toBeInViewport()
  const fields = await modal.locator('fieldset').boundingBox()
  const controls = await modal.locator('footer').boundingBox()
  expect(fields!.y + fields!.height).toBeLessThanOrEqual(controls!.y)
  await capture(page, 'nueva-conversacion-mobile')
  expect(actions).toHaveLength(0)
  await submit.click()
  await expect(modal).toHaveCount(0)
  expect(actions).toHaveLength(1)
  expect(actions[0]).toEqual({
    client_operation_id: expect.stringMatching(operationID),
    type: 'template', device_id: 'line-0', template_id: 'welcome', to: '16505550120',
    template_components: [{ type: 'body', parameters: [{ type: 'text', text: 'Clara' }, { type: 'text', text: 'jueves a las 10' }] }],
    opt_in_confirmed: true, opt_in_source: 'website_form', opt_in_note: 'Inscripción del taller',
  })
})

test('Chat API · registra el permiso de servicio de un historial importado sin autorizar promociones', async ({ page }) => {
  const { actions, state, chats, messages } = await cloudDesk(page)
  chats[2].customer_service_window_expires_at = ''
  Object.assign(messages[2][0], { sender: { origin: 'history' } })
  await openCloudDesk(page)
  await cloudRow(page, 'Mía Torres').click()
  await button(page, 'Usar plantilla').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  const template = modal.getByLabel('Plantilla aprobada')
  const source = modal.getByLabel('Origen del consentimiento')
  const note = modal.getByLabel('Referencia opcional')
  const allow = modal.getByRole('checkbox')
  const submit = button(page, 'Enviar plantilla')
  const fillUtility = async () => {
    await template.selectOption('welcome')
    await modal.getByLabel('Mensaje · variable 1').fill('Mía')
    await modal.getByLabel('Mensaje · variable 2').fill('jueves')
  }
  await fillUtility()
  await expect(source).toHaveCount(0)
  state.delivery = 'utility'
  await submit.click()
  await expect(source).toBeFocused()
  await expect(modal.getByText(/Importar el historial no concede permiso/)).toBeVisible()
  await expect(modal.getByLabel('Número con código de país')).toHaveCount(0)
  await expect(allow).toHaveAccessibleName(/mensajes de servicio.*\+16505550122/)
  await expect(submit).toBeDisabled()
  await source.selectOption('contract')
  await note.fill('Matrícula')
  await allow.check()
  await expect(submit).toBeEnabled()
  await template.selectOption('offer')
  await expect(source).toHaveCount(0)
  state.delivery = 'marketing'
  await submit.click()
  await expect(source).toHaveValue('')
  await expect(note).toHaveValue('')
  await expect(allow).not.toBeChecked()
  await fillUtility()
  await expect(source).toHaveValue('contract')
  await expect(note).toHaveValue('Matrícula')
  await expect(allow).not.toBeChecked()
  await allow.check()
  await modal.getByLabel('Mensaje · variable 2').fill('viernes')
  await expect(submit).toBeDisabled()
  await allow.check()
  state.delivery = 'normal'
  await submit.click()
  await expect(modal).toHaveCount(0)
  await expect(messageBox(page)).toHaveCount(0)
  expect(actions).toHaveLength(3)
  for (const challenge of actions.slice(0, 2)) expect(challenge).not.toHaveProperty('opt_in_confirmed')
  expect(actions[2]).toMatchObject({
    type: 'template', template_id: 'welcome', chat_id: 'thread-2', device_id: 'line-0',
    opt_in_confirmed: true, opt_in_source: 'contract', opt_in_note: 'Matrícula',
  })
  expect(actions[2]).not.toHaveProperty('to')
  expect(actions[2].client_operation_id).not.toBe(actions[0].client_operation_id)
})

test('Chat API · registra el permiso comercial para un chat existente solo si falta autorización expresa', async ({ page }) => {
  const { actions, state, wire } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Mía Torres').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  const template = modal.getByLabel('Plantilla aprobada')
  const source = modal.getByLabel('Origen del consentimiento')
  const note = modal.getByLabel('Referencia opcional')
  const allow = modal.getByRole('checkbox')
  const submit = button(page, 'Enviar plantilla')
  await button(page, 'Usar plantilla').click()
  await template.selectOption('offer')
  await expect(source).toHaveCount(0)
  await expect(allow).toHaveCount(0)
  state.delivery = 'marketing'
  await submit.click()
  await expect(source).toBeFocused()
  await expect(modal.getByLabel('Número con código de país')).toHaveCount(0)
  await expect(modal.getByText('Permiso comercial')).toBeVisible()
  await expect(allow).toHaveAccessibleName(/recibir promociones.*\+16505550122/)
  await expect(allow).not.toBeChecked()
  expect(actions[0]).not.toHaveProperty('opt_in_confirmed')
  expect(actions[0]).not.toHaveProperty('to')
  await allow.check()
  await expect(submit).toBeDisabled()
  await source.selectOption('contract')
  await expect(allow).not.toBeChecked()
  await allow.check()
  await note.fill('📷'.repeat(501))
  await expect(submit).toBeDisabled()
  await note.fill('  Autorización comercial del taller  ')
  await expect(submit).toBeEnabled()
  await capture(page, 'permiso-comercial')
  await template.selectOption('welcome')
  await expect(source).toHaveCount(0)
  await template.selectOption('offer')
  await expect(allow).not.toBeChecked()
  await allow.check()
  await expect(submit).toBeEnabled()
  expect(actions).toHaveLength(1)
  state.delivery = 'failed'
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('No se pudo confirmar')
  expect(actions[1]).toMatchObject({
    client_operation_id: expect.stringMatching(operationID), chat_id: 'thread-2', device_id: 'line-0',
    type: 'template', template_id: 'offer', opt_in_confirmed: true, opt_in_source: 'contract', opt_in_note: 'Autorización comercial del taller',
  })
  expect(actions[1]).not.toHaveProperty('to')
  expect(actions[1].client_operation_id).not.toBe(actions[0].client_operation_id)
  await page.keyboard.press('Escape')
  await button(page, 'Usar plantilla').click()
  await template.selectOption('offer')
  await expect(allow).not.toBeChecked()
  await expect(source).toHaveValue('')
  await expect(note).toHaveValue('')
  await source.selectOption('contract')
  await note.fill('Autorización comercial del taller')
  await allow.check()
  state.delivery = 'normal'
  await submit.click()
  await expect(modal).toHaveCount(0)
  expect(wire[2]).toBe(wire[1])
  expect(actions).toHaveLength(3)
})

test('Chat API · una baja de promociones en WhatsApp permite usar una plantilla de servicio', async ({ page }) => {
  const { actions, state } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Mía Torres').click()
  await button(page, 'Usar plantilla').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  const template = modal.getByLabel('Plantilla aprobada')
  const submit = button(page, 'Enviar plantilla')
  await template.selectOption('offer')
  state.delivery = 'marketing-stopped'
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('desactivó las promociones en WhatsApp')
  await expect(submit).toBeDisabled()
  await expect(modal.getByLabel('Origen del consentimiento')).toHaveCount(0)
  await expect(modal.getByRole('checkbox')).toHaveCount(0)
  await template.selectOption('welcome')
  await expect(modal.getByRole('alert')).toHaveCount(0)
  await template.selectOption('offer')
  await expect(submit).toBeDisabled()
  await template.selectOption('welcome')
  await modal.getByLabel('Mensaje · variable 1').fill('Mía')
  await modal.getByLabel('Mensaje · variable 2').fill('jueves')
  await expect(submit).toBeEnabled()
  state.delivery = 'normal'
  await submit.click()
  await expect(modal).toHaveCount(0)
  expect(actions.map(value => value.template_id)).toEqual(['offer', 'welcome'])
  expect(actions[1]).not.toHaveProperty('opt_in_confirmed')
})

test('Chat API · una baja bloquea el envío aunque se haya confirmado el permiso comercial', async ({ page }) => {
  const { actions, state } = await cloudDesk(page)
  await openCloudDesk(page)
  await page.setViewportSize({ width: 320, height: 610 })
  await cloudRow(page, 'Mía Torres').click()
  await button(page, 'Usar plantilla').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  const submit = button(page, 'Enviar plantilla')
  const source = modal.getByLabel('Origen del consentimiento')
  await modal.getByLabel('Plantilla aprobada').selectOption('offer')
  state.delivery = 'marketing'
  await submit.click()
  await expect(source).toBeFocused()
  await expect(source).toBeInViewport()
  await source.selectOption('website_form')
  await modal.getByRole('checkbox').check()
  await expect(submit).toBeInViewport()
  expect(await modal.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThan(2)
  await capture(page, 'permiso-comercial-movil')
  state.delivery = 'revoked'
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('envío está bloqueado')
  await expect(submit).toBeDisabled()
  await expect(source).toHaveCount(0)
  await expect(modal.getByRole('checkbox')).toHaveCount(0)
  await modal.getByLabel('Plantilla aprobada').selectOption('welcome')
  await modal.getByLabel('Mensaje · variable 1').fill('Mía')
  await modal.getByLabel('Mensaje · variable 2').fill('jueves')
  await expect(submit).toBeDisabled()
  expect(actions).toHaveLength(2)
})

test('Chat API · ventana cerrada, número privado, desconexión y resultado incierto', async ({ page }) => {
  const { actions, state } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Daniel Ortiz').click()
  await expect(page.getByText('Espera un mensaje de esta persona para responder.')).toBeVisible()
  await expect(page.getByText(/cloud\.hidden/)).toHaveCount(0)
  await expect(messageBox(page)).toHaveCount(0)
  await expect(button(page, 'Usar plantilla')).toHaveCount(0)
  await cloudRow(page, 'Hugo Duarte').click()
  await expect(page.getByText('Envío no disponible')).toBeVisible()
  await expect(messageBox(page)).toHaveCount(0)
  await cloudRow(page, 'Mía Torres').click()
  await expect(messageBox(page)).toHaveCount(0)
  await capture(page, 'ventana-cerrada')
  await button(page, 'Usar plantilla').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  await modal.getByLabel('Plantilla aprobada').selectOption('welcome')
  await modal.getByLabel('Mensaje · variable 1').fill('Mía')
  await expect(button(page, 'Enviar plantilla')).toBeDisabled()
  await modal.getByLabel('Mensaje · variable 2').fill('sábado')
  await button(page, 'Enviar plantilla').click()
  await expect(modal).toHaveCount(0)
  expect(actions[0]).toMatchObject({ type: 'template', chat_id: 'thread-2', template_id: 'welcome' })
  expect(actions[0]).not.toHaveProperty('to')
  await cloudRow(page, 'Clara Soto').click()
  state.uncertain = true
  await messageBox(page).fill('Recuerda traer tu cámara.')
  await button(page, 'Enviar mensaje').click()
  await expect(page.getByText(/No se pudo confirmar el envío/)).toBeVisible()
  await expect(messageBox(page)).toHaveValue('Recuerda traer tu cámara.')
  await capture(page, 'confirmacion-pendiente')
  await cloudRow(page, 'Sofía Campos').click()
  await expect(page.getByText(/No se pudo confirmar el envío/)).toHaveCount(0)
  await cloudRow(page, 'Clara Soto').click()
  await expect(messageBox(page)).toHaveValue('Recuerda traer tu cámara.')
  expect(actions).toHaveLength(2)
  state.uncertain = false
  state.warning = true
  await messageBox(page).fill('Nos vemos el jueves.')
  await button(page, 'Enviar mensaje').click()
  await expect(page.getByText(/Falta guardarlo en Clarín/)).toBeVisible()
  await expect(messageBox(page)).toHaveValue('')
  expect(actions).toHaveLength(3)
})

test('Chat API · errores recuperables, bandeja vacía y línea pendiente', async ({ page }) => {
  const { actions, state } = await cloudDesk(page)
  state.failList = true
  await openCloudDesk(page)
  await expect(page.getByText('No se pudieron actualizar las conversaciones.')).toBeVisible()
  await capture(page, 'error-bandeja')
  state.failList = false
  state.failMessages = true
  await button(page, 'Reintentar').click()
  await cloudRow(page, 'Clara Soto').click()
  await expect(page.getByText('No se pudieron actualizar los mensajes.')).toBeVisible()
  state.failMessages = false
  await button(page, 'Reintentar').click()
  await expect(page.getByText('¿Hay que llevar cámara profesional?')).toBeVisible()
  state.empty = true
  await openCloudDesk(page)
  await expect(page.getByText('Aún no hay conversaciones')).toBeVisible()
  await capture(page, 'sin-chats')
  state.noLine = true
  await openCloudDesk(page)
  await expect(page.getByText('Conecta tu número')).toBeVisible()
  await expect(button(page, 'Nueva conversación con plantilla')).toBeDisabled()
  await capture(page, 'sin-linea')
  expect(actions).toHaveLength(0)
})

test('Chat API · al reintentar sin confirmación conserva exactamente la misma operación', async ({ page }) => {
  const { actions, state, wire } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  const input = messageBox(page)
  const text = '¿Te reservo una plaza?'
  const submit = button(page, 'Enviar mensaje')
  await input.fill(text)
  for (const delivery of ['lost', 'pending', 'failed', 'foreign'] as const) {
    state.delivery = delivery
    await submit.click()
    await expect(page.locator('[data-cloud-thread]').getByRole('alert')).toContainText(delivery === 'pending' ? 'sigue sin confirmarse' : 'No se pudo confirmar')
    await expect(input).toHaveValue(text)
    await button(page, 'Cerrar aviso').click()
  }
  expect(actions[0].client_operation_id).toMatch(operationID)
  await cloudRow(page, 'Mateo Arias').click()
  await input.fill(text)
  state.delivery = 'normal'
  await submit.click()
  await expect(input).toHaveValue('')
  expect(actions[4].client_operation_id).not.toBe(actions[0].client_operation_id)
  await cloudRow(page, 'Clara Soto').click()
  await expect(input).toHaveValue(text)
  await submit.click()
  await expect(input).toHaveValue('')
  expect(wire.slice(0, 4).every(body => body === wire[5])).toBe(true)
  await input.fill(text)
  state.delivery = 'rejected'
  await submit.click()
  await expect(page.locator('[data-cloud-thread]').getByRole('alert')).toContainText('Meta rechazó el mensaje')
  expect(actions[6].client_operation_id).not.toBe(actions[5].client_operation_id)
  state.delivery = 'normal'
  await submit.click()
  await expect(input).toHaveValue('')
  expect(actions[7].client_operation_id).not.toBe(actions[6].client_operation_id)
  expect(actions).toHaveLength(8)
})

test('Chat API · la plantilla incierta conserva su operación aun al reabrir el diálogo', async ({ page }) => {
  const { actions, state, wire } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Mía Torres').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  async function fillTemplate(value: string) {
    await button(page, 'Usar plantilla').click()
    await modal.getByLabel('Plantilla aprobada').selectOption('welcome')
    await modal.getByLabel('Mensaje · variable 1').fill('Mía')
    await modal.getByLabel('Mensaje · variable 2').fill(value)
    await button(page, 'Enviar plantilla').click()
  }
  state.delivery = 'failed'
  await fillTemplate('jueves')
  await expect(modal.getByRole('alert')).toContainText('No se pudo confirmar')
  await button(page, 'Cancelar').click()
  state.delivery = 'pending'
  await fillTemplate('jueves')
  await expect(modal.getByRole('alert')).toContainText('sigue sin confirmarse')
  expect(wire[1]).toBe(wire[0])
  expect(actions[0].client_operation_id).toMatch(operationID)
  state.delivery = 'normal'
  await modal.getByLabel('Mensaje · variable 2').fill('viernes')
  await button(page, 'Enviar plantilla').click()
  await expect(modal).toHaveCount(0)
  expect(actions[2].client_operation_id).not.toBe(actions[0].client_operation_id)
  expect(actions).toHaveLength(3)
})

test('Chat API · reacciones por mensaje y cierre automático de las 24 horas', async ({ page }) => {
  await page.clock.install()
  const { actions, chats, state, headers } = await cloudDesk(page)
  chats[0].customer_service_window_expires_at = new Date(Date.now() + 90_000).toISOString()
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  const message = page.locator('[data-chat-message-id="thread-0-8"]')
  const trigger = message.getByRole('button', { name: 'Reaccionar al mensaje' })
  const react = async (name: string) => {
    await message.hover()
    await trigger.click()
    await button(page, name).click()
  }
  await react('Reaccionar con 👍')
  await expect(message.locator('[data-chat-reactions]')).toBeVisible()
  expect(actions[0]).toEqual({ operation_id: expect.stringMatching(operationID), emoji: '👍', device_id: 'line-0' })
  expect(headers[0]).toMatchObject(actorHeaders)
  await react('Quitar reacción 👍')
  await expect(message.locator('[data-chat-reactions]')).toHaveCount(0)
  expect(actions[1].emoji).toBe('')
  state.uncertain = true
  await react('Reaccionar con ❤️')
  await expect(page.locator('[data-cloud-thread]').getByRole('alert')).toContainText('Meta no confirmó la reacción')
  await expect(message.locator('[data-chat-reactions]')).toHaveCount(0)
  await messageBox(page).fill('Este texto queda sin enviar.')
  await page.clock.fastForward(100_000)
  await expect(messageBox(page)).toHaveCount(0)
  await expect(trigger).toHaveCount(0)
  await expect(button(page, 'Usar plantilla')).toBeVisible()
  expect(actions).toHaveLength(3)
})

test('Chat API · mantiene el borrador y la última burbuja al acoplar Eros', async ({ page }) => {
  await cloudDesk(page)
  await page.setViewportSize({ width: 1280, height: 768 })
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  const text = 'Podemos dejarte un trípode del estudio si no quieres traer el tuyo.'
  await messageBox(page).fill(text)
  const panel = page.locator('[data-cloud-inbox]')
  const available = () => panel.evaluate(el => el.clientWidth)
  const expanded = await available()
  await button(page, 'Colapsar menú').click()
  await expect.poll(available).toBeGreaterThan(expanded + 80)
  const collapsed = await available()
  await page.locator('button[aria-label="Abrir Eros"]:visible').click()
  const eros = page.locator('[aria-label="Asistente Eros"]')
  await expect(eros.getByRole('button', { name: 'Enviar a Eros', exact: true })).toBeVisible()
  await eros.getByTitle('Acoplar a la derecha', { exact: true }).click()
  await expect.poll(available).toBeLessThan(collapsed - 200)
  await button(page, 'Expandir menú').click()
  await expect.poll(available).toBeLessThan(expanded - 200)
  await expect(messageBox(page)).toHaveValue(text)
  await expect(button(page, 'Enviar mensaje')).toBeInViewport()
  await expect(page.locator('[data-chat-message-id="thread-0-8"]')).toBeInViewport()
  await expect.poll(() => messageBox(page).evaluate(el => el.scrollHeight - el.clientHeight)).toBeLessThan(2)
  await capture(page, 'eros')
  await eros.getByTitle('Cerrar', { exact: true }).click()
  await expect.poll(available).toBe(expanded)
  await expect(messageBox(page)).toHaveValue(text)
  await expect(page.locator('[data-chat-message-id="thread-0-8"]')).toBeInViewport()
})

test('Chat API · los eventos respetan línea, cuenta, filtro, borrador y lugar de lectura', async ({ page }) => {
  const { actions, messages, chats } = await cloudDesk(page)
  let emit: ((event: object) => void) | undefined
  await page.routeWebSocket(/\/ws(?:\?|$)/, socket => {
    emit = event => socket.send(JSON.stringify(event))
    socket.onMessage(() => {})
  })
  await page.setViewportSize({ width: 1280, height: 560 })
  await openCloudDesk(page)
  await button(page, 'Pendientes').click()
  await expect(page.locator('[data-cloud-row]')).toHaveCount(4)
  await cloudRow(page, 'Clara Soto').click()
  await expect(page.locator('[data-chat-message-id="thread-0-8"]')).toBeVisible()
  await messageBox(page).fill('Un borrador')
  const viewport = page.locator('[data-chat-messages-viewport]')
  await viewport.evaluate(el => { el.scrollTop = 5 })
  await expect(button(page, 'Ir al último mensaje')).toBeVisible()
  await expect.poll(() => Boolean(emit)).toBe(true)
  const latest = { ...messages[0][8], timestamp: new Date().toISOString(), id: 'ws-1', message_id: 'wamid.ws-1', body: 'Mensaje actualizado' }
  const incoming = (changes: object = {}) => ({
    event: 'new_message', data: { chat_id: 'thread-0', message: { ...latest, ...changes } },
  })
  emit!({ ...incoming({ body: 'Cuenta ajena' }), account_id: 'other-account' })
  emit!(incoming({ id: 'ws-2', message_id: 'wamid.ws-2', body: 'Otra línea', device_id: 'line-1' }))
  emit!(incoming({ id: 'ws-3', message_id: 'wamid.ws-3', body: 'Otra cuenta', account_id: 'another' }))
  emit!(incoming({ id: 'ws-4', message_id: 'wamid.ws-4', body: 'Otro proveedor', provider: 'whatsapp_web' }))
  emit!(incoming({ is_edited: true }))
  emit!(incoming({ is_edited: true }))
  emit!(incoming({ body: 'Versión anterior' }))
  emit!({ event: 'message_reaction', data: {
    account_id: cloudTestAccount, chat_id: 'thread-0', device_id: 'line-0', provider: 'whatsapp_cloud_api',
    target_message_id: latest.message_id, sender_jid: 'other', sender_name: 'Participante', emoji: '👏',
  } })
  const row = page.locator('[data-chat-message-id="ws-1"]')
  await expect(row).toHaveCount(1)
  await expect(row).toContainText('Mensaje actualizado')
  await expect(row.locator('[data-chat-reactions]')).toHaveCount(1)
  await expect(viewport).not.toContainText(/Cuenta ajena|Otra línea|Otra cuenta|Otro proveedor|Versión anterior/)
  await expect(button(page, 'Pendientes')).toHaveAttribute('aria-pressed', 'true')
  await expect(messageBox(page)).toHaveValue('Un borrador')
  expect(await viewport.evaluate(el => el.scrollTop)).toBe(5)
  await button(page, 'Ir al último mensaje').click()
  await expect(row).toBeInViewport()

  await button(page, 'Todos').click()
  await cloudRow(page, 'Mía Torres').click()
  await expect(button(page, 'Usar plantilla')).toBeVisible()
  await button(page, 'Pendientes').click()
  await expect(cloudRow(page, 'Mía Torres')).toHaveCount(0)
  chats[2].customer_service_window_expires_at = new Date(Date.now() + 3600_000).toISOString()
  emit!({ event: 'new_message', data: { chat_id: 'thread-2', message: {
    ...messages[2][0], id: 'ws-renew', message_id: 'wamid.renew', timestamp: new Date().toISOString(), body: 'Nuevo mensaje',
  } } })
  await expect(messageBox(page)).toHaveValue('')
  await expect(cloudRow(page, 'Mía Torres')).toHaveCount(0)
  await expect(button(page, 'Pendientes')).toHaveAttribute('aria-pressed', 'true')
  expect(actions).toHaveLength(0)
})

test('Chat API · paginación y búsqueda cancelada al cambiar de filtro', async ({ page }) => {
  const { chats } = await cloudDesk(page)
  for (let i = chats.length; i < 105; i++) {
    chats.push({ ...chats[0], id: 'thread-' + i, needs_reply: false })
  }
  await openCloudDesk(page)
  await expect(page.locator('[data-cloud-row]')).toHaveCount(100)
  await button(page, 'Ver más conversaciones').click()
  await expect(page.locator('[data-cloud-row]')).toHaveCount(105)
  await expect(button(page, 'Ver más conversaciones')).toHaveCount(0)
  let release!: () => void
  let paused = false
  const hold = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/chat-api/chats?*pending_only=true*', async route => {
    paused = true
    await hold
    await route.fulfill({ json: { success: true, chats: [], total: 0 } })
  }, { times: 1 })
  await button(page, 'Pendientes').click()
  await expect.poll(() => paused).toBe(true)
  const search = page.getByLabel('Buscar conversación', { exact: true })
  await search.fill('Clara')
  await search.press('Escape')
  await expect(search).toHaveValue('')
  release()
  await expect(page.locator('[data-cloud-row]')).toHaveCount(4)
  await expect(button(page, 'Pendientes')).toHaveAttribute('aria-pressed', 'true')
  await expect(search).toBeFocused()
})

test('Chat API · un número privado admite solo utilidad, con permiso en cada envío y plazo vigente', async ({ page }) => {
  const { actions, chats, state, headers } = await cloudDesk(page)
  chats[3].customer_service_window_expires_at = new Date(Date.now() + 3600_000).toISOString()
  await openCloudDesk(page)
  await cloudRow(page, 'Daniel Ortiz').click()
  const modal = page.getByRole('dialog', { name: 'Enviar plantilla' })
  const allow = modal.getByRole('checkbox')
  const submit = button(page, 'Enviar plantilla')
  const fill = async () => {
    await button(page, 'Plantilla').click()
    await expect(modal.getByLabel('Número con código de país')).toHaveCount(0)
    await expect(modal).not.toContainText(/cloud\.hidden|@bsuid/)
    const choice = modal.getByRole('combobox', { name: 'Plantilla aprobada' })
    await expect(choice.locator('option')).toHaveCount(2)
    await choice.selectOption('welcome')
    await modal.getByLabel('Mensaje · variable 1').fill('Daniel')
    await modal.getByLabel('Mensaje · variable 2').fill('jueves')
    await expect(allow).not.toBeChecked()
    await expect(submit).toBeDisabled()
    await allow.check()
  }
  await fill()
  await capture(page, 'privado-utilidad')
  state.delivery = 'unverified'
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('No se pudo verificar a esta persona')
  await expect(allow).not.toBeChecked()
  expect(headers[0]).toMatchObject(actorHeaders)
  expect(actions[0]).toMatchObject({ chat_id: 'thread-3', device_id: 'line-0', type: 'template', template_id: 'welcome', opt_in_confirmed: true })
  expect(actions[0]).not.toHaveProperty('to')
  expect(JSON.stringify(actions[0])).not.toMatch(/@bsuid|cloud\.hidden/)
  state.delivery = 'normal'
  await allow.check()
  await submit.click()
  await expect(modal).toHaveCount(0)
  await fill()
  state.delivery = 'revoked'
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('envío está bloqueado')
  await expect(submit).toBeDisabled()
  await expect(allow).toHaveCount(0)
  await expect(modal.getByLabel('Origen del consentimiento')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await fill()
  state.delivery = 'expired'
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('Terminó el plazo de 24 horas')
  await expect(submit).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(messageBox(page)).toHaveCount(0)
  await expect(button(page, 'Usar plantilla')).toHaveCount(0)
  await expect(page.getByText('Espera un mensaje de esta persona para responder.')).toBeVisible()
  expect(actions).toHaveLength(4)
})

test('Chat API · las lecturas y envíos fijan la cuenta y conservan el borrador al cambiar de sesión', async ({ page }) => {
  const { actions, state, headers } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Mateo Arias').click()
  await expect.poll(() => headers.length).toBe(1)
  expect(headers[0]).toMatchObject(actorHeaders)
  state.delivery = 'changed-session'
  await messageBox(page).fill('Conservar hasta verificar la cuenta')
  await button(page, 'Enviar mensaje').click()
  await expect(page.locator('[data-cloud-thread]').getByRole('alert')).toContainText('Cambió la sesión')
  await expect(messageBox(page)).toHaveValue('Conservar hasta verificar la cuenta')
  expect(headers[1]).toMatchObject(actorHeaders)
  expect(actions[0]).toMatchObject({ chat_id: 'thread-1', device_id: 'line-1' })
  state.delivery = 'changed-line'
  await button(page, 'Enviar mensaje').click()
  await expect(page.locator('[data-cloud-thread]').getByRole('alert')).toContainText('Cambió la línea')
  await expect(messageBox(page)).toHaveValue('Conservar hasta verificar la cuenta')
  expect(actions).toHaveLength(2)
})

test('Chat API · conserva texto pegado y cuenta los caracteres Unicode como el servidor', async ({ page }) => {
  const { actions } = await cloudDesk(page)
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  const body = 'A'.repeat(4095) + '📷'
  const input = messageBox(page)
  const submit = button(page, 'Enviar mensaje')
  await input.fill(body + '!')
  await expect(input).toHaveValue(body + '!')
  await expect(input).toHaveAttribute('aria-invalid', 'true')
  await expect(page.getByText('Acorta el mensaje · 4097 / 4096')).toBeVisible()
  await expect(submit).toBeDisabled()
  await input.press('Enter')
  expect(actions).toHaveLength(0)
  await input.fill(body)
  await expect(submit).toBeEnabled()
  await submit.click()
  await expect(input).toHaveValue('')
  expect(actions).toHaveLength(1)
  expect(actions[0].body).toBe(body)
})

test('Coexistencia · carga de Meta por solicitud, reintento y apertura en el gesto del usuario', async ({ page }) => {
  const fixture = await officialWhatsApp(page, base)
  let attempts = 0
  await page.route('https://connect.facebook.net/**', route => {
    attempts++
    if (attempts === 1) return route.abort()
    return route.fulfill({ headers: { 'Access-Control-Allow-Origin': '*' }, contentType: 'application/javascript', body: `
      window.FB = {
        init(){},
        login(callback,options){
          window.__signup = { clicked: navigator.userActivation.isActive, feature: options.extras.featureType, response: options.response_type }
          window.dispatchEvent(new MessageEvent('message',{ origin:'https://www.facebook.com',data:{ type:'WA_EMBEDDED_SIGNUP', event:'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING',data:{ waba_id:'1000010' } }}))
          callback({ authResponse:{ code:'simulated' } })
        }
      }` })
  })
  await page.goto(settings)
  await expect(button(page, 'Conectar número')).toBeEnabled({ timeout: 45_000 })
  expect(attempts).toBe(0)
  await button(page, 'Conectar número').click()
  const dialog = page.getByRole('dialog', { name: /Conectar con Meta/ })
  await expect(dialog.getByRole('alert')).toContainText('No se pudo cargar Meta')
  await button(page, 'Reintentar').click()
  await button(page, 'Continuar con Meta').click()
  await expect(page.getByText('WhatsApp Business y Clarín ya comparten este número.')).toBeVisible()
  expect(await page.evaluate(() => (window as Window & { __signup?: unknown }).__signup)).toEqual({ clicked: true, feature: 'whatsapp_business_app_onboarding', response: 'code' })
  expect(attempts).toBe(2)
  expect(fixture.mutations).toHaveLength(1)
  expect(fixture.mutations[0].data).toMatchObject({ sync_contacts: false, sync_history: false, waba_id: '1000010' })
})

test('Chat API · el cambio de dirección conserva el historial y desactiva los envíos', async ({ page }) => {
  const { chats, actions } = await cloudDesk(page)
  Object.assign(chats[0], { cloud_address_retired_at: new Date().toISOString() })
  await openCloudDesk(page)
  await cloudRow(page, 'Clara Soto').click()
  await expect(page.getByText('Esta dirección de WhatsApp cambió')).toBeVisible()
  await expect(messageBox(page)).toHaveCount(0)
  await expect(button(page, 'Usar plantilla')).toHaveCount(0)
  await expect(page.getByText(chats[0].last_message).last()).toBeVisible()
  await page.setViewportSize({ width: 320, height: 740 })
  await expect(page.getByText('Esta dirección de WhatsApp cambió')).toBeInViewport()
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThan(2)
  await capture(page, 'direccion-anterior')
  expect(actions).toHaveLength(0)
})


test('Coexistencia · la reconexión después de cambiar de teléfono se distingue de una pausa manual', async ({ page }) => {
  const fixture = await officialWhatsApp(page, base)
  await page.route('**/api/whatsapp-api/coexistence', route => route.fulfill({
    json: { success: true, sync: ['smb_app_state_sync', 'history'].map(kind => ({
      kind, device_id: 'line-1', lifecycle: 'reconnect', state: 'idle', pending: 0, received: 0, errors: 0, skipped: 0,
      deadline: new Date(Date.now() + 60_000).toISOString(),
    })) },
  }))
  await page.goto(settings)
  await expect(page.getByText('Esperando a WhatsApp', { exact: true })).toBeVisible()
  await expect(page.getByText(/Si cambiaste de teléfono/)).toBeVisible()
  await expect(button(page, 'Importar historial')).toHaveCount(0)
  await button(page, 'Desconectar').click()
  await button(page, 'Cancelar').click()
  expect(fixture.mutations).toHaveLength(0)
})
