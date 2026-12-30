import { test, expect, type Page, type Locator } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const base = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3001'
const artifacts = process.env.CLARIN_TEMPLATES_QA_EVIDENCE_DIR
const library = '/dashboard/documents'
const editor = library + '/studio-test'
const starterName = 'Certificado de participación'
const button = (page: Page | Locator, name: string) => page.getByRole('button', { name, exact: true })
const errors = new WeakMap<Page, string[]>()

async function capture(page: Page, name: string) {
  if (artifacts) await page.screenshot({ path: resolve(artifacts, 'studio-' + name + '.png'), animations: 'disabled' })
}

async function reviewedJPEG(review: Locator) {
  const image = review.getByRole('img', { name: 'Copia JPEG para Estudio Meta' })
  const result = await image.evaluate(async (node: HTMLImageElement) => {
    const blob = await (await fetch(node.src)).blob()
    const data = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result).split(',')[1])
      reader.onerror = () => reject(reader.error)
      reader.readAsDataURL(blob)
    })
    return { width: node.naturalWidth, height: node.naturalHeight, data }
  })
  return { width: result.width, height: result.height, bytes: Buffer.from(result.data, 'base64') }
}

type PageLayer = { type: string; text?: string; elementName: string; editorLocked?: boolean; objectId: string }
type Template = {
  id: string; account_id: string; name: string; revision: number; description?: string; updated_at?: string; page_width: number; page_height: number; page_orientation: string
  canvas_json: { fabricJson?: { objects: PageLayer[] } }; thumbnail_url: string; fields_used: string[]
}

async function mockDocuments(page: Page, options: { narrowName?: boolean } = {}) {
  let row: Template = {
    id: 'studio-test', account_id: 'sample', name: 'Página en blanco', revision: 1, page_width: 210, page_height: 297, page_orientation: 'portrait',
    canvas_json: {}, thumbnail_url: '', fields_used: [],
  }
  let jpeg: Buffer | undefined
  const writes: Template[] = []
  const meta = {
    publish: false, ready: true, error: 0, hold: undefined as Promise<void> | undefined,
    calls: [] as string[], headers: [] as string[], uploads: [] as Buffer[], envelopes: [] as string[],
  }
  const fail = { list: false, open: false, save: false }
  await page.addInitScript(() => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:auth_refreshed_at', String(Date.now()))
  })
  await page.routeWebSocket(/\/ws(?:\?|$)/, ws => ws.onMessage(() => {}))
  await page.route('https://**', route => route.fulfill({ body: '', contentType: 'text/css' }))
  await page.route('**/api/**', async route => {
    const req = route.request(), path = new URL(req.url()).pathname
    const reply = (data: object, status = 200) => route.fulfill({ json: { success: status < 400, ...data }, status })
    if (path === '/api/me') return reply({ user: {
      id: 'sample-person', username: 'taller', display_name: 'Diseño de prueba', role: 'user', account_id: 'sample',
      account_name: 'Cuenta de prueba', is_admin: false, is_super_admin: false, subscription_active: true,
      permissions: meta.publish ? ['documents', 'meta', 'meta.publish'] : ['documents'],
    }, accounts: [], session: {
      scope: 'studio-proof', account_id: 'sample', idle_timeout_minutes: 180, server_now: new Date().toISOString(),
      idle_expires_at: new Date(Date.now() + 10_800_000).toISOString(), absolute_expires_at: new Date(Date.now() + 86_400_000).toISOString(),
    } })
    if (path.startsWith('/api/meta')) {
      meta.calls.push(req.method() + ' ' + path)
      meta.headers.push(req.headers()['x-requested-with'])
      if (path === '/api/meta' && req.method() === 'GET') {
        return reply({ account_id: 'sample', user_id: 'sample-person', ready: true, media_ready: meta.ready, can_publish: meta.publish })
      }
      if (path !== '/api/meta/assets' || req.method() !== 'POST') return reply({}, 400)
      const body = req.postDataBuffer()!
      const start = body.indexOf(Buffer.from([255, 216, 255])), end = body.lastIndexOf(Buffer.from([255, 217])) + 2
      const file = body.subarray(start, end)
      meta.uploads.push(file)
      meta.envelopes.push(Buffer.concat([body.subarray(0, start), body.subarray(end)]).toString())
      await meta.hold
      if (meta.error) return reply({ error: 'No se aceptó la imagen.' }, meta.error)
      const id = '10000000-0000-4000-8000-000000000019'
      return reply({ asset: { id, kind: 'image', size: file.length, url: 'asset:' + id + '.jpg' } })
    }
    if (path === '/api/custom-fields/' || path === '/api/custom-fields') return reply({ fields: [
      { id: 'custom-1', name: 'Notas', slug: 'notas' }, { id: 'custom-2', name: 'Sede', slug: 'sede' },
    ] })
    if (path === '/api/document-templates/assets') {
      const body = req.postDataBuffer()!
      jpeg = body.subarray(body.indexOf(Buffer.from([255, 216, 255])), body.lastIndexOf(Buffer.from([255, 217])) + 2)
      return reply({ proxy_url: '/api/media/file/test/thumbnail.jpg' })
    }
    if (path === '/api/media/file/test/thumbnail.jpg') return route.fulfill({ body: jpeg, contentType: 'image/jpeg' })
    if (!path.startsWith('/api/document-templates')) return reply({ version: 'test' })
    if (req.method() === 'PUT' || req.method() === 'POST') {
      if (fail.save) return reply({ error: 'La versión ha cambiado.', template: row }, 409)
      const body = req.postDataJSON() as Template
      writes.push(body)
      row = { ...row, ...body, revision: row.revision + 1, updated_at: '2026-10-20T12:00:00Z' }
      if (options.narrowName && req.method() === 'POST') {
        // Emulate a saved design with room for the brief example but not
        // the long one. Font metrics differ across Linux, macOS and Windows.
        row = structuredClone(row)
        const name = row.canvas_json.fabricJson!.objects.find(item => item.elementName === 'Nombre completo')
        if (name) Object.assign(name, { left: 161, width: 272 })
      }
      return reply({ template: row }, req.method() === 'POST' ? 201 : 200)
    }
    if (path === '/api/document-templates') {
      if (fail.list) return reply({ error: 'No se pudo cargar la biblioteca.' }, 503)
      const search = new URL(req.url()).searchParams.get('q') || ''
      const templates = writes.length && row.name.toLowerCase().includes(search.toLowerCase()) ? [{ ...row, canvas_json: {} }] : []
      return reply({ templates, total: templates.length, next_cursor: '' })
    }
    return fail.open ? reply({ error: 'No se pudo abrir la plantilla.' }, 503) : reply({ template: row })
  })
  return { writes, fail, meta }
}

