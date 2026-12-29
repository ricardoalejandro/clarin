import { expect, test } from '@playwright/test'
import { mockMeta } from './helpers/metaStudioFixture'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'

test('Historias de Instagram · cambiar a un perfil de creador conserva el borrador y bloquea la revisión', async ({ page }) => {
  test.setTimeout(120000)
  await page.setViewportSize({ width: 320, height: 720 })
  const fixture = await mockMeta(page, base)
  await page.route('**/api/meta/catalog?**', route => {
    const params = new URL(route.request().url()).searchParams
    if (params.get('provider') !== 'social') return route.fallback()
    return route.fulfill({ json: {
      success: true, connection: { provider: 'social', generation: params.get('generation'), can_write: true, connection_type: 'oauth' },
      catalog: { pages: [
        { id: '101', name: 'Estudio Nube', instagram_id: '301', instagram_username: 'estudionube', instagram_stories: true, tasks: ['CREATE_CONTENT'] },
        { id: '103', name: 'Perfil de creador', instagram_id: '303', instagram_username: 'artistanube', instagram_stories: false, tasks: ['CREATE_CONTENT'] },
      ] },
    } })
  })
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const choose = async (name: RegExp) => {
    await page.getByRole('button', { name: /Elegir destino/ }).click()
    await page.getByRole('dialog').getByRole('button', { name }).click()
  }
  const media = 'https://cdn.example.org/taller.jpg'
  await page.goto(base + '/dashboard/meta', { timeout: 70000 })
  await expect(button('Instagram')).toBeVisible({ timeout: 40000 })
  await button('Instagram').click()
  await choose(/estudionube/)
  await button('Historia').click()
  await page.getByLabel('URL de archivo 1').fill(media)
  await choose(/artistanube/)
  await expect(button('Historia')).toBeDisabled()
  await expect(button('Historia')).toHaveAttribute('aria-pressed', 'true')
  await expect(button('Revisar')).toBeDisabled()
  await expect(button('Revisar')).toHaveAccessibleDescription(/cuenta comercial/)
  const warning = page.getByRole('status').filter({ hasText: /cuenta comercial/ })
  await expect(warning).toBeVisible()
  expect(await warning.evaluate(el => el.scrollWidth <= el.clientWidth && el.getBoundingClientRect().right <= window.innerWidth)).toBe(true)
  await button('Guardar borrador').click()
  await expect(page.getByText('Borrador guardado en Actividad.')).toBeVisible()
  const writes = () => fixture.requests.filter(r => r.path === '/operations' && r.body)
  expect(writes().map(r => r.body.review)).toEqual([false])
  await button('Foto').click()
  await expect(button('Revisar')).toBeEnabled()
  await expect(button('Historia')).toBeDisabled()
  await choose(/estudionube/)
  await expect(warning).toHaveCount(0)
  await button('Historia').press('Enter')
  await expect(page.getByLabel('URL de archivo 1')).toHaveValue(media)
  await button('Revisar').click()
  await expect(page.getByRole('dialog')).toContainText('Revisar publicación')
  expect(writes().at(-1)?.body).toMatchObject({ review: true, post: { format: 'story', instagram_id: '301', media: [media] } })
  expect(fixture.requests.filter(r => r.path.endsWith('/confirm'))).toHaveLength(0)
  expect(fixture.broken).toEqual([])
})
