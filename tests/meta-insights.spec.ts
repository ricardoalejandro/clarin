import { expect, test, type Page } from '@playwright/test'
import { mockMeta } from './helpers/metaStudioFixture'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const checked = '2026-12-19T21:40:00Z'
test.use({ actionTimeout: 15000 })
test.setTimeout(120000)

async function open(page: Page) {
  await page.goto(base + '/dashboard/meta', { timeout: 70000 })
  await expect(button(page, 'Instagram')).toBeVisible({ timeout: 40000 })
}

async function recent(page: Page, instagram: boolean) {
  await page.route('**/api/meta/recent', route => route.fulfill({ json: {
    success: true, posts: [{
      id: instagram ? '98456789012345678' : '102_908', media_type: 'IMAGE',
      text: 'Retratos al atardecer', created_at: '2026-12-16T18:30:00Z', likes: 26, comments: 4, permalink: '',
    }],
  } }))
  await open(page)
  if (instagram) await button(page, 'Instagram').click()
  await page.getByRole('button', { name: /Elegir destino/ }).click()
  await page.getByRole('dialog').getByRole('button', { name: instagram ? /estudionube/ : /Taller Abierto/ }).click()
  const preview = button(page, 'Ver vista previa')
  if (await preview.isVisible()) await preview.click()
  await button(page, 'Ver publicaciones recientes').click()
  await expect(button(page, 'Estadísticas')).toBeVisible()
}

test('Estadísticas de Instagram · bajo demanda, sin mezclar perfiles ni persistir cifras', async ({ page }) => {
  const fixture = await mockMeta(page, base, { manager: false })
  const requests: object[] = []
  await page.route('**/api/meta/insights', route => {
    const body = route.request().postDataJSON()
    requests.push(body)
    return route.fulfill({ json: {
      success: true, generation: body.generation,
      insights: {
        ...body, instagram_id: requests.length === 1 ? '301' : '302', checked_at: checked, period: 'lifetime',
        metrics: { views: 825, viewers: 419, total_interactions: 36, saved: 0, shares: 6, unexpected: 789123 },
      },
    } })
  })
  await recent(page, true)
  expect(requests).toEqual([])
  await button(page, 'Estadísticas').click()
  await expect(page.getByText('Actividad orgánica')).toBeVisible()
  await expect(page.getByText('825', { exact: true })).toBeVisible()
  await expect(page.locator('dl').filter({ hasText: 'Veces que se guardó' }).locator('dd').filter({ hasText: /^0$/ })).toHaveCount(1)
  await expect(page.locator('time[datetime="' + checked + '"]')).toBeVisible()
  await expect(page.getByText('789123')).toHaveCount(0)
  expect(requests).toEqual([{ generation: '10000000-1000-4444-9999-000000000002', platform: 'instagram',
    page_id: '101', instagram_id: '301', post_id: '98456789012345678' }])
  expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]))).not.toContain('total_interactions')
  await button(page, 'Actualizar estadísticas').click()
  await expect(page.getByText(/Actualiza las publicaciones y vuelve/)).toBeVisible()
  await expect(page.getByText('825', { exact: true })).toHaveCount(0)
  await button(page, 'Actualizar publicaciones').click()
  await expect(button(page, 'Estadísticas')).toHaveAttribute('aria-expanded', 'false')
  expect(requests).toHaveLength(2)
  expect(fixture.broken).toEqual([])
})

test('Estadísticas de Facebook · denegación recuperable, datos ausentes y totales en móvil', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 790 })
  const fixture = await mockMeta(page, base, { manager: false })
  let count = 0
  await page.route('**/api/meta/insights', route => {
    const body = route.request().postDataJSON()
    expect(body).toMatchObject({ platform: 'facebook', page_id: '102', instagram_id: '', post_id: '102_908' })
    count++
    if (count === 1) return route.fulfill({ status: 403, json: {
      success: false, code: 'meta_provider_denied', error: 'Meta requiere permisos de análisis.',
    } })
    const metrics = count === 2 ? {} : { post_media_view: 610, post_total_media_view_unique: 498, post_reactions_like_total: 65 }
    return route.fulfill({ json: { success: true, generation: body.generation,
      insights: { ...body, checked_at: checked, period: 'lifetime', metrics } } })
  })
  await recent(page, false)
  expect(count).toBe(0)
  await button(page, 'Estadísticas').click()
  await expect(page.getByText('Meta requiere permisos de análisis.')).toBeVisible()
  await button(page, 'Volver a consultar').click()
  await expect(page.getByText(/Meta aún no ofrece estadísticas/)).toBeVisible()
  await button(page, 'Actualizar estadísticas').click()
  await expect(page.getByText('Visualizaciones totales', { exact: true })).toBeVisible()
  await expect(page.getByText(/Los totales pueden incluir anuncios/)).toBeVisible()
  await expect(page.getByText('Me asombra')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await button(page, 'Estadísticas').click()
  await expect(page.getByText('Visualizaciones totales')).toHaveCount(0)
  expect(count).toBe(3)
  expect(fixture.broken).toEqual([])
})

test('Estadísticas · permisos de lectura independientes y desactivados por defecto', async ({ page }) => {
  await mockMeta(page, base, { connected: false, manager: false })
  const requests: object[] = []
  await page.route('**/api/meta/oauth', route => {
    requests.push(route.request().postDataJSON())
    return route.fulfill({ status: 400, json: { success: false, error: 'Fin de la simulación.' } })
  })
  await open(page)
  await button(page, 'Conectar Facebook').click()
  await button(page, 'Conectar Facebook e Instagram').click()
  const dialog = page.getByRole('dialog')
  await dialog.locator('summary').filter({ hasText: 'Estadísticas de publicaciones' }).click()
  const fb = dialog.getByRole('checkbox', { name: /Estadísticas de Facebook/ })
  const ig = dialog.getByRole('checkbox', { name: /Estadísticas de Instagram/ })
  await expect(fb).not.toBeChecked()
  await expect(ig).not.toBeChecked()
  await fb.check()
  await button(page, 'Continuar con Meta').click()
  await expect(dialog.getByText('Fin de la simulación.')).toBeVisible()
  await fb.uncheck()
  await ig.check()
  await button(page, 'Continuar con Meta').click()
  await expect.poll(() => requests).toEqual([
    { provider: 'social', write: false, advanced: false, insights: { facebook: true, instagram: false } },
    { provider: 'social', write: false, advanced: false, insights: { facebook: false, instagram: true } },
  ])
})
