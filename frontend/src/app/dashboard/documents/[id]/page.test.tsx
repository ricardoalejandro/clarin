import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DocumentImageLoadError } from '@/lib/documents/resourceErrors'
import DocumentEditorPage from './page'

const mocks = vi.hoisted(() => ({
  api: vi.fn(), upload: vi.fn(), load: vi.fn(), fonts: vi.fn(), createCanvas: vi.fn(), saveHistory: vi.fn(),
  push: vi.fn(), replace: vi.fn(), snapshot: vi.fn(), scope: 'active:qa', id: 'fixture-a', listeners: new Set<() => void>(),
}))

vi.mock('next/navigation', () => ({ useParams: () => ({ id: mocks.id }), useRouter: () => ({ push: mocks.push, replace: mocks.replace }) }))
vi.mock('@/lib/api', () => ({ api: mocks.api, apiUpload: mocks.upload }))
vi.mock('@/lib/authScope', () => ({
  getAuthScope: () => mocks.scope,
  isAuthIdentityChanging: (value: string) => value.startsWith('changing:'),
  subscribeAuthScope: (listener: () => void) => { mocks.listeners.add(listener); return () => { mocks.listeners.delete(listener) } },
}))

// This test owns the page lifecycle and command availability. Real Fabric
// decoding, image budgets and canvas pixels are covered at the adapter/browser layers.
vi.mock('@/lib/fabric/runtime', async original => ({
  ...await original<typeof import('@/lib/fabric/runtime')>(),
  StaticCanvas: class { dispose() {} },
}))
vi.mock('@/lib/fabric/editorThumbnail', () => ({
  createDocumentThumbnail: async () => new Blob(['preview'], { type: 'image/jpeg' }),
}))
vi.mock('@/lib/fabric', () => ({
  createEditorCanvas: mocks.createCanvas,
  ensureFontsLoaded: mocks.fonts,
  loadTemplateToCanvas: mocks.load,
  ensurePageAtBottom: vi.fn(),
  canvasToTemplateJson: mocks.snapshot,
  extractFieldsUsed: () => [],
  applyDocumentBackground: vi.fn(async () => undefined),
  zoomToFit: () => 1,
  resizeCanvas: vi.fn(),
  setupShortcuts: () => () => undefined,
  CanvasHistory: class {
    canUndo = false
    canRedo = false
    busy = false
    init() {}
    save = mocks.saveHistory
  },
  SYSTEM_FONTS: ['Arial'], GOOGLE_FONTS: [], DYNAMIC_FIELD_CATEGORIES: [], PAGE_SIZES: {}, GRID_SIZES: [10],
  MM_TO_PX: 2, GUIDE_COLOR: '#10b981', MARGIN_COLOR: '#f59e0b',
}))

const fixture = (id: string) => ({
  id, account_id: 'account-a', name: `Ficha ${id}`, revision: 1, page_width: 210, page_height: 297,
  page_orientation: 'portrait', fields_used: [],
  canvas_json: { version: 3, fabricJson: { objects: [] }, background: { color: '#ffffff' } },
})
const failedImages = () => new DocumentImageLoadError([
  { name: 'Logo CATM (2).png', reason: 'unavailable' },
  { name: 'NA_logo_Escuela de Filosofía.png', reason: 'unavailable' },
])
const writes = () => mocks.api.mock.calls.filter(([, options]) => options?.method && options.method !== 'GET')

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}

