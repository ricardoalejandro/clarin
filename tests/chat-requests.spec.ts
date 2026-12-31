import { expect, test, type Locator, type Page, type WebSocketRoute } from '@playwright/test'

// No real sessions, participant records, notifications, or WhatsApp requests.
const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const id = (n: number) => '41000000-0000-4000-8000-' + String(n).padStart(12, '0')
const account = id(1), user = id(2), scope = 'qa-request-browser'
const now = '2030-12-31T12:00:00.000Z'

async function fixture(page: Page, cloud = false, count = 2, multipleLines = false) {
  const writes: string[] = [], errors: string[] = [], mismatches: string[] = []
  const provider = cloud ? 'whatsapp_cloud_api' : 'whatsapp_web'
  const line = { id: id(3), account_id: account, name: 'Propáfono', status: 'connected', provider, runtime_capabilities: {} }
  const second = { ...line, id: id(88), name: 'Otra línea' }
  const lines = multipleLines ? [line, second] : [line]
  const contact = { id: id(4), account_id: account, name: 'Elena Prado', jid: '15550100001@s.whatsapp.net', phone: '15550100001', structured_tags: [], extra_phones: [], custom_field_values: [] }
  const chat = { id: id(5), account_id: account, contact_id: contact.id, name: contact.name, jid: contact.jid, device_id: line.id,
    unread_count: 0, needs_reply: true, waiting_since: now, state_version: 1, last_message: 'Nos vemos el sábado', last_message_at: now }
  const other = { ...chat, id: id(6), contact_id: id(7), name: 'Otra consulta', jid: '15550100002@s.whatsapp.net' }
  const conversations = Array.from({ length: count / 2 }, (_, index) => index === 0 ? chat : {
    ...chat, id: id(100 + index), name: 'Participante ' + (2 * index + 1), contact_id: id(200 + index),
  })
  const submitted = Array.from({ length: count }, (_, index) => {
    const lineChat = conversations[Math.floor(index / 2)]
    return {
      id: id(10 + index), chat_id: lineChat.id, chat_name: lineChat.name, device_id: line.id, device_name: line.name, provider, bot_id: id(80),
      agent_name: 'Asistente QA', group_id: id(300 + Math.floor(index / 2)), activity_name: 'Conócete a ti mismo', session_label: 'Sábado 18 de enero · 18:30',
      state: 'pending', kind: 'registration', role: index % 2 ? 'companion' : 'primary', revision: 1, updated_at: now, notice: 'delivered',
      fields: { full_name: ['Elena Prado', 'Lucas Prado'][index] || 'Participante ' + (index + 1), participation_date: '2031-01-18', email: 'elena@example.invalid' },
    }
  })
  const session = () => ({
    account_id: account, scope, trusted_device: true, idle_timeout_minutes: 180, server_now: new Date().toISOString(),
    idle_expires_at: new Date(Date.now() + 10_800_000).toISOString(), absolute_expires_at: new Date(Date.now() + 86_400_000).toISOString(),
  })

  page.on('pageerror', error => errors.push(error.message))
  await page.route(url => /^https?:$/.test(url.protocol) && url.origin !== new URL(base).origin, route => route.abort())
  const sockets: WebSocketRoute[] = []
  let reads = 0
  await page.routeWebSocket('**/ws**', ws => {
    sockets.push(ws)
    ws.onMessage(() => undefined)
  })
  await page.route('**/api/**', route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname
    const ok = (body: object) => route.fulfill({ json: { success: true, ...body } })
    const respond = (data: object) => ok({ account_id: account, user_id: user, data })
    const waiting = submitted.filter(item => item.state === 'pending')
    const counts: Record<string, number> = {}
    for (const item of waiting) counts[item.chat_id] = (counts[item.chat_id] || 0) + 1
    const pending = waiting.length
    if (path === '/api/me') return ok({ accounts: [], session: session(),
      user: { id: user, username: 'qa', display_name: 'Equipo QA', role: 'admin', is_admin: true, account_id: account,
        account_name: 'Cuenta QA', permissions: ['chats', 'contacts'] } })
    if (path === '/api/auth/activity') return ok({ session: session() })
    if (path === '/api/devices') return ok({ devices: lines })
    if (path === '/api/chat-api/channels') return ok({ channels: lines })
    if (path === '/api/chat-api/templates') return ok({ templates: [] })
    if (path === '/api/chats' || path === '/api/chat-api/chats') {
      if (url.searchParams.get('device_ids') === second.id) return ok({ chats: [], total: 0, next_cursor: '' })
      const rows = url.searchParams.get('requests_only') === 'true' ? conversations.filter(item => counts[item.id]) : [...conversations, other]
      return ok({ chats: rows, total: rows.length, next_cursor: '' })
    }
    if (path.includes('/requests')) {
      const headers = request.headers()
      if (headers['x-chat-account-id'] !== account || headers['x-chat-user-id'] !== user || headers['x-chat-session-scope'] !== scope) mismatches.push(path)
      if (path.endsWith('/summary')) {
        if (url.searchParams.get('provider') !== provider) mismatches.push(path)
        if (url.searchParams.get('device_ids') === second.id) return respond({ counts: {}, chats: 0, people: 0 })
        return respond({ counts, chats: Object.keys(counts).length, people: pending })
      }
      if (path.endsWith('/filters')) return respond([{ kind: 'device', label: line.name, value: line.id }])
      if (path.endsWith('/review')) {
        writes.push(path)
        const item = submitted.find(row => path === `/api/chats/${row.chat_id}/requests/${row.id}/review`)
        const body = request.postDataJSON()
        if (!item || item.state !== 'pending' || item.revision !== body.expected_revision || !body.operation_id) return route.fulfill({ status: 409 })
        Object.assign(item, { state: 'reviewed', revision: item.revision + 1, reviewed_at: now, reviewer: 'Equipo QA' })
        return respond({ row: item, pending: counts[item.chat_id] - 1, replayed: false })
      }
      reads++
      const state = url.searchParams.get('state')
      const rows = submitted.filter(row => (!state || state === 'all' || row.state === state) &&
        (path === '/api/chats/requests' || path === `/api/chats/${row.chat_id}/requests`))
      const limit = Number(url.searchParams.get('limit') || 40)
      const cursor = url.searchParams.get('cursor')
      const start = cursor ? rows.findIndex(row => row.id === cursor) + 1 : 0
      const batch = rows.slice(start, start + limit)
      const next = start + limit < rows.length ? batch[batch.length - 1].id : undefined
      return respond({ rows: batch, total: rows.length, chats: new Set(rows.map(row => row.chat_id)).size, pending, next })
    }
    if (/\/(?:send|attention|handoff|takeover|resume|pause)$/.test(path)) writes.push(path)
    if (path.endsWith('/' + chat.id)) return ok({ chat, contact, device: line, opportunities: [], leads_enabled: false })
    if (path.endsWith('/' + contact.id)) return ok({ contact })
    if (path.endsWith('/messages')) return ok({ messages: [], total: 0, has_more: false })
    if (path.includes('/notifications')) return ok({ notifications: [], unread_count: 0, total: 0 })
    return ok({ contacts: [], tags: [], tasks: [], observations: [], settings: {}, pipelines: [], stages: [], stickers: [], quick_replies: [] })
  })
  await page.context().addCookies([{ name: 'auth-token', value: 'synthetic-requests', url: base, httpOnly: true, sameSite: 'Lax' }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'synthetic-requests')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:auth_refreshed_at', String(Date.now()))
  })
  await page.goto(base + (cloud ? '/dashboard/chat-api' : '/dashboard/chats'))
  await page.addStyleTag({ content: 'nextjs-portal { display: none !important }' })
  return { sockets, reads: () => reads, submitted, writes, errors, mismatches, reset: () => {
    for (const item of submitted) Object.assign(item, { state: 'pending', reviewed_at: undefined, reviewer: undefined })
  } }
}

