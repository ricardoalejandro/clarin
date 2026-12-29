import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { isolatedNativeLogin } from './helpers/isolated-native-login'

const base = 'http://127.0.0.1:13001'
const boards = base + '/api/whiteboards'
const uuid = /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i
type Actor = { id: string; account_id: string; username: string; password: string }
type Figure = { id: string; type: string; isDeleted?: boolean; x: number; y: number; width: number; height: number }
type Scene = { board_id: string; sequence: number; scene: { elements: Figure[] } }

test.use({
  serviceWorkers: 'block', trace: 'off', video: 'off', screenshot: 'off',
  storageState: { cookies: [], origins: [] }, viewport: { width: 1440, height: 900 }, acceptDownloads: true,
})

function localActor(): Actor {
  const path = process.env.CLARIN_STORAGE_UI_QA_MANIFEST
  if (process.env.PLAYWRIGHT_BASE_URL !== base || !path) throw Error('Se requiere el laboratorio local de Pizarras en 127.0.0.1:13001')
  try {
    const fixture = JSON.parse(readFileSync(path, 'utf8'))
    const actor = fixture.actors.admin_a
    if (fixture.kind === 'clarin-storage-ui-qa-v1' && ['seeded', 'ready'].includes(fixture.state) &&
      uuid.test(fixture.run_id) && uuid.test(actor.id) && uuid.test(actor.account_id) &&
      actor.username === 'storageqa-admin_a-' + fixture.run_id.slice(0, 8) &&
      actor.account_id === fixture.accounts.a.id && actor.password) return actor
  } catch { /* Do not include the private manifest in test output. */ }
  throw Error('El laboratorio requiere un admin_a sintético y activo')
}

async function readLocal(request: APIRequestContext, url: string) {
  const response = await request.get(url, { maxRedirects: 0, timeout: 10_000 })
  try {
    expect(response.status()).toBe(200)
    return await response.json()
  } finally {
    await response.dispose()
  }
}

async function drawRectangle(page: Page) {
  const tool = page.getByTestId('toolbar-rectangle')
  await tool.locator('xpath=ancestor::label[1]').click()
  await expect(tool).toBeChecked()
  const canvas = await page.locator('canvas.interactive').boundingBox()
  if (!canvas) throw Error('No se pudo localizar el lienzo')
  const x = canvas.x + canvas.width * 0.42
  const y = canvas.y + canvas.height * 0.4
  await page.mouse.move(x, y)
  await page.mouse.down()
  await page.mouse.move(x + 140, y + 100, { steps: 8 })
  await page.mouse.up()
}

// Read canonical state regardless of whether the editor saved over WS or HTTP.
async function waitForSave(page: Page, id: string, after: number, previous?: Figure) {
  let saved!: { figure: Figure; sequence: number }
  await expect.poll(async () => {
    const record: Scene = (await readLocal(page.request, boards + '/' + id + '/scene')).scene
    const elements = record.scene.elements.filter(element => !element.isDeleted)
    const figure = elements[0]
    if (record.board_id !== id || record.sequence <= after || elements.length !== 1 ||
      figure.type !== 'rectangle' || !figure.id || figure.width <= 0 || figure.height <= 0) return false
    if (previous && (figure.id !== previous.id || figure.x !== previous.x + 1 || figure.y !== previous.y ||
      figure.width !== previous.width || figure.height !== previous.height)) return false
    saved = { figure, sequence: record.sequence }
    return true
  }, { message: 'La edición no llegó a la escena persistida', timeout: 30_000, intervals: [300, 600, 1200, 2000] }).toBe(true)
  await expect(page.locator('[data-whiteboard-save-status]')).toHaveAttribute('data-whiteboard-save-status', 'saved', { timeout: 10_000 })
  return saved
}

async function verifyEditableCopy(page: Page, figure: Figure) {
  await page.getByRole('button', { name: 'Más acciones de Pizarras', exact: true }).click()
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('menuitem', { name: 'Exportar editable', exact: true }).click(),
  ])
  try {
    expect(download.suggestedFilename()).toMatch(/\.excalidraw$/i)
    const path = await download.path()
    if (!path) throw Error('No se recibió la copia editable')
    const document = JSON.parse(readFileSync(path, 'utf8'))
    const { id, type, x, y, width, height } = figure
    expect(document.type).toBe('excalidraw')
    expect(document.elements.filter((element: Figure) => !element.isDeleted)).toMatchObject([{ id, type, x, y, width, height }])
  } finally {
    await download.delete()
  }
}

