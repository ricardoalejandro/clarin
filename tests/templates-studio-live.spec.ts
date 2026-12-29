import { expect, test, type Locator, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { isolatedNativeLogin } from './helpers/isolated-native-login'

const base = new URL(process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:13001').origin
const manifest = process.env.CLARIN_STORAGE_UI_QA_MANIFEST
const button = (root: Page | Locator, name: string) => root.getByRole('button', { name, exact: true })

test.use({ serviceWorkers: 'block', trace: 'off', video: 'off', screenshot: 'off', storageState: { cookies: [], origins: [] } })

// Use only disposable storage. The test creates its own private template
// and three objects without an external account or publication.
test.describe('Plantillas y biblioteca privada de Estudio Meta', () => {
  test.skip(process.env.CLARIN_TEMPLATES_META_QA !== '1', 'Requiere servidor y almacenamiento locales de prueba')
  test('recupera de la biblioteca exactamente la copia aprobada en los tres formatos', async ({ page, browser }) => {
    test.setTimeout(180_000)
    if (!manifest || !['localhost', '127.0.0.1'].includes(new URL(base).hostname)) throw Error('Usa el laboratorio local de Plantillas')
    const actor = JSON.parse(readFileSync(manifest, 'utf8')).actors.admin_a
    const uploads: string[] = []
    await page.route('**/*', route => {
      const url = new URL(route.request().url())
      if (url.origin !== base) return route.abort('blockedbyclient')
      if (url.pathname.startsWith('/api/meta/') && route.request().method() === 'POST') {
        if (url.pathname !== '/api/meta/assets') return route.abort('blockedbyclient')
        uploads.push(url.pathname)
      }
      return route.continue()
    })
    await isolatedNativeLogin(page, base, actor)
    await page.goto(base + '/dashboard/documents')
    await button(page, 'Diseñar con Certificado de participación').click()
    await page.getByLabel('Nombre', { exact: true }).fill('Comprobación de copia privada')
    await button(page, 'Crear y diseñar').click()
    await page.waitForURL(/\/dashboard\/documents\/[^/]+$/)
    const editor = page.url()
    await expect(page.locator('canvas.upper-canvas')).toBeVisible({ timeout: 20_000 })

    const anonymous = await browser.newContext({ storageState: { cookies: [], origins: [] } })
    const ids = new Set<string>()
    try {
      for (const [name, height] of [[/Cuadrado de Instagram/, 1080], [/Vertical/, 1350], [/Historia/, 1920]] as const) {
        await button(page, 'Vista previa').click()
        await button(page.getByRole('dialog', { name: 'Vista previa' }), 'Guardar en Estudio Meta').click()
        const review = page.getByRole('dialog', { name: 'Guardar en Estudio Meta' })
        const save = button(review, 'Guardar copia privada')
        await expect(save).toBeEnabled({ timeout: 35_000 })
        await review.getByRole('radio', { name }).check()
        await expect(save).toBeEnabled({ timeout: 35_000 })
        const image = review.getByRole('img', { name: 'Copia JPEG para Estudio Meta' })
        const proof = await image.evaluate(async (el: HTMLImageElement) => {
          const bytes = await (await fetch(el.src)).arrayBuffer()
          return [el.naturalWidth, el.naturalHeight, Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)))]
        })
        expect(proof.slice(0, 2)).toEqual([1080, height])
        const done = page.waitForResponse(res => res.url() === base + '/api/meta/assets' && res.request().method() === 'POST')
        await save.click()
        const response = await done
        expect(response.ok()).toBe(true)
        const { asset } = await response.json()
        expect(asset.kind).toBe('image')
        expect(asset.id).toMatch(/^[0-9a-f-]{36}$/)
        ids.add(asset.id)
        const saved = page.getByRole('dialog', { name: 'Imagen guardada' })
        await expect(saved).toContainText('Copia privada guardada')
        const url = base + '/api/meta/assets/' + asset.id
        const headers = { 'X-Requested-With': (await response.request().headerValue('x-requested-with'))! }
        const found = await page.request.post(base + '/api/meta/assets/list', { headers, data: { query: '', extensions: ['.jpg'] } })
        expect(found.ok()).toBe(true)
        expect((await found.json()).assets.some((item: { id: string }) => item.id === asset.id)).toBe(true)
        const download = await page.request.get(url, { headers, maxRedirects: 0 })
        expect(download.ok()).toBe(true)
        expect(download.headers()['content-type']).toContain('image/jpeg')
        const bytes = await download.body()
        expect(bytes.length).toBe(asset.size)
        expect(Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', Uint8Array.from(bytes))))).toEqual(proof[2])
        const blocked = await anonymous.request.get(url, { headers, maxRedirects: 0 })
        expect([401, 403, 404]).toContain(blocked.status())
        await button(saved, 'Volver al editor').click()
        await expect(page).toHaveURL(editor)
      }
      expect(ids.size).toBe(3)
      expect(uploads).toHaveLength(3)
    } finally {
      await anonymous.close()
    }
  })
})
