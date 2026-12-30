import { test, expect, type Locator, type Page } from '@playwright/test'
import { blankProfile, starterProfiles, type Snapshot } from '../frontend/src/components/bots/botStudio'
import type { QualityCase } from '../frontend/src/components/bots/trialQuality'

// Only fictitious conversations. Intercept the complete API, including model calls.
test.use({ serviceWorkers: 'block' })
test.setTimeout(90_000)
const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const account = 'case-qa'
const user = 'admin-qa'
const bot = '12345678-1234-4123-8123-123456789012'
const form = '/api/ai-bots/' + bot
const question = '¿Necesito un asesor para inscribirme?'
const edited = '¿Tengo que hablar con alguien para inscribirme al taller?'
const get = (parent: Page | Locator, name: string) => parent.getByRole('button', { name, exact: true })

async function fixture(page: Page, rows: QualityCase[] = []) {
  const snapshot: Snapshot = {
    account_id: account, model: 'gpt-6.1-terra', encryption_ready: true, account_limit: 1000, trial_limit: 1000, max_bots: 20,
    state: {
      configured: true, key_revision: 1, requests: 0, trials: 0, lines: [],
      bots: [{
        id: bot, revision: 1, tested: false, publication: null,
        profile: { ...blankProfile, ...starterProfiles[0].profile, name: 'Luna · Talleres', knowledge: 'Inscripciones por correo.' },
        usage: { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null },
      }],
    },
  }
  const writes: string[] = []
  const errors: string[] = []
  let comparisons = 0
  let reads = 0
  let interrupt = false
  page.on('pageerror', e => errors.push(e.message))
  await page.routeWebSocket('**/*', socket => socket.onMessage(() => {}))
  await page.route('**/*', async route => {
    const req = route.request()
    const { pathname: path, origin } = new URL(req.url())
    if (!path.startsWith('/api/')) return origin === new URL(base).origin ? route.continue() : route.abort()
    const method = req.method()
    const result = (body: object) => route.fulfill({ json: { success: true, ...body } })
    if (path === '/api/me') return result({
      user: { id: user, account_id: account, account_name: 'Prueba', username: 'agente_qa', display_name: 'Ana', role: 'admin',
        is_admin: true, subscription_active: true, subscription_status: 'active', permissions: ['chats', 'bots'] },
      accounts: [{ account_id: account, account_name: 'Prueba', role: 'admin', is_default: true }],
    })
    if (path === '/api/notifications') return result({ notifications: [], unread_count: 0 })
    if (path === '/api/settings/lead-policy') return result({ policy: { account_id: account, leads_enabled: true, lead_automation_enabled: false, leads_policy_version: 1 } })
    if (!path.startsWith('/api/ai-bots')) {
      if (method !== 'GET' && /messages|whatsapp|send/.test(path)) errors.push(path)
      return result({})
    }
    expect(req.headers()['x-requested-with']).toBe('Clarin-Bots-' + account + '-' + user)
    if (path === '/api/ai-bots' && method === 'GET') return result(snapshot)
    if (path.startsWith(form + '/quality-cases')) {
      if (method === 'GET') reads++
      else if (method === 'POST') {
        const input = req.postDataJSON()
        expect(input).toEqual({ question: edited, expected: 'answer' })
        rows.unshift({ id: 'synthetic-case', ...input })
        writes.push('add')
        if (interrupt) {
          interrupt = false
          return route.fulfill({ status: 200, contentType: 'text/html', body: '<p>Acceso temporal</p>' })
        }
      } else if (method === 'DELETE') {
        expect(path).toBe(form + '/quality-cases/' + rows[0].id)
        writes.push('delete')
        rows.shift()
      }
      return result({ account_id: account, bot_id: bot, cases: rows, limit: 30 })
    }
    if (path === form + '/test') {
      const body = req.postDataJSON()
      snapshot.state.requests++
      snapshot.state.trials++
      if (body.quality_case) {
        writes.push('compare')
        expect(body).toEqual({ revision: 1, key_revision: 1, publication_id: null, question: edited, history: [], quality_case: true })
        if (++comparisons === 1) return result({ local: false, outcome: 'clarify', reply: { text: '¿En qué sede te interesa?', handoff: false } })
        return result({ local: false, outcome: 'answer', reply: { text: 'Puedes inscribirte por correo.', handoff: false } })
      }
      if (body.question === question) {
        writes.push('trial')
        expect(body).toEqual({ revision: 1, key_revision: 1, publication_id: null, question, history: [] })
        // Recreate a misclassified question so the operator can save the desired outcome.
        return result({ local: false, outcome: 'offer', knowledge_version: 'v1', confirmation_token: 'synthetic-consent',
          reply: { text: '¿Quieres hablar con alguien?', awaiting_confirmation: true, handoff: false } })
      }
      writes.push('confirm')
      expect(body).toEqual({ revision: 1, key_revision: 1, publication_id: null, question: 'Sí, confirmo.', history: [],
        confirmation_token: 'synthetic-consent', knowledge_version: 'v1', awaiting_confirmation: true })
      return result({ outcome: 'accepted', local: false, knowledge_version: 'v1', reply: { text: 'Te responderán en unos minutos.', handoff_reason: 'accepted', handoff: true } })
    }
    errors.push(path)
    return route.abort()
  })
  await page.context().addCookies([{ name: 'auth-token', value: 'synthetic-trial-session', url: base, sameSite: 'Lax', httpOnly: true }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'synthetic-trial-session')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:pwa-install-dismissed-until', String(Date.now() + 86400000))
  })
  async function load() {
    await page.goto(base + '/dashboard/bots', { waitUntil: 'domcontentloaded' })
    await expect(page.getByLabel('Nombre del agente')).toBeVisible({ timeout: 30000 })
    const tab = get(page.getByRole('navigation', { name: 'Configurar agente' }), 'Prueba')
    if (await tab.isVisible()) await tab.click()
    await expect(get(page, 'Casos de prueba')).toBeVisible()
  }
  await load()
  return { load, writes, state: snapshot.state, reads: () => reads, interrupt: () => { interrupt = true }, check: () => expect(errors).toEqual([]) }
}

