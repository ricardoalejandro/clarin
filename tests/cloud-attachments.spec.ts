import { expect, test, type Page } from '@playwright/test'
import { cloudTestAccount, cloudTestUser, studioSession } from './helpers/officialMetaFixture'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const select = (page: Page, name: string) => page.locator('[data-cloud-row]').filter({ hasText: name }).click()
const input = (page: Page) => page.getByLabel('Elegir archivo')
const caption = (page: Page) => page.getByLabel('Texto del adjunto')
const thread = (page: Page) => page.locator('[data-cloud-thread]')
const session = { 'x-chat-user-id': cloudTestUser, 'x-chat-account-id': cloudTestAccount, 'x-chat-session-scope': 'studio' }
const line = '10000000-0000-4000-8000-000000000001'
const primaryChat = '20000000-0000-4000-8000-000000000011'
const secondaryChat = '20000000-0000-4000-8000-000000000012'
type Upload = { operation: string; chat: string; device: string; name: string; content: Buffer; body: string | null }
type Delivery = 'sent' | 'unknown' | 'unavailable' | 'held' | 'expired' | 'pending' | 'foreign' | 'accepted'

test.setTimeout(100_000)
test.use({ actionTimeout: 15_000 })

// Synthetic desk, independent from the signup and text fixtures. No real
// WhatsApp channel, external media upload or actual Graph request.
async function attachmentDesk(page: Page) {
  await studioSession(page, base)
  const timestamp = new Date(Date.now() - 60_000).toISOString()
  const channels = [{ id: line, account_id: cloudTestAccount, name: 'Estudio Nube', status: 'connected',
    api_sending_enabled: true, api_templates_enabled: true }]
  const chats = [
    [primaryChat, 'Clara Soto', '¡Gracias! ¿Me pasas el afiche del taller?'],
    [secondaryChat, 'Mateo Arias', '¿Hay vacantes para el sábado?'],
    ['closed', 'Eva Ríos', 'Nos vemos pronto.'],
    ['retired', 'Sofía Vidal', '¡Listo!'],
  ].map(([id, name, last_message]) => ({
    id, name, last_message, account_id: cloudTestAccount, device_id: line, device_name: channels[0].name,
    jid: id === secondaryChat ? 'opaque@bsuid' : '16505550109@s.whatsapp.net', unread_count: 0,
    last_message_at: timestamp, cloud_address_retired_at: id === 'retired' ? timestamp : undefined,
    customer_service_window_expires_at: new Date(Date.now() + (id === 'closed' ? -600_000 : 7200_000)).toISOString(),
  }))
  const messages = chats.map(chat => ({
    id: 'row-' + chat.id, message_id: 'wamid.qa-' + chat.id, chat_id: chat.id, account_id: cloudTestAccount,
    device_id: line, timestamp, body: chat.last_message, is_from_me: false, is_read: true,
    message_type: 'text', provider: 'whatsapp_cloud_api', status: 'received',
  }))
  const uploaded: Upload[] = []
  const unexpected: string[] = []
  const state = { delivery: 'sent' as Delivery }
  let release!: () => void
  const gate = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/chat-api/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const reply = (json: object, status = 200) => route.fulfill({ status, json: { success: status < 400, ...json } })
    if (request.method() === 'GET') {
      if (path.endsWith('/channels')) return reply({ channels })
      if (path.endsWith('/templates')) return reply({ templates: [{
        id: 'welcome', name: 'bienvenida', device_id: line, status: 'approved', language: 'es', category: 'UTILITY',
        components: [{ type: 'BODY', text: '¡Te esperamos!' }],
      }] })
      if (path.endsWith('/chats')) return reply({ chats, total: chats.length })
      if (path.endsWith('/messages')) return reply({ messages: messages.filter(m => m.chat_id === path.split('/').at(-2)) })
    }
    if (request.method() !== 'POST' || path !== '/api/chat-api/messages/attachment') {
      unexpected.push(path)
      return reply({}, 400)
    }
    const headers = request.headers()
    expect(headers).toMatchObject(session)
    expect(headers['content-type']).toMatch(/^multipart\/form-data; boundary=/)
    const form = await new Response(new Uint8Array(request.postDataBuffer()!), { headers: { 'Content-Type': headers['content-type'] } }).formData()
    const file = form.get('file') as File
    const record = {
      operation: String(form.get('client_operation_id')), chat: String(form.get('chat_id')),
      device: String(form.get('device_id')), name: file.name, content: Buffer.from(await file.arrayBuffer()), body: form.get('body') as string | null,
    }
    expect(Array.from(form.keys()).sort()).toEqual([...(record.body ? ['body'] : []), 'chat_id', 'client_operation_id', 'device_id', 'file'])
    expect(record.operation).toMatch(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/)
    uploaded.push(record)
    if (state.delivery === 'held') await gate
    if (state.delivery === 'pending') return reply({ code: 'send_outcome_pending' }, 409)
    if (state.delivery === 'unknown') return reply({ code: 'meta_send_failed' }, 502)
    if (state.delivery === 'unavailable') return reply({ code: 'cloud_attachment_upload_failed' }, 422)
    if (state.delivery === 'expired') return reply({ code: 'outside_customer_service_window' }, 422)
    if (state.delivery === 'accepted') return reply({ operation_id: record.operation, provider_message_id: 'wamid.accepted', warning: 'Meta recibió el archivo.' }, 202)
    const message = messages.find(m => m.chat_id === record.chat)!
    return reply({ operation_id: record.operation, message: { ...message, id: 'saved-' + uploaded.length, message_id: 'wamid.outbound-' + uploaded.length,
      device_id: state.delivery === 'foreign' ? 'other' : line, is_from_me: true, status: 'sent', message_type: 'document',
      body: record.body || '', media_filename: record.name, timestamp: new Date().toISOString(),
    } })
  })
  await page.goto(base + '/dashboard/chat-api', { waitUntil: 'domcontentloaded', timeout: 90_000 })
  await expect(page.locator('[data-cloud-row]')).toHaveCount(chats.length, { timeout: 35_000 })
  await select(page, chats[0].name)
  await expect(button(page, 'Adjuntar archivo')).toBeVisible()
  return { state, uploaded, release, unexpected }
}

