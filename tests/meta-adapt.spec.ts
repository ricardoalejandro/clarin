import { expect, test, type Page } from '@playwright/test'
import type { OperationData, Platform, Post } from '../frontend/src/components/meta/model'
import { mockMeta } from './helpers/metaStudioFixture'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const generation = '10000000-1000-4444-9999-000000000002'
const asset = 'asset:20000000-1000-4444-9999-000000000020.jpg'
const clip = 'https://cdn.example.org/paseo.mp4'
const caption = 'Forma y color en la ciudad. Este sábado salimos a fotografiar la luz de la mañana.'
const btn = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const editor = (page: Page) => page.getByLabel('Texto de la publicación')
const row = (page: Page) => page.getByRole('button', { name: /Paseo de fotografía/ })

test.use({ actionTimeout: 15000 })
test.setTimeout(120000)

function original(platform: Platform, patch: Partial<Post> = {}): OperationData {
  const now = new Date().toISOString()
  return {
    generation, operation: { id: '30000000-1000-4444-9999-000000000010', provider: 'social', mode: 'publish', action: 'publish',
      title: 'Paseo de fotografía', revision: 7, state: 'completed', approved_at: now, scheduled_at: now, created_at: now, updated_at: now },
    content: { destination: 'Estudio Nube', post: { platform, format: 'photo', page_id: '101', instagram_id: platform === 'instagram' ? '301' : '',
      text: caption, alt_text: 'Cartel del taller Forma', media: [asset], link: '', ...patch } },
    result: { id: '99882211', platform },
  }
}

async function open(page: Page, data: OperationData, manager = true) {
  const fixture = await mockMeta(page, base, { manager })
  fixture.docs.set(data.operation.id, data)
  await page.goto(base + '/dashboard/meta', { timeout: 70000 })
  await expect(page.getByRole('button', { name: /Elegir destino/ })).toBeVisible({ timeout: 40000 })
  return fixture
}

async function detail(page: Page) {
  await btn(page, 'Actividad').click()
  await row(page).click()
  await expect(page.getByRole('dialog')).toContainText('Detalle de la operación')
}

async function shot(page: Page, name: string) {
  if (process.env.CLARIN_QA_ARTIFACTS) await page.screenshot({
    path: process.env.CLARIN_QA_ARTIFACTS + '/meta-adapt-' + name + '.png', animations: 'disabled', style: 'nextjs-portal{display:none!important}',
  })
}

test('Estudio Meta · adaptar a Instagram conserva el original y espera permiso para sustituir una edición', async ({ page }) => {
  await page.setViewportSize({ width: 1366, height: 900 })
  const data = original('facebook')
  const fixture = await open(page, data)
  await editor(page).fill('Cambios locales')
  await detail(page)
  await expect(btn(page, 'Usar como base')).toBeVisible()
  await shot(page, 'acciones')
  await btn(page, 'Adaptar a Instagram').click()
  await btn(page, 'Volver').click()
  await btn(page, 'Publicaciones').click()
  await expect(editor(page)).toHaveValue('Cambios locales')
  await detail(page)
  await btn(page, 'Adaptar a Instagram').click()
  await btn(page, 'Descartar cambios').click()
  const destination = btn(page, 'Elegir destino · Elegir cuenta de Instagram')
  await expect(destination).toBeFocused()
  await expect(editor(page)).toHaveValue(caption)
  await expect(page.getByLabel('Texto alternativo')).toHaveValue('Cartel del taller Forma')
  await expect(page.getByRole('switch')).not.toBeChecked()
  await shot(page, 'instagram')
  await btn(page, 'Revisar').click()
  await expect(page.getByText(/Elige un destino autorizado/)).toBeVisible()
  expect(fixture.requests.filter(r => r.body)).toHaveLength(0)
  await destination.click()
  await page.getByRole('dialog').getByRole('button', { name: /estudionube/ }).click()
  await btn(page, 'Revisar').click()
  await expect(page.getByRole('dialog')).toContainText('Revisar publicación')
  await expect(btn(page, 'Usar como base')).toHaveCount(0)
  await expect(btn(page, 'Adaptar a Facebook')).toHaveCount(0)
  const saves = fixture.requests.filter(r => r.path === '/operations')
  expect(saves).toHaveLength(1)
  expect(saves[0].body).toMatchObject({ review: true, revision: 0, generation, post: { platform: 'instagram', page_id: '101', instagram_id: '301', media: [asset], text: caption } })
  expect(saves[0].body.id).not.toBe(data.operation.id)
  for (const key of ['scheduled_at', 'approved_at', 'result', 'confirm', 'adaptation']) expect(saves[0].body).not.toHaveProperty(key)
  expect(fixture.docs.get(data.operation.id)?.operation.revision).toBe(7)
  expect(fixture.requests.some(r => r.path.endsWith('/confirm'))).toBe(false)
  expect(fixture.broken).toEqual([])
})