test.use({ serviceWorkers: 'block' })

for (const width of [320, 375, 768, 1024, 1280, 1440]) {
  test.describe(`Revisión de solicitudes • ${width}px`, () => {
    const touch = width < 800
    test.use({ viewport: { width, height: width < 375 ? 670 : 870 }, hasTouch: touch })
    test('abre, filtra y revisa a cada persona sin atender el chat', async ({ page }) => {
      const activate = async (control: Locator) => {
        if (touch) return control.tap()
        await control.focus()
        await control.press('Enter')
      }
      const qa = await fixture(page)
      const open = page.getByRole('button', { name: 'Bandeja de solicitudes' })
      const filter = page.getByRole('button', { name: 'Solicitudes · 1 chat por revisar' })
      await expect(filter).toBeVisible({ timeout: 15_000 })
      await expect(page.getByTitle('2 solicitudes por revisar')).toBeVisible()
      await activate(filter)
      await expect(filter).toHaveAttribute('aria-pressed', 'true')
      await expect(page.getByRole('button', { name: /Conversación con Otra consulta/ })).toHaveCount(0)
      await expect(page.getByTitle('2 solicitudes por revisar')).toBeVisible()
      await activate(open)
      const dialog = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
      const controls = dialog.getByRole('button', { name: 'Filtros de solicitudes' })
      await expect(dialog).toContainText('2 personas · 1 conversación')
      await expect(dialog.getByRole('button', { name: 'Cerrar solicitudes' })).toBeFocused()
      await activate(controls)
      await expect(dialog.getByRole('combobox', { name: 'Línea' })).toBeEnabled()
      await page.keyboard.press('Escape')
      await expect(controls).toBeFocused()
      await expect(controls).toHaveAttribute('aria-expanded', 'false')
      await activate(dialog.getByRole('button', { name: 'Ver datos de Elena Prado' }))
      await expect(dialog.getByText('elena@example.invalid')).toBeVisible()
      expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1)
      expect(qa.writes).toHaveLength(0)
      await page.screenshot({ animations: 'disabled', path: test.info().outputPath('solicitudes.png') })
      await activate(dialog.getByRole('button', { name: /Marcar revisada.*Elena/ }))
      await expect(dialog).toContainText('1 persona · 1 conversación')
      if (!touch) await expect(dialog.getByRole('button', { name: 'Ver datos de Lucas Prado' })).toBeFocused()
      await page.keyboard.press('Escape')
      await expect(dialog).toHaveCount(0)
      await expect(page.getByTitle('1 solicitud por revisar')).toBeVisible()
      if (!touch) await expect(open).toBeFocused()
      if (width === 1280) await page.reload()
      await activate(open)
      await expect(dialog).toContainText('1 persona · 1 conversación')
      await activate(dialog.getByRole('button', { name: /Abrir chat de Elena/ }))
      await expect(dialog).toHaveCount(0)
      await activate(page.getByRole('button', { name: 'Ver detalles de la conversación' }))
      const panel = page.getByRole('region', { name: 'Solicitudes del chat' })
      await expect(panel.getByText('Revisada', { exact: true })).toBeVisible()
      await expect(panel.getByText('Acompañante')).toBeVisible()
      await activate(panel.getByRole('button', { name: /Marcar revisada.*Lucas/ }))
      await expect(panel.getByText('Revisada', { exact: true })).toHaveCount(2)
      await activate(panel.getByRole('button', { name: 'Abrir bandeja' }))
      await expect(dialog.getByText('Todo revisado')).toBeVisible()
      await activate(dialog.getByRole('button', { name: 'Revisadas', exact: true }))
      await expect(dialog).toContainText('2 personas · 1 conversación')
      expect(qa.writes).toEqual([10, 11].map(n => `/api/chats/${id(5)}/requests/${id(n)}/review`))
      expect(qa.mismatches).toEqual([])
      expect(qa.errors).toEqual([])
    })
  })
}


