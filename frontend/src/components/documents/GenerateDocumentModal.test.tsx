import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import type { Lead } from '@/types/contact'
import { renderDocumentSnapshot } from '@/lib/fabric/export'
import { downloadBlob } from '@/utils/documentGeneration'
import GenerateDocumentModal from '../GenerateDocumentModal'
import BulkGenerateDocumentModal from '../BulkGenerateDocumentModal'

const mocks = vi.hoisted(() => ({ api: vi.fn(), lookup: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: mocks.api }))
vi.mock('@/lib/fabric/export', () => ({ renderDocumentSnapshot: vi.fn() }))
vi.mock('@/utils/documentGeneration', async original => ({
  ...await original<typeof import('@/utils/documentGeneration')>(), downloadBlob: vi.fn(),
}))

const rasterize = vi.mocked(renderDocumentSnapshot)
const lead = (id: string, contact_id: string | null = id) =>
  ({ id, contact_id, name: id, notes: 'Texto interno' } as Lead)
const success = (values: unknown[]) => ({ success: true, data: { success: true, values } })
const value = (id: string, text: string) => ({ contact_id: id, field_slug: 'notas', value_text: text })
const denied = { success: false, status: 403, error: 'Error interno del servidor que no debe exponerse' }
const button = (name: RegExp) => screen.getByRole('button', { name })
const click = (name: RegExp) => fireEvent.click(button(name))
const openSingle = async () => {
  fireEvent.click(await screen.findByRole('button', { name: /Diploma/ }))
  click(/Generar y previsualizar/)
}
const batchOptions = async (leads: Lead[]) => {
  const onClose = vi.fn()
  const modal = (items: Lead[]) => <BulkGenerateDocumentModal leads={items} onClose={onClose} />
  const view = render(modal(leads))
  fireEvent.click(await screen.findByRole('button', { name: /Diploma/ }))
  click(/Siguiente/)
  return { onClose, update: (items: Lead[]) => view.rerender(modal(items)) }
}
const openBatch = async (leads: Lead[]) => {
  const { onClose } = await batchOptions(leads)
  click(/Generar \d+ documento/)
  return onClose
}

// La primera descarga incluye la carga diferida de JSZip y la compresión.
// Esperamos al cierre real de la operación, sin sondear el DOM por tiempo.
const completeZip = async (onClose: Awaited<ReturnType<typeof openBatch>>, action: RegExp) => {
  const closed = new Promise<void>(resolve => onClose.mockImplementationOnce(() => resolve()))
  await act(async () => {
    click(action)
    await closed
  })
  expect(onClose).toHaveBeenCalledOnce()
  const { default: JSZip } = await import('jszip')
  const [blob] = vi.mocked(downloadBlob).mock.calls[0]
  const archive = await JSZip.loadAsync(blob, { checkCRC32: true })
  return Object.keys(archive.files)
}
let phrase: string
const picture = (text: string) => ({
  canvasJson: { fabricJson: { objects: [{ type: 'Group', objects: [{ type: 'Textbox', text }] }] } },
})

beforeEach(() => {
  phrase = '{{nombre}} · {{personalizado:notas}}'
  completeAuthIdentityChange()
  mocks.lookup.mockReset()
  vi.mocked(downloadBlob).mockReset()
  rasterize.mockReset().mockResolvedValue(new Blob(['image'], { type: 'image/png' }))
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = vi.fn(() => 'blob:document-qa')
    static revokeObjectURL = vi.fn()
  })
  mocks.api.mockReset().mockImplementation(async (url: string, options: { signal: AbortSignal }) => {
    // Only the detail endpoint contains the design, and the stored list of
    // fields deliberately omits the inline custom marker.
    const summary = { id: 't1', name: 'Diploma', revision: 4, page_width: 210, page_height: 297, fields_used: ['nombre'], canvas_json: {} }
    if (url.startsWith('/api/document-templates?')) return { success: true, data: { templates: [summary] } }
    if (url === '/api/document-templates/t1') return {
      success: true, data: { template: { ...summary, canvas_json: { version: 3, ...picture(phrase).canvasJson } } },
    }
    return mocks.lookup(url, options.signal)
  })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('bloquea una copia sin datos ante un fallo y acepta una respuesta vacía en el reintento', async () => {
  mocks.lookup.mockResolvedValueOnce(denied).mockResolvedValueOnce(success([]))
  render(<GenerateDocumentModal lead={lead('Ana', 'a')} onClose={vi.fn()} />)
  await openSingle()
  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent(/permiso.*campos personalizados/)
  expect(alert).not.toHaveTextContent(denied.error)
  expect(rasterize).not.toHaveBeenCalled()
  expect(screen.queryByRole('button', { name: /Descargar/ })).toBeNull()
  click(/Reintentar/)
  await screen.findByRole('img', { name: 'Vista previa del documento' })
  expect(screen.queryByRole('alert')).toBeNull()
  expect(rasterize.mock.calls[0][0]).toMatchObject(picture('Ana · '))
  expect(mocks.lookup).toHaveBeenCalledTimes(2)
  click(/Descargar/)
  expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 'Ana_Diploma.png')
})