beforeEach(() => {
  mocks.scope = 'active:qa'; mocks.id = 'fixture-a'; mocks.listeners.clear()
  mocks.api.mockReset().mockImplementation(async (path: string) => path.startsWith('/api/document-templates/')
    ? { success: true, data: { template: fixture(path.split('/').at(-1)!) } }
    : { success: true, data: { fields: [] } })
  mocks.upload.mockReset(); mocks.push.mockReset(); mocks.replace.mockReset(); mocks.saveHistory.mockReset()
  mocks.snapshot.mockReset().mockImplementation(() => ({ version: 3, fabricJson: { objects: [] } }))
  mocks.load.mockReset().mockResolvedValue({ color: '#ffffff' })
  mocks.fonts.mockReset().mockResolvedValue(undefined)
  mocks.createCanvas.mockReset().mockImplementation(() => ({
    width: 800, height: 600, __pageWidth: 420, __pageHeight: 594,
    __pageRect: { set: vi.fn() }, viewportTransform: [1, 0, 0, 1, 0, 0],
    on: vi.fn(), off: vi.fn(), dispose: vi.fn(), renderAll: vi.fn(), requestRenderAll: vi.fn(),
    getObjects: () => [], getActiveObjects: () => [], getActiveObject: () => undefined,
    getZoom: () => 1, calcOffset: vi.fn(), setCursor: vi.fn(),
  }))
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
})

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('muestra el nombre de cada herramienta dentro de su etiqueta accesible y conserva los atajos', async () => {
  render(<DocumentEditorPage />)
  await waitFor(() => expect(screen.getByRole('button', { name: 'Guardar' })).toBeEnabled(), { timeout: 5000 })
  expect(screen.getByRole('button', { name: 'Guardar' })).toHaveClass('bg-emerald-700', 'text-white', 'hover:bg-emerald-800')
  for (const name of ['Seleccionar (V)', 'Rectángulo (R)', 'Dibujo libre (B)']) {
    const button = screen.getByRole('button', { name })
    expect(button.textContent?.trim()).toBeTruthy()
    expect(name).toContain(button.textContent?.trim())
    expect(button).toHaveAttribute('title', name)
  }
})

describe('template title editing', () => {
  it('guards a pending title immediately and records one history entry when the input loses focus', async () => {
    render(<DocumentEditorPage />)
    await waitFor(() => expect(screen.getByLabelText('Nombre de la plantilla')).toBeEnabled(), { timeout: 5000 })
    const input = screen.getByLabelText('Nombre de la plantilla')
    const initial = input.getAttribute('value')
    expect(initial).toBe('Ficha fixture-a')
    mocks.saveHistory.mockClear()
    const wouldLeave = () => window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
    expect(wouldLeave()).toBe(true)
    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: 'Curso' } })
    expect(wouldLeave()).toBe(false)
    expect(screen.getByRole('button', { name: 'Deshacer' })).toBeEnabled()
    fireEvent.change(input, { target: { value: initial } })
    expect(wouldLeave()).toBe(true)
    expect(screen.getByRole('button', { name: 'Deshacer' })).toBeDisabled()
    for (const value of ['Cer', 'Certificado de', 'Certificado de edición']) {
      fireEvent.change(input, { target: { value } })
    }
    expect(mocks.saveHistory).not.toHaveBeenCalled()
    fireEvent.blur(input)
    expect(mocks.saveHistory).toHaveBeenCalledTimes(1)
    expect(screen.getByLabelText('Nombre de la plantilla')).toHaveValue('Certificado de edición')
    expect(wouldLeave()).toBe(false)
    expect(writes()).toHaveLength(0)
  })
})