for (const width of [320, 1280]) {
  test(`Chat API • ${width}px • llega a la línea correcta y revisa desde el chat`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 })
    const qa = await fixture(page, true)
    const scope = page.locator('[data-cloud-inbox]')
    const filter = scope.getByRole('button', { name: 'Solicitudes · 1 chat por revisar' })
    await expect(filter).toBeVisible({ timeout: 15_000 })
    await filter.click()
    await expect(scope.locator('[data-cloud-row]')).toHaveCount(1)
    await expect(scope.getByTitle('2 solicitudes por revisar')).toBeVisible()
    await scope.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
    const inbox = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
    await inbox.getByRole('button', { name: /Abrir chat de Elena/ }).first().click()
    await expect(inbox).toHaveCount(0)
    await scope.getByRole('button', { name: 'Solicitudes de este chat' }).click()
    const panel = page.getByRole('dialog', { name: 'Solicitudes del chat' })
    await expect(panel).toContainText('2 por revisar')
    expect(qa.writes).toHaveLength(0)
    await panel.getByRole('button', { name: /Marcar revisada.*Lucas/ }).click()
    await expect(panel).toContainText('1 por revisar')
    await panel.getByRole('button', { name: 'Cerrar solicitudes' }).click()
    expect(await scope.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
    await page.screenshot({ animations: 'disabled', path: test.info().outputPath('linea-api.png') })
    expect(qa.writes).toEqual([`/api/chats/${id(5)}/requests/${id(11)}/review`])
    expect(qa.mismatches).toEqual([])
    expect(qa.errors).toEqual([])
  })
}


