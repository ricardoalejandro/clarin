import { expect, test, type WebSocketRoute } from '@playwright/test'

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
