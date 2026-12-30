import { expect, test, type Page, type WebSocketRoute } from '@playwright/test'

const origin = new URL(process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011').origin
test.skip(!['localhost', '127.0.0.1', '[::1]'].includes(new URL(origin).hostname), 'Local frontend only')
test.use({ serviceWorkers: 'block', storageState: { cookies: [], origins: [{ origin, localStorage: [
  { name: 'token', value: 'cookie-session' },
  { name: 'clarin:auth_scope', value: 'active:qa-current-session' },
  { name: 'clarin:auth_refreshed_at', value: String(Date.now()) },
] }] } })
test.setTimeout(90_000)

for (const mode of ['strict', 'audit_only'] as const) {
  test(`Event rules and participant count without reload (${mode})`, async ({ page }, testInfo) => {
    const automatic = mode === 'strict'
    await page.setViewportSize(automatic ? { width: 1440, height: 900 } : { width: 375, height: 812 })
    const event = {
      id: 'event-a', name: 'Cursos QA', status: 'active', color: '#0891B2',
      updated_at: '2026-10-12T12:00:00Z', has_membership_rules: true, rule_revision: 1,
    }
    const participant = {
      id: 'participant-a', contact_id: 'contact-a', name: 'Participante QA', event_id: event.id,
      stage_id: 'stage-a', status: 'invited', membership_state: 'active', created_at: event.updated_at,
    }
    const rules = { policy_mode: mode, event_status: event.status, has_rules: true }
    const impact = { ...rules, rule_revision: 1, applied: false, created: 1, activated: 0, deactivated: 0, unchanged: 0, fingerprint: 'preview-a' }
    const writes: unknown[] = []
    let participants: typeof participant[] = []
    let socket: WebSocketRoute | undefined
    let navigations = 0
    await page.routeWebSocket(url => url.host !== new URL(origin).host || !url.pathname.startsWith('/_next/'), connection => {
      if (new URL(connection.url()).pathname !== '/ws') return connection.close()
      socket = connection
    })
    await page.route('**/*', route => {
      const request = route.request()
      const url = new URL(request.url())
      if (url.origin !== origin) return route.abort('blockedbyclient')
      if (request.isNavigationRequest()) navigations++
      const path = url.pathname
      if (!path.startsWith('/api/')) return route.continue()
      const ok = (data: object) => route.fulfill({ headers: { 'X-Clarin-Response': '1' }, json: { success: true, ...data } })
      if (path === '/api/me') return ok({ user: {
        id: 'qa-user', username: 'qa', account_id: 'qa-account', account_name: 'Cuenta QA',
        is_admin: true, role: 'admin', permissions: ['*'],
      } })
      if (path === '/api/settings/lead-policy') return ok({ policy: {
        account_id: 'qa-account', leads_enabled: true, lead_automation_enabled: true, leads_policy_version: 1,
      } })
      if (path === '/api/events/event-a') return ok({ event: { ...event, total_participants: participants.length } })
      if (path === '/api/events/event-a/participants/paginated') return ok({
        stages: [{ id: 'stage-a', name: 'Inicial', color: '#0891B2', position: 1, total_count: participants.length, participants, has_more: false }],
        unassigned: { total_count: 0, participants: [], has_more: false }, all_tags: [],
      })
      if (path === '/api/events/event-a/participants') return ok({ participants, total: participants.length })
      if (path === '/api/events/event-a/tags/preview') return ok({ impact })
      if (path === '/api/events/event-a/tags') {
        if (request.method() === 'PUT') {
          writes.push(request.postDataJSON())
          event.rule_revision++
          if (automatic) participants = [participant]
          return ok({ impact: { ...impact, rule_revision: event.rule_revision, applied: automatic, created: participants.length } })
        }
        return ok({ ...rules, rule_revision: event.rule_revision, formula_mode: writes.length ? 'AND' : 'OR',
          tag_formula_type: 'simple', tags: [{ id: 'tag-a', name: 'Tarde', color: '#0891B2' }] })
      }
      return ok({ devices: [], tags: [], settings: {}, notifications: [], contacts: [], items: [], unread_count: 0 })
    })

    await page.goto(origin + '/dashboard/events/' + event.id)
    const count = page.getByRole('status', { name: 'Participantes del evento' })
    await expect(count).toHaveText('0', { timeout: 30_000 })
    await page.getByRole('button', { name: 'Configurar', exact: true }).click()
    await page.getByRole('tab', { name: 'Reglas' }).click()
    const state = page.getByText(automatic ? 'Inscripción automática activa' : 'Modo auditoría', { exact: true })
    await expect(state).toBeInViewport({ ratio: 1 })
    await testInfo.attach('reglas-' + mode, { body: await page.screenshot(), contentType: 'image/png' })
    await page.getByRole('button', { name: 'Todas (AND)', exact: true }).click()
    await page.getByRole('button', { name: 'Revisar impacto' }).click()
    const dialog = page.getByRole('alertdialog', { name: 'Impacto de las reglas' })
    await expect(dialog.getByText('1', { exact: true })).toBeVisible()
    await expect(dialog).toContainText(automatic ? 'Al confirmar se actualizarán' : 'Simulación en modo auditoría')
    expect(writes).toHaveLength(0)
    await dialog.getByRole('button', { name: automatic ? 'Aplicar reglas' : 'Guardar reglas' }).click()
    await expect(page.getByText(automatic ? /Altas 1 · Reactivaciones 0 · Bajas 0/ : /En modo auditoría no se realizaron altas/)).toBeVisible()
    expect(writes).toEqual([expect.objectContaining({ expected_rule_revision: 1, preview_fingerprint: 'preview-a', formula_mode: 'AND', include_tag_ids: ['tag-a'] })])
    await page.getByText('Cerrar', { exact: true }).click()
    await expect(count).toHaveText(automatic ? '1' : '0')

    if (automatic) {
      await expect.poll(() => Boolean(socket)).toBe(true)
      for (const active of [false, true]) {
        participants = active ? [participant] : []
        socket!.send(JSON.stringify({ event: 'event_participant_update', data: {
          event_id: event.id, action: 'tag_sync_reconcile', added: Number(active), removed: Number(!active),
        } }))
        await expect(count).toHaveText(active ? '1' : '0')
      }
    }
    expect(navigations).toBe(1)
  })
}

for (const width of [1600, 375]) test.describe('Observaciones largas en Eventos a ' + width + ' px', () => {
  test.use({ hasTouch: width === 375, viewport: { width, height: 812 } })

  async function openList(page: Page) {
    const date = '2026-10-12T12:00:00Z'
    const event = { id: 'event-list', name: 'Jornada QA', status: 'active', color: '#0891B2', updated_at: date }
    const participants = ['Nota individual', 'Varias notas', 'Nota corta'].map((name, i) => ({
      id: 'participant-' + i, name, contact_id: 'contact-' + i, event_id: event.id, stage_id: 'stage-a',
      stage_name: 'Inicial', status: 'invited', membership_state: 'active', created_at: date,
    }))
    const text = 'Consulta sobre el horario. '.repeat(42) + 'https://example.invalid/' + 'a'.repeat(230) + ' Fin del registro.'
    const histories = [[text], ['Respondió.', text, 'Primera consulta.'], [
      'Confirmó.', 'Llamada', 'Seguimiento', 'Sin respuesta', 'Correo', 'Inscripción', 'Contacto inicial de enero',
    ]]
    const observations = Object.fromEntries(participants.map((p, i) => [p.id, histories[i].map((notes, j) => ({
      id: p.id + '-obs-' + j, type: 'note', contact_id: p.contact_id, notes, created_at: date, created_by_name: 'QA',
    }))]))
    const writes: string[] = []
    const additions: unknown[] = []
    const historyReads: string[] = []
    await page.routeWebSocket('**/*', ws => ws.onMessage(() => undefined))
    await page.route('**/*', route => {
      const request = route.request()
      const { origin: host, pathname } = new URL(request.url())
      if (host !== origin) return route.abort('blockedbyclient')
      if (!pathname.startsWith('/api/')) return route.continue()
      const ok = (data: object) => route.fulfill({ headers: { 'X-Clarin-Response': '1' }, json: { success: true, ...data } })
      if (pathname === '/api/me') return ok({ accounts: [], user: {
        id: 'qa-user', username: 'qa', account_id: 'qa-account', account_name: 'Cuenta QA',
        is_admin: true, role: 'admin', permissions: ['*'],
      } })
      if (pathname === '/api/events/event-list/participants/observations/batch') {
        const { participant_ids: ids, limit }: { participant_ids: string[]; limit: number } = request.postDataJSON()
        return ok({ observations: Object.fromEntries(ids.map(id => [id, observations[id].slice(0, limit)])) })
      }
      if (request.method() === 'GET' && pathname === '/api/interactions') {
        const params = new URL(request.url()).searchParams
        const id = params.get('participant_id') || ''
        historyReads.push(id)
        const offset = Number(params.get('offset') || 0)
        const limit = Number(params.get('limit') || 50)
        return ok({ interactions: observations[id].slice(offset, offset + limit) })
      }
      if (request.method() !== 'GET' && /^\/api\/(events|interactions|contacts)\b/.test(pathname)) writes.push(pathname)
      if (pathname === '/api/interactions' && request.method() === 'POST') {
        const body = request.postDataJSON()
        const entries = observations[body.participant_id]
        if (!entries) return route.fulfill({ status: 404, json: { success: false } })
        additions.push(body)
        const interaction = { ...body, id: 'added-' + additions.length, created_by_name: 'QA', created_at: date }
        entries.unshift(interaction)
        return ok({ interaction })
      }
      if (pathname === '/api/events/event-list') return ok({ event: { ...event, total_participants: participants.length } })
      if (pathname === '/api/events/event-list/participants/paginated') return ok({
        stages: [{ id: 'stage-a', name: 'Inicial', color: event.color, position: 1, total_count: participants.length, participants, has_more: false }],
        unassigned: { total_count: 0, participants: [], has_more: false }, all_tags: [],
      })
      if (pathname === '/api/events/event-list/participants') return ok({ participants, total: participants.length })
      return ok({ devices: [], tags: [], settings: {}, notifications: [], contacts: [], items: [], unread_count: 0 })
    })

    await page.goto(origin + '/dashboard/events/event-list')
    await page.getByRole('button', { name: 'Vista de lista', exact: true }).click()
    const row = (i: number) => page.locator('[data-index]').filter({ has: page.getByText(participants[i].name, { exact: true }) })
    const toggle = (i: number) => row(i).getByRole('button', { name: /^Ver (más|menos)$/ })
    const history = page.getByRole('dialog', { name: 'Historial de Observaciones' })
    return { row, toggle, history, text, writes, additions, historyReads }
  }

  test('expande solo una nota y mantiene compacto el resto de la lista y accesible el historial', async ({ page }) => {
    const { row, toggle, history, text, writes, historyReads } = await openList(page)
    await expect(toggle(0)).toHaveAttribute('aria-expanded', 'false')
    await expect(toggle(1)).toHaveAttribute('aria-expanded', 'false')
    await expect(row(2)).toContainText('Confirmó.')
    await expect(toggle(2)).toHaveCount(0)
    const id = await toggle(0).getAttribute('aria-controls')
    expect(id).toBeTruthy()
    const note = row(0).locator('[id="' + id + '"]')
    const lineCount = () => note.evaluate(el => el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight))
    await expect(note).toHaveText(text)
    expect(await lineCount()).toBeLessThanOrEqual(2.1)
    if (width === 375) await toggle(0).tap()
    else await toggle(0).press('Enter')
    await expect(toggle(0)).toHaveAccessibleName('Ver menos')
    await expect(toggle(0)).toHaveAttribute('aria-expanded', 'true')
    await expect.poll(lineCount).toBeGreaterThan(3)
    await expect.poll(() => note.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
    await expect.poll(() => note.evaluate(el => el.scrollHeight - el.clientHeight)).toBeLessThanOrEqual(1)
    await expect.poll(async () => (await row(1).boundingBox())!.y - (await row(0).boundingBox())!.y - (await row(0).boundingBox())!.height).toBeGreaterThanOrEqual(-1)
    await expect(toggle(1)).toHaveAttribute('aria-expanded', 'false')
    await expect(history).toHaveCount(0)
    await expect(page.locator('[data-operational-window-shell]:visible')).toHaveCount(0)
    await toggle(0).click()
    await expect(toggle(0)).toHaveAccessibleName('Ver más')
    await expect.poll(lineCount).toBeLessThanOrEqual(2.1)
    expect(historyReads).toEqual([])
    await row(1).getByText('Ver 3 observaciones', { exact: true }).click()
    await expect(history).toBeVisible()
    await expect(history).toContainText(text)
    await expect(history).toContainText('Primera consulta.')
    await history.getByRole('button', { name: 'Cerrar observaciones' }).click()
    await expect(history).toHaveCount(0)
    expect(historyReads).toEqual(['participant-1'])
    await row(2).getByRole('button', { name: 'Ver 5 observaciones' }).click()
    await expect(history).toContainText('7 registros')
    await expect(history).toContainText('Contacto inicial de enero')
    await expect(history).not.toContainText('Primera consulta.')
    expect(historyReads).toEqual(['participant-1', 'participant-2'])
    await history.getByRole('button', { name: 'Cerrar observaciones' }).click()
    expect(writes).toEqual([])
  })

  if (width === 375) test('el teclado y el giro del móvil no dejan Agregar fuera de alcance', async ({ page }) => {
    const { row, history, additions } = await openList(page)
    await row(1).getByRole('button', { name: 'Ver 3 observaciones' }).tap()
    await history.getByRole('button', { name: 'Nueva observación' }).tap()
    await history.getByRole('button', { name: 'Nota', exact: true }).tap()
    await history.getByRole('button', { name: 'Formato', exact: true }).tap()
    const notes = '*Próxima reunión*\n' + 'Coordinar la próxima fecha. '.repeat(30)
    await history.getByRole('textbox').fill(notes)
    await page.setViewportSize({ width: 568, height: 320 })
    const add = history.getByRole('button', { name: 'Agregar', exact: true })
    await add.scrollIntoViewIfNeeded()
    await expect(add).toBeInViewport({ ratio: 0.95 })
    await add.tap()
    await expect(history.getByRole('textbox')).toHaveValue('')
    expect(additions).toHaveLength(1)
    expect(additions[0]).toMatchObject({ notes: notes.trim(), formatted: true })
  })

  test('el formato explícito distingue dos notas idénticas en la fila y en el historial sin recargar', async ({ page }) => {
    const { row, history, writes, additions } = await openList(page)
    await row(1).getByRole('button', { name: 'Ver 3 observaciones' }).click()
    await history.getByRole('button', { name: 'Nueva observación' }).click()
    await history.getByRole('button', { name: 'Nota', exact: true }).click()
    const editor = history.getByRole('textbox')
    const format = history.getByRole('button', { name: 'Formato', exact: true })
    const bold = history.getByRole('button', { name: 'Negrita' })
    const preview = history.getByText('Vista previa', { exact: true })
    const add = history.getByRole('button', { name: 'Agregar', exact: true })
    const literal = '*palabra*'
    const expected = {
      event_id: 'event-list', participant_id: 'participant-1', contact_id: 'contact-1', type: 'note', notes: literal,
    }
    await expect(format).toHaveAttribute('aria-pressed', 'false')
    await editor.fill(literal)
    await expect(bold).toHaveCount(0)
    await expect(preview).toHaveCount(0)
    await add.click()
    await expect(editor).toHaveValue('')
    expect(additions).toEqual([expected])
    await expect(history.getByText(literal, { exact: true })).toBeVisible()
    await expect(history.locator('strong')).toHaveCount(0)

    await format.click()
    await expect(format).toHaveAttribute('aria-pressed', 'true')
    await editor.fill('palabra')
    await editor.selectText()
    await bold.click()
    await expect(editor).toHaveValue(literal)
    await expect(preview).toBeVisible()
    await expect(history.locator('strong')).toHaveText('palabra')
    await add.click()
    await expect(editor).toHaveValue('')
    await expect(format).toHaveAttribute('aria-pressed', 'false')
    await expect(preview).toHaveCount(0)
    expect(additions).toEqual([expected, { ...expected, formatted: true }])
    await expect(history.locator('p strong')).toHaveText('palabra')
    await expect(history.getByText(literal, { exact: true })).toBeVisible()
    await history.getByRole('button', { name: 'Cerrar observaciones' }).click()
    await expect(history).toHaveCount(0)
    await expect(row(1).locator('p strong')).toHaveText('palabra')
    await expect(row(1).getByText(literal, { exact: true })).toBeVisible()
    await expect(row(1).getByRole('button', { name: 'Ver 5 observaciones' })).toBeVisible()
    expect(writes).toEqual(['/api/interactions', '/api/interactions'])
  })
})