async function visit(page: Page, path: string) {
  await page.goto(base + path, { waitUntil: 'domcontentloaded', timeout: 90_000 })
  // The Next dev badge otherwise intercepts the first touch action in Chromium.
  await page.addStyleTag({ content: 'nextjs-portal { display:none !important }' })
}

async function ready(page: Page) {
  await expect(button(page, 'Guardar')).toBeEnabled({ timeout: 25_000 })
  await expect(page.locator('canvas.upper-canvas')).toBeVisible()
  await page.addStyleTag({ content: 'nextjs-portal { display:none !important }' })
}

async function createCertificate(page: Page) {
  await visit(page, library)
  await button(page, 'Diseñar con ' + starterName).click()
  await expect(page.getByLabel('Nombre', { exact: true })).toBeFocused()
  await capture(page, 'elegir-paleta')
  await button(page, 'Crear y diseñar').click()
  await page.waitForURL(base + editor, { timeout: 90_000 })
  await ready(page)
}

async function inspectLayer(page: Page, name: string) {
  const inspector = page.getByRole('complementary', { name: 'Propiedades y capas' })
  await inspector.getByRole('button', { name: /^Capas \(/ }).click()
  await button(inspector.getByRole('tree', { name: 'Capas del documento' }), name).click()
  await button(inspector, 'Propiedades').click()
  return inspector
}

async function workspaceFits(page: Page) {
  return page.locator('.clarin-document-editor').evaluate(element => {
    const canvas = element.querySelector('canvas.upper-canvas')!
    const host = canvas.parentElement!.parentElement!
    const scene = canvas.getBoundingClientRect(), frame = host.getBoundingClientRect()
    const viewport = element.getBoundingClientRect()
    const toolbar = element.querySelector('[data-document-toolbar]')!.getBoundingClientRect()
    const controls = [...element.querySelectorAll('[data-document-toolbar] button, header button, [aria-label="Acciones de selección"] button')]
    return document.documentElement.scrollWidth <= innerWidth + 1 && scene.width > 100 && scene.height > 100
      && Math.abs(scene.width - frame.width) <= 1 && Math.abs(scene.height - frame.height) <= 1
      && scene.left >= viewport.left - 1 && scene.right <= viewport.right + 1 && toolbar.height <= 64
      && controls.every(control => {
        const rect = control.getBoundingClientRect()
        return rect.left >= viewport.left - 1 && rect.right <= viewport.right + 1
      })
  })
}

test.describe('Plantillas · estudio con API local simulada', () => {
  test.skip(process.env.CLARIN_TEMPLATES_STUDIO_QA !== '1', 'requires a local frontend with mocked session and API')
  test.use({ viewport: { width: 1440, height: 920 }, contextOptions: { reducedMotion: 'reduce' } })
  test.beforeEach(async ({ page }) => {
    if (!['localhost', '127.0.0.1'].includes(new URL(base).hostname)) throw new Error('Only isolated loopback browser QA')
    test.setTimeout(180_000)
    page.setDefaultTimeout(45_000)
    const detected: string[] = []
    errors.set(page, detected)
    page.on('pageerror', event => detected.push(event.message))
  })
  test.afterEach(({ page }) => expect(errors.get(page)).toEqual([]))

  test('recorre la galería por categorías en un teléfono y personaliza un diploma en escritorio', async ({ page }) => {
    const { writes } = await mockDocuments(page)
    await visit(page, library)
    const gallery = page.getByRole('region', { name: 'Diseños de inicio' })
    await expect(gallery.getByRole('button', { name: /^Diseñar con / })).toHaveCount(8)
    await capture(page, 'galeria')
    for (const width of [320, 390, 768, 1440]) {
      await page.setViewportSize({ width, height: 866 })
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1)).toBe(true)
      await button(gallery, 'Redes').click()
      await expect(gallery.getByRole('button', { name: /^Diseñar con / })).toHaveCount(3)
      if (width === 390) {
        await button(gallery, 'Diseños siguientes').click()
        await expect(button(gallery, 'Diseñar con Feria del libro')).toBeInViewport()
        await capture(page, 'redes-movil')
        await button(gallery, 'Diseños anteriores').click()
        await expect(button(gallery, 'Diseñar con Ciclo de charlas')).toBeInViewport()
        await button(gallery, 'Diseñar con Ciclo de charlas').click()
        const chooser = page.getByRole('dialog', { name: 'Nueva plantilla' })
        await expect(chooser).toContainText('1080 × 1080 px')
        await expect(chooser).toContainText('PNG o JPEG')
        await expect(chooser).not.toContainText('campos dinámicos')
        await expect(button(chooser, 'Crear y diseñar')).toBeInViewport()
        await button(chooser, 'Cancelar').click()
      }
      await button(gallery, 'Impresión').click()
      await expect(gallery.getByRole('button', { name: /^Diseñar con / })).toHaveCount(5)
      await button(gallery, 'Todos').click()
    }
    await button(gallery, 'Ocultar diseños').click()
    await expect(gallery.getByRole('button', { name: /^Diseñar con / })).toHaveCount(0)
    await button(gallery, 'Mostrar diseños').click()
    await button(gallery, 'Impresión').click()
    await capture(page, 'impresion')
    await button(gallery, 'Diseñar con Diploma de mérito').click()
    await expect(page.getByRole('dialog', { name: 'Nueva plantilla' })).toContainText('campos dinámicos')
    await button(page, 'Crear y diseñar').click()
    await ready(page)
    expect(writes).toHaveLength(1)
    expect(writes[0].fields_used).toEqual(['nombre_completo', 'fecha_actual'])
    await button(page, 'Vista previa').click()
    const dialog = page.getByRole('dialog', { name: 'Vista previa' })
    await expect(dialog.getByRole('img', { name: /Datos de ejemplo/ })).toBeVisible()
    await expect(dialog.getByRole('region', { name: 'Revisión antes de imprimir' })).toHaveCount(0)
    await capture(page, 'diploma')
    expect(JSON.stringify(writes)).not.toContain('Rivera Modelo')
  })

  for (const [title, height] of [['Ciclo de charlas', 1080], ['Taller de cerámica', 1350], ['Feria del libro', 1920]] as const) {
    test('descarga PNG y JPEG en formato de redes sin publicar ni cargar datos de contacto · ' + title, async ({ page }) => {
      const { writes, meta } = await mockDocuments(page)
      await visit(page, library)
      const gallery = page.getByRole('region', { name: 'Diseños de inicio' })
      await button(gallery, 'Redes').click()
      if (height === 1080) await capture(page, 'redes')
      await button(gallery, 'Diseñar con ' + title).click()
      await expect(page.getByRole('dialog', { name: 'Nueva plantilla' })).toContainText('PNG o JPEG')
      await button(page, 'Crear y diseñar').click()
      await ready(page)
      expect(writes[0].fields_used).toEqual([])
      await capture(page, 'redes-' + height)
      await button(page, 'Vista previa').click()
      const proof = page.getByRole('dialog', { name: 'Vista previa' })
      await expect(proof.getByRole('img', { name: 'Vista previa · ' + title })).toBeVisible()
      await expect(proof.getByRole('button', { name: /Nombre largo|Datos de ejemplo|Marcadores/ })).toHaveCount(0)
      await button(proof, 'Volver al editor').click()
      await button(page, 'Exportar').click()
      const dialog = page.getByRole('dialog', { name: 'Exportar documento' })
      const dimensions = '1080 × ' + height + ' px'
      for (const format of ['PNG', 'JPEG']) {
        await button(dialog, format).click()
        const preset = button(dialog, 'Redes · ' + dimensions)
        await expect(preset).toHaveAttribute('aria-pressed', 'false')
        await preset.click()
        await expect(preset).toHaveAttribute('aria-pressed', 'true')
        const download = button(dialog, 'Descargar')
        await expect(download).toBeEnabled({ timeout: 30_000 })
        await expect(dialog.getByRole('img', { name: /Vista previa del archivo/ })).toBeVisible()
        if (format === 'PNG') await capture(page, 'descargar-' + height)
        const [file] = await Promise.all([page.waitForEvent('download'), download.click()])
        const bytes = readFileSync(await file.path())
        expect(bytes.subarray(0, 2).toString('hex')).toBe(format === 'PNG' ? '8950' : 'ffd8')
        const size = await page.evaluate(async encoded => {
          const image = await createImageBitmap(new Blob([Uint8Array.from(atob(encoded), c => c.charCodeAt(0))]))
          const result = [image.width, image.height]
          image.close()
          return result
        }, bytes.toString('base64'))
        expect(size).toEqual([1080, height])
        if (artifacts) await file.saveAs(resolve(artifacts, 'redes-' + height + (format === 'PNG' ? '.png' : '.jpg')))
      }
      expect(writes).toHaveLength(1)
      expect(meta.calls).toHaveLength(0)
    })
  }

  test('filtra fuentes, navega con flechas y conserva la tipografía al reabrir el certificado', async ({ page }) => {
    const { writes } = await mockDocuments(page)
    await createCertificate(page)
    const inspector = await inspectLayer(page, 'Nombre completo')
    const font = (name: string) => button(inspector, 'Fuente ' + name)
    await font('Times New Roman').click()
    const search = page.getByRole('combobox', { name: 'Buscar fuente' })
    await expect(search).toBeFocused()
    await search.fill('No hay esta fuente')
    await search.press('Enter')
    await expect(page.getByRole('status').filter({ hasText: 'Sin resultados' })).toBeVisible()
    await search.fill('neW')
    await expect(page.getByRole('option', { name: 'Courier New' })).toBeEnabled()
    await expect(page.getByRole('listbox', { name: 'Fuentes' }).getByRole('option')).toHaveCount(2)
    await search.press('ArrowDown')
    const next = page.getByRole('option', { name: 'Courier New' })
    await expect(search).toHaveAttribute('aria-activedescendant', (await next.getAttribute('id'))!)
    await capture(page, 'tipografia')
    await search.press('Enter')
    await expect(font('Courier New')).toBeFocused()
    await font('Courier New').click()
    await expect(search).toHaveValue('')
    await search.press('Escape')
    await expect(font('Courier New')).toBeFocused()
    expect(writes).toHaveLength(1)
    await button(page, 'Guardar').click()
    await expect.poll(() => writes.length).toBe(2)
    expect(writes[1].canvas_json.fabricJson?.objects.find(item => item.elementName === 'Nombre completo')).toMatchObject({ fontFamily: 'Courier New' })
    await visit(page, editor)
    await ready(page)
    await inspectLayer(page, 'Nombre completo')
    await expect(font('Courier New')).toBeVisible()
  })

  test('cambia el campo por teclado, cancela y guarda una frase con Ctrl+S y la vuelve a abrir', async ({ page }) => {
    const { writes, meta } = await mockDocuments(page)
    await createCertificate(page)
    const inspector = await inspectLayer(page, 'Nombre completo')
    await button(inspector, 'Nombre completo Cambiar campo').click()
    const search = page.getByRole('textbox', { name: 'Buscar campo' })
    await expect(search).toBeFocused()
    await search.fill('dni')
    await search.press('Enter')
    await expect(page.getByRole('dialog', { name: 'Campos dinámicos' })).toHaveCount(1)
    await expect(page.getByRole('button', { name: /DNI.*\{\{dni\}\}/ })).toBeEnabled()
    await capture(page, 'cambiar-campo')
    await search.press('Enter')
    await expect(button(inspector, 'DNI Cambiar campo')).toBeVisible()
    await button(page, 'Deshacer').click()
    await inspectLayer(page, 'Nombre completo')
    await button(inspector, 'Usar en una frase').click()
    const edit = page.getByRole('dialog', { name: 'Editar texto y campos' })
    const text = edit.getByRole('textbox', { name: 'Texto con campos' })
    await text.fill('Descartar')
    await page.keyboard.press('Escape')
    await expect(edit).toHaveCount(0)
    await button(inspector, 'Usar en una frase').click()
    await expect(text).toHaveValue('{{nombre_completo}}')
    await text.fill('Para {{nombre_completo}} · ')
    await edit.getByLabel('Insertar campo').selectOption({ label: 'Notas (personalizado)' })
    const phrase = 'Para {{nombre_completo}} · {{personalizado:notas}}'
    await expect(text).toHaveValue(phrase)
    await capture(page, 'una-frase')
    await text.press('Control+s')
    await expect(edit).toHaveCount(0)
    await expect.poll(() => writes.length).toBe(2)
    expect(writes[1].fields_used).toEqual(['nombre_completo', 'personalizado:notas', 'fecha_actual'])
    expect(writes[1].canvas_json.fabricJson!.objects.find(layer => layer.text === phrase)).toMatchObject({ isDynamic: false, fieldName: '' })
    await expect(page.getByText('Cambios sin guardar', { exact: true })).toHaveCount(0)
    await visit(page, editor)
    await ready(page)
    await inspectLayer(page, phrase)
    await button(inspector, 'Editar texto y campos').click()
    await expect(text).toHaveValue(phrase)
    await text.fill('{{dni}}')
    await button(edit, 'Aplicar').click()
    await expect(button(inspector, 'DNI Cambiar campo')).toBeVisible()
    await button(page, 'Guardar').click()
    await expect.poll(() => writes.length).toBe(3)
    expect(writes[2].fields_used).toEqual(['dni', 'fecha_actual'])
    expect(meta.calls).toHaveLength(0)
  })

  test('revisa el nombre largo, selecciona la capa correcta y guarda un formato de fecha real', async ({ page }) => {
    const { writes } = await mockDocuments(page, { narrowName: true })
    await createCertificate(page)
    await button(page, 'Vista previa').click()
    const proof = page.getByRole('dialog', { name: 'Vista previa' })
    await button(proof, 'Nombre largo').click()
    await expect(proof.getByRole('img', { name: /Nombre largo/ })).toBeVisible()
    const check = proof.getByRole('region', { name: 'Revisión antes de imprimir' })
    await expect(check).toContainText('El texto ocupa')
    await capture(page, 'preimpresion')
    await button(check, 'Ir a capa Nombre completo').click()
    await expect(button(page, 'Nombre completo Cambiar campo')).toBeVisible()
    await expect(proof).toHaveCount(0)
    await expect(button(page, 'Deshacer')).toBeDisabled()
    const inspector = await inspectLayer(page, 'Fecha actual')
    const format = inspector.locator('select').filter({ has: page.locator('option[value="datetime"]') })
    await format.selectOption('date')
    const preset = inspector.getByLabel('Formato de fecha', { exact: true })
    await expect(preset).not.toHaveValue(/date_long_es|datetime_short/)
    await preset.selectOption('custom')
    const pattern = inspector.getByLabel('Patrón de fecha')
    await pattern.fill('yyyy-MM-dd')
    await pattern.press('Control+s')
    await expect.poll(() => writes.length).toBe(2)
    expect(writes[1].canvas_json.fabricJson!.objects.find(layer => layer.elementName === 'Fecha actual'))
      .toMatchObject({ fieldFormat: { type: 'date', datePreset: 'yyyy-MM-dd' } })
    expect(JSON.stringify(writes)).not.toMatch(/Rivera Modelo|Montenegro/)
  })

  test('Ir a capa respeta el bloqueo del grupo que contiene el campo', async ({ page }) => {
    const { writes } = await mockDocuments(page, { narrowName: true })
    await createCertificate(page)
    const inspector = page.getByRole('complementary', { name: 'Propiedades y capas' })
    await inspector.getByRole('button', { name: /^Capas \(/ }).click()
    const tree = inspector.getByRole('tree', { name: 'Capas del documento' })
    await button(tree, 'Nombre completo').click()
    await button(tree, 'Línea izquierda').click({ modifiers: ['Control'] })
    await page.keyboard.press('Control+g')
    await button(tree, 'Bloquear Grupo').click()
    await expect(button(tree, 'Mover capa Grupo')).toBeDisabled()
    await button(page, 'Vista previa').click()
    const proof = page.getByRole('dialog', { name: 'Vista previa' })
    await button(proof, 'Nombre largo').click()
    await button(proof, 'Ir a capa Nombre completo').click()
    await expect(inspector.getByTitle('Grupo', { exact: true })).toBeVisible()
    await expect(button(inspector, 'Nombre completo Cambiar campo')).toHaveCount(0)
    await button(inspector, 'Desbloquear capa').click()
    await expect(button(inspector, 'Bloquear capa')).toBeEnabled()
    expect(writes).toHaveLength(1)
  })

  test('keeps example data transient, reorders layers and preserves locks and history', async ({ page }) => {
    const { writes, meta } = await mockDocuments(page)
    await createCertificate(page)
    const layers = writes[0].canvas_json.fabricJson!.objects
    const openLayers = button(page, 'Capas (' + layers.length + ')')
    expect(writes).toHaveLength(1)
    expect(writes[0].fields_used).toEqual(['nombre_completo', 'fecha_actual'])
    expect(writes[0].page_orientation).toBe('landscape')
    await expect(openLayers).toBeVisible()
    await capture(page, 'certificado')
    await button(page, 'Vista previa').click()
    const proof = page.getByRole('dialog', { name: 'Vista previa' })
    await expect(proof.getByRole('img', { name: /Datos de ejemplo/ })).toBeVisible()
    await expect(button(proof, 'Guardar en Estudio Meta')).toHaveCount(0)
    expect(meta.calls).toHaveLength(0)
    await capture(page, 'muestra')
    await button(proof, 'Nombre largo').click()
    await expect(proof.getByRole('img', { name: /Nombre largo/ })).toBeVisible()
    await capture(page, 'nombre-largo')
    await page.keyboard.press('Escape')
    await expect(button(page, 'Vista previa')).toBeFocused()
    await expect(button(page, 'Deshacer')).toBeDisabled()
    await button(page, 'Aplicar paleta Jade').click()
    await expect(button(page, 'Aplicar paleta Jade')).toHaveAttribute('aria-pressed', 'true')
    await button(page, 'Deshacer').click()
    await expect(button(page, 'Aplicar paleta Marino y oro')).toHaveAttribute('aria-pressed', 'true')
    await expect(button(page, 'Deshacer')).toBeDisabled()
    await openLayers.click()
    const tree = page.getByRole('tree', { name: 'Capas del documento' })
    const first = 'DIRECCIÓN ACADÉMICA', second = 'FECHA DE EMISIÓN'
    await button(tree, first).click()
    await button(tree, second).click({ modifiers: ['Control'] })
    await expect(tree.getByRole('treeitem', { selected: true })).toHaveCount(2)
    await button(tree, 'Fecha actual').click({ modifiers: ['Shift'] })
    await expect(tree.getByRole('treeitem', { selected: true })).toHaveCount(3)
    await button(page, 'Alinear y distribuir').click()
    await expect(page.getByRole('menuitem', { name: 'Distribuir horizontalmente' })).toBeEnabled()
    await capture(page, 'distribuir')
    await page.keyboard.press('Escape')
    await page.keyboard.press('Shift+Digit2')
    const zoom = page.getByTitle('Restablecer zoom al 100%')
    const detail = await zoom.innerText()
    await page.keyboard.press('Shift+Digit1')
    await expect(zoom).not.toHaveText(detail)
    await button(tree, first).click()
    const handle = button(tree, 'Mover capa ' + first)
    const top = await handle.boundingBox(), target = await button(tree, second).boundingBox()
    await page.mouse.move(top!.x + 8, top!.y + 12)
    await page.mouse.down()
    await page.mouse.move(target!.x + 11, target!.y + 12, { steps: 12 })
    await expect(tree).toHaveAttribute('data-layer-dragging', 'true')
    await capture(page, 'mover-capa')
    await page.mouse.up()
    await expect(tree.locator('[data-layer-row]').nth(2)).toContainText(first)
    await button(tree, 'Bloquear ' + first).click()
    await expect(handle).toBeDisabled()
    await expect(button(page, 'Duplicar')).toBeDisabled()
    await button(page, 'Guardar').click()
    await expect(page.getByText('Guardado', { exact: true })).toBeVisible()
    expect(writes).toHaveLength(2)
    expect(writes[1].canvas_json.fabricJson!.objects.at(-3)).toMatchObject({ elementName: first, editorLocked: true })
    expect(JSON.stringify(writes)).not.toMatch(/Alex|example\.test/)
    await visit(page, editor)
    await ready(page)
    await openLayers.click()
    await button(tree, 'Desbloquear ' + first).click()
    await button(tree, 'Nombre completo').click()
    await capture(page, 'capas')
    await button(page, 'Diseños').click()
    await button(page, 'Diseñar con Ficha de inscripción').click()
    await button(page, 'Usar este diseño').click()
    await expect(page.getByRole('dialog', { name: 'Reemplazar diseño de página' })).toBeVisible()
    await button(page, 'Cancelar').click()
    await expect(openLayers).toBeVisible()
    await button(page, 'Usar este diseño').click()
    await button(page, 'Reemplazar diseño').click()
    await expect(page.getByText('210 × 297 mm', { exact: true }).first()).toBeVisible()
    await expect(page.getByLabel('Nombre de la plantilla')).toHaveValue(starterName)
    await button(page, 'Deshacer').click()
    await expect(openLayers).toBeVisible()
    await expect(button(page, 'Rehacer')).toBeEnabled()
    await button(page, 'Rehacer').click()
    await expect(openLayers).toHaveCount(0)
    await page.getByLabel('Nombre de la plantilla').fill('Ficha de inscripción')
    await capture(page, 'ficha')
    await button(page, 'Guardar').click()
    await expect.poll(() => writes.length).toBe(3)
    expect(writes[2]).toMatchObject({ page_width: 210, page_height: 297, page_orientation: 'portrait' })
    expect(writes[2].fields_used).toContain('email')
    await expect(page.getByText('Guardado', { exact: true })).toBeVisible()
    await button(page, 'Volver a plantillas').click()
    await page.waitForURL(base + library, { timeout: 90_000 })
    await expect(page.getByRole('article')).toHaveCount(1, { timeout: 25_000 })
    await capture(page, 'biblioteca')
  })

  test('Estudio Meta guarda únicamente el JPEG revisado y conserva los cambios locales al cancelar', async ({ page }) => {
    const { writes, meta } = await mockDocuments(page)
    meta.publish = true
    await createCertificate(page)
    await button(page, 'Aplicar paleta Jade').click()
    await button(page, 'Vista previa').click()
    const proof = page.getByRole('dialog', { name: 'Vista previa' })
    const trigger = button(proof, 'Guardar en Estudio Meta')
    await button(proof, 'Nombre largo').click()
    await expect(proof.getByRole('img', { name: /Nombre largo/ })).toBeVisible()
    await expect(trigger).toBeEnabled()
    expect(meta.calls).toHaveLength(0)
    await capture(page, 'meta-entrada')
    await trigger.click()
    const review = page.getByRole('dialog', { name: 'Guardar en Estudio Meta' })
    const save = button(review, 'Guardar copia privada')
    await expect(save).toBeEnabled({ timeout: 35_000 })
    await expect(review).toContainText('Los marcadores quedarán visibles')
    await expect(review).toContainText('cuota de almacenamiento')
    await capture(page, 'meta-revision')
    await button(review, 'Examinar JPEG al 100 %').click()
    await button(review, 'Ajustar JPEG').click()
    await page.keyboard.press('Escape')
    await expect(trigger).toBeFocused()
    await expect(proof.getByRole('img', { name: /Nombre largo/ })).toBeVisible()
    expect(meta.uploads).toHaveLength(0)
    await trigger.click()
    await expect(save).toBeEnabled({ timeout: 35_000 })
    await expect(review.getByRole('radio', { name: 'Original' })).toBeChecked()
    const reviewed = await reviewedJPEG(review)
    const bytes = reviewed.bytes
    expect(bytes.length).toBeLessThanOrEqual(8 * 1024 * 1024)
    expect(reviewed.width * reviewed.height).toBeLessThanOrEqual(16_000_000)
    expect(reviewed.width).toBeGreaterThan(3000)
    await page.setViewportSize({ width: 320, height: 700 })
    await expect(save).toBeInViewport()
    expect(await review.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    await capture(page, 'meta-movil')
    let release!: () => void
    meta.hold = new Promise(resolve => { release = resolve })
    await save.click()
    await expect.poll(() => meta.uploads.length).toBe(1)
    await page.keyboard.press('Escape')
    await expect(review).toHaveAttribute('aria-busy', 'true')
    await expect(review.getByRole('radio', { name: /Historia/ })).toBeDisabled()
    release()
    const saved = page.getByRole('dialog', { name: 'Imagen guardada' })
    await expect(saved).toContainText('Copia privada guardada')
    await capture(page, 'meta-guardada')
    expect(Buffer.compare(meta.uploads[0], bytes)).toBe(0)
    expect(meta.calls).toEqual(['GET /api/meta', 'GET /api/meta', 'POST /api/meta/assets'])
    expect(meta.headers.every(value => value === 'Clarin-Meta-sample-sample-person')).toBe(true)
    expect(meta.envelopes[0]).toMatch(/name="file"; filename="diseno-\d{14}\.jpg"/)
    expect(meta.envelopes[0].match(/Content-Disposition/g)).toHaveLength(1)
    expect(meta.envelopes[0]).toContain('image/jpeg')
    expect(meta.envelopes[0]).not.toMatch(/Certificado|Alex|example\.test|canvas_json|nombre_completo/)
    await button(saved, 'Volver al editor').click()
    await page.setViewportSize({ width: 1440, height: 920 })
    await expect(page).toHaveURL(base + editor)
    await expect(button(page, 'Deshacer')).toBeEnabled()
    await expect(button(page, 'Aplicar paleta Jade')).toHaveAttribute('aria-pressed', 'true')
    expect(writes).toHaveLength(1)
  })

  test('Estudio Meta adapta la página completa y guarda el JPEG elegido a 320 px', async ({ page }) => {
    const { writes, meta } = await mockDocuments(page)
    meta.publish = true
    await createCertificate(page)
    await button(page, 'Aplicar paleta Jade').click()
    await button(page, 'Vista previa').click()
    await button(page, 'Nombre largo').click()
    await button(page, 'Guardar en Estudio Meta').click()
    const review = page.getByRole('dialog', { name: 'Guardar en Estudio Meta' })
    const formats = review.getByRole('group', { name: 'Formato de salida' })
    const save = button(review, 'Guardar copia privada')
    await expect(save).toBeEnabled({ timeout: 35_000 })
    const original = await reviewedJPEG(review)
    const originalRadio = formats.getByRole('radio', { name: 'Original' })
    await expect(originalRadio).toBeChecked()
    await button(review, 'Examinar JPEG al 100 %').click()
    await originalRadio.focus()
    await page.keyboard.press('ArrowRight')
    const square = formats.getByRole('radio', { name: /Cuadrado de Instagram/ })
    await expect(square).toBeChecked()
    await expect(save).toBeEnabled({ timeout: 35_000 })
    await expect(square).toBeFocused()
    await expect(button(review, 'Examinar JPEG al 100 %')).toBeEnabled()
    const first = await reviewedJPEG(review)
    expect([first.width, first.height]).toEqual([1080, 1080])
    await capture(page, 'meta-cuadrado')
    await formats.getByRole('radio', { name: /Vertical/ }).check()
    await expect(save).toBeEnabled({ timeout: 35_000 })
    const portrait = await reviewedJPEG(review)
    expect([portrait.width, portrait.height]).toEqual([1080, 1350])
    await capture(page, 'meta-vertical')
    await originalRadio.check()
    await expect(save).toBeEnabled({ timeout: 35_000 })
    expect(Buffer.compare((await reviewedJPEG(review)).bytes, original.bytes)).toBe(0)
    await page.setViewportSize({ width: 320, height: 700 })
    await formats.getByRole('radio', { name: /Historia/ }).check()
    await expect(save).toBeEnabled({ timeout: 35_000 })
    const story = await reviewedJPEG(review)
    expect([story.width, story.height]).toEqual([1080, 1920])
    expect(story.bytes.length).toBeLessThanOrEqual(8 * 1024 * 1024)
    await expect(review).toContainText('Los marcadores quedarán visibles')
    await expect(review).toContainText('1080 × 1920 px')
    await expect(save).toBeInViewport()
    expect(await formats.evaluate(field => {
      const controls = Array.from(field.querySelectorAll('label'))
      return controls.length === 4 && controls.every(control => {
        const rect = control.getBoundingClientRect()
        return rect.left >= 0 && rect.right <= innerWidth && rect.width >= 44 && rect.height >= 44
          && control.scrollWidth <= control.clientWidth + 1
      })
    })).toBe(true)
    expect(await review.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    await capture(page, 'meta-historia-320')
    expect(meta.calls).toEqual(['GET /api/meta'])
    expect(meta.uploads).toHaveLength(0)
    await save.click()
    const saved = page.getByRole('dialog', { name: 'Imagen guardada' })
    await expect(saved).toBeVisible()
    expect(meta.calls).toEqual(['GET /api/meta', 'POST /api/meta/assets'])
    expect(Buffer.compare(meta.uploads[0], story.bytes)).toBe(0)
    expect(meta.envelopes[0]).not.toMatch(/Certificado|Alex|example\.test|canvas_json|nombre_completo/)
    await button(saved, 'Volver al editor').click()
    await page.setViewportSize({ width: 1440, height: 920 })
    await expect(button(page, 'Deshacer')).toBeEnabled()
    await expect(button(page, 'Aplicar paleta Jade')).toHaveAttribute('aria-pressed', 'true')
    expect(writes).toHaveLength(1)
  })

  test('Estudio Meta informa de almacenamiento inactivo o cuota insuficiente sin cargas automáticas', async ({ page }) => {
    const { writes, meta } = await mockDocuments(page)
    meta.publish = true
    meta.ready = false
    await createCertificate(page)
    await button(page, 'Vista previa').click()
    const trigger = button(page, 'Guardar en Estudio Meta')
    await trigger.click()
    const review = page.getByRole('dialog', { name: 'Guardar en Estudio Meta' })
    await expect(review.getByRole('alert')).toContainText('aún no está disponible')
    expect(meta.uploads).toHaveLength(0)
    await button(review, 'Volver a la vista previa').click()
    meta.ready = true
    meta.error = 507
    await trigger.click()
    await button(review, 'Guardar copia privada').click()
    await expect(review.getByRole('alert')).toContainText('espacio suficiente')
    await capture(page, 'meta-cuota')
    await button(review, 'Volver a la vista previa').click()
    await expect(trigger).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(button(page, 'Vista previa')).toBeFocused()
    expect(meta.uploads).toHaveLength(1)
    expect(writes).toHaveLength(1)
  })

  test('retries list and document errors, handles empty states and preserves a conflicting draft', async ({ page }) => {
    const { fail, writes } = await mockDocuments(page)
    fail.list = true
    await visit(page, library)
    await expect(page.getByRole('alert').filter({ hasText: 'No se pudo cargar la biblioteca' })).toBeVisible({ timeout: 20_000 })
    await capture(page, 'error-biblioteca')
    fail.list = false
    await page.route('**/api/document-templates?*', route => route.fulfill({ json: { success: true } }), { times: 1 })
    await button(page, 'Reintentar').click()
    await expect(page.getByRole('alert').filter({ hasText: 'No se pudieron cargar las plantillas.' })).toBeVisible()
    await button(page, 'Reintentar').click()
    await expect(page.getByText('Tu próximo documento empieza aquí')).toBeVisible()
    await capture(page, 'vacio')
    await page.getByLabel('Buscar plantillas').fill('Sin coincidencias')
    await expect(page.getByText('No hay plantillas con esa búsqueda')).toBeVisible()
    await expect(button(page, 'Crear en blanco')).toHaveCount(0)
    fail.open = true
    await visit(page, editor)
    await expect(page.getByRole('alert').filter({ hasText: 'No se pudo abrir la plantilla' })).toBeVisible({ timeout: 20_000 })
    await capture(page, 'error-apertura')
    fail.open = false
    await button(page, 'Reintentar').click()
    await ready(page)
    await capture(page, 'lienzo-vacio')
    await button(page, 'Diseñar con Credencial de acceso').click()
    await button(page, 'Jade').click()
    await button(page, 'Usar este diseño').click()
    await expect(page.getByText('85 × 55 mm', { exact: true })).toBeVisible()
    await page.getByLabel('Nombre de la plantilla').fill('Pase al taller')
    fail.save = true
    await button(page, 'Guardar').click()
    await expect(button(page, 'Guardar como copia')).toBeVisible()
    await expect(page.getByLabel('Nombre de la plantilla')).toHaveValue('Pase al taller')
    await capture(page, 'conflicto')
    expect(writes).toHaveLength(0)
  })

  test('una escritura continua del nombre se deshace de una vez y protege el borrador', async ({ page }) => {
    const { writes } = await mockDocuments(page)
    await createCertificate(page)
    const title = page.getByLabel('Nombre de la plantilla')
    const undo = button(page, 'Deshacer')
    const redo = button(page, 'Rehacer')
    const pending = page.getByText('Cambios sin guardar', { exact: true })
    await expect(undo).toBeDisabled()
    await title.fill('Prueba local')
    await expect(pending).toBeVisible()
    await title.fill(starterName)
    await expect(pending).toHaveCount(0)
    await expect(undo).toBeDisabled()
    await title.fill('')
    await title.pressSequentially('Certificado de fotografía')
    await expect(undo).toBeEnabled()
    await expect(pending).toBeVisible()
    await undo.click()
    await expect(title).toHaveValue(starterName)
    await expect(undo).toBeDisabled()
    await expect(pending).toHaveCount(0)
    await redo.click()
    await expect(title).toHaveValue('Certificado de fotografía')
    await expect(pending).toBeVisible()
    await button(page, 'Volver a plantillas').click()
    await expect(page.getByRole('dialog', { name: 'Tienes cambios sin guardar' })).toBeVisible()
    expect(writes).toHaveLength(1)
  })

  test('Ctrl+S captura el nombre con el foco en el campo y respeta la escritura posterior', async ({ page }) => {
    const { writes } = await mockDocuments(page)
    await createCertificate(page)
    const title = page.getByLabel('Nombre de la plantilla')
    let release!: () => void
    const pending = new Promise<void>(resolve => { release = resolve })
    await page.route('**/api/document-templates/studio-test', async route => {
      if (route.request().method() === 'PUT') await pending
      await route.fallback()
    })
    const sent = page.waitForRequest(req => req.method() === 'PUT' && req.url().endsWith('/api/document-templates/studio-test'))
    try {
      await title.fill('Primer nombre')
      await title.press('Control+s')
      expect((await sent).postDataJSON().name).toBe('Primer nombre')
      await title.fill('Edición durante el guardado')
      await expect(title).toBeFocused()
    } finally {
      release()
    }
    await expect(button(page, 'Guardar')).toBeEnabled()
    await expect(title).toHaveValue('Edición durante el guardado')
    await expect(page.getByText('Cambios sin guardar', { exact: true })).toBeVisible()
    await button(page, 'Guardar').click()
    await expect.poll(() => writes.map(row => row.name)).toEqual([starterName, 'Primer nombre', 'Edición durante el guardado'])
    await expect(page.getByText('Cambios sin guardar', { exact: true })).toHaveCount(0)
    await page.reload()
    await ready(page)
    await expect(title).toHaveValue('Edición durante el guardado')
  })

  test('Guardar y continuar permite cancelar la salida, conserva la segunda edición y espera su confirmación para salir', async ({ page }) => {
    const { writes } = await mockDocuments(page)
    await createCertificate(page)
    const title = page.getByLabel('Nombre de la plantilla')
    const dialog = page.getByRole('dialog', { name: 'Tienes cambios sin guardar' })
    let pending: Promise<void>
    await page.route('**/api/document-templates/studio-test', async route => {
      if (route.request().method() === 'PUT') await pending
      await route.fallback()
    })
    const saveAndLeave = async (name: string, revision: number, cancel: boolean) => {
      let release!: () => void
      pending = new Promise<void>(resolve => { release = resolve })
      const sent = page.waitForRequest(req => req.method() === 'PUT' && req.url().endsWith('/api/document-templates/studio-test'))
      try {
        await button(page, 'Volver a plantillas').click()
        await button(dialog, 'Guardar y continuar').click()
        expect((await sent).postDataJSON()).toMatchObject({ name, expected_revision: revision })
        await expect(page).toHaveURL(base + editor)
        await expect(button(dialog, 'Guardar y continuar')).toBeDisabled()
        await expect(button(dialog, 'Descartar cambios')).toBeDisabled()
        if (cancel) {
          await button(dialog, 'Seguir editando').click()
          await expect(dialog).toHaveCount(0)
          await title.fill('Segunda versión')
          await title.press('Tab')
        }
      } finally {
        release()
      }
    }
    await title.fill('Primera versión')
    await saveAndLeave('Primera versión', 2, true)
    await expect(button(page, 'Guardar')).toBeEnabled()
    await expect(page).toHaveURL(base + editor)
    await expect(title).toHaveValue('Segunda versión')
    await expect(page.getByText('Cambios sin guardar', { exact: true })).toBeVisible()
    expect(writes.map(row => row.name)).toEqual([starterName, 'Primera versión'])
    await saveAndLeave('Segunda versión', 3, false)
    await page.waitForURL(base + library, { timeout: 90_000 })
    await expect(page.getByRole('article')).toContainText('Segunda versión')
    expect(writes.map(row => row.name)).toEqual([starterName, 'Primera versión', 'Segunda versión'])
  })

  test('fits six widths and preserves manual zoom while the sidebar, editor and Eros resize', async ({ page }) => {
    await mockDocuments(page)
    await createCertificate(page)
    const zoom = page.getByTitle('Restablecer zoom al 100%')
    const toggle = page.getByRole('button', { name: /^(Ocultar|Mostrar) panel$/ })
    for (const [width, height] of [[320, 568], [375, 812], [768, 1024], [1024, 768], [1280, 768], [1440, 920]]) {
      await page.setViewportSize({ width, height })
      await expect.poll(() => workspaceFits(page)).toBe(true)
      await capture(page, String(width))
      if (width === 320 || width === 375) {
        await button(page, 'Mostrar panel').click()
        await page.getByRole('button', { name: /^Capas \(/ }).click()
        await button(page, 'DIRECCIÓN ACADÉMICA').click()
        await button(page, 'Cerrar panel').click()
        await expect.poll(() => workspaceFits(page)).toBe(true)
        await capture(page, width + '-seleccion')
        await button(page, 'Alinear y distribuir').click()
        const menu = page.getByRole('menu')
        await expect(menu).toBeVisible()
        const bounds = await menu.boundingBox()
        expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width + 1)
        expect(bounds!.y + bounds!.height).toBeLessThanOrEqual(height + 1)
        await page.keyboard.press('Escape')
        await page.keyboard.press('Escape')
      }
    }
    await zoom.click()
    await toggle.click()
    await expect(zoom).toHaveText('100%')
    const canvasWidth = async () => (await page.locator('canvas.upper-canvas').boundingBox())!.width
    const expanded = await canvasWidth()
    await button(page, 'Colapsar menú').click()
    await expect.poll(canvasWidth).toBeGreaterThan(expanded + 50)
    await expect(zoom).toHaveText('100%')
    const collapsed = await canvasWidth()
    await page.locator('button[aria-label="Abrir Eros"]:visible').click()
    const eros = page.getByRole('region', { name: 'Asistente Eros' })
    const modes = eros.getByRole('group', { name: 'Modo de ventana' })
    const selected = modes.getByRole('button', { pressed: true })
    await expect(selected).toHaveCount(1)
    await button(modes, 'Acoplar a la derecha').click()
    await expect(selected).toHaveAccessibleName('Acoplar a la derecha')
    await expect.poll(canvasWidth).toBeLessThan(collapsed - 200)
    await expect.poll(() => workspaceFits(page)).toBe(true)
    await expect(zoom).toHaveText('100%')
    await button(page, 'Expandir menú').click()
    await expect.poll(() => workspaceFits(page)).toBe(true)
    await expect(zoom).toHaveText('100%')
    await capture(page, 'eros')
    await eros.getByTitle('Cerrar', { exact: true }).click()
    await expect.poll(() => workspaceFits(page)).toBe(true)
    await expect(zoom).toHaveText('100%')
  })
})
