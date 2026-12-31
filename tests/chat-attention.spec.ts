import { expect, test, type Locator, type Page, type WebSocketRoute } from '@playwright/test'

const baseURL = process.env.PLAYWRIGHT_BASE_URL || 'http://localhost:3011'
const accountID = '10000000-0000-4000-a000-000000000002'
const now = '2026-09-21T12:00:00.000Z'
const device = { id: 'device-qa', name: 'Canal QA', status: 'connected', provider: 'whatsapp_web', runtime_capabilities: { can_start_chat: true, can_check_whatsapp: true, can_send_reaction: true, can_send_sticker: true } }
const sampleReply = { id: '10000000-0000-4000-8000-000000000001', shortcut: 'bienvenida', title: 'Bienvenida personal', body: 'Hola\n\nGracias', updated_at: now, attachments: [{ id: '20000000-0000-4000-8000-000000000001', media_asset_id: '30000000-0000-4000-8000-000000000001', media_url: '/whatsapp-chat-background.png', media_type: 'image', media_filename: 'bienvenida.png', caption: '*Tu reserva está lista* 😊\nTe esperamos.', position: 0 }], items: [{ id: '40000000-0000-4000-8000-000000000001', type: 'text', text: 'Hola' }, { id: '40000000-0000-4000-8000-000000000002', type: 'media', attachment_id: '20000000-0000-4000-8000-000000000001' }, { id: '40000000-0000-4000-8000-000000000003', type: 'text', text: 'Gracias' }] }

async function fixture(page: Page, { failFirstImage = true, firstChatId = 'chat-1' } = {}) {
  page.on('pageerror', error => console.log('QA page error:', error.message))
  page.on('console', message => { if (message.type() === 'error') console.log('QA browser:', message.text().slice(0, 400)) })
  let reply = structuredClone(sampleReply)
  const saved: any[] = [], sends: any[] = []
  const chats = [1, 2, 3].map(i => ({ account_id:accountID, id: `chat-${i}`, jid: `5199900000${i}@s.whatsapp.net`, name: `Contacto QA ${i}`, device_id: device.id, unread_count: 1, needs_reply: true, waiting_since: `2026-09-21T0${i}:00:00.000Z` as string | null, state_version: 1, last_message: `Consulta ${i}`, last_message_at: now }))
  chats[0].id = firstChatId
  const history = new Map(chats.map(chat => [chat.id, [{ id: `incoming-${chat.id}`, message_id: `incoming-${chat.id}`, body: 'Necesito información', is_from_me: false, is_read: false, status: 'delivered', message_type: 'text', timestamp: now }] as any[]]))
  let socket: WebSocketRoute | undefined
  const emit = (chat: typeof chats[number]) => socket?.send(JSON.stringify({ type: 'chat_update', data: { ...chat, chat_id: chat.id } }))
  let failImage = failFirstImage
  const operationChecks: string[] = []
  await page.routeWebSocket('**/ws**', ws => { socket = ws; ws.onMessage(() => undefined) })
  await page.route('**/api/**', async route => {
    const url = new URL(route.request().url()), path = url.pathname, method = route.request().method()
    const body = method === 'POST' || method === 'PUT' ? route.request().postDataJSON() : {}
    const json = (data: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(data) })
    if (path === '/api/me') return json({ success: true, user: { id: 'advisor-qa', username: 'qa', display_name: 'Asesora QA', role: 'admin', is_admin: true, account_id: accountID, account_name: 'Cuenta QA', permissions: ['chats', 'quick_replies_manage'] }, accounts: [] })
    if (path === '/api/devices') return json({ success: true, devices: [device] })
    if (path === '/api/quick-replies') return json({ success: true, quick_replies: [reply], total: 1, has_more: false, next_cursor: '' })
    if (path === `/api/quick-replies/${reply.id}` && method === 'PUT') { saved.push(body); reply = { ...reply, ...body, updated_at: '2026-09-21T13:00:00Z' }; return json({ success: true, quick_reply: reply }) }
    if (path === '/api/chats') {
      let rows = chats.filter(chat => (!url.searchParams.has('unread_only') || chat.unread_count > 0) && (!url.searchParams.has('pending_only') || chat.needs_reply))
      const total = rows.length
      if (url.searchParams.has('pending_only')) rows = [...rows].sort((a, b) => a.waiting_since!.localeCompare(b.waiting_since!))
      const cursor = url.searchParams.get('cursor')?.split('|')
      if (cursor) rows = rows.filter(chat => chat.waiting_since! > cursor[0] || chat.waiting_since === cursor[0] && chat.id > cursor[1])
      return json({ success: true, chats: rows, total, next_cursor: '' })
    }
    const chat = chats.find(chat => path.startsWith(`/api/chats/${chat.id}`))
    if (chat) {
      if (path.endsWith('/messages')) return json({ success: true, messages: history.get(chat.id), has_more: false })
      if (path.endsWith('/read')) { chat.unread_count = 0; chat.state_version++; emit(chat); return json({ success: true, unread_count: 0, chat_state: { ...chat, chat_id: chat.id } }) }
      if (path.endsWith('/attention')) { chat.unread_count = 0; chat.needs_reply = false; chat.waiting_since = null; chat.state_version++; emit(chat); return json({ success: true, chat_state: { ...chat, chat_id: chat.id } }) }
      return json({ success: true, chat, device })
    }
    if (path.startsWith('/api/messages/operations/')) {
      const operation = path.split('/').pop()!
      if (method !== 'GET' || operation !== sends[1]?.client_operation_id) return json({ success: false }, 404)
      operationChecks.push(operation)
      return json({ success: true, operation_id: operation, state: 'failed' })
    }
    if (path === '/api/messages/send') {
      expect(route.request().headers()['x-chat-account-id']).toBe(accountID)
      expect(route.request().headers()['x-chat-user-id']).toBe('advisor-qa')
      sends.push(body)
      if (body.media_type === 'image' && failImage) { failImage = false; return json({ success: false, error: 'Fallo simulado del segundo bloque' }, 503) }
      const message = { account_id: accountID, chat_id: body.chat_id, device_id: body.device_id, id: `out-${sends.length}`, message_id: `out-${sends.length}`, body: body.body, media_url: body.media_url, media_filename: body.media_filename, audio_ptt: body.audio_ptt, quoted_message_id: body.quoted_message_id, quoted_sender: body.quoted_sender, quoted_body: body.quoted_body, message_type: body.media_type || 'text', is_from_me: true, is_read: false, status: 'sent', timestamp: now, sender: { user_id: 'advisor-qa', name: 'Asesora QA', origin: 'quick_reply' } }
      history.get(body.chat_id)!.push(message)
      return json({ success: true, operation_id: body.client_operation_id, message })
    }
    if (path.includes('/notifications')) return json({ success: true, notifications: [], unread_count: 0, total: 0 })
    return json({ success: true, contacts: [], tags: [], pipelines: [], stages: [], stickers: [], settings: {} })
  })
  await page.context().addCookies([{ name: 'auth-token', value: 'chat-qa-fixture', url: baseURL, httpOnly: true, sameSite: 'Lax' }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'chat-qa-fixture')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:auth_refreshed_at', String(Date.now()))
  })
  return { saved, sends, chats, history, emit, operationChecks, signal:(event:string, data:unknown) => socket?.send(JSON.stringify({event,account_id:accountID,data})) }
}

