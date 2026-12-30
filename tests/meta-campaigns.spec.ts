import { expect, test, type Page } from '@playwright/test'
import { mockMeta } from './helpers/metaStudioFixture'
import { cloudTestAccount, cloudTestUser } from './helpers/officialMetaFixture'
import type { Campaign } from '../frontend/src/components/meta/campaigns'
import type { Operation } from '../frontend/src/components/meta/model'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
test.skip(!['localhost', '127.0.0.1', '[::1]'].includes(new URL(base).hostname), 'Solo aplicación sintética local')
test.setTimeout(90000)
test.use({ actionTimeout: 12000 })
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })

async function campaigns(page: Page, width: number) {
  await page.setViewportSize({ width, height: width > 720 ? 970 : 800 })
  const { requests, docs, broken } = await mockMeta(page, base, { manager: false })
  const day = new Date(Date.now() + 3 * 86400000).toISOString()
  const now = new Date().toISOString()
  const rows: Operation[] = [
    { id: 'organic', title: 'Taller de color · inscripciones', provider: 'social', action: 'publish', mode: 'publish', state: 'scheduled', scheduled_at: day, revision: 4, created_at: now, updated_at: now },
    { id: 'ads', title: 'Taller de color · público local', provider: 'ads', action: 'ads_create_ad_set', mode: 'create', state: 'completed', revision: 3, created_at: now, updated_at: now },
    { id: 'draft', title: 'Fotografía · segunda sesión', provider: 'social', action: 'publish', mode: 'publish', state: 'draft', revision: 1, created_at: now, updated_at: now },
    { id: 'elsewhere', title: 'Actividad agrupada', provider: 'ads', action: 'ads_create_campaign', mode: 'create', state: 'failed', revision: 2, plan_id: 'other', created_at: now, updated_at: now },
  ]
  rows.forEach(operation => docs.set(operation.id, { operation, content: {} }))
  let current: Campaign | undefined
  let conflict = false
  const actions: string[] = []
  await page.route('**/api/meta/plans**', route => {
    const req = route.request()
    if (req.headers()['x-requested-with'] !== 'Clarin-Meta-' + cloudTestAccount + '-' + cloudTestUser) broken.push('plans actor')
    const path = new URL(req.url()).pathname
    const ok = (value: object) => route.fulfill({ json: { success: true, ...value } })
    if (req.method() === 'GET') {
      if (path === '/api/meta/plans') return ok({ has_more: false, plans: current ? [current] : [] })
      if (current && path === '/api/meta/plans/' + current.id) return ok({ plan: current, operations: rows.filter(row => row.plan_id === current?.id), has_more: false })
      return route.fulfill({ status: 404, json: { success: false } })
    }
    const body = req.postDataJSON()
    if (conflict) return route.fulfill({ status: 409, json: { success: false, error: 'Cambió la selección. Actualiza la actividad.' } })
    actions.push(body.action)
    if (body.revision !== (current?.revision ?? 0)) broken.push('stale plan')
    if (body.action === 'delete') {
      if (current?.total) broken.push('non-empty plan')
      current = undefined
    } else {
      for (const item of body.items ?? []) {
        const op = rows.find(row => row.id === item.id)!
        if (op.revision !== item.revision || Object.keys(item).length !== 2) broken.push('unexpected selection')
        op.plan_id = body.action === 'remove' ? undefined : body.id
      }
      const items = rows.filter(row => row.plan_id === body.id)
      current = { id: body.id, name: body.name ?? current?.name, goal: body.goal ?? current?.goal, revision: body.revision + 1,
        total: items.length, social: items.filter(row => row.provider === 'social').length, created_at: now, updated_at: now,
        drafts: items.filter(row => row.state === 'draft').length, pending: 0, cancelled: 0, attention: 0,
        scheduled: items.filter(row => row.state === 'scheduled').length, completed: items.filter(row => row.state === 'completed').length,
        next: items.find(row => row.state === 'scheduled')?.scheduled_at }
    }
    return ok({ id: body.id })
  })
  await page.goto(base + '/dashboard/meta')
  await button(page, 'Actividad').click()
  await button(page, 'Campañas').click()
  await button(page, 'Nueva campaña').click()
  const modal = page.getByRole('dialog')
  await modal.getByLabel('Nombre de la campaña').fill('Taller de color')
  await modal.getByLabel('Objetivo').fill('Conseguir 50 inscripciones')
  await expect(modal.getByRole('checkbox')).toHaveCount(3)
  await expect(button(page, 'Crear campaña')).toBeDisabled()
  await modal.getByRole('checkbox', { name: rows[0].title }).check()
  await modal.getByLabel('Filtrar actividad por título').fill('publico')
  await expect(modal.getByRole('checkbox')).toHaveCount(1)
  await modal.getByRole('checkbox', { name: rows[1].title }).check()
  await button(page, 'Crear campaña').click()
  await expect(modal).toHaveCount(0)
  await expect(page.getByText('1 publicación · 1 acción de publicidad')).toBeVisible()
  await expect(page.getByText('Conseguir 50 inscripciones')).toBeVisible()
  await expect(button(page, 'Eliminar campaña vacía')).toHaveCount(0)
  await button(page, 'Añadir actividad').click()
  await expect(modal.getByRole('checkbox')).toHaveCount(1)
  await modal.getByRole('checkbox', { name: rows[2].title }).check()
  await button(page, 'Añadir (1)').click()
  await expect(page.getByText('2 publicaciones · 1 acción de publicidad')).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  if (width <= 375) {
    const first = await button(page, 'Quitar de la campaña ' + rows[0].title).boundingBox()
    expect(first && first.y + first.height).toBeLessThan(700)
    for (const name of ['Todo', 'Borradores', 'Programadas', 'Campañas', 'Revisar', 'Añadir actividad']) {
      expect(await button(page, name).evaluate(b => b.scrollWidth <= b.clientWidth + 1)).toBe(true)
    }
  }
  const folder = process.env.CLARIN_QA_ARTIFACTS
  if (folder) await page.screenshot({ path: folder + '/meta-campaigns-' + width + '.png', animations: 'disabled' })
  await button(page, 'Editar campaña en Clarín').click()
  await modal.getByLabel('Nombre de la campaña').fill('Taller de color y luz')
  conflict = true
  await button(page, 'Guardar').click()
  await expect(modal.getByText('Cambió la selección. Actualiza la actividad.')).toBeVisible()
  await expect(modal.getByLabel('Nombre de la campaña')).toHaveValue('Taller de color y luz')
  await page.keyboard.press('Escape')
  conflict = false
  await button(page, 'Editar campaña en Clarín').click()
  await modal.getByLabel('Nombre de la campaña').fill('Taller de color y luz')
  await button(page, 'Guardar').click()
  await expect(page.getByText('Taller de color y luz', { exact: true })).toBeVisible()
  await button(page, 'Mis campañas').click()
  await page.getByRole('button', { name: /Taller de color y luz/ }).click()
  for (const row of rows.slice(0, 3)) {
    await button(page, 'Quitar de la campaña ' + row.title).click()
    await button(page, 'Quitar').click()
    await expect(modal).toHaveCount(0)
  }
  await button(page, 'Eliminar campaña vacía').click()
  await button(page, 'Eliminar').click()
  await expect(page.getByText('Tu primera campaña')).toBeVisible()
  await button(page, 'Todo').click()
  await expect(page.getByText(rows[0].title, { exact: true })).toBeVisible()
  expect(rows[0].scheduled_at).toBe(day)
  expect(actions).toEqual(['create', 'add', 'edit', 'remove', 'remove', 'remove', 'delete'])
  expect(requests.filter(req => req.body !== undefined)).toEqual([])
  expect(broken).toEqual([])
}

