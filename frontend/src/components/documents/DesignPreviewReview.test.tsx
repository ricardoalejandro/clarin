import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { buildDocumentDesign, chooseDesign } from '@/lib/documents/designs'
import { renderDocumentSnapshot } from '@/lib/fabric/export'
import DesignPreviewDialog from './DesignPreviewDialog'

const context = vi.hoisted(() => ({ scope: 'test-a' }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => context.scope }))
vi.mock('./useStudioImage', () => ({ useStudioImage: () => ({ review: null, available: false }) }))
vi.mock('@/lib/fabric/export', async original => ({
  ...await original<typeof import('@/lib/fabric/export')>(), renderDocumentSnapshot: vi.fn(),
}))
const template = {
  id: 'proof', account_id: 'test', revision: 1, name: 'Diploma', description: '', thumbnail_url: '', created_at: '', updated_at: '',
  ...buildDocumentDesign(chooseDesign('certificate')),
}
const findings = [
  { layer: 'Nombre completo', objectId: 'layer-a', wrappedLines: 2, outsidePage: false },
  { layer: 'Fecha', objectId: 'layer-b', wrappedLines: 0, outsidePage: true },
  { layer: 'Cargo', wrappedLines: 3, outsidePage: true },
]
const rasterize = vi.mocked(renderDocumentSnapshot)
const report = { name: 'Revisión antes de imprimir' }
beforeEach(() => {
  context.scope = 'test-a'
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = vi.fn(() => 'blob:proof')
    static revokeObjectURL = vi.fn()
  })
  rasterize.mockReset().mockImplementation(async (_, options) => {
    options.onFieldReview?.(findings)
    return new Blob()
  })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('navigates one warning at a time, with the correct layer and no extra renders', async () => {
  const onSelectLayer = vi.fn(), onClose = vi.fn()
  render(<DesignPreviewDialog template={template} onSelectLayer={onSelectLayer} onClose={onClose} />)
  const panel = await screen.findByRole('region', report)
  const previous = within(panel).getByRole('button', { name: 'Aviso anterior' })
  const next = within(panel).getByRole('button', { name: 'Aviso siguiente' })
  expect(panel).toHaveTextContent('1 de 3')
  expect(panel).toHaveTextContent('El texto ocupa 2 líneas.')
  expect(previous).toBeDisabled()
  fireEvent.click(next)
  expect(panel).toHaveTextContent('El texto sale de la página.')
  fireEvent.click(within(panel).getByRole('button', { name: 'Ir a capa Fecha' }))
  expect(onSelectLayer).toHaveBeenCalledExactlyOnceWith('layer-b')
  expect(onClose).not.toHaveBeenCalled()
  fireEvent.click(next)
  expect(next).toBeDisabled()
  expect(panel).toHaveTextContent('El texto ocupa 3 líneas y sale de la página.')
  expect(within(panel).queryByRole('button', { name: /Ir a capa/ })).toBeNull()
  fireEvent.click(previous)
  expect(panel).toHaveTextContent('2 de 3')
  expect(rasterize).toHaveBeenCalledTimes(1)
})

it('keeps warnings read-only without a layer handler and never reviews literal markers', async () => {
  render(<DesignPreviewDialog template={template} onClose={vi.fn()} />)
  await screen.findByRole('region', report)
  expect(screen.queryByRole('button', { name: /Ir a capa/ })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Marcadores' }))
  await screen.findByRole('img', { name: /Marcadores/ })
  expect(rasterize.mock.lastCall?.[1].onFieldReview).toBeUndefined()
  expect(screen.queryByRole('region', report)).toBeNull()
})

it('ignores a late warning and prevents jumping to a layer after the account changes', async () => {
  let finish!: (blob: Blob) => void
  rasterize.mockImplementationOnce((_, options) => {
    options.onFieldReview?.([findings[0]])
    return new Promise(resolve => { finish = resolve })
  }).mockImplementationOnce(async (_, options) => {
    options.onFieldReview?.([findings[1]])
    return new Blob()
  })
  const onSelectLayer = vi.fn()
  render(<DesignPreviewDialog template={template} onSelectLayer={onSelectLayer} onClose={vi.fn()} />)
  fireEvent.click(screen.getByRole('button', { name: 'Nombre largo' }))
  await screen.findByRole('region', report)
  await act(async () => finish(new Blob()))
  expect(screen.queryByRole('button', { name: 'Aviso siguiente' })).toBeNull()
  const jump = screen.getByRole('button', { name: 'Ir a capa Fecha' })
  context.scope = 'test-b'
  fireEvent.click(jump)
  expect(onSelectLayer).not.toHaveBeenCalled()
})