// Capture starts at the browser's click, after Playwright actionability checks.
// End after the requested DOM state plus two animation frames. This includes
// React, mock transport, revalidation and any notification debounce.
async function timedAction(page: Page, button: Locator, expected: number) {
  type Probe = Window & { requestTiming?: Promise<number> }
  await page.evaluate(rows => {
    const browser = window as Probe
    browser.requestTiming = new Promise<number>(resolve => {
      document.addEventListener('click', () => {
        const start = performance.now()
        const observer = new MutationObserver(() => {
          const list = document.querySelector('[data-chat-requests] [aria-label="Solicitudes por participante"]')
          if (list?.children.length !== rows) return
          if (rows === 39 && !document.querySelector('[title="1 solicitud por revisar"]')) return
          observer.disconnect()
          requestAnimationFrame(() => requestAnimationFrame(() => resolve(performance.now() - start)))
        })
        observer.observe(document.body, { childList: true, subtree: true, attributes: true })
      }, { capture: true, once: true })
    })
  }, expected)
  await button.click()
  return page.evaluate(async () => {
    const browser = window as Probe
    const time = await browser.requestTiming
    delete browser.requestTiming
    return time ?? 0
  })
}

test('bandeja de 40 personas en 20 chats mantiene los contadores al revisar', async ({ page }) => {
  const measure = process.env.CLARIN_BENCH_CHAT_REQUESTS === '1'
  if (measure) test.setTimeout(120_000)
  await page.setViewportSize({ width: 1280, height: 870 })
  const qa = await fixture(page, false, 40)
  const opening: number[] = [], reviewing: number[] = []
  const dialog = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
  for (let index = 0; index < (measure ? 11 : 1); index++) {
    if (index > 0) { qa.reset(); await page.reload() }
    await expect(page.getByRole('button', { name: 'Solicitudes · 20 chats por revisar' })).toBeVisible({ timeout: 15_000 })
    await page.evaluate(() => document.fonts.ready)
    const load = await timedAction(page, page.getByRole('button', { name: 'Bandeja de solicitudes' }), 40)
    await expect(dialog).toContainText('40 personas · 20 conversaciones')
    const review = await timedAction(page, dialog.getByRole('button', { name: /Marcar revisada.*Elena/ }), 39)
    await expect(dialog).toContainText('39 personas · 20 conversaciones')
    await expect(dialog.getByText('Lucas Prado', { exact: true })).toBeVisible()
    expect(qa.writes).toHaveLength(index + 1)
    if (index > 0) { opening.push(Math.round(load)); reviewing.push(Math.round(review)) }
  }
  if (measure) console.log('request-browser-ms', JSON.stringify({ opening, reviewing }))
  expect(qa.errors).toEqual([])
  expect(qa.mismatches).toEqual([])
})


