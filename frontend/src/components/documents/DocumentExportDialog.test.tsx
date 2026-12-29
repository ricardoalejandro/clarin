import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import DocumentExportDialog from './DocumentExportDialog'
import { api } from '@/lib/api'
import { documentExportGeometry, renderDocumentSnapshotWithPreview, downloadBlob } from '@/lib/fabric/export'
import { createDocumentRenderSnapshot } from '@/lib/fabric/editorSnapshot'
const session = vi.hoisted(() => ({ scope: 'account:user' }))
vi.mock('@/components/storage/StorageDialog', () => ({ StorageDialog: ({ children, footer }: any) => <div>{children}{footer}</div> }))
vi.mock('@/lib/api', () => ({ api: vi.fn().mockResolvedValue({success:true,data:{user:{id:'user',account_id:'account'}}}) }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => session.scope }))
vi.mock('@/lib/fabric/editorSnapshot', () => ({ createDocumentRenderSnapshot: vi.fn().mockResolvedValue({ canvasJson: {}, width: 420, height: 280 }) }))
vi.mock('@/lib/fabric/export', async importOriginal => ({ ...await importOriginal<typeof import('@/lib/fabric/export')>(), renderDocumentSnapshotWithPreview: vi.fn(), downloadBlob: vi.fn() }))
afterEach(()=>{cleanup();vi.useRealTimers()})
beforeEach(() => {
  vi.clearAllMocks(); localStorage.clear(); session.scope = 'account:user'
  vi.mocked(createDocumentRenderSnapshot).mockResolvedValue({ canvasJson: {}, width: 420, height: 280 })
  URL.createObjectURL = vi.fn().mockReturnValue('blob:preview'); URL.revokeObjectURL = vi.fn()
})
it('downloads exactly the preview Blob, showing its real weight', async () => {
 const blob = new Blob(['x'.repeat(2048)], { type: 'application/pdf' }); vi.mocked(renderDocumentSnapshotWithPreview).mockResolvedValue({ blob, preview: blob })
 const canvas = { getActiveObjects: () => [] } as any
 const { unmount } = render(<DocumentExportDialog canvas={canvas} templateName="Ficha" onClose={() => {}} />)
 await waitFor(() => expect(screen.getByText(/tamaño exacto/)).toHaveTextContent('2 KiB'))
 fireEvent.click(screen.getByRole('button', { name: 'Descargar' }))
 expect(downloadBlob).toHaveBeenCalledWith(blob, 'Ficha.pdf'); expect(renderDocumentSnapshotWithPreview).toHaveBeenCalledTimes(1)
 expect(renderDocumentSnapshotWithPreview).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ dpi: 300, quality: .95, format: 'pdf' }))
 expect(screen.getByRole('button', { name: 'Selección (0)' })).toBeDisabled()
 unmount(); expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:preview')
})
it('aborts pending render on close so a late Blob never gets an object URL', async () => {
 let complete!: (result: { blob: Blob; preview: Blob }) => void
 vi.mocked(renderDocumentSnapshotWithPreview).mockReturnValue(new Promise(resolve => { complete = resolve }))
 const { unmount } = render(<DocumentExportDialog canvas={{ getActiveObjects: () => [] } as any} templateName="Ficha" onClose={() => {}} />)
 await waitFor(() => expect(renderDocumentSnapshotWithPreview).toHaveBeenCalled())
 const signal = vi.mocked(renderDocumentSnapshotWithPreview).mock.calls[0][1].signal
 unmount(); expect(signal?.aborted).toBe(true); complete({ blob: new Blob(['late']), preview: new Blob(['late']) })
 await Promise.resolve(); await Promise.resolve(); expect(URL.createObjectURL).not.toHaveBeenCalled()
})

it('falls back to isolated preferences when identity lookup hangs and rejects its late result',async()=>{
 let resolveIdentity!:(value:any)=>void
 vi.mocked(api).mockReturnValueOnce(new Promise(resolve=>resolveIdentity=resolve))
 vi.mocked(renderDocumentSnapshotWithPreview).mockResolvedValue({blob:new Blob(['pdf']),preview:new Blob(['image'])})
 vi.useFakeTimers()
 render(<DocumentExportDialog canvas={{getActiveObjects:()=>[]} as any} templateName="Ficha" onClose={()=>{}}/>)
 expect(screen.getByRole('status')).toHaveTextContent('Preparando exportación')
 await act(async()=>{vi.advanceTimersByTime(1500)})
 expect(screen.getByRole('button',{name:'PDF'})).toBeInTheDocument()
 expect(vi.mocked(api).mock.calls.at(-1)![1]!.signal!.aborted).toBe(true)
 await act(async()=>{resolveIdentity({success:true,data:{user:{id:'late',account_id:'other'}}})})
 expect(localStorage.getItem('clarin:document-export:v1:other:late:pdf')).toBeNull()
})