async function layout(page: Page, scope: Locator, label: string) {
  await page.evaluate(() => document.fonts.ready)
  const geometry = await scope.evaluate(el => {
    const rect = el.getBoundingClientRect()
    const body = el.querySelector<HTMLElement>('[data-admin-dialog-scroll-owner]') || el
    return {
      fits: rect.left >= -1 && rect.top >= -1 && rect.right <= innerWidth + 1 && rect.bottom <= innerHeight + 1,
      overflow: body.scrollWidth - body.clientWidth,
      reachable: [...el.querySelectorAll('button')].every(b => b.offsetWidth >= 44 && b.offsetHeight >= 44),
    }
  })
  expect(geometry.fits).toBe(true)
  expect(geometry.reachable).toBe(true)
  expect(geometry.overflow).toBeLessThanOrEqual(1)
  const dir = process.env.CLARIN_BOTS_CAPTURE_DIR
  if (dir) await page.screenshot({ path: dir + '/casos-' + label + '-' + page.viewportSize()?.width + '.png', animations: 'disabled' })
}

for (const width of [320, 375, 768, 1024, 1280, 1440]) test.describe('Casos a ' + width + ' px', () => {
  test.use({
    viewport: { width, height: width === 320 ? 640 : 900 }, hasTouch: width <= 375,
    contextOptions: { reducedMotion: width <= 375 ? 'reduce' : 'no-preference' },
  })

  test('una prueba aislada compara la intención y conserva la conversación anterior', async ({ page }) => {
    const app = await fixture(page)
    const trial = page.getByRole('region', { name: 'Prueba privada' })
    const chat = trial.getByRole('textbox', { name: 'Pregunta de prueba' })
    const send = get(trial, 'Enviar prueba a OpenAI')
    await chat.fill(question)
    await send.click()
    await expect(trial.getByText('Ofrece atención humana')).toBeVisible()
    await chat.fill('Sí, confirmo.')
    await layout(page, trial, 'interpretacion')
    expect(app.reads()).toBe(0)
    const saveFromTrial = get(trial, 'Guardar caso')
    if (width < 768) await saveFromTrial.click()
    else {
      await saveFromTrial.focus()
      await page.keyboard.press('Enter')
    }
    const dialog = page.getByRole('dialog')
    const field = dialog.getByRole('textbox', { name: 'Pregunta del cliente' })
    await expect(field).toHaveValue(question)
    await field.fill(edited)
    await layout(page, dialog, 'formulario')
    await dialog.getByRole('radio', { name: 'Responde la consulta' }).check()
    await get(dialog, 'Guardar caso').click()
    await expect(dialog.getByText('Caso guardado.')).toBeVisible()
    expect(app.writes).toEqual(['trial', 'add'])
    await get(dialog, 'Probar caso 1').click()
    await expect(dialog.getByText(/Resultado distinto/)).toBeVisible()
    await expect(dialog.getByText('¿En qué sede te interesa?')).toBeVisible()
    await layout(page, dialog, 'resultado')
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    if (width >= 768) await expect(saveFromTrial).toBeFocused()
    await expect(chat).toHaveValue('Sí, confirmo.')
    await expect(trial.getByText('¿En qué sede te interesa?')).toHaveCount(0)
    await send.click()
    await expect(trial.getByText('Te responderán en unos minutos.')).toBeVisible()
    await expect(trial.getByText('Acepta el pase')).toBeVisible()
    await expect(trial).not.toContainText('Sin consumo de OpenAI')
    expect(app.state).toMatchObject({ requests: 3, trials: 3 })
    await app.load()
    await get(page, 'Casos de prueba').click()
    await expect(dialog.getByText(edited)).toBeVisible()
    await get(dialog, 'Probar caso 1').click()
    await expect(dialog.getByText(/Coincide el tipo/)).toBeVisible()
    await get(dialog, 'Eliminar caso 1').click()
    await get(dialog, 'Cancelar').click()
    await get(dialog, 'Eliminar caso 1').click()
    await get(dialog, 'Eliminar caso').click()
    await expect(dialog.getByText('0 de 30')).toBeVisible()
    expect(app.writes).toEqual(['trial', 'add', 'compare', 'confirm', 'compare', 'delete'])
    expect(app.state).toMatchObject({ requests: 4, trials: 4 })
    expect(app.state.bots[0].tested).toBe(false)
    expect(await page.evaluate(q => JSON.stringify([localStorage, sessionStorage]).includes(q), edited)).toBe(false)
    app.check()
  })
})