for (const cloud of [false, true]) {
  test(`${cloud ? 'API' : 'QR'} • ajusta el filtro de línea solo al abrir otro chat desde la bandeja`, async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 870 })
    const qa = await fixture(page, cloud, 2, true)
    const selector = page.getByRole('combobox', { name: 'Filtrar por línea' })
    await expect(page.getByTitle('2 solicitudes por revisar')).toBeVisible({ timeout: 15_000 })
    if (cloud) await selector.selectOption(id(88))
    else {
      await page.getByRole('button', { name: 'Todas las líneas' }).click()
      await page.getByRole('option', { name: 'Otra línea' }).click()
      await page.keyboard.press('Escape')
      await expect(page.getByRole('button', { name: 'Otra línea' })).toBeVisible()
    }
    await expect(page.getByTitle('2 solicitudes por revisar')).toHaveCount(0)
    await page.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
    const inbox = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
    await expect(inbox).toContainText('2 personas · 1 conversación')
    await inbox.getByRole('button', { name: /Abrir chat de Elena/ }).first().click()
    await expect(inbox).toHaveCount(0)
    if (cloud) {
      await expect(selector).toHaveValue(id(3))
      await expect(page.getByRole('button', { name: 'Solicitudes de este chat' })).toBeVisible()
    } else {
      await expect(page.getByRole('button', { name: 'Propáfono' })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Ver detalles de la conversación' })).toBeVisible()
    }
    await expect(page.getByTitle('2 solicitudes por revisar')).toBeVisible()
    expect(qa.writes).toHaveLength(0)
    expect(qa.mismatches).toEqual([])
    expect(qa.errors).toEqual([])
  })
}

for (const cloud of [false, true]) {
  test((cloud ? 'API' : 'QR') + ' • recupera el segundo bloque y conserva las últimas personas tras revisar', async ({ page }) => {
    await page.setViewportSize({ width: cloud ? 375 : 1360, height: 800 })
    const qa = await fixture(page, cloud, 130)
    const changes: string[] = []
    let first = true
    await page.route('**/api/chats/requests?*', route => {
      const params = new URL(route.request().url()).searchParams
      const cursor = params.get('cursor')
      if (cursor) {
        changes.push(cursor)
        if (first) {
          first = false
          return route.fulfill({ status: 503, json: { success: false } })
        }
      }
      return route.fallback()
    })
    await page.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
    const dialog = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
    const list = dialog.getByRole('listitem')
    const more = dialog.getByRole('button', { name: 'Ver más solicitudes' })
    await expect(dialog).toContainText('130 personas · 65 conversaciones')
    await expect(list).toHaveCount(40)
    await more.click()
    await dialog.getByRole('button', { name: 'Reintentar' }).click()
    await expect(list).toHaveCount(80)
    expect(changes).toEqual([id(49), id(49)])
    await more.click()
    await expect(list).toHaveCount(120)
    await more.click()
    await expect(list).toHaveCount(130)
    await expect(more).toHaveCount(0)
    await dialog.getByRole('button', { name: /Marcar revisada.*Participante 129$/ }).click()
    await expect(dialog).toContainText('129 personas · 65 conversaciones')
    await expect(list).toHaveCount(129)
    await expect(dialog.getByRole('button', { name: 'Ver datos de Participante 130' })).toBeVisible()
    await expect(dialog.getByRole('button', { name: 'Ver datos de Participante 129', exact: true })).toHaveCount(0)
    expect(qa.errors).toEqual([])
    expect(qa.mismatches).toEqual([])
    expect(qa.writes).toHaveLength(1)
  })
}