it('las plantillas nativas funcionan sin campos personalizados, incluso sin contacto vinculado', async () => {
  phrase = '{{nombre}} · {{NOTAS}}'
  render(<GenerateDocumentModal lead={lead('Ana', null)} onClose={vi.fn()} />)
  await openSingle()
  await screen.findByRole('img', { name: 'Vista previa del documento' })
  expect(mocks.lookup).not.toHaveBeenCalled()
  expect(rasterize.mock.calls[0][0]).toMatchObject(picture('Ana · Texto interno'))
})

it('revoca la vista previa anterior si cambia el contacto o la cuenta', async () => {
  mocks.lookup.mockResolvedValue(success([]))
  const view = render(<GenerateDocumentModal lead={lead('Ana', 'a')} onClose={vi.fn()} />)
  await openSingle()
  await screen.findByRole('img', { name: 'Vista previa del documento' })
  view.rerender(<GenerateDocumentModal lead={lead('Ana', 'b')} onClose={vi.fn()} />)
  expect(URL.revokeObjectURL).toHaveBeenCalledTimes(1)
  expect(screen.queryByRole('button', { name: /Descargar/ })).toBeNull()
  await openSingle()
  await screen.findByRole('img', { name: 'Vista previa del documento' })
  act(() => { beginAuthIdentityChange() })
  expect(URL.revokeObjectURL).toHaveBeenCalledTimes(2)
  expect(screen.queryByRole('button', { name: /Descargar/ })).toBeNull()
})

it('reintenta solo los contactos pendientes y conserva el orden de las tres copias', async () => {
  const calls: string[] = []
  mocks.lookup.mockImplementation(async (url: string) => {
    calls.push(url)
    if (url === '/api/contacts/a/custom-fields') return success([value('a', 'Uno')])
    if (calls.length === 2) throw new Error('Conexión interrumpida')
    return success([value('b', 'Dos')])
  })
  const onClose = await openBatch([lead('Ana', 'a'), lead('Luis', 'b'), lead('Otra oportunidad', 'a')])
  expect(await screen.findByRole('alert')).toHaveTextContent('1 documento pendiente')
  expect(rasterize).not.toHaveBeenCalled()
  expect(downloadBlob).not.toHaveBeenCalled()
  expect(onClose).not.toHaveBeenCalled()
  expect(await completeZip(onClose, /Reintentar/)).toEqual([
    'Ana_Diploma.png', 'Luis_Diploma.png', 'Otra_oportunidad_Diploma.png',
  ])
  expect(calls).toEqual(['a', 'b', 'b'].map(id => `/api/contacts/${id}/custom-fields`))
  expect(rasterize.mock.calls.map(([snapshot]) => snapshot)).toMatchObject([
    picture('Ana · Uno'), picture('Luis · Dos'), picture('Otra oportunidad · Uno'),
  ])
  expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 'Diploma_3_documentos.zip')
})

it('solo reduce el lote bajo selección expresa y sin volver a pedir los datos válidos', async () => {
  mocks.lookup.mockResolvedValueOnce(success([])).mockResolvedValueOnce(denied)
  await openBatch([lead('Ana'), lead('Luis')])
  await screen.findByRole('alert')
  click(/Seleccionar solo el disponible/)
  expect(button(/Ana/)).toHaveAttribute('aria-pressed', 'true')
  expect(button(/Luis/)).toHaveAttribute('aria-pressed', 'false')
  expect(downloadBlob).not.toHaveBeenCalled()
  click(/Generar 1 documento/)
  await waitFor(() => expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 'Ana_Diploma.png'))
  expect(mocks.lookup).toHaveBeenCalledTimes(2)
  expect(rasterize).toHaveBeenCalledTimes(1)
})