test('el acceso interrumpido no repite el guardado y retira los datos al perder los permisos', async ({ page }) => {
  const app = await fixture(page)
  await get(page, 'Casos de prueba').click()
  const dialog = page.getByRole('dialog')
  await get(dialog, 'Nuevo caso').click()
  await dialog.getByRole('textbox', { name: 'Pregunta del cliente' }).fill(edited)
  await dialog.getByRole('radio', { name: 'Responde la consulta' }).check()
  app.interrupt()
  await get(dialog, 'Guardar caso').click()
  await expect(dialog).toBeHidden()
  await get(page, 'Comprobar acceso').click()
  await expect(dialog.getByText('Ya guardaste esta pregunta.')).toBeVisible()
  await expect(get(dialog, 'Guardar caso')).toBeDisabled()
  expect(app.reads()).toBe(2)
  await get(dialog, 'Cancelar').click()
  await get(dialog, 'Descartar').click()
  await expect(dialog.getByText(edited)).toBeVisible()
  await page.route('**' + form + '/quality-cases', route => route.fulfill({
    status: 403, headers: { 'X-Clarin-Response': '1' }, json: { success: false, error: 'Acceso denegado.' },
  }), { times: 1 })
  await get(dialog, 'Actualizar casos').click()
  await expect(page.getByRole('heading', { name: 'Acceso restringido' })).toBeVisible()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByText(edited)).toHaveCount(0)
  await expect(get(page, 'Casos de prueba')).toHaveCount(0)
  expect(app.writes).toEqual(['add'])
  app.check()
})

test('Atrás protege un caso aún sin guardar y conserva el texto al quedarse', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  const app = await fixture(page)
  await page.route('**/api/document-templates?*', route => route.fulfill({
    json: { success: true, templates: [], total: 0, has_more: false, next_cursor: '' },
  }))
  await page.getByRole('link', { name: 'Plantillas', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Plantillas', exact: true })).toBeVisible()
  await page.getByRole('link', { name: 'Agentes IA', exact: true }).click()
  await get(page, 'Casos de prueba').click()
  const dialog = page.getByRole('dialog')
  await get(dialog, 'Nuevo caso').click()
  const field = dialog.getByRole('textbox', { name: 'Pregunta del cliente' })
  await field.fill(edited)
  await page.goBack()
  await expect(dialog).toHaveCount(1)
  await expect(get(dialog, 'Salir sin guardar')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue(edited)
  await page.goBack()
  await get(dialog, 'Salir sin guardar').click()
  await expect(page).toHaveURL(base + '/dashboard/documents')
  expect(app.writes).toEqual([])
  app.check()
})

test('la lista completa soporta preguntas de 600 caracteres y teclado en una pantalla estrecha', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 })
  const app = await fixture(page, Array.from({ length: 30 }, (_, i) => ({
    id: 'q' + i, question: (String(i) + 'a'.repeat(600)).slice(0, 600), expected: 'answer',
  })))
  const opener = get(page, 'Casos de prueba')
  await opener.focus()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('30 de 30')).toBeVisible()
  await expect(get(dialog, 'Nuevo caso')).toBeDisabled()
  await layout(page, dialog, 'capacidad')
  const trigger = get(dialog, 'Eliminar caso 30')
  await trigger.focus()
  await page.keyboard.press('Enter')
  await expect(get(dialog, 'Cancelar')).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(opener).toBeFocused()
  expect(app.writes).toEqual([])
  app.check()
})
