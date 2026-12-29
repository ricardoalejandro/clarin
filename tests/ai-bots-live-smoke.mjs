// Explicit opt-in, local QA only. Four billable OpenAI requests using the
// configured server-side key. Never activate a channel or edit an existing bot.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { join } from 'node:path'
import { chromium, expect } from '@playwright/test'

const env = process.env
assert.ok(env.CLARIN_BOTS_LIVE_QA === '1' && env.CLARIN_QA_USER && env.CLARIN_QA_PASSWORD,
  'Requires explicit live QA consent and local test account credentials.')
const base = new URL(env.PLAYWRIGHT_BASE_URL || 'http://localhost:3001')
assert.ok(base.protocol === 'http:' && ['127.0.0.1', 'localhost'].includes(base.hostname) && !base.username && !base.password)
const browser = await chromium.launch({ executablePath: env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH || undefined })
try {
  const page = await browser.newPage({ locale: 'es-PE', viewport: { width: 1440, height: 930 }, serviceWorkers: 'block' })
  const button = name => page.getByRole('button', { name, exact: true })
  const endpoint = base.origin + '/api/ai-bots'
  const response = (method, path = '') => page.waitForResponse(r => r.request().method() === method && r.url() === endpoint + path)
  const snapshot = async () => {
    const result = await response('GET')
    assert.ok(result.ok(), 'Could not refresh the Bots workspace')
    return (await result.json()).state
  }
  await page.goto(base.origin + '/login', { waitUntil: 'domcontentloaded' })
  assert.ok(new URL(page.url()).origin === base.origin)
  await page.fill('#username', env.CLARIN_QA_USER)
  await page.fill('#password', env.CLARIN_QA_PASSWORD)
  await page.locator('button[type=submit]').click()
  const enter = button('Entrar')
  await Promise.race([page.waitForURL(/dashboard/), enter.waitFor()])
  if (await enter.isVisible()) await enter.click()
  await page.waitForURL(/dashboard/)
  const initial = snapshot()
  await page.goto(base.origin + '/dashboard/bots', { waitUntil: 'domcontentloaded' })
  let state = await initial
  assert.ok(state.configured && !state.lines.length && !state.bots.some(b => b.publication), 'Requires an isolated QA account without WhatsApp lines or publications')

  const name = 'QA · ' + randomUUID().slice(0, 12)
  const question = '¿En qué horario atienden?'
  const input = page.getByLabel('Pregunta de prueba')
  const region = page.getByRole('region', { name: 'Prueba privada' })
  const log = region.getByRole('log')
  const knowledge = page.getByLabel(/^Información verificada/)
  const settings = page.getByRole('navigation', { name: 'Configurar asistente' })
  const previous = new Set(state.bots.map(b => b.id))
  if (previous.size) await button('Nuevo asistente').click()
  await button('Atención').click()
  await page.getByLabel('Nombre del asistente').fill(name)
  await settings.getByRole('button', { name: /Conocimiento/ }).click()
  await knowledge.fill('test')
  const [saved, loaded] = await Promise.all([response('POST'), snapshot(), button('Guardar borrador').click()])
  const id = (await saved.json()).bot_id
  assert.ok(saved.ok() && id && !previous.has(id))
  state = loaded
  const own = () => state.bots.find(bot => bot.id === id)
  let revision = 1
  const checkDraft = async () => {
    assert.ok(own()?.profile.name === name && own().revision === revision && !own().publication)
    await expect(page.getByRole('heading', { name, exact: true })).toBeVisible()
  }
  const ask = async (text, kind, history = 0) => {
    await checkDraft()
    if (text === question) await button(question).click()
    else await input.fill(text)
    await expect(input).toHaveValue(text)
    const [res, next] = await Promise.all([response('POST', '/' + id + '/test'), snapshot(), input.press('Enter')])
    assert.ok(res.ok(), 'Trial status ' + res.status())
    const { reply, local } = await res.json()
    assert.equal(res.request().postDataJSON().history.length, history)
    assert.equal(local, false)
    assert.equal(next.trials, state.trials + 1)
    state = next
    await checkDraft()
    assert.equal(reply.handoff, kind === 'refund')
    assert.equal(own().tested, !reply.handoff)
    if (reply.handoff) {
      await expect(log.getByText('Derivación simulada al equipo')).toBeVisible()
    } else {
      assert.ok(reply.text.trim())
      await expect(log.getByText(reply.text, { exact: true })).toBeVisible()
      if (kind === 'unknown') {
        assert.ok(!/\d|lunes|martes|miércoles|jueves|viernes|sábado|domingo/i.test(reply.text), 'Unverified schedule')
        assert.ok(/horario/i.test(reply.text) && /equipo|persona|asesor|alguien|agente/i.test(reply.text), 'Missing next step')
      }
      if (kind === 'known') assert.ok(/9|nueve/i.test(reply.text) && /18|6|seis/i.test(reply.text), 'Missing weekday hours')
      if (kind === 'saturday') assert.ok(/10|diez/i.test(reply.text) && /13|1:00|una|1\s*p/i.test(reply.text), 'Lost context for Saturday')
    }
    await expect(region).not.toContainText(/Elegir línea|24 h/)
    await expect(input).toHaveValue('')
    if (env.CLARIN_BOTS_CAPTURE_DIR) await region.screenshot({ path: join(env.CLARIN_BOTS_CAPTURE_DIR, kind + '.png') })
    console.log('OK', kind)
  }
  try {
    await ask('Deseo solicitar un reembolso', 'refund')
    await button('Reiniciar prueba').click()
    await ask(question, 'unknown')
    await knowledge.fill('Atendemos de lunes a viernes de 9:00 a 18:00 y los sábados de 10:00 a 13:00. Los domingos cerramos.')
    const [update, next] = await Promise.all([response('PUT', '/' + id), snapshot(), button('Guardar borrador').click()])
    assert.ok(update.ok())
    revision++
    state = next
    await checkDraft()
    assert.equal(own().tested, false)
    await ask(question, 'known')
    await ask('¿Y los sábados?', 'saturday', 1)
  } finally {
    await checkDraft()
    await button('Eliminar asistente').click()
    const [removed, next] = await Promise.all([response('DELETE', '/' + id), snapshot(), page.getByRole('dialog').getByRole('button', { name: 'Eliminar', exact: true }).click()])
    assert.ok(removed.ok() && !next.bots.some(bot => bot.id === id), 'Could not remove the QA draft')
  }
} finally {
  await browser.close()
}