test.describe('Chats and quick replies', () => {
  test.setTimeout(90_000)
  for (const width of [320, 375, 768, 1024, 1280, 1440]) {
    test(`sequence editor preserves caption, order and reachable actions at ${width}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 })
      const qa = await fixture(page)
      await page.goto(`${baseURL}/dashboard/settings?tab=quick-replies`)
      await page.addStyleTag({ content: 'nextjs-portal { display: none !important }' })
      await page.screenshot({ path: `test-results/chat-settings-initial-${width}.png` })
      await page.getByRole('button', { name: /bienvenida.*Bienvenida personal/ }).click({ timeout: 15000 })
      await page.getByRole('button', { name: 'Editar', exact: true }).click()
      const caption = page.getByRole('textbox', { name: /Escribe el pie/ })
      await caption.fill('*Confirmado* 😊\nLínea nueva')
      const first = page.getByRole('region', { name: 'Mensaje 1', exact: true })
      await first.getByRole('button', { name: 'Bajar mensaje' }).click()
      await expect(page.getByRole('region', { name: 'Mensaje 1', exact: true }).getByRole('textbox', { name: /Escribe el pie/ })).toContainText('Confirmado')
      if (width === 1440) {
        await first.scrollIntoViewIfNeeded()
        const handle = page.getByRole('button', { name: 'Ordenar mensaje 1', exact: true })
        await handle.focus()
        await page.keyboard.press('Space')
        await expect(handle).toHaveAttribute('aria-pressed', 'true')
        await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
        const second = page.getByRole('region', { name: 'Mensaje 2', exact: true })
        await page.keyboard.press('ArrowDown')
        // Scrolling the editor also changes the viewport position. Wait until
        // the sortable list has actually displaced the second item instead.
        await expect.poll(() => second.evaluate(el => {
          const { transform } = getComputedStyle(el)
          return transform === 'none' ? 0 : new DOMMatrix(transform).m42
        })).toBeLessThan(-1)
        await page.keyboard.press('Space')
        const moved = page.getByRole('region', { name: 'Mensaje 2', exact: true })
        await expect(moved.getByRole('textbox', { name: /Escribe el pie/ })).toContainText('Confirmado')
        await moved.getByRole('button', { name: 'Subir mensaje' }).click()
      }
      const save = page.getByRole('button', { name: 'Guardar', exact: true })
      await expect(save).toBeInViewport()
      await expect(page.getByRole('heading', { name: 'Editar /bienvenida', exact: true })).toBeInViewport()
      await page.screenshot({ path: `test-results/chat-quick-editor-${width}.png` })
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
      await save.click()
      await expect.poll(() => qa.saved.length).toBe(1)
      expect(qa.saved[0].items[0].type).toBe('media')
      expect(qa.saved[0].attachments[0].caption).toBe('*Confirmado* 😊\nLínea nueva')
      expect(qa.saved[0].body).toBe('Hola\n\nGracias')
    })
  }

  test('unread removal, stable attention, prepared sequence, retry and next preserve the workflow', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 950 })
    const qa = await fixture(page)
    await page.goto(`${baseURL}/dashboard/chats`)
    await page.addStyleTag({ content: 'nextjs-portal { display: none !important }' })
    await page.getByRole('button', { name: 'No leídos', exact: true }).click()
    await page.getByRole('button', { name: 'Conversación con Contacto QA 1', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Conversación con Contacto QA 1', exact: true })).toHaveCount(0)
    await page.getByRole('button', { name: 'Pendientes', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Conversación con Contacto QA 1', exact: true })).toBeVisible()
    const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…', exact: true })
    await composer.fill('/bien')
    await page.getByRole('option', { name: /bienvenida/ }).click()
    expect(qa.sends).toHaveLength(0)
    await page.getByRole('button', { name: 'Enviar respuesta rápida preparada' }).click()
    await expect(page.getByRole('alert').filter({ hasText: 'Fallo simulado' })).toBeVisible()
    expect(qa.sends).toHaveLength(2)
    expect(qa.operationChecks).toEqual([qa.sends[1].client_operation_id])
    expect(qa.chats[0].needs_reply).toBe(true)
    await page.getByRole('button', { name: 'Enviar respuesta rápida preparada' }).click()
    await expect.poll(() => qa.sends.length).toBe(4)
    expect(qa.sends.map(send => send.body)).toEqual(['Hola', sampleReply.attachments[0].caption, sampleReply.attachments[0].caption, 'Gracias'])
    expect(qa.sends[1].client_operation_id).toBe(qa.sends[2].client_operation_id)
    await expect(page.getByRole('button', { name: 'Conversación con Contacto QA 1', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Ver detalles de la conversación', exact: true }).getByRole('heading', { name: 'Contacto QA 1', exact: true })).toBeVisible()
    await composer.fill('Borrador que conservar')
    await page.getByRole('button', { name: 'Siguiente pendiente →' }).click()
    await expect(page.getByRole('button', { name: 'Ver detalles de la conversación', exact: true }).getByRole('heading', { name: 'Contacto QA 2', exact: true })).toBeVisible()
    await composer.fill('Borrador del segundo')
    await page.getByRole('button', { name: 'Conversación con Contacto QA 3', exact: true }).click()
    await page.getByRole('button', { name: 'Conversación con Contacto QA 2', exact: true }).click()
    await expect(composer).toHaveText('Borrador del segundo')
    await page.screenshot({ path: 'test-results/chat-attention-queue.png' })
    await page.getByRole('button', { name: 'No requiere respuesta', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Conversación con Contacto QA 2', exact: true })).toHaveCount(0)
    await page.getByRole('button', { name: 'Todos', exact: true }).click()
    await page.getByRole('button', { name: 'Conversación con Contacto QA 1', exact: true }).click()
    await expect(composer).toHaveText('Borrador que conservar')
    await page.getByRole('button', { name: 'Más acciones del mensaje', exact: true }).last().focus()
    await page.getByRole('button', { name: 'Más acciones del mensaje', exact: true }).last().click()
    await page.getByRole('menuitem', { name: 'Información', exact: true }).click()
    const info = page.getByRole('dialog', { name: 'Información del mensaje', exact: true })
    await expect(info.getByText('Asesora QA', { exact: true })).toBeVisible()
    await expect(info.getByText('Respuesta rápida', { exact: true })).toBeVisible()
    await page.screenshot({ path: 'test-results/chat-message-author.png' })
    await page.keyboard.press('Escape')
    await expect(info).toHaveCount(0)
  })
})

async function checkHistoryPosition(page: Page, variable: boolean) {
  test.setTimeout(90_000)
  await page.setViewportSize({ width: variable ? 390 : 1280, height: 720 })
  await fixture(page)
  const offsets: number[] = []
  const release = new Map<number, () => void>()
  await page.route('**/api/chats/chat-1/messages?*', async route => {
    const offset = Number(new URL(route.request().url()).searchParams.get('offset'))
    offsets.push(offset)
    if (offset) await new Promise<void>(resolve => release.set(offset, resolve))
    const messages = Array.from({ length: 50 }, (_, i) => {
      const n = offset + i
      return {
        id: 'row-' + n, chat_id: 'chat-1', device_id: device.id, message_id: 'wa-' + n,
        body: 'Mensaje ' + n + (variable ? '\nOtra línea de texto'.repeat(n % 4) : ''), is_from_me: true, is_read: true, status: 'read',
        message_type: 'text', timestamp: new Date(Date.parse(now) - n * 1000 - (variable && n >= 100 ? 86_400_000 : 0)).toISOString(),
      }
    }).reverse()
    await route.fulfill({ json: { success: true, messages } })
  })
  await page.goto(baseURL + '/dashboard/chats')
  const choose = (i: number) => page.locator('[data-chat-row-id="chat-' + i + '"]').click()
  const viewport = page.locator('[data-chat-messages-viewport]')
  const message = (i: number) => viewport.locator('[data-chat-message-id="row-' + i + '"]')
  const editor = page.locator('[contenteditable="true"][role="textbox"]').last()
  await choose(1)
  await expect(message(0)).toBeInViewport()
  await expect(editor).toBeFocused()
  await page.keyboard.insertText('Borrador 1')
  for (const offset of [50, 100, 150]) {
    await viewport.evaluate(el => { el.scrollTop = 24 })
    await expect.poll(() => offsets.at(-1)).toBe(offset)
    // Start sampling before releasing HTTP. Checking only the final position
    // misses a flash of earlier messages while the virtualizer measures rows.
    const probe = await viewport.evaluateHandle(async (el, id) => {
      const nextFrame = () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()))
      const top = () => {
        const bubble = el.querySelector(`[data-chat-message-id="row-${id}"] [data-chat-direction]`)
        return bubble ? bubble.getBoundingClientRect().top - el.getBoundingClientRect().top : null
      }
      for (let frame = 0; frame < 10; frame++) await nextFrame()
      const before = top()
      const samples: (number | null)[] = []
      const measure = () => {
        samples.push(top())
        frameID = requestAnimationFrame(measure)
      }
      let frameID = requestAnimationFrame(measure)
      return async () => {
        for (let frame = 0; frame < 10; frame++) await nextFrame()
        cancelAnimationFrame(frameID)
        return { before, samples }
      }
    }, offset - 1)
    release.get(offset)!()
    await expect.poll(() => viewport.evaluate(el => el.scrollTop)).toBeGreaterThan(500)
    await expect(message(offset - 1)).toBeInViewport()
    const { before, samples } = await probe.evaluate(finish => finish())
    await probe.dispose()
    expect(before).not.toBeNull()
    expect(samples).not.toContain(null)
    for (const top of samples) expect(Math.abs(top! - before!), 'desplazamiento de la burbuja en ' + offset).toBeLessThanOrEqual(1)
  }
  expect(await viewport.locator('[data-chat-message-id]').count()).toBeLessThan(60)
  if (variable) {
    await expect(editor).toContainText('Borrador 1')
    return
  }
  await choose(2)
  await expect(editor).toBeFocused()
  await expect(editor).not.toContainText('Borrador 1')
  await choose(1)
  await expect(editor).toContainText('Borrador 1')
  await expect(message(0)).toBeInViewport()
  await expect.poll(() => offsets).toEqual([0, 50, 100, 150, 0])
}

test('changing chats reuses the composer and paging through the virtual window preserves the reading position', async ({ page }) => {
  await checkHistoryPosition(page, false)
})

test('changing days and message heights preserves the reading position in a narrow chat', async ({ page }) => {
  await checkHistoryPosition(page, true)
})

test('Escape closes the sticker picker without returning to the list on resize', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 850 })
  await fixture(page)
  await page.goto(baseURL + '/dashboard/chats')
  await page.locator('[data-chat-row-id="chat-1"]').click()
  const trigger = page.getByRole('button', { name: /Abrir selector de emojis/ }).first()
  await trigger.click()
  const tabs = page.getByRole('tablist', { name: 'Contenido para el mensaje' })
  await tabs.getByRole('tab', { name: 'Stickers' }).click()
  await page.keyboard.press('Escape')
  await expect(tabs).toBeHidden()
  await expect(trigger).toBeFocused()
  await page.setViewportSize({ width: 375, height: 720 })
  await expect(page.locator('[data-chat-messages-viewport]')).toBeVisible()
  await expect(trigger).toBeVisible()
})

test('writing and recording arrive on the correct line and appear in the row and the open conversation', async ({page}) => {
  await page.setViewportSize({width:1440,height:900})
  const qa=await fixture(page)
  await page.goto(baseURL+'/dashboard/chats')
  const row=page.getByRole('button',{name:'Conversación con Contacto QA 1',exact:true})
  await row.click()
  await expect(page.getByRole('textbox',{name:'Escribe un mensaje…'})).toBeVisible()
  const data={account_id:accountID,device_id:device.id,jid:qa.chats[0].jid,composing:true}
  qa.signal('typing',{...data,device_id:'other'})
  qa.signal('typing',{...data,account_id:'other'})
  qa.signal('presence',{...data,available:true})
  await expect(page.getByRole('status',{name:'Escribiendo'})).toHaveCount(0)
  qa.signal('typing',data)
  await expect(page.getByText('Escribiendo…',{exact:true})).toBeVisible()
  const dots=page.getByRole('status',{name:'Escribiendo'})
  await expect(dots).toBeInViewport()
  await expect(dots.locator('span')).toHaveCount(3)
  qa.signal('typing',{...data,media:'audio'})
  await expect(page.getByText('Grabando audio…',{exact:true})).toBeVisible()
  await expect(page.getByRole('status',{name:'Grabando audio'})).toBeInViewport()
  qa.signal('typing',{...data,composing:false})
  await expect(page.getByRole('status',{name:'Grabando audio'})).toHaveCount(0)
  await expect(page.getByText('Consulta 1',{exact:true})).toBeVisible()
  expect(qa.sends).toHaveLength(0)
})

test('opening a chat twice reuses the authorized preview without retrieving an original or another account', async ({page}) => {
  const qa=await fixture(page)
  const id='29999999-0000-4000-a000-000000000001'
  qa.history.get('chat-1')!.push({id,message_id:'photo-1',chat_id:'chat-1',device_id:device.id,is_from_me:false,is_read:true,
    account_id: accountID, message_type:'image',media_url:'/api/media/file/'+accountID+'/uploads/test.jpg',status:'delivered',timestamp:now})
  qa.history.get('chat-2')!.push({
    id:'29999999-0000-4000-a000-000000000002', message_id:'foreign', chat_id:'chat-2', device_id:device.id,
    is_from_me:false, is_read:true, status:'delivered', timestamp:now, account_id:accountID, message_type:'image',
    media_url:'/api/media/file/30000000-0000-4000-a000-000000000003/uploads/test.jpg',
  })
  let previews=0
  await page.route('**/api/chats/media/**',async route=>{
    expect(new URL(route.request().url()).pathname).toBe('/api/chats/media/'+id)
    expect(new URL(route.request().url()).search).toBe('?view=thumb')
    previews++
    await route.fulfill({contentType:'image/png',headers:{'X-Chat-Cache':'session'},body:Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=','base64')})
  })
  await page.setViewportSize({width:1440,height:900})
  await page.goto(baseURL+'/dashboard/chats')
  const photo=page.getByAltText('Imagen',{exact:true})
  for (let i=0;i<2;i++) {
    await page.getByRole('button',{name:'Conversación con Contacto QA 1',exact:true}).click()
    await expect(photo).toBeVisible()
    await expect(photo).toHaveAttribute('src',/^blob:/)
    await page.getByRole('button',{name:'Conversación con Contacto QA 2',exact:true}).click()
    await expect(photo).toHaveCount(0)
    await expect(page.getByText('Archivo no disponible.', {exact:true})).toBeVisible()
  }
  expect(previews).toBe(1)
})

test('one remote search highlights accents and jumps to a message without sending read receipts', async ({ page }) => {
  const qa = await fixture(page)
  const msg = {
    id: 'old-row', chat_id: 'chat-3', message_id: 'm-old', account_id: accountID, device_id: device.id,
    timestamp: now, is_from_me: false, status: 'delivered', is_read: false,
    body: 'Nélida, quería reservar dos plazas', message_type: 'text',
  }
  let messages = 0, read = 0
  page.on('request', req => {
    if (['/api/chats/chat-3/read', '/api/messages/read-receipt'].includes(new URL(req.url()).pathname)) read++
  })
  await page.route('**/chats/messages/search?*', async route => {
    messages++
    await route.fulfill({ json: { success: true, messages: [{ ...msg, snippet: msg.body, name: 'Contacto QA 3' }] } })
  })
  await page.route('**/chats/contacts/search?*', route => route.fulfill({ json: {
    success: true, contacts: [{ id: 'person', name: 'Nélida Gómez', phone: '51999000099', account_id: accountID }], has_more: false,
  } }))
  await page.route('**/old-row/context?*', route => route.fulfill({ json: {
    success: true, messages: [msg], target: msg, history_offset: 0, page_offset: 0,
  } }))
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(baseURL + '/dashboard/chats')
  await page.getByLabel('Buscar chats', { exact: true }).pressSequentially('nelida', { delay: 32 })
  const result = page.getByRole('button').filter({ hasText: 'reservar dos plazas' })
  await expect(result).toBeVisible()
  await expect(page.getByRole('button').filter({ hasText: 'Gómez' })).toBeVisible()
  expect(await page.locator('mark').filter({ hasText: 'Nélida' }).count()).toBeGreaterThanOrEqual(2)
  await result.click()
  await expect(page.locator('[data-chat-message-id="old-row"]')).toBeInViewport()
  await expect(page.getByText('Mensaje encontrado', { exact: true })).toBeVisible()
  await page.waitForTimeout(550)
  expect(messages).toBe(1)
  expect(read).toBe(0)
  expect(qa.sends).toHaveLength(0)
})

test('team count follows real-time changes and loads offline users and reports only on demand', async ({ page }) => {
  const qa = await fixture(page)
  const stamp = new Date().toISOString()
  const member = { name: 'Asesor de prueba', user_id: 'advisor-2', last_activity_at: stamp, connected_at: stamp }
  const snapshot = {
    success: true, account_id: accountID, viewer_id: 'advisor-qa', away_minutes: 10, server_now: stamp,
    revision: 1, can_report: true,
  }
  const requested: string[] = []
  await page.route('**/api/team-presence**', route => {
    const url = new URL(route.request().url())
    requested.push(url.pathname + url.search)
    if (url.pathname.endsWith('/report')) {
      const report = [{ ...member, connected_minutes: 125, active_minutes: 16 }]
      return route.fulfill({ json: { ...snapshot, report, days: Number(url.searchParams.get('days')) } })
    }
    const offline = { name: 'Persona desconectada', user_id: 'one', last_activity_at: stamp, offline: true }
    const members = url.searchParams.get('include_offline') === '1' ? [member, offline] : [member]
    return route.fulfill({ json: { ...snapshot, members } })
  })
  await page.goto(baseURL + '/dashboard/chats')
  const button = page.getByRole('button', { name: /Equipo · 1 conectado/ })
  await expect(button).toBeVisible()
  expect(requested).toEqual(['/api/team-presence'])
  await button.click()
  const dialog = page.getByRole('dialog', { name: 'Equipo' })
  await expect(dialog.getByText('Asesor de prueba')).toBeVisible()
  await expect(dialog.getByText('Sin conexión', { exact: true })).toBeVisible()
  await expect(dialog.getByText('Persona desconectada')).toBeVisible()
  expect(requested).toContain('/api/team-presence?include_offline=1')
  expect(requested.some(path => path.includes('/report'))).toBe(false)
  qa.signal('team_presence', { revision: 2, action: 'leave', member })
  await expect(page.getByRole('button', { name: 'Equipo · 0 conectados' })).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: 'Asesor de prueba se desconectó' })).toBeVisible()
  await expect(dialog.getByText('Sin conexión', { exact: true })).toHaveCount(2)
  qa.signal('team_presence', { revision: 3, action: 'enter', member })
  await expect(button).toBeVisible()
  await expect(dialog.getByText('En línea', { exact: true })).toBeVisible()
  await dialog.getByRole('button', { name: 'Últimos 7 días' }).click()
  await expect(dialog.getByText('2 h 5 min', { exact: true })).toBeVisible()
  await expect(dialog.getByText('16 min', { exact: true })).toBeVisible()
  expect(requested).toContain('/api/team-presence/report?days=7')
  await dialog.getByRole('button', { name: 'Cerrar equipo' }).click()
  await expect(dialog).toHaveCount(0)
  expect(qa.sends).toHaveLength(0)
})

for (const touch of [false, true]) {
  test.describe(touch ? 'Touch' : 'Desktop', () => {
    test.use({ hasTouch: touch })
    test('viewing reactions never sends one, including on a shared line', async ({ page }) => {
      await page.setViewportSize({ width: touch ? 375 : 1440, height: 800 })
      const qa = await fixture(page)
      const chat = qa.chats[0]
      const msg = qa.history.get(chat.id)![0]
      const reaction = {
        id: 'peer', chat_id: chat.id, target_message_id: msg.message_id,
        sender_jid: chat.jid, emoji: '❤️', is_from_me: false, timestamp: now,
      }
      Object.assign(msg, {
        account_id: chat.account_id, chat_id: chat.id, device_id: device.id,
        reactions: [reaction, { ...reaction, id: 'self', sender_jid: 'self', emoji: '👍', is_from_me: true }],
      })
      const writes: string[] = []
      await page.route('**/api/messages/react', route => {
        const body = route.request().postDataJSON()
        writes.push(body.emoji)
        return route.fulfill({ json: { success: true, removed: body.emoji === '', operation_id: body.operation_id } })
      })
      await page.goto(baseURL + '/dashboard/chats')
      await page.locator('[data-chat-row-id="chat-1"]').click()
      const summary = page.getByRole('button', { name: /Ver quién reaccionó con ❤️/ })
      const modal = page.getByRole('dialog', { name: 'Reacciones', exact: true })
      if (touch) await summary.tap()
      else await summary.dblclick()
      await expect(modal).toBeInViewport()
      await expect(modal.getByText('Contacto QA 1')).toBeVisible()
      await expect(modal.getByText('Esta línea')).toBeVisible()
      await modal.getByRole('button', { name: /❤️ 1/ }).click()
      await expect(modal.getByRole('listitem')).toHaveCount(1)
      await modal.getByRole('button', { name: /Todas/ }).click()
      await expect(modal.getByRole('listitem')).toHaveCount(2)
      qa.signal('message_reaction', { ...reaction, device_id: 'other', sender_jid: 'foreign', emoji: '😮' })
      qa.signal('message_reaction', { ...reaction, device_id: device.id, emoji: '👏', timestamp: new Date().toISOString() })
      await expect(modal.getByText('👏', { exact: true }).last()).toBeVisible()
      await expect(modal.getByRole('listitem')).toHaveCount(2)
      await modal.getByRole('button', { name: 'Cerrar reacciones' }).click()
      const own = page.getByRole('button', { name: /Ver quién reaccionó con 👍/ })
      await own.press('Enter')
      await expect(modal.getByRole('button', { name: 'Cerrar reacciones' })).toBeFocused()
      await page.keyboard.press('Escape')
      await expect(modal).toBeHidden()
      await expect(own).toBeFocused()
      expect(writes).toEqual([])
      if (touch) {
        const surface = page.locator('[data-whatsapp-message-id="incoming-chat-1"] [role="group"]').first()
        await surface.dispatchEvent('pointerdown', { pointerType: 'touch', button: 0 })
        await expect(page.getByRole('menu', { name: 'Acciones del mensaje seleccionado' })).toBeVisible()
        await surface.dispatchEvent('pointerup', { pointerType: 'touch', button: 0 })
      } else {
        await page.getByRole('button', { name: 'Reaccionar al mensaje' }).click()
      }
      await page.getByRole('button', { name: 'Quitar reacción 👍' }).click()
      await expect(own).toHaveCount(0)
      await expect.poll(() => writes).toEqual([''])
      await expect(page.getByRole('button', { name: /Ver quién reaccionó con 👏/ })).toBeVisible()
      expect(qa.sends).toHaveLength(0)
    })
  })
}

test('team roster keeps the header and search visible, with notices above the dialog on small and large screens', async ({ page }) => {
  test.setTimeout(60_000)
  const qa = await fixture(page)
  const stamp = new Date().toISOString()
  const members = Array.from({ length: 50 }, (_, i) => ({
    user_id: 'staff-' + i, name: i === 0 ? 'Nélida Gómez' : i === 1 ? 'NombreLargo'.repeat(8) : 'Persona ' + i,
    last_activity_at: stamp, connected_at: stamp, offline: i > 4,
  }))
  await page.route('**/api/team-presence**', route => route.fulfill({ json: {
    success: true, account_id: accountID, viewer_id: 'advisor-qa', away_minutes: 10, server_now: stamp,
    revision: 1, can_report: true, members: route.request().url().includes('include_offline') ? members : members.slice(0, 5),
  } }))
  await page.goto(baseURL + '/dashboard/chats')
  const trigger = page.getByRole('button', { name: 'Equipo · 5 conectados' })
  await trigger.click()
  const dialog = page.getByRole('dialog', { name: 'Equipo' })
  const region = dialog.getByRole('region', { name: 'Miembros del equipo' })
  const search = dialog.getByRole('textbox', { name: 'Buscar en el equipo' })
  await expect(region.getByRole('listitem')).toHaveCount(50)
  for (const width of [320, 375, 768, 1024, 1280, 1440]) {
    await page.setViewportSize({ width, height: 720 })
    await expect(search).toBeInViewport()
    await expect(dialog.getByRole('button', { name: 'Cerrar equipo' })).toBeInViewport()
    const panel = await dialog.boundingBox()
    expect(panel?.width).toBe(width < 640 ? width : 592)
    expect(panel?.height).toBeLessThanOrEqual(width < 640 ? 663 : 612)
    expect(await region.evaluate(node => node.scrollWidth <= node.clientWidth && node.scrollHeight > node.clientHeight)).toBe(true)
    await region.evaluate(node => { node.scrollTop = node.scrollHeight })
    await expect(region.getByRole('listitem').last()).toBeInViewport()
    await expect(search).toBeInViewport()
  }
  await search.fill('nelida')
  await expect(region.getByRole('listitem')).toHaveCount(1)
  await expect(region.locator('mark')).toHaveText('Nélida')
  await dialog.getByRole('button', { name: 'Limpiar búsqueda del equipo' }).click()
  await expect(region.getByRole('listitem')).toHaveCount(50)
  qa.signal('team_presence', { revision: 2, action: 'leave', member: members[0] })
  const notice = page.getByRole('status').filter({ hasText: 'Nélida Gómez se desconectó' })
  await expect(notice).toBeVisible()
  const layer = await dialog.evaluate(node => Number(getComputedStyle(node.parentElement!).zIndex))
  expect(await notice.evaluate(node => Number(getComputedStyle(node).zIndex))).toBeGreaterThan(layer)
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Equipo · 4 conectados' })).toBeFocused()
  expect(qa.sends).toHaveLength(0)
})

test.describe('Touch keyboard', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 800 } })

  for (const [width, height, rows, scrolledRows] of [[360, 716, 5, 4], [568, 320, 2, 2]]) {
    test(`keeps full-size emoji rows reachable next to the draft at ${width}×${height}`, async ({ page }) => {
      await page.setViewportSize({ width, height })
      const qa = await fixture(page)
      await page.goto(`${baseURL}/dashboard/chats`)
      await page.locator('[data-chat-row-id="chat-1"]').tap()
      const editor = page.locator('[data-chat-keyboard-target="true"]:visible')
      await editor.tap()
      await page.keyboard.insertText('Este es un mensaje de prueba')
      await page.getByRole('button', { name: 'Abrir selector de emojis', exact: true }).tap()
      const tray = page.getByTestId('mobile-composer-accessory')
      const grid = tray.locator('.epr-body')
      const completeRows = () => grid.evaluate(body => {
        const area = body.getBoundingClientRect()
        const visibleRows = new Map<number, number>()
        for (const item of body.querySelectorAll('button[data-unified]')) {
          const rect = item.getBoundingClientRect()
          if (rect.height < 40 || rect.width < 40 || rect.top < area.top || rect.bottom > area.bottom ||
            rect.left < area.left || rect.right > area.right) continue
          const visible = (y: number) => item.contains(document.elementFromPoint(rect.left + rect.width / 2, y))
          if (visible(rect.top + 1) && visible(rect.bottom - 1)) visibleRows.set(rect.top, (visibleRows.get(rect.top) || 0) + 1)
        }
        return [...visibleRows.values()].filter(count => count >= 8).length
      })
      await expect(grid).toBeVisible()
      await expect.poll(completeRows).toBeGreaterThanOrEqual(rows)
      await grid.evaluate(el => { el.scrollTop = 831 })
      await expect.poll(completeRows).toBeGreaterThanOrEqual(scrolledRows)
      await expect(editor).toBeInViewport({ ratio: 1 })
      const food = tray.getByRole('tab', { name: /comida/i })
      await expect(food).toBeInViewport({ ratio: 1 })
      await food.tap()
      const fruit = grid.locator('[data-unified="1f347"]').first()
      await expect(fruit).toBeInViewport()
      await fruit.tap()
      await expect(editor).toContainText('prueba🍇')

      await tray.locator('.epr-skin-tones .epr-active').tap()
      const tone = tray.locator('.epr-tone-1f3fd')
      await tone.tap({ timeout: 5000 })
      await expect(tone).toHaveAttribute('aria-pressed', 'true')
      const search = tray.getByPlaceholder('Buscar emoji...')
      await expect(tray.getByRole('tab', { name: 'Stickers', exact: true })).toBeVisible()
      await expect(search).not.toBeFocused()
      await search.tap()
      await search.fill('gato')
      const cat = grid.locator('[data-unified="1f431"]').first()
      await expect(cat).toBeInViewport()
      await expect(food).toBeHidden()
      await tone.tap()
      await expect(tray.getByRole('tab', { name: 'Stickers', exact: true })).toBeHidden()
      expect((await search.boundingBox())!.width).toBeGreaterThanOrEqual(128)
      await tray.locator('.epr-tone-1f3fb').tap({ timeout: 5000 })
      await expect(search).toHaveValue('gato')
      await expect(search).not.toBeFocused()
      await cat.tap()
      await expect(editor).toContainText('prueba🍇🐱')
      await tray.getByRole('tab', { name: 'Stickers', exact: true }).tap()
      await expect(grid).toHaveCount(0)
      await tray.getByRole('tab', { name: 'Emojis', exact: true }).tap()
      await expect(search).not.toBeFocused()
      await expect(search).toHaveValue('')
      await page.getByRole('button', { name: 'Mostrar teclado', exact: true }).tap()
      await expect(editor).toBeFocused()
      await expect(editor).toContainText('Este es un mensaje de prueba🍇🐱')
      expect(qa.sends).toHaveLength(0)
    })
  }

  test('the emoji tray releases the keyboard until search or typing is requested', async ({ page }) => {
    const qa = await fixture(page)
    await page.goto(`${baseURL}/dashboard/chats`)
    await page.locator('[data-chat-row-id="chat-1"]').tap()
    const editor = page.locator('[data-chat-keyboard-target="true"]:visible')
    await editor.tap()
    await page.keyboard.insertText('Hola ')
    await expect(editor).toBeFocused()

    const open = page.getByRole('button', { name: 'Abrir selector de emojis', exact: true })
    const tray = page.getByRole('region', { name: 'Selector de emojis' })
    const search = tray.getByPlaceholder('Buscar emoji...')
    const smile = tray.locator('button[data-unified="1f600"]').first()
    await open.tap()
    await expect(smile).toBeVisible()
    await expect(search).toBeVisible()
    await expect(search).not.toBeFocused({ timeout: 1000 })
    await expect(editor).not.toBeFocused()
    await smile.tap()
    await expect(editor).toContainText('Hola 😀')
    await expect(editor).not.toBeFocused()
    await search.tap()
    await expect(search).toBeFocused()
    await page.getByRole('button', { name: 'Mostrar teclado', exact: true }).tap()
    await expect(editor).toBeFocused()
    await expect(editor).toContainText('Hola 😀')
    await open.tap()
    await expect(search).toBeVisible()
    await expect(search).not.toBeFocused()
    await expect(editor).not.toBeFocused()
    expect(qa.sends).toHaveLength(0)
  })
})

for (const width of [360, 1366]) {
  test.describe(`Group messages at ${width}px`, () => {
    test.use({ viewport: { width, height: 800 }, hasTouch: width === 360, serviceWorkers: 'block' })

    test('group sender avatars identify each block and share the voice message photo', async ({ page }) => {
      const qa = await fixture(page)
      const expires = new Date(Date.now() + 30 * 86400000).toISOString()
      await page.route('**/api/me', route => route.fulfill({ json: {
        success: true, accounts: [],
        user: { id: 'advisor-qa', username: 'qa', display_name: 'Asesora QA', role: 'admin', is_admin: true, account_id: accountID, account_name: 'Cuenta QA', permissions: ['chats'] },
        session: {
          account_id: accountID, scope: 'qa-group-avatars', incognito: false, trusted_device: true, idle_timeout_minutes: 43200,
          server_now: new Date().toISOString(), idle_expires_at: expires, absolute_expires_at: expires,
        },
      } }))

      const ana = { from_jid: '51900000002@s.whatsapp.net', from_name: 'Ana Torres' }
      const luis = { from_jid: '51900000003@s.whatsapp.net', from_name: 'Luis Vega' }
      const chat = qa.chats[0]
      const group = { subject: 'Equipo de coordinación', kind: 'group', participant_count: 3, membership_status: 'member', announce: false, can_send: true, synced_at: now }
      Object.assign(chat, {
        name: group.subject, kind: 'group', jid: '12000000000@g.us', group,
        unread_count: 0, needs_reply: false, waiting_since: null,
        last_message: 'Nos vemos mañana.', last_message_from_name: ana.from_name, last_message_from_me: false,
      })

      // One second of PCM in a WAV container. Exercise the native player without a network asset.
      const rate = 8000
      const wav = Buffer.alloc(44 + rate * 2)
      wav.write('RIFF', 0)
      wav.writeUInt32LE(wav.length - 8, 4)
      wav.write('WAVEfmt ', 8)
      wav.writeUInt32LE(16, 16)
      wav.writeUInt16LE(1, 20)
      wav.writeUInt16LE(1, 22)
      wav.writeUInt32LE(rate, 24)
      wav.writeUInt32LE(rate * 2, 28)
      wav.writeUInt16LE(2, 32)
      wav.writeUInt16LE(16, 34)
      wav.write('data', 36)
      wav.writeUInt32LE(wav.length - 44, 40)
      for (let i = 0; i < rate; i++) wav.writeInt16LE(Math.round(1200 * Math.sin(2 * Math.PI * 440 * i / rate)), 44 + i * 2)
      const messages = [
        { ...ana, body: 'Ya tenemos la agenda.' },
        { ...ana, body: 'Les dejo una nota de voz.' },
        { ...ana, body: '', message_type: 'audio', media_url: `/api/media/file/${accountID}/uploads/qa-voice.wav`, media_mimetype: 'audio/wav', media_size: wav.length, audio_ptt: true },
        { ...luis, body: '¡Gracias, Ana! Confirmo mi asistencia.' },
        { ...ana, body: chat.last_message },
      ].map((message, i) => ({
        id: `10000000-0000-4000-8000-00000000000${i}`, message_id: `group-qa-${i}`,
        account_id: accountID, chat_id: chat.id, device_id: device.id,
        is_from_me: false, is_read: true, status: 'delivered', message_type: 'text',
        timestamp: new Date(Date.parse(now) + i * 5000).toISOString(), ...message,
      }))
      qa.history.set(chat.id, messages)
      await page.route(url => url.pathname === `/api/chats/media/${messages[2].id}` && url.searchParams.get('slot') === 'audio',
        route => route.fulfill({ contentType: 'audio/wav', body: wav }))

      const jpeg = await page.evaluate(() => {
        const canvas = document.createElement('canvas')
        canvas.width = canvas.height = 96
        const ctx = canvas.getContext('2d')!
        ctx.fillStyle = '#fddaba'
        ctx.fillRect(0, 0, 96, 96)
        ctx.fillStyle = '#9e4565'
        for (const [y, radius] of [[35, 19], [99, 39]]) {
          ctx.beginPath()
          ctx.arc(48, y, radius, 0, 2 * Math.PI)
          ctx.fill()
        }
        return canvas.toDataURL('image/jpeg').split(',')[1]
      })
      const avatarPath = (jid: string) => `/api/chats/${chat.id}/group/participants/${encodeURIComponent(jid)}/avatar`
      const requested: string[] = []
      await page.route('**/group/participants/*/avatar**', route => {
        const url = new URL(route.request().url())
        requested.push(url.pathname)
        expect(url.searchParams.get('device_id')).toBe(device.id)
        expect(url.searchParams.get('preview')).toBe('true')
        return url.pathname === avatarPath(ana.from_jid)
          ? route.fulfill({ contentType: 'image/jpeg', body: Buffer.from(jpeg, 'base64') })
          : route.fulfill({ status: 404, json: { success: false, code: 'photo_not_set' } })
      })

      const direct = qa.chats[1]
      Object.assign(direct, { binding_state: 'verified_continuity', binding_revision: 3, contact_avatar_url: '/qa-contact.jpg' })
      await page.route('**/qa-contact.jpg', route => route.fulfill({ contentType: 'image/jpeg', body: Buffer.from(jpeg, 'base64') }))
      let lineReads = 0
      await page.route('**/line-avatar**', route => {
        lineReads++
        const url = new URL(route.request().url())
        expect(url.pathname).toBe('/api/chats/chat-2/line-avatar')
        expect(Object.fromEntries(url.searchParams)).toEqual({ device_id: device.id, binding_revision: '3' })
        return route.fulfill({ contentType: 'image/jpeg', body: Buffer.from(jpeg, 'base64') })
      })
      for (const i of [0, 1, 2]) {
        const id = `10000000-0000-4000-8000-00000000011${i}`
        qa.history.get(direct.id)!.push({
          ...messages[2], id, message_id: `direct-${i}`, chat_id: direct.id, from_jid: i ? '' : direct.jid,
          from_name: i ? 'Me' : direct.name, is_from_me: i > 0,
          timestamp: new Date(Date.parse(now) + (i + 1) * 5000).toISOString(),
        })
        await page.route(url => url.pathname === `/api/chats/media/${id}`, route => route.fulfill({ contentType: 'audio/wav', body: wav }))
      }

      await page.goto(baseURL + '/dashboard/chats')
      await page.locator('[data-chat-row-id="chat-1"]').click()
      const viewport = page.locator('[data-chat-messages-viewport]')
      const row = (i: number) => viewport.locator(`[data-whatsapp-message-id="group-qa-${i}"]`)
      const side = (i: number) => row(i).locator('[data-sender-avatar="row"]')
      const authors = viewport.locator('[data-chat-author]')
      await expect(authors).toHaveText([ana.from_name, luis.from_name, ana.from_name])
      const styles = await authors.evaluateAll(nodes => nodes.map(node => {
        const { color, fontWeight } = getComputedStyle(node)
        return { color, weight: Number(fontWeight) }
      }))
      expect(styles.every(style => style.weight >= 700)).toBe(true)
      expect(styles[0].color).not.toBe(styles[1].color)
      expect(styles[0].color).toBe(styles[2].color)
      for (const index of [0, 3, 4]) {
        await expect(side(index)).toBeInViewport()
        const avatar = (await side(index).boundingBox())!
        const name = (await row(index).locator('[data-chat-author]').boundingBox())!
        expect(avatar.x + avatar.width).toBeLessThanOrEqual(name.x + 1)
      }
      for (const index of [1, 2]) await expect(side(index)).toHaveCount(0)
      const photo = side(0).locator('img')
      await expect.poll(() => photo.evaluate(img => (img as HTMLImageElement).naturalWidth)).toBeGreaterThan(0)
      const src = (await photo.getAttribute('src'))!
      await expect(side(4).locator('img')).toHaveAttribute('src', src)
      await expect(row(2).locator('[data-sender-avatar="audio"] img')).toHaveAttribute('src', src)
      await expect(side(3).locator('img')).toHaveCount(0)
      expect(await side(3).evaluate(node => !!node.textContent?.trim() || !!node.querySelector('svg'))).toBe(true)

      const controls = row(2).locator('[data-voice-note-player]')
      const player = controls.locator('audio')
      await expect(controls).toBeInViewport()
      await expect(controls.getByRole('button', { name: 'Reproducir nota de voz' })).toBeInViewport()
      await player.evaluate((audio: HTMLAudioElement) => { audio.muted = true })
      await row(2).getByRole('button', { name: 'Reproducir nota de voz' }).click()
      await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.duration)).toBeCloseTo(1)
      await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeGreaterThan(0)
      await player.evaluate((audio: HTMLAudioElement) => audio.pause())
      expect(await viewport.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true)
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true)
      await page.mouse.move(0, 0)
      await page.screenshot({ path: `test-results/chat-group-authors-${width}.png` })

      if (width === 360) await page.getByRole('button', { name: 'Volver a la lista de chats', exact: true }).click()
      await page.locator('[data-chat-row-id="chat-2"]').click()
      await expect(viewport.getByText('Necesito información', { exact: true })).toBeVisible()
      const header = page.getByRole('button', { name: 'Ver detalles de la conversación' })
      await expect(header).toContainText(direct.name)
      await expect(header.locator('img')).toHaveAttribute('src', '/qa-contact.jpg')
      await expect(viewport.getByText(direct.name, { exact: true })).toHaveCount(0)
      await expect(viewport.locator('[data-sender-avatar="row"], [data-chat-author]')).toHaveCount(0)
      const clips = viewport.locator('[data-chat-media="audio"]')
      await expect(clips).toHaveCount(3)
      await expect(clips.first().locator('img')).toHaveAttribute('src', '/qa-contact.jpg')
      await expect(clips.nth(1).locator('img')).toHaveAttribute('src', /^blob:/)
      await expect(clips.last().locator('img')).toHaveAttribute('src', (await clips.nth(1).locator('img').getAttribute('src'))!)
      for (const i of [0, 1, 2]) {
        const avatar = (await clips.nth(i).locator('img').boundingBox())!
        const audio = (await clips.nth(i).locator('[data-voice-note-player]').boundingBox())!
        expect(i === 0 ? audio.x + audio.width <= avatar.x : avatar.x + avatar.width <= audio.x).toBe(true)
      }
      expect(lineReads).toBe(1)
      expect(await viewport.evaluate(node => node.scrollWidth <= node.clientWidth + 1)).toBe(true)
      await page.screenshot({ path: `test-results/chat-individual-${width}.png` })
      expect(requested.sort()).toEqual([avatarPath(ana.from_jid), avatarPath(luis.from_jid)].sort())
      expect(qa.sends).toHaveLength(0)
    })
  })
}

// Extend the browser fixture so only these cases use Chromium's synthetic
// microphone. Keep the executable and launch flags supplied by the QA host.
const voiceTest = test.extend({
  launchOptions: async ({ launchOptions, browserName }, use) => {
    await use(browserName === 'chromium'
      ? { ...launchOptions, args: [...(launchOptions.args || []), '--use-fake-device-for-media-stream'] }
      : launchOptions)
  },
})

async function voiceFixture(page: Page, holdUpload?: Promise<void>) {
  const origin = new URL(baseURL).origin
  await page.route(url => /^https?:$/.test(url.protocol) && url.origin !== origin, route => route.abort())
  const qa = await fixture(page)
  const expires = new Date(Date.now() + 30 * 86400000).toISOString()
  const sessionScope = 'voice-qa-session'
  const uploadedURL = `/api/media/file/${accountID}/uploads/qa-note.ogg`
  const uploads: File[] = []
  await page.route('**/api/me', route => route.fulfill({ json: {
    success: true, accounts: [],
    user: { id: 'advisor-qa', username: 'qa', role: 'admin', is_admin: true, account_id: accountID, account_name: 'Cuenta QA', permissions: ['chats'] },
    session: { account_id: accountID, scope: sessionScope, trusted_device: true, idle_timeout_minutes: 43200,
      server_now: new Date().toISOString(), idle_expires_at: expires, absolute_expires_at: expires },
  } }))
  // Observe native tracks. Neither MediaRecorder nor audio playback is stubbed.
  await page.addInitScript(() => {
    const tracks: MediaStreamTrack[] = []
    Object.defineProperty(window, 'qaVoiceTracks', { value: tracks })
    const capture = navigator.mediaDevices.getUserMedia.bind(navigator.mediaDevices)
    navigator.mediaDevices.getUserMedia = async constraints => {
      const stream = await capture(constraints)
      tracks.push(...stream.getAudioTracks())
      return stream
    }
  })
  const liveTracks = () => page.evaluate(() => (window as Window & { qaVoiceTracks?: MediaStreamTrack[] })
    .qaVoiceTracks?.filter(track => track.readyState === 'live').length)
  await page.route('**/api/media/upload', async route => {
    const request = route.request()
    const headers = request.headers()
    expect(request.method()).toBe('POST')
    expect(headers['x-chat-account-id']).toBe(accountID)
    expect(headers['x-chat-user-id']).toBe('advisor-qa')
    expect(headers['x-chat-session-scope']).toBe(sessionScope)
    const form = await new Response(new Uint8Array(request.postDataBuffer()!), {
      headers: { 'content-type': headers['content-type'] },
    }).formData()
    expect(form.get('folder')).toBe('uploads')
    expect(form.get('audio_ptt')).toBe('true')
    const audio = form.get('file') as File
    expect(audio.type).toMatch(/^audio\/(webm|ogg)/)
    expect(audio.size).toBeGreaterThan(100)
    uploads.push(audio)
    await holdUpload
    await route.fulfill({ json: { success: true, proxy_url: uploadedURL, public_url: uploadedURL,
      filename: 'nota-de-voz.ogg', content_type: 'audio/ogg; codecs=opus', audio_ptt: true,
      media_asset_id: '10000000-0000-4000-8000-000000000801', deduped: false } })
  })
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const panel = page.locator('[data-voice-recorder]')
  const open = async (index: number) => {
    await page.locator(`[data-chat-row-id="chat-${index}"]`).click()
    await expect(button('Ver detalles de la conversación').getByRole('heading', { name: `Contacto QA ${index}`, exact: true })).toBeVisible()
    await expect(button('Grabar audio')).toBeEnabled()
  }
  const checkFit = async () => {
    expect(await panel.evaluate(node => {
      const buttons = Array.from(node.querySelectorAll('button'), button => button.getBoundingClientRect())
      return node.scrollWidth <= node.clientWidth + 1 && document.documentElement.scrollWidth <= window.innerWidth + 1
        && buttons.every(rect => rect.width >= 44 && rect.height >= 44 && rect.left >= 0 && rect.top >= 0
          && rect.right <= window.innerWidth + 1 && rect.bottom <= window.innerHeight + 1)
    })).toBe(true)
  }
  await page.goto(origin + '/dashboard/chats')
  await open(1)
  return { ...qa, button, panel, open, uploads, uploadedURL, liveTracks, checkFit }
}

voiceTest.describe('Voice notes · Chromium', () => {
  voiceTest.skip(({ browserName }) => browserName !== 'chromium' ||
    !['localhost', '127.0.0.1', '[::1]'].includes(new URL(baseURL).hostname), 'Local synthetic media only')
  voiceTest.use({ permissions: ['microphone'], serviceWorkers: 'block', viewport: { width: 1366, height: 850 } })
  voiceTest.setTimeout(60_000)

  voiceTest('records, listens, resumes and sends one quoted voice note on double click, then plays a received clip', async ({ page }) => {
    const qa = await voiceFixture(page)
    await qa.button('Más acciones del mensaje').focus()
    await qa.button('Más acciones del mensaje').click()
    await page.getByRole('menuitem', { name: 'Responder', exact: true }).click()
    await qa.button('Grabar audio').click()
    await expect(qa.panel.getByRole('timer')).toHaveText(/^00:0[2-9]$/)
    await qa.button('Pausar grabación').click()
    await qa.checkFit()
    await qa.button('Escuchar audio').click()
    const preview = qa.panel.locator('audio')
    await expect.poll(() => preview.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeGreaterThan(0)
    await qa.button('Pausar reproducción').click()
    await expect(qa.button('Escuchar audio')).toBeEnabled()
    await qa.button('Reanudar grabación').click()
    await expect(qa.panel).toHaveAttribute('data-voice-recorder', 'recording')
    await expect(preview).not.toHaveAttribute('src')
    await expect(qa.panel.getByRole('timer')).toHaveText(/^00:0[3-9]$/)
    expect(qa.uploads).toHaveLength(0)
    await qa.button('Enviar audio').dblclick()
    await expect.poll(() => qa.sends.length).toBe(1)
    await expect.poll(qa.liveTracks).toBe(0)
    expect(qa.sends[0]).toMatchObject({
      chat_id: 'chat-1', device_id: device.id, to: qa.chats[0].jid, media_type: 'audio', audio_ptt: true,
      media_filename: 'nota-de-voz.ogg', media_url: qa.uploadedURL, body: '',
      quoted_message_id: 'incoming-chat-1', quoted_body: 'Necesito información',
    })
    await expect(qa.button('Ir al mensaje respondido')).toHaveCount(1)
    const file = qa.uploads[0]
    const bytes = Buffer.from(await file.arrayBuffer())
    const duration = await page.evaluate(async str => {
      const source = Uint8Array.from(atob(str), char => char.charCodeAt(0))
      const decoder = new OfflineAudioContext(1, 1, 48000)
      return (await decoder.decodeAudioData(source.buffer)).duration
    }, bytes.toString('base64'))
    expect(duration).toBeGreaterThan(2.2)

    // The local fixture has no transcoder. Feed the actual encoded capture
    // back through the authenticated playback slot of an incoming message.
    const id = '10000000-0000-4000-8000-000000000802'
    qa.history.get('chat-2')!.push({ id, message_id: 'received-note', account_id: accountID,
      chat_id: 'chat-2', device_id: device.id, timestamp: now, is_from_me: false, is_read: true,
      status: 'delivered', body: '', message_type: 'audio', audio_ptt: true, media_mimetype: file.type,
      media_size: bytes.length, media_url: `/api/media/file/${accountID}/uploads/received.webm` })
    await page.route(url => url.pathname === '/api/chats/media/' + id && url.searchParams.get('slot') === 'audio',
      route => route.fulfill({ contentType: file.type, body: bytes }))
    await qa.open(2)
    const controls = page.locator('[data-whatsapp-message-id="received-note"] [data-voice-note-player]')
    const player = controls.locator('audio')
    await expect(controls).toBeInViewport()
    await expect(qa.button('Reproducir nota de voz')).toBeInViewport()
    await player.evaluate((audio: HTMLAudioElement) => { audio.muted = true })
    await qa.button('Reproducir nota de voz').click()
    await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.currentTime)).toBeGreaterThan(0)
    await qa.button('Velocidad de reproducción, 1x').click()
    await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.playbackRate)).toBe(1.5)
    await qa.button('Pausar nota de voz').click()
    await expect.poll(() => player.evaluate((audio: HTMLAudioElement) => audio.paused)).toBe(true)
    expect(qa.uploads).toHaveLength(1)
    expect(qa.sends).toHaveLength(1)
  })

  voiceTest.describe('narrow touch screen', () => {
    voiceTest.use({ hasTouch: true, viewport: { width: 320, height: 700 } })

    voiceTest('keeps all controls in bounds and discards a playable clip without uploading it', async ({ page }) => {
      const qa = await voiceFixture(page)
      await qa.button('Grabar audio').tap()
      await expect(qa.button('Enviar audio')).toBeEnabled()
      await qa.checkFit()
      await qa.button('Pausar grabación').tap()
      await expect(qa.button('Escuchar audio')).toBeEnabled()
      await qa.checkFit()
      await page.screenshot({ path: 'test-results/chat-grabadora-320.png' })
      await qa.button('Descartar audio').tap()
      await expect(qa.button('Grabar audio')).toBeInViewport()
      await expect.poll(qa.liveTracks).toBe(0)
      expect(qa.uploads).toHaveLength(0)
      expect(qa.sends).toHaveLength(0)
    })
  })

  voiceTest('recovers from browser microphone denial and releases the device on Escape', async ({ page, context }) => {
    const origin = new URL(baseURL).origin
    await context.clearPermissions()
    await context.grantPermissions([], { origin })
    const qa = await voiceFixture(page)
    await qa.button('Grabar audio').click()
    await expect(qa.panel.getByRole('alert')).toContainText('micrófono')
    expect(await qa.liveTracks()).toBe(0)
    await context.grantPermissions(['microphone'], { origin })
    await qa.button('Reintentar grabación').click()
    await expect(qa.panel).toHaveAttribute('data-voice-recorder', 'recording')
    await expect.poll(qa.liveTracks).toBe(1)
    await page.keyboard.press('Escape')
    await expect(qa.panel).toHaveCount(0)
    await expect.poll(qa.liveTracks).toBe(0)
    expect(qa.uploads).toHaveLength(0)
    expect(qa.sends).toHaveLength(0)
  })

  voiceTest('switching conversations stops an unfinished recording and never restores or sends it', async ({ page }) => {
    const qa = await voiceFixture(page)
    await qa.button('Grabar audio').click()
    await expect(qa.button('Enviar audio')).toBeEnabled()
    await expect.poll(qa.liveTracks).toBe(1)
    await qa.open(2)
    await expect.poll(qa.liveTracks).toBe(0)
    await qa.open(1)
    await expect(qa.panel).toHaveCount(0)
    expect(qa.uploads).toHaveLength(0)
    expect(qa.sends).toHaveLength(0)
  })

  voiceTest('switching during upload preserves the explicitly confirmed recipient and session', async ({ page }) => {
    let release!: () => void
    const gate = new Promise<void>(resolve => { release = resolve })
    const qa = await voiceFixture(page, gate)
    await qa.button('Grabar audio').click()
    await expect(qa.button('Enviar audio')).toBeEnabled()
    await qa.button('Enviar audio').click()
    try {
      await expect.poll(() => qa.uploads.length).toBe(1)
      await qa.open(2)
      expect(qa.sends).toHaveLength(0)
    } finally { release() }
    await expect.poll(() => qa.sends.length).toBe(1)
    expect(qa.sends[0]).toMatchObject({ chat_id: 'chat-1', to: qa.chats[0].jid, device_id: device.id, audio_ptt: true })
    await expect(page.locator('[data-chat-messages-viewport] audio')).toHaveCount(0)
    await expect.poll(qa.liveTracks).toBe(0)
  })
})

test.describe('Respuestas rápidas en adjuntos', () => {
  test.skip(!['localhost', '127.0.0.1', '[::1]'].includes(new URL(baseURL).hostname), 'Solo con frontend local')
  test.use({ serviceWorkers: 'block' })
  const text = 'La charla comienza a las seis.'
  const invitation = {
    id: '10000000-0000-4000-8000-000000000002', shortcut: 'invitacion', title: 'Horario',
    body: text, updated_at: now, attachments: [], items: [{ id: '40000000-0000-4000-8000-000000000004', type: 'text', text }],
  }
  const onlyMedia = {
    ...sampleReply, id: '10000000-0000-4000-8000-000000000003', shortcut: 'soloimagen', title: 'Solo imagen',
    body: '', attachments: [{ ...sampleReply.attachments[0], caption: '' }], items: [sampleReply.items[1]],
  }
  type AgentScenario = 'suggest' | 'available' | 'excluded' | 'unavailable' | 'conflict'
  async function openAttachmentChat(page: Page, fromEvent: boolean, scenario?: AgentScenario) {
    const qa = await fixture(page, { failFirstImage: false, firstChatId: scenario ? '40000000-0000-4000-8000-000000000011' : undefined })
    const contact = { id: 'contact-a', account_id: accountID, name: qa.chats[0].name, phone: '', whatsapp_username: 'invitada_qa' }
    const chat = Object.assign(qa.chats[0], { kind: 'direct', binding_state: 'verified_continuity', contact_id: contact.id })
    const event = { id: 'event-a', name: 'Evento QA', color: '#0891B2', status: 'active', updated_at: now, total_participants: 1 }
    const participant = { id: 'participant-a', event_id: event.id, contact_id: contact.id, name: contact.name,
      stage_id: 'stage-a', stage_name: 'Invitados', membership_state: 'active', status: 'invited', created_at: now }
    const uploads: string[] = []
    const actions: string[] = []
    const reads: string[] = []
    const agent = {
      id: chat.id, bot_id: '40000000-0000-4000-8000-000000000012', publication_id: '40000000-0000-4000-8000-000000000013',
      suggestions:false,
      suggestion: undefined as undefined|{id:string;text:string;editable:boolean;regenerate:boolean;expires_at:string},
      agent_name: 'Agente QA', phone: chat.jid.split('@')[0], version: 'a'.repeat(64),
      state: scenario === 'excluded' ? 'excluded' : 'automatic', processing: false,
    }
    await page.route('**/*', async route => {
      const request = route.request()
      const url = new URL(request.url())
      if (url.origin !== new URL(baseURL).origin) return route.abort()
      const ok = (data: object) => route.fulfill({ json: { success: true, ...data } })
      const path = url.pathname
      if (scenario && path.startsWith('/api/ai-bots/')) {
        expect(request.headers()['x-requested-with']).toBe('Clarin-Bots-' + accountID + '-advisor-qa')
        if (path === '/api/ai-bots/conversation') {
          expect(request.method()).toBe('GET')
          expect(url.searchParams.get('chat_id')).toBe(chat.id)
          reads.push(agent.version)
          return ok({ account_id: accountID, conversation: scenario === 'unavailable' ? null : agent })
        }
        if(scenario==='suggest'&&path==='/api/ai-bots/'+agent.bot_id+'/conversations/'+chat.id+'/suggestion'){
          const id=agent.suggestion!.id
          expect(request.postDataJSON()).toEqual({id,action:'approve',confirmed:true,publication_id:agent.publication_id,version:agent.version,text:'Nos vemos el sábado.'})
          actions.push('approve')
          agent.suggestion=undefined
          return ok({success:true,account_id:accountID,chat_id:chat.id,id,publication_id:agent.publication_id})
        }
        expect(path).toBe('/api/ai-bots/' + agent.bot_id + '/conversations/' + chat.id)
        expect(request.method()).toBe('POST')
        const body = request.postDataJSON()
        actions.push(body.action)
        expect(body).toEqual({
          publication_id: agent.publication_id, version: agent.version, confirmed: true,
          action: scenario==='suggest'?'suggest': agent.state === 'automatic' ? 'takeover' : 'resume',
        })
        agent.version = (actions.length === 1 ? 'b' : 'c').repeat(64)
        if (scenario === 'conflict') return route.fulfill({ status: 409, json: { success: false, error: 'Conflicto de versión' } })
        agent.state = body.action === 'takeover' ? 'paused' : 'automatic'
        if(body.action==='suggest'){
          agent.suggestions=true
          agent.suggestion={id:'40000000-0000-4000-8000-000000000014',text:'¿Te interesa el taller?',expires_at:new Date(Date.now()+290000).toISOString(),editable:true,regenerate:true}
        }
        return ok({ account_id: accountID, publication_id: agent.publication_id })
      }
      if (path === '/api/me') return ok({ accounts: [], user: {
        id: 'advisor-qa', username: 'qa', account_id: accountID, account_name: 'Cuenta QA', is_admin: true, role: 'admin', permissions: ['*'],
      } })
      if (path === '/api/events/event-a') return ok({ event })
      if (path === '/api/events/event-a/participants/paginated') return ok({
        stages: [{ id: 'stage-a', name: participant.stage_name, color: event.color, position: 1, total_count: 1, participants: [participant], has_more: false }],
        unassigned: { total_count: 0, participants: [], has_more: false }, all_tags: [],
      })
      if (path === '/api/events/event-a/participants') return ok({ participants: [participant], total: 1 })
      if (path === '/api/events/event-a/participants/participant-a') return ok({ participant })
      if (path === '/api/contact-profiles/contact-a') return ok({ contact, capabilities: { can_view: true }, observation_count: 0 })
      if (path === '/api/contact-profiles/contact-a/observations') return ok({ observations: [], total: 0 })
      if (path === '/api/chats/resolve-whatsapp') {
        expect(url.searchParams.get('contact_id')).toBe(contact.id)
        return ok({ mode: 'open_direct', devices: [{ ...device, existing_chat: chat }] })
      }
      if (path === '/api/quick-replies') {
        const replies = [invitation, sampleReply, onlyMedia].filter(reply => reply.shortcut.startsWith(url.searchParams.get('query') || ''))
        return ok({ quick_replies: replies, total: replies.length, has_more: false, next_cursor: '' })
      }
      if (path === '/api/media/upload') {
        expect(request.headers()['x-chat-account-id']).toBe(accountID)
        const form = await new Response(new Uint8Array(request.postDataBuffer()!), {
          headers: { 'content-type': request.headers()['content-type'] },
        }).formData()
        const photo = form.get('file') as File
        expect(photo.type).toMatch(/^image\//)
        uploads.push(photo.name)
        return ok({ proxy_url: '/api/media/file/' + accountID + '/uploads/' + photo.name, filename: photo.name })
      }
      return route.fallback()
    })
    if (fromEvent) {
      await page.goto(baseURL + '/dashboard/events/event-a')
      await page.getByText(participant.name, { exact: true }).first().click()
      await page.getByRole('button', { name: 'Enviar mensaje a ' + participant.name }).click()
    } else {
      await page.goto(baseURL + '/dashboard/chats')
      await page.getByRole('button', { name: 'Conversación con ' + chat.name, exact: true }).click()
    }
    return { chat, sends: qa.sends, uploads, actions, reads }
  }

  test.describe('modo de atención', () => {
    const draft = 'Ya confirmé el horario, te cuento en un momento.'
    async function openMode(page: Page, fromEvent: boolean, scenario: AgentScenario) {
      const qa = await openAttachmentChat(page, fromEvent, scenario)
      const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…', exact: true })
      await composer.fill(draft)
      const menu = page.getByRole('menu', { name: 'Modo de respuesta' })
      const control = (mode: string) => page.getByRole('button', { name: 'Modo de respuesta: ' + mode, exact: true })
      const manual = menu.getByRole('menuitemradio', { name: 'Mi respuesta' })
      const automatic = menu.getByRole('menuitemradio', { name: 'Agente IA' })
      const checkDraft = async () => {
        await expect(composer).toBeInViewport()
        await expect(composer).toHaveText(draft)
        expect(qa.sends).toEqual([])
        expect(qa.uploads).toEqual([])
      }
      return { ...qa, menu, manual, automatic, control, checkDraft }
    }

    for (const width of [1440, 375]) test.describe(width + ' px', () => {
      const touch = width === 375
      test.use({ hasTouch: touch, viewport: { width, height: 812 } })
      for (const fromEvent of [false, true]) test((fromEvent ? 'Eventos' : 'Chats') + ' edita la sugerencia sin sustituir el borrador', async ({page})=>{
        const {menu,control,actions,checkDraft}=await openMode(page,fromEvent,'suggest')
        await control('Agente IA').click()
        await menu.getByRole('menuitemradio',{name:'Sugerencia'}).click()
        await expect(control('Sugerencia')).toBeVisible()
        const edit=page.getByRole('button',{name:'Editar sugerencia'})
        await expect(edit).toBeInViewport()
        await checkDraft()
        const info = page.getByText('Revisa las sugerencias antes de enviarlas.', { exact: true })
        const notice = await info.isVisible() ? await info.boundingBox() : null
        const actionsBox = await edit.boundingBox()
        if (notice && actionsBox) expect(notice.y + notice.height).toBeLessThanOrEqual(actionsBox.y)
        await edit.click()
        await page.getByRole('textbox',{name:'Editar respuesta sugerida'}).fill('Nos vemos el sábado.')
        expect(actions).toEqual(['suggest'])
        await page.getByRole('button',{name:'Enviar edición'}).click()
        await expect.poll(()=>actions).toEqual(['suggest','approve'])
        await expect(edit).toHaveCount(0)
        await expect(control('Sugerencia')).toBeVisible()
        await checkDraft()
      })
      for (const fromEvent of [false, true]) test((fromEvent ? 'Eventos' : 'Chats') + ' alterna solo el chat activo sin enviar el borrador', async ({ page }) => {
        const { menu, manual, automatic, actions, reads, control, checkDraft } = await openMode(page, fromEvent, 'available')
        const choose = async (item: Locator) => {
          await expect(item).toBeInViewport({ ratio: 0.99 })
          if (touch) await item.tap()
          else await item.click()
        }
        await choose(control('Agente IA'))
        await expect(automatic).toHaveAttribute('aria-checked', 'true')
        await expect(manual).toHaveAttribute('aria-checked', 'false')
        if (!touch) {
          await page.keyboard.press('Escape')
          await expect(menu).toBeHidden()
          await checkDraft()
          await choose(control('Agente IA'))
        }
        expect(actions).toEqual([])
        await choose(manual)
        await expect(menu).toBeHidden()
        await expect.poll(() => reads.at(-1)).toBe('b'.repeat(64))
        expect(actions).toEqual(['takeover'])
        await checkDraft()
        if (touch) await choose(control('Mi respuesta'))
        else await control('Mi respuesta').press('ArrowDown')
        await expect(manual).toHaveAttribute('aria-checked', 'true')
        await expect(automatic).toHaveAttribute('aria-checked', 'false')
        if (touch) await choose(automatic)
        else {
          await manual.press('ArrowDown')
          await expect(automatic).toBeFocused()
          await page.keyboard.press('Enter')
        }
        await expect(menu).toBeHidden()
        await expect.poll(() => reads.at(-1)).toBe('c'.repeat(64))
        await expect(control('Agente IA')).toBeInViewport()
        if (!touch) await expect(control('Agente IA')).toBeFocused()
        expect(actions).toEqual(['takeover', 'resume'])
        await checkDraft()
      })
    })

    test('sin agente en la línea se conserva la escritura manual', async ({ page }) => {
      const { reads, actions, checkDraft } = await openMode(page, false, 'unavailable')
      await expect.poll(() => reads.length).toBeGreaterThan(0)
      await expect(page.getByRole('button', { name: /^Modo de respuesta:/ })).toHaveCount(0)
      await checkDraft()
      expect(actions).toEqual([])
    })

    test('Eventos no permite reanudar un número excluido', async ({ page }) => {
      const { actions, control, automatic, manual, checkDraft } = await openMode(page, true, 'excluded')
      await control('Mi respuesta').click()
      await expect(manual).toHaveAttribute('aria-checked', 'true')
      await expect(automatic).toHaveAttribute('aria-disabled', 'true')
      await page.keyboard.press('Escape')
      await checkDraft()
      expect(actions).toEqual([])
    })

    test('un conflicto de versión vuelve a consultar el chat sin repetir la orden', async ({ page }) => {
      const { reads, actions, control, manual, checkDraft } = await openMode(page, false, 'conflict')
      await control('Agente IA').click()
      await manual.click()
      await expect(page.getByText('La conversación cambió. Revisa su estado.', { exact: true })).toBeVisible()
      await expect.poll(() => reads.at(-1)).toBe('b'.repeat(64))
      await expect(control('Agente IA')).toBeInViewport()
      await checkDraft()
      expect(actions).toEqual(['takeover'])
    })
  })

  for (const fromEvent of [true, false]) test('el ratón resalta y selecciona adjuntos con borrador en ' + (fromEvent ? 'Eventos' : 'Chats'), async ({ page }) => {
    await page.setViewportSize({ width: 1893, height: 972 })
    const { sends, uploads } = await openAttachmentChat(page, fromEvent)
    const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…', exact: true })
    await composer.fill('Hola, ya está listo.\n\nTe comparto el horario de la próxima charla.\n\nSaludos.')
    const trigger = page.getByRole('button', { name: 'Adjuntar archivo', exact: true })
    const menu = page.getByRole('menu', { name: 'Opciones de adjuntos' })
    const labels = ['Fotos, videos y audio', 'Documento', 'Contacto']
    const option = (index: number) => menu.getByRole('menuitem', { name: labels[index], exact: true })
    for (let index = 0; index < labels.length; index++) {
      await trigger.click()
      const item = option(index)
      await item.hover()
      await expect.poll(() => item.evaluate(el => {
        const box = el.getBoundingClientRect()
        return el.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2)) &&
          el.matches(':hover') && getComputedStyle(el).backgroundColor !== 'rgba(0, 0, 0, 0)'
      })).toBe(true)
      if (index === 2) {
        await item.click()
        const picker = page.getByRole('dialog', { name: 'Enviar Contacto', exact: true })
        await expect(picker).toBeVisible()
        await picker.getByRole('button', { name: 'Cerrar selector de contactos' }).click()
        await expect(picker).toHaveCount(0)
        await expect(composer).toContainText('Te comparto el horario')
      } else {
        const [chooser] = await Promise.all([page.waitForEvent('filechooser'), item.click()])
        const accept = await chooser.element().getAttribute('accept')
        expect(accept).toContain(index === 0 ? 'video/*' : '.pdf')
        await chooser.setFiles([])
        await expect(composer).toContainText('Te comparto el horario')
      }
      await expect(menu).toHaveCount(0)
    }
    await trigger.click()
    await option(0).press('ArrowDown')
    await expect(option(1)).toBeFocused()
    await page.keyboard.press('ArrowUp')
    await expect(option(0)).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(trigger).toBeFocused()
    expect(sends).toHaveLength(0)
    expect(uploads).toHaveLength(0)
  })

  async function prepare(page: Page, fromEvent: boolean, count = 1) {
    const { chat, sends, uploads } = await openAttachmentChat(page, fromEvent)
    await page.getByRole('button', { name: 'Adjuntar archivo', exact: true }).click()
    const [chooser] = await Promise.all([
      page.waitForEvent('filechooser'),
      page.getByRole('menuitem', { name: 'Fotos, videos y audio' }).click(),
    ])
    const bytes = await page.evaluate(() => {
      const canvas = document.createElement('canvas')
      canvas.getContext('2d')!.fillRect(0, 0, 300, 150)
      return canvas.toDataURL().split(',')[1]
    })
    await chooser.setFiles(Array.from({ length: count }, (_, i) => ({
      name: 'afiche-' + i + '.png', mimeType: 'image/png', buffer: Buffer.from(bytes, 'base64'),
    })))
    const draft = page.getByRole('dialog', { name: 'Preparar adjuntos' })
    const caption = draft.getByRole('textbox', { name: /Agregar pie de foto/ })
    const preview = draft.getByRole('img', { name: 'Vista previa del adjunto' })
    await expect(preview).toBeVisible()
    return { draft, caption, preview, chat, sends, uploads }
  }

  for (const width of [1440, 375]) test.describe('Evento a ' + width + ' px', () => {
    test.use({ hasTouch: width === 375 })
    test('seleccionar y editar antes de enviar', async ({ page }) => {
      await page.setViewportSize({ width, height: 812 })
      const { draft, caption, preview, chat, sends, uploads } = await prepare(page, true)
      const photo = await preview.getAttribute('src')
      await caption.fill('/')
      const option = page.getByRole('option', { name: /invitacion/ })
      await expect(option).toBeInViewport({ ratio: 0.99 })
      if (width === 375) await option.tap()
      else {
        await caption.press('ArrowDown')
        await expect(option).toHaveAttribute('aria-selected', 'true')
        await caption.press('Enter')
      }
      await expect(option).toBeHidden()
      await expect(caption).toHaveText(text)
      await expect(preview).toHaveAttribute('src', photo!)
      await expect(caption).toBeFocused()
      expect(await caption.evaluate(el => {
        const selection = window.getSelection()
        if (!selection?.rangeCount || !selection.isCollapsed || !el.contains(selection.focusNode)) return -1
        const prefix = selection.getRangeAt(0).cloneRange()
        prefix.setStart(el, 0)
        return prefix.toString().length
      })).toBe(text.length)
      await page.keyboard.insertText(' ¡Te esperamos!')
      const final = text + ' ¡Te esperamos!'
      await expect(caption).toHaveText(final)
      expect(sends).toEqual([])
      expect(uploads).toEqual([])
      await draft.getByRole('button', { name: 'Enviar adjunto' }).click()
      await expect.poll(() => sends.length).toBe(1)
      expect(uploads).toHaveLength(1)
      expect(sends[0]).toMatchObject({
        chat_id: chat.id, device_id: device.id, to: chat.jid, body: final, media_type: 'image', media_filename: uploads[0],
      })
      await expect(draft).toBeHidden()
    })
  })

  test('Evento, Enter nunca envía al buscar un atajo sin resultados o sin texto', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 768 })
    const { draft, caption, preview, uploads, sends } = await prepare(page, true)
    const picker = page.getByRole('dialog', { name: 'Respuestas rápidas' })
    for (const shortcut of ['inexistente', 'soloimagen']) {
      const prefix = 'Tu invitación /' + shortcut
      await caption.fill(prefix)
      await expect(picker.getByText('No hay respuestas con texto')).toBeVisible()
      await expect(picker.getByRole('option')).toHaveCount(0)
      await caption.press('Enter')
      await expect(caption).toHaveText(prefix)
      await expect(preview).toBeVisible()
      await caption.press('Escape')
      await expect(picker).toBeHidden()
      await expect(caption).toBeFocused()
    }
    await caption.fill('Tu invitación /inv')
    await page.getByRole('option', { name: /invitacion/ }).click()
    await expect(caption).toHaveText('Tu invitación ' + text)
    await draft.getByRole('button', { name: 'Cancelar adjunto' }).click()
    await expect(draft).toBeHidden()
    expect(sends).toEqual([])
    expect(uploads).toEqual([])
  })

  test('Chats, cancelar el selector y editar únicamente la foto activa', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 768 })
    const { draft, caption, uploads, sends } = await prepare(page, false, 2)
    await caption.fill('Texto de la primera foto')
    await draft.getByRole('button', { name: 'Foto siguiente' }).click()
    await caption.fill('Invitación /bien')
    const option = page.getByRole('option', { name: /bienvenida/ })
    await expect(option).toBeVisible()
    await caption.press('Escape')
    await expect(option).toBeHidden()
    await expect(caption).toHaveText('Invitación /bien')
    await caption.fill('Invitación /')
    await option.click()
    await expect(caption).toHaveText(/Invitación Hola[\s\S]*Tu reserva está lista[\s\S]*Gracias/)
    await expect(draft.getByRole('button', { name: 'Enviar 2 fotos' })).toBeVisible()
    await draft.getByRole('button', { name: 'Foto anterior' }).click()
    await expect(caption).toHaveText('Texto de la primera foto')
    await draft.getByRole('button', { name: 'Cancelar adjunto' }).click()
    await expect(draft).toBeHidden()
    await expect(page.getByRole('button', { name: 'Enviar respuesta rápida preparada' })).toBeHidden()
    expect(sends).toEqual([])
    expect(uploads).toEqual([])
  })
})