async function workshopPoster(page: Page) {
  const png = await page.evaluate(() => {
    const canvas = document.createElement('canvas')
    canvas.width = 900
    canvas.height = 560
    const ctx = canvas.getContext('2d')!
    ctx.fillStyle = '#143f41'
    ctx.fillRect(0, 0, 900, 560)
    ctx.fillStyle = '#efd3a4'
    ctx.beginPath()
    ctx.arc(686, 222, 134, 0, 2 * Math.PI)
    ctx.fill()
    for (const [index, color] of ['#6fa28a', '#2c746b', '#195657'].entries()) {
      ctx.fillStyle = color
      ctx.beginPath()
      ctx.moveTo(0, 560)
      ctx.quadraticCurveTo(460, 300 + 126 * index, 900, 180 + 116 * index)
      ctx.lineTo(900, 560)
      ctx.fill()
    }
    ctx.fillStyle = '#f5dfba'
    ctx.font = 'bold 22px sans-serif'
    ctx.fillText('ESTUDIO NUBE     /     TALLER  03', 56, 72)
    ctx.font = 'italic 96px serif'
    ctx.fillStyle = '#fff8eb'
    ctx.fillText('Mirar la luz', 50, 228)
    ctx.font = '30px sans-serif'
    ctx.fillText('Fotografía al aire libre', 56, 289)
    ctx.font = 'bold 23px sans-serif'
    ctx.fillText('SÁBADO     ·     10:00', 56, 504)
    return canvas.toDataURL().split(',')[1]
  })
  return { name: 'Taller de fotografía.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') }
}