it('una alta en vivo no selecciona al nuevo ni genera la fila que quedó fuera del límite', async () => {
  phrase = '{{nombre}}'
  const leads = Array.from({ length: 50 }, (_, i) => lead('Fila ' + (i + 1)))
  const { update, onClose } = await batchOptions(leads)
  update([lead('Alta'), ...leads])
  expect(screen.getByRole('alert')).toHaveTextContent('Revisa la selección')
  expect(button(/^Alta$/)).toHaveAttribute('aria-pressed', 'false')
  expect(screen.queryByText('Fila 50')).toBeNull()
  expect(screen.getByText('Leads seleccionados (49/50)')).toBeVisible()
  expect(downloadBlob).not.toHaveBeenCalled()
  expect(await completeZip(onClose, /^Generar 49 documentos$/)).toEqual(
    leads.slice(0, 49).map((_, i) => `Fila_${i + 1}_Diploma.png`),
  )
  expect(rasterize.mock.calls.map(([snapshot]) => snapshot)).toMatchObject(
    leads.slice(0, 49).map(item => picture(item.name)),
  )
  expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 'Diploma_49_documentos.zip')
})

it.each(['baja', 'reasignación'])('una %s durante el lote descarta el trabajo anterior y exige revisar el resto', async action => {
  let finish!: (response: unknown) => void
  mocks.lookup.mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValue(success([]))
  const first = lead('Ana', 'a'), second = lead('Luis', 'b')
  const { update, onClose } = await batchOptions([first, second])
  click(/^Generar 2 documentos$/)
  await waitFor(() => expect(mocks.lookup).toHaveBeenCalledTimes(2))
  const request = mocks.lookup.mock.calls[0][1] as AbortSignal
  update([{ ...first }, { ...second }])
  expect(request.aborted).toBe(false)
  update(action === 'baja' ? [second] : [lead('Ana', 'nuevo'), second])
  expect(request.aborted).toBe(true)
  await act(async () => finish(success([value('a', 'Anterior')])))
  expect(screen.getByRole('alert')).toHaveTextContent('Revisa la selección')
  expect(button(/^Luis$/)).toHaveAttribute('aria-pressed', 'true')
  if (action === 'reasignación') expect(button(/^Ana$/)).toHaveAttribute('aria-pressed', 'false')
  expect(downloadBlob).not.toHaveBeenCalled()
  expect(rasterize).not.toHaveBeenCalled()
  expect(onClose).not.toHaveBeenCalled()
  click(/^Generar 1 documento$/)
  await waitFor(() => expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 'Luis_Diploma.png'))
})

it('una lista vacía deshabilita la descarga y no revive una selección si reaparece duplicada', async () => {
  phrase = '{{nombre}}'
  const { update } = await batchOptions([lead('Ana')])
  update([])
  expect(screen.getByRole('status')).toHaveTextContent('Ya no hay destinatarios')
  expect(button(/Generar 0 documentos/)).toBeDisabled()
  update([lead('Ana'), lead('Ana')])
  expect(button(/^Ana$/)).toHaveAttribute('aria-pressed', 'false')
  click(/^Seleccionar todos$/)
  click(/^Generar 1 documento$/)
  await waitFor(() => expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(expect.any(Blob), 'Ana_Diploma.png'))
  expect(rasterize).toHaveBeenCalledOnce()
})

it.each(['cancelar', 'cuenta'])('una consulta que termina después de %s no descarga ni publica una copia', async action => {
  let finish!: (response: unknown) => void
  mocks.lookup.mockReturnValue(new Promise(resolve => { finish = resolve }))
  const onClose = await openBatch([lead('Ana')])
  await waitFor(() => expect(mocks.lookup).toHaveBeenCalledTimes(1))
  const request = mocks.lookup.mock.calls[0][1] as AbortSignal
  if (action === 'cancelar') click(/Cancelar/)
  else act(() => { beginAuthIdentityChange() })
  expect(request.aborted).toBe(true)
  await act(async () => finish(success([value('Ana', 'No usar')])))
  expect(onClose).not.toHaveBeenCalled()
  expect(downloadBlob).not.toHaveBeenCalled()
  expect(rasterize).not.toHaveBeenCalled()
  expect(screen.queryByRole('alert')).toBeNull()
})