// Only archive the exact private board just created. Never purge, change
// retention, enumerate other boards for cleanup, or grant additional access.
async function archiveOwnBoard(request: APIRequestContext, actor: Actor, id: string, name: string) {
  const url = boards + '/' + id
  const { whiteboard: board } = await readLocal(request, url)
  if (board?.id !== id || board.name !== name || board.account_id !== actor.account_id || board.created_by !== actor.id ||
    board.origin !== 'standalone' || board.access_mode !== 'private' || !board.effective_access?.can_delete ||
    !Number.isSafeInteger(board.version) || board.version < 1) throw Error('No se confirmó la titularidad o el permiso para archivar la pizarra de prueba')
  const archived = await request.delete(url + '?expected_version=' + board.version, { maxRedirects: 0, timeout: 10_000 })
  expect(archived.status()).toBe(200)
  expect((await archived.json()).success).toBe(true)
}

test.describe('Pizarras · laboratorio local sin simulación', () => {
  test.skip(process.env.CLARIN_WHITEBOARDS_LOCAL_QA !== '1', 'Requiere habilitar el laboratorio desechable de Pizarras')
  test('guarda dos movimientos, recupera la figura al recargar y exporta una copia editable', async ({ page, context }) => {
    test.setTimeout(210_000)
    const actor = localActor()
    await context.route('**/*', route => new URL(route.request().url()).origin === base ? route.continue() : route.abort('blockedbyclient'))
    await context.routeWebSocket(url => url.origin !== 'ws://127.0.0.1:13001', socket => socket.close({ code: 1008 }))
    await isolatedNativeLogin(page, base, actor)
    const { user } = await readLocal(context.request, base + '/api/me')
    if (user?.id !== actor.id || user.account_id !== actor.account_id) throw Error('La sesión activa no pertenece al laboratorio')

    const name = 'Pizarra QA local ' + randomUUID()
    await page.goto(base + '/dashboard/whiteboards', { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Nueva pizarra', exact: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'Nueva pizarra', exact: true })
    await dialog.getByPlaceholder('Ej. Flujo de atención').fill(name)
    const [created] = await Promise.all([
      page.waitForResponse(response => response.url() === boards && response.request().method() === 'POST'),
      dialog.getByRole('button', { name: 'Crear', exact: true }).click(),
    ])
    expect(created.status()).toBe(201)
    const { whiteboard: board } = await created.json()
    if (!uuid.test(board?.id) || board.name !== name || board.account_id !== actor.account_id || board.created_by !== actor.id) {
      throw Error('La creación no devolvió la pizarra sintética esperada')
    }
    try {
      expect(board.access_mode).toBe('private')
      await expect(page).toHaveURL(base + '/dashboard/whiteboards/' + board.id, { timeout: 30_000 })
      const canvas = page.locator('canvas.interactive')
      await expect(canvas).toBeVisible({ timeout: 30_000 })
      await drawRectangle(page)
      let saved = await waitForSave(page, board.id, board.scene_sequence)
      await page.keyboard.press('Control+a')
      for (let step = 0; step < 2; step++) {
        await page.keyboard.press('ArrowRight')
        saved = await waitForSave(page, board.id, saved.sequence, saved.figure)
      }

      const [loaded] = await Promise.all([
        page.waitForResponse(response => response.url() === boards + '/' + board.id + '/scene' && response.request().method() === 'GET'),
        page.reload({ waitUntil: 'domcontentloaded' }),
      ])
      expect(loaded.status()).toBe(200)
      const canonical: Scene = (await loaded.json()).scene
      expect(canonical.board_id).toBe(board.id)
      expect(canonical.sequence).toBeGreaterThanOrEqual(saved.sequence)
      expect(canonical.scene.elements.filter(element => !element.isDeleted)).toEqual([saved.figure])
      await expect(canvas).toBeVisible({ timeout: 30_000 })
      await verifyEditableCopy(page, saved.figure)
    } finally {
      await archiveOwnBoard(context.request, actor, board.id, name)
    }
  })
})