for (const width of [1366, 320]) test('Chat API · vista previa y confirmación local del adjunto en ' + width + ' px', async ({ page }) => {
  await page.setViewportSize({ width, height: width === 320 ? 640 : 840 })
  const { uploaded, unexpected } = await attachmentDesk(page)
  await thread(page).getByLabel('Escribe un mensaje').fill('Otro borrador')
  const poster = await workshopPoster(page)
  const picker = page.waitForEvent('filechooser')
  await button(page, 'Adjuntar archivo').click()
  await (await picker).setFiles(poster)
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByAltText('Vista previa del adjunto')).toHaveAttribute('src', /^blob:/)
  await caption(page).fill('Te esperamos el sábado. Puedes traer tu cámara o tu móvil.')
  await expect(button(page, 'Enviar archivo')).toBeInViewport()
  expect(uploaded).toEqual([])
  expect(page.url()).not.toContain('fotograf')
  expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]).includes('Taller de fotografía.png'))).toBe(false)
  if (process.env.CLARIN_QA_ARTIFACTS) {
    await page.screenshot({ path: process.env.CLARIN_QA_ARTIFACTS + '/cloud-adjunto-' + width + '.png', animations: 'disabled', style: 'nextjs-portal { display:none!important }' })
  }
  await caption(page).fill('😀'.repeat(1025))
  await expect(button(page, 'Enviar archivo')).toBeDisabled()
  await caption(page).fill('Nos vemos el sábado')
  await caption(page).press('Enter')
  expect(uploaded).toHaveLength(0)
  await button(page, 'Enviar archivo').click()
  await expect(dialog).toHaveCount(0)
  expect(uploaded).toHaveLength(1)
  expect(uploaded[0]).toMatchObject({ chat: primaryChat, device: line, name: poster.name, body: 'Nos vemos el sábado' })
  expect(uploaded[0].content.equals(poster.buffer)).toBe(true)
  await expect(thread(page).getByLabel('Escribe un mensaje')).toHaveValue('Otro borrador')
  await expect(button(page, 'Adjuntar archivo')).toBeInViewport()
  expect(unexpected).toEqual([])
})

