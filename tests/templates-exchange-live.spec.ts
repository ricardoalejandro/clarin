import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { isolatedNativeLogin } from './helpers/isolated-native-login'

const base = new URL(process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:13001').origin
const manifest = process.env.CLARIN_STORAGE_UI_QA_MANIFEST
const library = base + '/dashboard/documents'
const download = async (page: Page, name: string) => {
  const ready = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Descargar diseño: ' + name, exact: true }).click()
  const file = await ready
  expect(await file.failure()).toBeNull()
  return JSON.parse(await readFile(await file.path(), 'utf8'))
}

// Crea dos plantillas por diseño en el almacenamiento desechable. La prueba
// utiliza el selector de archivos del navegador y la descarga real de Clarín.
test.use({ serviceWorkers: 'block', trace: 'off', video: 'off', screenshot: 'off', storageState: { cookies: [], origins: [] } })

test('cada diseño de inicio se puede descargar, importar y volver a editar sin perder capas', async ({ page }) => {
  test.skip(process.env.CLARIN_TEMPLATES_IMPORT_QA !== '1', 'Requiere una cuenta local desechable')
  test.setTimeout(300_000)
  if (!manifest || !['localhost', '127.0.0.1'].includes(new URL(base).hostname)) throw Error('Usa el laboratorio local de Plantillas')
  const { actors } = JSON.parse(await readFile(manifest, 'utf8'))
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.name))
  await page.route('**/*', route => {
    const target = new URL(route.request().url())
    if (target.origin !== base || target.pathname.startsWith('/api/meta/')) return route.abort('blockedbyclient')
    return route.continue()
  })
  const news = page.getByRole('button', { name: 'Cerrar novedades', exact: true })
  await page.addLocatorHandler(news, () => news.click())
  await isolatedNativeLogin(page, base, actors.designer ?? actors.admin_a)
  await page.goto(library)
  const gallery = page.getByRole('region', { name: 'Diseños de inicio' })
  const options = gallery.getByRole('button', { name: /^Diseñar con / })
  await expect(options.first()).toBeVisible()
  const count = await options.count()
  expect(count).toBeGreaterThanOrEqual(8)
  const run = randomUUID().slice(0, 8)
  for (let index = 0; index < count; index++) {
    await test.step('Diseño ' + (index + 1), async () => {
      await options.nth(index).click()
      const modal = page.getByRole('dialog', { name: 'Nueva plantilla' })
      const field = modal.getByLabel('Nombre', { exact: true })
      const name = (await field.inputValue()) + ' ' + run
      await field.fill(name)
      await modal.getByRole('button', { name: 'Crear y diseñar' }).click()
      await page.waitForURL(/\/dashboard\/documents\/[^/]+$/)
      const original = page.url()
      await expect(page.locator('canvas.upper-canvas')).toBeVisible({ timeout: 20_000 })
      await page.goto(library)
      const source = await download(page, name)
      expect(source.canvas_json.fabricJson.objects.length).toBeGreaterThan(0)
      const copy = { ...source, name: 'Copia ' + name }
      const imported = page.waitForResponse(response =>
        response.url() === base + '/api/document-templates/import' && response.request().method() === 'POST',
      )
      const picker = page.waitForEvent('filechooser')
      await page.getByRole('button', { name: 'Importar diseño', exact: true }).click()
      await (await picker).setFiles({ name: 'plantilla.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(copy)) })
      const result = await imported
      expect(result.status()).toBe(201)
      const { template } = await result.json()
      await expect(page.getByText('Plantilla importada.', { exact: true })).toBeVisible()
      await page.reload()
      expect(await download(page, copy.name)).toEqual(copy)
      expect(library + '/' + template.id).not.toBe(original)
      await page.goto(library + '/' + template.id)
      await expect(page.locator('canvas.upper-canvas')).toBeVisible({ timeout: 20_000 })
      await expect(page.getByRole('button', { name: 'Vista previa', exact: true })).toBeEnabled()
      await page.goto(library)
    })
  }
  expect(errors).toEqual([])
})