it('runs one renderer at a time and starts only the latest pending profile',async()=>{
 let first!:(value:{blob:Blob;preview:Blob})=>void
 vi.mocked(renderDocumentSnapshotWithPreview).mockReturnValueOnce(new Promise(resolve=>first=resolve)).mockResolvedValue({blob:new Blob(['new']),preview:new Blob(['new'])})
 render(<DocumentExportDialog canvas={{getActiveObjects:()=>[]} as any} templateName="Ficha" onClose={()=>{}}/>)
 await waitFor(()=>expect(renderDocumentSnapshotWithPreview).toHaveBeenCalledTimes(1))
 fireEvent.click(screen.getByRole('button',{name:/Ligero/}));fireEvent.click(screen.getByRole('button',{name:/Equilibrado/}))
 expect(renderDocumentSnapshotWithPreview).toHaveBeenCalledTimes(1)
 await act(async()=>first({blob:new Blob(['old']),preview:new Blob(['old'])}))
 await waitFor(()=>expect(renderDocumentSnapshotWithPreview).toHaveBeenCalledTimes(2))
 expect(vi.mocked(renderDocumentSnapshotWithPreview).mock.calls[1][1].dpi).toBe(150)
 fireEvent.click(screen.getByRole('button',{name:'Personalizado'}))
 await waitFor(()=>expect(screen.getByRole('button',{name:'Descargar'})).not.toBeDisabled())
 fireEvent.change(screen.getByLabelText('Resolución personalizada'),{target:{value:'96'}})
 expect(screen.getByRole('button',{name:'Descargar'})).toBeDisabled()
 fireEvent.blur(screen.getByLabelText('Resolución personalizada'))
 await waitFor(()=>expect(vi.mocked(renderDocumentSnapshotWithPreview).mock.calls.at(-1)![1].dpi).toBe(96))
})

const renderer = vi.mocked(renderDocumentSnapshotWithPreview)
const snapshot = vi.mocked(createDocumentRenderSnapshot)
const button = (name: string | RegExp) => screen.getByRole('button', { name })
const downloadReady = () => waitFor(() => expect(button('Descargar')).toBeEnabled())
const lastOptions = () => renderer.mock.calls.at(-1)![1]
const openImageExport = async (pageHeight: number, format = 'PNG', pageWidth = 180) => {
  renderer.mockResolvedValue({ blob: new Blob(['original']), preview: new Blob(['preview']) })
  snapshot.mockResolvedValue({ canvasJson: {}, width: pageWidth * 2, height: pageHeight * 2 })
  const canvas = { getActiveObjects: () => [{}] } as any
  render(<DocumentExportDialog canvas={canvas} templateName="Pieza" pageWidth={pageWidth} pageHeight={pageHeight} onClose={() => {}} />)
  await downloadReady()
  expect(button('PDF')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByRole('button', { name: /^Redes/ })).toBeNull()
  fireEvent.click(button(format))
  await downloadReady()
}

for (const format of ['PNG', 'JPEG']) {
  it.each([[180, 1080], [225, 1350], [320, 1920]])(`exporta ${format} de 180 × %i mm a 1080 × %i px exactos`, async (pageHeight, outputHeight) => {
    await openImageExport(pageHeight, format)
    const label = `Redes · 1080 × ${outputHeight} px`
    expect(button(label)).toHaveAttribute('aria-pressed', 'false')
    const actual = new Blob(['imagen final'])
    renderer.mockResolvedValueOnce({ blob: actual, preview: actual })
    fireEvent.click(button(label))
    expect(button('Descargar')).toBeDisabled()
    await downloadReady()
    expect(button(label)).toHaveAttribute('aria-pressed', 'true')
    expect(button(/Equilibrado/)).toHaveAttribute('aria-pressed', 'false')
    const [scene, options] = renderer.mock.calls.at(-1)!
    expect(options).toMatchObject({ format: format.toLowerCase(), scope: 'page', multiplier: 3, transparent: false })
    expect(options.dpi).toBeUndefined()
    expect(documentExportGeometry(scene.width, scene.height, options)).toMatchObject({ width: 1080, height: outputHeight, clamped: false })
    expect(screen.getByText(`1080 × ${outputHeight} px · 152 ppp`)).toBeInTheDocument()
    fireEvent.click(button('Descargar'))
    expect(downloadBlob).toHaveBeenCalledExactlyOnceWith(actual, format === 'PNG' ? 'Pieza.png' : 'Pieza.jpg')
    expect(vi.mocked(downloadBlob).mock.calls[0][0]).toBe(actual)
  })
}