for (const width of [320, 375, 768, 1024, 1280, 1440]) {
  test('Estudio Meta · agrupa y separa actividad sin publicar ni gastar a ' + width + ' px', async ({ page }) => campaigns(page, width))
}

test('Estudio Meta · cancelar desde la segunda página renueva filas y totales sin recargar la campaña', async ({ page }) => {
  const { requests, docs, broken } = await mockMeta(page, base)
  const now = new Date().toISOString()
  const plan: Campaign = { id: 'verano', name: 'Taller de fotografía', revision: 1, total: 31, social: 31, completed: 0,
    attention: 0, scheduled: 0, pending: 0, drafts: 31, cancelled: 0, created_at: now, updated_at: now }
  const rows: Operation[] = Array.from({ length: 31 }, (_, i) => ({
    id: 'post-' + i, title: 'Fotografía ' + i, plan_id: plan.id, revision: 1, state: 'draft', provider: 'social', action: 'publish',
    mode: 'publish', created_at: now, updated_at: new Date(Date.parse(now) - (i + 1) * 1000).toISOString(),
  }))
  rows.forEach(operation => docs.set(operation.id, { operation, content: { post: { platform: 'facebook', format: 'text',
    page_id: '', instagram_id: '', link: '', text: operation.title, media: [], alt_text: '' } } }))
  await page.route('**/api/meta/plans**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/meta/plans') return route.fulfill({ json: { success: true, plans: [plan], has_more: false } })
    const cursor = url.searchParams.get('id')
    const offset = cursor ? rows.findIndex(op => op.id === cursor) + 1 : 0
    return route.fulfill({ json: { success: true, plan, operations: rows.slice(offset, offset + 30), has_more: offset + 30 < rows.length } })
  })
  let cancellations = 0
  await page.route('**/api/meta/operations/post-30/cancel', route => {
    cancellations++
    expect(route.request().postDataJSON()).toEqual({ revision: 1 })
    const row = rows.pop()!
    Object.assign(row, { state: 'cancelled', revision: 2, updated_at: now })
    rows.unshift(row)
    plan.drafts--
    plan.cancelled++
    return route.fulfill({ json: { success: true } })
  })
  await page.goto(base + '/dashboard/meta')
  await button(page, 'Actividad').click()
  await button(page, 'Campañas').click()
  await page.getByRole('button', { name: /^Taller de fotografía/ }).click()
  await button(page, 'Cargar actividad anterior').click()
  await page.getByRole('button', { name: /^Fotografía 30 .*Borrador/ }).click()
  await button(page, 'Cancelar operación').click()
  await button(page, 'Cancelar operación').click()
  await expect(page.getByRole('button', { name: /^Fotografía 30 .*Cancelada/ })).toBeVisible()
  await expect(page.getByText(/^Canceladas\s*1$/)).toBeVisible()
  await expect(page.getByRole('button', { name: /^Quitar de la campaña Fotografía/ })).toHaveCount(31)
  expect(cancellations).toBe(1)
  expect(requests.filter(req => req.body)).toEqual([])
  expect(broken).toEqual([])
})