describe('Guardar y continuar', () => {
  beforeEach(() => {
    mocks.upload.mockResolvedValue({ success: true, data: { proxy_url: '/api/media/file/test/thumbnail.jpg' } })
    Object.defineProperties(HTMLDialogElement.prototype, {
      showModal: { configurable: true, value(this: HTMLDialogElement) { this.open = true } },
      close: { configurable: true, value(this: HTMLDialogElement) { this.open = false } },
    })
  })
  afterEach(() => {
    cleanup()
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')
    Reflect.deleteProperty(HTMLDialogElement.prototype, 'close')
  })

  const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  const title = () => screen.getByLabelText('Nombre de la plantilla')
  const rename = (value: string) => {
    fireEvent.change(title(), { target: { value } })
    fireEvent.blur(title())
  }
  async function saveWhileLeaving() {
    render(<DocumentEditorPage />)
    await waitFor(() => expect(title()).toBeEnabled(), { timeout: 5000 })
    const pending = deferred<unknown>()
    mocks.api.mockReturnValueOnce(pending.promise)
    rename('Primera versión')
    click('Volver a plantillas')
    click('Guardar y continuar')
    await waitFor(() => expect(writes()).toHaveLength(1))
    expect(JSON.parse(writes()[0][1].body)).toMatchObject({ name: 'Primera versión', expected_revision: 1 })
    expect(mocks.push).not.toHaveBeenCalled()
    return async (changes = {}, status = 200) => {
      const template = { ...fixture(mocks.id), name: 'Primera versión', revision: 2, ...changes }
      await act(async () => pending.resolve({ success: status === 200, status, data: { template } }))
    }
  }

  it('espera la respuesta canónica y continúa una sola vez', async () => {
    const complete = await saveWhileLeaving()
    await complete()
    expect(mocks.push).toHaveBeenCalledExactlyOnceWith('/dashboard/documents')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('al seguir editando conserva la segunda versión y la revisión confirmada para el siguiente guardado', async () => {
    const complete = await saveWhileLeaving()
    click('Seguir editando')
    rename('Segunda versión')
    await complete()
    expect(mocks.push).not.toHaveBeenCalled()
    expect(title()).toHaveValue('Segunda versión')
    expect(screen.getByText('Cambios sin guardar')).toBeVisible()
    mocks.api.mockResolvedValueOnce({ success: true, data: { template: { ...fixture(mocks.id), name: 'Segunda versión', revision: 3 } } })
    click('Guardar')
    await waitFor(() => expect(writes()).toHaveLength(2))
    expect(JSON.parse(writes()[1][1].body)).toMatchObject({ name: 'Segunda versión', expected_revision: 2 })
    expect(mocks.push).not.toHaveBeenCalled()
  })

  it('Esc invalida la salida aunque vuelva a abrirse el mismo destino sin cambiar el título', async () => {
    const complete = await saveWhileLeaving()
    fireEvent(screen.getByRole('dialog'), new Event('cancel', { cancelable: true }))
    expect(screen.queryByRole('dialog')).toBeNull()
    click('Volver a plantillas')
    await complete()
    expect(mocks.push).not.toHaveBeenCalled()
    expect(screen.getByRole('dialog', { name: 'Tienes cambios sin guardar' })).toBeVisible()
  })

  it('no sale si el lienzo cambió después de capturar la plantilla', async () => {
    const complete = await saveWhileLeaving()
    mocks.snapshot.mockReturnValue({ version: 3, fabricJson: { objects: [{ type: 'Rect' }] } })
    await complete()
    expect(mocks.push).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByText('Cambios sin guardar')).toBeVisible()
  })

  it('ignora la respuesta de una sesión interrumpida', async () => {
    const complete = await saveWhileLeaving()
    const signal = writes()[0][1].signal as AbortSignal
    act(() => { mocks.scope = 'changing:other'; mocks.listeners.forEach(listener => listener()) })
    expect(signal.aborted).toBe(true)
    await complete()
    expect(mocks.push).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.queryByLabelText('Nombre de la plantilla')).toBeNull()
  })

  it('ante un conflicto sigue en el editor y permite guardar el borrador como otra plantilla', async () => {
    const complete = await saveWhileLeaving()
    await complete({ name: 'Cambio de otra sesión' }, 409)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(title()).toHaveValue('Primera versión')
    expect(screen.getByText('Cambios sin guardar')).toBeVisible()
    mocks.api.mockResolvedValueOnce({ success: true, data: { template: fixture('copia') } })
    click('Guardar como copia')
    await waitFor(() => expect(mocks.replace).toHaveBeenCalledExactlyOnceWith('/dashboard/documents/copia'))
    expect(writes()[1][1].method).toBe('POST')
    expect(JSON.parse(writes()[1][1].body)).toMatchObject({ name: 'Primera versión (copia)', source_template_id: mocks.id })
    expect(mocks.push).not.toHaveBeenCalled()
  })

  it.each([{ revision: 1 }, { id: 'otra' }, { account_id: 'otra-cuenta' }, { name: 'Otro nombre' }])('conserva el borrador ante una confirmación incorrecta %o', async changes => {
    const complete = await saveWhileLeaving()
    await complete(changes)
    expect(mocks.push).not.toHaveBeenCalled()
    expect(title()).toHaveValue('Primera versión')
    expect(screen.getByText('Cambios sin guardar')).toBeVisible()
    expect(screen.getByText(/El servidor no confirmó/)).toBeVisible()
  })
})

