import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { test, expect, type BrowserContext, type Page, type WebSocketRoute } from '@playwright/test'

// Real editor and browser gestures; HTTP/WebSocket/storage are deterministic mocks.
const baseURL = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const boardID = '10000000-0000-4000-8000-000000000901'
const linkID = 'save-races-qa'
type Element = Record<string, any>
const clone = <T,>(value: T): T => JSON.parse(JSON.stringify(value))
class SaveHarness {
  elements: Element[] = []
  sequence = 0
  holdNextAck = false
  releaseAck: (() => void) | null = null
  failUpload = false
  uploads = 0
  writes: Array<{ operationID: string; elements: Element[] }> = []
  blocked: string[] = []
  online = true
  abortedRequests = 0
  connectedRooms = 0
  private readonly sockets = new Set<WebSocketRoute>()
  private readonly operations = new Map<string, number>()
  limitCursor() {
    for (const socket of this.sockets) socket.send(JSON.stringify({
      event: 'error', code: 'rate_limited',
      data: { event: 'cursor.update', scope: 'connection', retry_after_ms: 1000 },
    }))
  }
  async disconnect() {
    this.online = false
    await Promise.all([...this.sockets].map(socket => socket.close({ code: 1001, reason: 'QA network disconnected' })))
  }
  sceneRecord() {
    return { board_id: boardID, sequence: this.sequence, editor_version: '0.18.1-clarin.9', scene_schema_version: 'excalidraw', updated_at: '2026-10-12T00:00:00Z',
      scene: { type: 'excalidraw', version: 2, source: 'clarin', elements: clone(this.elements), appState: { viewBackgroundColor: '#ffffff' }, files: {} } }
  }
  commit(operationID: string, elements: Element[]) {
    this.writes.push({ operationID, elements: clone(elements) })
    if (this.operations.has(operationID)) return this.operations.get(operationID)!
    const canonical = new Map(this.elements.map(element => [element.id, element]))
    for (const element of elements) {
      const previous = canonical.get(element.id)
      if (!previous || element.version >= previous.version) canonical.set(element.id, clone(element))
    }
    this.elements = [...canonical.values()]
    this.operations.set(operationID, ++this.sequence)
    return this.sequence
  }
  async install(context: BrowserContext, name: string, realtime = true) {
    await context.routeWebSocket(/\/ws(?:\/whiteboards\/[^?]+)?(?:\?.*)?$/, socket => {
      if (!this.online) { void socket.close({ code: 1001, reason: 'QA network disconnected' }); return }
      this.sockets.add(socket)
      socket.onClose(() => this.sockets.delete(socket))
      socket.onMessage(raw => {
        if (!this.online) return
        const message = JSON.parse(String(raw))
        if (message.event === 'sync.request') {
          this.connectedRooms += 1
          socket.send(JSON.stringify({ event: 'ack', sequence: this.sequence }))
          socket.send(JSON.stringify({ event: 'room.ready', actor: { kind: 'guest', id: name, display_name: name, access: 'edit' }, data: { actor_id: name } }))
          return
        }
        if (message.event !== 'scene.patch') return
        const sequence = this.commit(message.operation_id, message.elements)
        for (const peer of this.sockets) if (peer !== socket) peer.send(JSON.stringify({ event: 'scene.patch', sequence, operation_id: message.operation_id, data: { elements: message.elements, app_state: message.app_state || {} } }))
        const ack = JSON.stringify({ event: 'ack', sequence, operation_id: message.operation_id, data: { scene: this.sceneRecord().scene } })
        if (this.holdNextAck) { this.holdNextAck = false; this.releaseAck = () => socket.send(ack) }
        else socket.send(ack)
      })
    })
    await context.route('**/*', async route => {
      const request = route.request()
      const url = new URL(request.url())
      if (url.origin !== new URL(baseURL).origin) { this.blocked.push(url.href); await route.abort(); return }
      // Browser offline mode does not disable Playwright's fulfilled API mocks.
      // Abort them explicitly as well, so neither HTTP nor mocked WS can save.
      if (!this.online && url.pathname.startsWith('/api/')) {
        this.abortedRequests += 1
        await route.abort('internetdisconnected'); return
      }
      if (!url.pathname.startsWith('/api/')) {
        if (request.resourceType() === 'document' && process.env.PLAYWRIGHT_LOCAL_SERVER === '1') {
          const response = await route.fetch(); const headers = response.headers()
          if (headers['content-security-policy']) headers['content-security-policy'] = headers['content-security-policy'].replace("script-src 'self' 'unsafe-inline'", "script-src 'self' 'unsafe-inline' 'unsafe-eval'")
          await route.fulfill({ response, headers }); return
        }
        await route.continue(); return
      }
      const json = (body: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
      if (url.pathname === '/api/whiteboard-guest/scene') {
        if (request.method() !== 'GET') {
          const payload = request.postDataJSON()
          this.commit(payload.operation_id, payload.patch?.elements || payload.scene.elements)
          await json({ success: true, result: { scene: this.sceneRecord() } }); return
        }
        await json({ success: true, session: { id: name, display_name: name, access_level: 'edit', expires_at: '2030-01-01T00:00:00Z' }, scene: this.sceneRecord(), allow_export: true }); return
      }
      if (url.pathname === '/api/whiteboard-guest/collab-ticket') { await json(realtime ? { success: true, ticket: name } : { error: 'Simulated unavailable room' }, realtime ? 201 : 503); return }
      if (url.pathname === '/api/whiteboard-guest/assets' && request.method() === 'POST') {
        this.uploads += 1
        if (this.failUpload) { this.failUpload = false; await json({ error: 'Subida simulada interrumpida' }, 500); return }
        const fileID = /name="file_id"\r\n\r\n([^\r]+)/.exec(request.postDataBuffer()?.toString('utf8') || '')?.[1]
        await json({ success: true, asset: { id: 'asset-qa', board_id: boardID, file_id: fileID, content_type: 'image/png', kind: 'scene', filename: 'qa.png', size_bytes: 100 } }, 201); return
      }
      if (url.pathname.startsWith('/api/whiteboard-guest/assets')) { await json({ success: true, assets: [], next_cursor: null }); return }
      await json({ success: true })
    })
  }
}
async function open(page: Page) {
  await page.goto(`${baseURL}/shared/whiteboards/${linkID}`, { waitUntil: 'domcontentloaded' })
  await expect(page.getByText('Pizarra compartida', { exact: true })).toBeVisible({ timeout: 60_000 })
  await expect(page.locator('canvas.interactive')).toBeVisible({ timeout: 60_000 })
}
async function draw(page: Page, offset: number) {
  await page.getByTestId('toolbar-rectangle').check({ force: true })
  const bounds = (await page.locator('canvas.interactive').boundingBox())!
  const x = bounds.x + bounds.width * .48 + offset
  const y = bounds.y + bounds.height * .45 + offset
  await page.mouse.move(x, y); await page.mouse.down()
  await page.mouse.move(x + 65, y + 40, { steps: 4 }); await page.mouse.up()
}
async function exportedElements(page: Page): Promise<Element[]> {
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Exportar copia editable' }).click()
  const path = await (await download).path()
  const scene = JSON.parse(readFileSync(path!, 'utf8'))
  return scene.elements.filter((element: Element) => !element.isDeleted)
}
async function exportedIDs(page: Page) {
  return (await exportedElements(page)).map(element => element.id).sort()
}

function sampleElements(kind: 'text' | 'freedraw' | 'rectangle') {
  const count = { text: 1600, freedraw: 48, rectangle: 1 }[kind]
  return Array.from({ length: count }, (_, i) => {
    const base = {
      id: 'test-' + i, type: kind, x: i === 0 ? 400 : 1500 + i % 100 * 48, y: i === 0 ? 335 : 20 + Math.floor(i / 100) * 48,
      width: 24, height: 16, angle: 0, strokeColor: '#222222', backgroundColor: '#e0fcff',
      fillStyle: 'solid', strokeWidth: 1, strokeStyle: 'solid', roughness: 0, opacity: 100,
      groupIds: [], frameId: null, index: 'a0' + i.toString(36).padStart(6, '0') + '1',
      roundness: null, seed: i + 1, version: 1, versionNonce: i + 1,
      isDeleted: false, boundElements: null, updated: 1, link: null, locked: false,
    }
    if (kind === 'text') {
      const text = 'Diseño y atención al público. '.repeat(4) + i
      return { ...base, text, originalText: text, fontFamily: 2, fontSize: 16, height: 20, width: 900, lineHeight: 1.25,
        textAlign: 'left', verticalAlign: 'top', containerId: null, autoResize: true }
    }
    if (kind === 'freedraw') return {
      ...base, width: 200, height: 80, simulatePressure: false, lastCommittedPoint: null,
      points: Array.from({ length: 480 }, (_, p) => [200 * p / 479, Math.sin(p / 27) ** 2 * 80]),
      pressures: Array.from({ length: 480 }, (_, p) => (p + 1) / 481),
    }
    return base
  })
}

async function selectAllAndMove(page: Page) {
  await page.getByTestId('toolbar-selection').check({ force: true })
  const bounds = (await page.locator('canvas.interactive').boundingBox())!
  await page.mouse.click(bounds.x + 326, bounds.y + 251)
  await page.keyboard.press('Control+a')
  await page.keyboard.press('ArrowRight')
}

test.describe('guardado en navegador con transporte simulado', () => {
  test.skip(({ browserName }) => browserName !== 'chromium')
  for (const realtime of [true, false]) test('dos movimientos sucesivos de la misma figura envían solo el cambio por ' + (realtime ? 'WS' : 'PATCH'), async ({ browser }) => {
    const harness = new SaveHarness()
    harness.elements = [...sampleElements('rectangle'), { ...sampleElements('rectangle')[0], id: 'untouched', x: 700, index: 'a1' }]
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' })
    try {
      await harness.install(context, 'Invitada', realtime)
      const page = await context.newPage()
      await open(page)
      if (realtime) await expect.poll(() => harness.connectedRooms).toBeGreaterThan(0)
      const canvas = (await page.locator('canvas.interactive').boundingBox())!
      await page.mouse.click(canvas.x + 412, canvas.y + 342)
      for (const x of [401, 402]) {
        await page.keyboard.press('ArrowRight')
        await expect.poll(() => harness.elements[0].x, { timeout: 12_000 }).toBe(x)
        await expect(page.getByLabel('Guardado en Clarin')).toBeVisible()
        const info = await page.evaluate(() => (performance.getEntriesByName('clarin.whiteboard.save').at(-1) as PerformanceMeasure)?.detail)
        expect(info, 'Operación con x = ' + x).toMatchObject({ transport: realtime ? 'ws' : 'PATCH', outcome: 'confirmed', changedElements: 1 })
        expect(harness.writes.at(-1)?.elements.map(e => e.id)).toEqual(['test-0'])
      }
      expect(harness.elements[1].x).toBe(700)
      expect(harness.sequence).toBe(2)
      // One change to an existing object and one addition must travel
      // together, even if the editor mutates the first object in place.
      await page.keyboard.press('ArrowRight')
      await draw(page, 22)
      await expect.poll(() => harness.elements.length, { timeout: 15_000 }).toBe(3)
      await expect(page.getByLabel('Guardado en Clarin')).toBeVisible()
      expect(harness.elements[0].x).toBe(403)
      expect(harness.writes.at(-1)?.elements.map(e => e.id)).toEqual(['test-0', harness.elements[2].id])
      expect(harness.sequence).toBe(3)
      expect(harness.blocked).toEqual([])
    } finally { await context.close() }
  })

  for (const kind of ['text', 'freedraw'] as const) test('guarda ' + kind + ' de más de 1 MiB sin parche rechazado y conserva la edición siguiente', async ({ browser }) => {
    const harness = new SaveHarness()
    harness.elements = sampleElements(kind)
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' })
    try {
      await harness.install(context, 'Invitado')
      const page = await context.newPage()
      const errors: string[] = []
      const calls: string[] = []
      page.on('pageerror', error => errors.push(error.message))
      page.on('request', r => {
        if (new URL(r.url()).pathname === '/api/whiteboard-guest/scene' && r.method() !== 'GET') calls.push(r.method())
      })
      await open(page)
      await expect.poll(() => harness.connectedRooms).toBeGreaterThan(0)
      const originalCount = harness.elements.length
      await selectAllAndMove(page)
      for (const x of [401, 402]) {
        if (x === 402) await page.keyboard.press('ArrowRight')
        await expect.poll(() => harness.elements[0]?.x, { timeout: 25_000 }).toBe(x)
        await expect(page.getByLabel('Guardado en Clarin')).toBeVisible({ timeout: 20_000 })
        expect(harness.elements).toHaveLength(originalCount)
        const measures = await page.evaluate(() => (performance.getEntriesByName('clarin.whiteboard.save') as PerformanceMeasure[]).map(entry => entry.detail))
        if (process.env.WHITEBOARD_QA_TRACE) console.info('QA-MEASURE', JSON.stringify({ x, calls, measures }))
        expect(measures).toHaveLength(1)
        expect(measures[0]).toMatchObject({ transport: 'PUT', outcome: 'confirmed', changedElements: originalCount })
        expect(measures[0].patchBytes).toBeGreaterThan(1024 * 1024)
        expect(JSON.stringify(measures)).not.toContain('test-0')
      }
      expect(calls).toEqual(['PUT', 'PUT'])
      expect(harness.sequence).toBe(2)
      await page.reload()
      await expect(page.locator('canvas.interactive')).toBeVisible({ timeout: 30_000 })
      const exported = await exportedElements(page)
      expect(exported).toHaveLength(originalCount)
      expect(exported[0]).toMatchObject({ x: 402, type: kind, id: 'test-0' })
      if (kind === 'freedraw') expect(exported[0].pressures).toHaveLength(480)
      else expect(exported[0].text).toContain('Diseño y atención al público')
      expect(errors).toEqual([])
      expect(harness.blocked).toEqual([])
    } finally { await context.close() }
  })

  for (const failure of [400, 413, 429, 'lost-ack'] as const) test('conserva la edición más reciente ante ' + failure, async ({ browser }) => {
    const harness = new SaveHarness()
    harness.elements = sampleElements('rectangle')
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' })
    try {
      await harness.install(context, 'Invitado', false)
      const page = await context.newPage()
      const errors: string[] = []
      page.on('pageerror', error => errors.push(error.message))
      const calls: Array<{ method: string; id: string; x: number; time: number; body: string }> = []
      await page.route('**/api/whiteboard-guest/scene?*', async route => {
        const request = route.request()
        if (request.method() === 'GET') return route.fallback()
        const payload = request.postDataJSON()
        const elements = payload.patch?.elements ?? payload.scene.elements
        calls.push({ method: request.method(), id: payload.operation_id, x: elements[0].x, body: request.postData()!, time: performance.now() })
        if (calls.length > 1) return route.fallback()
        if (failure === 'lost-ack') {
          harness.commit(payload.operation_id, elements)
          await route.abort('connectionreset')
        } else if (failure === 429) {
          await route.fulfill({ status: 429, headers: { 'Retry-After': '3' }, json: { code: 'whiteboard_guest_save_rate_limited', retry_after_ms: 1200 } })
        } else {
          await route.fulfill({ status: failure, json: { code: failure === 400 ? 'invalid_whiteboard_payload' : 'whiteboard_patch_too_large' } })
        }
      })
      await open(page)
      const canvas = page.locator('canvas.interactive')
      const bounds = await canvas.boundingBox()
      await selectAllAndMove(page)
      await expect.poll(() => calls.length, { timeout: 20_000 }).toBe(1)
      const notice = page.locator('[data-whiteboard-guest-notice]')
      if (failure === 429) {
        await expect(notice).toContainText('Puedes seguir editando')
        await expect(page.getByRole('button', { name: 'Guardar ahora' })).toBeDisabled()
        if (process.env.WHITEBOARD_CAPTURE_DIR) await page.screenshot({ path: process.env.WHITEBOARD_CAPTURE_DIR + '/espera.png' })
      }
      await page.keyboard.press('ArrowRight')
      if (failure === 400 || failure === 413) {
        await expect(notice).toContainText('última versión completa')
        await page.getByRole('button', { name: 'Reintentar guardado' }).click()
      }
      await expect.poll(() => harness.elements[0].x, { timeout: 15_000 }).toBe(402)
      await expect(page.getByLabel('Guardado en Clarin')).toBeVisible({ timeout: 8_000 })
      expect(await canvas.boundingBox()).toEqual(bounds)
      expect(calls[0]).toMatchObject({ method: 'PATCH', x: 401 })
      if (failure === 'lost-ack') {
        expect(calls).toHaveLength(3)
        expect(calls[1].body).toEqual(calls[0].body)
        expect(harness.sequence).toBe(2)
      } else {
        expect(calls).toHaveLength(2)
        if (failure !== 429) expect(calls[1].method).toBe('PUT')
        else expect(calls[1].time - calls[0].time).toBeGreaterThanOrEqual(2950)
        expect(harness.sequence).toBe(1)
      }
      expect(calls.at(-1)?.id).not.toBe(calls[0].id)
      expect(calls.at(-1)?.x).toBe(402)
      expect((await exportedElements(page))[0]).toMatchObject({ id: 'test-0', x: 402 })
      expect(errors).toEqual([])
      expect(harness.blocked).toEqual([])
    } finally { await context.close() }
  })

  for (const width of [1440, 390]) test('el aviso aparece y desaparece durante un trazo sin cambiar la geometría a ' + width + ' px', async ({ browser }) => {
    test.setTimeout(100_000)
    const harness = new SaveHarness()
    const context = await browser.newContext({ viewport: { width, height: width < 600 ? 844 : 900 }, serviceWorkers: 'block' })
    try {
      await harness.install(context, 'Invitada')
      const page = await context.newPage()
      const errors: string[] = []
      page.on('pageerror', error => errors.push(error.message))
      await open(page)
      await expect.poll(() => harness.connectedRooms).toBeGreaterThan(0)
      const notice = page.locator('[data-whiteboard-realtime-status]')
      const canvas = page.locator('canvas.interactive')
      await expect(notice).toHaveCount(0)
      await expect(page.locator('.whiteboard-editor-shell > [role="status"], [data-whiteboard-guest-notice]')).toHaveCount(0, { timeout: 20_000 })
      await page.evaluate(() => document.fonts.ready)
      const bounds = (await canvas.boundingBox())!
      const original = await canvas.elementHandle()
      const sizes: number[][] = []
      for (let index = 0; index < 2; index++) {
        await page.getByTestId('toolbar-rectangle').check({ force: true })
        const x = Math.round((bounds.width - 130) / 2)
        const y = Math.round(bounds.y + bounds.height * .36) + 145 * index
        if (index === 1) {
          harness.limitCursor()
          await expect(notice).toBeVisible()
        }
        await page.mouse.move(x, y)
        await page.mouse.down()
        await page.mouse.move(x + 65, y + 40, { steps: 5 })
        if (index === 0) {
          harness.limitCursor()
          await expect(notice).toBeVisible()
          expect.soft(await canvas.boundingBox(), 'El aviso no debe desplazar el inicio del lienzo').toEqual(bounds)
          if (process.env.WHITEBOARD_CAPTURE_DIR) await page.screenshot({ path: process.env.WHITEBOARD_CAPTURE_DIR + '/aviso-' + width + '.png' })
        } else await expect(notice).toHaveCount(0, { timeout: 10_000 })
        await page.mouse.move(x + 130, y + 80, { steps: 5 })
        await page.mouse.up()
        await expect(notice).toHaveCount(0, { timeout: 10_000 })
        await expect.poll(() => harness.elements.filter(e => !e.isDeleted).length, { timeout: 20_000 }).toBe(index + 1)
        // The second gesture waits long enough for an intermediate autosave.
        // Check the final rectangle after pointerup, not its halfway position.
        await expect.poll(() => {
          const e = harness.elements.filter(element => !element.isDeleted)[index]
          return [e?.width, e?.height]
        }, { timeout: 10_000 }).toEqual([130, 80])
        const figure = harness.elements.filter(e => !e.isDeleted)[index]
        sizes.push([figure.width, figure.height])
        expect.soft(await canvas.boundingBox()).toEqual(bounds)
      }
      expect(sizes).toEqual([[130, 80], [130, 80]])
      expect(await original!.evaluate(node => node.isConnected)).toBe(true)
      expect(errors).toEqual([])
      expect(harness.blocked).toEqual([])
    } finally { await context.close() }
  })

  for (const sessions of [1, 2]) test(`ráfaga en ${sessions} sesión(es), ACK intercalado y reapertura`, async ({ browser }) => {
    test.setTimeout(150_000)
    const harness = new SaveHarness()
    const contexts: BrowserContext[] = []
    const pages: Page[] = []
    const errors: string[] = []
    try {
      for (let i = 0; i < sessions; i++) {
        const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' })
        contexts.push(context); await harness.install(context, `Persona ${i}`)
        const page = await context.newPage(); pages.push(page)
        page.on('pageerror', error => errors.push(error.message)); await open(page)
      }
      harness.holdNextAck = true
      await draw(pages[0], 0)
      await expect.poll(() => Boolean(harness.releaseAck), { timeout: 20_000 }).toBe(true)
      await draw(pages[0], 22)
      if (sessions === 2) await draw(pages[1], 88)
      harness.releaseAck!()
      await Promise.all(pages.map(async (page, i) => { for (let n = 0; n < 3; n++) await draw(page, 44 + i * 100 + n * 16) }))
      const expected = sessions === 1 ? 5 : 9
      await expect.poll(() => harness.elements.filter(element => !element.isDeleted).length, { timeout: 30_000 }).toBe(expected)
      for (const page of pages) await expect(page.getByLabel('Guardado en Clarin')).toBeVisible({ timeout: 30_000 })
      const canonicalIDs = harness.elements.filter(element => !element.isDeleted).map(element => element.id).sort()
      for (const page of pages) {
        expect(await exportedIDs(page)).toEqual(canonicalIDs)
        await page.reload({ waitUntil: 'domcontentloaded' })
        await expect(page.locator('canvas.interactive')).toBeVisible({ timeout: 60_000 })
        expect(await exportedIDs(page)).toEqual(canonicalIDs)
      }
      expect(errors).toEqual([]); expect(harness.blocked).toEqual([])
    } finally { await Promise.all(contexts.map(context => context.close())) }
  })
  test('imagen con subida fallida conserva el lienzo y reintenta sin duplicar', async ({ browser }) => {
    test.setTimeout(120_000)
    const harness = new SaveHarness(); harness.failUpload = true
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' })
    await harness.install(context, 'Imagen QA', false)
    const page = await context.newPage()
    try {
      await open(page)
      const fixture = JSON.parse(readFileSync(resolve('.codex/skills/clarin-excalidraw-development/assets/compat-fixtures/v0.18.1/image-import.excalidraw'), 'utf8'))
      const dataURL = fixture.files[fixture.elements[0].fileId].dataURL as string
      const bytes = Array.from(Buffer.from(dataURL.split(',')[1], 'base64'))
      await page.keyboard.press('Escape')
      await page.keyboard.press('1')
      const canvas = (await page.locator('canvas.interactive').boundingBox())!
      await page.mouse.move(canvas.x + canvas.width * .55, canvas.y + canvas.height * .55)
      await page.mouse.click(canvas.x + canvas.width * .55, canvas.y + canvas.height * .55)
      await page.evaluate(bytes => { const data = new DataTransfer(); data.items.add(new File([new Uint8Array(bytes)], 'qa.png', { type: 'image/png' })); document.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData: data })) }, bytes)
      await expect.poll(() => harness.uploads, { timeout: 20_000, message: 'Pasted image reaches the simulated upload' }).toBe(1)
      await expect(page.getByText('Subida simulada interrumpida')).toBeVisible({ timeout: 20_000 })
      // Excalidraw can persist its pending placeholder before resolving image bytes.
      // The failed binary must never be referenced by the canonical scene.
      expect(harness.elements.every(element => !element.fileId)).toBe(true)
      const localIDs = await exportedIDs(page); expect(localIDs).toHaveLength(1)
      await page.getByRole('button', { name: 'Guardar ahora' }).click()
      await expect(page.getByLabel('Guardado en Clarin')).toBeVisible({ timeout: 30_000 })
      expect(harness.uploads).toBe(2)
      expect(harness.elements.map(element => element.id)).toEqual(localIDs)
      expect(await exportedIDs(page)).toEqual(localIDs)
    } finally { await context.close() }
  })
  test('desconexión offline real conserva el dibujo, reconecta y reabre la escena completa', async ({ browser }) => {
    test.setTimeout(120_000)
    const harness = new SaveHarness()
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, serviceWorkers: 'block' })
    await harness.install(context, 'Offline QA')
    const page = await context.newPage()
    const errors: string[] = []
    page.on('pageerror', error => errors.push(error.message))
    try {
      await open(page)
      await expect.poll(() => harness.connectedRooms).toBeGreaterThan(0)
      await draw(page, 0)
      await expect(page.getByLabel('Guardado en Clarin')).toBeVisible({ timeout: 30_000 })
      const committedIDs = await exportedIDs(page)
      expect(committedIDs).toHaveLength(1)
      const writesBeforeOffline = harness.writes.length
      const roomsBeforeOffline = harness.connectedRooms
      await context.setOffline(true)
      await harness.disconnect()
      expect(await page.evaluate(() => navigator.onLine)).toBe(false)
      await draw(page, 95)
      await expect.poll(() => harness.abortedRequests, { timeout: 20_000 }).toBeGreaterThan(0)
      await expect(page.getByLabel('Guardado en Clarin')).toHaveCount(0)
      const localIDs = await exportedIDs(page)
      expect(localIDs).toHaveLength(2)
      expect(localIDs).toEqual(expect.arrayContaining(committedIDs))
      expect(harness.writes).toHaveLength(writesBeforeOffline)
      expect(harness.elements.map(element => element.id).sort()).toEqual(committedIDs)

      harness.online = true
      await context.setOffline(false)
      expect(await page.evaluate(() => navigator.onLine)).toBe(true)
      await expect.poll(() => harness.connectedRooms, { timeout: 30_000 }).toBeGreaterThan(roomsBeforeOffline)
      await expect(page.getByLabel('Guardado en Clarin')).toBeVisible({ timeout: 30_000 })
      expect(harness.elements.filter(element => !element.isDeleted).map(element => element.id).sort()).toEqual(localIDs)
      expect(await exportedIDs(page)).toEqual(localIDs)
      await page.reload({ waitUntil: 'domcontentloaded' })
      await expect(page.locator('canvas.interactive')).toBeVisible({ timeout: 60_000 })
      expect(await exportedIDs(page)).toEqual(localIDs)
      expect(errors).toEqual([])
      expect(harness.blocked).toEqual([])
    } finally { await context.close() }
  })
})