test('QR • ante un cambio de correo, solo se revisa la versión que el operador ha comprobado', async ({ page }) => {
  const qa = await fixture(page)
  const edits: { expected_revision: number; operation_id: string }[] = []
  await page.route('**/api/chats/*/requests/*/review', route => {
    edits.push(route.request().postDataJSON())
    if (edits.length === 1) {
      Object.assign(qa.submitted[0], { revision: 2, kind: 'change' })
      qa.submitted[0].fields.email = 'corregido@example.invalid'
    }
    if (edits.length === 2) return route.fulfill({ status: 503, json: { success: false } })
    return route.fallback()
  })
  await page.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
  const review = dialog.getByRole('button', { name: /Marcar revisada.*Elena/ })
  await dialog.getByRole('button', { name: 'Ver datos de Elena Prado' }).click()
  await expect(dialog.getByText('elena@example.invalid')).toBeVisible()
  await review.click()
  await expect(dialog.getByRole('alert')).toContainText('La solicitud cambió')
  await expect(dialog.getByText('corregido@example.invalid')).toBeVisible()
  await expect(dialog.getByText('elena@example.invalid')).toHaveCount(0)
  await review.click()
  await expect(dialog.getByRole('alert')).toContainText('No pudimos actualizar')
  await review.click()
  await expect(dialog).toContainText('1 persona · 1 conversación')
  expect(edits.map(change => change.expected_revision)).toEqual([1, 2, 2])
  expect(edits[0].operation_id).not.toEqual(edits[1].operation_id)
  expect(edits[1].operation_id).toEqual(edits[2].operation_id)
  expect(qa.errors).toEqual([])
  expect(qa.mismatches).toEqual([])
  expect(qa.writes.every(path => path.endsWith('/review'))).toBe(true)
})

test('API • retira las fichas al perder acceso y muestra los avisos que faltan antes de revisar', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 710 })
  const qa = await fixture(page, true)
  qa.submitted[0].notice = 'failed'
  qa.submitted[1].notice = 'uncertain'
  qa.submitted[1].fields.full_name = 'Luna ' + 'Apellido'.repeat(13)
  qa.submitted[1].fields.email = 'larguisimo'.repeat(6) + '@example.invalid'
  await page.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
  const dialog = page.getByRole('dialog', { name: 'Bandeja de solicitudes' })
  await expect(dialog.getByText('No se pudo enviar el aviso de recepción.')).toBeVisible()
  await expect(dialog.getByText('Aviso de recepción sin confirmar.')).toBeVisible()
  await dialog.getByRole('button', { name: /Ver datos de Luna/ }).click()
  await expect(dialog.getByText(qa.submitted[1].fields.email)).toBeVisible()
  expect(await dialog.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  await page.route('**/api/chats/**', route => route.fulfill({ status: 403, json: { success: false } }))
  await page.evaluate(() => window.dispatchEvent(new Event('online')))
  await expect(dialog.getByRole('alert')).toContainText('Cambió la sesión')
  await expect(dialog.getByText(qa.submitted[1].fields.email)).toHaveCount(0)
  await expect(dialog.getByRole('listitem')).toHaveCount(0)
  expect(qa.errors).toEqual([])
  expect(qa.writes).toEqual([])
})

test('QR • dos pestañas con la misma ficha pendiente no confunden al acompañante con el titular', async ({ page, context }) => {
  const second = await context.newPage()
  const one = await fixture(page)
  const two = await fixture(second)
  for (const tab of [page, second]) {
    await tab.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
    await expect(tab.getByRole('dialog')).toContainText('2 personas · 1 conversación')
  }
  const primary = page.getByRole('dialog')
  const stale = second.getByRole('dialog')
  await primary.getByRole('button', { name: /Marcar revisada.*Elena/ }).click()
  await expect(primary).toContainText('1 persona · 1 conversación')
  // The second tab missed the socket message. Its stale write reaches a
  // server which already committed the first operator's review.
  Object.assign(two.submitted[0], one.submitted[0])
  await stale.getByRole('button', { name: /Marcar revisada.*Elena/ }).click()
  await expect(stale.getByRole('alert')).toContainText('La solicitud cambió')
  await expect(stale).toContainText('1 persona · 1 conversación')
  await expect(stale.getByRole('button', { name: /Marcar revisada.*Lucas/ })).toBeEnabled()
  await stale.getByRole('button', { name: 'Revisadas', exact: true }).click()
  await expect(stale.getByRole('listitem')).toHaveCount(1)
  await expect(stale.getByRole('listitem')).toContainText('Elena Prado')
  await expect(stale.getByRole('button', { name: /Marcar revisada/ })).toHaveCount(0)
  expect(one.writes).toHaveLength(1)
  expect(two.writes).toEqual(one.writes)
  expect(one.writes[0]).toMatch(/\/review$/)
  expect([...one.errors, ...two.errors, ...one.mismatches, ...two.mismatches]).toEqual([])
})