describe('document image loading lifecycle', () => {
  it('shows both failed resources, prevents writes and enables editing only after a successful retry', async () => {
    mocks.load.mockRejectedValueOnce(failedImages())
    render(<DocumentEditorPage />)

    // The first editor render also loads the real Fabric runtime through a cold dynamic import.
    const alert = await screen.findByRole('alert', {}, { timeout: 5000 })
    expect(alert).toHaveTextContent(/2 imágenes/)
    expect(screen.getByText('Logo CATM (2).png')).toBeVisible()
    expect(screen.getByText('NA_logo_Escuela de Filosofía.png')).toBeVisible()
    expect(screen.getByText('Carga incompleta')).toBeVisible()
    const save = screen.getByRole('button', { name: /^Guardar$/ })
    expect(save).toBeDisabled()
    expect(screen.getByRole('button', { name: /^Exportar$/ })).toBeDisabled()
    fireEvent.click(save)
    fireEvent.keyDown(document, { key: 's', ctrlKey: true })
    expect(writes()).toHaveLength(0)
    expect(mocks.upload).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: /^Reintentar/ }))
    await waitFor(() => expect(mocks.load).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.getByRole('button', { name: /^Guardar$/ })).not.toBeDisabled())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByText('Carga incompleta')).not.toBeInTheDocument()
    expect(writes()).toHaveLength(0)
  })

  it('ignores an obsolete image failure after a new template finishes loading', async () => {
    const old = deferred<{ color: string }>()
    mocks.load.mockReturnValueOnce(old.promise)
    const view = render(<DocumentEditorPage />)
    await waitFor(() => expect(mocks.load).toHaveBeenCalledTimes(1))
    const signal = mocks.load.mock.calls[0][4] as AbortSignal

    mocks.id = 'fixture-b'
    view.rerender(<DocumentEditorPage />)
    await waitFor(() => expect(mocks.load).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.getByRole('button', { name: /^Guardar$/ })).not.toBeDisabled())
    expect(signal.aborted).toBe(true)
    await act(async () => { old.reject(failedImages()) })

    expect(screen.getByLabelText('Nombre de la plantilla')).toHaveValue('Ficha fixture-b')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Guardar$/ })).not.toBeDisabled()
    expect(writes()).toHaveLength(0)
  })

  it('ignores a late initialization failure outside hydration after changing templates', async () => {
    const oldFonts = deferred<void>()
    mocks.fonts.mockReturnValueOnce(oldFonts.promise)
    const view = render(<DocumentEditorPage />)
    await waitFor(() => expect(mocks.fonts).toHaveBeenCalledTimes(1))
    mocks.id = 'fixture-b'
    view.rerender(<DocumentEditorPage />)
    await waitFor(() => expect(screen.getByRole('button', { name: /^Guardar$/ })).not.toBeDisabled())
    await act(async () => { oldFonts.reject(new Error('Obsolete font failure')) })

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Nombre de la plantilla')).toHaveValue('Ficha fixture-b')
  })

  it('aborts pending hydration and removes the previous account immediately', async () => {
    const old = deferred<{ color: string }>()
    mocks.load.mockReturnValueOnce(old.promise)
    render(<DocumentEditorPage />)
    await waitFor(() => expect(mocks.load).toHaveBeenCalledTimes(1))
    const signal = mocks.load.mock.calls[0][4] as AbortSignal
    act(() => { mocks.scope = 'changing:other'; mocks.listeners.forEach(listener => listener()) })
    expect(signal.aborted).toBe(true)
    expect(screen.queryByLabelText('Nombre de la plantilla')).not.toBeInTheDocument()
    await act(async () => { old.reject(failedImages()) })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(writes()).toHaveLength(0)
  })
})