test('Estudio Meta · elegir un solo elemento de un carrusel para Facebook a 320 px', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 730 })
  const fixture = await open(page, original('instagram', { format: 'carousel', media: [asset, clip], alt_text: '' }))
  await detail(page)
  await btn(page, 'Adaptar a Facebook').click()
  await expect(btn(page, 'Elegir destino · Elegir página de Facebook')).toBeVisible()
  await expect(btn(page, 'Foto')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByLabel('Archivo del carrusel')).toHaveValue('1')
  await shot(page, 'facebook-movil')
  await page.getByLabel('Archivo del carrusel').selectOption('2')
  await expect(btn(page, 'Reel')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByLabel('URL de archivo 1')).toHaveValue(clip)
  await expect(editor(page)).toHaveValue(caption)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect(fixture.requests.some(r => r.body)).toBe(false)
  await btn(page, 'Guardar borrador').click()
  await expect(page.getByText('Borrador guardado en Actividad.')).toBeVisible()
  const request = fixture.requests.find(r => r.path === '/operations')!.body
  expect(request.post).toEqual({ platform: 'facebook', format: 'reel', text: caption, page_id: '', instagram_id: '', alt_text: '', link: '', media: [clip] })
  expect(request.review).toBe(false)
  expect(request).not.toHaveProperty('generation')
  expect(fixture.broken).toEqual([])
})

test('Estudio Meta · usar como base conserva el formato e inicia un borrador sin destino ni horario', async ({ page }) => {
  const data = original('instagram', { format: 'carousel', media: [asset, clip], alt_text: '' })
  const fixture = await open(page, data)
  await detail(page)
  await btn(page, 'Usar como base').click()
  await expect(btn(page, 'Carrusel')).toHaveAttribute('aria-pressed', 'true')
  await expect(btn(page, 'Elegir destino · Elegir cuenta de Instagram')).toBeVisible()
  await expect(page.getByRole('switch')).not.toBeChecked()
  expect(fixture.requests.some(r => r.body)).toBe(false)
  await btn(page, 'Guardar borrador').click()
  await expect(page.getByText('Borrador guardado en Actividad.')).toBeVisible()
  const request = fixture.requests.find(r => r.path === '/operations')!.body
  expect(request.id).not.toBe(data.operation.id)
  expect(request.post).toEqual({ ...data.content.post, page_id: '', instagram_id: '' })
  expect(request).toMatchObject({ revision: 0, review: false })
  expect(fixture.broken).toEqual([])
})

for (const scenario of ['otra generación', 'resultado incierto', 'sin permiso de publicación']) {
  test('Estudio Meta · omitir copia con ' + scenario, async ({ page }) => {
    const data = original('instagram')
    if (scenario === 'otra generación') data.generation = '10000000-1000-4444-9999-000000000003'
    if (scenario === 'resultado incierto') data.operation.state = 'unknown'
    const fixture = await open(page, data, scenario !== 'sin permiso de publicación')
    await detail(page)
    await expect(btn(page, 'Adaptar a Facebook')).toHaveCount(0)
    await expect(btn(page, 'Usar como base')).toHaveCount(0)
    expect(fixture.requests.some(r => r.body)).toBe(false)
    expect(fixture.broken).toEqual([])
  })
}

for (const network of ['facebook', 'instagram', 'ads'] as const) {
  test('Estudio Meta · cancelar un borrador conserva los cambios locales de ' + network, async ({ page }) => {
    const ads = network === 'ads'
    const data = original(ads ? 'facebook' : network)
    data.operation = { ...data.operation, state: 'draft', scheduled_at: undefined, approved_at: undefined }
    data.result = undefined
    data.generation = undefined
    if (ads) {
      data.operation = { ...data.operation, provider: 'ads', mode: 'create', action: 'ads_create_campaign' }
      data.content = { arguments: { name: 'Paseo', objective: 'OUTCOME_TRAFFIC', account_id: '103', status: 'PAUSED' } }
    }
    const fixture = await open(page, data)
    await detail(page)
    await btn(page, 'Retomar').click()
    const field = ads ? page.getByLabel('Nombre*') : editor(page)
    await field.fill('Edición sin guardar')
    await detail(page)
    await btn(page, 'Cancelar operación').click()
    await expect(page.getByRole('dialog')).toContainText('borrador local nuevo')
    await btn(page, 'Cancelar operación').click()
    await expect(page.getByText(/Operación cancelada. Tus cambios siguen/)).toBeVisible()
    await btn(page, ads ? 'Publicidad' : 'Publicaciones').click()
    await expect(field).toHaveValue('Edición sin guardar')
    expect(fixture.requests.some(r => r.path === '/operations')).toBe(false)
    await btn(page, 'Guardar borrador').click()
    await expect(page.getByText('Borrador guardado en Actividad.')).toBeVisible()
    const saved = fixture.requests.find(r => r.path === '/operations')!.body
    expect(saved.id).not.toBe(data.operation.id)
    expect(saved).toMatchObject({ revision: 0, review: false })
    expect(ads ? saved.arguments.name : saved.post.text).toBe('Edición sin guardar')
    expect(fixture.docs.get(data.operation.id)?.operation.state).toBe('cancelled')
    expect(fixture.requests.some(r => r.path.endsWith('/confirm'))).toBe(false)
    expect(fixture.broken).toEqual([])
  })
}