it.each([[210, 297], [225, 180], [180, 224.9]])('no ofrece el acceso de redes en páginas de %i × %f mm', async (width, height) => {
  await openImageExport(height, 'JPEG', width)
  expect(screen.queryByRole('button', { name: /^Redes/ })).toBeNull()
  expect(lastOptions()).toMatchObject({ format: 'jpeg', dpi: 150, quality: 0.85 })
})

it('mantiene fondo, selección, perfiles por formato y preferencias de otras cuentas separados', async () => {
  const saved = { profile: 'custom', dpi: 96, quality: .8, transparent: true }
  const key = 'clarin:document-export:v1:account:user:png'
  const other = 'clarin:document-export:v1:other:user:png'
  localStorage.setItem(key, JSON.stringify(saved))
  localStorage.setItem(other, 'other')
  await openImageExport(320)
  fireEvent.click(button(/^Redes/))
  await downloadReady()
  expect(screen.queryByLabelText('Resolución personalizada')).toBeNull()
  expect(lastOptions()).toMatchObject({ transparent: true, multiplier: 3 })
  fireEvent.click(screen.getByLabelText('Fondo transparente'))
  await downloadReady()
  expect(lastOptions()).toMatchObject({ transparent: false, multiplier: 3 })
  expect(JSON.parse(localStorage.getItem(key)!)).toEqual(saved)
  fireEvent.click(button('Selección (1)'))
  await downloadReady()
  expect(screen.queryByRole('button', { name: /^Redes/ })).toBeNull()
  expect(lastOptions()).toMatchObject({ transparent: true, dpi: 96, scope: 'selection' })
  expect(lastOptions().multiplier).toBeUndefined()
  fireEvent.click(button('Página completa'))
  expect(button(/^Redes/)).toHaveAttribute('aria-pressed', 'false')
  fireEvent.click(button(/^Redes/))
  fireEvent.click(button('JPEG'))
  await downloadReady()
  expect(lastOptions()).toMatchObject({ transparent: false, dpi: 150, scope: 'page' })
  fireEvent.click(button('PNG'))
  await downloadReady()
  expect(screen.getByLabelText('Resolución personalizada')).toHaveValue(96)
  expect(screen.getByLabelText('Fondo transparente')).toBeChecked()
  expect(localStorage.getItem(other)).toBe('other')
})

it('descarta una respuesta tardía y solo descarga la combinación más reciente de formato y tamaño', async () => {
  await openImageExport(225)
  let finish!: (result: { blob: Blob; preview: Blob }) => void
  const old = new Blob(['antigua'])
  const fresh = new Blob(['final'])
  renderer.mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValue({ blob: fresh, preview: fresh })
  fireEvent.click(button(/^Redes/))
  await waitFor(() => expect(lastOptions().multiplier).toBe(3))
  const signal = lastOptions().signal
  fireEvent.click(button('JPEG'))
  fireEvent.click(button(/^Redes/))
  expect(signal?.aborted).toBe(true)
  expect(button('Descargar')).toBeDisabled()
  fireEvent.click(button('Descargar'))
  expect(downloadBlob).not.toHaveBeenCalled()
  await act(async () => finish({ blob: old, preview: old }))
  await downloadReady()
  expect(lastOptions()).toMatchObject({ format: 'jpeg', multiplier: 3 })
  expect(vi.mocked(URL.createObjectURL).mock.calls.some(([resource]) => resource === old)).toBe(false)
  fireEvent.click(button('Descargar'))
  expect(vi.mocked(downloadBlob).mock.calls[0][0]).toBe(fresh)
  expect(vi.mocked(downloadBlob).mock.calls[0][1]).toBe('Pieza.jpg')
  session.scope = 'account:another'
  fireEvent.click(button('Descargar'))
  expect(downloadBlob).toHaveBeenCalledTimes(1)
})

it('impide descargar una página que ya no coincide con el tamaño anunciado', async () => {
  await openImageExport(180)
  snapshot.mockResolvedValueOnce({ canvasJson: {}, width: 360, height: 359 })
  fireEvent.click(button(/^Redes/))
  expect(await screen.findByRole('alert')).toHaveTextContent('El tamaño de la página cambió')
  expect(button('Descargar')).toBeDisabled()
  fireEvent.click(button('Reintentar'))
  await downloadReady()
  expect(lastOptions().multiplier).toBe(3)
})