for (const cloud of [false, true]) {
  test(`${cloud ? 'API' : 'QR'} • la bandeja recupera una revisión perdida al reconectar`, async ({ page, browser }) => {
    const primary = await fixture(page, cloud)
    // A separate browser context keeps the first operator's clock running
    // while the second one is disconnected, even on a busy test machine.
    const other = await browser.newPage({ serviceWorkers: 'block' })
    try {
      const started = new Date('2030-12-31T12:00:00.000Z')
      await other.clock.install({ time: started })
      const observer = await fixture(other, cloud)
      for (const tab of [page, other]) {
        await expect(tab.getByTitle('2 solicitudes por revisar')).toBeVisible()
        await tab.getByRole('button', { name: 'Bandeja de solicitudes' }).click()
        await expect(tab.getByRole('dialog')).toContainText('2 personas · 1 conversación')
      }
      const operator = page.getByRole('dialog')
      const inbox = other.getByRole('dialog')
      await expect.poll(() => observer.sockets.length).toBeGreaterThan(0)
      const socket = observer.sockets.at(-1)!
      const signal = (accountId: string) => JSON.stringify({
        type: 'chat_requests_changed', account_id: account,
        data: { account_id: accountId, chat_id: id(5), device_id: id(3) },
      })
      await operator.getByRole('button', { name: /Marcar revisada.*Elena/ }).click()
      await expect(operator).toContainText('1 persona · 1 conversación')
      Object.assign(observer.submitted[0], primary.submitted[0])
      await other.clock.pauseAt(new Date(started.getTime() + 120_000))
      const before = observer.reads()
      socket.send(signal(id(999)))
      await other.clock.runFor(300)
      expect(observer.reads()).toBe(before)
      await expect(inbox).toContainText('2 personas · 1 conversación')
      for (let n = 0; n < 16; n++) socket.send(signal(account))
      await other.clock.resume()
      await expect(inbox).toContainText('1 persona · 1 conversación')
      await expect(inbox.getByRole('button', { name: /Marcar revisada.*Lucas/ })).toBeEnabled()
      await expect(other.getByTitle('1 solicitud por revisar')).toBeVisible()
      expect(observer.reads()).toBeLessThanOrEqual(before + 3)

      await other.clock.pauseAt(new Date(started.getTime() + 240_000))
      const connections = observer.sockets.length
      const previous = observer.reads()
      await socket.close({ code: 1001, reason: 'Reconexión de prueba' })
      await other.clock.runFor(300)
      await expect.poll(() => observer.reads()).toBeGreaterThan(previous)
      await operator.getByRole('button', { name: /Marcar revisada.*Lucas/ }).click()
      await expect(operator.getByRole('heading', { name: 'Todo revisado' })).toBeVisible()
      Object.assign(observer.submitted[1], primary.submitted[1])
      expect(observer.sockets).toHaveLength(connections)
      await other.clock.runFor(1200)
      await other.clock.resume()
      await expect.poll(() => observer.sockets.length).toBeGreaterThan(connections)
      await expect(inbox.getByRole('heading', { name: 'Todo revisado' })).toBeVisible()
      await expect(other.getByTitle('1 solicitud por revisar')).toHaveCount(0)
      await inbox.getByRole('button', { name: 'Revisadas', exact: true }).click()
      await expect(inbox.getByRole('listitem')).toHaveCount(2)
      expect(primary.writes).toHaveLength(2)
      expect(observer.writes).toEqual([])
      expect([...primary.errors, ...observer.errors, ...primary.mismatches, ...observer.mismatches]).toEqual([])
    } finally {
      await other.close()
    }
  })
}
