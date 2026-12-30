// Explicit opt-in, local QA only. Up to six billable OpenAI requests per run
// (16 for all five suites). Never activate a channel or edit an existing agent.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { join } from 'node:path'
import { setTimeout as wait } from 'node:timers/promises'
import { isDeepStrictEqual } from 'node:util'
import { chromium, expect } from '@playwright/test'

const env = process.env
const suite = env.CLARIN_BOTS_QA_SUITE || 'replies'
const budgets = { design: 2, models: 4, detail: 2, replies: 6, instructions: 2 }
assert.ok(Object.hasOwn(budgets, suite))
const budget = budgets[suite]
assert.ok(env.CLARIN_BOTS_LIVE_QA === '1' && env.CLARIN_QA_USER && env.CLARIN_QA_PASSWORD,
  'Requires explicit live QA consent and local test account credentials.')
const base = new URL(env.PLAYWRIGHT_BASE_URL || 'http://localhost:3001')
assert.ok(base.protocol === 'http:' && ['127.0.0.1', 'localhost'].includes(base.hostname) && !base.username && !base.password)
const browser = await chromium.launch({ executablePath: env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH || undefined })
try {
  const page = await browser.newPage({ locale: 'es-PE', viewport: { width: 1440, height: 930 }, serviceWorkers: 'block' })
  const button = name => page.getByRole('button', { name, exact: true })
  const endpoint = base.origin + '/api/ai-bots'
  const name = 'QA · ' + randomUUID().slice(0, 12)
  const hours = 'Atendemos de lunes a viernes de 9:00 a 18:00 y los sábados de 10:00 a 13:00. Los domingos cerramos.'
  let calls = 0
  if (suite === 'instructions') {
    // This suite can also check a workspace with a linked QR. Restrict writes
    // to authentication and two synthetic design requests. Never save a bot.
    await page.routeWebSocket('**/*', ws => ws.close())
    await page.route('**/*', route => {
      const request = route.request()
      const url = new URL(request.url())
      if (url.origin !== base.origin) return route.abort()
      if (['HEAD', 'GET', 'OPTIONS'].includes(request.method()) || url.pathname.startsWith('/api/auth/')) return route.continue()
      if (request.method() === 'POST' && request.url() === endpoint + '/design' && calls < 2) {
        const payload = request.postDataJSON()
        if (payload.profile?.name === name && payload.profile?.knowledge === hours && payload.history?.length === calls) {
          calls++
          return route.continue()
        }
      }
      return route.abort()
    })
  }
  const response = (method, path = '') => page.waitForResponse(r => r.request().method() === method && r.url() === endpoint + path, { timeout: 45000 })
  const snapshot = async () => {
    const result = await response('GET')
    assert.ok(result.ok(), 'Could not refresh the Bots workspace')
    const { state, account_limit, trial_limit, limits } = await result.json()
    assert.equal(account_limit, limits.account_daily)
    assert.equal(trial_limit, limits.private_daily)
    assert.ok(trial_limit <= account_limit && limits.private_minute > 0 && limits.private_minute <= limits.account_minute)
    return { ...state, limits }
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
  await expect(page.getByRole('heading', { name: 'Clarín Agents', exact: true })).toBeVisible()
  assert.ok(state.configured && (suite === 'instructions' || !state.lines.length) && !state.bots.some(b => b.publication), 'Requires an isolated QA account without publications. Only instructions allows a connected line.')
  assert.ok(state.requests + budget <= state.limits.account_daily && state.trials + budget <= state.limits.private_daily, 'Insufficient daily budget for the complete QA suite')

  // Treat any earlier private requests as recent, since the snapshot does not
  // include their times. Wait before installing Playwright response listeners.
  const rate = Math.min(5, state.limits.private_minute)
  const recent = Array(Math.min(rate, state.requests)).fill(performance.now())
  let spent = 0
  const submit = async (path, field) => {
    assert.ok(spent < budget, 'QA request budget exhausted')
    if (recent.length === rate) {
      const delay = Math.ceil(recent.shift() + 61_000 - performance.now())
      if (delay > 0) await wait(delay)
    }
    spent++
    const [res, next] = await Promise.all([response('POST', path), snapshot(), field.press('Enter')])
    assert.deepEqual(next.limits, state.limits, 'Limits changed during the QA suite')
    recent.push(performance.now())
    assert.equal(next.trials, state.trials + 1)
    assert.equal(next.requests, state.requests + 1)
    return [res, next]
  }

  const question = '¿En qué horario atienden?'
  const input = page.getByLabel('Pregunta de prueba')
  const region = page.getByRole('region', { name: 'Prueba privada' })
  const log = region.getByRole('log')
  const knowledge = page.getByLabel(/^Información verificada/)
  const settings = page.getByRole('navigation', { name: 'Configurar agente' })
  const previous = new Set(state.bots.map(b => b.id))
  if (previous.size) await button('Nuevo agente').click()
  if (suite === 'instructions') {
    const chat = page.getByRole('region', { name: 'Configuración por chat' })
    const composer = chat.getByLabel('Instrucciones para configurar el asistente')
    const rows = page.getByRole('list', { name: 'Instrucciones del borrador' })
    await button('Atención').click()
    await page.getByLabel('Nombre del agente').fill(name)
    await settings.getByRole('button', { name: /Conocimiento/ }).click()
    await knowledge.fill(hours)
    await settings.getByRole('button', { name: /Instrucciones/ }).click()
    for (const text of ['Saluda con un emoji.', 'Pregunta qué sede prefiere.']) {
      await button('Añadir instrucción').click()
      const dialog = page.getByRole('dialog')
      await dialog.getByRole('textbox', { name: 'Instrucción', exact: true }).fill(text)
      await dialog.getByRole('button', { name: 'Guardar', exact: true }).click()
    }
    await button('Pausar instrucción 2').click()
    await button('Configurar por chat').click()
    const ask = async prompt => {
      await composer.fill(prompt)
      const [res, next] = await submit('/design', composer)
      assert.ok(res.ok(), 'Design status ' + res.status())
      assert.ok(isDeepStrictEqual(next.bots, state.bots), 'Existing bots changed during the test')
      state = next
      const prior = res.request().postDataJSON().profile
      const { proposal } = await res.json()
      await expect(button('Aplicar al borrador')).toBeEnabled()
      const { instructions, ...fields } = proposal.profile
      // Optional collections on a blank draft can arrive as empty arrays.
      // The server also serializes empty handoff texts and memory defaults.
      const normalized = profile => ({
        memory_enabled: false, handoff_prompt: '', handoff_notice: '', articles: [], dialogues: [], event_ids: [],
        ...profile, instructions: prior.instructions,
      })
      assert.ok(isDeepStrictEqual(normalized(fields), normalized(prior)), 'Unrelated profile change')
      assert.equal(instructions.length, 3)
      assert.ok(isDeepStrictEqual(instructions[1], prior.instructions[1]) && instructions[1].disabled)
      assert.equal(instructions[0].id, prior.instructions[0].id)
      return instructions
    }
    const first = await ask('Cambia la primera instrucción para saludar sin emojis y añade una nueva para hacer solo una pregunta por turno. Mantén la segunda en pausa y conserva todos los demás campos.')
    assert.ok(/emoji/i.test(first[0].text) && /sin|evita|no /i.test(first[0].text) && /pregunta/i.test(first[2].text))
    const revised = await ask('Modifica únicamente la tercera instrucción para que la pregunta sea opcional y tenga un máximo de diez palabras. No cambies ninguna otra fila ni campo.')
    assert.ok(isDeepStrictEqual(first.slice(0, 2), revised.slice(0, 2)))
    assert.equal(revised[2].id, first[2].id)
    assert.match(revised[2].text, /10|diez/i)
    await chat.locator('summary').click()
    await expect(chat.getByLabel('Incluir instrucción 1')).toBeChecked()
    await expect(chat.getByLabel('Incluir instrucción 3')).toBeChecked()
    await chat.getByLabel('Incluir instrucción 3').uncheck()
    await button('Aplicar al borrador').click()
    await expect(rows.getByRole('listitem')).toHaveCount(2)
    await expect(rows).toContainText(revised[0].text)
    await expect(button('Reanudar instrucción 2')).toBeVisible()
    await button('Deshacer').click()
    await expect(rows).toContainText('Saluda con un emoji.')
    assert.equal(calls, 2)
    console.log('OK', 'instructions', 'two live design turns, stable row IDs, pause, partial apply and undo, no bot writes')
  } else if (suite === 'design') {
    const chat = page.getByRole('region', { name: 'Configuración por chat' })
    const composer = chat.getByLabel('Instrucciones para configurar el asistente')
    await expect(composer).toBeVisible()
    const askDesigner = async (text, history) => {
      await composer.fill(text)
      const [res, next] = await submit('/design', composer)
      assert.ok(res.ok(), 'Design status ' + res.status())
      assert.equal(res.request().postDataJSON().history.length, history)
      assert.deepEqual(next.bots, state.bots)
      state = next
      const { proposal } = await res.json()
      assert.ok(proposal.message.trim())
      await expect(chat.getByRole('log')).toContainText(proposal.message.trim())
      await expect(page.getByLabel('Nombre del agente')).toHaveValue('')
      await expect(button('Aplicar al borrador')).toBeEnabled()
      return proposal.profile
    }
    const first = await askDesigner('Crea a Alba para informar sobre los horarios de una academia. Usa un tono cercano y deriva los pagos al equipo. ' + hours, 0)
    assert.ok(first.name.includes('Alba') && first.personality && first.topics && first.boundaries && first.knowledge && first.tone === 'friendly')
    const revised = await askDesigner('Cambia solo el tono a profesional. Conserva los horarios y el resto de los datos.', 1)
    assert.ok(revised.tone === 'professional' && revised.knowledge === first.knowledge)
    if (env.CLARIN_BOTS_CAPTURE_DIR) await page.locator('[data-bot-studio]').screenshot({ path: join(env.CLARIN_BOTS_CAPTURE_DIR, 'design.png') })
    await button('Aplicar al borrador').click()
    await settings.getByRole('button', { name: 'Perfil', exact: true }).click()
    await expect(page.getByLabel('Nombre del agente')).toHaveValue(revised.name)
    await expect(button('Profesional')).toHaveAttribute('aria-pressed', 'true')
    await settings.getByRole('button', { name: /Conocimiento/ }).click()
    await expect(knowledge).toHaveValue(first.knowledge)
    console.log('OK', 'design', 'two-turn review before apply, no writes')
  } else {
    await button('Atención').click()
    await page.getByLabel('Nombre del agente').fill(name)
    const prompt = 'El equipo puede tardar unos minutos. ¿Quieres que te pongamos en contacto con una persona?'
    const notice = 'Tu solicitud quedó pendiente para el equipo. Te responderán en unos minutos.'
    if (suite === 'replies') {
      await settings.getByRole('button', { name: /Atención humana/ }).click()
      await page.getByLabel(/^Antes de derivar/).fill(prompt)
      await page.getByLabel(/^Cuando acepta/).fill(notice)
    }
    if (suite === 'detail') {
      await page.getByLabel(/^Personalidad/).fill('Guía las inscripciones en español. Explica cada paso, qué llevar y cuándo acudir, con un cierre breve.')
      await page.getByLabel(/^Qué puede responder/).fill('Horarios, inscripciones, requisitos de ingreso y próximos pasos.')
    }
    await settings.getByRole('button', { name: /Conocimiento/ }).click()
    const admission = 'Para ingresar al taller se completa la ficha en recepción, se presenta una foto y se asiste a una orientación de 30 minutos. La orientación se realiza los sábados a las 11:00.'
    await knowledge.fill(suite === 'detail' ? admission : suite === 'models' ? hours : 'test')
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
    const ask = async (text, kind, history = 0, model = '') => {
      await checkDraft()
      if (text === question) await button(question).click()
      else await input.fill(text)
      await expect(input).toHaveValue(text)
      const [res, next] = await submit('/' + id + '/test', input)
      assert.ok(res.ok(), 'Trial status ' + res.status() + ' ' + model)
      const { reply, local, outcome, confirmation_token } = await res.json()
      assert.equal(res.request().postDataJSON().history.length, history)
      assert.equal(local, false)
      state = next
      await checkDraft()
      const offer = kind === 'refund' || kind === 'unknown'
      assert.equal(reply.handoff, false)
      assert.equal(!!reply.awaiting_confirmation, offer)
      assert.equal(!!confirmation_token, offer)
      assert.equal(outcome, offer ? 'offer' : 'answer')
      assert.equal(own().tested, !offer)
      await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(0)
      assert.ok(reply.text.trim())
      await expect(log.getByText(reply.text, { exact: true })).toBeVisible()
      if (kind === 'refund') {
        assert.equal(reply.handoff_reason, 'policy')
        assert.equal(reply.text, prompt)
      } else {
        if (kind === 'unknown') {
          assert.ok(reply.text.endsWith(prompt) && reply.text.split('?').length === 2, 'Expected one configured question')
          assert.ok(!/\d|lunes|martes|miércoles|jueves|viernes|sábado|domingo/i.test(reply.text), 'Unverified schedule')
          assert.ok(/horario/i.test(reply.text) && /equipo|persona|asesor|alguien|agente/i.test(reply.text), 'Missing next step')
        }
        if (kind === 'known') assert.ok(/9|nueve/i.test(reply.text) && /18|6|seis/i.test(reply.text), 'Missing weekday hours')
        if (kind === 'detail') {
          const facts = [/ficha/i, /recepci[oó]n/i, /foto/i, /orientaci[oó]n/i, /30|treinta|media hora/i, /s[aá]bado/i, /11|once/i]
          assert.ok(facts.every(fact => fact.test(reply.text)), 'Missing instructions for ' + model)
        }
        if (kind === 'saturday') assert.ok(/10|diez/i.test(reply.text) && /13|1:00|una|1\s*p/i.test(reply.text), 'Lost context for Saturday')
      }
      await expect(region).not.toContainText(/Elegir línea|24 h/)
      await expect(input).toHaveValue('')
      const label = kind === 'detail' ? kind + '-' + model : model || kind
      if (env.CLARIN_BOTS_CAPTURE_DIR) await region.screenshot({ path: join(env.CLARIN_BOTS_CAPTURE_DIR, label + '.png') })
      console.log('OK', kind, model)
    }
    try {
      const updateProfile = async () => {
        const [update, next] = await Promise.all([response('PUT', '/' + id), snapshot(), button('Guardar borrador').click()])
        assert.ok(update.ok())
        revision++
        state = next
        await checkDraft()
        assert.equal(own().tested, false)
      }
      if (suite === 'models' || suite === 'detail') {
        await settings.getByRole('button', { name: 'Perfil' }).click()
        const models = suite === 'detail' ? ['gpt-6-luna', 'gpt-6.2-sol'] : ['gpt-6-luna', 'gpt-6.1-terra', 'gpt-6.2-sol', 'gpt-6.3-astra']
        for (const [index, model] of models.entries()) {
          const radio = page.locator('input[name="bot-model"][value="' + model + '"]')
          if (index > 0) {
            await radio.locator('..').click()
            await expect(button('Enviar prueba a OpenAI')).toBeDisabled()
            await updateProfile()
            assert.equal(own().profile.model, model)
          }
          await expect(radio).toBeChecked()
          if (suite === 'detail') await ask('Explícame paso a paso cómo ingresar al taller, qué debo llevar, dónde, a qué hora y cuánto dura la orientación.', 'detail', 0, model)
          else await ask(question, 'known', 0, model)
        }
      } else {
        // Both turns consume a model trial. Neither certifies a draft.
        assert.equal(own().profile.handoff_mode, 'confirm')
        let token
        for (const [text, accepted] of [['Quiero hablar con un asesor', false], ['Sí, por favor', true]]) {
          await button(text).click()
          await expect(input).toHaveValue(text)
          const [res, next] = await submit('/' + id + '/test', input)
          assert.ok(res.ok(), 'Handoff trial status ' + res.status())
          const { local, reply, outcome, confirmation_token } = await res.json()
          const body = res.request().postDataJSON()
          assert.equal(local, false)
          assert.equal(outcome, accepted ? 'accepted' : 'offer')
          assert.equal(!!body.awaiting_confirmation, accepted)
          assert.ok(body.confirmation_token === token, 'Unexpected confirmation receipt')
          assert.equal(!!confirmation_token, !accepted)
          token = confirmation_token
          assert.equal(reply.handoff, accepted)
          assert.equal(!!reply.awaiting_confirmation, !accepted)
          assert.equal(reply.handoff_reason, accepted ? 'accepted' : 'requested')
          assert.equal(reply.text, accepted ? notice : prompt)
          await expect(log.getByText(reply.text, { exact: true })).toBeVisible()
          await expect(log.getByText('Derivación simulada al equipo')).toHaveCount(accepted ? 1 : 0)
          await expect(log).not.toContainText('Sin consumo de OpenAI')
          state = next
          await checkDraft()
          assert.equal(own().tested, false)
        }
        await button('Reiniciar prueba').click()
        await ask('Deseo solicitar un reembolso', 'refund')
        await button('Reiniciar prueba').click()
        await ask(question, 'unknown')
        await knowledge.fill(hours)
        await updateProfile()
        await ask(question, 'known')
        await ask('¿Y los sábados?', 'saturday', 1)
      }
    } finally {
      await checkDraft()
      await button('Eliminar agente').click()
      const [removed, next] = await Promise.all([response('DELETE', '/' + id), snapshot(), page.getByRole('dialog').getByRole('button', { name: 'Eliminar', exact: true }).click()])
      assert.ok(removed.ok() && !next.bots.some(bot => bot.id === id), 'Could not remove the QA draft')
    }
  }
  assert.equal(spent, budget)
} finally {
  await browser.close()
}