test('Chat API · un resultado incierto conserva la misma operación y los mismos bytes por chat', async ({ page }) => {
  const { uploaded, state, unexpected } = await attachmentDesk(page)
  state.delivery = 'unknown'
  const poster = await workshopPoster(page)
  await input(page).setInputFiles(poster)
  await caption(page).fill('Este es el afiche del taller')
  await caption(page).press('Control+Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('alert')).toContainText('Comprueba el mismo envío')
  await expect(caption(page)).not.toBeEditable()
  await page.keyboard.press('Escape')
  await expect(button(page, 'Revisar adjunto')).toBeFocused()
  await select(page, 'Mateo Arias')
  await expect(button(page, 'Adjuntar archivo')).toBeVisible()
  await expect(button(page, 'Revisar adjunto')).toHaveCount(0)
  await select(page, 'Clara Soto')
  await button(page, 'Revisar adjunto').click()
  await expect(caption(page)).toHaveValue('Este es el afiche del taller')
  for (const mode of ['pending', 'foreign', 'accepted'] as const) {
    state.delivery = mode
    await button(page, 'Comprobar envío').click()
    if (mode !== 'accepted') await expect(button(page, 'Comprobar envío')).toBeEnabled()
  }
  await expect(dialog).toHaveCount(0)
  await expect(thread(page).getByRole('alert')).toContainText('Meta recibió el archivo')
  expect(uploaded).toHaveLength(4)
  expect(new Set(uploaded.map(item => item.operation)).size).toBe(1)
  for (const record of uploaded) {
    expect(record.chat).toBe(primaryChat)
    expect(record.body).toBe('Este es el afiche del taller')
    expect(record.content.equals(poster.buffer)).toBe(true)
  }
  expect(unexpected).toEqual([])
})

test('Chat API · el adjunto del chat privado sigue en su línea al cambiar de conversación', async ({ page }) => {
  const { uploaded, state, unexpected, release } = await attachmentDesk(page)
  await select(page, 'Mateo Arias')
  const poster = await workshopPoster(page)
  state.delivery = 'unavailable'
  await input(page).setInputFiles(poster)
  await caption(page).fill('Primer texto')
  await button(page, 'Enviar archivo').click()
  await expect(page.getByRole('alert').filter({ hasText: 'No se pudo subir' })).toBeVisible()
  await caption(page).fill('Texto corregido')
  state.delivery = 'held'
  await button(page, 'Enviar archivo').click()
  await expect.poll(() => uploaded.length).toBe(2)
  await expect(button(page, 'Enviar archivo')).toBeDisabled()
  await button(page, 'Volver al chat').first().click()
  await select(page, 'Clara Soto')
  await thread(page).getByLabel('Escribe un mensaje').fill('Solo aquí')
  release()
  await expect(thread(page).getByLabel('Escribe un mensaje')).toHaveValue('Solo aquí')
  await expect(thread(page)).not.toContainText('Texto corregido')
  expect(uploaded[1].operation).not.toBe(uploaded[0].operation)
  expect(uploaded[1]).toMatchObject({ chat: secondaryChat, device: line, body: 'Texto corregido' })
  await select(page, 'Mateo Arias')
  await expect(button(page, 'Adjuntar archivo')).toBeEnabled()
  expect(unexpected).toEqual([])
})

test('Chat API · pegar, soltar, quitar y respetar cierre de ventana sin envíos accidentales', async ({ page }) => {
  const { uploaded, state, unexpected } = await attachmentDesk(page)
  const poster = await workshopPoster(page)
  const transfer = async (event: 'paste' | 'drop', count: number) => {
    await thread(page).getByLabel('Escribe un mensaje').evaluate((el, data) => {
      const files = new DataTransfer()
      for (let i = 0; i < data.count; i++) {
        files.items.add(new File([Uint8Array.from(atob(data.source), c => c.charCodeAt(0))], 'local.png', { type: 'image/png' }))
      }
      const options = { bubbles: true, cancelable: true }
      el.dispatchEvent(data.event === 'paste'
        ? new ClipboardEvent('paste', { ...options, clipboardData: files })
        : new DragEvent('drop', { ...options, dataTransfer: files }))
    }, { event, count, source: poster.buffer.toString('base64') })
  }
  await transfer('drop', 2)
  await expect(page.getByRole('alert').filter({ hasText: 'un solo archivo' })).toBeVisible()
  await button(page, 'Entendido').click()
  await transfer('paste', 1)
  await expect(caption(page)).toHaveValue('')
  await button(page, 'Quitar archivo').click()
  await expect(button(page, 'Adjuntar archivo')).toBeFocused()
  await input(page).setInputFiles({ name: 'prueba.mp3', mimeType: 'audio/mpeg', buffer: Buffer.from([255, 251, 144, 0, 0]) })
  await expect(page.getByRole('dialog')).toContainText('sin texto')
  await expect(caption(page)).toHaveCount(0)
  await button(page, 'Quitar archivo').click()
  expect(uploaded).toHaveLength(0)
  await transfer('drop', 1)
  state.delivery = 'expired'
  await button(page, 'Enviar archivo').click()
  await expect(button(page, 'Usar plantilla')).toBeVisible()
  await expect(button(page, 'Adjuntar archivo')).toHaveCount(0)
  await select(page, 'Eva Ríos')
  await expect(button(page, 'Adjuntar archivo')).toHaveCount(0)
  await select(page, 'Sofía Vidal')
  await expect(page.getByText('Esta dirección de WhatsApp cambió')).toBeVisible()
  await expect(button(page, 'Adjuntar archivo')).toHaveCount(0)
  expect(uploaded).toHaveLength(1)
  expect(unexpected).toEqual([])
})
